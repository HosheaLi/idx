/**
 * 每日花费账：估算 + 落盘。
 *
 * 为什么是**估算**：DeepSeek 的账单分峰谷、分缓存命中，而 `idx sync` 的汇总行只给
 * "tokens 输入/输出"两个总数。用未命中价（1 元/M 输入、4 元/M 输出）折算得到的是
 * **上界**——预算守卫要的是"别花超"，上界正好合适。口径来源见
 * `idx` 仓库的 `docs/METRICS.md §4` 与 `dsh-cost-meter` 的价目表。
 *
 * @module dsh-idx/budget
 */

import { mkdir, readFile, rename, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { homedir } from 'node:os';

/** 每百万 token 的上界单价（元）。 */
export const PRICE_PER_MTOK = Object.freeze({ input: 1, output: 4 });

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
 * 创建账本。
 *
 * @param options - 依赖。
 * @param options.dshHome - `$DSH_HOME`。
 * @param options.logger - 日志器。
 * @param options.now - 取当前时间（测试注入）。
 * @returns `{ path, today, canSpend, record, snapshot }`。
 */
export function createBudget({ dshHome, logger, now = () => new Date() } = {}) {
  const home = dshHome ?? process.env.DSH_HOME ?? join(homedir(), '.dsh');
  const path = join(home, 'settings', 'idx-budget.json');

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
    return { version: 1, days: {} };
  }

  /**
   * 今日账目。
   * @returns `{ spendYuan, calls, files }`。
   */
  async function today() {
    const doc = await load();
    const entry = doc.days[dayKey()] ?? {};
    return { spendYuan: entry.spendYuan ?? 0, calls: entry.calls ?? 0, files: entry.files ?? 0 };
  }

  /**
   * 还能不能花这笔钱。
   *
   * @param limitYuan - 当日上限。
   * @param estimateYuan - 本次预估。
   * @returns `{ ok, spent, remaining }`。
   */
  async function canSpend(limitYuan, estimateYuan) {
    const spent = (await today()).spendYuan;
    const remaining = Math.max(0, limitYuan - spent);
    return { ok: estimateYuan <= remaining, spent, remaining };
  }

  /**
   * 记账（原子写，保留最近 30 天）。
   *
   * @param delta - `{ spendYuan, calls, files }`。
   */
  async function record({ spendYuan = 0, calls = 0, files = 0 } = {}) {
    const doc = await load();
    const key = dayKey();
    const entry = doc.days[key] ?? { spendYuan: 0, calls: 0, files: 0 };
    doc.days[key] = {
      spendYuan: Math.round((entry.spendYuan + spendYuan) * 1e6) / 1e6,
      calls: entry.calls + calls,
      files: entry.files + files,
    };
    const keys = Object.keys(doc.days).sort();
    for (const stale of keys.slice(0, Math.max(0, keys.length - KEEP_DAYS))) delete doc.days[stale];
    doc.version = 1;
    await mkdir(dirname(path), { recursive: true });
    const tmp = `${path}.${process.pid}.tmp`;
    await writeFile(tmp, `${JSON.stringify(doc, null, 2)}\n`, 'utf8');
    await rename(tmp, path);
    return doc.days[key];
  }

  /** @returns 全部账目（面板用）。 */
  async function snapshot() {
    return load();
  }

  return { path, today, canSpend, record, snapshot };
}
