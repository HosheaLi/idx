import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdir, mkdtemp, readFile, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { createBudget, estimateCostYuan } from '../lib/budget.js';

test('estimateCostYuan：输入按 1 元/M、输出按 4 元/M 折上界', () => {
  assert.equal(estimateCostYuan({ tokensIn: 1_000_000, tokensOut: 0 }), 1);
  assert.equal(estimateCostYuan({ tokensIn: 0, tokensOut: 1_000_000 }), 4);
  assert.equal(estimateCostYuan({ tokensIn: 6008, tokensOut: 145 }), 0.006588);
});

test('createBudget：按工作区分账，合计 = 各自之和', async () => {
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-budget-'));
  let fakeNow = new Date('2026-11-13T10:00:00');
  const budget = createBudget({ dshHome: home, now: () => fakeNow });

  assert.deepEqual(await budget.today(), { spendYuan: 0, calls: 0, files: 0 });
  await budget.record({ root: '/p1', spendYuan: 0.05, calls: 10, files: 8 });
  await budget.record({ root: '/p1', spendYuan: 0.02, calls: 4, files: 2 });
  await budget.record({ root: '/p2', spendYuan: 0.3, calls: 100, files: 60 });

  assert.deepEqual(await budget.todayOf('/p1'), { spendYuan: 0.07, calls: 14, files: 10 });
  assert.deepEqual(await budget.todayOf('/p2'), { spendYuan: 0.3, calls: 100, files: 60 });
  assert.deepEqual(await budget.todayOf('/never'), { spendYuan: 0, calls: 0, files: 0 });
  assert.deepEqual(await budget.today(), { spendYuan: 0.37, calls: 114, files: 70 });

  // 上限按工作区算：p2 花掉 0.3 不该吃掉 p1 的额度。
  const p1 = await budget.canSpend('/p1', 0.1, 0.02);
  assert.equal(p1.ok, true);
  assert.equal(p1.remaining, 0.03);
  assert.equal((await budget.canSpend('/p1', 0.1, 0.05)).ok, false);
  assert.equal((await budget.canSpend('/p2', 0.1, 0.01)).ok, false, 'p2 自己已经超了');

  // 跨日：新的一天从零开始，旧账还在。
  fakeNow = new Date('2026-11-14T09:00:00');
  assert.deepEqual(await budget.today(), { spendYuan: 0, calls: 0, files: 0 });
  const snap = await budget.snapshot();
  assert.equal(snap.days['2026-11-13'].spendYuan, 0.37);
  assert.equal(snap.days['2026-11-13'].byRoot['/p2'].spendYuan, 0.3);

  const raw = JSON.parse(await readFile(budget.path, 'utf8'));
  assert.equal(raw.version, 2);
});

test('v1 账本（无 byRoot）可读：合计保留，分工作区从零起算', async () => {
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-budget-v1-'));
  const path = join(home, 'settings', 'idx-budget.json');
  await mkdir(join(home, 'settings'), { recursive: true });
  await writeFile(path, JSON.stringify({ version: 1, days: { [dayKeyOf(new Date())]: { spendYuan: 0.5, calls: 42, files: 20 } } }), 'utf8');

  const budget = createBudget({ dshHome: home });
  assert.deepEqual(await budget.today(), { spendYuan: 0.5, calls: 42, files: 20 });
  assert.deepEqual(await budget.todayOf('/any'), { spendYuan: 0, calls: 0, files: 0 });
  assert.equal((await budget.canSpend('/any', 0.1, 0.05)).ok, true);

  await budget.record({ root: '/any', spendYuan: 0.01, calls: 2, files: 1 });
  const raw = JSON.parse(await readFile(path, 'utf8'));
  assert.equal(raw.version, 2);
  assert.equal(raw.days[dayKeyOf(new Date())].spendYuan, 0.51);
  assert.equal(raw.days[dayKeyOf(new Date())].byRoot['/any'].spendYuan, 0.01);
});

/** 本地时区的 `YYYY-MM-DD`（与账本口径一致）。 */
function dayKeyOf(date) {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

test('createBudget：并发 record 不丢账、不撞临时文件', async () => {
  const home = await mkdtemp(join(tmpdir(), 'dsh-idx-budget-concurrent-'));
  const budget = createBudget({ dshHome: home });

  // 多个工作区同时同步时，record 会并发进入"读整份账本 → 改 → 写回"。
  // 串行化之前：同一进程共用 `<path>.<pid>.tmp`，后一个 rename 会 ENOENT；
  // 即使不撞文件名，后写覆盖先写也会丢掉一笔钱（账本因此不再能拦住超支）。
  await Promise.all([
    budget.record({ root: '/p1', spendYuan: 1, calls: 1, files: 1 }),
    budget.record({ root: '/p2', spendYuan: 2, calls: 2, files: 2 }),
    budget.record({ root: '/p3', spendYuan: 3, calls: 3, files: 3 }),
  ]);

  assert.deepEqual(await budget.today(), { spendYuan: 6, calls: 6, files: 6 });
  const p1 = await budget.todayOf('/p1');
  const p2 = await budget.todayOf('/p2');
  const p3 = await budget.todayOf('/p3');
  assert.equal(p1.spendYuan + p2.spendYuan + p3.spendYuan, 6);
  assert.deepEqual(p2, { spendYuan: 2, calls: 2, files: 2 });
  assert.deepEqual(p3, { spendYuan: 3, calls: 3, files: 3 });
});
