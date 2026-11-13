/**
 * `idx` 二进制的调用层：只用 `spawn` + 参数数组（**不经 shell**），统一超时与退出码语义。
 *
 * 退出码口径（`idx --help` 的契约）：0 正常 ｜ 1 有漂移或校验失败 ｜ 2 无法判定 ｜
 * 3 未建立索引或生成失败。对 `status` 来说 **exit 1 不是失败**——它正是"有漂移"这个
 * 正常答案；调用方按 `data.status` 判断，而不是按退出码。
 *
 * 密钥：`build`/`sync` 需要 `DEEPSEEK_API_KEY`。本机它只存在 DSH 凭据库，shell 里没有，
 * 所以由调用方通过 {@link credentialEnv} 解析后随 `env` 传入，**不落任何文件**。
 *
 * @module dsh-idx/idxcli
 */

import { spawn } from 'node:child_process';
import { accessSync, constants } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';

/** 各类调用的默认超时（毫秒）。`build` 可能十几分钟，给足。 */
export const TIMEOUTS = Object.freeze({
  status: 30_000,
  read: 30_000,
  verify: 60_000,
  sync: 15 * 60_000,
  build: 60 * 60_000,
});

/** 默认二进制位置：`go install` 落在 `$(go env GOPATH)/bin`，不在 PATH 上。 */
export function defaultBinPath({ env = process.env, home = homedir() } = {}) {
  return env.IDX_BIN ?? join(home, 'go', 'bin', 'idx');
}

/**
 * 把凭据解析成子进程 env 片段。
 *
 * @param credentials - DSH 的 `ctx.credentials` 服务（可能不存在）。
 * @param name - 引用名，默认 `DEEPSEEK_API_KEY`。
 * @returns 形如 `{ DEEPSEEK_API_KEY: '…' }` 的 env 片段；解析不到时返回 `undefined`。
 */
export async function credentialEnv(credentials, name = 'DEEPSEEK_API_KEY') {
  if (credentials === undefined || credentials === null || typeof credentials.resolve !== 'function') return undefined;
  try {
    const hit = await credentials.resolve(name);
    const value = hit?.value;
    return typeof value === 'string' && value !== '' ? { [name]: value } : undefined;
  } catch {
    return undefined;
  }
}

/**
 * 从 `idx sync` 的汇总行里取本次的账。
 *
 * 形如：`已更新索引（增量）：… | 更新 1 新增 0 删除 0 未变 20 … | 模型调用 2（缓存命中 0）|
 * tokens 输入 6008 / 输出 145 …`。解析失败时返回全 0（**不猜测**）。
 *
 * @param text - stdout + stderr。
 * @returns `{ changed, calls, tokensIn, tokensOut }`；`changed` 是四类变更之和。
 */
export function parseSyncSummary(text) {
  const out = { changed: 0, calls: 0, tokensIn: 0, tokensOut: 0 };
  const pick = (re) => {
    const hit = re.exec(text);
    return hit === null ? undefined : Number.parseInt(hit[1], 10);
  };
  const updated = pick(/更新\s*(\d+)/);
  const added = pick(/新增\s*(\d+)/);
  const removed = pick(/删除\s*(\d+)/);
  const dropped = pick(/丢弃\s*(\d+)/);
  if ([updated, added, removed, dropped].some((n) => Number.isFinite(n))) {
    out.changed = (updated ?? 0) + (added ?? 0) + (removed ?? 0) + (dropped ?? 0);
  }
  out.calls = pick(/模型调用\s*(\d+)/) ?? 0;
  out.tokensIn = pick(/tokens\s*输入\s*(\d+)/) ?? 0;
  out.tokensOut = pick(/输出\s*(\d+)/) ?? 0;
  return out;
}

/**
 * 创建调用器。
 *
 * @param options - 依赖。
 * @param options.bin - 二进制绝对路径，缺省 {@link defaultBinPath}。
 * @param options.logger - 可选日志器。
 * @param options.spawnImpl - 注入的 spawn（测试用）。
 * @returns `{ bin, available, status, read, verify, sync, build }`。
 */
export function createIdxCli({ bin = defaultBinPath(), logger, spawnImpl = spawn } = {}) {
  /**
   * 跑一次 `idx`。
   *
   * @param args - 参数数组（不含二进制本身）。
   * @param options - `{ root, env, timeoutMs, signal }`。
   * @returns `{ code, stdout, stderr, timedOut }`。
   */
  function run(args, { root, env, timeoutMs = TIMEOUTS.status, signal } = {}) {
    return new Promise((resolvePromise) => {
      let stdout = '';
      let stderr = '';
      let settled = false;
      const settle = (value) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        resolvePromise(value);
      };
      let child;
      try {
        child = spawnImpl(bin, args, {
          cwd: root,
          env: { ...process.env, ...env },
          stdio: ['ignore', 'pipe', 'pipe'],
          windowsHide: true,
        });
      } catch (error) {
        settle({ code: -1, stdout: '', stderr: String(error?.message ?? error), timedOut: false });
        return;
      }
      const timer = setTimeout(() => {
        try {
          child.kill('SIGTERM');
        } catch {
          /* 进程可能已经退出 */
        }
        settle({ code: -1, stdout, stderr: `${stderr}\n超时 ${timeoutMs}ms`, timedOut: true });
      }, timeoutMs);
      child.stdout?.setEncoding('utf8');
      child.stderr?.setEncoding('utf8');
      child.stdout?.on('data', (chunk) => {
        stdout += chunk;
      });
      child.stderr?.on('data', (chunk) => {
        stderr += chunk;
      });
      child.on('error', (error) => {
        settle({ code: -1, stdout, stderr: `${stderr}\n${String(error?.message ?? error)}`, timedOut: false });
      });
      child.on('close', (code) => {
        settle({ code: code ?? -1, stdout, stderr, timedOut: false });
      });
      if (signal !== undefined) {
        signal.addEventListener('abort', () => {
          try {
            child.kill('SIGTERM');
          } catch {
            /* 已退出 */
          }
        }, { once: true });
      }
    });
  }

  /** 二进制可执行性（同步、零子进程）。 */
  function available() {
    try {
      accessSync(bin, constants.X_OK);
      return true;
    } catch {
      return false;
    }
  }

  /**
   * `idx status --json`。
   *
   * exit 1 = 有漂移，仍带合法 JSON；只有解析失败才算错误。
   *
   * @param root - 项目根。
   * @param options - `{ signal }`。
   * @returns `{ ok, code, data, error }`。
   */
  async function status(root, { signal } = {}) {
    const res = await run(['status', '--json'], { root, timeoutMs: TIMEOUTS.status, signal });
    if (!available()) return { ok: false, code: res.code, error: `idx 不可执行：${bin}` };
    try {
      const parsed = JSON.parse(res.stdout);
      if (parsed?.success !== true || parsed?.data === undefined) {
        return { ok: false, code: res.code, error: 'status --json 的形状不认识', raw: res.stdout };
      }
      return { ok: true, code: res.code, data: parsed.data };
    } catch (error) {
      // exit 3（未建立索引）走这里：stderr 是「未建立索引」，stdout 为空。
      return { ok: false, code: res.code, error: (res.stderr || String(error?.message ?? error)).trim() };
    }
  }

  /**
   * `idx read <paths…>`：返回**原文**（含新鲜度头），不解析。
   *
   * @param root - 项目根。
   * @param paths - 相对路径列表。
   * @returns `{ ok, code, text }`。
   */
  async function read(root, paths) {
    const res = await run(['read', ...paths], { root, timeoutMs: TIMEOUTS.read });
    return { ok: res.code === 0, code: res.code, text: `${res.stdout}${res.stderr ? `\n${res.stderr}` : ''}` };
  }

  /**
   * `idx verify --quiet`：门禁语义。
   *
   * @param root - 项目根。
   * @returns `{ ok, code, text }`。
   */
  async function verify(root) {
    const res = await run(['verify', '--quiet'], { root, timeoutMs: TIMEOUTS.verify });
    return { ok: res.code === 0, code: res.code, text: `${res.stdout}${res.stderr ? `\n${res.stderr}` : ''}` };
  }

  /**
   * `idx sync`（花钱）。调用方负责预算与单飞。
   *
   * @param root - 项目根。
   * @param options - `{ keyEnv, signal }`。
   * @returns `{ ok, code, text, summary }`。
   */
  async function sync(root, { keyEnv, signal } = {}) {
    const res = await run(['sync'], { root, env: keyEnv, timeoutMs: TIMEOUTS.sync, signal });
    const text = `${res.stdout}${res.stderr ? `\n${res.stderr}` : ''}`;
    return { ok: res.code === 0, code: res.code, text, summary: parseSyncSummary(text) };
  }

  /**
   * `idx build`（花钱，首次建索引）。
   *
   * @param root - 项目根。
   * @param options - `{ keyEnv, signal, jobs }`。
   * @returns `{ ok, code, text, summary }`。
   */
  async function build(root, { keyEnv, signal } = {}) {
    const res = await run(['build'], { root, env: keyEnv, timeoutMs: TIMEOUTS.build, signal });
    const text = `${res.stdout}${res.stderr ? `\n${res.stderr}` : ''}`;
    return { ok: res.code === 0, code: res.code, text, summary: parseSyncSummary(text) };
  }

  return { bin, available, status, read, verify, sync, build, run };
}
