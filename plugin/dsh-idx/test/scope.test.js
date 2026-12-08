import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdir, mkdtemp, symlink } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { assertSafeRoot, normalizeRoot, projectRootOf } from '../lib/scope.js';

test('projectRootOf：命中最近的 .git', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-scope-'));
  const root = join(dir, 'repo');
  const deep = join(root, 'a', 'b');
  await mkdir(join(root, '.git'), { recursive: true });
  await mkdir(deep, { recursive: true });

  assert.equal(projectRootOf(deep), normalizeRoot(root));
});

test('projectRootOf：.dsh 也算项目根（无 VCS 的目录）', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-scope-'));
  const root = join(dir, 'plain');
  await mkdir(join(root, '.dsh'), { recursive: true });
  await mkdir(join(root, 'sub'), { recursive: true });

  assert.equal(projectRootOf(join(root, 'sub')), normalizeRoot(root));
});

test('projectRootOf：没有标记时回落 cwd', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-scope-'));
  assert.equal(projectRootOf(dir), normalizeRoot(dir));
});

test('assertSafeRoot：拒绝家目录与文件系统根', () => {
  assert.equal(assertSafeRoot('/', { home: '/Users/x' }).ok, false);
  assert.equal(assertSafeRoot('/Users/x', { home: '/Users/x' }).ok, false);
  assert.equal(assertSafeRoot('/Users/x/code/proj', { home: '/Users/x' }).ok, true);
});

test('normalizeRoot：去掉末尾分隔符', () => {
  assert.equal(normalizeRoot('/tmp/a/b/'), '/tmp/a/b');
  assert.equal(normalizeRoot('/'), '/');
});

test('normalizeRoot：符号链接解到真实路径（/tmp ↔ /private/tmp 这类）', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-real-'));
  const real = join(dir, 'real');
  const link = join(dir, 'link');
  await mkdir(real, { recursive: true });
  await symlink(real, link, 'dir');

  assert.equal(normalizeRoot(link), normalizeRoot(real));
  // 不存在的路径不抛错，退化成字符串规范化
  assert.equal(normalizeRoot(join(dir, 'not-yet')), join(dir, 'not-yet'));
});
