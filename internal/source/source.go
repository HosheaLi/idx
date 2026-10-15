// Package source 定义「索引对被索引对象的全部依赖」。
//
// 这是本项目唯一一处「先抽象、后实现」的例外（见 docs/adr/0003 与 ARCHITECTURE §3.0）：
// git / svn / 无版本控制的裸目录各是一个实现，而漂移检测与三个只读命令
// 只认这个接口，不认 git。
//
// 接口的权威定义在 ARCHITECTURE §3.0，本文件是它的可编译版本；
// 两者的胶水是契约测试（internal/source/sourcetest，TESTING §4.0）——
// 同一套测试对三个 backend 各跑一遍，语义漂移会在那里现形。
package source

import (
	"context"

	"github.com/HosheaLi/idx/internal/indexfile"
)

// Kind 是数据源类型。
//
// 唯一定义在 indexfile：它同时是**持久格式的字段**（标记里的 `src_kind`），
// 而 Source 的实现必须满足那份格式契约。这里用类型别名，避免出现第二份枚举——
// 两份枚举必然漂移，漂移的表现是「一边加了 svn，另一边不认识」。
type Kind = indexfile.Kind

// Submoduler 是 Source 的**可选能力**：报告 rev 上的 submodule（gitlink）路径。
//
// 它刻意**不是** `Source` 的方法：只有 git 有 gitlink 这个概念，把它并进接口
// 会逼 dir/svn 各写一个恒空的实现，还要动契约套件。调用方用类型断言探测：
//
//	if sm, ok := p.src.(source.Submoduler); ok { … }
//
// 存在理由（M5 的 G2）：submodule 的内容不在本仓库、`Read` 必定失败，所以它
// **不进覆盖集合**——这是对的；错的是**没有任何输出告诉读者它存在**。真机验收里
// RepoA 的两个真实依赖（GRDB.swift / Factory）就这么对 agent 隐身了。
type Submoduler interface {
	Submodules(ctx context.Context, rev string) ([]string, error)
}

const (
	KindGit = indexfile.KindGit
	KindSVN = indexfile.KindSVN
	KindDir = indexfile.KindDir
)

// Current 是 Files / Read 的 rev 参数取「当前状态」时用的值。
//
//	git  → HEAD
//	svn  → 工作副本当前状态
//	dir  → 工作区（该 backend 忽略 rev）
const Current = ""

// FileMeta 是覆盖集合里的一个**候选**条目（§9.1 的结构层规则在它之上求值）。
type FileMeta struct {
	// Path 相对项目根，永远是 `/` 分隔（不随平台变）。
	Path string

	// Size 字节数。由 backend 免费提供：git 取自 `ls-tree -l` 的第 4 列，
	// dir/svn 取自 stat——**不要为了它单独跑一轮 IO**。
	Size int64

	// Digest 内容摘要，算法由 Kind 决定：git 用 blob sha1，svn/dir 用内容 sha256。
	// 它与 INDEX.md 里记录的基线直接比对，所以同一种 backend 必须始终用同一种算法
	// （§3.2 末：两者不能混着比）。
	Digest string
}

// Indexed 是**从 INDEX.md 读出来的**那份断言——纯数据，零 IO 语义。
//
// 它由 indexfile 解析产生，**不是 Source 的产物**。为什么必须分开：
// Source 是「索引对被索引对象的依赖」，它不该去读 INDEX.md（那是 indexfile 的职责）；
// 而「记录下来的快照」就是 INDEX.md 的内容本身。
//
// 早先把两者混成一个 `Snapshot(ctx)` 方法，直接导致 dir backend 下
// Changed 拿「当前摘要」跟「当前摘要」比 → 恒为空 → `status` 永远 CLEAN。
type Indexed struct {
	Kind Kind

	// ID 是标记里记录的 src_id。**必须原样保留**：它是 git diff 的一端。
	ID string

	// Baselines 是记录的逐文件摘要（来自条目头部的 12 hex），键是相对项目根路径。
	// 只有 dir backend 靠它做比对——git/svn 有 diff 可用，但读取方仍需要它来判断
	// 「每条目摘要与当前内容是否一致」（§3.3）。
	Baselines map[string]string
}

// FileChange 是一次状态迁移里的一条变化（§7.1 的 C4 判定要 A/D/R 这三个状态位）。
//
// Status 是 git 的**首字母**：`A` 新增 / `D` 删除 / `M` 修改 / `R` 改名 / `C` 复制。
// 改名与复制额外带 OldPath（`git diff --name-status -M -z` 对它们给两段路径，
// 这是 git 的输出契约，实测：`R100\0a.go\0renamed.go\0`）。
//
// 为什么需要它：没有状态位就只能问"这个路径变了"，而 §7.1 的 C4（增/删/改名）
// 是"全部重做 + `[[引用]]` 重定向"——那与 C1（只改实现体）的动作完全不同。
// 让上层去猜状态位，等于把分类交给猜测。
type FileChange struct {
	Path    string // 新路径（删除时是原路径）
	Status  byte   // 'A' 'D' 'M' 'R' 'C'
	OldPath string // 仅 'R'/'C' 非空
}

// ChangeDetail 是 Source 的**可选能力**：给出两个状态之间的变化**与状态位**。
//
// 只有能廉价算出状态位的 backend 才实现它（git 用 `diff --name-status`）；
// 上层用类型断言取用，拿不到就退化成"路径变了但不知道是增删改"——
// 那种情况下 §7.1 规定**保守降级为 C4**（当作要重做），与 §7.1 末的
// "判错时保守降级"是同一条纪律。
//
// 它**不进 Source 接口**：`dir` backend 没有"两个提交"这个概念（D15），
// 把可选能力塞进必需接口会逼着那个 backend 实现一个没有意义的空方法。
type ChangeDetail interface {
	StatusBetween(ctx context.Context, from, to string) ([]FileChange, error)
}

// Source 是「索引对被索引对象」的全部依赖。
//
// 所有方法都必须尊重 ctx 的取消与超时：它在 pre-commit 的提交路径上运行，
// 一个挂死的后端等于把用户的提交卡住。
type Source interface {
	Kind() Kind

	// Identify 返回**当前状态**的标识，只在 sync/build 写标记时调一次。
	//
	//	git: rev-parse HEAD ｜ svn: info --show-item revision ｜ dir: 清单 sha256
	//
	// 返回值必须满足 I7′：**任何副本上都能独立重算**（另一次克隆、导出的压缩包、
	// 另一台机器）。绝不返回 tree oid、本机序号、绝对路径。
	Identify(ctx context.Context) (string, error)

	// Files 在 rev 上枚举覆盖集合**候选**（含体积与摘要），不做白名单/体积过滤——
	// 那些是 §9.1 的覆盖集合规则，属于上层。
	//
	//	git: ls-tree -r -l <rev>（rev 为空则取 HEAD）
	//	svn/dir: 遍历工作副本（忽略 rev）
	//
	// ⚠️ **rev 是必需的参数**：`status` 必须在**当前状态**（git 下是 HEAD）上枚举，
	// 才能发现「本次提交新增、索引里还没有」的文件（`MISSING`）。若在 idx.ID（旧提交）
	// 上枚举，新增文件根本不在集合里，`MISSING` 恒为空。
	Files(ctx context.Context, rev string) ([]FileMeta, error)

	// Changed 返回相对**记录的**快照变化的路径（工作区谓词，含未提交改动）。
	//
	//	git: diff --name-only <idx.ID> + 未跟踪文件 ｜ svn: status -q + 摘要比对
	//	dir: 与 idx.Baselines 逐条比对
	//
	// 它**不过滤覆盖集合**——「漂移在集合内求值」（§9.1.4）是上层的事。
	// 未跟踪文件也算变化：它们不属于任何提交，sync 永远覆盖不到，
	// 上层据此报 `MISSING` 而不是 `STALE`（§3.5）。
	//
	// ⚠️ 门禁**不能**用它（§3.4）：pre-commit 时工作区必然领先 src_id，
	// 而 sync 只索引已存在的提交 → 谓词永远非空 → 用户唯一出路是 `--no-verify`。
	Changed(ctx context.Context, idx Indexed) ([]string, error)

	// CoveredBy 报告记录的快照是否覆盖「最后一次提交」——**门禁用的谓词**。
	//
	// covered 是当前的覆盖集合（§9.1 在当前状态上求值的结果），**必须传**：
	// 漂移只在集合内求值（§9.1.4），缺了它就变成「提交里任何一个字节变了都算陈旧」，
	// 于是改一个 PNG 也会阻断提交，直接违反 R10 的验收。
	//
	// ⚠️ 语义**按 backend 不同**，契约测试要分开断言：
	//
	//	git/svn：**不碰工作区**，改了文件但没提交仍返回 true
	//	dir    ：没有「提交」概念 → 退化为「covered 内的摘要是否都没变」，
	//	         改了 covered 内的文件就返回 false（covered 取全部文件时等价于 Changed）
	//
	// covered 为空**不是**「无事发生」而是「无法判定」：返回错误，
	// 由上层映射为 exit 2（PRD §8：覆盖集合为空不写空索引）。
	CoveredBy(ctx context.Context, idx Indexed, covered []string) (bool, error)

	// Read 读取 rev 对应状态下某文件的内容。
	//
	//	git: cat-file blob <rev>:<path> ｜ svn: cat -r <rev> ｜ dir: 直接读工作区
	//
	// 契约：**Files 返回的每个路径都能 Read 成功**（TESTING §4.0）。
	// 所以不可读的条目（如 submodule 的 gitlink）必须在 Files 里就排除掉——
	// 让调用方拿到一个「枚举得到但读不出来」的路径，是把问题推给下游。
	Read(ctx context.Context, rev, path string) ([]byte, error)
}
