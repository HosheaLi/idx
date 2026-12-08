/**
 * 项目根级的互斥锁：**同一个仓库同时只允许一个同步/建索引进程**。
 *
 * 为什么需要，而不是各自管自己的 `inflight` 标志：花钱路径有两条——回合末的自动同步
 * （`freshness`）与面板按钮（`rpc` 的后台任务）。两条各自的锁互相看不见，撞车时会有
 * 两个 `idx sync` 同时写同一个 `INDEX.md`：钱花两遍，条目丢一半。
 *
 * 语义刻意做成 `tryAcquire`（不等待、不排队）：拿不到就如实告诉调用方谁占着，
 * 让上层决定"下一回合再试"还是"告诉用户稍等"，绝不在后台排队攒一波花钱。
 *
 * @module dsh-idx/rootlock
 */

/**
 * 创建锁表。
 *
 * @returns `{ tryAcquire, release, ownerOf }`。
 */
export function createRootLock() {
  /** 项目根 → 持有者标识。 */
  const held = new Map();

  return {
    /**
     * 尝试占住一个根。
     *
     * @param root - 项目根（已规范化）。
     * @param owner - 持有者标识（`auto` / `sync` / `build` / `remove`）。
     * @returns `{ ok: true }` 或 `{ ok: false, owner }`（当前持有者）。
     */
    tryAcquire(root, owner) {
      const current = held.get(root);
      if (current !== undefined) return { ok: false, owner: current };
      held.set(root, owner);
      return { ok: true };
    },

    /**
     * 释放（只释放自己占的那把，避免误删别人的锁）。
     *
     * @param root - 项目根。
     * @param owner - 持有者标识。
     */
    release(root, owner) {
      if (held.get(root) === owner) held.delete(root);
    },

    /**
     * 当前持有者。
     *
     * @param root - 项目根。
     * @returns 持有者标识或 `undefined`。
     */
    ownerOf(root) {
      return held.get(root);
    },
  };
}
