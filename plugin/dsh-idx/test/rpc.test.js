/**
 * RPC 方法表的单元测试：只测纯逻辑（校验、字段白名单、后台任务单飞）。
 *
 * 路由与鉴权依赖宿主 `webServer`/`connection`，属于安装后的人工验收，不在单测里伪造。
 */

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { createBudget } from '../lib/budget.js';
import { createConfigStore } from '../lib/config.js';
import { createFreshness } from '../lib/freshness.js';
import { createRpcMethods } from '../lib/rpc.js';

async function harness({ syncDelayMs = 0, changed = 1, removeState, lock: injectedLock } = {}) {
  const logEntries = [];
  const log = { async append(entry) { logEntries.push(entry); }, async today() { return { day: '2026-11-14', entries: logEntries }; } };
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-rpc-'));
  const root = join(home, 'proj');
  const store = createConfigStore({ dshHome: home });
  // 漂移数可改：拆"降级 → 手动同步 → 解除"这条链路时要用。
  let drift = 1;
  let rulesFailure;
  const rulesCalls = [];
  const setExtensionsCalls = [];
  let setExtensionsResult = { ok: true };
  const cli = {
    bin: '/fake/idx',
    available: () => true,
    async status() {
      // meta.capabilities 是自动同步的能力守卫：没有它（旧二进制）freshness 会拒绝同步。
      return { ok: true, code: drift === 0 ? 0 : 1, data: { status: drift === 0 ? 'CLEAN' : 'STALE', src_kind: 'dir', src_id: 'x', cov: 'bb49fb7394d2', excluded: { total: 1, wrong_ext: 2, wrong_ext_top: [{ ext: 'vue', n: 2 }], wrong_ext_kinds: 1 }, stale: Array.from({ length: drift }, (_, i) => `f${i}.js`), missing: [] }, meta: { version: 1, capabilities: { f_truncate_limit: 100 } } };
    },
    async rules(root) {
      rulesCalls.push(root);
      if (rulesFailure !== undefined) return { ok: false, code: 2, error: rulesFailure };
      return { ok: true, code: 0, data: { source: 'file', path: join(root, '.idx.toml'), extensions: ['go', 'vue'], builtin_extensions: ['go', 'py'], cov: 'abc123' } };
    },
    async setExtensions(root, extensions) {
      setExtensionsCalls.push({ root, extensions });
      if (setExtensionsResult.ok === false) return setExtensionsResult;
      return { ok: true, code: 0, data: { extensions: [...extensions].sort(), change: { added: ['vue'], removed: [], before_count: 27, after_count: 28, before_cov: 'a', after_cov: 'b' } } };
    },
    async sync() {
      if (syncDelayMs > 0) await new Promise((resolve) => setTimeout(resolve, syncDelayMs));
      return { ok: true, code: 0, text: '同步完成', summary: { changed, calls: changed === 0 ? 0 : 2, tokensIn: 3000, tokensOut: 80 } };
    },
    async build() {
      return { ok: true, code: 0, text: '建好了', summary: { changed: 10, calls: 20, tokensIn: 1, tokensOut: 1 } };
    },
  };
  const budget = createBudget({ dshHome: home });
  const freshness = createFreshness({ store, cli, credentials: { resolve: async () => ({ value: 'sk-test' }) }, budget });
  const { createRootLock } = await import('../lib/rootlock.js');
  const { normalizeRoot } = await import('../lib/scope.js');
  const lock = injectedLock ?? createRootLock();
  const configChanges = [];
  const removeStateCalls = [];
  const methods = createRpcMethods({
    ctx: { get: () => undefined, sessions: { list: () => [] } },
    store,
    cli,
    budget,
    freshness,
    credentials: { resolve: async () => ({ value: 'sk-test' }) },
    onConfigChanged: (root) => { configChanges.push(root); },
    log,
    lock,
    removeState: async (root) => {
      removeStateCalls.push(root);
      return removeState === undefined
        ? { removed: true, dir: join(root, '.idx'), existed: true }
        : removeState(root);
    },
  });
  return {
    home,
    root,
    store,
    methods,
    budget,
    logEntries,
    freshness,
    lock,
    configChanges,
    removeStateCalls,
    rulesCalls,
    setExtensionsCalls,
    /** 改"下一次 status 报几个漂移"。 */
    setDrift(next) { drift = next; },
    /** 让 rules 失败。 */
    setRulesFailure(next) { rulesFailure = next; },
    /** 让 setExtensions 失败。 */
    setSetExtensionsFailure(next) { setExtensionsResult = next; },
  };
}

/** 等后台任务收尾（轮询 job，最长约 1s）。 */
async function waitJob(methods, root) {
  for (let i = 0; i < 100; i += 1) {
    const job = await methods.job({ root });
    if (job.data.running === false) return job.data;
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  throw new Error('后台任务没在 1s 内结束');
}

test('setMode：只接受白名单字段，写盘后 state 可见', async () => {
  const { root, methods } = await harness();
  const res = await methods.setMode({ root, patch: { mode: 'manual' } });
  assert.equal(res.ok, true);
  assert.equal(res.data.entry.mode, 'manual');

  const state = await methods.state();
  assert.equal(state.data.workspaces.length, 1);
  assert.equal(state.data.workspaces[0].root, root);
  assert.equal(state.data.bin.available, true);
});

test('setMode：拒绝未知字段与非绝对路径', async () => {
  const { root, methods } = await harness();
  await assert.rejects(() => methods.setMode({ root, patch: { nope: 1 } }), /不认识的字段/);
  await assert.rejects(() => methods.setMode({ root: 'rel/path', patch: { mode: 'auto' } }), /绝对路径/);
});

test('setMode：拒绝 shared+auto 的组合', async () => {
  const { root, methods } = await harness();
  await assert.rejects(() => methods.setMode({ root, patch: { mode: 'auto', shared: true } }), /shared/);
});

test('status：把漂移数折成面板字段', async () => {
  const { root, methods } = await harness();
  const res = await methods.status({ root });
  assert.equal(res.ok, true);
  assert.equal(res.data.status, 'STALE');
  assert.equal(res.data.drift, 1);
});

test('syncNow：立刻返回，任务在后台跑完并记账', async () => {
  const { root, methods, budget } = await harness();
  const res = await methods.syncNow({ root });
  assert.equal(res.ok, true);
  assert.equal(res.data.started, true);

  for (let i = 0; i < 50; i += 1) {
    const job = await methods.job({ root });
    if (job.data.running === false) break;
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  const job = await methods.job({ root });
  assert.equal(job.data.running, false);
  assert.equal(job.data.ok, true);
  assert.match(job.data.text, /同步完成：1 个文件/);
  assert.ok((await budget.today()).spendYuan > 0);
});

test('syncNow：0 个文件时说「已是最新」，而不是只报一个 0', async () => {
  const { root, methods } = await harness({ changed: 0 });
  await methods.syncNow({ root });
  const job = await waitJob(methods, root);
  assert.equal(job.ok, true);
  assert.match(job.text, /已是最新/);
});

test('降级 → 手动「同步」成功：降级标记与旧错误文案一起清掉', async () => {
  const { root, methods, freshness, setDrift } = await harness();
  await methods.setMode({ root, patch: { mode: 'auto' } });
  // 显式钉死上限，避免默认值调整后测试跟着变（漂移 99 本来只对旧默认 8 才超）。
  await methods.setLimits({ root, patch: { maxFilesPerTurn: 8 } });
  // 连续 3 次漂移超上限 → 自动同步降级停手。
  setDrift(99);
  for (let i = 0; i < 3; i += 1) await freshness.noteTurnEnd(root);
  assert.equal(freshness.stateOf(root).degraded, true);
  assert.match(freshness.stateOf(root).lastError, /本回合上限/);

  // 用户手动点「同步」→ 任务跑完 → 卡片不能还挂着"已降级 + 上一次的漂移数"。
  await methods.syncNow({ root });
  const job = await waitJob(methods, root);
  assert.equal(job.ok, true);

  const state = await methods.state();
  assert.equal(state.data.workspaces[0].runtime.degraded, false);
  assert.equal(state.data.workspaces[0].runtime.lastError, undefined);
});

test('build：后台任务单飞，完成后 job 可见', async () => {
  const { root, methods } = await harness();
  const first = await methods.build({ root });
  assert.equal(first.data.started, true);
  const second = await methods.build({ root });
  assert.equal(second.data.started, false);
  // 等后台任务收尾
  for (let i = 0; i < 50; i += 1) {
    const job = await methods.job({ root });
    if (job.data.running === false && job.data.ok === true) break;
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  const job = await methods.job({ root });
  assert.equal(job.data.ok, true);
  assert.match(job.data.text, /建好了/);
});

test('status：未建立索引也返回 ok:true + data.error（面板据此画"未建立"）', async () => {
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-rpc2-'));
  const root = join(home, 'proj');
  const store = createConfigStore({ dshHome: home });
  const cli = {
    bin: '/fake/idx',
    available: () => true,
    async status() { return { ok: false, code: 3, error: '未建立索引' }; },
  };
  const budget = createBudget({ dshHome: home });
  const freshness = createFreshness({ store, cli, credentials: {}, budget });
  const methods = createRpcMethods({ ctx: { get: () => undefined, sessions: { list: () => [] } }, store, cli, budget, freshness, credentials: {}, onConfigChanged: () => {} });

  const res = await methods.status({ root });
  assert.equal(res.ok, true);
  assert.match(res.data.error, /未建立索引/);
  assert.equal(res.data.code, 3);
});

test('syncNow：同一个根同时只跑一个同步（重复点击不重复花钱）', async () => {
  const { root, methods } = await harness({ syncDelayMs: 30 });
  const first = await methods.syncNow({ root });
  assert.equal(first.data.started, true);
  const second = await methods.syncNow({ root });
  assert.equal(second.data.started, false);
  assert.match(second.data.reason, /已有任务在跑/);
  for (let i = 0; i < 60; i += 1) {
    const job = await methods.job({ root });
    if (job.data.running === false) break;
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  assert.equal((await methods.job({ root })).data.running, false);
});

test('撞车：自动同步占着锁时，面板任务拒绝启动（不并发写 INDEX.md）', async () => {
  const { createRootLock } = await import('../lib/rootlock.js');
  const { normalizeRoot } = await import('../lib/scope.js');
  const { root, store, budget, methods: _unused } = await harness();
  const lock = createRootLock();
  const { createFreshness } = await import('../lib/freshness.js');
  const freshness = createFreshness({ store, cli: { available: () => true, status: async () => ({ ok: false }), sync: async () => ({}) }, credentials: {}, budget, lock });
  const { createRpcMethods } = await import('../lib/rpc.js');
  const methods = createRpcMethods({
    ctx: { get: () => undefined, sessions: { list: () => [] } },
    store,
    cli: { bin: '/fake/idx', available: () => true, status: async () => ({ ok: true, code: 0, data: { status: 'STALE', stale: [], missing: [] } }), sync: async () => ({ ok: true, code: 0, text: '', summary: { changed: 0, calls: 0 } }), build: async () => ({ ok: true, code: 0, text: '', summary: { changed: 0, calls: 0 } }) },
    budget,
    freshness,
    credentials: { resolve: async () => ({ value: 'sk-test' }) },
    onConfigChanged: () => {},
    lock,
  });

  lock.tryAcquire(root, 'auto');
  const res = await methods.syncNow({ root });
  assert.equal(res.data.started, false);
  assert.match(res.data.reason, /自动同步|auto/);
  lock.release(root, 'auto');
});

test('setLimits：只接受两个闸门字段，非法值被拒，state 带每工作区今日花费', async () => {
  const { root, methods } = await harness();
  const res = await methods.setLimits({ root, patch: { dailyBudgetYuan: 2.5, maxFilesPerTurn: 20 } });
  assert.equal(res.ok, true);
  assert.equal(res.data.entry.dailyBudgetYuan, 2.5);
  assert.equal(res.data.entry.maxFilesPerTurn, 20);

  await assert.rejects(() => methods.setLimits({ root, patch: { mode: 'auto' } }), /不认识的字段/);
  await assert.rejects(() => methods.setLimits({ root, patch: { dailyBudgetYuan: -1 } }), /非负数/);
  await assert.rejects(() => methods.setLimits({ root, patch: { maxFilesPerTurn: 0 } }), /1–500/);
  await assert.rejects(() => methods.setLimits({ root, patch: {} }), /不能为空/);

  const state = await methods.state();
  assert.deepEqual(state.data.workspaces[0].spendToday, { spendYuan: 0, calls: 0, files: 0 });
});

test('今日动态：面板同步与建索引都记进同一份日志，state 能读到', async () => {
  const { root, methods, logEntries } = await harness();
  await methods.syncNow({ root });
  for (let i = 0; i < 50; i += 1) {
    if ((await methods.job({ root })).data.running === false) break;
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  assert.equal(logEntries.at(-1).kind, 'sync');
  assert.equal(logEntries.at(-1).source, 'panel');
  assert.ok(logEntries.at(-1).yuan > 0);

  const state = await methods.state();
  assert.equal(state.data.logToday.entries.length, 1);
  assert.equal(state.data.logToday.entries[0].source, 'panel');
});

test('今日动态：面板「检测」看见漂移就记一条，drift=0 不记', async () => {
  const { root, methods, logEntries } = await harness();
  await methods.status({ root }); // harness 的假 cli 报 stale 1
  assert.equal(logEntries.length, 1);
  assert.equal(logEntries[0].kind, 'drift');
  assert.equal(logEntries[0].source, 'panel');
  assert.equal(logEntries[0].files, 1);

  const cleanHome = await mkdtemp(join(tmpdir(), 'dsh-idx-rpc-clean-'));
  const cleanRoot = join(cleanHome, 'proj');
  const cleanStore = createConfigStore({ dshHome: cleanHome });
  const cleanLog = [];
  const cleanBudget = createBudget({ dshHome: cleanHome });
  const cleanMethods = createRpcMethods({
    ctx: { get: () => undefined, sessions: { list: () => [] } },
    store: cleanStore,
    cli: { bin: '/fake/idx', available: () => true, status: async () => ({ ok: true, code: 0, data: { status: 'CLEAN', stale: [], missing: [] } }) },
    budget: cleanBudget,
    freshness: createFreshness({ store: cleanStore, cli: {}, credentials: {}, budget: cleanBudget }),
    credentials: {},
    onConfigChanged: () => {},
    log: { async append(entry) { cleanLog.push(entry); }, async today() { return { day: '', entries: cleanLog }; } },
  });
  await cleanMethods.status({ root: cleanRoot });
  assert.equal(cleanLog.length, 0, '没有漂移就不记，避免刷屏');
});

test('removeWorkspace：摘配置、清状态、重绑 agent，state 里不再出现', async () => {
  const { root, store, methods, configChanges, removeStateCalls } = await harness();
  await methods.setMode({ root, patch: { mode: 'manual' } });
  // setMode 也走 onConfigChanged；只看删除这一次的回调。
  configChanges.length = 0;
  removeStateCalls.length = 0;

  const res = await methods.removeWorkspace({ root });
  assert.equal(res.ok, true);
  assert.equal(res.data.removed, true);
  assert.equal(res.data.state.removed, true);
  assert.deepEqual(removeStateCalls, [root]);
  assert.deepEqual(configChanges, [root]);
  assert.deepEqual(Object.keys((await store.readGlobal()).workspaces ?? {}), []);
  assert.equal((await methods.state()).data.workspaces.length, 0);
});

test('removeWorkspace：不在配置里时 no-op，不清状态、不重绑', async () => {
  const { root, methods, configChanges, removeStateCalls } = await harness();
  const res = await methods.removeWorkspace({ root });
  assert.equal(res.data.removed, false);
  assert.match(res.data.state.reason, /不在面板配置/);
  assert.deepEqual(removeStateCalls, []);
  assert.deepEqual(configChanges, []);
});

test('removeWorkspace：有面板任务在跑时拒绝（不能在 sync 写状态时删目录）', async () => {
  const { root, methods } = await harness({ syncDelayMs: 80 });
  await methods.setMode({ root, patch: { mode: 'manual' } });
  await methods.syncNow({ root });
  await assert.rejects(() => methods.removeWorkspace({ root }), /任务在跑/);
  await waitJob(methods, root);
});

test('removeWorkspace：自动同步占着锁时拒绝', async () => {
  const { root, methods, lock } = await harness();
  await methods.setMode({ root, patch: { mode: 'auto' } });
  lock.tryAcquire(root, 'auto');
  await assert.rejects(() => methods.removeWorkspace({ root }), /自动同步/);
  lock.release(root, 'auto');
});

test('removeWorkspace：状态清理失败不回滚配置（配置已摘，缓存留着）', async () => {
  const { root, store, methods } = await harness({
    removeState: async () => ({ removed: false, reason: '磁盘只读' }),
  });
  await methods.setMode({ root, patch: { mode: 'manual' } });
  const res = await methods.removeWorkspace({ root });
  assert.equal(res.data.removed, true);
  assert.equal(res.data.state.reason, '磁盘只读');
  assert.deepEqual(Object.keys((await store.readGlobal()).workspaces ?? {}), []);
});

test('removeWorkspace：项目层 .dsh/idx.json 仍启用时如实回报，不谎报已关闭', async () => {
  const { mkdir, writeFile } = await import('node:fs/promises');
  const { join } = await import('node:path');
  const { root, methods } = await harness();
  await methods.setMode({ root, patch: { mode: 'manual' } });
  await mkdir(join(root, '.dsh'), { recursive: true });
  await writeFile(join(root, '.dsh', 'idx.json'), JSON.stringify({ mode: 'auto' }), 'utf8');

  const res = await methods.removeWorkspace({ root });
  assert.equal(res.data.removed, true);
  // 全局层摘掉了，但项目层会盖回来：面板必须拿这个字段去警告用户。
  assert.equal(res.data.effectiveMode, 'auto');
  assert.equal(res.data.source, 'project');
});

test('state：自动同步占锁时把 lockOwner 带给面板（删除按钮据此禁用）', async () => {
  const { root, methods, lock } = await harness();
  await methods.setMode({ root, patch: { mode: 'auto' } });
  lock.tryAcquire(root, 'auto');
  const state = await methods.state();
  assert.equal(state.data.workspaces[0].lockOwner, 'auto');
  lock.release(root, 'auto');
  const after = await methods.state();
  assert.equal(after.data.workspaces[0].lockOwner, undefined);
});

test('removeWorkspace：项目层只写预算时，归因到全局 defaultMode 而不是项目文件', async () => {
  const { mkdir, readFile, writeFile } = await import('node:fs/promises');
  const { join } = await import('node:path');
  const { root, store, methods } = await harness();
  await methods.setMode({ root, patch: { mode: 'manual' } });

  // 让删掉工作区之后仍由全局 defaultMode 启用它。
  const doc = JSON.parse(await readFile(store.globalPath, 'utf8'));
  doc.defaultMode = 'manual';
  await writeFile(store.globalPath, JSON.stringify(doc, null, 2), 'utf8');
  store.invalidate();

  // 项目层只写预算：mode 不是它给的，警告不能指向这个文件。
  await mkdir(join(root, '.dsh'), { recursive: true });
  await writeFile(join(root, '.dsh', 'idx.json'), JSON.stringify({ maxFilesPerTurn: 5 }), 'utf8');

  const res = await methods.removeWorkspace({ root });
  assert.equal(res.data.effectiveMode, 'manual');
  assert.equal(res.data.source, 'default');
  assert.match(res.data.globalPath, /idx-index\.json$/);
});

test('removeWorkspace：不注入 fake 时，真实删除 <root>/.idx（端到端到 state.js）', async () => {
  const { mkdir, writeFile } = await import('node:fs/promises');
  const { existsSync } = await import('node:fs');
  const { join } = await import('node:path');
  const { createRootLock } = await import('../lib/rootlock.js');
  const { normalizeRoot } = await import('../lib/scope.js');

  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-rpc-real-'));
  const root = join(home, 'proj');
  await mkdir(join(root, '.idx'), { recursive: true });
  await writeFile(join(root, '.idx', 'stat.tsv'), 'x\n', 'utf8');
  await writeFile(join(root, 'INDEX.md'), '# 代码索引\n', 'utf8');

  const store = createConfigStore({ dshHome: home });
  const budget = createBudget({ dshHome: home });
  const freshness = createFreshness({ store, cli: { status: async () => ({ ok: true, data: {} }) }, credentials: {}, budget });
  const methods = createRpcMethods({
    ctx: { get: () => undefined, sessions: { list: () => [] } },
    store,
    cli: { bin: '/fake/idx', available: () => true },
    budget,
    freshness,
    credentials: { resolve: async () => ({ value: 'sk-test' }) },
    onConfigChanged: () => {},
    lock: createRootLock(),
  });
  await methods.setMode({ root, patch: { mode: 'manual' } });

  const res = await methods.removeWorkspace({ root });
  assert.equal(res.data.removed, true);
  assert.equal(res.data.state.removed, true);
  assert.equal(existsSync(join(root, '.idx')), false);
  // 索引文件与项目配置不属于"删除"范围。
  assert.equal(existsSync(join(root, 'INDEX.md')), true);
  assert.equal((await store.readGlobal()).workspaces[normalizeRoot(root)], undefined);
});

test('status：把 cov 与"后缀非白名单"分布带给面板（文件类型选择器要用）', async () => {
  const { root, methods } = await harness();
  const res = await methods.status({ root });
  assert.equal(res.data.cov, 'bb49fb7394d2');
  assert.deepEqual(res.data.excluded.wrong_ext_top, [{ ext: 'vue', n: 2 }]);
});

test('rules：转发 idx rules 的 data；失败时 ok:true + data.error', async () => {
  const { root, methods, rulesCalls, setRulesFailure } = await harness();
  const ok = await methods.rules({ root });
  assert.deepEqual(rulesCalls, [root]);
  assert.deepEqual(ok.data.extensions, ['go', 'vue']);
  assert.equal(ok.data.builtin_extensions.length, 2);

  setRulesFailure('无法判定');
  const bad = await methods.rules({ root });
  assert.equal(bad.ok, true);
  assert.match(bad.data.error, /无法判定/);
  assert.equal(bad.data.code, 2);
});

test('setExtensions：把完整列表交给 idx，返回 change', async () => {
  const { root, methods, setExtensionsCalls, lock } = await harness();
  const res = await methods.setExtensions({ root, extensions: ['go', 'vue'] });
  assert.equal(res.ok, true);
  assert.deepEqual(setExtensionsCalls, [{ root, extensions: ['go', 'vue'] }]);
  assert.deepEqual(res.data.change.added, ['vue']);
  // 写完必须释放 rules 锁，否则之后的同步会被永久挡住。
  assert.equal(lock.ownerOf(root), undefined);
});

test('setExtensions：非法参数在起子进程前被拒', async () => {
  const { root, methods, setExtensionsCalls } = await harness();
  await assert.rejects(() => methods.setExtensions({ root, extensions: [] }), /非空/);
  await assert.rejects(() => methods.setExtensions({ root, extensions: 'go' }), /非空/);
  await assert.rejects(() => methods.setExtensions({ root, extensions: ['a/b'] }), /不合法/);
  await assert.rejects(() => methods.setExtensions({ root, extensions: ['g o'] }), /不合法/);
  await assert.rejects(() => methods.setExtensions({ root, extensions: Array.from({ length: 201 }, () => 'go') }), /最多 200/);
  assert.deepEqual(setExtensionsCalls, []);
});

test('setExtensions：有同步占着锁 / 任务在跑时拒绝，不并发改规则', async () => {
  const { root, methods, lock } = await harness();
  lock.tryAcquire(root, 'auto');
  await assert.rejects(() => methods.setExtensions({ root, extensions: ['go'] }), /回合末自动同步/);
  lock.release(root, 'auto');

  const { root: root2, methods: methods2 } = await harness({ syncDelayMs: 30 });
  await methods2.syncNow({ root: root2 });
  await assert.rejects(() => methods2.setExtensions({ root: root2, extensions: ['go'] }), /任务在跑/);
  await waitJob(methods2, root2);
});

test('setExtensions：idx 写盘失败时把原因透出，并释放锁', async () => {
  const { root, methods, lock, setSetExtensionsFailure } = await harness();
  setSetExtensionsFailure({ ok: false, code: 2, error: '后缀不合法' });
  await assert.rejects(() => methods.setExtensions({ root, extensions: ['go'] }), /后缀不合法/);
  assert.equal(lock.ownerOf(root), undefined);
});
