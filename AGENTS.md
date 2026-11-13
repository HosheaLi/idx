# D04 codeIndexingService

idx 索引服务本体（Go）。这里只写从代码和文档里看不出来的项目判据；架构的唯一权威是 `ARCHITECTURE.md`。

## `INDEX.md` 的脏状态是预期

`INDEX.md` 是索引的唯一正确性来源，随代码入库：不 ignore、不 `--skip-worktree`、不改写内容。它落后于 HEAD、在 `git status` 里显示 ` M INDEX.md`，都属于正常状态——**当它不存在**：不还原、不 stash、不单独处理，继续手上的活。

更新索引只在用户明确要求、或本次提交需要追平时做（`idx sync` 调云端模型，用法见技能 `idx`）。更新过的当次就收尾进提交，别留到下一个会话。

## 回滚按路径

回滚用 `git restore -- <path>`。全量回滚（`git checkout -- .`、`git restore .`、`git stash`）会连带丢掉索引更新和其它会话的未提交改动，本项目里不用。

## 完成判据

- 代码改动：`make check` 通过。
- 提交前：`idx_verify` 返回 exit 0（覆盖谓词成立）；有漂移按它的明细处理，不要靠重跑索引把门禁刷绿。
