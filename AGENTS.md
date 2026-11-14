# D04 codeIndexingService

idx 索引服务本体（Go）。架构的唯一权威是 `ARCHITECTURE.md`。

## 完成判据

- 代码改动：`make check` 通过。
- 提交前 `idx_verify` 返回 exit 0；有漂移按它的明细处理，别靠重跑索引把门禁刷绿。

> 本仓库的代码索引在 `INDEX.md`（唯一正确性来源）：读它用 `idx read <path>`（第一行是新鲜度），路径未知就 grep；更新用 `idx sync`（花模型钱，按需）；`git status` 里的 `M INDEX.md` 属预期，勿还原。<!-- idx-managed -->
