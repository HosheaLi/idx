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

async function harness() {
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-rpc-'));
  const root = join(home, 'proj');
  const store = createConfigStore({ dshHome: home });
  const cli = {
    bin: '/fake/idx',
    available: () => true,
    async status() {
      return { ok: true, code: 1, data: { status: 'STALE', src_kind: 'dir', src_id: 'x', stale: ['a.js'], missing: [] } };
    },
    async sync() {
      return { ok: true, code: 0, text: '同步完成', summary: { changed: 1, calls: 2, tokensIn: 3000, tokensOut: 80 } };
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
  });
  return { home, root, store, methods, budget };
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

test('syncNow：记账并返回花费', async () => {
  const { root, methods, budget } = await harness();
  const res = await methods.syncNow({ root });
  assert.equal(res.ok, true);
  assert.ok(res.data.yuan > 0);
  const today = await budget.today();
  assert.ok(today.spendYuan > 0);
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
