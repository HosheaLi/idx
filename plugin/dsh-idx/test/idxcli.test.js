import { test } from 'node:test';
import assert from 'node:assert/strict';
import { chmod, mkdtemp, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { createIdxCli, parseSyncSummary } from '../lib/idxcli.js';

/** 造一个假 idx：按第一个参数输出预设内容与退出码。 */
async function fakeBin(body) {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-cli-'));
  const bin = join(dir, 'idx');
  await writeFile(bin, `#!/bin/sh\n${body}\n`, 'utf8');
  await chmod(bin, 0o755);
  return bin;
}

test('parseSyncSummary：解析真实的汇总行', () => {
  const line = '已更新索引（增量）：覆盖 21 个文件 | src_id abc | 更新 1 新增 0 删除 0 未变 20 级联 0 | 丢弃 2 退役 0 | 模型调用 2（缓存命中 0）| tokens 输入 6008 / 输出 145 | 排除 2';
  const s = parseSyncSummary(line);
  assert.equal(s.changed, 3);
  assert.equal(s.calls, 2);
  assert.equal(s.tokensIn, 6008);
  assert.equal(s.tokensOut, 145);
});

test('parseSyncSummary：解析失败时全 0，不猜', () => {
  assert.deepEqual(parseSyncSummary('随便什么'), { changed: 0, calls: 0, tokensIn: 0, tokensOut: 0 });
});

test('status：exit 1（有漂移）仍是成功，返回 data', async () => {
  const json = JSON.stringify({ success: true, data: { status: 'STALE', src_kind: 'dir', stale: ['a.js'] } });
  const bin = await fakeBin(`printf '%s' ${JSON.stringify(json)}\nexit 1`);
  const cli = createIdxCli({ bin });

  const res = await cli.status('/tmp');
  assert.equal(res.ok, true);
  assert.equal(res.data.status, 'STALE');
  assert.deepEqual(res.data.stale, ['a.js']);
});

test('status：未建立索引（exit 3）给出 stderr 原文', async () => {
  const bin = await fakeBin(`echo '未建立索引' >&2\nexit 3`);
  const cli = createIdxCli({ bin });

  const res = await cli.status('/tmp');
  assert.equal(res.ok, false);
  assert.equal(res.code, 3);
  assert.match(res.error, /未建立索引/);
});

test('二进制不存在时 available=false，status 仍不抛', async () => {
  const cli = createIdxCli({ bin: '/nonexistent/idx-dsh-test' });
  assert.equal(cli.available(), false);
  const res = await cli.status('/tmp');
  assert.equal(res.ok, false);
});

test('sync：解析账目并透传退出码', async () => {
  const bin = await fakeBin(`echo '已更新索引（增量）：更新 2 新增 1 删除 0 未变 3 | 丢弃 0 | 模型调用 6（缓存命中 0）| tokens 输入 9000 / 输出 200'\nexit 0`);
  const cli = createIdxCli({ bin });

  const res = await cli.sync('/tmp', {});
  assert.equal(res.ok, true);
  assert.equal(res.summary.changed, 3);
  assert.equal(res.summary.calls, 6);
  assert.equal(res.summary.tokensIn, 9000);
});

test('resolveCredential：服务未注册时给出可执行建议', async () => {
  const { resolveCredential } = await import('../lib/idxcli.js');
  const res = await resolveCredential(() => undefined);
  assert.equal(res.ok, false);
  assert.match(res.reason, /设置 → 模型/);
});

test('resolveCredential：getter 每次现取（apply 时服务还没注册也能拿到）', async () => {
  const { resolveCredential } = await import('../lib/idxcli.js');
  let service;
  const getter = () => service;
  // 模拟"先取一次"，再让服务上线。
  service = { resolve: async () => ({ value: 'sk-live' }) };
  const res = await resolveCredential(getter);
  assert.equal(res.ok, true);
  assert.equal(res.env.DEEPSEEK_API_KEY, 'sk-live');
});

test('resolveCredential：空值算未配置，并提示去哪里配', async () => {
  const { resolveCredential } = await import('../lib/idxcli.js');
  const res = await resolveCredential({ resolve: async () => ({ value: '' }) });
  assert.equal(res.ok, false);
  assert.match(res.reason, /DEEPSEEK_API_KEY/);
  assert.match(res.reason, /设置 → 模型/);
});

test('run：spawn 同步抛错时返回 {code:-1}，不去引用未初始化的 timer', async () => {
  const cli = createIdxCli({
    bin: '/bin/true',
    spawnImpl: () => { throw new Error('spawn 直接失败'); },
  });
  // 旧实现在 catch 里调用 settle → 访问 TDZ 中的 `timer`，Promise 以 ReferenceError
  // 拒绝而不是返回一个可读的失败结果（调用方只看到 "Cannot access 'timer'..."）。
  const res = await cli.run([], { root: '/tmp' });
  assert.equal(res.code, -1);
  assert.match(res.stderr, /spawn 直接失败/);
  assert.equal(res.timedOut, false);
});
