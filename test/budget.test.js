import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, readFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { createBudget, estimateCostYuan } from '../lib/budget.js';

test('estimateCostYuan：输入按 1 元/M、输出按 4 元/M 折上界', () => {
  assert.equal(estimateCostYuan({ tokensIn: 1_000_000, tokensOut: 0 }), 1);
  assert.equal(estimateCostYuan({ tokensIn: 0, tokensOut: 1_000_000 }), 4);
  assert.equal(estimateCostYuan({ tokensIn: 6008, tokensOut: 145 }), 0.006588);
});

test('createBudget：记账、读回、跨日累加', async () => {
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-budget-'));
  let fakeNow = new Date('2026-11-13T10:00:00');
  const budget = createBudget({ dshHome: home, now: () => fakeNow });

  assert.deepEqual(await budget.today(), { spendYuan: 0, calls: 0, files: 0 });
  await budget.record({ spendYuan: 0.05, calls: 10, files: 8 });
  await budget.record({ spendYuan: 0.02, calls: 4, files: 2 });
  assert.deepEqual(await budget.today(), { spendYuan: 0.07, calls: 14, files: 10 });

  const allowance = await budget.canSpend(0.1, 0.02);
  assert.equal(allowance.ok, true);
  assert.equal(allowance.remaining, 0.03);

  // 上界守卫：预估算成 0.05 时余额只剩 0.03，必须拒绝。
  const denied = await budget.canSpend(0.1, 0.05);
  assert.equal(denied.ok, false);

  // 跨日：新的一天从零开始，旧账还在。
  fakeNow = new Date('2026-11-14T09:00:00');
  assert.deepEqual(await budget.today(), { spendYuan: 0, calls: 0, files: 0 });
  const snap = await budget.snapshot();
  assert.equal(snap.days['2026-11-13'].spendYuan, 0.07);

  const raw = JSON.parse(await readFile(budget.path, 'utf8'));
  assert.equal(raw.version, 1);
});
