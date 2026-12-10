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

test('DEFAULT_ENTRY：自动同步闸门为每天 5 元、单回合 100 个文件', () => {
  assert.equal(DEFAULT_ENTRY.dailyBudgetYuan, 5);
  assert.equal(DEFAULT_ENTRY.maxFilesPerTurn, 100);
  const entry = normalizeEntry({});
  assert.equal(entry.dailyBudgetYuan, 5);
  assert.equal(entry.maxFilesPerTurn, 100);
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

test('createConfigStore：remove 摘掉一个工作区，其他工作区与未知键保留', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  const other = join(home, '..', 'other');
  await store.write(root, { mode: 'auto' });
  await store.write(other, { mode: 'manual' });

  const raw = JSON.parse(await readFile(store.globalPath, 'utf8'));
  raw.futureKey = { hello: 1 };
  await writeFile(store.globalPath, JSON.stringify(raw), 'utf8');
  store.invalidate();

  const removed = await store.remove(root);
  assert.equal(removed.removed, true);
  assert.equal(removed.entry.mode, 'auto');

  const again = JSON.parse(await readFile(store.globalPath, 'utf8'));
  assert.deepEqual(again.futureKey, { hello: 1 });
  assert.equal(Object.hasOwn(again.workspaces, normalizeRoot(root)), false);
  assert.equal(again.workspaces[normalizeRoot(other)].mode, 'manual');
});

test('createConfigStore：remove 不存在的键是 no-op，一个字节都不写', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  await mkdir(join(home, 'settings'), { recursive: true });
  // 故意用非标准格式：一旦被重写就会被 JSON.stringify 规范化，断言立刻能发现。
  const original = '{"workspaces":{}}';
  await writeFile(store.globalPath, original, 'utf8');

  const removed = await store.remove(root);
  assert.equal(removed.removed, false);
  assert.equal(await readFile(store.globalPath, 'utf8'), original);
});

test('createConfigStore：remove 坏的全局文件拒绝覆盖', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  await mkdir(join(home, 'settings'), { recursive: true });
  await writeFile(store.globalPath, '{ 坏掉的 json', 'utf8');

  await assert.rejects(() => store.remove(root), /JSON/);
  assert.equal(await readFile(store.globalPath, 'utf8'), '{ 坏掉的 json');
});

test('createConfigStore：remove 用真实路径删掉符号链接键', async () => {
  const { dir } = await fixture();
  const real = join(dir, 'real');
  const link = join(dir, 'link');
  await mkdir(real, { recursive: true });
  await symlink(real, link, 'dir');
  const store = createConfigStore({ dshHome: join(dir, 'home') });

  await store.write(link, { mode: 'auto' });
  const removed = await store.remove(real); // 用真实路径删
  assert.equal(removed.removed, true);
  assert.deepEqual(Object.keys((await store.readGlobal()).workspaces ?? {}), []);
});

test('createConfigStore：sources.projectMode 只在项目层显式写 mode 时出现', async () => {
  const { home, root } = await fixture();
  const store = createConfigStore({ dshHome: home });
  await store.write(root, { mode: 'auto' });

  await mkdir(join(root, '.dsh'), { recursive: true });
  await writeFile(join(root, '.dsh', 'idx.json'), JSON.stringify({ maxFilesPerTurn: 4 }), 'utf8');
  const budgetOnly = await store.read(root);
  assert.equal(budgetOnly.entry.mode, 'auto'); // 全局层提供
  assert.equal(budgetOnly.sources.source, 'project');
  assert.equal(budgetOnly.sources.projectMode, undefined, '只写预算不算"项目层设了 mode"');

  await writeFile(join(root, '.dsh', 'idx.json'), JSON.stringify({ mode: 'manual' }), 'utf8');
  const withMode = await store.read(root);
  assert.equal(withMode.sources.projectMode, 'manual');
});

test('createConfigStore：并发写两个工作区不丢配置、不撞临时文件', async () => {
  const { home, dir } = await fixture();
  const store = createConfigStore({ dshHome: home });
  const p1 = join(dir, 'p1');
  const p2 = join(dir, 'p2');
  await mkdir(p1, { recursive: true });
  await mkdir(p2, { recursive: true });

  // 面板可能同时保存两个工作区。读-改-写不串行时：两边都基于同一份旧文档写回，
  // 后写覆盖先写（丢一个工作区），同一进程还会撞同一个 `.tmp` 文件名导致 rename ENOENT。
  await Promise.all([
    store.write(p1, { mode: 'auto' }),
    store.write(p2, { mode: 'manual' }),
  ]);

  const raw = JSON.parse(await readFile(store.globalPath, 'utf8'));
  assert.equal(raw.workspaces[normalizeRoot(p1)].mode, 'auto');
  assert.equal(raw.workspaces[normalizeRoot(p2)].mode, 'manual');
  assert.equal((await store.read(p1)).entry.mode, 'auto');
  assert.equal((await store.read(p2)).entry.mode, 'manual');
});
