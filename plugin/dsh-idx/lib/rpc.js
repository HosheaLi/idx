/**
 * 面板 RPC：host 方法表 + 同源路由注册。
 *
 * 通道形状照 `dsh-workspace-scope`：一条 `webServer` 上的 exact 路由
 * `POST /api/idx/rpc`，body 是 `{ method, args }`。
 *
 * **为什么不用 `connection.fetch.register`**：`webServer` 的 exact 表优先于
 * Connection 的 `/api` prefix 表，而 `connection` 就绪晚于本插件 apply。注册走
 * `webServer.register`，并显式声明 `auth: 'required'`，由宿主在路由查表后统一
 * 做来源与凭据准入。
 *
 * @module dsh-idx/rpc
 */

import { homedir } from 'node:os';
import { isAbsolute, join } from 'node:path';

import { resolveCredential } from './idxcli.js';
import { estimateCostYuan } from './budget.js';
import { createRootLock } from './rootlock.js';
import { assertSafeRoot, projectRootOf } from './scope.js';
import { removeStateDir } from './state.js';

/** RPC 路由路径（处于 Connection 的 `/api` 前缀之下）。 */
export const RPC_PATH = '/api/idx/rpc';

/** 请求体上限：面板只传短对象。 */
const MAX_BODY_BYTES = 64 * 1024;

/** 锁持有者 → 给用户看的名字（内部标识不该原样出现在面板上）。 */
const OWNER_LABEL = Object.freeze({
  auto: '回合末自动同步',
  sync: '面板同步',
  build: '建索引',
  remove: '删除工作区',
  rules: '改文件类型',
});

/** @param owner - 锁的持有者标识。 @returns 中文名。 */
function ownerLabel(owner) {
  return OWNER_LABEL[owner] ?? String(owner);
}

/**
 * 校验面板传来的项目根。
 * @param root - 原始值。
 * @returns 规范化路径。
 * @throws {Error} 不是绝对路径、或过宽时。
 */
function requireRoot(root) {
  if (typeof root !== 'string' || root === '' || !isAbsolute(root)) throw new Error('root 必须是绝对路径');
  const safe = assertSafeRoot(root);
  if (!safe.ok) throw new Error(safe.reason);
  return root;
}

/**
 * 创建方法表。
 *
 * @param params - 依赖。
 * @param params.ctx - 插件上下文。
 * @param params.store - 配置仓库。
 * @param params.cli - idx 调用器。
 * @param params.budget - 账本。
 * @param params.freshness - 同步器。
 * @param params.credentials - 凭据服务，或返回它的 getter（每次调用现取）。
 * @param params.onConfigChanged - 配置写盘后的回调（重绑 agent）。
 * @param params.logger - 日志器。
 * @param params.removeState - 删除本机状态目录的实现（测试注入；生产走 state.js）。
 * @returns 方法表。
 */
export function createRpcMethods({ ctx, store, cli, budget, freshness, credentials, onConfigChanged, logger, lock = createRootLock(), log, removeState = removeStateDir }) {
  /** 项目根 → 后台任务状态（建索引用）。 */
  const jobs = new Map();

  /**
   * 起一个后台任务（同一个根同时只允许一个）。
   * @param root - 项目根。
   * @param kind - `build` / `sync`。
   * @param body - 返回 `{ ok, text }` 的函数。
   * @returns `{ started, reason? }`。
   */
  function startJob(root, kind, body) {
    const existing = jobs.get(root);
    if (existing?.running === true) return { started: false, reason: '已有任务在跑' };
    // 与回合末的自动同步互斥（见 rootlock.js）：两边各跑一个 `idx sync` 会撞在
    // 同一个 INDEX.md 上，钱花两遍。
    const gate = lock.tryAcquire(root, kind);
    if (!gate.ok) return { started: false, reason: `已有任务在跑：${gate.owner}` };
    const record = { kind, running: true, startedAt: new Date().toISOString(), text: '', ok: false };
    jobs.set(root, record);
    void (async () => {
      try {
        const result = await body();
        record.ok = result.ok;
        record.text = result.text;
      } catch (error) {
        record.ok = false;
        record.text = String(error?.message ?? error);
        logger?.warn?.(`idx: 后台任务失败（${root}）：${record.text}`);
      } finally {
        lock.release(root, kind);
        record.running = false;
        record.finishedAt = new Date().toISOString();
      }
    })();
    return { started: true };
  }

  /**
   * 一次同步的完整流程（在后台任务里跑）：凭据 → `idx sync` → 记账。
   *
   * 记账放在这里而不是调用点：任务独立于 HTTP 请求存活，任何在请求生命周期里记账的
   * 写法都会在超时/断连时漏账。
   *
   * @param root - 项目根。
   * @returns `{ ok, text }`：`text` 直接显示在卡片上。
   */
  async function runSyncJob(root) {
    const credential = await resolveCredential(credentials);
    if (!credential.ok) {
      await note({ root, kind: 'error', ok: false, source: 'panel', text: `未开始：${credential.reason}` });
      return { ok: false, text: `未开始：${credential.reason}` };
    }
    const res = await cli.sync(root, { keyEnv: credential.env });
    if (!res.ok) {
      const text = `sync 失败（exit ${res.code}）：${res.text.slice(-600)}`;
      await note({ root, kind: 'error', ok: false, source: 'panel', text });
      return { ok: false, text };
    }
    const yuan = estimateCostYuan(res.summary);
    await budget.record({ root, spendYuan: yuan, calls: res.summary.calls, files: res.summary.changed });
    // 手动同步成功 = 用户已经"手动处理"了：清掉降级与旧的错误文案。否则卡片会一直
    // 挂着上一次的"已降级 + 32 个漂移"，紧接着下面这句"同步完成：0 个文件"，两个
    // 数字互相打架，用户只能以为同步没生效。
    freshness.settle(root);
    const text = res.summary.changed === 0
      ? '同步完成：索引已是最新（0 个文件需要更新、未调用模型）'
      : `同步完成：${res.summary.changed} 个文件、${res.summary.calls} 次模型调用，约 ¥${yuan.toFixed(4)}`;
    await note({ root, kind: 'sync', ok: true, source: 'panel', files: res.summary.changed, yuan, text });
    return { ok: true, text };
  }

  /**
   * 记"今日动态"（失败只告警，不影响任务结果）。
   *
   * @param entry - 日志条目。
   */
  async function note(entry) {
    try {
      await log?.append?.(entry);
    } catch (error) {
      logger?.warn?.(`idx: 记今日动态失败：${String(error?.message ?? error)}`);
    }
  }

  /**
   * 候选工作区：注册表里的 + 会话用过的 + 已配置的。
   * @returns 去重后的绝对路径数组。
   */
  function candidateRoots() {
    const out = new Set();
    try {
      for (const workspace of ctx.get('workspaceRegistry')?.list?.() ?? []) {
        if (typeof workspace?.path === 'string') out.add(projectRootOf(workspace.path));
      }
    } catch {
      /* 服务未就绪：忽略 */
    }
    try {
      for (const session of ctx.sessions?.list?.() ?? []) {
        const cwd = session?.header?.cwd;
        if (typeof cwd === 'string') out.add(projectRootOf(cwd));
      }
    } catch {
      /* 忽略 */
    }
    return [...out].filter((root) => assertSafeRoot(root).ok).sort();
  }

  /**
   * 写一个工作区的 patch（字段白名单由调用方给）。
   *
   * @param args - `{ root, patch }`。
   * @param allowed - 允许写的字段名。
   * @returns `{ ok, data }`。
   * @throws {Error} 参数非法或字段不在白名单里。
   */
  async function writeEntry(args, allowed) {
    const root = requireRoot(args?.root);
    const patch = args?.patch;
    if (patch === null || typeof patch !== 'object' || Array.isArray(patch)) throw new Error('patch 必须是对象');
    for (const key of Object.keys(patch)) {
      if (!allowed.includes(key)) throw new Error(`不认识的字段：${key}`);
    }
    if (Object.keys(patch).length === 0) throw new Error('patch 不能为空');
    const entry = await store.write(root, patch);
    onConfigChanged?.(root);
    return { ok: true, data: { root, entry } };
  }

  const methods = {
    /** 全部状态：配置（原始 + 生效）、运行态、二进制、今日花费。 */
    async state() {
      const doc = await store.readGlobal();
      const workspaces = await Promise.all(Object.entries(doc.workspaces ?? {}).map(async ([root, raw]) => {
        const runtime = freshness.stateOf(root);
        const { entry } = await store.read(root);
        return {
          root,
          raw,
          config: entry,
          spendToday: await budget.todayOf(root),
          runtime: {
            degraded: runtime.degraded === true,
            deferred: runtime.deferred ?? 0,
            lastError: runtime.lastError,
            lastSyncAt: runtime.lastSyncAt,
            lastStatus: runtime.lastStatus,
            lastDrift: runtime.lastDrift ?? 0,
          },
          job: jobs.get(root) ?? undefined,
          // 自动同步不产生 job，但占着同一把锁；面板据此禁用「删除」并说明原因。
          lockOwner: lock.ownerOf?.(root),
        };
      }));
      return {
        ok: true,
        data: {
          configPath: store.globalPath,
          bin: { path: cli.bin, available: cli.available() },
          workspaces,
          candidates: candidateRoots(),
          budgetToday: await budget.today(),
          logToday: await log?.today?.(),
          home: homedir(),
        },
      };
    },

    /** 候选工作区列表。 */
    async workspaces() {
      return { ok: true, data: { roots: candidateRoots() } };
    },

    /**
     * 写一个工作区的模式与开关。
     * @param args - `{ root, patch }`。
     */
    async setMode(args) {
      return writeEntry(args, ['mode', 'shared', 'autoSync', 'dailyBudgetYuan', 'maxFilesPerTurn']);
    },

    /**
     * 写一个工作区的花销闸门：每日上限、单回合文件上限。
     *
     * 与 {@link setMode} 同一个写盘路径，只是字段白名单更窄——面板的"预算"入口
     * 改错字段时就该被拒，而不是顺手把模式也改了。
     *
     * @param args - `{ root, patch }`。
     */
    async setLimits(args) {
      return writeEntry(args, ['dailyBudgetYuan', 'maxFilesPerTurn']);
    },

    /**
     * 读生效的覆盖规则（`idx rules --json`）。
     *
     * 永远 `ok:true`：读不出规则（二进制缺失 / 项目配置坏）也是面板要画的正常状态，
     * 随 data.error 返回；只有 root 非法才是 RPC 失败。
     *
     * @param args - `{ root }`。
     */
    async rules(args) {
      const root = requireRoot(args?.root);
      const res = await cli.rules(root);
      if (!res.ok) return { ok: true, data: { error: res.error, code: res.code } };
      return { ok: true, data: res.data };
    },

    /**
     * 改一个工作区的后缀白名单：写进**项目的** `<root>/.idx.toml`。
     *
     * 规则必须随项目走（I7′：同仓库在另一台机器上要能算出同一个 cov / src_id），
     * 所以这里不写 `settings/idx-index.json`。代价是它会改一个随仓库入库的文件——
     * 面板必须在写前让用户确认，并把"改完所有旧索引判过期"说清楚。
     *
     * 与同步/建索引互斥（`rules` 锁）：`idx sync` 在跑时它已经加载了旧规则，
     * 中途改文件会让这次同步的 cov 与落盘结果不一致。
     *
     * @param args - `{ root, extensions }`。
     * @returns `{ ok, data }`；data 是 idx rules --json 的 data（含 change）。
     * @throws {Error} 参数非法、有任务在跑、写盘失败时。
     */
    async setExtensions(args) {
      const root = requireRoot(args?.root);
      const extensions = args?.extensions;
      if (!Array.isArray(extensions) || extensions.length === 0) {
        throw new Error('extensions 必须是非空的字符串数组');
      }
      if (extensions.length > 200) throw new Error('后缀太多了：一次最多 200 个');
      for (const ext of extensions) {
        if (typeof ext !== 'string' || !/^\.?[A-Za-z0-9][A-Za-z0-9_+-]*$/.test(ext)) {
          throw new Error(`后缀不合法：${String(ext)}（只允许字母、数字、下划线、加号、连字符）`);
        }
      }
      if (jobs.get(root)?.running === true) throw new Error('这个工作区有任务在跑，等它结束再改文件类型');
      const gate = lock.tryAcquire(root, 'rules');
      if (!gate.ok) throw new Error(`有任务在跑（${ownerLabel(gate.owner)}），等它结束再改文件类型`);
      try {
        const res = await cli.setExtensions(root, extensions);
        if (!res.ok) throw new Error(res.error);
        return { ok: true, data: res.data };
      } finally {
        lock.release(root, 'rules');
      }
    },

    /**
     * 跑一次 `idx status --json`。
     * @param args - `{ root }`。
     */
    async status(args) {
      const root = requireRoot(args?.root);
      const res = await cli.status(root);
      // 永远 `ok:true`：「未建立索引」「判不了」都是**正常答案**，随 data 返回，
      // 让面板画出对应状态；只有参数非法（requireRoot 抛错）才是 RPC 失败。
      if (!res.ok) return { ok: true, data: { error: res.error, code: res.code } };
      const drift = (res.data.stale?.length ?? 0) + (res.data.missing?.length ?? 0);
      // 面板上的「检测」也是一次"看见了漂移"：记进日志，这样"漂移攒着没同步"有据可查。
      if (drift > 0) {
        await note({ root, kind: 'drift', ok: true, source: 'panel', files: drift, text: `检测：漂移 ${drift} 个（未同步）` });
      }
      return {
        ok: true,
        data: {
          status: res.data.status,
          srcKind: res.data.src_kind,
          drift,
          // 覆盖规则指纹与"后缀非白名单"分布：面板的「文件类型」选择器靠它们
          // 判断"这次改规则会不会让索引过期"以及"检测到哪些未索引的后缀"。
          cov: res.data.cov,
          excluded: res.data.excluded,
        },
      };
    },

    /**
     * 面板按钮触发的同步：**起后台任务、立刻返回**。
     *
     * 为什么不在这里 await：51 个文件要跑两分钟以上，HTTP 请求先超时，面板只看到
     * "RPC 超时"，而子进程仍在后台烧钱、结果也没人记账。任务状态走 `job` 轮询，
     * 卡片上显示"同步中 / 完成 + 花费"。
     *
     * 它同时是**解除降级**的入口：用户手动点下去就是"我要花这笔钱追上"，成功之后
     * 由 `freshness.settle` 把降级与错误文案一起清掉。原先另有一个 `catchUp` 方法，
     * 但面板上没有任何按钮调它，于是"已降级"成了只能靠重启解除的死状态。
     *
     * @param args - `{ root }`。
     */
    async syncNow(args) {
      const root = requireRoot(args?.root);
      return { ok: true, data: startJob(root, 'sync', () => runSyncJob(root)) };
    },

    /**
     * 后台建索引（首次）。
     * @param args - `{ root }`。
     */
    async build(args) {
      const root = requireRoot(args?.root);
      return {
        ok: true,
        data: startJob(root, 'build', async () => {
          const credential = await resolveCredential(credentials);
          if (!credential.ok) {
            await note({ root, kind: 'error', ok: false, source: 'panel', text: `建索引未开始：${credential.reason}` });
            return { ok: false, text: credential.reason };
          }
          const res = await cli.build(root, { keyEnv: credential.env });
          if (res.ok) freshness.settle(root); // 全量重做之后新鲜度必然归零，同样要解除降级
          await note({
            root, kind: 'build', ok: res.ok, source: 'panel',
            text: res.ok ? `建索引完成：${res.summary?.changed ?? '?'} 个文件` : `建索引失败（exit ${res.code}）`,
          });
          return { ok: res.ok, text: `${res.text.slice(-4000)}` };
        }),
      };
    },

    /**
     * 删除一个工作区：先摘配置，再清本机状态缓存。
     *
     * 范围（与 `idx repos rm` 同一条责任边界）：
     * - 删 `settings/idx-index.json` 里的这条工作区 —— 面板不再列出、agent 不再注册；
     * - 删本机状态目录（stat 缓存 / rejected / retired）—— 丢的只是速度与墓碑；
     * - **不删** `INDEX.md` / `.idx.toml` / 钩子 —— 它们随项目入库，设置页不该
     *   销毁版本控制里的文件；
     * - **不删** `~/.cache/idx` —— 内容寻址缓存跨仓库共享，没有"仓库"维度。
     *
     * 有任务在跑时拒绝：删掉状态目录的同时 `idx sync` 还在写它，结果是半边文件。
     * 锁在入口**同步**取，与自动同步 / 面板同步互斥（见 rootlock.js）。
     *
     * @param args - `{ root }`。
     * @returns `{ ok, data: { root, removed, state } }`。
     * @throws {Error} root 非法、有任务在跑、配置文件坏时。
     */
    async removeWorkspace(args) {
      const root = requireRoot(args?.root);
      if (jobs.get(root)?.running === true) throw new Error('这个工作区有任务在跑，等它结束再删除');
      const gate = lock.tryAcquire(root, 'remove');
      if (!gate.ok) throw new Error(`有任务在跑（${ownerLabel(gate.owner)}），等它结束再删除`);
      try {
        const result = await store.remove(root);
        if (result.removed !== true) {
          return { ok: true, data: { root, removed: false, state: { removed: false, reason: '这个工作区不在面板配置里' } } };
        }
        freshness.forget?.(root);
        jobs.delete(root);
        onConfigChanged?.(root);
        // 状态清理是 best-effort：配置已经摘掉，缓存删不掉只是留下一个无关目录，
        // 不该把一次成功的"删除工作区"变成失败。
        let state;
        try {
          state = await removeState(root);
        } catch (error) {
          state = { removed: false, reason: String(error?.message ?? error) };
        }
        // 删掉全局清单里的键**不等于**关掉它：生效模式 = 全局 defaultMode 叠项目层
        // `.dsh/idx.json`。项目层还写着 mode=auto/manual 时，工具与自动同步仍会生效，
        // 而面板已经不列出这个工作区（用户失去关闭入口）。如实回报，让面板把话说明白。
        let effectiveMode = 'off';
        let source = 'default';
        let projectPath;
        let effectiveModeUnknown = false;
        try {
          const merged = await store.read(root);
          effectiveMode = merged.entry.mode;
          // 归因要精确到"项目层是否显式写了 mode"：只写了预算的项目文件不是
          // mode 的来源，指错文件会让用户改了半天也不生效。
          source = merged.sources.projectMode !== undefined ? 'project' : 'default';
          projectPath = merged.sources.project;
        } catch (error) {
          effectiveModeUnknown = true;
          logger?.warn?.(`idx: 删除后读取生效模式失败（${root}）：${String(error?.message ?? error)}`);
        }
        return {
          ok: true,
          data: {
            root, removed: true, state, effectiveMode, source, projectPath,
            effectiveModeUnknown, globalPath: store.globalPath,
          },
        };
      } finally {
        lock.release(root, 'remove');
      }
    },

    /**
     * 后台任务状态。
     * @param args - `{ root }`。
     */
    async job(args) {
      const root = requireRoot(args?.root);
      return { ok: true, data: jobs.get(root) ?? { running: false } };
    },
  };

  return methods;
}

/**
 * 注册路由（早注册、逐请求鉴权）。
 *
 * @param params - 依赖。
 * @param params.ctx - 插件上下文。
 * @param params.methods - {@link createRpcMethods} 的结果。
 * @param params.logger - 日志器。
 * @returns 注销函数。
 */
export function registerRpcSurface({ ctx, methods, logger }) {
  let attached = false;
  let dispose;

  /**
   * 处理一条 RPC 请求。
   * @param request - 已构造的 Request。
   * @returns Response。
   */
  async function handle(request) {
    let payload;
    try {
      payload = await request.json();
    } catch {
      return Response.json({ ok: false, error: 'body 不是合法 JSON' }, { status: 400 });
    }
    const method = payload?.method;
    const args = payload?.args ?? {};
    // Object.hasOwn：`methods` 是普通对象，`constructor`/`toString` 这类原型属性
    // 也是"函数"，直接 `methods[method]` 会把它们当成 RPC 方法执行。
    const handler = typeof method === 'string' && Object.hasOwn(methods, method) ? methods[method] : undefined;
    if (typeof handler !== 'function') {
      return Response.json({ ok: false, error: `未知方法：${String(method)}` }, { status: 404 });
    }
    try {
      const result = await handler(args);
      return Response.json(result ?? { ok: true, data: null });
    } catch (error) {
      return Response.json({ ok: false, error: String(error?.message ?? error) }, { status: 400 });
    }
  }

  function register() {
    if (attached) return;
    const webServer = ctx.get('webServer') ?? ctx.get('httpServer');
    if (webServer === undefined || typeof webServer.register !== 'function') return;
    const remove = webServer.register({
      kind: 'exact',
      path: RPC_PATH,
      auth: 'required',
      handler: async (req, res) => {
        try {
          if ((req.method ?? '').toUpperCase() !== 'POST') {
            res.writeHead(405);
            res.end();
            return;
          }
          const chunks = [];
          let size = 0;
          for await (const chunk of req) {
            size += chunk.length;
            if (size > MAX_BODY_BYTES) {
              res.writeHead(413);
              res.end();
              return;
            }
            chunks.push(chunk);
          }
          const url = new URL(req.url ?? RPC_PATH, 'http://dsh.internal');
          const headers = Object.fromEntries(Object.entries(req.headers).filter(([, value]) => typeof value === 'string'));
          const request = new Request(url, { method: 'POST', headers, body: Buffer.concat(chunks) });
          const response = await handle(request);
          res.writeHead(response.status, Object.fromEntries(response.headers.entries()));
          res.end(await response.text());
        } catch (error) {
          logger?.warn?.(`idx: 面板请求处理失败：${String(error?.message ?? error)}`);
          try {
            res.writeHead(500);
            res.end('internal error');
          } catch {
            /* 响应已经开始 */
          }
        }
      },
    });
    dispose = remove;
    attached = true;
  }

  function safeRegister() {
    try {
      register();
    } catch (error) {
      logger?.warn?.(`idx: 注册面板路由失败：${String(error?.message ?? error)}`);
    }
  }

  safeRegister();
  if (!attached) {
    ctx.on('internal/service', (serviceName) => {
      if (serviceName === 'webServer' || serviceName === 'httpServer') safeRegister();
    });
  }

  return () => {
    try {
      dispose?.();
    } catch {
      /* 已经撤掉 */
    }
    attached = false;
  };
}
