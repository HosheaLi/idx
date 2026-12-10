/**
 * dsh-idx 的配置层：全局默认 + 项目覆盖，两级合并。
 *
 * 两级文件（后者优先）：
 * - `$DSH_HOME/settings/idx-index.json` —— 面板**唯一**写入点，本机所有工作区的默认；
 * - `<项目根>/.dsh/idx.json` —— 项目级覆盖，随仓库提交，团队共享。
 *
 * 三条纪律（与 dsh-workspace-scope 同源，理由也相同）：
 * 1. **原子写**：`mkdir -p` → 写临时文件 → `rename`；半份文件比没有文件更糟。
 * 2. **不吞坏 JSON**：文件存在但不是合法 JSON 时**拒绝覆盖**并报错，绝不拿空配置
 *    盖掉用户手改的内容。
 * 3. **未知键原样保留**：版本升级/降级时，别人写的键不能因为本插件不认识就消失。
 *
 * @module dsh-idx/config
 */

import { mkdir, readFile, rename, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { homedir } from 'node:os';

import { normalizeRoot } from './scope.js';

/** 配置文件格式版本。形状变化时必须 +1，旧文件按版本迁移而不是猜。 */
export const CONFIG_VERSION = 1;

/** 三种模式：关闭 / 只给工具与提示 / 自动同步。 */
export const MODES = Object.freeze(['off', 'manual', 'auto']);

/**
 * 单个工作区的默认值。
 *
 * `shared:false` = 索引本机独享（自动同步会把它写进 `.git/info/exclude`）；
 * `shared:true`  = 索引随仓库走，只能配 git 后端，自动同步会被拒绝。
 */
export const DEFAULT_ENTRY = Object.freeze({
  mode: 'off',
  shared: false,
  autoSync: true,
  // 2026-12 上调：每天 5 元、单回合 100 个文件。原值 1 元 / 8 个在
  // 大仓库上会让自动同步长期追不平（漂移 > 上限即降级），实际等于不工作。
  dailyBudgetYuan: 5,
  maxFilesPerTurn: 100,
});

/** 全局默认模式：装上插件不产生任何行为突变。 */
export const DEFAULT_MODE = 'off';

/** 配置读取缓存时长（毫秒）。手改文件后最多慢这么久生效。 */
const CACHE_TTL_MS = 1000;

/**
 * 校验并规范化一条工作区配置。
 *
 * 写盘路径**必须**抛错（面板要能告诉用户哪个字段不对）；读盘路径由调用方决定
 * 是抛还是回落默认值——见 {@link createConfigStore} 的 `read`。
 *
 * @param raw - 原始 JSON 值（可能来自手改文件）。
 * @param where - 出错时用来定位的描述（文件路径 + 键）。
 * @returns 规范化后的配置项。
 * @throws {Error} 字段形状非法时。
 */
export function normalizeEntry(raw, where = 'workspace') {
  const value = raw === undefined || raw === null ? {} : raw;
  if (typeof value !== 'object' || Array.isArray(value)) {
    throw new Error(`${where}: 必须是对象`);
  }
  const out = { ...DEFAULT_ENTRY };
  if (value.mode !== undefined) {
    if (!MODES.includes(value.mode)) {
      throw new Error(`${where}.mode: 只能是 ${MODES.join(' / ')}，得到 ${JSON.stringify(value.mode)}`);
    }
    out.mode = value.mode;
  }
  for (const key of ['shared', 'autoSync']) {
    if (value[key] === undefined) continue;
    if (typeof value[key] !== 'boolean') {
      throw new Error(`${where}.${key}: 必须是布尔值，得到 ${JSON.stringify(value[key])}`);
    }
    out[key] = value[key];
  }
  if (value.dailyBudgetYuan !== undefined) {
    if (typeof value.dailyBudgetYuan !== 'number' || !Number.isFinite(value.dailyBudgetYuan) || value.dailyBudgetYuan < 0) {
      throw new Error(`${where}.dailyBudgetYuan: 必须是非负数，得到 ${JSON.stringify(value.dailyBudgetYuan)}`);
    }
    out.dailyBudgetYuan = value.dailyBudgetYuan;
  }
  if (value.maxFilesPerTurn !== undefined) {
    const n = value.maxFilesPerTurn;
    if (!Number.isInteger(n) || n < 1 || n > 500) {
      throw new Error(`${where}.maxFilesPerTurn: 必须是 1–500 的整数，得到 ${JSON.stringify(n)}`);
    }
    out.maxFilesPerTurn = n;
  }
  // `shared + auto` 是自相矛盾的组合：索引跟提交走就不可能"改完即更新"。
  // 这里只在两边都**显式**要求时才拒（缺省值不算），否则用户开一个开关就被拒得莫名其妙。
  if (value.mode === 'auto' && value.shared === true) {
    throw new Error(`${where}: mode=auto 与 shared=true 不能同时成立（索引跟提交走时无法自动同步）`);
  }
  return out;
}

/**
 * 合并项目层与全局层。项目层只覆盖它**显式写过**的字段。
 *
 * @param base - 全局层（已规范化）。
 * @param over - 项目层原始值。
 * @param where - 出错定位用。
 * @returns 生效配置。
 */
export function mergeEntries(base, over, where = 'project') {
  if (over === undefined || over === null) return { ...base };
  const normalized = normalizeEntry(over, where);
  const out = { ...base };
  if (over.mode !== undefined) out.mode = normalized.mode;
  for (const key of ['shared', 'autoSync']) {
    if (over[key] !== undefined) out[key] = normalized[key];
  }
  if (over.dailyBudgetYuan !== undefined) out.dailyBudgetYuan = normalized.dailyBudgetYuan;
  if (over.maxFilesPerTurn !== undefined) out.maxFilesPerTurn = normalized.maxFilesPerTurn;
  return out;
}

/**
 * 创建配置仓库。
 *
 * @param options - 依赖。
 * @param options.dshHome - `$DSH_HOME`（缺省 `~/.dsh`）。
 * @param options.logger - 可选日志器（只有 `.warn` 会被用到）。
 * @returns `{ globalPath, projectPath, read, write, readGlobal, invalidate }`。
 */
export function createConfigStore({ dshHome, logger } = {}) {
  const home = dshHome ?? process.env.DSH_HOME ?? join(homedir(), '.dsh');
  const globalPath = join(home, 'settings', 'idx-index.json');

  /** 路径 → { at, value }；1 秒 TTL，写盘后显式失效。 */
  const cache = new Map();

  /**
   * 串行化全局层的读-改-写。
   *
   * 面板可能同时保存两个工作区（「添加」后立刻切模式、两个窗口各改一个根），
   * 两次 `update` 都先读同一份文档再写回：后写覆盖先写会丢掉前一个工作区的配置，
   * 同一进程里并发写还会撞同一个 `.tmp` 文件名（rename ENOENT）。
   * 队列 + 递增临时名让"写整份文档"这件事一次只发生一件。
   */
  let queue = Promise.resolve();
  let tmpSeq = 0;

  /**
   * 在 `workspaces` 里找与 `root` 指向同一目录的键。
   *
   * 为什么要扫：键可能是用户手填/面板写下的**未解链接**路径（`/tmp/x` 与
   * `/private/tmp/x` 是同一个目录），只做精确匹配会漏掉配置，表现为"启用了却没反应"。
   *
   * @param workspaces - 配置里的 `workspaces` 对象。
   * @param root - 已规范化的项目根。
   * @returns 命中的原始键（优先精确匹配）或 `undefined`。
   */
  function keyOf(workspaces, root) {
    if (workspaces === undefined || workspaces === null || typeof workspaces !== 'object') return undefined;
    if (Object.hasOwn(workspaces, root)) return root;
    for (const key of Object.keys(workspaces)) {
      if (normalizeRoot(key) === root) return key;
    }
    return undefined;
  }

  /** @param root - 项目根。 @returns 项目级配置文件路径。 */
  function projectPath(root) {
    return join(root, '.dsh', 'idx.json');
  }

  /**
   * 读一个 JSON 文件。
   * @param path - 文件路径。
   * @returns `{ value }` / `{ missing: true }` / `{ error }`。
   */
  async function loadJson(path) {
    let text;
    try {
      text = await readFile(path, 'utf8');
    } catch (error) {
      if (error?.code === 'ENOENT') return { missing: true };
      return { error };
    }
    try {
      return { value: JSON.parse(text) };
    } catch (error) {
      return { error: new Error(`${path}: JSON 解析失败：${String(error?.message ?? error)}`) };
    }
  }

  /**
   * 读全局层（带 TTL 缓存）。
   * @returns 全局层文档（可能为空对象）。
   */
  async function readGlobal() {
    const now = Date.now();
    const hit = cache.get(globalPath);
    if (hit !== undefined && now - hit.at < CACHE_TTL_MS) return hit.value;
    const loaded = await loadJson(globalPath);
    if (loaded.error !== undefined) {
      // 坏文件**不落缓存**：用户可能正在编辑器里修它，下一秒就该读到新值。
      logger?.warn?.(`idx: 读取 ${globalPath} 失败：${String(loaded.error?.message ?? loaded.error)}`);
      return {};
    }
    const value = loaded.value ?? {};
    cache.set(globalPath, { at: now, value });
    return value;
  }

  /**
   * 求一个工作区的生效配置。
   *
   * 读盘路径的容错策略：**坏的项回落默认值并告警**，不让一个手改错的字段
   * 把整个插件炸掉；写盘路径（{@link write}）仍然严格抛错。
   *
   * @param root - 项目根（绝对路径）。
   * @returns `{ entry, sources }`：`sources` 是 `global`/`project`/`default` 的来源标记。
   */
  async function read(rootInput) {
    const root = normalizeRoot(rootInput);
    const globalDoc = await readGlobal();
    const globalKey = keyOf(globalDoc?.workspaces, root);
    const globalRaw = globalKey === undefined ? undefined : globalDoc.workspaces[globalKey];
    let entry;
    let source = 'default';
    let projectMode;
    try {
      const base = { ...DEFAULT_ENTRY, mode: typeof globalDoc?.defaultMode === 'string' ? globalDoc.defaultMode : DEFAULT_MODE };
      if (globalRaw !== undefined) {
        Object.assign(base, normalizeEntry(globalRaw, `${globalPath} workspaces[${globalKey}]`));
        source = 'global';
      }
      const project = await loadJson(projectPath(root));
      if (project.error !== undefined) {
        logger?.warn?.(`idx: 读取项目配置失败：${String(project.error?.message ?? project.error)}`);
      }
      entry = mergeEntries(base, project.value, `${projectPath(root)}`);
      if (project.value !== undefined) source = 'project';
      // 项目层是否**显式**写了 mode：面板要据此判断"生效模式来自哪一层"。
      // 只写预算/上限的项目文件不该被当成"它把 mode 设成了 auto"。
      if (project.value !== undefined && typeof project.value.mode === 'string') projectMode = project.value.mode;
    } catch (error) {
      logger?.warn?.(`idx: 配置非法，按默认值处理：${String(error?.message ?? error)}`);
      entry = { ...DEFAULT_ENTRY };
      source = 'default';
    }
    return { entry, sources: { global: globalPath, project: projectPath(root), source, projectMode } };
  }

  /**
   * 写全局层的某一个工作区（读-改-写，保留未知键）。
   *
   * @param root - 项目根（绝对路径）。
   * @param patch - 要写的字段（只写这些键）。
   * @returns 写入后的规范化配置。
   * @throws {Error} 文件坏 / 字段非法时——面板要把原文给用户看。
   */
  async function write(rootInput, patch) {
    const root = normalizeRoot(rootInput);
    return update((doc) => {
      const workspaces = workspacesOf(doc);
      // 复用已有的等价键，避免同一目录在配置里出现两份（/tmp/x 与 /private/tmp/x）。
      const existingKey = keyOf(workspaces, root) ?? root;
      const current = workspaces[existingKey] !== undefined && typeof workspaces[existingKey] === 'object' ? { ...workspaces[existingKey] } : {};
      const next = { ...current, ...patch };
      const normalized = normalizeEntry(next, `${globalPath} workspaces[${existingKey}]`);
      // 只写用户显式设过的字段 + 本次 patch：把缺省值物化会让"删除显式配置"变得没有意义。
      workspaces[existingKey] = next;
      return { doc: { ...doc, workspaces }, result: normalized };
    });
  }

  /**
   * 删除一个工作区（面板上的「删除」）。
   *
   * 语义与 {@link write} 相反：从 `workspaces` 里拿掉这个键。**只动全局层**——
   * 项目层的 `<root>/.dsh/idx.json` 是随仓库提交的团队配置，删本机清单不该去改它
   * （下一次读到的仍是项目层覆盖，但面板不再把这个目录算作"已启用"）。
   *
   * 键不存在时是 **no-op**（不写盘）：重复点击、或两个窗口同时删同一个工作区时，
   * 第二次不该把文件重写一遍，更不该报错。
   *
   * @param rootInput - 项目根（绝对路径）。
   * @returns `{ removed, root, entry? }`：`entry` 是被删掉的原始配置。
   * @throws {Error} 文件坏时——与 {@link write} 同一条"绝不拿空配置盖掉坏文件"。
   */
  async function remove(rootInput) {
    const root = normalizeRoot(rootInput);
    const doc = { removed: false, root };
    await update((current) => {
      const workspaces = workspacesOf(current);
      const existingKey = keyOf(workspaces, root);
      // 键不存在 = 已经是目标状态：返回 dirty:false，连文件都不重写。
      if (existingKey === undefined) return { doc: current, result: doc, dirty: false };
      doc.removed = true;
      doc.entry = workspaces[existingKey];
      delete workspaces[existingKey];
      return { doc: { ...current, workspaces }, result: doc };
    });
    return doc;
  }

  /**
   * 读-改-写全局层：坏 JSON 拒绝覆盖、原子写、保留未知键。
   *
   * 对外入口走串行队列（见 `queue` 的注释）；`updateOnce` 才是实际实现。
   *
   * @param mutate - `(doc) => ({ doc, result, dirty? })`，纯函数式改动；
   *   `dirty:false` 表示目标状态已成立，**不写盘**（删除不存在的键就是这种情况）。
   * @returns `mutate` 的 `result`。
   * @throws {Error} 文件坏时。
   */
  function update(mutate) {
    const run = () => updateOnce(mutate);
    queue = queue.then(run, run);
    return queue;
  }

  /** update 的实际实现：读盘、应用改动、原子替换。 */
  async function updateOnce(mutate) {
    const loaded = await loadJson(globalPath);
    if (loaded.error !== undefined) {
      throw new Error(`拒绝覆盖：${globalPath} 不是合法 JSON（${String(loaded.error?.message ?? loaded.error)}）；请先修复这个文件再试`);
    }
    const doc = loaded.value ?? {};
    const { doc: next, result, dirty = true } = mutate(doc);
    if (!dirty) return result;
    const out = {
      ...next,
      version: typeof next.version === 'number' ? next.version : CONFIG_VERSION,
      defaultMode: next.defaultMode ?? DEFAULT_MODE,
      workspaces: workspacesOf(next),
    };
    await mkdir(dirname(globalPath), { recursive: true });
    tmpSeq += 1;
    const tmp = `${globalPath}.${process.pid}.${tmpSeq}.tmp`;
    await writeFile(tmp, `${JSON.stringify(out, null, 2)}\n`, 'utf8');
    await rename(tmp, globalPath);
    invalidate();
    return result;
  }

  /** @param doc - 全局层文档。 @returns 可写的 `workspaces` 副本。 */
  function workspacesOf(doc) {
    return doc?.workspaces !== undefined && typeof doc.workspaces === 'object' && !Array.isArray(doc.workspaces)
      ? { ...doc.workspaces }
      : {};
  }

  /** 丢掉缓存（写盘后、或面板要求强制刷新时）。 */
  function invalidate() {
    cache.clear();
  }

  return { globalPath, projectPath, read, write, remove, readGlobal, invalidate };
}
