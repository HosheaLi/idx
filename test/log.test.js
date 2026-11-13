import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, readFile, writeFile, mkdir } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';

import { MAX_ENTRIES, createIndexLog } from '../lib/log.js';

async function home() {
  return mkdtemp(join(tmpdir(), 'dsh-idx-log-'));
}

test('append：写进当天日志，读回来字段齐全', async () => {
  const dshHome = await home();
  const log = createIndexLog({ dshHome, now: () => new Date('2026-11-14T01:40:00') });

  await log.append({ root: '/p1', kind: 'sync', ok: true, source: 'auto', files: 3, yuan: 0.018 });
  const { day, entries } = await log.today();
  assert.equal(day, '2026-11-14');
  assert.equal(entries.length, 1);
  assert.deepEqual(entries[0], {
    at: new Date('2026-11-14T01:40:00').toISOString(),
    root: '/p1', kind: 'sync', ok: true, source: 'auto', files: 3, yuan: 0.018, text: '',
  });

  const raw = JSON.parse(await readFile(log.path, 'utf8'));
  assert.equal(raw.day, '2026-11-14');
  assert.equal(raw.entries.length, 1);
});

test('跨日：只留当天，新的一天从空开始', async () => {
  const dshHome = await home();
  let fakeNow = new Date('2026-11-13T23:59:00');
  const log = createIndexLog({ dshHome, now: () => fakeNow });

  await log.append({ root: '/p1', kind: 'sync', ok: true, files: 2 });
  assert.equal((await log.today()).entries.length, 1);

  fakeNow = new Date('2026-11-14T00:01:00');
  assert.deepEqual(await log.today(), { day: '2026-11-14', entries: [] });

  await log.append({ root: '/p2', kind: 'build', ok: true });
  const { entries } = await log.today();
  assert.equal(entries.length, 1, '昨天的账不跟到今天');
  assert.equal(entries[0].root, '/p2');
});

test(`上限 ${MAX_ENTRIES} 条：超出丢最旧的`, async () => {
  const dshHome = await home();
  const log = createIndexLog({ dshHome });
  for (let i = 0; i < MAX_ENTRIES + 5; i += 1) {
    await log.append({ root: `/p${i}`, kind: 'sync', ok: true });
  }
  const { entries } = await log.today();
  assert.equal(entries.length, MAX_ENTRIES);
  assert.equal(entries.at(-1).root, `/p${MAX_ENTRIES + 4}`, '保留最近的');
  assert.equal(entries[0].root, '/p5', '最旧的 5 条被丢掉');
});

test('并发追加不丢条目（写入串行化）', async () => {
  const dshHome = await home();
  const log = createIndexLog({ dshHome });
  await Promise.all(Array.from({ length: 12 }, (_, i) => log.append({ root: `/c${i}`, kind: 'sync', ok: true })));
  const { entries } = await log.today();
  assert.equal(entries.length, 12);
  assert.deepEqual(new Set(entries.map((entry) => entry.root)), new Set(Array.from({ length: 12 }, (_, i) => `/c${i}`)));
});

test('坏文件按空处理，不抛错', async () => {
  const dshHome = await home();
  const path = join(dshHome, 'settings', 'idx-log.json');
  await mkdir(dirname(path), { recursive: true });
  await writeFile(path, '{不是 JSON', 'utf8');

  const log = createIndexLog({ dshHome });
  assert.deepEqual((await log.today()).entries, []);
  await log.append({ root: '/p1', kind: 'sync', ok: true });
  assert.equal((await log.today()).entries.length, 1, '还能正常写回');
});

test('字段兜底：未知 kind 变 note、超长文本截断、NaN 丢弃', async () => {
  const dshHome = await home();
  const log = createIndexLog({ dshHome });
  await log.append({ root: '/p1', kind: 'nope', ok: false, text: 'x'.repeat(1000), files: Number.NaN, yuan: 1 });
  const entry = (await log.today()).entries[0];
  assert.equal(entry.kind, 'note');
  assert.equal(entry.text.length, 300);
  assert.equal(entry.files, undefined);
  assert.equal(entry.yuan, 1);
  assert.equal(entry.ok, false);
});
