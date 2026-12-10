import { test } from 'node:test';
import assert from 'node:assert/strict';

import { DEGRADE_AFTER, createFreshness } from '../lib/freshness.js';

/** 造一份假依赖：可配置漂移数、预算、凭据与同步结果。 */
function harness({ drift = 0, maxFilesPerTurn = 8, budgetOk = true, key = true, syncOk = true, statusOk = true, statusDelay, lock, mode = 'auto', meta = { version: 1, capabilities: { f_truncate_limit: 100 } } } = {}) {
  const calls = { status: 0, sync: 0, record: [] };
  // 漂移数与上限可随时改：真实世界里代码会被提交掉、用户会把上限调大。
  let currentDrift = drift;
  let currentCap = maxFilesPerTurn;
  const store = {
    async read() {
      return { entry: { mode, autoSync: true, dailyBudgetYuan: 1, maxFilesPerTurn: currentCap } };
    },
  };
  const cli = {
    available: () => true,
    async status() {
      calls.status += 1;
      if (statusDelay !== undefined) await statusDelay;
      if (!statusOk) return { ok: false, code: 3, error: '未建立索引' };
      return { ok: true, code: currentDrift === 0 ? 0 : 1, data: { status: currentDrift === 0 ? 'CLEAN' : 'STALE', src_kind: 'dir', src_id: 'x', stale: Array.from({ length: currentDrift }, (_, i) => `f${i}.js`) }, meta };
    },
    async sync() {
      calls.sync += 1;
      return { ok: syncOk, code: syncOk ? 0 : 3, text: '', summary: { changed: 1, calls: 2, tokensIn: 3000, tokensOut: 80 } };
    },
  };
  const budget = {
    async canSpend() {
      return { ok: budgetOk, spent: 0, remaining: budgetOk ? 1 : 0 };
    },
    async record(delta) {
      calls.record.push(delta);
    },
  };
  const credentials = { async resolve() { return key ? { value: 'sk-test' } : undefined; } };
  const logEntries = [];
  const log = { async append(entry) { logEntries.push(entry); } };
  const freshness = createFreshness({ store, cli, credentials, budget, lock, log });
  return {
    freshness,
    calls,
    logEntries,
    /** 改"下一次 status 报几个漂移"。 */
    setDrift(next) { currentDrift = next; },
    /** 改"单回合上限"（模拟用户在面板把上限调大）。 */
    setCap(next) { currentCap = next; },
  };
}

test('无漂移：不调用 sync', async () => {
  const { freshness, calls } = harness({ drift: 0 });
  assert.equal((await freshness.noteTurnEnd('/p')).action, 'skip');
  assert.equal(calls.status, 1);
  assert.equal(calls.sync, 0);
});

test('漂移在上限内：同步一次并记账', async () => {
  const { freshness, calls } = harness({ drift: 3 });
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'sync');
  assert.equal(calls.sync, 1);
  assert.equal(calls.record.length, 1);
  assert.ok(calls.record[0].spendYuan > 0);
});

test('二进制能力过期（旧口径）：不调用 sync，记一条可重装的错误', async () => {
  // 旧二进制没有 meta.capabilities —— 这正是 2026-12-10 那次事故的形态：
  // 自动同步每回合都把 P9 之前的 40/55 截断写进 INDEX.md。
  const { freshness, calls, logEntries } = harness({ drift: 3, meta: { version: 1 } });
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'skip');
  assert.equal(calls.sync, 0);
  assert.match(res.reason, /make install/);
  const errors = () => logEntries.filter((e) => e.kind === 'error');
  assert.equal(errors().length, 1);

  // 同一份过期二进制再跑：错误文案没变，不重复记日志（别把面板刷满）。
  await freshness.noteTurnEnd('/p');
  assert.equal(errors().length, 1);
});

test('二进制能力为旧上限 40：同样拒绝同步', async () => {
  const { freshness, calls } = harness({ drift: 3, meta: { version: 1, capabilities: { f_truncate_limit: 40 } } });
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'skip');
  assert.equal(calls.sync, 0);
  assert.match(res.reason, /40/);
});

test('漂移超上限：不进 sync；连续 3 次后降级', async () => {
  const { freshness, calls } = harness({ drift: 20, maxFilesPerTurn: 8 });
  for (let i = 0; i < DEGRADE_AFTER; i += 1) {
    const res = await freshness.noteTurnEnd('/p');
    // 第 DEGRADE_AFTER 次就返回 degraded（降级与"本次没做"是同一次决定）。
    assert.equal(res.action, i + 1 === DEGRADE_AFTER ? 'degraded' : 'deferred');
  }
  assert.equal(calls.sync, 0);
  assert.equal((await freshness.noteTurnEnd('/p')).action, 'degraded');
  assert.equal(calls.sync, 0);
});

test('预算不够：不花钱并累计降级', async () => {
  const { freshness, calls } = harness({ drift: 2, budgetOk: false });
  assert.equal((await freshness.noteTurnEnd('/p')).action, 'deferred');
  assert.equal(calls.sync, 0);
});

test('没有凭据：跳过并给出原因', async () => {
  const { freshness, calls } = harness({ drift: 2, key: false });
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'skip');
  assert.match(res.reason, /DEEPSEEK_API_KEY/);
  assert.equal(calls.sync, 0);
});

test('sync 失败：记错误、不记账', async () => {
  const { freshness, calls } = harness({ drift: 2, syncOk: false });
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'skip');
  assert.match(res.reason, /sync 失败/);
  assert.equal(calls.record.length, 0);
});

test('单飞：同步在途时第二次只标 pending', async () => {
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const { freshness, calls } = harness({ drift: 2, statusDelay: gate });

  const first = freshness.noteTurnEnd('/p');
  const second = await freshness.noteTurnEnd('/p');
  assert.equal(second.action, 'deferred');
  assert.match(second.reason, /已有同步在跑/);

  release();
  assert.equal((await first).action, 'sync');
  assert.equal(calls.sync, 1);
});

test('reset 清掉降级，允许重试', async () => {
  const { freshness, calls } = harness({ drift: 20, maxFilesPerTurn: 8 });
  for (let i = 0; i < DEGRADE_AFTER; i += 1) await freshness.noteTurnEnd('/p');
  assert.equal((await freshness.noteTurnEnd('/p')).action, 'degraded');

  freshness.reset('/p');
  assert.equal(calls.sync, 0);
  assert.notEqual((await freshness.noteTurnEnd('/p')).action, 'degraded');
});

test('降级后漂移归零：下一回合自动解除降级（不靠一个面板上不存在的按钮）', async () => {
  const { freshness, calls, logEntries, setDrift } = harness({ drift: 20, maxFilesPerTurn: 8 });
  for (let i = 0; i < DEGRADE_AFTER; i += 1) await freshness.noteTurnEnd('/p');
  assert.equal(freshness.stateOf('/p').degraded, true);

  // 面板手动同步（或别的会话、另一台机器）把漂移追平了。原来这里会永久卡在
  // 「已降级 + 一个陈旧的漂移数」，用户点「同步」看到 0 个文件无从对上。
  setDrift(0);
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'skip');
  assert.equal(freshness.stateOf('/p').degraded, false);
  assert.equal(freshness.stateOf('/p').lastError, undefined);
  assert.equal(freshness.stateOf('/p').lastDrift, 0);
  assert.equal(calls.sync, 0, '没漂移绝不花钱');
  assert.ok(logEntries.some((entry) => entry.kind === 'note' && /解除降级/.test(entry.text)));
});

test('降级后闸门放宽：条件不再成立就恢复自动同步（调大上限就是"手动处理"）', async () => {
  const { freshness, calls, setCap } = harness({ drift: 20, maxFilesPerTurn: 8 });
  for (let i = 0; i < DEGRADE_AFTER; i += 1) await freshness.noteTurnEnd('/p');
  assert.equal(freshness.stateOf('/p').degraded, true);

  setCap(30); // 20 个漂移现在在上限内
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'sync');
  assert.equal(calls.sync, 1);
  assert.equal(freshness.stateOf('/p').degraded, false);
  assert.equal(freshness.stateOf('/p').lastError, undefined);
});

test('降级后仍然追不平：继续停手，每回合只花一次零成本 status', async () => {
  const { freshness, calls } = harness({ drift: 20, maxFilesPerTurn: 8 });
  for (let i = 0; i < DEGRADE_AFTER; i += 1) await freshness.noteTurnEnd('/p');
  const before = calls.status;
  assert.equal((await freshness.noteTurnEnd('/p')).action, 'degraded');
  assert.equal(calls.status, before + 1);
  assert.equal(calls.sync, 0);
  assert.equal(freshness.stateOf('/p').degraded, true);
});

test('settle：手动同步成功后卡片立刻回到正常态', () => {
  const { freshness } = harness({ drift: 20, maxFilesPerTurn: 8 });
  const state = freshness.stateOf('/p');
  state.degraded = true;
  state.deferred = 3;
  state.lastError = '漂移 32 个 > 本回合上限 20';

  freshness.settle('/p');
  assert.equal(state.degraded, false);
  assert.equal(state.deferred, 0);
  assert.equal(state.lastError, undefined);
  assert.equal(state.lastDrift, 0);
  assert.equal(typeof state.lastSyncAt, 'string');
});

test('撞车：共享锁被别人占着时，回合末同步让路（不排队、不花钱）', async () => {
  const { createRootLock } = await import('../lib/rootlock.js');
  const lock = createRootLock();
  const { freshness, calls } = harness({ drift: 3, lock });

  lock.tryAcquire('/p', 'sync');
  const res = await freshness.noteTurnEnd('/p');
  assert.equal(res.action, 'deferred');
  assert.match(res.reason, /sync/);
  assert.equal(calls.sync, 0, '一次模型调用都没发');
  assert.equal(calls.status, 0, '锁挡在最前面，连 status 都不查');
});

test('今日动态：自动同步成功记一笔（工作区、文件数、花费）', async () => {
  const { freshness, logEntries } = harness({ drift: 3 });
  await freshness.noteTurnEnd('/p');
  assert.equal(logEntries.length, 1);
  assert.equal(logEntries[0].kind, 'sync');
  assert.equal(logEntries[0].source, 'auto');
  assert.equal(logEntries[0].root, '/p');
  assert.equal(logEntries[0].files, 3);
  assert.ok(logEntries[0].yuan > 0);
});

test('今日动态：无凭据与 sync 失败都记 error；未花钱的动作不记', async () => {
  const noKey = harness({ drift: 3, key: false });
  await noKey.freshness.noteTurnEnd('/p');
  assert.equal(noKey.logEntries.length, 1);
  assert.equal(noKey.logEntries[0].kind, 'error');
  assert.match(noKey.logEntries[0].text, /凭据|DEEPSEEK_API_KEY/);

  const failed = harness({ drift: 3, syncOk: false });
  await failed.freshness.noteTurnEnd('/p');
  assert.equal(failed.logEntries[0].kind, 'error');

  const clean = harness({ drift: 0 });
  await clean.freshness.noteTurnEnd('/p');
  assert.equal(clean.logEntries.length, 0, '无漂移不记，避免刷屏');
});

test('今日动态：降级只在发生的那一刻记一次，之后不重复', async () => {
  const { freshness, logEntries } = harness({ drift: 20, maxFilesPerTurn: 8 });
  for (let i = 0; i < DEGRADE_AFTER + 2; i += 1) await freshness.noteTurnEnd('/p');
  const notes = logEntries.filter((entry) => entry.kind === 'note');
  assert.equal(notes.length, 1, `只记一次降级，实际 ${notes.length}`);
  assert.match(notes[0].text, /已降级/);
});

test('今日动态：检测到漂移但没同步也记（超上限 / 预算不够）', async () => {
  const overCap = harness({ drift: 20, maxFilesPerTurn: 8 });
  await overCap.freshness.noteTurnEnd('/p');
  const capEntry = overCap.logEntries.find((entry) => entry.kind === 'drift');
  assert.ok(capEntry !== undefined, '超上限要记一条漂移');
  assert.equal(capEntry.files, 20);
  assert.equal(capEntry.ok, false);
  assert.match(capEntry.text, /超过单回合上限|>>>|> 单回合上限/);
  assert.equal(overCap.calls.sync, 0);

  const broke = harness({ drift: 3, budgetOk: false });
  await broke.freshness.noteTurnEnd('/p');
  const budgetEntry = broke.logEntries.find((entry) => entry.kind === 'drift');
  assert.ok(budgetEntry !== undefined, '预算不够要记一条漂移');
  assert.match(budgetEntry.text, /预算不够/);
  assert.equal(broke.calls.sync, 0);
});

test('今日动态：仅工具模式看见漂移就记，同一漂移数只记一次', async () => {
  const manual = harness({ mode: 'manual', drift: 4 });
  await manual.freshness.noteTurnEnd('/p');
  await manual.freshness.noteTurnEnd('/p');
  const drifts = manual.logEntries.filter((entry) => entry.kind === 'drift');
  assert.equal(drifts.length, 1, `同一漂移只记一次，实际 ${drifts.length}`);
  assert.match(drifts[0].text, /仅工具模式/);
  assert.equal(drifts[0].files, 4);
  assert.equal(manual.calls.sync, 0, '仅工具模式绝不自动花钱');

  // 漂移数变了，再记一条（说明"又落后了一截"）。
  const changed = harness({ mode: 'manual', drift: 9 });
  await changed.freshness.noteTurnEnd('/p');
  assert.equal(changed.logEntries.filter((entry) => entry.kind === 'drift').length, 1);
  assert.equal(changed.logEntries[0].files, 9);

  // 干净时不记。
  const clean = harness({ mode: 'manual', drift: 0 });
  await clean.freshness.noteTurnEnd('/p');
  assert.equal(clean.logEntries.length, 0);
});
