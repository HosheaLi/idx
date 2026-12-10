import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { removeStateDir, stateDirOf } from '../lib/state.js';

/** 临时项目目录。 */
async function project() {
  return mkdtemp(join(tmpdir(), 'dsh-idx-state-'));
}

test('stateDirOf：无版本控制目录 → <root>/.idx', async () => {
  const root = await project();
  assert.deepEqual(await stateDirOf(root), { dir: join(root, '.idx') });
});

test('stateDirOf：svn 目录 → <root>/.svn/idx', async () => {
  const root = await project();
  await mkdir(join(root, '.svn'), { recursive: true });
  assert.deepEqual(await stateDirOf(root), { dir: join(root, '.svn', 'idx') });
});

test('stateDirOf：git 用 --absolute-git-dir（worktree 下不是 <root>/.git）', async () => {
  const root = await project();
  const gitDir = join(root, '..', 'gitdir-of-worktree');
  await writeFile(join(root, '.git'), `gitdir: ${gitDir}\n`, 'utf8');
  const calls = [];
  const git = async (dir, args) => { calls.push([dir, ...args]); return gitDir; };
  assert.deepEqual(await stateDirOf(root, { git }), { dir: join(gitDir, 'idx') });
  assert.deepEqual(calls, [[root, 'rev-parse', '--absolute-git-dir']]);
});

test('stateDirOf：.idx.toml 声明 backend = "dir" 时优先于 .git', async () => {
  const root = await project();
  await mkdir(join(root, '.git'), { recursive: true });
  await writeFile(join(root, '.idx.toml'), 'backend = "dir"\n', 'utf8');
  let called = false;
  const git = async () => { called = true; return '/should/not/be/used'; };
  assert.deepEqual(await stateDirOf(root, { git }), { dir: join(root, '.idx') });
  assert.equal(called, false, '声明 dir 时不该再问 git');
});

test('stateDirOf：注释掉的 backend = "dir" 不算声明', async () => {
  const root = await project();
  await mkdir(join(root, '.git'), { recursive: true });
  await writeFile(join(root, '.idx.toml'), '# backend = "dir"\nbackend = "git"\n', 'utf8');
  const git = async () => '/gitdir';
  assert.deepEqual(await stateDirOf(root, { git }), { dir: join('/gitdir', 'idx') });
});

test('stateDirOf：git 解析失败返回原因，不猜路径', async () => {
  const root = await project();
  await mkdir(join(root, '.git'), { recursive: true });
  const res = await stateDirOf(root, { git: async () => undefined });
  assert.equal(res.dir, undefined);
  assert.match(res.reason, /git/);
});

test('removeStateDir：删掉状态目录，但绝不动 INDEX.md', async () => {
  const root = await project();
  const dir = join(root, '.idx');
  await mkdir(dir, { recursive: true });
  await writeFile(join(dir, 'stat.tsv'), 'x\n', 'utf8');
  const indexPath = join(root, 'INDEX.md');
  await writeFile(indexPath, '# 代码索引\n', 'utf8');
  await writeFile(join(root, '.idx.toml'), 'backend = "dir"\n', 'utf8');

  const res = await removeStateDir(root);
  assert.deepEqual(res, { removed: true, dir, existed: true });
  assert.equal(existsSync(dir), false);
  assert.equal(await readFile(indexPath, 'utf8'), '# 代码索引\n', 'INDEX.md 必须原样保留');
  assert.equal(existsSync(join(root, '.idx.toml')), true, '.idx.toml 必须原样保留');
});

test('removeStateDir：git 状态目录（注入 git 解析）', async () => {
  const root = await project();
  const gitDir = join(root, 'fake-git-dir');
  await mkdir(join(gitDir, 'idx'), { recursive: true });
  await writeFile(join(gitDir, 'idx', 'rejected.tsv'), '', 'utf8');
  await mkdir(join(root, '.git'), { recursive: true });

  const res = await removeStateDir(root, { git: async () => gitDir });
  assert.equal(res.removed, true);
  assert.equal(existsSync(join(gitDir, 'idx')), false);
});

test('removeStateDir：状态目录不存在时如实返回（不是错误）', async () => {
  const root = await project();
  const res = await removeStateDir(root);
  assert.deepEqual(res, { removed: false, dir: join(root, '.idx'), existed: false });
});

test('removeStateDir：清理后不影响项目其他文件', async () => {
  const root = await project();
  await mkdir(join(root, '.idx'), { recursive: true });
  await writeFile(join(root, 'main.go'), 'package main\n', 'utf8');
  await removeStateDir(root);
  assert.equal(await readFile(join(root, 'main.go'), 'utf8'), 'package main\n');
  await rm(root, { recursive: true, force: true });
});
