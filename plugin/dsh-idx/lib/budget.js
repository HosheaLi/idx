/**
 * 每日花费账：估算 + 落盘。
 *
 * 为什么是**估算**：DeepSeek 的账单分峰谷、分缓存命中，而 `idx sync` 的汇总行只给
 * "tokens 输入/输出"两个总数。用未命中价（1 元/M 输入、4 元/M 输出）折算得到的是
 * **上界**——预算守卫要的是"别花超"，上界正好合适。口径来源见
 * `idx` 仓库的 `docs/METRICS.md §4` 与 `dsh-cost-meter` 的价目表。
 *
 * 为什么**按工作区**记账（v2）：面板上的上限是"这个工作区每天最多花多少"，
 * 若拿全工作区合计去比，谁先同步谁就把别人的额度吃掉——上限就不再是上限。
 * v1 的账（无 `byRoot`）读进来按"只知合计、不知归属"处理：合计照常展示，
 * 分工作区从零起算，不回填假数据。
 *
 * @module dsh-idx/budget
 */

import { mkdir, readFile, rename, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { homedir } from 'node:os';

/** 每百万 token 的上界单价（元）。 */
export const PRICE_PER_MTOK = Object.freeze({ input: 1, output: 4 });

/** 账本格式版本：v2 起按工作区分账。 */
export const BUDGET_VERSION = 2;

/** 保留最近多少天的账。 */
const KEEP_DAYS = 30;

/**
 * 由 token 数折算上界花费。
 *
 * @param tokensIn - 输入 token（含缓存命中）。
 * @param tokensOut - 输出 token。
 * @returns 元（保留 6 位小数，避免浮点噪音累积）。
 */
export function estimateCostYuan({ tokensIn = 0, tokensOut = 0 } = {}) {
  const yuan = (tokensIn / 1_000_000) * PRICE_PER_MTOK.input + (tokensOut / 1_000_000) * PRICE_PER_MTOK.output;
  return Math.round(yuan * 1e6) / 1e6;
}

/**
 * 把一天的账（合计 + 分工作区）折成固定形状。
 *
 * @param raw - 原始日账（可能缺字段、可能是 v1 的旧形状）。
 * @returns `{ spendYuan, calls, files, byRoot }`。
 */
function normalizeDay(raw) {
  const total = raw ?? {};
  const byRoot = {};
  const source = total.byRoot !== null && typeof total.byRoot === 'object' ? total.byRoot : {};
  for (const [root, value] of Object.entries(source)) {
    if (value === null || typeof value !== 'object') continue;
    byRoot[root] = {
      spendYuan: Number.isFinite(value.spendYuan) ? value.spendYuan : 0,
      calls: Number.isFinite(value.calls) ? value.calls : 0,
      files: Number.isFinite(value.files) ? value.files : 0,
    };
  }
  return {
    spendYuan: Number.isFinite(total.spendYuan) ? total.spendYuan : 0,
    calls: Number.isFinite(total.calls) ? total.calls : 0,
    files: Number.isFinite(total.files) ? total.files : 0,
    byRoot,
  };
}

/**
 * 创建账本。
 *
 * @param options - 依赖。
 * @param options.dshHome - `$DSH_HOME`。
 * @param options.logger - 日志器。
 * @param options.now - 取当前时间（测试注入）。
 * @returns `{ path, today, todayOf, canSpend, record, snapshot }`。
 */
export function createBudget({ dshHome, logger, now = () => new Date() } = {}) {
  const home = dshHome ?? process.env.DSH_HOME ?? join(homedir(), '.dsh');
  const path = join(home, 'settings', 'idx-budget.json');

  /**
   * 串行化读-改-写。
   *
   * 两个工作区在相近时刻同步（多会话同时结束回合）时，`record` 会并发地
   * "读整份账本 → 改自己那行 → 写回"，后写覆盖先写就丢一笔钱——而账本是
   * "别花超"的唯一依据，丢账等于允许超支。串行队列让每次读改写互斥。
   */
  let queue = Promise.resolve();
  /** 临时文件名计数：同一进程内并发写不再撞同一个 `.tmp`（撞了会 rename ENOENT）。 */
  let tmpSeq = 0;

  /** @returns `YYYY-MM-DD`（本地时区）。 */
  function dayKey(date = now()) {
    const y = date.getFullYear();
    const m = String(date.getMonth() + 1).padStart(2, '0');
    const d = String(date.getDate()).padStart(2, '0');
    return `${y}-${m}-${d}`;
  }

  async function load() {
    try {
      const text = await readFile(path, 'utf8');
      const doc = JSON.parse(text);
      if (doc !== null && typeof doc === 'object' && doc.days !== null && typeof doc.days === 'object') return doc;
    } catch (error) {
      if (error?.code !== 'ENOENT') {
        logger?.warn?.(`idx: 读取花费账失败（按空账处理）：${String(error?.message ?? error)}`);
      }
    }
    return { version: BUDGET_VERSION, days: {} };
  }

  /**
   * 今日合计（工具栏显示用）。
   * @returns `{ spendYuan, calls, files }`。
   */
  async function today() {
    const doc = await load();
    const { spendYuan, calls, files } = normalizeDay(doc.days[dayKey()]);
    return { spendYuan, calls, files };
  }

  /**
   * 某个工作区今日的花费。
   *
   * @param root - 项目根（已规范化）。
   * @returns `{ spendYuan, calls, files }`。
   */
  async function todayOf(root) {
    const doc = await load();
    const { byRoot } = normalizeDay(doc.days[dayKey()]);
    return byRoot[root] ?? { spendYuan: 0, calls: 0, files: 0 };
  }

  /**
   * 这个工作区今天还能不能花这笔钱。
   *
   * @param root - 项目根。
   * @param limitYuan - 该工作区的当日上限。
   * @param estimateYuan - 本次预估。
   * @returns `{ ok, spent, remaining }`。
   */
  async function canSpend(root, limitYuan, estimateYuan) {
    const spent = (await todayOf(root)).spendYuan;
    const remaining = Math.max(0, limitYuan - spent);
    return { ok: estimateYuan <= remaining, spent, remaining };
  }

  /**
   * 记账（原子写，保留最近 30 天）。
   *
   * 读-改-写走串行队列（见 `queue` 的注释）：并发调用不再互相覆盖。
   *
   * @param delta - `{ root, spendYuan, calls, files }`；`root` 缺省时只记合计（v1 兼容）。
   * @returns 当天的合计账。
   */
  function record(delta = {}) {
    const run = () => recordOnce(delta);
    queue = queue.then(run, run);
    return queue;
  }

  /** record 的实际实现：每次只处理一笔，由 {@link record} 串行调用。 */
  async function recordOnce({ root, spendYuan = 0, calls = 0, files = 0 } = {}) {
    const doc = await load();
    const key = dayKey();
    const day = normalizeDay(doc.days[key]);
    day.spendYuan = Math.round((day.spendYuan + spendYuan) * 1e6) / 1e6;
    day.calls += calls;
    day.files += files;
    if (typeof root === 'string' && root !== '') {
      const current = day.byRoot[root] ?? { spendYuan: 0, calls: 0, files: 0 };
      day.byRoot[root] = {
        spendYuan: Math.round((current.spendYuan + spendYuan) * 1e6) / 1e6,
        calls: current.calls + calls,
        files: current.files + files,
      };
    }
    doc.days[key] = day;
    const keys = Object.keys(doc.days).sort();
    for (const stale of keys.slice(0, Math.max(0, keys.length - KEEP_DAYS))) delete doc.days[stale];
    doc.version = BUDGET_VERSION;
    await mkdir(dirname(path), { recursive: true });
    tmpSeq += 1;
    const tmp = `${path}.${process.pid}.${tmpSeq}.tmp`;
    await writeFile(tmp, `${JSON.stringify(doc, null, 2)}\n`, 'utf8');
    await rename(tmp, path);
    const { spendYuan: totalYuan, calls: totalCalls, files: totalFiles } = day;
    return { spendYuan: totalYuan, calls: totalCalls, files: totalFiles };
  }

  /** @returns 全部账目（面板用）。 */
  async function snapshot() {
    return load();
  }

  return { path, today, todayOf, canSpend, record, snapshot };
}
