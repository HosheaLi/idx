# D04 codeIndexingService（单仓双包）

本仓库有两个独立产物，同一个工作区维护：

- `cli/`：Go 索引引擎与 CLI（`idx` / `idx-mcp`）。架构的唯一权威是 `cli/ARCHITECTURE.md`。
- `plugin/dsh-idx/`：DSH 宿主插件（Node ESM）。它通过命令行契约调用 `idx`，不 import 引擎源码。

**改动经常跨两边**（例如"删除工作区"同时涉及 CLI 的 `idx repos rm` 与面板按钮）。
涉及契约时，两边的 commit 应放在同一个改动里评审，不要只改一半。

## 完成判据

- 代码改动：仓库根 `make check` 通过（= `cli/` 的 fmt/vet/doc-check/test + 插件的 `node --test`）。
- 发布前：`make release-check` 通过（= `make check` + `idx verify --release`，后者要求 `INDEX.md` 里
  `F!` 截断为 0）。`GATE 丢弃` 的历史累计不是发布阻断条件。
- 提交前 `idx_verify` 返回 exit 0；有漂移按它的明细处理，别靠重跑索引把门禁刷绿。
- 改了 `cli/` 的索引生成逻辑后必须 `make install`：插件调的是 `~/go/bin/idx`，
  不重装就会用旧二进制写 `INDEX.md`（2026-12-10 的 16 条 `F!` 截断事故即此）。

> 本仓库的代码索引在根目录 `INDEX.md`（唯一正确性来源），覆盖 `cli/` 与 `plugin/`：
> 读它用 `idx read <path>`（第一行是新鲜度，路径如 `cli/internal/cmd/cli.go`），
> 路径未知就 grep；更新用 `idx sync`（花模型钱，按需）；
> `git status` 里的 `M INDEX.md` 属预期，勿还原。<!-- idx-managed -->
