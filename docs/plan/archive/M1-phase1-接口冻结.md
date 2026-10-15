# M1 第一阶段（M1 剩余切片）实施计划与接口冻结

> 本文件是**并行开发的前提**：签名先冻结，四个包各自 TDD，CLI 按冻结的签名装配。
> 权威规格仍是 [ARCHITECTURE](../../../ARCHITECTURE.md) / [TESTING](../../../TESTING.md) / [PRD](../../../PRD.md)；
> 本文件只回答"本轮做哪几片、边界在哪、签名是什么"，冲突时以权威文档为准并回报 Lead。
> **单写者：Lead。** 队友不得修改本文件，发现冲突口头回报。

---

## 1. 本轮范围

对应 TESTING §5 切片表的**剩余项**（M1 = 确定性层 + 三个只读子命令）：

| 切片 | 交付 | 包 | 负责人 |
|---|---|---|---|
| 3 + 6c | `ParseEntries` / `FormatEntries` / 每条目摘要解析 | `internal/indexfile` | indexfile-dev |
| 5 | `drift.Classify`（§9.2 集合运算）+ 前置门 `Precheck` | `internal/drift` | drift-dev |
| 7/8/9 的规则层 | 覆盖规则 + `.idx.toml` + `cov` 指纹 + 排除分类 | `internal/coverage` | coverage-dev |
| 6 余 | `ChangedBetween`（提交↔提交）、`HasCommit` 探活、状态目录 | `internal/source/gitrepo` | source-dev |
| 6b | `statcache`（只用于证伪 + racy 规则） | `internal/statcache` | source-dev |
| 7/8/9 | `idx status` / `idx read` / `idx verify` + 装配 + E2E | `internal/cmd`、`cmd/idx` | Lead |

**本轮不做**（下一阶段，写进交付说明，不许偷偷实现）：

- `dir` / `svn` backend（M1.5 / M3）、`idx build` / `idx sync`（M1.5 / M2）
- `entry`（三条闸门）、`modelfile`（M2）——`GATE` 计数在 M1 恒为 0
- 钩子 / `idx init` / `idx repos` / `idx cache`
- **`--json`**：G1 的 schema 未定义 → M1 不实现；出现该 flag 报用法错误 **exit 2**（不静默忽略）
- **`lock`**：G7 的归属未定义。M1 全是只读命令 → **不拿锁**；`stat.tsv` 写用 tmp+rename 原子替换

---

## 2. 决策记录（规格灰区，本轮必须先定）

| # | 决策 | 理由 |
|---|---|---|
| D1 | `drift` 只做**集合运算**；`EXCLUDED` / `GATE` 计数由 CLI 组装 | 否则 `drift` 要 import `coverage`，四个并行写者出现编译依赖；§9.2 的六种状态里这两种本来就是"别的层算出来的数" |
| D2 | `status` **exit 1 当且仅当 `STALE` 非空** | `MISSING`（未跟踪新文件）/ `ORPHAN` / `EXCLUDED` 是**正常状态**，不是错误（§9.2）。未跟踪文件造成的 `MISSING` 会永久存在，映射成 exit 1 就是永久红 |
| D3 | `OVERDUE` / `UNVERIFIABLE` 走 **stdout 一行**（§1.1 头行模板）＋ exit 2；`标记损坏` / `backend 不符` / `未建立索引` / `覆盖集合为空` 走 **stderr**＋ stdout 为空 | §1.1 的"无法判定"表只列了后四种；前两种在 §1.1 的 STATUS 表里给了头行模板，必须打到 stdout 才能被 E2E 断言 `^(CLEAN\|STALE\|UNVERIFIABLE\|OVERDUE)` |
| D4 | `status` 的 `未建立索引` = **exit 3**（`verify` 放行 exit 0，`read` exit 2） | PRD §8 逐命令定义了三种不同行为，不能统一成一个码 |
| D5 | 排除原因**互斥**，优先级：`路径排除` > `压缩产物` > `后缀非白名单` > `超过体积上限` | §9.1.2 的三桶计数必须互不重叠，否则"排除 27 个"对不上三个分项之和 |
| D6 | `.idx.toml` 用**手写 TOML 子集**解析，不引第三方依赖；未知键 / 未知语法**报错 exit 2 并指出行号** | 只需要 `key = "v"` / `[section]` / 字符串数组 / 注释四种形态；静默忽略未知键正是 §2.2 点名的困惑来源。解析器失控时再引依赖 |
| D7 | `status --worktree`（L2）**不调 `git diff`**，走 `statcache` 自己比摘要 | §3.2：自建缓存存在的理由就是绕开 racy git 的重哈希（447ms → 324ms） |
| D8 | L1 的 `Digests` 取 `Files(HEAD)` 的 blob sha1 前 12 位；`Changed` 取 `ChangedBetween(src_id, HEAD)` | 摘要比对能免费发现"人工改坏条目摘要"（§3.3），commit diff 提供覆盖谓词的判据，两者都用 |
| D9 | 只读命令**不写** `<状态目录>` 以外的任何东西；`stat.tsv` 允许写（它是缓存） | I9 只约束仓库内部（`.git/index` 等）；缓存写在 `<git-dir>/idx/`，丢了只变慢 |

---

## 3. 冻结接口

命名与签名按此实现；**任何改动都要先回报 Lead**（改了会让 CLI 编不过）。

### 3.1 `internal/indexfile`（indexfile-dev）

```go
// Entry 是 INDEX.md 里的一个条目块。
type Entry struct {
    Path     string // 条目头第一段：相对项目根，可含空格
    Digest   string // 条目头末段的 12 位小写十六进制；缺失或非法时为空
    DigestOK bool   // Digest 是否合法（供 status --why 的 DIGEST_MISSING 计数）
    Raw      string // 条目块原样字节：含 "## path digest" 头行，不含块尾空行
}

// HeaderPath 返回条目头的原始路径文本（"## " 之后、去掉摘要之前）。
// 供 §4.1.1 的兜底规则使用：解析出的 Path 若不在覆盖集合里，整段视为路径并报 ORPHAN。
func (e Entry) HeaderPath() string

// Doc 是一次解析的完整结果。
type Doc struct {
    Marker    Marker
    HasMarker bool
    Entries   []Entry
}

// ParseDoc 解析整份文档。标记损坏时返回 error（语义与 ParseMarker 一致：不静默当"无标记"）。
func ParseDoc(text []byte) (Doc, error)

// ParseEntries 只取条目。宽容解析：不产生解析错误（畸形头按 §4.1.1 兜底处理）。
func ParseEntries(text []byte) ([]Entry, error)

// FormatEntries 序列化条目区：块间一个空行，末尾一个换行。
func FormatEntries(entries []Entry) string

// Find 按路径取条目（read 用）。
func (d Doc) Find(path string) (Entry, bool)

// Baselines 把条目整理成「路径 → 记录摘要」。摘要缺失/非法时值为 ""。
func (d Doc) Baselines() map[string]string
```

**往返契约**：`ParseEntries(FormatEntries(es))` 与 `es` 逐字段相等；`FormatEntries(ParseEntries(x))` 对条目区逐字节稳定。

### 3.2 `internal/drift`（drift-dev）

```go
package drift

type Status string

const (
    Clean        Status = "CLEAN"
    Stale        Status = "STALE"
    Unverifiable Status = "UNVERIFIABLE"
    Overdue      Status = "OVERDUE"
)

// Breach 是「标记自洽性」前置门（§9.2）的不过情形。
type Breach int

const (
    BreachNone Breach = iota
    BreachNotIndexed       // INDEX.md 不存在 / 没有标记 → 「未建立索引」
    BreachCorrupt          // 标记损坏 / 版本不认识 → 「标记损坏」
    BreachBackendMismatch  // src_kind 与现场探测不符
    BreachOverdue          // cov 或 model/prompt 不符
    BreachUnverifiable     // src_id 无法在本副本上重算
)

// Verdict 是前置门的输出。文案集中在这里，保证 status 与 read 逐字节一致（§9.2 末）。
type Verdict struct {
    Breach Breach
    Status Status  // BreachNone → Clean；Overdue / Unverifiable 时给出对应 Status
    Line   string  // 打到 stdout 的一行（BreachOverdue / BreachUnverifiable 非空，含 §1.1 的头行模板）
    Stderr string  // 打到 stderr 的一行（其余 breach 非空）
}

type PrecheckInput struct {
    MarkerOK  bool             // INDEX.md 存在且解析出标记
    Marker    indexfile.Marker // MarkerOK 时有效
    MarkerErr error            // 非 nil = 标记损坏（ParseMarker 的错误原样传入）
    Detected  indexfile.Kind   // 现场探测的 backend
    Cov       string           // 当前覆盖规则指纹
    Model     string           // 当前配置的模型（M1 恒为空 → 该维度不参与判定）
    Prompt    string           // 当前配置的 prompt 版本（M1 恒为空）
    Verifiable bool            // src_id 能在本副本上重算
}

func Precheck(in PrecheckInput) Verdict

// Input 是 §9.2 六种状态里属于本包的四种（集合运算）的全部依据——纯数据，零 IO。
type Input struct {
    Indexed       map[string]string // 条目路径 → 记录的基线摘要（"" = 缺失/非法）
    Covered       []string          // 当前覆盖集合（结构层求值后）
    Digests       map[string]string // 路径 → 当前内容摘要前 12 位（L1: HEAD；L2: 工作区）
    Changed       []string          // 相对记录状态的已变路径（L1: 提交↔提交；L2: 追加工作区）
    NewCandidates []string          // Changed 中结构层允许、但不在覆盖集合内的路径（未跟踪新文件）→ MISSING
    Verifiable    bool
}

type Report struct {
    Stale         []string // 索引记录的摘要与当前不符（含基线缺失/非法者）
    Missing       []string // 覆盖集合内、索引无条目
    Orphan        []string // 索引有、覆盖集合无
    DigestMissing []string // 基线缺失/非法的条目路径（它们同时计入 Stale）
    Unverifiable  bool     // = !Input.Verifiable
}

func Classify(in Input) Report

// Drifted 是 status / verify 的 exit 1 判据（D2）。
func (r Report) Drifted() bool
```

`Classify` 的判定规则（**逐条写测试**）：

1. `Stale` = `{p ∈ Indexed ∩ Covered : 基线非法}` ∪ `{p ∈ Indexed ∩ Covered : Digests[p] 存在且 ≠ 基线}`
   ∪ `{p ∈ Indexed ∩ Covered : Digests 无 p 且 p ∈ Changed}`
2. `Missing` = `(Covered − Indexed) ∪ (NewCandidates − Indexed)`
3. `Orphan` = `Indexed − Covered`
4. `DigestMissing` = 基线为 `""` 的 `Indexed ∩ Covered`
5. 全部输出**去重 + 字典序排序**（E2E 才能逐行断言）
6. 「改了又改回」→ `Digests == 基线` → 不在 `Stale`（§3.7 实测要求）
7. 覆盖集合外的变化不影响结论（R10 验收）

前置门文案（**逐字节冻结**，`<>` 是占位符）：

| Breach | 文案 |
|---|---|
| NotIndexed | `未建立索引` |
| Corrupt | `标记损坏` |
| BackendMismatch | `backend 不符：索引为 <索引 kind>，现场探测为 <现场 kind>` |
| Overdue（cov） | `OVERDUE 覆盖规则已变更（标记 <旧 cov>，当前 <新 cov>） \| 运行 idx build 重建索引` |
| Overdue（model） | `OVERDUE 模型已变更（标记 <旧 model>，当前 <新 model>） \| 运行 idx build 重建索引` |
| Unverifiable | `UNVERIFIABLE src_id <src_id> 无法在本副本上重算 \| 运行 idx build 重建索引` |

> `model`/`prompt` **为空即不参与判定**（§4.1：没有可比的旧值）。标记里 `model` 非空而当前配置为空时同样不判定。

### 3.3 `internal/coverage`（coverage-dev）

```go
package coverage

// Rules 是一套生效的覆盖规则。
type Rules struct {
    Backend      indexfile.Kind // "" = 未指定（现场探测）
    MaxFileBytes int64
    Extensions   []string // 生效白名单：小写、不带点
    Exclude      []string // 生效排除规则：内置默认 + 用户追加（§2.2 两种形态）
    Presets      []string
}

func DefaultRules() Rules

// LoadRules 读 <root>/.idx.toml。文件不存在 = 内置默认；存在但非法 = error（exit 2）。
func LoadRules(root string) (Rules, error)

// Fingerprint 是 cov：sha256(规范化规则行，字典序排序去重，每行以 \n 结尾)[:12]（§2.2）。
func (r Rules) Fingerprint() string

// Validate 校验规则形态：排除项只允许「目录（以 / 结尾）」与「基名 glob（不含 /）」两种。
func (r Rules) Validate() error

// Reason 是结构层排除原因（互斥，D5）。
type Reason string

const (
    ReasonPath     Reason = "路径排除"
    ReasonMinified Reason = "压缩产物"
    ReasonExt      Reason = "后缀非白名单"
    ReasonSize     Reason = "超过体积上限"
)

type Exclusion struct {
    Path   string
    Reason Reason
    Rule   string // 命中的那条规则（如 node_modules/、*.min.js）；ReasonSize/ReasonExt 时可为空
}

type Excluded struct {
    OverSize     []Exclusion
    Minified     []Exclusion
    PathExcluded []Exclusion
    WrongExt     int // 只计数：后缀不在白名单是"本来就不该进索引"的噪声（§9.1.2）
}

// Classify 对候选文件求值（结构层，§9.1）。size < 0 表示未知（不参与体积判定）。
func (r Rules) Classify(f source.FileMeta) (covered bool, ex *Exclusion)

// Evaluate 批量求值：返回覆盖集合（排序）与排除分类。
func (r Rules) Evaluate(files []source.FileMeta) (covered []string, excluded Excluded)
```

`Fingerprint` 必须与 ARCHITECTURE §2.2 的规范化行**逐字形**一致（`ext:` / `max:` / `rule:` / `preset:`；
状态目录用逻辑名 `rule:<state-dir>/`，绝不写物理路径）。

### 3.4 `internal/source/gitrepo`（source-dev）

在现有 `Repo` 上**新增**（不动已有导出的行为，`Source` 接口不变）：

```go
// ChangedBetween 返回两个提交之间变化的路径（提交↔提交，**不碰工作区**）。
// 排序、去重。它是 status 的 L1 判据（§9.1.3.1）。
func (r *Repo) ChangedBetween(ctx context.Context, from, to string) ([]string, error)

// HasCommit 用 `cat-file -e <id>^{commit}` 探活：src_id 是否能在本副本上重算（§3.7）。
// 对象缺失 → (false, nil)；其他失败（git 不可用 / ctx 取消）→ error。
func (r *Repo) HasCommit(ctx context.Context, id string) (bool, error)

// StateDir 返回 <git-dir>/idx（§2.1，per-worktree）。不创建目录。
func (r *Repo) StateDir() string
```

`CoveredBy` 保持不变（已有契约测试覆盖）；`ChangedBetween` 可被 `CoveredBy` 复用但**必须保住 9.4ms 快路径**（`diff --quiet` 先行）。

### 3.5 `internal/statcache`（source-dev）

```go
package statcache

// Record 是 stat.tsv 的一行。
type Record struct {
    Path   string
    Digest string // 算法随 kind：git = blob sha1，dir/svn = sha256（§3.2 末）
    Size   int64
    MTime  int64 // 纳秒
}

type Cache struct { /* 未导出 */ }

// Open 读 <path>（不存在 = 空缓存，不算错误）。
func Open(path string, kind indexfile.Kind) (*Cache, error)

func (c *Cache) Lookup(path string) (Record, bool)
func (c *Cache) Put(r Record)
// Save 原子写回（tmp + rename）；不改变结论，只影响速度。
func (c *Cache) Save() error

// Unchanged 是「只用于证伪」的完整判定（§3.2.1）：
// 路径键相同 ∧ size 相同 ∧ mtime 相同 ∧ 缓存摘要 == 基线 ∧ 记录的 mtime 不在 racy 窗口内。
// 任何一项不满足 → false（= 必须重新哈希），**绝不用缓存摘要去证明"未变"**。
func (c *Cache) Unchanged(path string, size, mtime int64, baseline string, now time.Time, granularity time.Duration) bool

// FileSystemMTimeGranularity 探测本机文件系统 mtime 粒度（写临时文件读回求差）。
func FileSystemMTimeGranularity(dir string) (time.Duration, error)

// Hash 按 kind 算内容摘要：git = blob sha1（与 ls-tree 同源），dir/svn = sha256。
func Hash(path string, kind indexfile.Kind) (string, error)
```

**测什么**：缓存被写坏（摘要改全 0）→ 结论仍是正确的 CLEAN，只是变慢；racy 窗口内的记录 → 重新哈希。

---

## 4. 输出格式冻结（CLI，Lead）

### 4.1 `idx read`（§1.1，逐字节）

三段：① 头行 ② 逐路径明细（仅当有非 CLEAN 路径）③ `---` + 条目块原样字节。
头行、明细行的模板**照抄 §1.1**，不改一个字。多路径按**命令行参数顺序**输出。

### 4.2 `idx status`（§9.2）

前置门通过时打印六行（顺序固定，**未归一化的计数也打印**，E2E 才能逐行断言）：

```
STALE        漂移 3 个       a.go, b.go
MISSING      缺条目 2 个     c.go, d.go
ORPHAN       幽灵条目 1 个   e.go（文件已不在覆盖集合内）
UNVERIFIABLE 无法判定        src_id 不在本地（浅克隆 / amend 后 gc）
GATE         丢弃 0 条       闸门丢弃明细，`idx status --why`
EXCLUDED     排除 27 个      ├ 超过体积上限 2 个  ├ 压缩产物 19 个  └ 路径排除 6 个
```

> ⚠️ **2026-10-15 修订（不是当年的冻结口径）**：这六行**之前**多了一行裁决
> （`CLEAN 覆盖 HEAD（<src_id>） | 覆盖集合 N 个文件` / `STALE 未覆盖 HEAD（…） | …`），
> 即"裁决行 + 六行"共 7 行。理由是本节的行标签与 `read` 的裁决**共用了 `STALE` 这个词**：
> 干净索引的第一行是行标签 `STALE`、计数却是 0，而同一份数据的 `--json` `status`
> 字段是 `CLEAN`——两个通道对同一件事给出相反的词。
> 六行本身**一个字节都没改**（顺序、对齐、`-` 占位全部保持），只是前面多一行。
> 见 [M2-接口冻结 §8 修订 R-1](../M2-接口冻结.md)。

- 每类最多列 5 个路径，超出追加 `, ...`；空则路径段写 `-`
- 前置门不过：`Breach` 的 `Line` 打到 stdout（OVERDUE / UNVERIFIABLE），`Stderr` 打到 stderr，exit 按 D3/D4
- `--why` 追加 `DIGEST_MISSING <n> 个` 与明细（M1 无闸门，`GATE` 明细恒为空）
- `--excluded` 追加每条排除规则的命中清单（含 `后缀非白名单` 计数）

### 4.3 `idx verify`（R8）

- 覆盖谓词（`CoveredBy`）为真 → exit 0，stdout **空**
- 为假 → exit 1，stdout 一行 `索引未覆盖到 HEAD（<src_id> → <HEAD>）`，stderr 打印修复命令
- `UNVERIFIABLE` / `OVERDUE` / `标记损坏` / `覆盖集合为空` → **exit 2 + 警告**（放行，绝不阻断提交）
- `INDEX.md` 不存在 → exit 0 + 引导（R8）
- `--quiet` 抑制 stdout（exit code 不变）

---

## 5. 完成判据（Lead 收口）

1. `gofmt -l .` 空、`go vet ./...` 干净、`go test ./... -cover` 全绿；`indexfile` / `drift` / `coverage` / `statcache` 覆盖率 **≥90%**
2. 契约套件对 git 全绿（`internal/source/sourcetest`），切片 4 的集成场景（`file://` 克隆、`gc --prune=now`、子目录调用、worktree、`--depth=1`）全绿
3. 切片 5 的 9 个场景 + 切片 9 的死锁回归（改代码 → `git add` → `CoveredBy == true` → verify exit 0）全部有测试
4. E2E：临时 git 仓库上 `status` / `read` / `verify` 的 stdout 与 exit code 逐行断言（含 `INDEX.md` 缺失、`cov` 不符、`src_id` 被 amend+gc 三种降级）
5. `git clone file://…` 出来的仓库上 `status` 报 CLEAN，**零模型调用**
6. 性能：真实形态 6,616 文件 clone 态仓库上完整 `status` **≤150ms**（按 §4 切片 4 的夹具纪律：真实形态目录树 + `file://` clone）

---

## 6. 开发中追加与澄清（Lead 单写，按时间顺序）

| 时间 | 项 | 内容 |
|---|---|---|
| 开发中 | **规格修正** | `ARCHITECTURE.md` §2.2 的 `cov` 规范化块**漏列 `ext:go`**（只有 26 项），与同节 `.idx.toml` 示例、§9.1 白名单、PRD R10 三处矛盾——按原块实现会把 `.go` 判为「后缀非白名单」排除，整个 Go 项目不会被索引。已补回 `ext:go`（27 项）并加修正说明；`cov` 指纹随之变化（M1 未发布标记，无兼容负担）。coverage-dev 按 27 项独立重算指纹并写入手算字面量 |
| 开发中 | **coverage 追加** | `func (r Rules) MatchDir(relDir string) string`：目录规则剪枝（`status --worktree` 遍历工作区用）。语义按 §2.2——目录规则的匹配是「路径的**目录段序列以它开头**」，故 `gen/` 命中 `gen`、`gen/sub`，**不命中** `a/gen`；基名 glob 规则不参与目录剪枝 |
| 开发中 | **statcache 澄清** | `Unchanged` 的 `baseline` 是条目头里的 **12 位** hex，缓存里存的是**完整 40 位** blob sha1 → 比较用「缓存摘要前 12 位 == baseline」；`baseline == ""` 必须返回 false；`Open` 跳过畸形行；`Hash` 对符号链接按 **blob 语义**（`sha1("blob <len>\0" + readlink 结果)`），不跟随链接 |
| 开发中 | **statcache 澄清** | `Save` 必须 `MkdirAll` 父目录：`<git-dir>/idx/` 在首次写入前并不存在（`mkdir -p .git/idx` 在 worktree 下本来就是个坑，见 §2.1） |
| 开发中 | **status 输出口径** | 六行**恒打印**，空状态的路径段写 `-`；`UNVERIFIABLE` 行在可重算时也写 `-`——不可重算的情形走前置门短路（stdout 只有头行一行 + exit 2），因此能走到六行报告就一定是可重算的。`--worktree` 不改变 `EXCLUDED` 的计数口径（仍取 L1 对 HEAD 候选集的求值结果），避免同一个数字在两种模式下含义不同。⚠️ **2026-10-15 补**：六行**之前**多一行裁决（见 §4.2 的修订说明），行数由 6 变 7 |
| 开发中 | **§4.1.1 兜底的落点** | `indexfile` 拿不到覆盖集合，兜底只能由 CLI 在装配时做（`project.resolveEntries`）：**解析出的 `Path` 不在覆盖集合里 ∧ 整行 `HeaderPath` 在覆盖集合里 → 以整行为路径**。两个条件缺一不可——只看前者会把真被删掉的文件（摘要是合法的）也改成整行，ORPHAN 于是打出 `src/old.go 1a2b3c4d5e0a` 这种假路径，兜底反而制造了新的可见异常。同一条兜底同时作用于 `drift.Input.Indexed` 的键与 `read` 的条目查找 |

---

## 7. 本轮结果（Lead 收口，2026-10-13）

| 项 | 结果 |
|---|---|
| 切片 | 3 / 5 / 6（余）/ 6b / 6c / 7 / 8 / 9 **全部完成**；6d / 6e 的 git 部分本就完成（dir 待 M1.5） |
| 测试 | `go test ./...` 全绿；`gofmt -l` 空；`go vet ./...` 干净 |
| 覆盖率 | `drift` 100.0% ｜ `indexfile` 99.0% ｜ `coverage` 96.1% ｜ `statcache` 92.6% ｜ `gitrepo` 88.7%（集成主导）｜ `cmd` 73.3%（装配层，靠 E2E，按 TESTING §3 不追行数） |
| 性能（PRD R4） | **6,804 文件 `file://` clone 态仓库**：完整 `status` 中位数 **96.7ms**（7 样本 94.3–118.1ms，门槛 150ms）；`--worktree`（L2）冷 **302.3ms** / 热 **146.7ms**（clone 态上限 1s） |
| E2E | 进程内 22 条（含死锁回归的正反两面、`--worktree` 缓存被写坏后结论不变、`read` 四种头行与四种明细）；另有二进制级 shell 演练覆盖退出码 0/1/2/3 与用法错误 |
| 独立复核 | cov 指纹 `34f7682fd3bc` 由**两条互不相干的路径**算出并相符：coverage 自己的「抽文档块 + sort + sha256」脚本，与 `perf_test.go` 里 `perfCovFromSpec()` 的内联规格行。两者任一与原实现不符，`status` 都会报 OVERDUE 或性能测试当场失败 |
| 顺带修掉的规格缺陷 | ① `cov` 规范化块漏 `ext:go`（26→27）② 目录规则语义（从根前缀 → 任意位置连续目录段）③ 探活命令（`cat-file -e` → `rev-parse --verify --quiet`，附实测退出码 128 的证据） |

**本轮暴露、留给下一阶段的两件事**（不假装已解决）：

1. **`--worktree` 热路径 146.7ms 贴着 PRD 的 150ms 线**。它已经不吃提交级子进程的冤枉钱（本次已优化掉 `rev-parse` + `diff --name-only`：152ms → 146.7ms），
   剩下的成本是"遍历一遍工作区 + `Evaluate` 一次结构层判定"。M1.5 接 `dir` backend 时这条路径会被复用，届时按真实形态复测并考虑把 `Classify` 的分配降下来。
2. **L2 的 `EXCLUDED` 计数口径**：`--worktree` 沿用 L1 对 HEAD 候选集的求值结果（同一数字在两种模式下含义一致），代价是没有统计"只在工作区存在、且落在被剪枝目录里"的文件。规则不变口径见 §6。


