# M4 接口冻结：MCP 只读服务端

> 第四个阶段。权威规格见 [ARCHITECTURE §11](../../ARCHITECTURE.md) 与 [PRD §7](../../PRD.md) 第 3 条判据；
> 本文件只回答"这一层长什么样、边界在哪"。**单写者：Lead。**
> 上一阶段的记录见 [M2-接口冻结.md](M2-接口冻结.md)。

---

## 1. 为什么要有这一层

PRD §7 第 3 条成功判据是"**陈旧不会静默发生**"。它的保证范围分两层：

| 层 | 覆盖条件 | 机制 |
|---|---|---|
| 提交时拦截 | **仅限装了钩子**的仓库 | `pre-commit` → `idx verify`（只在 exit 1 阻断） |
| 读取时可见 | 全部仓库 | `idx read` 把新鲜度放在内容**之前** |

第二层有一个前提：**读取方走 `idx read` 而不是 `cat`**。MCP 服务端存在的唯一理由
就是把这个前提变成结构性的——agent 通过工具拿条目，拿到的第一行必然是新鲜度头，
它**没有机会**绕过。

> 所以这一层的正确性判据不是"功能多"，而是"**不可能拿到没有新鲜度警告的条目**"。
> 这也是它只做读取包装、**不复制任何 read/status/verify 逻辑**的原因：
> 复制一份就等于把这条契约抄两遍，两份必然漂移，而漂移的表现正好是这一层要防的事。

## 2. 范围

| 交付 | 位置 |
|---|---|
| MCP（JSON-RPC 2.0 over stdio）服务端 | `internal/mcpserver/` |
| 二进制入口 | `cmd/idx-mcp/main.go`（只有 `os.Exit(mcpserver.Serve(os.Stdin, os.Stdout))`） |

**只暴露三个只读工具**，不暴露 `sync`/`build`/`init`/`cache`：

- 写命令要**花钱**，而 MCP 客户端不该在用户不知情时花钱（PRD R5：生成层只由显式命令触发）；
- 接入命令（`init`）会改用户仓库，属于"不可逆的外部可见操作"，更不该由一次工具调用触发。

**实现方式是薄包装**：`mcpserver` 只调用已导出的 `cmd.Main(args, stdout, stderr) int`，
把 stdout 原文与 exit code 映射成工具结果。**它不 import `entry`/`drift`/`indexfile`**，
唯一的 idx 依赖是 `internal/cmd`。

## 3. 三个工具

### `idx_read`

- **描述**：读取索引条目：新鲜度先于内容（第一行恒为 CLEAN/STALE 等新鲜度头，其后是分隔线与条目正文）。等价于 `idx read --repo REPO PATH…`。
  > **2026-10-15 修订（字段图例）**：真机审查里 58/393 条职责被截断，读者只看到半句
  > `F!: …`，而没有任何地方说这个词是什么意思——**读法的成本该由描述吸收**，不是让
  > agent 去翻仓库文档。新描述（与 `tools.go` 逐字一致）：
  > `读取索引条目：新鲜度先于内容（第一行恒为 CLEAN/STALE 等新鲜度头，其后是分隔线与条目正文）。字段：F 职责、S 约束、A 对外契约、R 关系；F! 表示职责超长被截断（尾部已丢，别当完整），S? 表示模型推断（须自己核实）。等价于 idx read --repo REPO PATH…。`
- **inputSchema**

```json
{"type":"object","properties":{"repo":{"type":"string","description":"项目路径；省略时用服务进程的工作目录"},"paths":{"type":"array","items":{"type":"string"},"minItems":1,"description":"相对项目根的路径，至少 1 个"}},"required":["paths"]}
```

### `idx_status`

- **描述**：漂移报告（零模型、零网络）：第 1 行是裁决（CLEAN/STALE），其后固定七行 STALE/MISSING/ORPHAN/UNVERIFIABLE/GATE/FAILED/EXCLUDED。等价于 `idx status --repo REPO`。
  > **2026-10-15 修订**：原描述写"固定六行"。第 1 行裁决是那时补的（M2 冻结 §8 修订 R-1）
  > ——在此之前，干净索引的工具结果第 1 行是 `STALE` 行标签，**agent 会把干净索引读成陈旧**。
  > **2026-10-15 修订（边界口径）**：同一份真机报告里，agent 还要自己写一段解释
  > `覆盖 HEAD（75104703…）` 与 `git rev-parse HEAD`（`509ae47f`）为什么不一样，
  > 以及 58 条 `F!`、163 个后缀外文件**在 MCP 面上结构性看不到**（本工具的 schema
  > 只收 `repo`，`--why`/`--excluded` 是 CLI 的旗标）。两件事都在描述里给出口径与下钻命令：
  > `漂移报告（零模型、零网络）：第 1 行是裁决（CLEAN/STALE），其后固定七行 STALE/MISSING/ORPHAN/UNVERIFIABLE/GATE/FAILED/EXCLUDED。注意第 1 行括号里的哈希是「索引覆盖点」，不是当前 HEAD（索引自身的提交会让 HEAD 前进一格，与 git rev-parse HEAD 不符属正常）。F! 截断与 S? 推断的计数只在 CLI 的 idx status --why 里，后缀非白名单等排除明细在 idx status --excluded。等价于 idx status --repo REPO。`
  > **2026-10-15 修订（随 M2 冻结 R-8）**：上一段里"注意……不是当前 HEAD"那句已经是
  > **no-op**——裁决行自己改成了 `索引建于 X`，并在与当前 HEAD 不同时把 HEAD 一并给出。
  > 描述随之收短（与 `tools.go` 逐字一致）：
  > `漂移报告（零模型、零网络）：第 1 行是裁决（CLEAN/STALE），其后固定七行 STALE/MISSING/ORPHAN/UNVERIFIABLE/GATE/FAILED/EXCLUDED。第 1 行括号里是索引建点，与当前 HEAD 不同时一并给出当前 HEAD。F! 截断与 S? 推断的计数只在 CLI 的 idx status --why 里，后缀非白名单等排除明细在 idx status --excluded。等价于 idx status --repo REPO。`
- **inputSchema**

```json
{"type":"object","properties":{"repo":{"type":"string","description":"项目路径；省略时用服务进程的工作目录"}}}
```

### `idx_verify`

- **描述**：门禁语义的只读校验：只用「提交↔提交」覆盖谓词，不碰工作区；覆盖到 HEAD 时 exit 0 且无输出，落后提交时 exit 1 并给出结论行。等价于 `idx verify --repo REPO`。
- **inputSchema**

```json
{"type":"object","properties":{"repo":{"type":"string","description":"项目路径；省略时用服务进程的工作目录"}}}
```

> **`idx_verify` 的返回文本里没有 `STALE`**：verify 走的是**覆盖谓词**（提交↔提交），
> 它的结论是 `索引未覆盖到 HEAD（…）`，不是 `STALE`（那是工作区谓词的词）。
> 这一层不许把两个谓词的说法混起来——混起来正是 §3.4 那条死锁的入口。
> 有一条反面断言钉着"verify 的文本里不许出现 `已变`"。

## 4. 结果与错误映射

**结果文本形状**（三段拼接，顺序承重）：

```
[CLI stdout 原文]
[stderr:
 + CLI stderr 原文]        ← 仅当 stderr 非空
[exit code: N]            ← 恒有
```

stdout 原文**必须在最前**：否则 `read` 的新鲜度头会被挤到第二行，这一层就白做了。

| CLI exit | `isError` | 理由 |
|---|---|---|
| 0 | `false` | 正常 |
| 1 | `false` | "有漂移"是一个**结论**（`read`/`status` 的头行/trace 里已经写着），不是工具调用失败 |
| ≥2 | `true` | 2 = 无法判定、3 = 未建立索引 / 生成失败 —— 工具没能给出结论 |

## 5. 协议

- **传输**：stdio，**一行一个 JSON-RPC 2.0 对象**（stdio 传输的消息不得含内嵌换行）。
- `initialize` → `protocolVersion`（**原样回显客户端请求的版本**）、`capabilities:{tools:{}}`、`serverInfo:{name:"idx",version:"0.0.1"}`。
- `notifications/*` 与一切**无 `id`** 的消息 → **不回响应**（通知没有 id；回一条空响应会让客户端读到一条非法消息）。
- `ping` → `{}`。它是 MCP 基础协议的一部分，不受 capabilities 约束；回 `-32601` 会让一次探活被读成"服务端坏了"。
- `tools/list` → 三个工具的 name/description/inputSchema。
- `tools/call`：未知工具名 / 参数不是对象 / 缺 `name` / `arguments` 不是对象 / `paths` 缺失或为空或类型错 → **一律 `-32602`**。
- 未知方法 → `-32601`；解析不了的行 → `-32700`（`id` 为 `null`）；缺 `method` → `-32600`。
- **每条响应都必须带 `id`（原样回显，含字符串 id）**：缺了会让客户端永久挂住。
- 每条响应后**立即 Flush**：不刷缓冲同样会让客户端死锁。
- EOF → exit 0；读/写错误或单行超过 8 MiB → exit 1。

## 6. 决策记录

| # | 决策 | 理由 |
|---|---|---|
| **N1** | 薄包装 `cmd.Main`，**不复制**任何只读逻辑 | 见 §1。有一条测试专门证伪"复制"：独立跑一次 `cmd.Main`，断言工具文本 == `[stdout 原文][stderr 段][exit code]` |
| **N2** | 只读三工具，写命令一律不暴露 | 花钱的操作与改用户仓库的操作都不该由一次工具调用触发 |
| **N3** | `repo` 省略 = 服务进程工作目录，**不猜父目录** | PRD §8："不猜父目录、不自动 `git init`" |
| **N4** | exit 1 → `isError:false` | 它是结论不是故障；把它当错误会让 agent 学会忽略 `isError` |
| **N5** | `initialize` 原样回显协议版本 | **规范上的让步**：MCP 要求服务端回一个自己支持的版本，原样回显等于声称支持任意版本（含未来版本）。选它是因为"最不容易出错"，且本层实现在已知的三个版本间没有行为差异。**代价写在这里**：真正的版本差异出现时，必须改成白名单 |
| **N6** | 实现了 `ping`（不在最初清单里） | MCP 基础协议，不受 capabilities 约束；回 `-32601` 会被读成"服务端坏了" |
| **N7** | 不做 `resources/*` / `prompts/*` / `completions/*`、不做 HTTP/SSE 传输、不做服务端→客户端通知 | capabilities 只声明 `tools`，客户端不会调；三个只读命令是毫秒级同步调用，没有可报的进度；本地单机场景 stdio 是唯一需要的形态 |
| **N8** | 路径走 `--` 之后传给 CLI | 路径以 `-` 开头时不会被 `flag` 解析成选项 |

## 7. 判据与证据

| 判据 | 证据 |
|---|---|
| `idx_read` 的返回**第一行必然是新鲜度头** | 单独一条测试（`CLEAN` 首行 / 漂移时 `STALE` 首行 / 多路径按参数顺序）；另一条测试断言工具文本 == CLI 输出原文（证伪"本层复制了逻辑"） |
| `idx_status` 返回**裁决行 + 七行**（M5 的 P6 拆出 FAILED） | 干净 exit 0 / 漂移 exit 1，两次都 `isError:false`；干净索引**第 1 行必须是 `CLEAN`**（2026-10-15 前这条断言写成"第一行以 STALE 开头"，因为行标签恰好也叫 STALE 而恒真） |
| `idx_verify` 只用覆盖谓词 | 干净时 stdout 为空（文本只有 `exit code: 0`）；漂移时 `索引未覆盖到` + stderr 修复命令 + exit 1；**反面断言**：文本里不许出现工作区谓词的 `已变` |
| 协议边界 | 通知不回响应 / 未知方法 `-32601` / 非法 JSON `-32700` / 缺 method `-32600` / 六种参数错 `-32602` / 每条响应带 id / 空行不产生响应 / CRLF / 立即 Flush |
| 降级路径 | 不存在的仓库 → exit 2 `isError:true`；未建立索引时 `status` 3 / `read` 2 / `verify` 放行 0，三种都按 CLI 语义映射 |
| 覆盖率 | `internal/mcpserver` **96.6%**（35 条测试）；5 次变异（通知回响应、响应去 id、exit 1 当错误、不 flush、给 stdout 加前缀）分别杀死 3/8/4/4/8 条用例 |
| 真二进制冒烟 | `printf 'initialize / notifications/initialized / ping / tools/call(idx_status)' \| ./idx-mcp` 四行输出正确、exit 0 |

## 8. 不做的事

- **不做 HTTP/SSE 传输**：本地单机场景不需要（见 N7）。
- **不暴露写命令**：见 N2。
- **不做索引内容的语义判断**：MCP 只搬运 `idx read` 的输出，它自己**不判断**条目对不对
  （§11 的"锚点语义正确性校验"明确不做）。
