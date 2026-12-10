/**
 * 回合结束的自动同步：`turn/end` → `idx status --json` → （有漂移且预算够）→ `idx sync`。
 *
 * 四条不变量：
 * 1. **单飞**：同一个项目根同时只允许一次同步；期间再来的回合只记 `pending`，不排队
 *    重复花钱。
 * 2. **不打扰会话**：全部后台跑，失败只记状态；任何异常都不许冒泡到事件回调。
 * 3. **追不平就降级**：连续 `DEGRADE_AFTER` 次没能在单回合里追上，就停手并把工作区
 *    标成 `degraded`，等条件变化（面板调大上限 / 预算放宽 / 索引被别的路径追平）——
 *    降级**不是永久开关**，每回合仍复核一次（零模型调用），否则面板会永远挂着一条
 *    陈旧的"已降级 + N 个漂移"。比无限重试烧钱诚实，也比卡死好解释。
 * 4. **没有凭据就不花钱**：`DEEPSEEK_API_KEY` 解析不到时只记原因，不发请求。
 *
 * @module dsh-idx/freshness
 */

import { checkCapabilities, resolveCredential } from './idxcli.js';
import { createRootLock } from './rootlock.js';
import { estimateCostYuan } from './budget.js';

/** 连续多少次"追不平"之后停手。 */
export const DEGRADE_AFTER = 3;

/** 单个文件的费用上界（元）：实测 2 次计费请求 / 文件，见 METRICS §4。 */
export const YUAN_PER_FILE = 0.006;

/** 漂移数 = STALE + MISSING（与 `idx status --json` 的两个数组同口径）。 */
function countDrift(data) {
  return (data?.stale?.length ?? 0) + (data?.missing?.length ?? 0);
}

/**
 * 创建同步器。
 *
 * @param options - 依赖。
 * @param options.store - 配置仓库。
 * @param options.cli - idx 调用器。
 * @param options.credentials - 凭据服务，或返回它的 getter（每次调用现取）。
 * @param options.budget - 账本。
 * @param options.logger - 日志器。
 * @returns `{ noteTurnEnd, stateOf, reset }`。
 */
export function createFreshness({ store, cli, credentials, budget, logger, lock = createRootLock(), log }) {
  /** 项目根 → 运行态。 */
  const states = new Map();

  /**
   * 往"今日动态"里记一笔（失败不影响同步，日志本身不是关键路径）。
   *
   * @param entry - 日志条目。
   */
  function note(entry) {
    void Promise.resolve(log?.append?.(entry)).catch((error) => {
      logger?.warn?.(`idx: 记今日动态失败：${String(error?.message ?? error)}`);
    });
  }

  /**
   * 「仅工具」模式下看见漂移。
   *
   * 这类工作区不自动同步，索引落后没人管——所以每回合查一次新鲜度（`idx status`，
   * 零模型调用），有漂移就记一笔；**同一个漂移数只记一次**，否则每回合一条会把日志刷满。
   *
   * @param root - 项目根。
   */
  async function noteManualDrift(root) {
    const state = stateOf(root);
    const res = await cli.status(root);
    if (res?.ok !== true) return;
    const drift = countDrift(res.data);
    if (drift === 0) {
      state.lastNotedDrift = undefined;
      return;
    }
    if (state.lastNotedDrift === drift) return;
    state.lastNotedDrift = drift;
    note({
      root, kind: 'drift', ok: true, source: 'auto', files: drift,
      text: `检测到漂移 ${drift} 个（仅工具模式，不会自动同步）`,
    });
  }

  /**
   * 降级只在**从没降级到降级**的那一刻记一笔：之后每回合都记会把面板刷满。
   *
   * @param root - 项目根。
   * @param before - 变之前的降级状态。
   * @param reason - 原因。
   */
  function noteDegrade(root, before, reason) {
    if (before !== false || stateOf(root).degraded !== true) return;
    note({ root, kind: 'note', ok: false, source: 'auto', text: `已降级（连续 ${DEGRADE_AFTER} 次没追上）：${reason}` });
  }

  /**
   * 忘掉一个根的运行态（面板删除工作区后调用）。
   *
   * 不删的话，将来重新添加同一个目录会继承旧的「已降级 / 上次错误」——用户会以为
   * 新加的工作区一进来就是坏的。账本不在这里：花费是历史事实，仍计入今日合计。
   *
   * @param root - 项目根。
   */
  function forget(root) {
    states.delete(root);
  }

  /** @param root - 项目根。 @returns 该根的可变状态（懒创建）。 */
  function stateOf(root) {
    let state = states.get(root);
    if (state === undefined) {
      state = {
        inflight: false,
        pending: false,
        deferred: 0,
        degraded: false,
        lastError: undefined,
        lastSyncAt: undefined,
        lastStatus: undefined,
        lastDrift: 0,
      };
      states.set(root, state);
    }
    return state;
  }

  /**
   * 一次回合结束的处理。
   *
   * @param root - 项目根（由调用方从 agent 推出）。
   * @returns `{ action, reason? }`——`action` 是 `skip`/`sync`/`deferred`/`degraded`。
   */
  async function noteTurnEnd(root) {
    const state = stateOf(root);
    // 锁必须**同步**取：任何 await 之后再置位都会让同一回合的两次调用都通过检查。
    if (state.inflight) {
      state.pending = true;
      return { action: 'deferred', reason: '已有同步在跑' };
    }
    state.inflight = true;

    // 与面板触发的同步互斥：两边各自管 inflight 会各跑一个 `idx sync` 写同一份
    // INDEX.md，钱花两遍、条目丢一半，所以这里再多一把共享锁（见 rootlock.js）。
    const gate = lock.tryAcquire(root, 'auto');
    if (!gate.ok) {
      state.inflight = false;
      return { action: 'deferred', reason: `已有${gate.owner}同步在跑` };
    }

    try {
      if (!cli.available()) return { action: 'skip', reason: 'idx 不可执行' };

      const { entry } = await store.read(root);
      if (entry.mode !== 'auto' || entry.autoSync !== true) {
        // 仅工具模式：不自动花钱，但"索引落后了"要让用户在日志里看得见。
        if (entry.mode === 'manual') await noteManualDrift(root);
        return { action: 'skip', reason: '未开启自动同步' };
      }

      const status = await cli.status(root);
      if (!status.ok) {
        state.lastError = status.error;
        return { action: 'skip', reason: status.error };
      }
      state.lastStatus = status.data.status;
      // 二进制过期的拦截放在花钱之前：旧版 idx（P9 之前的 40/55 口径）会把 F
      // 截成残句写进 INDEX.md，而 C0 路径会原样复用这些残句——自动同步每回合
      // 都跑，不拦就等于持续投毒。提示只在错误文案变化时记一次，别把日志刷满。
      const cap = checkCapabilities(status.meta);
      if (!cap.ok) {
        const reason = `自动同步已跳过：${cap.reason}`;
        if (state.lastError !== reason) {
          note({ root, kind: 'error', ok: false, source: 'auto', text: reason });
        }
        state.lastError = reason;
        return { action: 'skip', reason };
      }
      const drift = countDrift(status.data);
      state.lastDrift = drift;

      // 漂移归零 → 降级自行解除。索引可能被**别的路径**追平（面板手动同步、另一个
      // 会话、另一台机器提交了 INDEX.md），而插件原来只在 `catchUp` 里清降级，面板上
      // 却没有任何入口调它：卡片于是永远挂着"已降级 + 一个陈旧的漂移数"，用户点
      // 「同步」看到"0 个文件"完全对不上。一次 status 零模型调用，换掉这个僵局。
      if (drift === 0) {
        const wasDegraded = state.degraded;
        state.degraded = false;
        state.deferred = 0;
        state.lastError = undefined;
        if (wasDegraded) {
          note({ root, kind: 'note', ok: true, source: 'auto', text: '已解除降级：漂移已归零，不再需要手动同步' });
        }
        return { action: 'skip', reason: '无漂移' };
      }

      // 降级中且**这次仍然超上限**才算数：判据每回合重算，所以用户把上限调大、
      // 预算放宽之后，条件不再成立就往下走、恢复自动同步——"等你手动处理"指的就是
      // 这类改动。反之继续停手，一分钱不花（status 本身零成本）；原因按**当前**闸门
      // 重写一次，免得卡片上写着 20 而用户刚把它改成了 50。
      if (state.degraded && drift > entry.maxFilesPerTurn) {
        state.lastError = `漂移 ${drift} 个 > 本回合上限 ${entry.maxFilesPerTurn}`;
        return { action: 'degraded', reason: state.lastError };
      }

      // 追不平：本回合放弃，等下一次；连续多次就降级，不再自动花钱。
      if (drift > entry.maxFilesPerTurn) {
        const wasDegraded = state.degraded;
        state.deferred += 1;
        state.lastError = `漂移 ${drift} 个 > 本回合上限 ${entry.maxFilesPerTurn}`;
        if (state.deferred >= DEGRADE_AFTER) state.degraded = true;
        note({
          root, kind: 'drift', ok: false, source: 'auto', files: drift,
          text: `检测到漂移 ${drift} 个 > 单回合上限 ${entry.maxFilesPerTurn}，本回合未同步`,
        });
        noteDegrade(root, wasDegraded, state.lastError);
        return { action: state.degraded ? 'degraded' : 'deferred', reason: state.lastError };
      }

      const estimate = Math.round(drift * YUAN_PER_FILE * 1e6) / 1e6;
      const allowance = await budget.canSpend(root, entry.dailyBudgetYuan, estimate);
      if (!allowance.ok) {
        const wasDegraded = state.degraded;
        state.deferred += 1;
        state.lastError = `今日预算不够：已花 ¥${allowance.spent.toFixed(3)}，上限 ¥${entry.dailyBudgetYuan}`;
        if (state.deferred >= DEGRADE_AFTER) state.degraded = true;
        note({
          root, kind: 'drift', ok: false, source: 'auto', files: drift,
          text: `检测到漂移 ${drift} 个，今日预算不够（已花 ¥${allowance.spent.toFixed(3)} / 上限 ¥${entry.dailyBudgetYuan}），未同步`,
        });
        noteDegrade(root, wasDegraded, state.lastError);
        return { action: state.degraded ? 'degraded' : 'deferred', reason: state.lastError };
      }

      const credential = await resolveCredential(credentials);
      if (!credential.ok) {
        state.lastError = `自动同步已跳过：${credential.reason}`;
        note({ root, kind: 'error', ok: false, source: 'auto', text: state.lastError });
        return { action: 'skip', reason: state.lastError };
      }
      const result = await cli.sync(root, { keyEnv: credential.env });
      if (!result.ok) {
        state.lastError = `sync 失败（exit ${result.code}）：${result.text.trim().slice(0, 400)}`;
        note({ root, kind: 'error', ok: false, source: 'auto', text: state.lastError });
        return { action: 'skip', reason: state.lastError };
      }
      const yuan = estimateCostYuan(result.summary);
      await budget.record({ root, spendYuan: yuan, calls: result.summary.calls, files: drift });
      state.deferred = 0;
      state.degraded = false;
      state.lastError = undefined;
      state.lastSyncAt = new Date().toISOString();
      state.lastDrift = 0;
      note({
        root, kind: 'sync', ok: true, source: 'auto',
        files: drift, yuan, text: `自动同步 ${drift} 个文件、${result.summary.calls} 次调用`,
      });
      return { action: 'sync', reason: `同步 ${drift} 个文件，约 ¥${yuan.toFixed(4)}` };
    } catch (error) {
      state.lastError = String(error?.message ?? error);
      logger?.warn?.(`idx: 自动同步异常：${state.lastError}`);
      note({ root, kind: 'error', ok: false, source: 'auto', text: `自动同步异常：${state.lastError}` });
      return { action: 'skip', reason: state.lastError };
    } finally {
      lock.release(root, 'auto');
      state.inflight = false;
      if (state.pending) {
        state.pending = false;
        // 下一次回合再跑；这里不递归，避免事件风暴。
      }
    }
  }

  /**
   * 一次**手动**付费动作（面板「同步」/「建索引」）成功之后调用：卡片立刻回到正常态。
   *
   * 为什么放在这里而不是 rpc 层自己改字段：降级状态是本模块的私有映射，rpc 层拿不到；
   * 而"成功即解除降级"是同一条语义，两处各写一遍迟早分叉——这正是本次 bug 的形状：
   * 面板同步成功了、索引也追平了，卡片却还挂着上一次的"已降级 + 32 个漂移"。
   *
   * @param root - 项目根。
   */
  function settle(root) {
    reset(root);
    const state = stateOf(root);
    state.lastSyncAt = new Date().toISOString();
    state.lastDrift = 0;
  }

  /** 清掉降级与积压计数（面板"解除降级"语义）。 */
  function reset(root) {
    const state = stateOf(root);
    state.degraded = false;
    state.deferred = 0;
    state.lastError = undefined;
  }

  return { noteTurnEnd, stateOf, reset, settle, forget };
}
