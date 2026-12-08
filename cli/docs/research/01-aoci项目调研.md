# 01 — aoci-code 项目调研

> 📦 **本文件是调研档案（已冻结）**，当前规格见 [PRD](../../PRD.md) 与 [ARCHITECTURE](../../ARCHITECTURE.md)。

> 调研日期：2026-10-03
> 对象：<https://github.com/aoci-spec/aoci-code>
> 实测版本：**v0.1.0-rc17**（darwin_arm64 release 二进制）
> 文中所有"实测"均来自本机真实执行，命令与输出见 [04-实验记录.md](04-实验记录.md)。

---

## 1. 它是什么

不是"把代码整理成目录"，而是**让 Agent 先读一份语义索引，再动手改代码**。

- Go 单文件二进制（CLI + stdio MCP server，9 个工具），本地优先、不联网、不存凭据。
- 索引为纯文本 + Git 版本化，存放于**项目根目录**：

| 文件 | 作用 | 是否进 Git |
|---|---|---|
| `aoci.txt` | 根清单：声明索引由哪些卷组成 | ✅ |
| `aoci.meta.txt` | 标签字典与撰写规则 | ✅ |
| `aoci.code.txt` | 每个文件一条 FRAS 记录 | ✅ |
| `aoci.database.txt` | 表级记录（可选） | ✅ |
| `.aoci/` | Baseline、Ledger、配置、事务收据 | ❌（自带 .gitignore） |
| `.mcp.json` / `.codex/config.toml` / `opencode.json` | 宿主 MCP 配置，内含绝对路径 | ❌（init 自动加入 .gitignore） |

**FRAS 条目格式**（实测样张，取自其自身索引）：

```text
go.mod[CG8T]: F:Declares the canonical Go module, exact Go version and pinned runtime graph |
              R:code:third_party/...,code:docs/supply-chain.md |
              A:Go module dependency graph |
              S:The exact local replace keeps builds off unpatched upstream...
```

- `F` 职责 / `R` 必须一起读的文件 / `A` 调用方依赖的公开合同 / `S` 从代码推不出但绝不能弄错的约束
- `[CG8T]` 标签 = 层(C=Code) + 模块 + 重要度(9/8/7/5/3/1) + 规模(L/M/S/T)

---

## 2. 项目健康度（GitHub API 实测）

| 指标 | 实测值 |
|---|---|
| 创建 / 最近推送 | 2026-08-08 / 2026-10-02 |
| Star / Fork / Watcher | 803 / 128 / **4** |
| 贡献者 | **4 人**，`alkor2000` 独占 155 次提交 |
| Release | 10 个（rc8 → rc17），仍为 **release candidate** |
| Release 下载总量 | 约 14,000（rc17 单版 2110；darwin_arm64 171） |
| 未关 Issue | 17（近 7 天新增 11 条） |
| 许可证 | **FSL-1.1-MIT**（Fair Source） |
| 语言 / 规模 | Go，仓库约 6.2M 字符 Go 代码 |

**正面信号：**
- 有真实生产使用者：`kennibal3/Mindcanvas` 仓库带 108KB 的 `aoci.code.txt`，并有连续 `chore(aoci): 同步索引` 提交记录。
- 供应链认真：release 带 `SHA256SUMS` + cosign/sigstore 签名 + 每包 SBOM + `THIRD-PARTY-NOTICES`。
- 文档量远超同类小项目（`docs/` 下 20 个文件，含排障、供应链、回滚）。
- 有配套论文：arXiv [2605.02421](https://arxiv.org/abs/2605.02421)，2026-05-04 提交，12 页。

**保留意见：**
- Star 803 但 Watcher 仅 4，关注度指标异常（不构成结论，仅供参考）。
- 论文作者来自**产品商业方**（云智星学（北京）科技 + 北大新媒体研究院），且论文自述"同一批开发者既开发系统又执行对比"（非盲测），属 arXiv 预印本、未同行评审。
- 中文"实测好评"类博客（知乎、CSDN）抓取时被反爬拦截，**未能验证为独立第三方**。

---

## 3. 论文数据（附消融实验）

论文全称：*AOCI: Symbolic-Semantic Indexing for Practical Repository-Scale Code Understanding with LLMs*

- 规模：4 个项目 × 3 个模型 × 6 种上下文条件 = 2160 次评测；另 19 个工业任务 / 5 个系统。
- 主结论：AOCI 优于所有可部署基线，仅次于 Oracle 上界；工业任务 **0 终态缺陷**，而三个主流 agent 工具在 12 个任务中引入缺陷、消耗 **4–130×** token（p<0.001）。
- **消融实验（这是最有价值的部分）**——去掉各组件对整体准确率的影响：

| 变体 | Overall | 变化 |
|---|---|---|
| 原始 AOCI | 73.52% | 基准 |
| 去掉 ABCDE 标签 | 73.78% | +0.26（n.s.） |
| 去掉 ABCD | 70.68% | −2.84 |
| 自然语言改写 | 67.96% | −5.56 |
| 去掉 R | 65.78% | −7.74 |
| **去掉 S** | **53.45%** | **−20.07** |
| **去掉 FRAS 结构** | **35.66%** | **−37.86** |

→ 说明**结构化格式本身和 `S` 字段是承重的**，不是装饰。这对我们自研格式有直接指导意义。
- 论文自述局限：评测集中于 Web 技术栈（Node.js / Go / TypeScript）；单项目消融；公开仓库存在预训练污染风险。

---

## 4. 本机实测：踩到的两个坑

### 坑 1：macOS 路径别名直接导致命令失败

在 `/tmp/aocitest`（macOS 上 `/tmp` 是 `/private/tmp` 的符号链接）执行 `init`：

```
错误: 项目配置或初始化状态无效(error_code=config)
保留的机器事实：safe_inventory_git_boundary_mismatch
```

改用 `pwd -P` 解析出的真实路径 `/private/tmp/aocitest` 后立即正常。**家目录软链、外置盘、iCloud/Dropbox 同步目录都有同样风险，必须传真实路径。**

### 坑 2：`status --deep` 与 `index inventory` 在默认布局下直接报错

```
$ aoci --repo . status --deep --json
{"exit_code": 3, "message": "该命令或兼容写入路径不支持修改Volumes v1正式认知"}

$ aoci --repo . index inventory --json
{"exit_code": 3, "message": "同上"}
```

这不是用户配置问题：volumes-v1 是 `init` 的默认布局，而这两个命令是 Legacy 专用、计划在 v0.2.0 移除。官方 README 也确认了这点。对应社区 issue [#92](https://github.com/aoci-spec/aoci-code/issues/92) 描述的同一类"兼容守卫阻断合法路径"问题。**唯一可用入口是 `index agent guide` 和 MCP 通道。**

---

## 5. 社区评价：三个真实的负面主题（均为 open issue）

### 主题 A：大仓库索引撑爆上下文 — [#96](https://github.com/aoci-spec/aoci-code/issues/96)（2026-10-03 提出）

> 中型项目索引约 123K token，Codex 默认上下文 256K。会话启动先花十几分钟读完整索引，任务没开始就吃掉一半上下文；`AGENTS.md` 又规定压缩上下文后必须重读索引，于是陷入"读索引 → 压缩 → 重读"循环。
> "我的 codex 才跑了第一轮就受不了了主动建议我停掉它。"

### 主题 B：慢 — [#87](https://github.com/aoci-spec/aoci-code/issues/87)

- 官方宣称：20 万行代码约需 1 小时建索引。
- 实测反馈：800 多个代码文件建索引耗时数小时；**改一个文件的增量维护最少 45 秒**，多改几个文件要十几分钟。
- 作者回应：Baseline 记文件指纹，maintain 只发改动文件给模型；首建慢躲不掉；rc16 已把每批响应砍半。

> **本机实测补充**：`scan` 本身极快（32 个文件 0.35 秒），且**确实遵守 `.gitignore`**（实测排除项未进入清单）。真正的耗时在**模型创作轮次**，而非扫描——这修正了 issue 中"排除的文件仍被扫描"的说法。

### 主题 C：治理状态机自相矛盾 — [#74](https://github.com/aoci-spec/aoci-code/issues/74)（已修）、[#92](https://github.com/aoci-spec/aoci-code/issues/92)（open）

- #74：Ledger 说事务已成功，`aoci_header` 却报存在未解决 Recovery 并失败关闭，而 `aoci_maintain` 报 `recovery_pending=false`——自身状态互相矛盾，且 Guide 未提供合法关闭命令。
- #92：volumes-v1 下二进制/超大文件永久滞留 `pending_curation`，而唯一能签发 `plan_id` 的 `index agent plan` 被兼容守卫 `exit 3` 阻断，**没有任何合法裁决出口**。报告者附了完整复现步骤、版本号、SHA256 和两个真实仓库。

另有 Windows Defender 误报 [#84](https://github.com/aoci-spec/aoci-code/issues/84)（无代码签名，属常见现象）。

**模式判断**：这类"治理状态机缺陷"反复出现，是设计复杂度过高的典型症状。它的重（Baseline 版本链、CAS、Ledger、事务收据、Recovery、Overview 分块 + Attestation）是为"非专业开发者把整个系统交给 agent"这个场景服务的，与我们的需求不匹配。

---

## 6. 许可证约束（FSL-1.1-MIT）

```
Permitted Purpose = 非 Competing Use 的任何用途
Competing Use = 向他人提供的商业产品或服务，且：
  1. 替代本软件；或
  2. 替代我们基于本软件提供的其他产品或服务；或
  3. 提供与本软件相同或实质相似的功能
明确允许：内部使用 / 非商业教育 / 非商业研究 / 为被许可方提供专业服务
```

| 事项 | 判定 |
|---|---|
| 借鉴 FRAS/ABCDE 的**格式与思路** | ✅ 可以，思想与文本约定不受版权保护 |
| **直接抠代码** | ❌ 违反许可；且会把两万行治理状态机及其既有缺陷一起继承 |
| 自己实现 + README 注明"格式受 AOCI-CODE 启发" | ✅ 推荐路线 |

各版本在发布满两年后自动转为 MIT。

---

## 7. 对 aoci 的最终评价

**工程水准在开源小项目里属上乘**：文档、供应链、论文、消融实验、跨平台 CI 都到位，作者响应 issue 也认真（#74 有详细根因说明）。

**但不适合直接采用**，原因有三：

1. **重**：九工具、Baseline/CAS/Ledger/Recovery/Attestation 全套治理，为我们的场景提供了不需要的复杂度，同时带来了反复出现的状态机缺陷。
2. **上下文成本**：完整 Overview 的"正典读取"路径在大仓库上会挤压 agent 的有效工作上下文。
3. **单仓库绑定**：`--repo` 是单值启动参数（源码实测 `PersistentFlags().StringVar`），多仓库需要多实例 + 多份配置 + 多次重启。

**值得复用的部分**：FRAS 四字段的信息模型、`S` 字段这一洞见（论文证明它贡献了 −20 个百分点的准确率）、纯文本 + Git 版本化的形态、以及"机器签发 batch_id/candidate_id 约束模型写入"的强制思路。

---

## 参考

- 仓库：<https://github.com/aoci-spec/aoci-code>
- 论文：<https://arxiv.org/abs/2605.02421>
- 宿主接入文档：<https://github.com/aoci-spec/aoci-code/blob/main/docs/agent-integrations.md>
- 范围与预算：<https://github.com/aoci-spec/aoci-code/blob/main/docs/managed-scope-and-budget.md>
