---
name: idx
description: 用 idx 读项目索引，替代"搜索 + 通读源码"建立全局认知。当进入一个已有索引的项目、要读某个文件的索引条目、要判断索引是否陈旧、或在提交前跑索引门禁时使用。铁律：读条目走 `idx_read`/`idx_status`/`idx_verify`（或 CLI `idx read`/`status`/`verify`），因为只有这条路径会先报新鲜度；`idx sync`/`idx build` 调付费模型，只在用户明确要求时跑。
---

# idx：读索引的纪律

项目根有 `INDEX.md` 时，它是这个仓库的**索引快照**：条目的路径、职责（`F`）、约束（`S`）、对外契约（`A`）、关系（`R`）都在里面。

## 第一原则：走读命令，不 cat

`INDEX.md` 里没有新鲜度信息——**陈旧与否只有 `idx` 自己知道**。所以：

- 读条目 → `idx_read`（CLI：`idx read <path>...`）
- 看整体漂移 → `idx_status`（CLI：`idx status`）
- 提交前门禁 → `idx_verify`（CLI：`idx verify`）

`idx_read` 的第一行恒为裁决（`CLEAN`/`STALE`/`OVERDUE`/`UNVERIFIABLE`），其后才是内容——**先看这一行再决定信不信后面每条**。需要更细的视图（`--why`、`--json`）或在没有 MCP 的宿主里用时走 CLI。

**完成判据**：拿到条目时，手里有首行裁决，且能说出"这份索引覆盖不覆盖当前代码"。

## 判读与处置

| 看到 | 含义 | 动作 |
|---|---|---|
| `CLEAN` / exit 0 | 覆盖谓词为真 | 照用 |
| `STALE` / exit 1 | 有漂移，或索引未覆盖 HEAD | **报给用户**，附 `idx_status` 的漂移明细；不要自己更新（花钱） |
| stderr「未建立索引」 | 这个项目还没建索引（`status` exit 3、`read` exit 2、`verify` 放行 exit 0） | 告诉用户可跑 `idx init`（免费）与 `idx build`，由他决定 |
| exit 2（`OVERDUE`/`UNVERIFIABLE`/标记损坏） | 判不了：环境、装配或契约版本对不上 | 报原文，别猜 |

**工作区脏 ≠ 索引陈旧**：`status`/`verify` 只跑提交↔提交的覆盖谓词，未提交的改动不会让它们报 STALE；`read` 会报（`已变 N 个（未提交）`）——那是请求的文件本身的真实状态。

`GATE` 与 `EXCLUDED` 两行是**口径与历史累计**（被闸门丢弃过的条目、不进覆盖集合的文件），不代表当前内容有错——只有 `STALE`/`MISSING`/`ORPHAN` 才说明索引与代码对不上。

## 花钱的两条命令

`idx sync` / `idx build` 会调云端模型（成本量级与缓存命中的口径见 `idx` 仓库的 `docs/METRICS.md §4`；`sync` 命中内容寻址缓存时零调用）——**只在用户明确要求时跑，不为了让 `status` 变绿而跑**。没有配置模型时 `idx build` 写骨架条目（免费，仍可校验、可进门禁）。

## 指针

- 命令面、字段格式、闸门口径、已知限制：`idx` 仓库的 `README.md`（细节在 `ARCHITECTURE.md`）；把它接到宿主（MCP 注册 + 本技能的安装位置）见其中的「接入 agent 宿主」。
- 二进制由 `go install ./cmd/...` 落在 `$(go env GOPATH)/bin/`，**默认不在 PATH**——MCP 配置与脚本里一律写绝对路径。
