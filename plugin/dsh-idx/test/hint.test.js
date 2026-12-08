import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import {
  HINT_PREFIX,
  appendTextBlock,
  buildHintText,
  createReadHint,
  indexPathOf,
  parseIndexedPaths,
  readTargetsOf,
} from '../lib/hint.js';

/** 造一个项目根 + INDEX.md，返回根与快照里的相对路径。 */
async function makeProject({ entries = ['src/a.ts'], status = 'CLEAN', drift = [] } = {}) {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-hint-'));
  const root = join(dir, 'proj');
  await mkdir(root, { recursive: true });
  const lines = ['# 代码索引', ''];
  for (const entry of entries) lines.push(`## ${entry} 0123456789ab`, 'F: 示例职责。', '');
  if (entries.length > 0) await writeFile(indexPathOf(root), lines.join('\n'), 'utf8');
  return { root, entries, status, drift };
}

/** 假依赖：绑定器把任何 agent 都算成同一个根。 */
function deps({ root, status = 'CLEAN', stale = [], mode = 'manual', cliThrows = false } = {}) {
  const calls = { status: 0, read: 0 };
  const store = {
    async read() {
      return { entry: { mode, shared: false } };
    },
  };
  const cli = {
    async status() {
      calls.status += 1;
      if (cliThrows) throw new Error('cli 炸了');
      return { ok: true, code: stale.length > 0 ? 1 : 0, data: { status, stale } };
    },
  };
  const binder = { rootOfAgent: () => root };
  return { store, cli, binder, calls };
}

/** 造一个 read 调用与它的结果。 */
function readCall(filePath, { agent = { id: 'a1' } } = {}) {
  return {
    exec: { name: 'read', arguments: { file_path: filePath }, agent },
    result: { content: [{ type: 'text', text: '1\tline one' }] },
  };
}

const accept = () => Promise.resolve({ kind: 'accept' });

test('parseIndexedPaths：相对路径还原成绝对路径，非条目行忽略', () => {
  const text = '# 代码索引\n\n<!-- idx-state: {"v":4} -->\n\n## a/b.ts 0123456789ab\nF: 职责。\n## c.md fedcba987654\n';
  const paths = parseIndexedPaths(text, '/repo');
  assert.deepEqual([...paths].sort(), ['/repo/a/b.ts', '/repo/c.md']);
});

test('readTargetsOf：相对路径按根拼接，绝对路径规范化', () => {
  assert.deepEqual(readTargetsOf({ file_path: 'src/a.ts' }, '/repo'), ['/repo/src/a.ts']);
  assert.deepEqual(readTargetsOf({ file_path: '/repo/./src/a.ts' }, '/repo'), ['/repo/src/a.ts']);
  assert.deepEqual(readTargetsOf({}, '/repo'), []);
});

test('appendTextBlock：相邻文本块合并，不新开块', () => {
  const blocks = appendTextBlock([{ type: 'text', text: 'x' }], '\ny');
  assert.equal(blocks.length, 1);
  assert.equal(blocks[0].text, 'x\ny');
});

test('buildHintText：三种新鲜度都有可执行指引', () => {
  assert.ok(buildHintText({ status: 'CLEAN' }).includes('idx_read'));
  assert.ok(buildHintText({ status: 'STALE', drift: 42 }).includes('STALE（漂移 42 个）'));
  assert.ok(buildHintText({}).includes('新鲜度未知'));
});

test('命中已索引文件：在结果末尾追加一行提示', async () => {
  const project = await makeProject({ entries: ['src/a.ts'] });
  const { store, cli, binder } = deps({ root: project.root });
  const hint = createReadHint({ binder, store, cli });

  const { exec, result } = readCall('src/a.ts');
  const out = await hint.postExecute(exec, result, accept);

  assert.equal(out.kind, 'accept');
  assert.equal(out.content.length, 1, '不新增块');
  assert.ok(out.content[0].text.startsWith('1\tline one'));
  assert.ok(out.content[0].text.includes(HINT_PREFIX));
  assert.ok(out.content[0].text.includes('idx_read'));
});

test('没索引的文件：原样返回', async () => {
  const project = await makeProject({ entries: ['src/a.ts'] });
  const { store, cli, binder } = deps({ root: project.root });
  const hint = createReadHint({ binder, store, cli });

  const { exec, result } = readCall('src/other.ts');
  const decision = { kind: 'accept' };
  const out = await hint.postExecute(exec, result, () => Promise.resolve(decision));
  assert.equal(out, decision);
});

test('mode=off：不提示', async () => {
  const project = await makeProject({ entries: ['src/a.ts'] });
  const { store, cli, binder } = deps({ root: project.root, mode: 'off' });
  const hint = createReadHint({ binder, store, cli });

  const { exec, result } = readCall('src/a.ts');
  const decision = { kind: 'accept' };
  const out = await hint.postExecute(exec, result, () => Promise.resolve(decision));
  assert.equal(out, decision);
});

test('失败结果 / 非 read 工具 / 已替换 value：都不提示', async () => {
  const project = await makeProject({ entries: ['src/a.ts'] });
  const { store, cli, binder } = deps({ root: project.root });
  const hint = createReadHint({ binder, store, cli });

  const failing = { ...readCall('src/a.ts').result, isError: true };
  const failedDecision = { kind: 'accept' };
  assert.equal(
    await hint.postExecute({ ...readCall('src/a.ts').exec }, failing, () => Promise.resolve(failedDecision)),
    failedDecision,
  );

  const bash = { name: 'bash', arguments: { command: 'cat src/a.ts' }, agent: { id: 'a2' } };
  const bashDecision = { kind: 'accept' };
  assert.equal(
    await hint.postExecute(bash, readCall('src/a.ts').result, () => Promise.resolve(bashDecision)),
    bashDecision,
  );

  const replaced = { kind: 'accept', value: 'x' };
  assert.equal(
    await hint.postExecute(readCall('src/a.ts').exec, readCall('src/a.ts').result, () => Promise.resolve(replaced)),
    replaced,
  );
});

test('同一文件只提示一次', async () => {
  const project = await makeProject({ entries: ['src/a.ts'] });
  const { store, cli, binder } = deps({ root: project.root });
  const hint = createReadHint({ binder, store, cli });
  const { exec, result } = readCall('src/a.ts');

  const first = await hint.postExecute(exec, result, accept);
  assert.ok(first.content[0].text.includes(HINT_PREFIX));

  const secondDecision = { kind: 'accept' };
  const second = await hint.postExecute(exec, result, () => Promise.resolve(secondDecision));
  assert.equal(second, secondDecision);
});

test('每个 agent 有提示上限', async () => {
  const entries = Array.from({ length: 5 }, (_, index) => `src/f${index}.ts`);
  const project = await makeProject({ entries });
  const { store, cli, binder } = deps({ root: project.root });
  const hint = createReadHint({ binder, store, cli, cap: 2 });

  const agent = { id: 'a1' }; // 同一个 agent 对象贯穿会话：账本按对象身份去重
  let hinted = 0;
  for (const entry of entries) {
    const { exec, result } = readCall(entry, { agent });
    const decision = { kind: 'accept' };
    const out = await hint.postExecute(exec, result, () => Promise.resolve(decision));
    if (out !== decision) hinted += 1;
  }
  assert.equal(hinted, 2);
});

test('新鲜度只查一次（60s 缓存），且失败不打断读取', async () => {
  const project = await makeProject({ entries: ['src/a.ts', 'src/b.ts'] });
  const throwing = deps({ root: project.root, cliThrows: true });
  const hint = createReadHint({ binder: throwing.binder, store: throwing.store, cli: throwing.cli });

  const a = await hint.postExecute(readCall('src/a.ts').exec, readCall('src/a.ts').result, accept);
  assert.ok(a.content[0].text.includes('新鲜度未知'));
  const b = await hint.postExecute(readCall('src/b.ts').exec, readCall('src/b.ts').result, accept);
  assert.ok(b.content[0].text.includes(HINT_PREFIX));
  assert.equal(throwing.calls.status, 1, '第二次走缓存');

  const project2 = await makeProject({ entries: ['src/a.ts'], status: 'STALE', drift: ['x', 'y', 'z'] });
  const busy = deps({ root: project2.root, status: 'STALE', stale: ['x', 'y', 'z'] });
  const hint2 = createReadHint({ binder: busy.binder, store: busy.store, cli: busy.cli });
  const out = await hint2.postExecute(readCall('src/a.ts').exec, readCall('src/a.ts').result, accept);
  assert.ok(out.content[0].text.includes('STALE（漂移 3 个）'));
});

test('INDEX.md 未变时不重复解析', async () => {
  const project = await makeProject({ entries: ['src/a.ts', 'src/b.ts'] });
  const { store, cli, binder } = deps({ root: project.root });
  let reads = 0;
  const { readFile, stat } = await import('node:fs/promises');
  const hint = createReadHint({
    binder,
    store,
    cli,
    readFileImpl: async (...args) => {
      reads += 1;
      return readFile(...args);
    },
    statImpl: stat,
  });

  // 同一文件的第二次读取命中"已提示"去重，所以换一个文件来触发查索引。
  await hint.postExecute(readCall('src/a.ts').exec, readCall('src/a.ts').result, accept);
  await hint.postExecute(readCall('src/b.ts').exec, readCall('src/b.ts').result, accept);
  assert.equal(reads, 1);

  // 快照被重写：mtime/size 变了要重新解析。
  await writeFile(indexPathOf(project.root), '## src/c.ts 0123456789ab\n## src/d.ts 0123456789ab\n', 'utf8');
  await hint.postExecute(readCall('src/c.ts').exec, readCall('src/c.ts').result, accept);
  assert.equal(reads, 2);
});
