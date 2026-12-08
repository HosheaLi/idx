/**
 * 读工具结果里的一行索引提示。
 *
 * 起因：实测（2026-11-13，P01 仓库）索引建立后 3 个会话 30 次 `read`、
 * `idx_read` 调用 **0 次**——模型把 idx 当"进门先看一眼的闸门"，不当读取通道。
 * 系统提示里那段说明压不住"要看代码就 read"的习惯，所以这里在**模型已经决定读
 * 原文的那一刻**补一句"这个文件另有条目"，把选择权还给模型。
 *
 * 四条不变量：
 * 1. **只追加、不改变语义**：不动 `isError`、不删内容、不替换 `value`。
 * 2. **零模型调用**：只读本地 `INDEX.md`（按 mtime 缓存）与 `idx status`
 *    （60s 缓存，`idx status` 本身不花钱）。
 * 3. **不刷屏**：每个 agent 每个文件最多提示一次，每 agent 上限 {@link HINT_CAP} 条。
 * 4. **绝不打断读取**：任何异常只记日志，原样返回下游 decision。
 *
 * @module dsh-idx/hint
 */

import { readFile, stat } from 'node:fs/promises';
import { join, isAbsolute, normalize } from 'node:path';

/** 每个 agent 最多提示多少次（一场会话里够用，又不至于变成噪音）。 */
export const HINT_CAP = 12;

/** `idx status` 结果的缓存时长：一次 80ms 的子进程，别按读次数放大。 */
export const STATUS_TTL_MS = 60_000;

/** 提示行的固定前缀，便于日志与测试断言。 */
export const HINT_PREFIX = '[idx]';

/** 索引条目行的形状：`## <相对路径> <12 位内容哈希>`。 */
const ENTRY_LINE = /^## (.+?) [0-9a-f]{12}$/;

/**
 * 索引快照文件的位置。
 *
 * @param root - 项目根。
 * @returns `INDEX.md` 的绝对路径。
 */
export function indexPathOf(root) {
  return join(root, 'INDEX.md');
}

/**
 * 从快照文本里取出"已索引文件"集合（绝对路径、规范化）。
 *
 * @param text - `INDEX.md` 全文。
 * @param root - 项目根，用于把相对路径还原成绝对路径。
 * @returns 绝对路径集合。
 */
export function parseIndexedPaths(text, root) {
  const paths = new Set();
  for (const raw of String(text ?? '').split('\n')) {
    const match = ENTRY_LINE.exec(raw.trim());
    if (match === null) continue;
    const relative = match[1];
    paths.add(isAbsolute(relative) ? normalize(relative) : normalize(join(root, relative)));
  }
  return paths;
}

/**
 * 把读工具的参数解析成绝对路径列表（`file_path` 是宿主的字段名）。
 *
 * @param args - 工具实参。
 * @param root - 项目根。
 * @returns 绝对路径数组（可能为空）。
 */
export function readTargetsOf(args, root) {
  const raw = args?.file_path ?? args?.filePath ?? args?.path;
  const list = Array.isArray(raw) ? raw : [raw];
  const out = [];
  for (const item of list) {
    if (typeof item !== 'string' || item === '') continue;
    out.push(isAbsolute(item) ? normalize(item) : normalize(join(root, item)));
  }
  return out;
}

/**
 * 追加提示文字时的块合并：相邻文本块合成一块，避免多花钱的 framing。
 *
 * @param content - 结果内容块数组。
 * @param text - 要追加的文本。
 * @returns 新的内容块数组。
 */
export function appendTextBlock(content, text) {
  const blocks = Array.isArray(content) ? content.map((block) => (block?.type === 'text' ? { ...block } : block)) : [];
  const last = blocks.at(-1);
  if (last?.type === 'text') {
    last.text = `${last.text ?? ''}${text}`;
    return blocks;
  }
  blocks.push({ type: 'text', text });
  return blocks;
}

/**
 * 生成提示正文（不含换行）。
 *
 * @param params - 依赖。
 * @param params.status - `CLEAN` / `STALE` / `undefined`（未知）。
 * @param params.drift - 漂移文件数（`STALE` 时有意义）。
 * @returns 一行提示。
 */
export function buildHintText({ status, drift } = {}) {
  if (status === 'STALE') {
    const count = typeof drift === 'number' && drift > 0 ? `（漂移 ${drift} 个）` : '';
    return `${HINT_PREFIX} 该文件在索引内，但索引 STALE${count}：条目可能过期，只想知道职责/约束时用 idx_read，读完仍须核对原文。`;
  }
  if (status === 'CLEAN') {
    return `${HINT_PREFIX} 该文件已有索引条目：只要知道"它干什么、有哪些约束"就用 idx_read 取条目（约 400 字/文件），比通读原文便宜一个数量级；动手改再看原文。`;
  }
  return `${HINT_PREFIX} 该文件在索引内（新鲜度未知）：先用 idx_read 取条目，它第一行就是新鲜度裁决。`;
}

/**
 * 创建读工具的后置提示器。
 *
 * @param params - 依赖。
 * @param params.binder - agent 绑定器（只用到 `rootOfAgent`）。
 * @param params.store - 配置仓库。
 * @param params.cli - idx 调用器（只用到 `status`）。
 * @param params.logger - 日志器。
 * @param params.cap - 每 agent 提示上限。
 * @param params.now - 时钟（测试注入）。
 * @param params.readFileImpl - 读文件实现（测试注入）。
 * @param params.statImpl - 取文件状态实现（测试注入）。
 * @returns `{ postExecute, clear }`。
 */
export function createReadHint({
  binder,
  store,
  cli,
  logger,
  cap = HINT_CAP,
  now = () => Date.now(),
  readFileImpl = readFile,
  statImpl = stat,
} = {}) {
  /** root → `{ mtimeMs, size, paths }`；`INDEX.md` 变了才重解析。 */
  const indexCache = new Map();
  /** root → `{ at, status, drift }`。 */
  const statusCache = new Map();
  /** agent → `{ root, seen:Set, count }`。 */
  const seenByAgent = new WeakMap();

  /**
   * 取某个根的"已索引文件"集合；没有快照就返回 `undefined`。
   *
   * @param root - 项目根。
   * @returns 绝对路径集合或 `undefined`。
   */
  async function indexedPathsOf(root) {
    const file = indexPathOf(root);
    let info;
    try {
      info = await statImpl(file);
    } catch {
      indexCache.delete(root);
      return undefined;
    }
    const cached = indexCache.get(root);
    if (cached !== undefined && cached.mtimeMs === info.mtimeMs && cached.size === info.size) return cached.paths;
    let text;
    try {
      text = await readFileImpl(file, 'utf8');
    } catch {
      return undefined;
    }
    const paths = parseIndexedPaths(text, root);
    indexCache.set(root, { mtimeMs: info.mtimeMs, size: info.size, paths });
    return paths;
  }

  /**
   * 取某个根的新鲜度（60s 缓存；失败按"未知"处理，不缓存错误太久）。
   *
   * @param root - 项目根。
   * @returns `{ status, drift }`。
   */
  async function freshnessOf(root) {
    const cached = statusCache.get(root);
    if (cached !== undefined && now() - cached.at < STATUS_TTL_MS) return cached;
    let value = { at: now(), status: undefined, drift: 0 };
    try {
      const res = await cli.status(root);
      if (res?.ok === true) {
        value = { at: now(), status: res.data?.status, drift: Array.isArray(res.data?.stale) ? res.data.stale.length : 0 };
      }
    } catch (error) {
      logger?.warn?.(`idx: 取新鲜度失败（${root}）：${String(error?.message ?? error)}`);
    }
    statusCache.set(root, value);
    return value;
  }

  /**
   * 取/建某 agent 的去重账本；根变了就重置。
   *
   * @param agent - agent 对象。
   * @param root - 当前项目根。
   * @returns `{ seen, count }`。
   */
  function ledgerOf(agent, root) {
    let ledger = seenByAgent.get(agent);
    if (ledger === undefined || ledger.root !== root) {
      ledger = { root, seen: new Set(), count: 0 };
      seenByAgent.set(agent, ledger);
    }
    return ledger;
  }

  /**
   * 真正的注入逻辑（异常由 {@link postExecute} 兜底）。
   *
   * @param exec - 工具执行对象。
   * @param result - 下游结果。
   * @param decision - 下游 decision。
   * @returns 可能被追加了提示的 decision。
   */
  async function inject(exec, result, decision) {
    if (decision?.kind !== 'accept') return decision;
    if (Object.hasOwn(decision ?? {}, 'value')) return decision;
    if (exec?.name !== 'read') return decision;
    if (result?.isError === true) return decision;

    const agent = exec?.agent;
    if (agent === undefined || agent === null) return decision;
    const root = binder?.rootOfAgent?.(agent);
    if (root === undefined) return decision;

    const { entry } = await store.read(root);
    if (entry?.mode === 'off') return decision;

    const targets = readTargetsOf(exec.arguments, root);
    if (targets.length === 0) return decision;

    const indexed = await indexedPathsOf(root);
    if (indexed === undefined) return decision;

    const ledger = ledgerOf(agent, root);
    if (ledger.count >= cap) return decision;
    const hit = targets.find((path) => indexed.has(path) && !ledger.seen.has(path));
    if (hit === undefined) return decision;

    const { status, drift } = await freshnessOf(root);
    ledger.seen.add(hit);
    ledger.count += 1;

    const content = appendTextBlock(decision.content ?? result?.content, `\n\n${buildHintText({ status, drift })}`);
    return { ...decision, kind: 'accept', content };
  }

  return {
    /**
     * `tools/post-execute` 监听器。
     *
     * @param exec - 工具执行对象。
     * @param result - 结果。
     * @param next - 下游 decision。
     * @returns decision。
     */
    async postExecute(exec, result, next) {
      const decision = await next();
      try {
        return await inject(exec, result, decision);
      } catch (error) {
        logger?.warn?.(`idx: 读取提示失败（${String(exec?.name)}）：${String(error?.message ?? error)}`);
        return decision;
      }
    },

    /** 清掉缓存（测试与配置切换用）。 */
    clear() {
      indexCache.clear();
      statusCache.clear();
    },
  };
}
