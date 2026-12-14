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
  rules: 30_000,
});

/** 默认二进制位置：`go install` 落在 `$(go env GOPATH)/bin`，不在 PATH 上。 */
export function defaultBinPath({ env = process.env, home = homedir() } = {}) {
  return env.IDX_BIN ?? join(home, 'go', 'bin', 'idx');
}

/**
 * F 闸门硬上限的最低要求（M5 的 P9）：低于它说明二进制还是 D22 的 40/55 口径。
 *
 * 为什么插件要断言这个：旧口径会把 F 截成 40 宽残句，而截断结果一旦写进
 * INDEX.md 就会被 C0 路径原样复用——`idx sync` 只重做变化文件，没人提交就没人
 * 重生成，残句会跨很多次提交存活。自动同步每回合都跑，不设这道闸等于把
 * 旧二进制的产物源源不断地写进索引。
 */
export const REQUIRED_F_TRUNCATE_LIMIT = 100;

/**
 * 判断 `idx status --json` 的 meta 是否声明了安全的 F 闸门口径（纯函数）。
 *
 * 只认 `meta.capabilities.f_truncate_limit`，**不看** `meta.version`：后者是
 * 信封 schema 版本，加字段才动它；能力缺失才是"二进制过期"的信号。
 *
 * 缺失字段 → 拒绝。旧二进制读到的 `meta` 里没有 capabilities，这正是要拦的形态；
 * 把"没有声明"当成"默认安全"会让防呆在旧版本上完全失效。
 *
 * @param meta - `status --json` 的 meta 对象（可能为 undefined）。
 * @returns `{ ok: true }` 或 `{ ok: false, reason }`（reason 直接给用户看重装）。
 */
export function checkCapabilities(meta) {
  const limit = meta?.capabilities?.f_truncate_limit;
  if (typeof limit !== 'number' || !Number.isFinite(limit)) {
    return {
      ok: false,
      reason: 'idx 二进制没有声明 F 闸门能力（meta.capabilities.f_truncate_limit 缺失），'
        + '它早于 M5 的 P9，会把 F 截成 40 宽残句。请重装：cd cli && make install',
    };
  }
  if (limit < REQUIRED_F_TRUNCATE_LIMIT) {
    return {
      ok: false,
      reason: `idx 二进制的 F 硬上限是 ${limit}，低于要求的 ${REQUIRED_F_TRUNCATE_LIMIT}（P9 口径），`
        + '同步会把 F 截成半句。请重装：cd cli && make install',
    };
  }
  return { ok: true };
}


/**
 * 解析一个凭据引用。
 *
 * `source` 可以是凭据服务本身，也可以是**返回它的 getter**——插件 apply 时凭据服务
 * 可能还没注册（本轮就是踩了这个坑：`apply` 里取一次拿到 undefined，之后永远不用），
 * 所以调用方传 getter、每次现取。
 *
 * @param source - `ctx.credentials` 或返回它的函数。
 * @param name - 引用名，默认 `DEEPSEEK_API_KEY`。
 * @returns `{ ok: true, env }` 或 `{ ok: false, reason }`（reason 是给用户看的可执行建议）。
 */
export async function resolveCredential(source, name = 'DEEPSEEK_API_KEY') {
  let credentials;
  try {
    credentials = typeof source === 'function' ? source() : source;
  } catch {
    credentials = undefined;
  }
  if (credentials === undefined || credentials === null || typeof credentials.resolve !== 'function') {
    return {
      ok: false,
      reason: `DSH 凭据服务不可用（插件拿不到 credentials）：请在「设置 → 模型」里确认 DeepSeek API Key 已保存，然后重启 App`,
    };
  }
  let hit;
  try {
    hit = await credentials.resolve(name);
  } catch (error) {
    return { ok: false, reason: `读取凭据 ${name} 失败：${String(error?.message ?? error)}` };
  }
  const value = hit?.value;
  if (typeof value !== 'string' || value === '') {
    return {
      ok: false,
      reason: `未找到 ${name}：在「设置 → 模型」里填 DeepSeek API Key（会存进 DSH 凭据库），或导出同名环境变量`,
    };
  }
  return { ok: true, env: { [name]: value } };
}

/**
 * 把凭据解析成子进程 env 片段（解析不到时返回 `undefined`）。
 *
 * @param source - `ctx.credentials` 或返回它的函数。
 * @param name - 引用名，默认 `DEEPSEEK_API_KEY`。
 * @returns 形如 `{ DEEPSEEK_API_KEY: '…' }` 的 env 片段；解析不到时返回 `undefined`。
 */
export async function credentialEnv(source, name = 'DEEPSEEK_API_KEY') {
  const resolved = await resolveCredential(source, name);
  return resolved.ok ? resolved.env : undefined;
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
 * 给"命令不认识"的报错补一句可执行的修复提示。
 *
 * 旧 `idx` 二进制没有 `rules` 子命令，面板只会看到 `未知子命令 "rules"`；
 * 用户需要知道的是"重装二进制"，而不是去改项目配置。
 *
 * @param error - 原始 stderr / 错误文本。
 * @returns 可能追加了提示的文本。
 */
function withInstallHint(error) {
  if (/未知子命令|unknown command|flag provided but not defined/i.test(error)) {
    return `${error}（idx 二进制可能是旧版本：cd cli && make install）`;
  }
  return error;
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
      // timer 必须先于 settle 声明：spawnImpl 同步抛错时 settle 会在 `const timer = …`
      // 之前执行，访问 TDZ 里的 `timer` 会让整个 Promise 以 ReferenceError 拒绝，
      // 而不是变成一条可读的 {code:-1}。`let timer;` 让 clearTimeout(undefined) 变 no-op。
      let timer;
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
      timer = setTimeout(() => {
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
      return { ok: true, code: res.code, data: parsed.data, meta: parsed.meta };
    } catch (error) {
      // exit 3（未建立索引）走这里：stderr 是「未建立索引」，stdout 为空。
      return { ok: false, code: res.code, error: (res.stderr || String(error?.message ?? error)).trim() };
    }
  }

  /**
   * 写索引前的二进制能力守卫：跑一次 `status --json` 读 `meta.capabilities`。
   *
   * 放在 sync/build 内部而不是调用方：面板手动同步与回合末自动同步是两条路径，
   * 任何"只在一条路径上检查"的写法都会漏掉另一条——而两条路径共用同一个
   * `~/go/bin/idx`。读不到 status（未建索引、二进制坏了）时**放行**，让
   * sync/build 自己报真实错误，不要用一个次要检查掩盖主错误。
   *
   * @param root - 项目根。
   * @param options - `{ signal }`。
   * @returns `{ ok: true }` 或 `{ ok: false, reason }`。
   */
  async function ensureCapabilities(root, { signal } = {}) {
    const st = await status(root, { signal });
    if (!st.ok) return { ok: true };
    return checkCapabilities(st.meta);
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
    const cap = await ensureCapabilities(root, { signal });
    if (!cap.ok) return { ok: false, code: -1, text: `已拒绝同步：${cap.reason}`, summary: { changed: 0, calls: 0, tokensIn: 0, tokensOut: 0 } };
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
    const cap = await ensureCapabilities(root, { signal });
    if (!cap.ok) return { ok: false, code: -1, text: `已拒绝建索引：${cap.reason}`, summary: { changed: 0, calls: 0, tokensIn: 0, tokensOut: 0 } };
    const res = await run(['build'], { root, env: keyEnv, timeoutMs: TIMEOUTS.build, signal });
    const text = `${res.stdout}${res.stderr ? `\n${res.stderr}` : ''}`;
    return { ok: res.code === 0, code: res.code, text, summary: parseSyncSummary(text) };
  }

  /**
   * `idx rules --json`：生效的覆盖规则（白名单 / 体积上限 / 排除表 / cov）。
   *
   * 读取是确定性的：零模型、零网络，改完文件类型后也用它复核落盘结果。
   *
   * @param root - 项目根。
   * @param options - `{ signal }`。
   * @returns `{ ok, code, data, error }`。
   */
  async function rules(root, { signal } = {}) {
    const res = await run(['rules', '--json'], { root, timeoutMs: TIMEOUTS.rules, signal });
    if (!available()) return { ok: false, code: res.code, error: `idx 不可执行：${bin}` };
    try {
      const parsed = JSON.parse(res.stdout);
      if (parsed?.success !== true || parsed?.data === undefined) {
        return { ok: false, code: res.code, error: withInstallHint((res.stderr || parsed?.error || 'rules --json 的形状不认识').trim()) };
      }
      return { ok: true, code: res.code, data: parsed.data };
    } catch (error) {
      return { ok: false, code: res.code, error: withInstallHint((res.stderr || String(error?.message ?? error)).trim()) };
    }
  }

  /**
   * `idx rules set-extensions <ext>...`：整体替换后缀白名单并写回 `.idx.toml`。
   *
   * 参数是**完整列表**（白名单是整体替换语义），不是增量。
   *
   * @param root - 项目根。
   * @param extensions - 后缀数组（已由调用方做工具侧校验）。
   * @param options - `{ signal }`。
   * @returns `{ ok, code, data, error }`；`data.change` 带增删与 cov 变化。
   */
  async function setExtensions(root, extensions, { signal } = {}) {
    const res = await run(['rules', '--json', 'set-extensions', ...extensions], {
      root, timeoutMs: TIMEOUTS.rules, signal,
    });
    if (!available()) return { ok: false, code: res.code, error: `idx 不可执行：${bin}` };
    try {
      const parsed = JSON.parse(res.stdout);
      if (parsed?.success !== true || parsed?.data === undefined) {
        return { ok: false, code: res.code, error: withInstallHint((res.stderr || parsed?.error || 'rules set-extensions 失败').trim()) };
      }
      return { ok: true, code: res.code, data: parsed.data };
    } catch (error) {
      return { ok: false, code: res.code, error: withInstallHint((res.stderr || String(error?.message ?? error)).trim()) };
    }
  }

  return { bin, available, status, read, verify, sync, build, rules, setExtensions, run };
}
