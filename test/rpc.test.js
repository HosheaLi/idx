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

async function harness({ syncDelayMs = 0, changed = 1 } = {}) {
  const logEntries = [];
  const log = { async append(entry) { logEntries.push(entry); }, async today() { return { day: '2026-11-14', entries: logEntries }; } };
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-rpc-'));
  const root = join(home, 'proj');
  const store = createConfigStore({ dshHome: home });
  // 漂移数可改：拆"降级 → 手动同步 → 解除"这条链路时要用。
  let drift = 1;
  const cli = {
    bin: '/fake/idx',
    available: () => true,
    async status() {
      return { ok: true, code: drift === 0 ? 0 : 1, data: { status: drift === 0 ? 'CLEAN' : 'STALE', src_kind: 'dir', src_id: 'x', stale: Array.from({ length: drift }, (_, i) => `f${i}.js`), missing: [] } };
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
  const methods = createRpcMethods({
    ctx: { get: () => undefined, sessions: { list: () => [] } },
    store,
    cli,
    budget,
    freshness,
    credentials: { resolve: async () => ({ value: 'sk-test' }) },
    onConfigChanged: () => {},
    log,
  });
  return {
    home,
    root,
    store,
    methods,
    budget,
    logEntries,
    freshness,
    /** 改"下一次 status 报几个漂移"。 */
    setDrift(next) { drift = next; },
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
