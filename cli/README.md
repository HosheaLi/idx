# idx

> 在项目根维护一份**能自我证明新鲜度**的代码索引：让 AI coding agent 用几十毫秒确认它可信，
> 再用最少的 token 拿到项目全局认知。

**版本 0.0.1**（[变更记录](CHANGELOG.md)）· 命令面九个子命令 + 一个 MCP 服务端（`idx-mcp`）·
三种数据源（git / svn / dir）全部可用。

**状态说清楚**——不写"已完成"三个字就完事：

| 维度 | 现状 |
|---|---|
| 里程碑 | M1–M5 已交付。M5（2026-10-15）是真机验收后的十条修复，账本见 [M5-真机验收修复](docs/plan/M5-真机验收修复.md) |
| 真机验收范围 | 只覆盖 **git backend 的一个真实工程**（iOS，数百个覆盖文件）；**svn / dir 的真实工程链路未验** |
| CI | 工作流与 `make check` 同源；推送后在 GitHub Actions 执行，每条命令都能在本机逐字复现 |
| 仓库自带的 `INDEX.md` | 结构、新鲜度、门禁**全部可验**；正文由 `deepseek-flash` 生成（标记里带 `model`/`prompt` 即为真）。骨架条目（只有路径与摘要）只在**本机没配模型时跑 `build`** 这一种情况下产生 |
| 性能 / 成本数字 | 见 [docs/METRICS.md](docs/METRICS.md)——**唯一来源**，带日期、机器与复现命令；本文只引用 |

**未配置模型时 `build` 仍然可用**：它写骨架条目（只有路径与摘要），标记里不带 `model`/`prompt`
——于是没有模型的机器上索引照样可校验、可维护、可进 pre-commit；配上模型后再 `sync --all` 补全正文。

---

## 它解决什么

AI agent 每进一个项目都要靠搜索和重读代码建立全局认知——贵、重复，而且跨模块的隐含耦合
往往在改坏了之后才被发现。`idx` 在仓库根放一份 `INDEX.md`：

- **住在项目里**：纯文本、进 Git、跟代码一起版本化
- **读得起**：条目按路径粒度组织，`idx read` 把新鲜度放在内容**之前**输出（体积模型与门槛见 [PRD R2](PRD.md)）
- **一个工具管所有仓库**：没有每仓库一个进程、一份配置
- **不会悄悄腐烂**：陈旧要么在读取时看到，要么在提交时被拦住

## 三条设计主张

| 主张 | 一句话理由 |
|---|---|
| **不做守护进程** | 它只在 commit 后更新，agent 干活期间索引照样是旧的——把"陈旧"从可见变成不可见 |
| **按需调用，不做事件触发** | 事件驱动天生自我激励；内容驱动天生幂等（判定式让 `F` 在多轮提交里持续膨胀，实测见 [METRICS §6.3](docs/METRICS.md)） |
| **机械闸门先于模型判断** | 锚点存在性/特异性、禁枚举全部可确定性检查，且**比模型自觉可靠**（两家模型都不肯说 `S: NONE`） |
| **生成层只由显式命令触发** | `sync` / `build` 是仅有的两个会花钱的命令；`status`/`verify`/`read` 零模型零网络 |

## 安装

```sh
go install github.com/HosheaLi/idx/cmd/...@latest   # 需要 Go 1.26+
```

两个二进制（`idx`、`idx-mcp`）落在 `$(go env GOPATH)/bin`——**该目录默认不在 PATH**，
脚本与 MCP 配置里一律写绝对路径（同 [接入 agent 宿主](#接入-agent-宿主)）。
克隆下来开发时用 `make build`。

## 快速开始

```sh
cd 你的项目
idx init --hook     # 写 .idx.toml + AGENTS.md 一行指针 + 装 pre-commit 门禁（不产生任何 commit）
idx build           # 全量生成；未配置模型时写骨架条目，免费
idx status          # 第 1 行是裁决：CLEAN / STALE，其后七行漂移报告
idx read main.go    # 读条目：第一行是新鲜度，其后才是内容
idx verify          # 提交↔提交的覆盖谓词；给 pre-commit 与 CI 用
```

`sync` 是 `build` 的增量版（只处理漂移文件）；**这两个是仅有的会花钱的命令**。

## 命令面

| 命令 | 层 | 说明 |
|---|---|---|
| `idx status [--json] [--why] [--excluded] [--worktree]` | 确定性 | **第 1 行是裁决**（`CLEAN`/`STALE`，与 `idx read` 头行同一套词），其后七行漂移报告；`--json` 给机器读 |
| `idx read <path>...` | 确定性 | **新鲜度先于内容**：第一行恒为 `CLEAN`/`STALE`/`UNVERIFIABLE`/`OVERDUE` |
| `idx verify [--quiet]` | 确定性 | 门禁语义：**只用覆盖谓词**（提交↔提交），有漂移 exit 1 |
| `idx verify --deep` | 确定性 | 逐条检查不变量：只机械断言 `I1`/`I2`/`I3`，其余六条恒报 `UNVERIFIABLE` |
| `idx repos` | 确定性 | 多仓库总览（读本机配置的 `[[repo]]`），绝不跑工作区谓词 |
| `idx repos rm [--keep-state] <name\|path>...` | 接入 | 从本机仓库清单移除：原位删 `[[repo]]` 段，默认清理本地状态目录；不碰 `INDEX.md`、项目配置、钩子与跨仓库共享的内容缓存 |
| `idx sync [--all] [--rev R]` | **生成（花钱）** | 增量：只处理漂移文件；`--all` 整份重做；同一提交重跑命中缓存、零调用 |
| `idx build [--rev R]` | **生成（花钱）** | 全量重建；**未配置模型时写骨架条目**（免费，仍可校验/可进门禁） |
| `idx init [--hook[=off]] [--agents=off]` | 接入 | 写 `.idx.toml`；给 `AGENTS.md` 加一行指针（缺失则创建、存在则追加、幂等，判据是 `<!-- idx-managed -->`；`--agents=off` 跳过）；装/卸 pre-commit 门禁（**不产生任何 commit**）。钩子写死 idx 的**绝对路径**（不依赖 PATH），二进制缺失/不可执行时**打警告并放行**——绝不卡住提交；svn/dir 下装不了（无"提交"可挂载），`verify` 走 CI |
| `idx cache gc\|stat` | 接入 | 内容寻址缓存的清理与统计（`stat.tsv` 只报不删） |
| `idx rules [--json]` / `idx rules set-extensions <ext>...` | 确定性 | 看/改覆盖规则：`set-extensions` **整体替换**后缀白名单并写回 `<root>/.idx.toml`（只动 `extensions`，其他键与注释保留）；改完 `cov` 变 → 旧索引判 `OVERDUE`，需 `idx build` 重建 |
| `idx --version` / `-v` | 信息 | 打印版本号；唯一来源是 `internal/version`，MCP 的 `serverInfo` 读同一个常量 |
| `idx-mcp` | MCP | 只读三工具 `idx_read`/`idx_status`/`idx_verify`，见 [M4 冻结](docs/plan/M4-MCP.md)；**它不会自己注册进宿主**，接法见下节 |

> **命令面以 [ARCHITECTURE §1](ARCHITECTURE.md) 为准**：`make doc-check` 双向比对
> `cli.go` 的 switch 与那份清单，本表只是给人看的速查。
> 逐字节的输出契约在 golden 测试里（`internal/cmd/cli_test.go`），不在文档里。

> **`verify --deep` 的 CI 判据**：`UNVERIFIABLE` **不是失败**，而是在说"这条我判不了"。
> 而且它在**每个全新克隆**上必然出现（`I3` 的状态文件不随克隆传播）→ exit 2。
> 所以裸的 `idx verify --deep || exit 1` 会让 CI 在干净检出上**恒红**。判据应当是
> **exit 1 或 3 → 红**（1 = 真 FAIL；3 = 环境/装配错误）、**0 与 2 → 绿**；
> 只想在真 FAIL 上红就解析汇总行（`DEEP PASS n / FAIL n / UNVERIFIABLE n`）。

## 接入 agent 宿主

`idx` **不写任何宿主的配置**：`idx init` 只写 `<root>/.idx.toml`、`<root>/AGENTS.md` 里的一行指针（§2）与 pre-commit 钩子，
`idx-mcp` 是一个等在那里的 stdio 服务端。**那行指针是自动的**（`idx init` 保证它存在），
所以"索引存在"这件事 agent 一定知道；剩下的 MCP / 技能注册才需要手工做一次（PRD [T10](PRD.md)）。

**① MCP 服务端（推荐）**。二进制在 `$(go env GOPATH)/bin/`，该目录**默认不在 PATH**、
stdio 子进程也拿不到 PATH 变化，所以配置里写**绝对路径**：

```jsonc
// Claude Code / Codex 形态（项目级或用户级 MCP 配置）
{ "mcpServers": { "idx": { "command": "/Users/you/go/bin/idx-mcp" } } }
```

```yaml
# DSH 形态（$DSH_HOME/cordis.patch.yml；工具名形如 mcp__idx__idx_read）
- insert:
    - id: mcp-idx
      name: '@deepseek-ai/dsh-mcp-client'
      config:
        serverName: idx
        transport: stdio
        command: /Users/you/go/bin/idx-mcp
```

`repo` 省略时用服务进程的工作目录（即当前项目），跨项目读时显式给绝对路径。

**② 使用纪律（一条技能）**。MCP 只保证"**能**拿到带新鲜度头的条目"，不保证 agent 会去拿。
纪律随仓库分发在 [`skills/idx/SKILL.md`](skills/idx/SKILL.md)：读条目走 `idx read`/`idx_read`、
不 `cat INDEX.md`；`sync`/`build` 花钱、只在用户明确要求时跑。**装到宿主的技能根**（两个根二选一，
`~/.agents/skills` 是 DSH 与 Codex 共享根）：

```sh
# 复制（技能只读，不会有上游更新）
cp -R skills/idx ~/.agents/skills/idx
# 或软链（跟着本仓库更新，代价是仓库挪走就断链）
ln -sfn "$PWD/skills/idx" ~/.agents/skills/idx
```

装好后用 `/idx` 或技能名验证它能被加载；技能目录每个模型步重算，**不用重启宿主**。

**③ 不接 MCP 也成立**：CLI 完全等价（`idx status` / `idx read` / `idx verify`），
或 `idx init --hook` 让提交时的门禁拦住陈旧。代价是"读取时刻可见"那一层
不再结构性——它退化成"读取方自觉走 `idx read`"。

## 配置

| 文件 | 作用域 | 内容 |
|---|---|---|
| `<项目>/.idx.toml` | 项目级，**随仓库提交** | `backend`（`git` / `svn` / `dir`）与用户排除规则 |
| `~/.config/idx/config.toml` | 本机级 | `[model]` 段（OpenAI 兼容 endpoint、`api_key_env`）、`[cache]`、超时与重试 |

**键名与示例以 [ARCHITECTURE §2.2](ARCHITECTURE.md) 为准**——`make doc-check` 双向比对
`localcfg` 认识的键与那份示例（写错一个字母，用户拿到的是 exit 2 的"未知键"）。
成本量级、缓存命中行为与 token 分布见 [METRICS §4](docs/METRICS.md)。

## 文档

分层与更新触发（判据集）见 [docs/DOC-POLICY.md](docs/DOC-POLICY.md)。一句话版：

| 读什么 | 何时读 |
|---|---|
| [CHANGELOG.md](CHANGELOG.md) | 这个版本改了什么（用户可见） |
| [PRD.md](PRD.md) | 要什么、为什么、验收标准（R1–R11 + 非目标 + 待办 T1–T11） |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 怎么做：命令面、格式、模型层、闸门、更新策略 |
| [TESTING.md](TESTING.md) | 怎么测：TDD 循环、seam 定义、切片状态 |
| [CONTEXT.md](CONTEXT.md) | 术语表——**含已废弃的说法，看到就改** |
| [docs/METRICS.md](docs/METRICS.md) | **数字的唯一来源**（含"哪些数字没有 Go 侧证据"） |
| [docs/DOC-POLICY.md](docs/DOC-POLICY.md) | 文档治理：分层、单一事实源、链接与断言纪律 |
| [docs/adr/](docs/adr/) | 架构决策记录。**想知道"为什么不是另一个方案"读它** |
| [docs/plan/](docs/plan/) | 里程碑决策账本（M2–M5）；M1/M1.5 已归档到 [archive/](docs/plan/archive/) |
| [docs/research/](docs/research/) | 调研档案（冻结）。想知道"某个数字怎么测出来的"读它 |

> **数字只在一处**：任何性能/规模/成本数字的权威是 [docs/METRICS.md](docs/METRICS.md)。
> **单一事实源表**（命令面、输出契约、状态语义、术语…各自归谁）见
> [docs/DOC-POLICY.md §2](docs/DOC-POLICY.md)。两份文档说同一件事时，以权威那份为准。

## 仓库结构

```
cmd/idx/                  CLI 入口（只做参数解析与装配）
cmd/idx-mcp/              MCP 只读服务端入口
internal/
  indexfile/              INDEX.md 标记与条目的解析与序列化（纯函数）
  source/                 Source 接缝（数据源无关）
    gitrepo/                backend: git（唯一调用 git 的地方）
    dirsrc/                 backend: dir / 无 VCS（零外部依赖）
    svnsrc/                 backend: svn（内容 sha256 摘要；覆盖谓词看工作副本 base revision）
    sourcetest/             三个 backend 共用的契约套件（TESTING §4.0）
  coverage/               覆盖规则 + .idx.toml + cov 指纹（纯函数）
  drift/                  漂移分类 + 标记自洽性前置门（纯函数）
  statcache/              自建 stat 缓存（只用于证伪，ADR-0002）
  entry/                  条目模型 + 三条机械闸门 + 升级流水线（纯函数）
  extract/                A 契约 / R 关系提取（正则）+ C0–C4 分类（纯函数）
  modelfile/              模型客户端（OpenAI 兼容）+ 内容寻址缓存 + prompt v1
  tomlx/                  最小 TOML 子集扫描器（两个配置共用一份）
  localcfg/               本机配置 ~/.config/idx/config.toml
  invariant/              I1/I2/I3 的机械检查（verify --deep 用）
  mcpserver/              MCP 只读服务端（薄包装 cmd.Main）
  version/                产品版本号的唯一来源（CLI --version 与 MCP serverInfo 共用）
  doccheck/               文档 ↔ 代码一致性（make doc-check）
  cmd/                    子命令的装配与输出契约
docs/METRICS.md           数字的唯一来源（性能/规模/成本）
docs/DOC-POLICY.md        文档治理：分层 / 单一事实源 / 链接纪律
docs/research/            调研档案 + 一次性验证脚本
docs/plan/                里程碑实施计划与接口冻结记录（archive/ 放归档）
skills/idx/SKILL.md       随仓库分发的技能：把"读索引走 idx"的纪律装进 agent 宿主
```

> 包清单由 `make doc-check` 与 `go list ./...` 双向比对：这份树与
> [ARCHITECTURE §10](ARCHITECTURE.md) 的树漏一个包、或多写一个不存在的包，`make check` 都会红。

## 开发

```bash
make check               # 格式 + 静态检查 + 文档事实一致性 + 全量测试（本地与 CI 跑同一组命令）
make cover               # 同上，多打一次覆盖率
make perf                # 性能验收：按 TESTING §5 的夹具纪律建大目录树，显式跑（不在 check 里）
```

底层就是这几条，`make` 只是把它们固定下来：

```bash
go test ./... -cover     # 测试（纯函数包门槛 ≥90%，是评审口径不是 CI 断言）
go test ./internal/doccheck/ -v   # 文档 ↔ 代码一致性：包清单 / 命令面 / 配置键 / 退出码 /
                                  # MCP 工具描述 / 数字事实源 / md 相对链接
```

改动走 TDD：RED → FAIL → GREEN → PASS → IMPROVE → Verify。完整流程与 seam 定义见 [TESTING.md](TESTING.md)。

**环境要求**：Go 1.26+。**版本控制不是必需的**——索引通过 `Source` 接缝支持三种数据源：

| backend | 需要什么 | 状态 |
|---|---|---|
| `git` | `git` ≥ 2.30 | ✅ 已完成（探活用 `rev-parse --verify --quiet`；`cat-file -e` 在 Apple Git 2.54 上对缺失对象返回 128，分不开"对象不在本副本"与"git 故障"） |
| `dir`（**无版本控制**） | **零外部依赖** | ✅ 已完成：`build`→`status`→`read` 全链路；状态目录 `<root>/.idx/`；`cp -R` 到别处身份仍匹配 |
| `svn` | `svn` CLI | ✅ 已完成：契约套件同一套（11 PASS + 1 SKIP——svn 无 submodule 概念）。**原担心"svn 会慢一个量级"未被实测支持**，见 [M3-svn.md](docs/plan/M3-svn.md) 与 [METRICS §2](docs/METRICS.md) |

> **「我拿到一个项目，它没有 git 也没有 svn」** 是最高频的场景，也是 `dir` backend 存在的理由。
> 它的可行性是先用量原型实测、再落成 Go 实现的；**两套数字口径不同，别混用**——
> 当前值一律看 [METRICS §1](docs/METRICS.md)。见 [ADR-0003](docs/adr/0003-VCS-无关化.md)。

**代码里的"有意不做"都留了账**：`grep -rn 'ponytail:' internal/` 能收出全部
"上限是什么、什么条件下升级"，与 PRD §7.5 的待办表互为索引。

## 已知限制（不假装已解决）

| 限制 | 为什么现在这样 | 何时升级 |
|---|---|---|
| CI 尚未在 GitHub Actions 上跑过 | 工作流与 `make check` 同源；本机逐字复现过全部命令，但 runner 的 svn 版本、Go 工具链差异要等首次推送才能验证 | 首次 push 后看一次 Actions；红了按 job 日志修 |
| 真机验收只覆盖 **git backend 的一个工程** | M5 的账本来自一个 iOS 工程；svn / dir 只有契约测试与合成夹具 | 在真实 svn 工程与无 VCS 目录上各跑一次全链路 |
| R6 的**云端隐私提示未落地** | 代码里没有任何"代码将离开本机"的提示；PRD 写着要求（[T11](PRD.md)），但提示的措辞与时机是产品决策 | 见 [PRD T11](PRD.md) |
| `F!`（被截断的职责）在**内容不变**时会粘住 | 缓存键只含 `sha256(内容)+prompt 版本+模型 id+attempt`（不含旧 `F`）。把旧 `F` 加进键会让同一内容在 `build` 与 `sync` 下产出**两份不同的 `S`**，直接毁掉条目跨运行稳定性这个正确性前提 | 内容一变就重新生成；要立刻重算就改 `PromptVersion`（同时判 OVERDUE）配合 `sync --all` |
| `dir` 的反向引用（`[[…]]`）**只能加不能减** | 移除方向需要"改动前的内容"，而 `dir` 没有历史（`Read` 忽略 rev） | `sync --all` 会让整张反向表从新内容重算；或装 git |
| 模型产不出**带锚点的** `S?` | `S?: … @anchor` 形态只能由"锚点仍通过闸门"的旧条目带入；prompt 没有表达"我推断但要带证据"的语法 | 出现真实需求时给 `Draft` 加表达 |
| `retries = 0` 不表示"不重试" | §2.2 只定义了"省略 = 2"；为它加 presence 语义会让配置层承担运行时语义 | 出现"重试掩盖了确定性故障"的实测投诉 |
| 二进制文件**只建骨架条目**、非 UTF-8 替换为 U+FFFD | `EXCLUDED` 桶被样例钉死四个，没有"二进制"这一桶；把它摘出覆盖集合会让每次增删 png 都在 MISSING/ORPHAN 之间来回 | 有真实误判案例时再定义第五个桶 |
| `verify --deep` 只机械断言 I1/I2/I3 | I4/I5/I5′/I7′/I8/I9 是**运行间性质**，无法自证——它们固定报 `UNVERIFIABLE`，**不得报通过** | 不需要升级：这是设计（把"无法判定"伪装成"通过"才是要防的） |
| `F!`（职责截断）在两个真机索引上占 **14–34%**；P9 之后只应出现在"超 100 显示宽度且重写没救回来"时 | 截断仍会丢掉尾部信息，只是下限从 40 抬到 100、落点改到子句边界（[M5 § P9](docs/plan/M5-真机验收修复.md)） | 截断率随模型与 prompt 变化，按 [METRICS §4.1.2](docs/METRICS.md) 的口径（`docs/research/proto/idx_tokens.py`）重测；出现"按 `F` 判断文件职责"被误用的实测案例时再评估提上限 |
| 状态头里的哈希是**索引覆盖点，不是当前 HEAD** | 覆盖谓词按内容算、不按提交算；而写入 `INDEX.md` 的那次提交本身就会让 HEAD 前进一格 | 第二个使用方也为它写解释时，走 [M2 冻结](docs/plan/M2-接口冻结.md) 的修订账本改措辞 |
| 关系层 `R` 只覆盖**模块级 import** | 单模块工程（iOS app）的文件之间没有 import，RepoA 实测 `R` 只有 **2/393**（跨模块的 submodule 依赖见 [M5 P3](docs/plan/M5-真机验收修复.md)，未做） | M6 落地符号级引用查询（P3′）后重测；在此之前引用普查走 grep |

## 为什么用 Go

早期判断是 Python 更快（原型就是 Python 写的）。**开源推翻了那个前提**：
安装体验变成陌生人的第一道门槛，而 pre-commit 钩子失败会阻塞 `git commit`——
Python 在 venv / pyenv / conda / homebrew / 系统解释器之间找错一次，用户的提交就被卡住。

详见 [PRD §5.3](PRD.md)。
