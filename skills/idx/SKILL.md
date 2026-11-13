---
name: idx
description: 用 idx 读项目索引，替代"搜索 + 通读源码"建立全局认知（**不替代** grep / 测试 / 构建）。当进入一个已有索引的项目、要读某个文件的索引条目、要判断索引是否陈旧、或在提交前跑索引门禁时使用。铁律：读条目走 `idx_read`/`idx_status`/`idx_verify`（或 CLI `idx read`/`status`/`verify`），因为只有这条路径会先报新鲜度；`idx sync`/`idx build` 调付费模型，只在用户明确要求时跑。
---

# idx：读索引的纪律

项目根有 `INDEX.md` 时，它是这个仓库的**索引快照**：条目的路径、职责（`F`）、约束（`S`）、对外契约（`A`）、关系（`R`）都在里面。

**字段图例**：`F` 一句话职责 ｜ `S` 隐含约束（带 `@锚点`）｜ `A` 对外契约（机械转储的声明）｜ `R` 关系（模块级 import + `[[反向引用]]`）。
降级标记：**`F!` = 职责超长被截断**（尾部信息已丢，只当线索）/ `S?` = 模型推断，必须自己核实。

## 第一原则：走读命令，不 cat

`INDEX.md` 里没有新鲜度信息——**陈旧与否只有 `idx` 自己知道**。所以：

- 读条目 → `idx_read`（CLI：`idx read <path>...`）
- 看整体漂移 → `idx_status`（CLI：`idx status`）
- 提交前门禁 → `idx_verify`（CLI：`idx verify`）

`idx_read` 的第一行恒为裁决（`CLEAN`/`STALE`/`OVERDUE`/`UNVERIFIABLE`），其后才是内容——**先看这一行再决定信不信后面每条**。需要更细的视图（`--why`、`--json`）或在没有 MCP 的宿主里用时走 CLI。

**`repo` 必须给绝对路径**（本机实测）：MCP 进程的 cwd 是 `~/.dsh/profiles/<profile>`，不是会话工作区——省略 `repo` 去查任何项目都会报「未建立索引」。CLI 在 bash 里没有这个问题（cwd 就是工作区）。

**完成判据**：拿到条目时，手里有首行裁决，且能说出"这份索引覆盖不覆盖当前代码"。

## 判读与处置

| 看到 | 含义 | 动作 |
|---|---|---|
| `CLEAN` / exit 0 | 覆盖谓词为真 | 照用 |
| `STALE` / exit 1 | 有漂移，或索引未覆盖 HEAD | **报给用户**，附 `idx_status` 的漂移明细；不要自己更新（花钱） |
| stderr「未建立索引」 | 这个项目还没建索引（`status` exit 3、`read` exit 2、`verify` 放行 exit 0） | 告诉用户可跑 `idx init`（免费）与 `idx build`，由他决定 |
| exit 2（`OVERDUE`/`UNVERIFIABLE`/标记损坏） | 判不了：环境、装配或契约版本对不上 | 报原文，别猜 |

**工作区脏 ≠ 索引陈旧**：`status`/`verify` 只跑提交↔提交的覆盖谓词，未提交的改动不会让它们报 STALE；`read` 会报（`已变 N 个（未提交）`）——那是请求的文件本身的真实状态。

**提交后即 STALE**：`commit` 一落，覆盖集合就向前推进，索引要 `idx sync` 才追上——`status` 会报「未覆盖 HEAD」，`read` 会报「已变」。这是设计，不是坏味道。

`GATE` 与 `EXCLUDED` 两行是**口径与历史累计**（被闸门丢弃过的条目、不进覆盖集合的文件），不代表当前内容有错——只有 `STALE`/`MISSING`/`ORPHAN` 才说明索引与代码对不上。

## 用在哪儿（判据）

| 任务 | 动作 | 完成判据 |
|---|---|---|
| 进陌生模块建立第一眼认知 | `idx_read` 该模块的入口文件 | 手里有条目与首行裁决 |
| 找"改动时不能弄错、注释里没写"的隐含约束 | `idx_read` 目标文件的 `S` 行 | 每条 `S` 都对着锚点回的源码核过一遍（它是线索，不是结论） |
| 提交前确认索引没落后 | `idx_verify` | exit 0；exit 1 就把明细报给用户 |
| 符号级引用普查、调用点、测试与构建事实 | `grep` / IDE / 构建工具 | —— |

`R` 只覆盖**模块级 import**：单模块工程（如 iOS app）里文件之间没有 import，`R` 常常接近空——符号级引用一律走 grep，并把"索引不覆盖这一层"如实写进结论。

**索引里没有 ≠ 项目里没有**：`EXCLUDED` 是"不在覆盖集合"（后缀白名单 27 项，`.xcconfig`/`.plist` 这类配置与资源不在其中）、`MISSING` 是"在集合里但没条目"（最危险：对这块代码没有认知，而且不知道自己没有）、`ORPHAN` 是"索引里有、代码里没有"。判断边界跑 `idx status --excluded`——"后缀非白名单"那一行给**前 5 个后缀 + 其余 K 种 M 个**，够判断有没有源码被挡掉（它只报后缀标签，不报文件名；`idx read` 一个后缀外的文件时会报出它自己的后缀）。

**首行括号里是「索引建点」**：`索引建于 <src_id>`，与当前 HEAD 不同时行里会一并给出 `当前 HEAD <head>`——**一次"索引自身提交"就会造成这种差异**（写入 `INDEX.md` 让 HEAD 前进一格），覆盖谓词仍然是真。要确认差的是不是只有索引文件，跑 `git log --oneline <建点>..HEAD`，把结论直接写进报告。

## 花钱的两条命令

`idx sync` / `idx build` 会调云端模型（成本量级与缓存命中的口径见 `idx` 仓库的 `docs/METRICS.md §4`；`sync` 命中内容寻址缓存时零调用）——**只在用户明确要求时跑，不为了让 `status` 变绿而跑**。没有配置模型时 `idx build` 写骨架条目（免费，仍可校验、可进门禁）。

**密钥不在 shell 里**（本机实测）：`DEEPSEEK_API_KEY` 只存在 DSH 凭据库（`~/.dsh/.credentials.yaml` 的 `refs` 段）。直接跑 `idx build`/`sync` 会拿到 HTTP 401 并以 **exit 3** 结束——它不会写坏索引，但也什么都没做。要在命令里临时注入，**别把值写进任何文件**：

```sh
DEEPSEEK_API_KEY="$(awk '/^  DEEPSEEK_API_KEY:/{print $2}' ~/.dsh/.credentials.yaml)" ~/go/bin/idx sync
```

## 指针

- 命令面、字段格式、闸门口径、已知限制：`idx` 仓库的 `README.md`（细节在 `ARCHITECTURE.md`）；把它接到宿主（MCP 注册 + 本技能的安装位置）见其中的「接入 agent 宿主」。
- 二进制由 `go install ./cmd/...` 落在 `$(go env GOPATH)/bin/`，**默认不在 PATH**——MCP 配置与脚本里一律写绝对路径。
