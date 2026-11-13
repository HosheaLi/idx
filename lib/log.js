/**
 * 今日索引动态：一个跨工作区共用的**当天**日志。
 *
 * 三条约束：
 * 1. **只留当天**：文件里就一天的量，跨日第一次写入直接重置——不做保留期，
 *    也就不需要清理任务；面板问"今天建了多少"时，答案天然是全的。
 * 2. **不占内存**：内存里最多 {@link MAX_ENTRIES} 条（约 30KB），写盘也是这个上界；
 *    超出的从头部丢，保留最近的。
 * 3. **一个日志**：所有工作区写同一份 `settings/idx-log.json`，每条带 `root`，
 *    面板按时间倒序展示——用户要的是"今天这台机器上索引都发生了什么"。
 *
 * 并发：自动同步与面板任务可能同时写入，所以追加走**串行队列**（一次一个读-改-写），
 * 避免后写覆盖先写。
 *
 * @module dsh-idx/log
 */

import { mkdir, readFile, rename, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { homedir } from 'node:os';

/** 内存/文件里最多留多少条。 */
export const MAX_ENTRIES = 120;

/** 允许的条目类型。 */
export const LOG_KINDS = Object.freeze(['build', 'sync', 'error', 'note']);

/** 日志文件格式版本。 */
const LOG_VERSION = 1;

/**
 * 本地时区的日期键。
 *
 * @param date - 时间。
 * @returns `YYYY-MM-DD`。
 */
function dayKey(date) {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

/**
 * 把任意输入折成一条合法条目（字段缺失按最保守的值）。
 *
 * @param raw - 原始条目。
 * @param at - 追加时刻（ISO 字符串）。
 * @returns 规范化条目。
 */
function normalizeEntry(raw, at) {
  const value = raw ?? {};
  const kind = LOG_KINDS.includes(value.kind) ? value.kind : 'note';
  const entry = {
    at: typeof value.at === 'string' && value.at !== '' ? value.at : at,
    root: typeof value.root === 'string' ? value.root : '',
    kind,
    ok: value.ok !== false,
    text: typeof value.text === 'string' ? value.text.slice(0, 300) : '',
  };
  if (typeof value.source === 'string' && value.source !== '') entry.source = value.source;
  if (typeof value.files === 'number' && Number.isFinite(value.files)) entry.files = value.files;
  if (typeof value.yuan === 'number' && Number.isFinite(value.yuan)) entry.yuan = value.yuan;
  return entry;
}

/**
 * 创建今日动态日志。
 *
 * @param options - 依赖。
 * @param options.dshHome - `$DSH_HOME`。
 * @param options.logger - 日志器（只用到 `.warn`）。
 * @param options.now - 取当前时间（测试注入）。
 * @returns `{ path, append, today, reset }`。
 */
export function createIndexLog({ dshHome, logger, now = () => new Date() } = {}) {
  const home = dshHome ?? process.env.DSH_HOME ?? join(homedir(), '.dsh');
  const path = join(home, 'settings', 'idx-log.json');

  /** 内存副本：`{ day, entries }`，读一次后常驻。 */
  let state;
  /** 串行化写入：每次追加都排在上一笔之后。 */
  let queue = Promise.resolve();

  /**
   * 读盘（只读一次）。
   *
   * @returns `{ day, entries }`。
   */
  async function load() {
    if (state !== undefined) return state;
    let doc;
    try {
      doc = JSON.parse(await readFile(path, 'utf8'));
    } catch (error) {
      if (error?.code !== 'ENOENT') {
        logger?.warn?.(`idx: 读取今日动态失败（按空处理）：${String(error?.message ?? error)}`);
      }
    }
    const entries = Array.isArray(doc?.entries) ? doc.entries.map((item) => normalizeEntry(item, '')) : [];
    state = { day: typeof doc?.day === 'string' ? doc.day : dayKey(now()), entries: entries.slice(-MAX_ENTRIES) };
    return state;
  }

  /**
   * 把当前内存副本写盘（原子替换）。
   *
   * @param value - `{ day, entries }`。
   */
  async function persist(value) {
    await mkdir(dirname(path), { recursive: true });
    const tmp = `${path}.${process.pid}.tmp`;
    const doc = { version: LOG_VERSION, day: value.day, entries: value.entries };
    await writeFile(tmp, `${JSON.stringify(doc, null, 2)}\n`, 'utf8');
    await rename(tmp, path);
  }

  /**
   * 追加一条。
   *
   * @param entry - `{ root, kind, ok, text, source?, files?, yuan? }`。
   * @returns 追加后的 `{ day, entries }`。
   */
  async function append(entry) {
    const run = async () => {
      const current = await load();
      const day = dayKey(now());
      // 跨日：当天的日志只留当天，第一次写入就换新的一天。
      const entries = current.day === day ? current.entries.slice() : [];
      entries.push(normalizeEntry(entry, now().toISOString()));
      const trimmed = entries.slice(-MAX_ENTRIES);
      state = { day, entries: trimmed };
      try {
        await persist(state);
      } catch (error) {
        // 写盘失败不该打断同步：内存里仍是最新，面板本轮还能看到。
        logger?.warn?.(`idx: 写今日动态失败：${String(error?.message ?? error)}`);
      }
      return state;
    };
    queue = queue.then(run, run);
    return queue;
  }

  /**
   * 今日动态（只读，跨日返回空）。
   *
   * @returns `{ day, entries }`。
   */
  async function today() {
    const current = await load();
    const day = dayKey(now());
    if (current.day !== day) return { day, entries: [] };
    return { day, entries: current.entries.slice(-MAX_ENTRIES) };
  }

  /** 丢掉内存副本（测试与配置切换用）。 */
  function reset() {
    state = undefined;
    queue = Promise.resolve();
  }

  return { path, append, today, reset };
}
