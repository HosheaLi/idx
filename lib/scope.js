/**
 * 项目根判定与"能不能自动启用"的安全闸。
 *
 * 判定沿用 DSH 的口径：**最近的、含 `.git` 或 `.dsh` 的祖先目录**；都没有就用
 * 当前目录。`idx` 的覆盖集合以那个目录为根，所以插件必须和它选同一个根，否则
 * `status` 会去查一个空集合。
 *
 * ⚠️ 本模块**不执行任何 git 命令**：无版本控制的目录是正常场景（ADR-0003），
 * 判据只是"目录里有没有这些标记"，不是"它是不是 git 仓库"。
 *
 * @module dsh-idx/scope
 */

import { existsSync, realpathSync } from 'node:fs';
import { dirname, join, parse, resolve } from 'node:path';
import { homedir } from 'node:os';

/** 判定项目根的标记（按此顺序检查，命中即停）。 */
const ROOT_MARKERS = ['.git', '.dsh'];

/**
 * 规范化一个路径：绝对化、**解开符号链接**、去掉末尾分隔符。
 *
 * 必须解链接：`/tmp` 在 macOS 上是指向 `/private/tmp` 的符号链接，会话 cwd 报的是
 * 前者、配置里存的可能是后者（或反过来），不统一就永远匹配不上配置项——
 * 表现为"明明启用了工作区，却什么都没注册"。
 *
 * @param path - 任意路径。
 * @returns 绝对路径（根目录自身保留为 `/`）。
 */
export function normalizeRoot(path) {
  let absolute = resolve(path);
  try {
    absolute = realpathSync(absolute);
  } catch {
    // 路径还不存在（如刚填进面板的目录）：退化成纯字符串规范化。
  }
  const { root } = parse(absolute);
  return absolute.length > root.length && absolute.endsWith('/') ? absolute.slice(0, -1) : absolute;
}

/**
 * 从 `cwd` 向上找项目根。
 *
 * @param cwd - 会话当前工作目录。
 * @param options - 依赖注入（测试用）。
 * @param options.exists - 判断路径存在，默认 `fs.existsSync`。
 * @returns 绝对路径的项目根；一路到 `/` 都没有标记时返回 `cwd` 本身。
 */
export function projectRootOf(cwd, { exists = existsSync } = {}) {
  let current = normalizeRoot(cwd);
  const stop = parse(current).root;
  for (;;) {
    for (const marker of ROOT_MARKERS) {
      if (exists(join(current, marker))) return current;
    }
    if (current === stop) return normalizeRoot(cwd);
    const parent = dirname(current);
    if (parent === current) return normalizeRoot(cwd);
    current = parent;
  }
}

/**
 * 自动启用的安全判据：拒绝过宽的根。
 *
 * 理由不是洁癖——`idx build` 按文件数计费，对 `~` 或磁盘根跑一次就是一次事故；
 * 而这类目录几乎不可能是有意义的索引目标。
 *
 * @param root - 待判定的项目根。
 * @param options - 依赖注入。
 * @param options.home - 家目录，默认 `os.homedir()`。
 * @returns `{ ok: true }` 或 `{ ok: false, reason }`。
 */
export function assertSafeRoot(root, { home = homedir() } = {}) {
  const normalized = normalizeRoot(root);
  if (normalized === parse(normalized).root) {
    return { ok: false, reason: '项目根是文件系统根目录，拒绝自动启用' };
  }
  if (normalized === normalizeRoot(home)) {
    return { ok: false, reason: '项目根是家目录，拒绝自动启用（覆盖集合会大到没有意义）' };
  }
  return { ok: true };
}

/**
 * 由 `git rev-parse --git-dir` 之外的标记推断关系：本仓库的索引文件是否已被 git 跟踪。
 *
 * 插件不直接跑 git；这里只读 `.git/index` 是否存在，**不解析内容**。
 * 真正的"是否 tracked"判据由面板在需要时让用户确认（见 README 的 `shared` 说明）。
 *
 * @param root - 项目根。
 * @returns 目录里有没有 `.git`（目录或文件都算）。
 */
export function looksVersioned(root) {
  return existsSync(join(normalizeRoot(root), '.git'));
}
