# M3 接口冻结与性能结论：svn backend

> 第三个 backend。权威规格见 [ARCHITECTURE §3.0](../ARCHITECTURE.md)（含落地时补的三条实测纪律）
> 与 [ADR-0003](../docs/adr/0003-VCS-无关化.md)；本文件只记**决策**与**实测数字**。
> **单写者：Lead。**

---

## 1. 交付

| 交付 | 位置 |
|---|---|
| `source.Source` 的 svn 实现 | `internal/source/svnsrc/svnsrc.go` |
| backend 契约测试（同一套 `sourcetest`） | `internal/source/svnsrc/contract_test.go` |
| 单元/白盒测试 | `svnsrc_test.go`、`internal_test.go` |
| 性能实测（`IDX_SVN_PERF=1` 才跑） | `perf_test.go` |

契约结果：**11 PASS + 1 SKIP**（SKIP 的是 gitlink 那条——svn 没有 submodule 概念，
`AddGitlink == nil`，按 Factory 契约跳过，不是"没跑"）。

## 2. 决策记录

| # | 决策 | 理由 |
|---|---|---|
| **P1** | `Identify` = **`svnversion` 的修订范围取最大值**（剥掉 `M`/`S`/`P` 后缀） | `svn info --show-item revision <wc根>` 给的是**根目录节点自身的修订**，仓库根建成于 r0 后提交子文件不改变它——实测连续提交三次后仍是 `0`。按文档原口径实现会让 `CoveredBy` **恒真**、门禁形同虚设（契约"最后一次提交前移后必须为 false"当场失败） |
| **P2** | `CoveredBy` 两段式：修订相等 → true；否则 `svn diff --summarize --xml -r <id>:<base>` + **客户端**与 `covered` 求交 | 只比修违反 §9.1.4"漂移只在覆盖集合内求值"——提交一张 PNG 就判"未覆盖"→ 改一个 PNG 就阻断提交（R10 验收失败）。而 `svn diff -r <id>`（单端）是**与工作区比**，那是 §3.4 死锁的入口；两端都必须是提交修订。不把 `covered` 拼进 argv 的理由同 §3.0（ARG_MAX） |
| **P3** | `Files` 枚举走 `svn status -v --xml --no-ignore`，**排除 `ignored`** | `status -q` 会**隐藏未版本控制文件**，而 §3.5 要求未跟踪文件算 MISSING；用户显式忽略的文件不该制造永久 MISSING |
| **P4** | 路径一律走 `--xml` | 纯文本输出把非 ASCII 路径转义成 `{U+4E2D}{U+6587}.go`（与 git 不带 `-z` 同源）。拿它当路径会让 `Read` 必失败 + 覆盖集合多一个永远 MISSING 的幽灵 |
| **P5** | 所有子进程强制 `LC_ALL=C.UTF-8` | 实测：`C`/`POSIX` locale（CI、cron、ssh 非交互会话的默认）下，含中文路径的工作副本被判"不是工作副本"（exit 1）——**含中文路径的工程在 CI 上会永远打不开**。git 不需要这层 |
| **P6** | `Changed` 保留**摘要比对**，不是冗余 | 实测：把内容改成同样长度并恢复 mtime 后 `svn status` **完全无输出**。ADR-0003 那条处方正确 |
| **P7** | `Files(rev≠"")`（历史修订）走 `svn export -r <rev>` 到临时目录 + 本地遍历 | 一次子进程换"按 rev 枚举"。**未在 6.6k 大树上实测**（契约只用小夹具）——若 CLI 频繁传 `--rev` 需补大树计时，已写进包注释 |
| **P8** | 契约测试**默认跑**（包耗时 ~97s，`svn commit` 约 1s/次 × 每个夹具的 Setup） | 它是"三个 backend 同一套契约"这条保证的唯一载体。为了 CI 时间把它默认关掉，等于把这条保证静默降级成"另一个 backend 没验证过"——宁可慢 |

## 3. 性能实测（PRD §7.5 的 **T6**，原 D6）

夹具：`svnadmin create` + `file://` checkout，**6,602 个受版本控制文件**（Java 40% / 前端 20% /
CSS 10% / min.js 5% / XML·MD·properties·sh 余下 + 一个 757KB 文件 + 一个 PNG），`svn 1.14.5`，
本地 FSFS。每条命令 1 次热身 + 3 次取中位；复跑：`IDX_SVN_PERF=1 go test ./internal/source/svnsrc -run TestPerf -v`。

| 跑的是哪条子进程 | 中位 | 三次 |
|---|---|---|
| `svn status -q --non-interactive <wc>` ← **D6 主角** | **34.9 ms** | 37.6 / 34.9 / 33.3 |
| `svn status -v --xml --no-ignore <wc>` ← 本实现的枚举来源 | **98.2 ms** | 99.0 / 97.9 / 98.2 |
| `svnversion <wc>` → `Identify()` | **25.9 ms** | 25.9 / 27.0 / 25.4 |
| `Files("")` = 上一条 + 逐文件内容 sha256（本地，无子进程） | **200.8 ms** | 289.7 / 200.2 / 200.8 |
| `Changed()` = status 全量 + 基线摘要比对 | **241.7 ms** | 280.5 / 241.7 / 209.5 |
| `CoveredBy()` 快路径 = `svnversion` 比修订（不碰工作区） | **24.9 ms** | 25.6 / 24.9 / 24.6 |
| `CoveredBy()` 慢路径 = `svn diff --summarize --xml -r A:B .` + 客户端求交 | **24.8 ms** | 24.4 / 24.8 / 25.0 |
| `Read(rev, 单文件)` = `svn cat -r <rev>` | **11.2 ms** | 11.2 / 11.2 / 10.8 |

**被否掉的机制**（同一夹具手工实测）：`svn ls -R -v -r HEAD <URL>` 157.7ms、其 `--xml` 变体 199.4ms；
`svn cat` 单文件 22.6ms ⇒ 逐文件取内容（5,351 文件）约 **121 秒**；`svn info -R --show-item last-changed-revision` 83.2ms。

**参照物**：git L1 9.5ms、`ls-tree -r -l` 18.7ms、git L2 122ms 热 / 324ms 冷；dir 122ms 热 / 324ms 冷。

### 门槛（在报告里定，不写死在测试里）

| 项 | 门槛 | 实测 |
|---|---|---|
| `Identify` | ≤ 60ms | 25.9ms |
| `CoveredBy`（快/慢） | ≤ 60ms | 24.9 / 24.8ms |
| `Files` / `Changed` | ≤ 500ms | 200.8 / 241.7ms |
| `Read` | ≤ 40ms/文件 | 11.2ms |

> `perf_test.go` 里只留一条**回归哨兵**（`Files` > 30s 才红），不当门槛——门槛的数字会随机器变，
> 写死在测试里只会变成一条"今天绿明天红"的噪声。

### D6 的结论（要回写 ADR-0003）

**ADR-0003 §128 的担心"`svn status` 要扫整个工作副本，可能比 git 慢一个量级"——未被实测支持。**
6,602 文件上 `svn status -q` 是 **34.9ms**，比 git 的 L2（122ms 热）**还快**。
svn 真正的成本大头不是 `status`，而是"**摘要必须读内容**"（`Files`/`Changed` ≈ 200/240ms）——
这与 `dir` backend 的成本结构同源，而不是与 git 同源。

> 这条结论改变了 backend 的定位：svn 不是"更慢的 git"，而是"**有提交身份的 dir**"。
> 它的 `Identify` 便宜（25.9ms，够撑门禁），而逐文件摘要要读内容（与 dir 一样）。

## 4. 已知限制

- **`Files(rev≠"")` 未在大树上实测**（P7）。
- **`svn switch` 之后不重解析 URL**（`Open` 时解析一次）。
- **混合修订工作副本**：`Identify` 取最大节点修订，不区分各子树的修订。
- **不提供 `source.ChangeDetail`**（C1–C4 的逐行变更分类）：那是 `extract` 的接缝，
  当前只有 git 实现它；svn 下分类走"读不到旧内容 → 保守降级 C4"（与 `dir` 同一条路）。
- 包测试耗时 ~97s（P8），这是"同一套契约"的代价。
