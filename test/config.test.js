import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdir, mkdtemp, readFile, symlink, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { normalizeRoot } from '../lib/scope.js';
import {
  CONFIG_VERSION,
  DEFAULT_ENTRY,
  createConfigStore,
  mergeEntries,
  normalizeEntry,
} from '../lib/config.js';

/** 临时目录夹具。 */
async function fixture() {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-config-'));
  const home = join(dir, 'home');
  const root = join(dir, 'proj');
  await mkdir(home, { recursive: true });
  await mkdir(root, { recursive: true });
  return { dir, home, root };
}

test('normalizeEntry：缺省值来自 DEFAULT_ENTRY', () => {
  assert.deepEqual(normalizeEntry(undefined), { ...DEFAULT_ENTRY });
});

test('normalizeEntry：拒绝非法 mode', () => {
  assert.throws(() => normalizeEntry({ mode: 'auto!' }, 'w'), /mode/);
});

test('normalizeEntry：拒绝 shared + auto 的组合', () => {
  assert.throws(() => normalizeEntry({ mode: 'auto', shared: true }, 'w'), /shared/);
});

test('normalizeEntry：预算必须是非负数', () => {
  assert.throws(() => normalizeEntry({ dailyBudgetYuan: -1 }, 'w'), /dailyBudgetYuan/);
  assert.throws(() => normalizeEntry({ maxFilesPerTurn: 0 }, 'w'), /maxFilesPerTurn/);
});

test('mergeEntries：项目层只覆盖它显式写过的字段', () => {
  const base = normalizeEntry({ mode: 'auto', dailyBudgetYuan: 5 }, 'global');
  const merged = mergeEntries(base, { maxFilesPerTurn: 2 }, 'project');
  assert.equal(merged.mode, 'auto');
  assert.equal(merged.dailyBudgetYuan, 5);
  assert.equal(merged.maxFilesPerTurn, 2);
});

test('createConfigStore：写盘后可读回，并保留未知顶层键', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  await store.write(root, { mode: 'auto' });

  const raw = JSON.parse(await readFile(store.globalPath, 'utf8'));
  assert.equal(raw.version, CONFIG_VERSION);
  assert.equal(raw.workspaces[normalizeRoot(root)].mode, 'auto');

  // 手工塞一个本插件不认识的键，再写一次，它必须还在。
  raw.futureKey = { hello: 1 };
  await writeFile(store.globalPath, JSON.stringify(raw), 'utf8');
  store.invalidate();
  await store.write(root, { maxFilesPerTurn: 3 });

  const again = JSON.parse(await readFile(store.globalPath, 'utf8'));
  assert.deepEqual(again.futureKey, { hello: 1 });
  assert.equal(again.workspaces[normalizeRoot(root)].maxFilesPerTurn, 3);

  const { entry } = await store.read(root);
  assert.equal(entry.mode, 'auto');
  assert.equal(entry.maxFilesPerTurn, 3);
});

test('createConfigStore：坏的全局文件拒绝覆盖', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  await mkdir(join(home, 'settings'), { recursive: true });
  await writeFile(store.globalPath, '{ 坏掉的 json', 'utf8');

  await assert.rejects(() => store.write(root, { mode: 'auto' }), /JSON/);
  // 原文件必须原样保留。
  assert.equal(await readFile(store.globalPath, 'utf8'), '{ 坏掉的 json');
});

test('createConfigStore：项目层覆盖全局层', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  await store.write(root, { mode: 'auto', maxFilesPerTurn: 8 });

  await mkdir(join(root, '.dsh'), { recursive: true });
  await writeFile(join(root, '.dsh', 'idx.json'), JSON.stringify({ mode: 'manual' }), 'utf8');

  const { entry, sources } = await store.read(root);
  assert.equal(entry.mode, 'manual');
  assert.equal(entry.maxFilesPerTurn, 8);
  assert.equal(sources.source, 'project');
});

test('createConfigStore：坏的配置项回落默认值而不是抛错', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  await mkdir(join(home, 'settings'), { recursive: true });
  await writeFile(store.globalPath, JSON.stringify({ workspaces: { [root]: { mode: 'nope' } } }), 'utf8');

  const { entry } = await store.read(root);
  assert.equal(entry.mode, DEFAULT_ENTRY.mode);
});

test('createConfigStore：同一目录的不同写法（符号链接）命中同一份配置', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-key-'));
  const real = join(dir, 'real');
  const link = join(dir, 'link');
  await mkdir(real, { recursive: true });
  await symlink(real, link, 'dir');
  const store = createConfigStore({ dshHome: join(dir, 'home') });

  await store.write(link, { mode: 'auto' }); // 用链接路径写
  const { entry } = await store.read(real); // 用真实路径读
  assert.equal(entry.mode, 'auto');

  await store.write(real, { maxFilesPerTurn: 4 }); // 写回不应新增第二个键
  const raw = JSON.parse(await readFile(store.globalPath, 'utf8'));
  assert.equal(Object.keys(raw.workspaces).length, 1);
  assert.equal(raw.workspaces[normalizeRoot(real)].mode, 'auto');
});
