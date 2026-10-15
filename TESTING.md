# TESTING — TDD 流程与测试策略

> 本文说"怎么测"。要什么看 [PRD](PRD.md)，怎么做看 [ARCHITECTURE](ARCHITECTURE.md)，术语看 [CONTEXT](CONTEXT.md)。

---

## 1. 循环

每个非平凡改动走完整六步，**顺序不可跳**：

```
RED      先写一个失败的测试，精确描述期望行为
FAIL     确认它确实失败（Go 里编译失败也算 RED，但不能是"绿着但没测到"）
GREEN    用最小改动让它通过
PASS     确认通过，且其他测试未被破坏
IMPROVE  重构，测试保持通过
Verify   gofmt → go vet → go test ./... -cover →（改了依赖则 go mod tidy）
```

**重构不属于 RED→GREEN 循环**：这两步只做让测试通过的最小改动。

### 两条判据（用来发现反模式）

- **重构后行为没变、测试却坏了** → 测试耦合了实现细节
- **改了行为、测试却依然通过** → 多半是同义反复

期望值必须来自独立事实源：**手算过的字面量、git 的权威输出、规格文本**。
不允许"用被测实现的算法算出期望值"——构造上永远通过，等于没测。

## 2. Seam：公共接口是什么，测哪几个

**这是动手前必须先定下来的东西。** 每个 seam 是一个"能观测行为、而不必伸手进去"的边界。

| # | Seam | 形态 | 测试类型 | 为什么是它 |
|---|---|---|---|---|
| **S1** | `internal/indexfile` | **纯函数**：文本进、结构出 | Unit | `INDEX.md` 的格式契约；漂移检测与闸门都依赖它 |
| **S2** | `internal/drift` | **纯函数**：`(indexed, coverage, changed []string, verifiable bool) → Report` | Unit | 漂移**分类规则**（§9.2 六种状态）。backend 的输出作为参数传入，因此不需要真仓库。<br>⚠️ **标记自洽性前置门不在这个签名里**（`cov`/`model` 不符 → `OVERDUE`）：它问的是"集合还作不作数"，由调用方在 `Classify` 之前完成（ARCHITECTURE §9.2） |
| **S3** | `internal/entry` 闸门 | **纯函数**：`(path, f string, ss []S, src []byte) → []Violation` | Unit | 三条机械闸门；纯判定，零 IO。**`path` 是必需的**——G2③ 要拿文件基名判断"主类型名"，早先漏了它，那条闸门按签名根本写不出来 |
| **S4** | `internal/source` | **接口** `Source`（§3.0）：`Kind/Identify/Files/Changed/CoveredBy/Read` | Contract + Integration | 三个 backend 共用一套契约测试（套件在 `internal/source/sourcetest`）。**契约测试是这里的重点**——它保证 git/svn/dir 语义一致 |
| **S4′** | 同上，`dir` backend | 无 VCS 目录 | Integration | **零外部依赖**，是三个 backend 里最容易测的；也是"复制到另一台机器仍可判定"（I7′）的验证场 |
| **S4a** | `internal/statcache` | 纯函数 + 文件 IO | Unit + Integration | 缓存只用于证伪（跳过哈希），**缓存丢失只能变慢、不能给出错误结论**——这条要有专门测试 |
| **S5** | CLI | `idx <cmd>` 的 stdout + exit code | E2E | 只覆盖关键路径，不重复单元测试已覆盖的分支 |

**S2 的设计是这个分层的关键**：`drift` 不自己调 git，而是接收
`indexed`（`INDEX.md` 里的路径）、`coverage`（覆盖集合）、`changed`（`git diff` 的结果）、
`verifiable`（`src_id` 能否在当前副本上重算）。
于是 STALE / MISSING / ORPHAN / UNVERIFIABLE 四种结论的全部边界情况
都能用字符串切片测出来，不需要仓库夹具。

> 原设计把 S2 定为 `(rec, cur string, changed []string)`，其中 `cur` 是一个 tree oid。
> **那个签名本身就是缺陷的载体**——它假设存在一个"当前树的 oid"，而那个 oid 在克隆后不存在。
> 现在 git 的产出全部是**路径列表**与**布尔可达性**，不可能再藏这种假设。

**S2 只覆盖 `status`/`read` 的工作区谓词。门禁的覆盖谓词不属于 S2**——它是
`gitrepo` 上的 `(srcCommit, head) → bool`，因为它是**提交↔提交**比对，
不接收任何工作区数据。两者混用会死锁（[ARCHITECTURE §3.4](ARCHITECTURE.md)），
所以它们在类型上就必须分开：**一个接收工作区路径列表，一个只接收两个 commit sha。**

**S1/S3 是纯函数，是这个项目最该被测满的部分**——它们是正确性的所在，且零依赖。

## 3. 覆盖率门槛

覆盖率是**上限不是起点**——它表示"这类代码该有的最低保障"，不是"每个改动都要写这么多"。
为凑数字写同义反复的测试，比不写更糟。

| 范围 | 门槛 |
|---|---|
| `indexfile` / `drift` / `entry`（纯函数） | **≥ 90%** |
| `gitrepo` | 集成测试覆盖主路径，不追行数 |
| `cmd`（装配层） | 不追覆盖率，靠 E2E |

## 4. 测试夹具

### 4.0 backend 契约测试（S4）

**同一套测试跑三遍，三个 backend 都要过。** 套件是 `internal/source/sourcetest`——
一个能被 import 的**普通包**（不是 `_test.go`）：它必须与三个实现分离，
否则"同一套契约"会退化成三份各写各的测试。

套件由**原语**驱动，而不是让每个 backend 自己写测试体：

```go
// Factory 把"怎么造一个项目"与"契约是什么"分开。
type Factory struct {
    Kind source.Kind
    // Setup 建一个干净的项目：语料 = Fixture()，外加一条符号链接 FileLink。
    // 返回 Source 与项目根**物理路径**（符号链接已解析）。
    Setup func(t *testing.T) (source.Source, string)
    // Copy 复制成另一个副本（git 必须走 file:// 克隆，见 §4.1；dir 用 cp -r）。
    Copy func(t *testing.T, root string) (source.Source, string)
    // Edit 写一个文件的内容，只动工作区、不提交。
    // 已跟踪的会变"已改"，不存在的会变"未跟踪的新文件"——契约两条都要用。
    Edit func(t *testing.T, root, relPath, content string)
    // Commit 提交一次（HEAD 前移）。nil = 该 backend 没有"提交"概念（dir）。
    Commit func(t *testing.T, root, msg string)
    // AddGitlink 造一个 submodule 条目（gitlink）并提交，返回它的路径。
    // nil = 没有这个概念（dir）。**只被"符号链接与 gitlink"那条契约调用**：
    // 留在 Setup 里会让工作区相对快照永久非空，污染「干净状态 Changed 为空」一串断言。
    AddGitlink func(t *testing.T, root string) string
}

func RunContract(t *testing.T, f Factory)
```

| 契约 | 断言 |
|---|---|
| `Identify()` 稳定 | 连算 100 次相同；**换一个副本再算，仍然相同**（I7′） |
| `Files()` 一致 | 与文件系统遍历的结果集合相等（git 下已验证过 A−B=0、B−A=0）；每个 `FileMeta.Size` 与 **`os.Lstat`** 相符（不是 `os.Stat`——那会跟随符号链接） |
| **摘要与内容同构** | 同内容 → 同摘要；改内容 → 摘要变；改回 → 摘要回到原值。**不需要知道用的是 sha1 还是 sha256**，但足以证伪"摘要其实是 mtime / 随机数" |
| `Changed()` 正确 | 改一个文件 → 非空且精确（只含该文件）；改回 → 空；复制目录后 → 空 |
| `CoveredBy(idx, covered)` 的语义**按 backend 分别断言** | **git/svn：改了文件但没提交 → 仍为 true**（不碰工作区，这条是门禁无死锁的契约保证）；**提交一次后 → false**<br>**dir：改了文件 → 为 false**（没有"提交"概念，`CoveredBy` 等价于 `Changed`）<br>**共同**：`covered` 之外的文件变化**不影响**结果（§9.1.4） |
| `Read()` 与 `Files()` 对齐 | 每个 `Files()` 返回的路径都能 `Read()` 成功，且内容与工作区文件**逐字节相同** |
| **符号链接** | 必须收录（它是被跟踪的文件）；`Size` 与 `os.Lstat` 相符；`Read` 返回**链接目标本身**（blob 语义），与 `os.Readlink` 一致 |
| **gitlink（submodule）** | 必须**排除**：内容不在本仓库，`Read` 必定失败。（`AddGitlink` 为 nil 时不做这条断言） |
| **错误语义** | `covered` 为空 → 报错（那是"无法判定"，不是"没有漂移"，PRD §8 的 exit 2）；`src_id` 为空 → `Changed`/`CoveredBy` 都报错；**已取消的 ctx → 五个方法全部报错**（它们跑在 pre-commit 的提交路径上） |
| **无 VCS 目录不报错** | `dir` backend 在没有任何版本控制元数据的目录上正常工作（`Kind() == dir`，其余契约照跑） |

> **`covered` 参数在契约里怎么给**：套件自己用 `Files(ctx, "")` 求出当前集合再传进去。
> 这样这条契约测的是"谓词在集合内求值"，而不是"实现有没有把集合写死"。

> **`Read()` 的对照物是工作区**：干净副本上 `Read(Identify(), p)` 必须等于 `os.ReadFile(root/p)`。
> 一条断言同时证伪"读错版本"和"读错文件"。（符号链接是例外，它的内容语义由上面那条单独断言。）

> ⚠️ **夹具不许替实现兜底。** 实测过一个真实的遮蔽：夹具在临时仓库里设了
> `core.quotepath=false`，于是把实现里的 `-c core.quotepath=false` 删掉，契约**照样全绿**。
> 现在夹具刻意把这个值设成相反的 `true`——实现必须自己带对参数，且测试不依赖跑测试那台机器的全局配置。

> **`dir` backend 的契约测试同时是 I7′ 的验证场**：把项目目录 `cp -r` 到别处，
> `Identify()` 必须算出相同的值。这是"索引跟着项目走"能否成立的根本。

### 4.1 临时 git 仓库（S4-git）

```go
// newTestRepo 建一个临时 git 仓库，返回物理路径。
func newTestRepo(t *testing.T) string
```

**⚠️ 必须解析符号链接。** macOS 上 `t.TempDir()` 可能落在 `/var/folders/...`，
而 `/tmp` 是 `/private/tmp` 的符号链接——git 报告的仓库根与传入路径不一致会触发边界失配。
调研阶段在 aoci 上踩过这个坑（[docs/research/01 §4](docs/research/01-aoci项目调研.md)），
本机原型也踩过一次。

```go
dir, err := filepath.EvalSymlinks(t.TempDir())
```

夹具里**统一设 `core.quotepath=true`（与实现所需的值相反）**。这条是实测出来的：
设成 `false` 会把「实现忘了处理路径转义」这件事**遮住**——把实现里的防护删掉，契约照样全绿。
设成 `true` 还让结果不依赖跑测试那台机器的全局 git 配置（用户完全可能全局设了 `false`）。

> 承重的是实现侧的 `-z`：它抑制**全部**转义（引号、反斜杠、控制字符、非 ASCII 全不转），
> `-c core.quotepath=false` 只是兜底。实测记录见 [ARCHITECTURE §9.1.0](ARCHITECTURE.md)。

**⚠️ 克隆测试必须用 `file://`，不能用 `--local`（默认的本地路径克隆）。**
`--local` 硬链源仓库的**全部**对象，包括不被任何 ref 引用的不可达对象——
于是"把不可达 oid 写进标记"这类缺陷在测试里完全看不见。调研阶段的
"全新克隆 CLEAN 25ms"就是这么测出来的，掩盖了那个不可达对象缺陷（见 [ARCHITECTURE §3.6](ARCHITECTURE.md)）。

```go
// 错：硬链全部对象，含不可达对象
exec.Command("git", "clone", srcDir, dstDir)
// 对：走真正的对象传输，只带走可达对象
exec.Command("git", "clone", "file://"+srcDir, dstDir)
```

### 4.2 测试之间不共享可变状态

每个测试自建临时仓库，`t.Cleanup` 清理。禁止包级共享的可变夹具。

### 4.3 不 mock 的与要 mock 的

| 依赖 | 处理 |
|---|---|
| git | **不 mock**。用真仓库——git 的真实行为（对象可达性、rename 检测、`file://` 克隆）正是要测的东西 |
| 模型 | **必须 mock**。`model.Client` 是接口，测试里用固定返回的 stub |
| 网络 | 测试中禁止真实网络调用 |

## 5. M1 垂直切片

**垂直切片，不是水平切片**：一个测试 → 一份实现 → 下一片。
不做"先把测试全写完再写实现"——那验证的是想象出来的行为。

**下表 44 行**（编号 1–40 + 6b–6e）横跨 M1 → M5 与三处补丁。M1 是"确定性层 + 三个只读子命令"，
M2 起才有模型调用（`entry` 与 `modelfile` 的切片在 M2 开工时另立，现已全部完成）。

> 状态：✅ 完成 ｜ 🟡 部分（括号里写明缺什么）｜ ⬜ 未开始。

| # | 切片 | 交付 | M | 状态 |
|---|---|---|---|---|
| 1 | `ParseMarker` | 从 `INDEX.md` 解析机器标记（v4），区分"无标记"与"标记损坏" | M1 | ✅ 已完成（含 v4/backend/`cov` 校验，100% 覆盖） |
| 2 | `FormatMarker` + round-trip | 序列化；断言 `Parse(Format(m)) == m`；**非法标记拒绝序列化**（写不出一个不能断言的标记） | M1 | ✅ 已完成 |
| 3 | `ParseEntries` / `FormatEntries` | 条目读写（**含每条目摘要**，§3.3） | M1 | ✅ 已完成（含摘要缺失/非法 → `DigestOK=false`；indexfile 99.0%） |
| 4 | `source.Identify()` + `source.Files()` | git backend：`rev-parse` + `ls-tree -r -l`；**契约测试先立住**（§4.0） | M1 | ✅ 契约测试已立住（git 全绿，含 `rev` 语义、含空格/中文路径语料、子目录与 worktree 集成） |
| 5 | `drift.Classify` | §9.2 的六种状态 | M1 | ✅ 已完成（纯函数 100%；前置门 `Precheck` 同批落地，文案逐字节测） |
| 6 | `source.Changed(idx)` | git backend：`diff --name-only` + 未跟踪 + `cat-file -e` 探活；**含 racy 冷路径** | M1 | ✅ 已完成（`--end-of-options`、空 rev 报错；探活**改用 `rev-parse --verify --quiet <id>^{commit}`**——Apple Git 2.54 的 `cat-file -e` 对缺失对象返回 **128** 而非 1，按退出码分不开"对象不在本副本"与"git 故障"） |
| 6b | `statcache` | **缓存只用于证伪**——命中且摘要==基线才跳过哈希，否则重新哈希。热/冷成本见 [METRICS](docs/METRICS.md)（原型期 122/324ms → 当前 77.6/285.1ms） | M1 | ✅ 已完成（92.6%；M1 期 6,804 文件 clone 态实测：热 **146.7ms** / 冷 **302.3ms**；缓存摘要改全 0 后结论逐字节不变） |
| 6c | `entry digest` 读写 | `## <path> <12hex>` 的解析与序列化；改坏摘要 → 判为已变 | M1 | ✅ 已完成（随切片 3；`status --why` 计数 `DIGEST_MISSING`，E2E 钉住） |
| 6d | `source.CoveredBy(idx, covered)` | **覆盖谓词**（不碰工作区）；`idx verify` 的唯一依据。git：提交↔提交；dir：集合内摘要比对 | M1 | ✅ 已完成（契约对 git/dir/svn 三方全绿。dir 于 M1.5、svn 于 M3 交付；本行原写"dir 待 M1.5"，已于 2026-10-15 更新） |
| 6e | `source.Read(rev, path)` | 三个 backend 各读一遍；**`Files()` 返回的每个路径都能 `Read()` 成功** | M1 | ✅ 已完成（三个 backend 全绿：dir 随 M1.5、svn 随 M3；本行原写"dir/svn 待 M1.5 / M3"，已于 2026-10-15 更新） |
| 7 | `idx status` | CLI：漂移报告 + exit code | M1 | ✅ 已完成（**裁决行 + 七行**恒打印——裁决行见切片 35，`GATE`/`FAILED` 拆族见切片 36；`--why` / `--excluded` / `--worktree`；E2E 逐行断言） |
| 8 | `idx read` | 新鲜度先于内容输出 | M1 | ✅ 已完成（§1.1 逐字节：头行 4 种 + 明细 4 种 + 条目原样块；L1＋被请求路径的 L1′） |
| 9 | `idx verify` | **门禁无死锁**：`src_id` 覆盖 HEAD 时 exit 0；落后一次提交时 exit 1 | M1 | ✅ 已完成（死锁回归 E2E 含**反面断言**：`git add` 后 `verify` exit 0，同一时刻 `status --worktree` 必须报漂移） |
| 10 | `dirsrc` | `dir` backend：遍历工作区、内容 sha256、`Identify` = 覆盖集合清单哈希、`Changed`/`CoveredBy` 按基线**前缀**比对 | M1.5 | ✅ 已完成（契约对 dir 13 PASS + 1 SKIP，94.0%；`cp -R` 副本上身份相同 = I7′） |
| 11 | `idx build`（骨架写入） | 全量重建：标记 + `## <path> <12hex>` 骨架条目；原子替换；I5 写前复核身份 | M1.5 | ✅ 已完成（无 VCS 目录 6,804 条目一次建成；重跑字节相同；`--rev` 显式按 G2 拒绝） |
| 12 | dir 的 L1 走缓存遍历 | dir 没有提交可 diff → L1 = 摘要全量比对，必须复用自建 stat 缓存 | M1.5 | ✅ 已完成（冷 234.9ms / 热 65.6ms；缓存写坏后结论不变） |
| 13 | dir 全链路 E2E | 无 VCS 目录上 build→status→read；新增→MISSING、删除→ORPHAN；`cp -R` 后仍 CLEAN；写状态不引起自漂移 | M1.5 | ✅ 已完成（9 条 E2E，含真符号链接探针） |
| 14 | `entry`：显示宽度 + 模型输出解析 | `F`/`S` 两段式解析；显示宽度（CJK=2） | M2 | ✅ 已完成（100% 覆盖，198 个叶用例） |
| 15 | `entry`：**三条机械闸门** | G1 锚点存在 / G2 锚点特异（含主类型名） / G3 禁枚举 | M2 | ✅ 已完成（21 处手工变异全部被杀死） |
| 16 | `entry`：升级流水线 | G3 三步升级、`F` 长度两步、`S` 条数/长度、`F!`/`S?`、`Retained` 优先占位 + 去重 | M2 | ✅ 已完成（含"同文本不同锚点不误杀"与幂等性两条回归） |
| 17 | `extract`：`A` 契约提取 | 13 种语言的导出声明与签名（正则起步） | M2 | ✅ 已完成（5 份真实形态样料，95.9%） |
| 18 | `extract`：`R` 关系 + C0–C4 分类 | 导入集合；五分类；**判不准保守降级 C4**（三条触发条件） | M2 | ✅ 已完成（`Classify` 的 C0 判定由调用方先 `Normalize`，见 §5.1 的说明） |
| 19 | `modelfile`：模型客户端 | OpenAI 兼容、§5.2 写死参数、超时与退避重试 | M2 | ✅ 已完成（96.4%；请求体**逐字节**断言） |
| 20 | `modelfile`：内容寻址缓存 + prompt v1 | 键含 `attempt`；命中**零请求**；prompt 基准段逐字节取自已实测文本 | M2 | ✅ 已完成（每次 `go test` 都从 `bench_cloud.py` 重读比对） |
| 21 | `indexfile`：条目正文序列化 | `F`/`F!`/`R`/`A`/`S`/`S?` 六种行首；与 §4 代码块逐字节一致 | M2 | ✅ 已完成（99.6%） |
| 22 | `indexfile`：`rejected.tsv` / `retired.tsv` | 转义规则（一条记录恒占一行四列）；纯追加 | M2 | ✅ 已完成（G9 的待裁决队列落在这里，D27） |
| 23 | `tomlx` + `localcfg` | 两个配置共用一份最小 TOML 扫描器；本机配置解析 | M2 | ✅ 已完成（tomlx 95.7% / localcfg 98.8%；当次 `cov` 指纹 `34f7682fd3bc` 未变；2026-10-15 因 G3 的根锚定改为 **`bb49fb7394d2`**） |
| 24 | `idx sync` 增量路径 | 变化集 + 五分类动作 + 反向引用级联 + I5 原子写 + `--all`/`--rev` | M2 | ✅ 已完成（E2E 11 条 + 端到端演练 ⑦ 步） |
| 25 | `idx status --why` 状态明细 | rejected 分类计数 / retired / `F!` / `S?` / 整文件失败警告 | M2 | ✅ 已完成（4 条测试，逐行断言） |
| 26 | `idx init`（G5 + G7 归属） | 写 `.idx.toml`；`--hook`/`--hook=off`；**拒绝覆盖用户钩子**；dir/svn 下 exit 2 | M2.5 | ✅ 已完成（11 条测试；钩子路径用 `git rev-parse --git-path`，worktree 下也正确） |
| 27 | `idx repos`（G4） | 每仓库一行四列；六种状态；**判定链 3 条子进程、绝不跑工作区谓词** | M2.5 | ✅ 已完成（8 条测试 + PATH 垫片观测的子进程清单） |
| 28 | `idx cache gc\|stat`（G3） | 管内容寻址缓存；只删"永不命中"的；`stat.tsv` 只报不删 | M2.5 | ✅ 已完成（6 条测试；`stat` 不创建目录） |
| 29 | `idx status --json`（G1） | 信封 + 15 个 data 字段 + J1–J7；**失败路径也出 JSON** | M2.5 | ✅ 已完成（17 条测试，含 4 条逐字节黄金样例） |
| 30 | `idx verify --deep`（G10） | 只机械断言 I1/I2/I3；六条运行间性质**恒报 UNVERIFIABLE** | M2.5 | ✅ 已完成（`internal/invariant` 100%，38 条用例；三条变异验证） |
| 31 | `svnsrc`（M3） | `Source` 的第三个实现 + 同一套契约 + `svn status -q` 性能实测（PRD T6） | M3 | ✅ 已完成（契约 11 PASS + 1 SKIP；88.9%；性能结论见 [M3-svn.md](docs/plan/M3-svn.md)） |
| 32 | `svn` 的 CLI 接线 | L1 是**快照**语义（pristine）、L2 才看工作区；`--rev` 显式拒绝 | M3 | ✅ 已完成（2 条 E2E：全链路 + 覆盖集合只含受控文件；**接线错在契约外**，所以我另写了两条 E2E） |
| 33 | `internal/mcpserver`（M4） | MCP 只读三工具，薄包装 `cmd.Main`；**不可能拿到没有新鲜度头的条目** | M4 | ✅ 已完成（96.6%，35 条测试；5 次变异 + 真二进制冒烟） |
| 34 | **R9 补口：钩子写绝对路径 + 工具缺失放行** | 钩子内写 `os.Executable()` 的绝对路径（含 shell 引号）；二进制缺失/不可执行 → 警告 + exit 0 | 补丁 | ✅ 已完成（4 条用例：真跑钩子于剥离 PATH 的环境、缺失/不可执行两条分支、引号表；另修 `M2.5-端到端演练.py` 的钩子断言） |
| 35 | **`idx status` 裁决行** | 第 1 行给裁决（`CLEAN`/`STALE`），词汇与 `idx read` 头行一致；L2 的措辞不声称"未覆盖" | 补丁 | ✅ 已完成（接口冻结 §8 修订 R-1；E2E 逐字节 7 行、恒真断言修正、L1/L2 口径分离各一条） |
| 36 | **状态输出拆族 + 排除可见（M5）** | `GATE`/`FAILED` 拆行、原因名列真名、`EXCLUDED` 补 `后缀非白名单` 与 `submodule` | 补丁 | ✅ 已完成（接口冻结 §8 修订 R-2；真机 RepoA 上验证：`├ S3:长度 360 ├ G2 110 └ G1 9` / `├ 后缀非白名单 163 个 └ submodule 2 个`） |
| 37 | **模型消耗账（M5 的 P1/P7）** | 计数与 token 下沉到 `modelfile.Generator`（每次真实请求的唯一出口）；`FAILED`/`GATE` 拆行见 36 | 补丁 | ✅ 已完成（判据：一次重写报 2 次调用 + 全命中报 0 调用/6 命中；`Calls` 在发请求前自增，失败也计数） |
| 38 | **首次失败可操作（M5 的 P5）** | 原始报文片段 + 区分配置类错误 + 去掉对配置错误有误导的"可重跑续做" | 补丁 | ✅ 已完成（真实 HTTP 401 上验证） |
| 39 | **`S` 判据 60 / 闸门 100（M5 的 P2）** | 长度不再触发重写：预算只留给 F 的格式失败 | 补丁 | ✅ 已完成（72 宽保留且零重写 / 127 宽丢弃且零重写） |
| 40 | **`A` 体积预算（M5 的 P4）** | `extract.Contract` 内建 600 rune 预算，按声明边界截断 + 标注剩余 | 补丁 | ✅ 已完成（RepoA 实测 `A` -25%、全量 57.3K → 44.6K token） |

> **切片 34/35 是 2026-10-15 的补丁**，它们不属于任何里程碑——是回归复核发现的两处
> "需求写了但实现没落地"：R9 的钩子路径与放行（[PRD R9](PRD.md) 原文早就写明，
> 而实现是裸 `idx`，测试还把错误行为逐字节钉死），以及 `idx status` 文本模式**没有裁决**
> （第 1 行是行标签 `STALE`，干净的索引在文本里也写着 STALE，而 `--json` 的
> `status` 字段写着 CLEAN——两个通道对同一件事给出相反的词）。
> 两条的共同点：**缺陷都被一条恒真的断言挡住了**（"钩子含 `exec idx verify`"、
> "status 第一行以 STALE 开头"），这正是 TESTING §1 说的"测试写成了实现的样子"。

### 5.1 里程碑划分（M1 只做 git）

⚠️ 早先的 M1 判据里混进了 `dir` backend，而 `dir` 的 `src_id` 是**清单 sha256**——
**没有 `build` 就产不出一个可校验的 INDEX.md 夹具**，那条判据在 M1 内不可达。
而且 `build`/`sync` 写作"生成层"，被排在 M2。**两者矛盾，已拆开：**

| 里程碑 | 内容 | 完成判据 |
|---|---|---|
| **M1** | git backend + `indexfile` + `drift` + `statcache` + `status`/`verify`/`read` | ① `go test ./...` 全绿，纯函数包 ≥90%<br>② 真实 **git** 仓库上三个命令可用<br>③ 契约测试通过（**只对 git**）<br>④ 完整 `status` ≤150ms（6,616 文件基准） |
| **M1.5** | **`idx build` 的最小写入路径 + `dir` backend** | ① **无 VCS 目录**上 `build`→`status`→`read` 全链路可用<br>② 契约测试对 **git 与 dir 都通过**<br>③ `cp -r` 到别处后身份仍匹配（I7′）<br>④ dir 热 ≤300ms / 冷 ≤500ms |
| **M2** | `entry`（三条闸门）+ `extract`（`A`/`R` + C0–C4）+ `modelfile` + `sync` | ① `go test ./...` 全绿，`entry` ≥90%<br>② 真实 git 仓库上 `build`→`sync`→`status`→`read`→`verify` 全链路，条目含 `F`/`R`/`A`/`S`<br>③ 三条闸门逐条有实测反例，丢弃明细进 `rejected.tsv` 且**标记照写**<br>④ 固定预算重写：`F` 的显示宽度**不增长**<br>⑤ I5′：整文件失败 → `INDEX.md` 一个字节都不变 |
| **M2.5** | 命令面收口：`init`（G5/G7）、`repos`（G4）、`cache gc\|stat`（G3）、`status --json`（G1）、`verify --deep`（G10） | 见各切片任务；`--json` 的 schema 冻结在 [M2 §8](docs/plan/M2-接口冻结.md) |
| **M3** | `svn` backend | `svn status -q` 的性能实测后定门槛 |

> **M1 状态：已完成（2026-10-13）**，四条判据逐条有新鲜证据：
>
> | 判据 | 证据 |
> |---|---|
> | ① 全绿 + 纯函数包 ≥90% | `drift` **100%**、`indexfile` **99.0%**、`coverage` **96.1%**、`statcache` **92.6%**、`gitrepo` 88.7%（集成为主，按 §3 不追行数）；`gofmt -l` 空、`go vet ./...` 干净 |
> | ② 真实仓库上三命令可用 | 进程内 E2E 22 条 + 二进制级 shell 演练（干净／改动／`git add`／提交后／无 INDEX.md／非 git 目录／用法错误各分支的 stdout 与 exit code 逐条核对） |
> | ③ 契约测试（只对 git） | `sourcetest` 对 git backend 全绿，切片 4 的集成场景（`file://` 克隆、`gc --prune=now`、子目录调用、worktree、`--depth=1`）全绿 |
> | ④ 完整 `status` ≤150ms | **M1 期（2026-10-13）**：6,804 文件 `file://` clone 态仓库中位数 **96.7ms**（7 样本 94.3–118.1ms）。同仓 `--worktree`（L2）：冷 302.3ms / 热 146.7ms。**当前值见 [METRICS §1](docs/METRICS.md)（2026-10-15：101.7ms）**——两天的数不同是机器状态差异，不是回归 |
>
> 复现：`go test ./...` 与 `IDX_PERF=1 go test ./internal/cmd/ -run TestStatusPerformance -v`
> （性能夹具按 §5 的夹具纪律：真实形态目录树 + `file://` 克隆 + 逐条打印子进程清单）。
>
> **M1.5 状态：已完成（2026-10-13）**，四条判据逐条有新鲜证据：
>
> | 判据 | 证据 |
> |---|---|
> | ① **无 VCS 目录**上 `build`→`status`→`read` 全链路可用 | E2E 9 条（`TestDirBuildStatusReadLoop` 等：build 写骨架条目 → status CLEAN → read 条目原样；含新增→MISSING、删除→ORPHAN、改文件→STALE）。性能夹具上 `build` 一次写出 **6,804 个条目**（src_id 是 64 位清单 sha256） |
> | ② 契约测试对 **git 与 dir 都通过** | `sourcetest` 同一套契约（14 条）：git 全绿；dir **13 PASS + 1 SKIP**——gitlink 那条在 `AddGitlink == nil` 时按 Factory 契约跳过（不是"没跑"，dir 本就没有 submodule 概念）；dirsrc 覆盖率 **94.0%**。开发中修掉套件自身一处缺陷：`contractFilesRev` 的 dir 分支原先拿"改动前"的集合比"改动后"，测的是"状态变没变"而非"rev 被忽略"，与 `contractFiles` 互相矛盾——已改为两次取值都在改动之后 |
> | ③ `cp -R` 后身份仍匹配（I7′） | 契约里一次 + E2E 一次（`TestDirCopyKeepsIdentity`，夹具**放了真符号链接**当探针）。⚠️ 必须 `cp -R`：实测 macOS 27.0.1 的 BSD `cp -r` **跟随**符号链接，副本里 `link.go` 变成普通文件（`islink=False`、`lstat_size=3`）→ `Identify` 必变，那条断言会变成"复制命令丢了链接语义"的假红 |
> | ④ dir **热 ≤300ms / 冷 ≤500ms** | 6,804 文件真实形态**无 VCS** 目录：冷 **234.9ms**（无 stat 缓存，全量 sha256）/ 热 **65.6ms**（5 样本 62.9–66.4ms）。复跑：`IDX_PERF=1 go test ./internal/cmd/ -run TestDirStatus` |
>
> **M1.5 有意不做**：内容层（二进制 / 非 UTF-8 与 `<!-- idx-excluded -->` 块）——§9.1.2 的分工表把它归给 `idx sync`（M2）；
> **M2 起改走闸门记录**（`BINARY` / `NONUTF8` 进 `rejected.tsv`，经 `status --why` 可见），
> **那个块本身至今没有实现**——见 [ARCHITECTURE §9.1.2](ARCHITECTURE.md) 与 [PRD T12](PRD.md)；
> `idx init`（G5）与 `idx cache gc|stat`（G3）不在判据里，规格也仍未定义；
> `build --rev` 的语义是 **G2**（M2）——M1.5 显式拒绝该 flag 而不是静默忽略。


> **M2 状态：已完成（2026-10-13）**，五条判据逐条有新鲜证据：
>
> | 判据 | 证据 |
> |---|---|
> | ① 全绿 + `entry` ≥90% | `entry` **100%**、`extract` 95.9%、`modelfile` 96.4%、`indexfile` 99.6%、`tomlx` 95.7%、`localcfg` 98.8%、`drift` 100%、`coverage` 98.5%、`dirsrc` 94.0%、`statcache` 92.6%、`gitrepo` 88.6%；`gofmt -l` 空、`go vet ./...` 干净 |
> | ② 真实仓库上全链路 | **端到端演练**（真二进制 + 真 git 仓库 + 对抗性假模型服务，脚本见下）：`build` 2 次调用 → 条目含 `F`/`R`/`A`/`S`（`R` 解析出跨包导入 `pkg/b.go`）；`status` 漂移 0；`verify` exit 0；`read` 首行 `CLEAN`；改一个文件 → `sync` 只对那一个文件调模型 |
> | ③ 三条闸门有实测反例 | 演练里模型故意给了一条锚点不存在的 `S` → 被 G1 丢弃、`rejected.tsv` 记下、**标记照写**（`status` 仍 CLEAN）；`entry` 另有 21 处手工变异全部被测试杀死 |
> | ④ 固定预算重写 | 演练里的假模型**对抗性地每轮追加**（KEEP/REPLACE 时代的失败模式）：重写请求确实带着旧 `F` 与"整体重写、不要追加"的指令，而写进索引的 `F` 被兜到 **显示宽度 40**（`F!` 截断）。判定式当年是 4.38× 膨胀 |
> | ⑤ I5′ | 进程内 E2E（`TestSync_整文件失败时一个字节都不写`）：模型返回没有 `F` 的输出 → exit 3，`INDEX.md` 保持原样；`rejected.tsv` 的 **F 类记录仍然落盘**（否则用户看不见"上次为什么没成功"） |
>
> **演练的七步**（`python3 docs/plan/M2-端到端演练.py`，可由任一人复跑）：
> `① build 写完整条目（含 G1 丢弃）→ ② status/verify/read → ③ 改一个文件后 sync 只处理它 → ④ 无变化再 sync：0 次调用、逐字节相同 → ⑤ sync --all：全命中缓存、0 次新调用 → ⑥ F 的显示宽度有界 → ⑦ OVERDUE 下 sync 拒绝、sync --all 通过`。
>
> **演练跑出的两条真实发现**（进程内 E2E 看不见，因为要"被 exec 起来"才会现形）：
> `F!` 在内容不变时会粘住（缓存键不含旧 `F`），以及 `sync --all` 的"整份重建"是指**走完整流水线**而非绕过缓存。
> 两条都有决策记录（M2 冻结文档 **D41/D42**）与一处 §4.2 措辞修正。
>
> **M2 有意不做**：`--json`（G1，M2.5）、`init`/`repos`/`cache`（M2.5）、`verify --deep`（G10，M2.5）、
> `svn` backend（M3）、MCP 服务端（M4）——**这五项在 M2.5/M3/M4 里全部交付**，见下面三块证据。
>
> **M2 的已知限制**（README 的"已知限制"表是同一份，此处不重复）：
> `S?` 只能由旧条目带入（模型产不出带锚点的 `S?`）；`dir` 的反向引用只能加不能减；
> `retries = 0` 不表示"不重试"。


> **M2.5 状态：已完成（2026-10-13）**，五个规格缺口（G1/G3/G4/G5/G10）逐条有证据：
>
> | 缺口 | 证据 |
> |---|---|
> | **G1** `--json` | 信封 + 15 个 `data` 字段 + J1–J7；17 条测试（含 4 条逐字节黄金样例，四种状态各一份）；用独立脚本把冻结文档 §8.2 的 JSON 块解析出来与实际输出**逐字段比对顺序**（15 个字段顺序一致）。实现时发现 §8.1 与 §8.2 自相矛盾（"失败时 `data:null`" vs `status` 枚举里那四种失败状态），裁决为**前置门不过给 `data`、命令级失败给 `null`** |
> | **G3** `cache gc\|stat` | 管内容寻址缓存；`gc` 只删"永远不可能再被命中"的四类（非法键名/JSON 损坏/版本不认识/key 与文件名不符），形状完好的一律保留（键里含内容哈希，工具判不出那份内容是否还会用到）；`stat.tsv` **只报不删**；`stat` **不创建**不存在的目录（6 条测试） |
> | **G4** `repos` | 每仓库一行四列，六种状态；**PATH 垫片观测**的子进程清单：判定链恰好 3 条（探活 + `ls-tree` + 覆盖谓词），**工作区谓词一条都没有**（硬断言已绿）。⚠️ 原规格写"每仓库最多 3 条"，实测 6 条（多出的是打开仓库 2 条 + 慢支 1 条）——已按"判定链 ≤3"修正文档 |
> | **G5** `init --hook` | dir/svn 下 **exit 2** 并说明"没有『提交』这个动作可挂载"，且 `.idx.toml` **仍然写入**（接入的第一半不回滚）；已存在**非 idx 装**的同名钩子时**拒绝覆盖**（用户的钩子可能跑着一整套 lint）；**实测修正**：钩子路径必须用 `git rev-parse --git-path hooks/pre-commit`——`--absolute-git-dir` + `/hooks` 在 worktree 下是"装了但永远不会跑" |
> | **G10** `verify --deep` | `internal/invariant` **100%**；十行输出（I1/I2/I3 + 六条运行间性质 + 汇总）；**六条恒报 UNVERIFIABLE、不谎报通过**；exit 只看 I1/I2/I3（照字面"任一 UNVERIFIABLE → 2"会让**任何**仓库都 exit 2，"干净 exit 0"不可达——这条矛盾已被实现与文档同时修掉）；三条变异验证（I3 报 PASS → 红；I8 报 PASS → 红；`checkI1` 改回 `snapshotCoverage` → dir 只读用例红） |
>
> **M2.5 的执行链证据**（进程内测试够不着的那两件）：`python3 docs/plan/M2.5-端到端演练.py`
> 用**真二进制**跑通了：① `init` 幂等；② 装了 `--hook` 之后**第一个提交放行**（HEAD 仍等于 `src_id`，
> 门禁无死锁 I8）；③ 再改一次后**钩子真的阻断了提交**（被拦的提交没进入历史），
> `idx build` 之后同一个提交放行——**门禁的出路是重建索引，不是 `--no-verify`**；
> ④ `--hook` 幂等、`--hook=off` 只删 idx 装的那个；⑤ `idx-mcp` 在真 stdio 上
> 3 条响应（通知无响应）、工具名单正确、`idx_read` 首行是新鲜度头（且此刻因工作区有未提交改动
> 而报 `STALE`——**新鲜度头不是橡皮图章**）。
>
> **M3 状态：已完成（2026-10-13）**。契约 11 PASS + 1 SKIP（gitlink，svn 无 submodule 概念）；
> `svnsrc` 覆盖率 88.9%（backend 按 §3 的"集成测试覆盖主路径、不追行数"口径，与 `gitrepo` 同档）；
> **D6 的性能结论**：ADR-0003 担心的"`svn status` 可能比 git 慢一个量级"**未被实测支持**——
> 6,602 文件上 `svn status -q` 是 **34.9ms**，比 git 的 L2（122ms 热）还快；svn 真正的成本大头是
> "摘要必须读内容"（`Files` 200.8ms / `Changed` 241.7ms），与 `dir` 的成本结构同源。
> 换言之：**svn 不是"更慢的 git"，而是"有提交身份的 dir"**。门槛与全部数字见 [M3-svn.md](docs/plan/M3-svn.md)。
>
> 落地时改了**五处规格**（都有实测依据，见 §3.0 的 S1–S3 与 [M3-svn.md](docs/plan/M3-svn.md) 的 P1–P6）：
> `Identify` 必须用 `svnversion`（`svn info --show-item revision` 给的是**根节点**修订，
> 连续提交后仍是 `0`，会让覆盖谓词恒真）；`CoveredBy` 必须两段式（只比修订会让改一个 PNG 就阻断提交）；
> 路径必须走 `--xml`；必须强制 `LC_ALL=C.UTF-8`（否则含中文路径的工作副本在 CI 上打不开）；
> `status -q` 会隐藏未版本控制文件，必须 `status -v --xml --no-ignore`。
>
> **M4 状态：已完成（2026-10-13）**。三个只读工具（`idx_read`/`idx_status`/`idx_verify`），
> 薄包装 `cmd.Main`（**唯一**的 idx 依赖）——所以"复制一份 read 逻辑"这件事在结构上被排除，
> 而有一条测试专门证伪它（独立跑一次 `cmd.Main`，断言工具文本 == CLI 输出原文）。
> 覆盖 96.6%（35 条测试）；5 次变异（通知回响应 / 响应去 id / exit 1 当错误 / 不 flush / 给 stdout 加前缀）
> 分别杀死 3/8/4/4/8 条用例；另有真二进制的 stdio 冒烟（`initialize`/`initialized`/`ping`/`tools/call`）。
> 协议口径与三条实现时的让步见 [M4-MCP.md](docs/plan/M4-MCP.md)。

> **一处实现顺序的说明（`extract` 的 `Classify`）**：`Classify` **不返回 C0**——
> C0 的判据是"去注释归一化后相同"，而那属于 `Normalize`。调用方必须按
> **状态位 → C4；`Normalize` 相等 → C0；其余 → `Classify`** 的顺序求值（`internal/cmd/planFor`）。
> 顺序写反的表现是"只改注释的文件被当成改实现体"，每次 sync 都白花一次模型调用。

> **M1 有意留下的口子**（都在 ARCHITECTURE §10.5 有编号，不假装已解决）：
> `--json`（G1 schema 未定义 → 显式 exit 2 拒绝，不静默忽略）、
> `lock`（G7 归属未定义；只读命令 → 不拿锁，`stat.tsv` 用 tmp+rename 原子写）。

> **`idx build` 从 M2 提前到 M1.5**：它是 `dir` backend 的前置条件，
> 而且是"写 INDEX.md"的最小路径——没有它，M1.5 的判据全部不可达。

> 切片 4 原为 `WorktreeTree`（临时 index + `write-tree`）。**已删除**：
> 那条路产生的 tree oid 不被任何 commit 引用，克隆后消失，`idx status` 直接 `fatal: bad object`。
> 现在只剩"读一个可达提交的 diff"，实现更短，且不再有可达性假设。
>
> 切片 6（`CoveredBy`）是**独立切片**，不是切片 4 的一部分：它是提交↔提交比对，
> 与切片 4 的工作区比对是**两个谓词**。合并它们正是死锁的来源。

**切片 5 的场景必须有**（前四条有实测对照，见 [ARCHITECTURE §3](ARCHITECTURE.md)）：

1. 工作树干净 → CLEAN
2. 改了一个文件 → 精确报出
3. **改了又改回（净变化为零）→ CLEAN，不误报** ← 这条区分"内容比对"与"提交列表比对"
4. 未提交的工作区改动 → 能检出
5. **未跟踪的新文件 → 报 MISSING，不报 STALE**（见 [ARCHITECTURE §3.5](ARCHITECTURE.md)：
   未跟踪文件不属于任何提交，sync 永远覆盖不到它，算作漂移就是永久 STALE）
6. **`verifiable=false`（`src_id` 不在本地/不可重算）→ UNVERIFIABLE**，不是崩溃也不是 CLEAN。
   触发方式有两种，**都要测**：`git clone --depth=1`，以及
   **`git commit --amend` 改写 `src_id` 指向的提交后 `git gc --prune=now`**——
   后者是日常操作，前者是少数情况
7. **覆盖集合外的文件被改动 → 仍报 CLEAN**（R10 的验收）
8. **从子目录调用 → 结果与从仓库根调用完全一致**（`.git` 路径与 pathspec 都必须锚定仓库根）
9. 空仓库（unborn HEAD）→ 明确报错，不 panic

**切片 9 的死锁回归（必须有，这是本轮审查最重要的防线）**：

```
给定 src_id == HEAD，改一个文件并 git add
  切片 9 的断言：CoveredBy == true  → verify exit 0
  反面断言（必须写成测试，否则会被人"改回去"）：
    工作区谓词此刻非空 —— 若把它接到 verify 上，verify 就永远 exit 1
```

> 死锁的形态是"**任何序列都出不去**"，所以它不会被普通的单元测试发现——
> 需要一条端到端断言："从干净状态出发，`改代码 → 提交` 这条最普通的路径能走通"。

**切片 4 必须有的集成测试**（这些是 C1 缺陷的回归防线）：

| 场景 | 断言 |
|---|---|
| `git clone --local` | 通过——**但这一条不能单独作为证据**，它硬链不可达对象 |
| **`git clone file://…`** | 通过。**这是唯一能证伪"存了不可达 oid"的用例** |
| 源仓库 `git gc --prune=now` 后 | 通过 |
| `git clone --depth=1` | `verifiable=false`，走降级路径 |
| `git worktree add` 出来的工作树 | `status` 可用；`lock` 落在 `--git-dir` |
| **在子目录（如 `src/`）下调用** | 与在仓库根调用结果一致（`:/` vs `.` 的回归） |
| **全新 `git clone file://…` 后计时**（不是 `init`+copy） | 工作区谓词慢 3.6–13.2×（racy git）。**性能断言必须用 clone 态仓库**——用 `init`+copy 搭的仓库测会**完全掩盖**这个问题 |
| 真实形态目录树（多级子目录、混合文件） | `ls-files --others` 的成本随目录形态走，**只测合成平面仓库会低估**（同 1.7 万文件，真实形态慢 70%） |

> **性能断言的夹具纪律**（本轮踩过的坑）：测 `status` 耗时**必须**用
> (a) 真实形态的目录树，不能是合成平面小文件；
> (b) **`git clone` 出来的仓库**，不能是 `git init`+复制；
> (c) 用 `real_scan.py status` 的**同一组子进程**，且逐条打印子进程清单。
> 三条缺一条，数字就不可信——本轮三次性能结论都是这样被推翻的。

**切片 6 起需要 E2E 夹具**：在临时仓库里放一个带标记的 `INDEX.md`，跑 CLI，断言 stdout 与 exit code。

## 6. 必须覆盖的边界情况

不是"想到了就测"，而是**每一条都对应一个已知会出问题的位置**：

| 位置 | 边界 | 依据 |
|---|---|---|
| `ParseMarker` | 无标记 / 标记损坏 / `src_id` 缺失 / `v` 不是 2 / 缩进 / 行内有前缀 | 切片 1 已覆盖；**`src_id` 缺失必须是 error，不能静默返回空标记**（否则下游 `git diff ""` 报 fatal） |
| `drift` | 净变化为零 / 未提交改动 / `file://` 克隆 / `gc --prune=now` 后 / 浅克隆 / 非 ASCII 路径 / 空仓库（无 HEAD） / 未跟踪文件 / 覆盖集合外改动 | 实测四场景 + §5 的回归防线 |
| `entry` 闸门 | 锚点不存在 / 出现 4 次 / 是文件主类型名 / 带语法后缀 / 顿号 ≥2 / **全英文（无 CJK）** / `S: NONE` | 云端实测 2/16 与 9/16 |
| `覆盖集合` | 二进制 / 超 256KB / 非 UTF-8 / 后缀不在白名单 / `.gitignore` 命中 | R10 验收；二进制实测会让文本解码中断 |
| `sync` 写入 | 写入前 HEAD 移动 → 必须丢弃重算（I5）；闸门丢弃单条 `S` **不得**阻止写标记 | 并发保护 + 实测丢弃率 |
| `git-dir` 解析 | `git worktree` / submodule：`.git` 是**文件**，`mkdir -p .git/idx` 会失败 | 实测 `mkdir: .git: Not a directory` |
| CLI | 非 git 目录 / 无权限 / 不存在的仓库路径 / unborn HEAD | PRD §8 的错误与降级语义表 |

## 7. 测不了的部分（必须承认）

PRD §7 的第 1 条判据——**"agent 看完索引后改代码，是否还要回头读源码"**——无法自动化测试。
它是语义判断，只能靠抽样人工评估。量化方法：

| 方法 | 说明 |
|---|---|
| **`S` 事实性抽查** | 读代码判断每条 `S` 是否成立。调研阶段做过一次：20 条中 15 条其实是注释摘要（[07 §12](docs/research/07-M0基准测试结果.md)） |
| **回归基准集** | 固定一批文件 + 固定 prompt，改动 prompt 或换模型后重跑，比对闸门通过率与人工评分。⚠️ **M2 的 prompt v1 = 实测过的基准段 + 四段本次新写的追加段**（固定预算重写 / 不要重复 / 失败反馈 / 显示宽度），所以 §6 的 G1 2/16、G2 9/16、G3 顿号 0.0 vs 2.8 **只对基准段成立**，v1 整体尚未实测 |
| **`F!` 的粘性** | 内容不变时缓存会冻结产物，`build`/`sync --all` 都不会重新生成 `F`（决策 D41）。所以"重写能不能把 `F!` 治好"这个问题，必须在**内容变化**的前提下测，否则测的是缓存 |
| **回放测试** | 按时间正序回放真实提交，断言 `F` 长度有界（固定预算重写的核心验证，实测 0.75×/0.88×） |

这三项不属于 `go test`，进 `testdata/` 与人工流程，**但每次改 prompt 或换模型都必须跑**。

## 8. 不测什么

| 不测 | 原因 |
|---|---|
| 模型输出的具体文本 | 不确定（云端 `temperature=0` 实测 5 次 4 个版本）。测**结构性属性**：格式合规、闸门通过率、长度上界 |
| git 自身的行为 | 那是 git 的测试。我们只测"我们是否正确使用了 git" |
| 第三方库 | 同上 |
| 覆盖率数字本身 | 见 §3 |
