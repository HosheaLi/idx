# idx

> 在项目根维护一份**能自我证明新鲜度**的代码索引，让 AI coding agent 用几十毫秒（2000 文件量级）确认它可信，
> 再用最少的 token 拿到项目全局认知。

**状态：M2.5 / M3 / M4 已完成（2026-10-13）。** 命令面收口：八个命令全部可用
`status` / `read` / `verify`（含 `--deep`）/ `sync` / `build` / `init` / `repos` / `cache`，
外加一个 MCP 服务端 `idx-mcp`。**三种数据源全部可用**：git、svn、dir（无版本控制）。
生成层已落地：条目从"骨架"变成带 `F`/`R`/`A`/`S` 的**真条目**，模型层（OpenAI 兼容）
+ 内容寻址缓存 + 三条机械闸门 + 变更五分类 + 固定预算重写全部可用。
状态输出同时提供文本（**第 1 行是裁决**，其后七行恒打印：`STALE`/`MISSING`/`ORPHAN`/`UNVERIFIABLE`/`GATE`/`FAILED`/`EXCLUDED`）与 `--json`（`{success,data,error,meta}`）。
实测 6,804 文件：git 的完整 `status` 中位数 **101.7ms**（门槛 150ms）；
无 VCS 目录的 `status` 冷 **285.1ms** / 热 **77.6ms**（门槛 500 / 300ms）。
**所有数字与门槛的唯一来源是 [docs/METRICS.md](docs/METRICS.md)**（含日期、机器、复现命令）——
本文只引用，不复述口径。
切片状态与里程碑判据见 [TESTING §5.1](TESTING.md)；四轮接口冻结与决策记录（含 M2 的 D1–D42、
M4 的 N1–N8）见 [docs/plan/](docs/plan/M2-接口冻结.md)。

**未配置模型时 `build` 仍然可用**：它写骨架条目（只有路径与摘要），标记里不带
`model`/`prompt`——§4.1 早就为"非模型生成的索引"留了这个位置。于是**没有模型的机器上
索引照样可校验、可维护、可进 pre-commit**；配上模型后再 `sync --all` 补全正文。

---

## 它解决什么

AI agent 每进一个项目都要靠搜索和重读代码建立全局认知——贵、重复，而且跨模块的隐含耦合
往往在改坏了之后才被发现。`idx` 在仓库根放一份 `INDEX.md`：

- **住在项目里**：纯文本、进 Git、跟代码一起版本化
- **读得起**：500 个文件约 28K token（**推估**，只含 `F`+`S`，未计 `R`/`A`——见 [PRD R2](PRD.md)），
  且 `idx read` 把新鲜度放在内容之前输出
- **一个工具管所有仓库**：没有每仓库一个进程、一份配置
- **不会悄悄腐烂**：陈旧要么在读取时看到，要么在提交时被拦住

## 三条设计主张

| 主张 | 一句话理由 |
|---|---|
| **不做守护进程** | 它只在 commit 后更新，agent 干活期间索引照样是旧的——把"陈旧"从可见变成不可见 |
| **按需调用，不做事件触发** | 事件驱动天生自我激励；内容驱动天生幂等（实测：判定式让 `F` 6 次提交膨胀 4.38×） |
| **机械闸门先于模型判断** | 锚点存在性/特异性、禁枚举全部可确定性检查，且**比模型自觉可靠**（两家模型都不肯说 `S: NONE`） |
| **生成层只由显式命令触发** | `sync` / `build` 是仅有的两个会花钱的命令；`status`/`verify`/`read` 零模型零网络（实测门禁单项 9.4ms） |

## 命令面

| 命令 | 层 | 说明 |
|---|---|---|
| `idx status [--json] [--why] [--excluded] [--worktree]` | 确定性 | **第 1 行是裁决**（`CLEAN`/`STALE`，与 `idx read` 头行同一套词），其后七行漂移报告（`--json` 给机器读；`GATE` 只报闸门级丢弃并列出真实原因名，`FAILED` 单报整文件失败）；`--why` 出丢弃/退役/`F!`/`S?` 明细 |
| `idx read <path>...` | 确定性 | **新鲜度先于内容**：第一行恒为 `CLEAN`/`STALE`/`UNVERIFIABLE`/`OVERDUE` |
| `idx verify [--quiet]` | 确定性 | 门禁语义：**只用覆盖谓词**（提交↔提交），有漂移 exit 1 |
| `idx verify --deep` | 确定性 | 逐条检查不变量：只机械断言 `I1`/`I2`/`I3`，其余六条恒报 `UNVERIFIABLE` |
| `idx repos` | 确定性 | 多仓库总览（读本机配置的 `[[repo]]`），绝不跑工作区谓词 |
| `idx sync [--all] [--rev R]` | **生成（花钱）** | 增量：只处理漂移文件；`--all` 整份重做；同一提交重跑命中缓存、零调用 |
| `idx build [--rev R]` | **生成（花钱）** | 全量重建；**未配置模型时写骨架条目**（免费，仍可校验/可进门禁） |
| `idx init [--hook[=off]]` | 接入 | 写 `.idx.toml`；装/卸 pre-commit 门禁（**不产生任何 commit**）。钩子写死 idx 的**绝对路径**（R9，不依赖 PATH），二进制缺失/不可执行时**打警告并放行**——绝不卡住提交；svn/dir 下装不了（无"提交"可挂载），`verify` 走 CI |
| `idx cache gc\|stat` | 接入 | 内容寻址缓存的清理与统计（`stat.tsv` 只报不删） |
| `idx-mcp` | MCP | 只读三工具 `idx_read`/`idx_status`/`idx_verify`，见 [M4 冻结](docs/plan/M4-MCP.md)；**它不会自己注册进宿主**，接法见下节「接入 agent 宿主」 |

> **`verify --deep` 的 CI 判据**：`UNVERIFIABLE` **不是失败**，而是在说"这条我判不了"。
> 而且它在**每个全新克隆**上必然出现（`I3` 的状态文件不随克隆传播）→ exit 2。
> 所以裸的 `idx verify --deep || exit 1` 会让 CI 在干净检出上**恒红**。判据应当是
> **exit 1 或 3 → 红**（1 = 真 FAIL；3 = 环境/装配错误）、**0 与 2 → 绿**；
> 只想在真 FAIL 上红就解析汇总行（`DEEP PASS n / FAIL n / UNVERIFIABLE n`）。

## 接入 agent 宿主

`idx` **不写任何宿主的配置**：`idx init` 只写 `<root>/.idx.toml` 与 pre-commit 钩子，
`idx-mcp` 是一个等在那里的 stdio 服务端。所以"索引建好了但 agent 根本不知道要读它"
是默认状态——**接入是使用者的手工步骤，一次**（PRD [T10](PRD.md)）。

**① MCP 服务端（推荐）**。二进制由 `go install ./cmd/...` 落在 `$(go env GOPATH)/bin/`，
该目录**默认不在 PATH**、stdio 子进程也拿不到 PATH 变化，所以配置里写**绝对路径**：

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
或 `idx init --hook` 让提交时的门禁拦住陈旧。代价是 PRD §7 的"读取时刻可见"那一层
不再结构性——它退化成"读取方自觉走 `idx read`"。

## 文档

> **数字只在一处**：任何性能/规模/成本数字的权威是 [docs/METRICS.md](docs/METRICS.md)
> （带日期、机器、复现命令；§6 有旧值 → 当前值的对照表）。本 README 只引用，不复述口径。
> 包清单、命令面、配置键、退出码由 `make doc-check` 与代码双向比对——**文档说错话会让 `make check` 红**。

| 读什么 | 何时读 |
|---|---|
| [PRD.md](PRD.md) | 要什么、为什么、验收标准（R1–R11 + 非目标 + 待办 T1–T10） |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 怎么做：命令面、格式、模型层、闸门、更新策略 |
| [TESTING.md](TESTING.md) | 怎么测：TDD 循环、seam 定义、切片状态 |
| [CONTEXT.md](CONTEXT.md) | 术语表——**含已废弃的说法，看到就改** |
| [docs/METRICS.md](docs/METRICS.md) | **数字的唯一来源**（含"哪些数字没有 Go 侧证据"） |
| [docs/research/](docs/research/) | 调研档案（冻结）。想知道"某个数字怎么测出来的"读它 |
| [docs/adr/](docs/adr/) | 架构决策记录。**想知道"为什么不是另一个方案"读它** |
| [docs/plan/](docs/plan/) | 里程碑决策账本（M2–M4）；M1/M1.5 已归档到 [archive/](docs/plan/archive/) |
| [docs/DOC-MAP.md](docs/DOC-MAP.md) | 文档地图、单一事实源与冲突清单（提案；执行完即删） |

## 仓库结构

```
cmd/idx/                  CLI 入口（只做参数解析与装配）        ← 已完成
cmd/idx-mcp/              MCP 只读服务端入口                    ← 已完成（M4）
internal/
  indexfile/              INDEX.md 标记与条目的解析与序列化（纯函数）  ← 已完成（v4）
  source/                 Source 接缝（数据源无关）              ← 已完成（git + svn + dir）
    gitrepo/                backend: git（唯一调用 git 的地方）
    dirsrc/                 backend: dir / 无 VCS（零外部依赖）    ← M1.5
    svnsrc/                 backend: svn（内容 sha256 摘要；覆盖谓词看工作副本 base revision）
    sourcetest/             三个 backend 共用的契约套件（TESTING §4.0）
  coverage/               覆盖规则 + .idx.toml + cov 指纹（纯函数） ← 已完成
  drift/                  漂移分类 + 标记自洽性前置门（纯函数）    ← 已完成
  statcache/              自建 stat 缓存（只用于证伪，ADR-0002）   ← 已完成
  entry/                  条目模型 + 三条机械闸门 + 升级流水线（纯函数） ← 已完成（M2，100%）
  extract/                A 契约 / R 关系提取（正则）+ C0–C4 分类（纯函数） ← 已完成（M2，95.9%）
  modelfile/              模型客户端（OpenAI 兼容）+ 内容寻址缓存 + prompt v1 ← 已完成（M2，96.4%）
  tomlx/                  最小 TOML 子集扫描器（两个配置共用一份）
  localcfg/               本机配置 ~/.config/idx/config.toml
  invariant/              I1/I2/I3 的机械检查（verify --deep 用）  ← 已完成（M2.5，100%）
  mcpserver/              MCP 只读服务端（薄包装 cmd.Main）          ← 已完成（M4，96.6%）
  doccheck/               文档 ↔ 代码一致性（make doc-check）        ← 已完成
  cmd/                    子命令的装配与输出契约
docs/METRICS.md           数字的唯一来源（性能/规模/成本）
docs/research/            调研档案 + 一次性验证脚本
docs/plan/                里程碑实施计划与接口冻结记录
skills/idx/SKILL.md       随仓库分发的技能：把"读索引走 idx"的纪律装进 agent 宿主
```

> 包清单由 `make doc-check` 与 `go list ./...` 双向比对：这份树与
> [ARCHITECTURE §10](ARCHITECTURE.md) 的树漏一个包、或多写一个不存在的包，`make check` 都会红。

## 开发

```bash
make check               # 格式 + 静态检查 + 全量测试（本地与 CI 跑同一组命令）
make cover               # 同上，多打一次覆盖率
make perf                # 性能验收：按 TESTING §5 的夹具纪律建 6.8k 文件，显式跑
```

底层就是这三条，`make` 只是把它们固定下来：

```bash
go test ./... -cover     # 测试（纯函数包门槛 ≥90%）
go vet ./...             # 静态检查
gofmt -l .               # 格式检查
```

**本仓库自身已接入**（dogfood）：`.idx.toml` 与 `INDEX.md` 随代码入库，
CI（[.github/workflows/ci.yml](.github/workflows/ci.yml)）在测试之后跑一次
`idx verify --deep`（判据见上文的 CI 段）。⚠️ CI 里**不能**跑裸 `idx verify`——
门禁放行后索引必然落后一次提交（[ARCHITECTURE §3.4](ARCHITECTURE.md)），
裸 verify 会让任何含代码变更的提交恒红。

改动走 TDD：RED → FAIL → GREEN → PASS → IMPROVE → Verify。完整流程与 seam 定义见 [TESTING.md](TESTING.md)。

**环境要求**：Go 1.26+。

**版本控制不是必需的。** 索引通过 `Source` 接缝支持三种数据源：

| backend | 需要什么 | 状态 |
|---|---|---|
| `git` | `git` ≥ 2.30 | ✅ 已完成（探活用 `rev-parse --verify --quiet`；`cat-file -e` 在 Apple Git 2.54 上对缺失对象返回 128，分不开"对象不在本副本"与"git 故障"） |
| `dir`（**无版本控制**） | **零外部依赖** | ✅ 已完成（M1.5）：`build`→`status`→`read` 全链路；状态目录 `<root>/.idx/`；`cp -R` 到别处身份仍匹配（I7′） |
| `svn` | `svn` CLI | ✅ 已完成（M3）：契约套件同一套（11 PASS + 1 SKIP——svn 无 submodule 概念）；**D6 的担心未被实测支持**：`svn status -q` 在 6,602 文件上是 **34.9ms**，比 git 的 L2（122ms 热）还快，真正的成本大头是"摘要必须读内容"。见 [M3-svn.md](docs/plan/M3-svn.md) |

> **「我拿到一个项目，它没有 git 也没有 svn」** 是最高频的场景，也是 `dir` backend 存在的理由。
> **无 VCS 可行性的原始实测**（原型期 Python，6,616 文件）：热 **122ms** / 冷 **324ms**。
> ⚠️ 那是**可行性证据，不是当前实现的值**——Go 实现在 6,804 文件上是热 77.6ms / 冷 285.1ms
> （[METRICS §1](docs/METRICS.md)，2026-10-15）。两者口径不同，别混用。
> 见 [ADR-0003](docs/adr/0003-VCS-无关化.md)。

## 已知限制（不假装已解决）

| 限制 | 为什么现在这样 | 何时升级 |
|---|---|---|
| `F!`（被截断的职责）在**内容不变**时会粘住 | 缓存键只含 `sha256(内容)+prompt 版本+模型 id+attempt`（不含旧 `F`）。把旧 `F` 加进键会让同一内容在 `build` 与 `sync` 下产出**两份不同的 `S`**，直接毁掉 §5.4 存在的理由（`S` 的跨运行稳定性是正确性必需） | 内容一变就重新生成；要立刻重算就改 `PromptVersion`（同时判 OVERDUE）配合 `sync --all` |
| `dir` 的反向引用（`[[…]]`）**只能加不能减** | 移除方向需要"改动前的内容"，而 `dir` 没有历史（`Read` 忽略 rev） | `sync --all` 会让整张反向表从新内容重算；或装 git |
| 模型产不出**带锚点的** `S?` | §4 的 `S?: … @anchor` 形态只能由"锚点仍通过闸门"的旧条目带入；prompt 没有表达"我推断但要带证据"的语法 | 出现真实需求时给 `Draft` 加表达 |
| `retries = 0` 不表示"不重试" | §2.2 只定义了"省略 = 2"；为它加 presence 语义会让配置层承担运行时语义 | 出现"重试掩盖了确定性故障"的实测投诉 |
| 二进制文件**只建骨架条目**、非 UTF-8 替换为 U+FFFD | §9.1.2 的 `EXCLUDED` 桶被样例钉死四个，没有"二进制"这一桶；把它摘出覆盖集合会让每次增删 png 都在 MISSING/ORPHAN 之间来回 | 有真实误判案例时再定义第五个桶 |
| `verify --deep` 只机械断言 I1/I2/I3 | I4/I5/I5′/I7′/I8/I9 是**运行间性质**，无法自证——它们固定报 `UNVERIFIABLE`，**不得报通过** | 不需要升级：这是设计（把"无法判定"伪装成"通过"才是要防的） |

## 为什么用 Go

早期判断是 Python 更快（原型就是 Python 写的）。**开源推翻了那个前提**：
安装体验变成陌生人的第一道门槛，而 pre-commit 钩子失败会阻塞 `git commit`——
Python 在 venv / pyenv / conda / homebrew / 系统解释器之间找错一次，用户的提交就被卡住。

详见 [PRD §5.3](PRD.md)。
