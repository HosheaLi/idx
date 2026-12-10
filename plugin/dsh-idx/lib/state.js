/**
 * 本机状态目录的定位与删除（面板「删除工作区」用）。
 *
 * 口径与 `idx` 的二进制约一致（ARCHITECTURE §2.1）：
 *
 * | backend | 状态目录 |
 * |---|---|
 * | git | `<git-dir>/idx`（worktree 下是 per-worktree 的 git 目录） |
 * | svn | `<root>/.svn/idx` |
 * | dir（含 `.idx.toml` 的 `backend = "dir"` 覆盖） | `<root>/.idx` |
 *
 * 这里**只删状态目录**（stat 缓存 / rejected.tsv / retired.tsv）。丢了只损失速度与
 * "模型别再发明同一条错约束"的提示，正确性只来自 `INDEX.md`。
 *
 * **不删 `INDEX.md` / `.idx.toml`**：它们属于项目、随代码入库。设置页的一次删除
 * 不该销毁版本控制里的文件——用户要彻底移除索引，应在项目里删掉 `INDEX.md` 并提交。
 *
 * @module dsh-idx/state
 */

import { spawn } from 'node:child_process';
import { access, readFile, rm, stat } from 'node:fs/promises';
import { basename, join } from 'node:path';

/** git 探活超时：删一个工作区不值得等一条挂住的子进程。 */
const GIT_TIMEOUT_MS = 10_000;

/**
 * 路径是否存在（不跟随错误的细节，只回答是/否）。
 * @param {string} path - 绝对路径。
 * @returns {Promise<boolean>} 是否存在。
 */
async function exists(path) {
  try {
    await access(path);
    return true;
  } catch {
    return false;
  }
}

/**
 * 跑一条 git 命令并取 stdout；失败 / 超时返回 undefined（不抛）。
 *
 * @param {string} root - 项目根。
 * @param {string[]} args - git 参数。
 * @returns {Promise<string | undefined>} 去尾空白的 stdout。
 */
function runGit(root, args) {
  return new Promise((resolve) => {
    let child;
    try {
      child = spawn('git', ['-C', root, ...args], { stdio: ['ignore', 'pipe', 'ignore'] });
    } catch {
      resolve(undefined);
      return;
    }
    let out = '';
    const timer = setTimeout(() => {
      child.kill();
      resolve(undefined);
    }, GIT_TIMEOUT_MS);
    child.stdout?.on('data', (chunk) => { out += chunk; });
    child.on('error', () => { clearTimeout(timer); resolve(undefined); });
    child.on('close', (code) => {
      clearTimeout(timer);
      resolve(code === 0 ? out.trim() : undefined);
    });
  });
}

/**
 * `.idx.toml` 是否把 backend 声明成 `dir`（§3.0.1 的合法覆盖）。
 *
 * 只认这一种形态：git 仓库声明 `backend = "dir"` 时，真实状态目录是 `<root>/.idx`，
 * 不是 `<git-dir>/idx`。读不懂配置就按现场探测走——删清单不该被一份坏配置挡住。
 *
 * @param {string} root - 项目根。
 * @returns {Promise<boolean>} 是否声明 dir。
 */
async function declaresDirBackend(root) {
  try {
    const text = await readFile(join(root, '.idx.toml'), 'utf8');
    // 按行判：注释掉的 `# backend = "dir"` 不能把 git 仓库的状态目录带偏
    // （否则删除工作区会对根下的 `.idx` 执行递归删除）。
    return text.split('\n').some((line) => {
      const trimmed = line.trimStart();
      return !trimmed.startsWith('#') && /backend\s*=\s*"dir"/.test(line);
    });
  } catch {
    return false;
  }
}

/**
 * 求一个工作区的物理状态目录。
 *
 * @param {string} root - 项目根（绝对路径）。
 * @param {object} [deps] - 测试注入。
 * @param {Function} [deps.git] - git 调用器，签名同 {@link runGit}。
 * @returns {Promise<{ dir?: string, reason?: string }>} 空 `dir` 表示定位不到（附带原因）。
 */
export async function stateDirOf(root, { git = runGit } = {}) {
  if (await declaresDirBackend(root)) return { dir: join(root, '.idx') };
  if (await exists(join(root, '.git'))) {
    const gitDir = await git(root, ['rev-parse', '--absolute-git-dir']);
    if (typeof gitDir !== 'string' || gitDir === '') {
      return { reason: '解析不到 git 目录（git 不可用或目录已损坏），跳过本地状态清理' };
    }
    return { dir: join(gitDir, 'idx') };
  }
  if (await exists(join(root, '.svn'))) return { dir: join(root, '.svn', 'idx') };
  return { dir: join(root, '.idx') };
}

/**
 * 删除一个工作区的状态目录（best-effort，所有失败都折成 `reason`，不抛）。
 *
 * @param {string} root - 项目根（绝对路径）。
 * @param {object} [deps] - 测试注入。
 * @param {Function} [deps.git] - git 调用器。
 * @returns {Promise<{ removed: boolean, dir?: string, existed?: boolean, reason?: string }>}
 */
export async function removeStateDir(root, { git = runGit } = {}) {
  const resolved = await stateDirOf(root, { git });
  if (resolved.dir === undefined) return { removed: false, reason: resolved.reason };

  const dir = resolved.dir;
  // 最后一道闸：三种 backend 的状态目录基名只有 `idx` / `.idx` 两种。
  // 定位逻辑写错时宁可跳过，也不对任意目录执行递归删除。
  const base = basename(dir);
  if (base !== 'idx' && base !== '.idx') {
    return { removed: false, dir, reason: `拒绝删除非 idx 状态目录：${dir}` };
  }

  let existed = true;
  try {
    await stat(dir);
  } catch (error) {
    if (error?.code === 'ENOENT') {
      existed = false;
    } else {
      return { removed: false, dir, reason: `检查状态目录失败：${String(error?.message ?? error)}` };
    }
  }
  if (!existed) return { removed: false, dir, existed: false };

  try {
    await rm(dir, { recursive: true, force: true });
  } catch (error) {
    return { removed: false, dir, reason: `删除状态目录失败：${String(error?.message ?? error)}` };
  }
  return { removed: true, dir, existed: true };
}
