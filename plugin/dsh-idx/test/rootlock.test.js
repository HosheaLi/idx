import { test } from 'node:test';
import assert from 'node:assert/strict';

import { createRootLock } from '../lib/rootlock.js';

test('同一根同时只能有一个持有者，不同根互不影响', () => {
  const lock = createRootLock();
  assert.deepEqual(lock.tryAcquire('/a', 'auto'), { ok: true });
  assert.deepEqual(lock.tryAcquire('/a', 'sync'), { ok: false, owner: 'auto' });
  assert.deepEqual(lock.tryAcquire('/b', 'sync'), { ok: true });
  assert.equal(lock.ownerOf('/a'), 'auto');
});

test('release 只释放自己那把，不会误删别人的锁', () => {
  const lock = createRootLock();
  lock.tryAcquire('/a', 'auto');
  lock.release('/a', 'sync'); // 不是我占的
  assert.equal(lock.ownerOf('/a'), 'auto');
  lock.release('/a', 'auto');
  assert.equal(lock.ownerOf('/a'), undefined);
  assert.deepEqual(lock.tryAcquire('/a', 'build'), { ok: true });
});
