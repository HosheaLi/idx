// Package svnsrc 是 Source 接缝的 svn backend（ARCHITECTURE §3.0 / §3.0.1）。
//
// 它与 git backend 的差别全部来自 svn 的一个硬事实：**工作副本是"混合修订"的**。
// 仓库根目录在 r0 建成后就不再变化，提交子文件只改子节点的修订——于是
//
//	svn info --show-item revision <工作副本根>   →   恒为 0（实测 svn 1.14.5）
//
// 这条命令写在 ARCHITECTURE §3.0 的 backend 表里，但**不能**拿来当 src_id：
// 它不随提交前进，`CoveredBy`（修订相等）会恒真、门禁形同虚设，契约套件里
// "最后一次提交前移后必须为 false" 会当场失败（见 svnsrc_test.go 的现场测试）。
// 本包改用 `svnversion` 报告的修订范围里的**最大修订**：它是"这份工作副本里
// 最新的已提交内容"，随提交前进、不受本地改动影响、任何副本上都能独立重算（I7′）。
//
// 两条与 dirsrc 一致、与契约套件（TESTING §4.0）对齐的语义：
//
//  1. **符号链接按 blob 语义**：体积取 Lstat（链接目标字符串的字节数）、
//     摘要取 os.Readlink 结果的 sha256、Read 返回链接目标本身。
//     svn 把它们存成 `svn:special` 文件，仓库内容形如 `link <目标>`（实测）。
//  2. **Files 读的是快照而不是工作区**（sourcetest 的 setContent 注释写明了这一点）：
//     本地改了没提交的文件，Files 仍给 base revision 的内容。
//
// # 实测口径（PRD §7.5 D6 的产物，数字见报告）
//
// 5,351 文件 / 46MB 的工作副本上（中位，三次）：
//
//	svn status -q                 43.3 ms   ← D6 的主角
//	svn status -v --xml --no-ignore  ~50 ms   ← Files/Changed 的枚举来源
//	svnversion                    38.3 ms   ← Identify
//	svn cat（单文件）              22.6 ms   ← 只有"被本地改动过"的文件才走它
//	svn ls -R -v -r HEAD <URL>   157.7 ms   ← 被否掉（还要逐文件 svn cat）
//
// **被否掉的替代方案**：
//
//   - `svn cat -r <rev> <path>` 逐文件取内容算摘要 → 22.6ms/文件 ⇒ 5,351 文件约
//     121 秒。摘要必须哈希内容，但内容应当从工作副本读，而不是每个文件一个子进程。
//   - `svn ls -R -v -r HEAD <URL>` 枚举路径与体积 → 157.7ms，而且它给的是仓库侧
//     体积（符号链接是 `link <目标>` 的长度，与 Lstat 不一致），仍要逐文件哈希。
//   - `svn info -R --show-item last-changed-revision` 求最大节点修订 → 83.2ms，
//     比 svnversion 贵一倍多（Identify 在 status 的热路径上）。
//   - `svn status` 不带 `--xml`：**输出会把非 ASCII 路径转义**成
//     `{U+4E2D}{U+6587}.go`（实测），解析出来是假路径，Read 必定失败。
//     所以路径一律走 `--xml`（结构化、原样 UTF-8）。
//
// # 摘要比对是承重的，不是冗余
//
// 实测：把文件内容改成**同样长度**、再把 mtime 恢复，`svn status` **完全无输出**
// ——它按 size+mtime 判断。所以 `Changed` 不能只看 status，必须拿 `idx.Baselines`
// 逐条比对摘要（`svn status -q` + 摘要比对，ADR-0003 §128 的处方）。
package svnsrc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/HosheaLi/idx/internal/source"
)

// svnTimeout 是单条 svn 子进程的兜底超时（与 gitrepo 的 gitTimeout 同一理由：
// 这些调用跑在 pre-commit 的提交路径上，一个挂死的 svn 不该让用户的提交永远等下去）。
const svnTimeout = 30 * time.Second

// Repo 是一个 svn 工作副本。
//
// 它本身**不持有任何缓存**：每次调用都去问 svn（缓存是 §3.2 自建 stat 缓存的职责）。
// 唯一例外是 root/url 这两个"打开时解析一次"的身份事实——它们都是工作副本的属性，
// 不是内容；`svn switch` 之后需要重新 Open（CLI 每次运行都 Open，天然满足）。
type Repo struct {
	// root 是工作副本根的**物理路径**（`svn info --show-item wc-root` + EvalSymlinks）。
	//
	// ⚠️ **不是** Open 时传入的目录：从子目录调用时两者不同。覆盖集合里的路径
	// 必须始终相对工作副本根，否则同一个仓库在两个目录下会给出两份结论。
	root string

	// url 是工作副本根的仓库 URL。只有"读某个历史修订的内容"时才用得上
	// （`svn cat -r <rev> <wc-path>` 也能用，但 URL 形式对缺失的路径同样有效）。
	url string
}

var _ source.Source = (*Repo)(nil)

// Open 打开 dir 所在的 svn 工作副本。dir 可以是工作副本内的**任意目录**。
//
// 判据是 `svn info --show-item wc-root` 能不能成功，**不是** `dir/.svn` 存不存在：
// 从子目录调用时子目录里没有 .svn，但它是工作副本的一部分。
func Open(ctx context.Context, dir string) (*Repo, error) {
	if dir == "" {
		return nil, errors.New("svn backend 的项目根为空")
	}

	// svnversion/svn 在**非工作副本**上的行为不能当判据：实测
	// `svnversion <普通目录>` 是 exit 0，输出本地化文本（`目录 未版本控制`）。
	// 所以这里问 svn 自己有权威答案的问题：wc-root 是谁。
	out, _, err := execSVN(ctx, dir, "info", "--show-item", "wc-root", dir)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("未找到 svn 可执行文件（svn backend 需要 svn CLI 在 PATH 中）: %w", err)
		}
		return nil, fmt.Errorf("无法把 %s 解析为 svn 工作副本: %w", dir, err)
	}
	wcRoot := strings.TrimSpace(string(out))
	if wcRoot == "" {
		return nil, fmt.Errorf("%s 不是 svn 工作副本：wc-root 返回空", dir)
	}

	// 物理路径：macOS 上 /tmp 是 /private/tmp 的符号链接，svn 报的是后者；
	// 不解析会让"同一个工作副本"在两种写法下算出两个状态目录（TESTING §4.1 同类边界）。
	phys, err := filepath.EvalSymlinks(wcRoot)
	if err != nil {
		return nil, fmt.Errorf("工作副本根 %s 不可用: %w", wcRoot, err)
	}
	info, err := os.Stat(phys)
	if err != nil {
		return nil, fmt.Errorf("取工作副本根 %s 的信息失败: %w", phys, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("工作副本根 %s 不是目录", phys)
	}
	// svn 1.7+ 的工作副本根一定有 .svn（子目录没有）。缺了它说明这不是工作副本，
	// 而 `svn info` 的成功可能来自更外层的祖先副本——那是"看起来对"的假象。
	if _, err := os.Stat(filepath.Join(phys, ".svn")); err != nil {
		return nil, fmt.Errorf("%s 的 .svn 不存在（svn 工作副本必须在根目录有 .svn）: %w", phys, err)
	}

	urlOut, _, err := execSVN(ctx, phys, "info", "--show-item", "url", phys)
	if err != nil {
		return nil, fmt.Errorf("解析 %s 的仓库 URL 失败: %w", phys, err)
	}
	url := strings.TrimSpace(string(urlOut))
	if url == "" {
		return nil, fmt.Errorf("%s 的仓库 URL 为空（工作副本损坏？）", phys)
	}

	return &Repo{root: phys, url: url}, nil
}

// Root 返回工作副本根（物理路径）。上层用它找 INDEX.md 与 `.idx.toml`。
func (r *Repo) Root() string { return r.root }

// URL 返回工作副本根的仓库 URL（历史修订的读取用）。
func (r *Repo) URL() string { return r.url }

// Kind 恒为 source.KindSVN。
func (r *Repo) Kind() source.Kind { return source.KindSVN }

// StateDir 返回 `<工作副本根>/.svn/idx`（§2.1 的 svn 行）。
//
// svn 1.7+ 的工作副本**只有根上一个 .svn**，所以状态目录不需要像 git 那样
// 解析 per-worktree 的 git-dir。它**不创建目录**：只读命令算一个路径不该在
// 用户的项目里留下东西（与 gitrepo/dirsrc 同一条纪律）。
func (r *Repo) StateDir() string { return filepath.Join(r.root, ".svn", "idx") }

// Identify 返回工作副本的 base revision（§3.1 / I7′）。
//
// 取 `svnversion` 报告范围里的**最大修订**，并去掉工作区状态后缀（M/S/P）：
//
//	"4168"      → "4168"     单一修订
//	"0:4168"    → "4168"     混合修订（svn 的常态：仓库根节点停在 r0）
//	"4168M"     → "4168"     有本地改动
//	"4123:4168MS" → "4168"   混合 + 改动 + 切换
//
// 后缀必须去掉：带上 M 就等于把工作区接进了覆盖谓词，改一个文件就会让
// `CoveredBy` 变假，pre-commit 死锁（§3.4）。最小值也不能要：它只是仓库根的
// 节点修订，不随内容变化（README 里那条 `info --show-item revision` 就是栽在这上面）。
func (r *Repo) Identify(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	out, _, err := execSvnversion(ctx, r.root, r.root)
	if err != nil {
		return "", fmt.Errorf("取工作副本修订失败: %w", err)
	}
	raw := strings.TrimSpace(string(out))
	rev, err := parseSvnversion(raw)
	if err != nil {
		// 本地化输出（`目录 未版本控制`）也会落到这里——它不是工作副本。
		return "", fmt.Errorf("%s 不是 svn 工作副本（svnversion 输出 %q）: %w", r.root, raw, err)
	}
	return rev, nil
}

// svnversionRE 匹配 svnversion 的修订范围（可带工作区状态后缀）。
var svnversionRE = regexp.MustCompile(`^([0-9]+)(?::([0-9]+))?[MSP]*$`)

// parseSvnversion 从 svnversion 的输出里取最大修订。
func parseSvnversion(raw string) (string, error) {
	m := svnversionRE.FindStringSubmatch(raw)
	if m == nil {
		return "", fmt.Errorf("无法识别的 svnversion 输出 %q", raw)
	}
	if m[2] != "" {
		return m[2], nil
	}
	return m[1], nil
}

// Files 枚举 rev 上的**受版本控制**文件（候选集合；白名单/体积过滤属于上层）。
//
// rev 为空 = 工作副本的 base revision（§9.1：必须在**当前状态**上枚举，否则
// 新增文件的 MISSING 恒为空）。给定 rev 时按那个修订从仓库取。
//
// 未版本控制的文件**不进**这个集合（§3.5）：它们不属于任何提交，sync 永远
// 覆盖不到，上层据此报 MISSING 而不是 STALE。本地 `svn add` 但未提交的文件
// 同理——base revision 里没有它。
func (r *Repo) Files(ctx context.Context, rev string) ([]source.FileMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rev == "" {
		return r.filesAtWorktree(ctx)
	}
	return r.filesAtRev(ctx, rev)
}

// filesAtWorktree 用一次 `svn status -v --xml --no-ignore` 得到"工作副本里
// 受版本控制且存在的文件"，再逐条算摘要。
//
// 为什么是 status -v 而不是遍历 + status：
//   - 它在**一条子进程**里同时给出完整的受控文件清单与本地改动状态（实测 ~50ms）；
//   - 遍历工作副本会碰到 .svn/pristine 与未版本控制文件，还要自己判"是否受控"，
//     而 `svn status` 的 ignored/unversioned 判定（含 svn:ignore 与全局 ignore）
//     是 svn 自己的语义，复制一份必然漂移。
//
// 摘要必须读内容（svn 没有 ls-tree 那种免费的 blob 哈希），所以它是这条路径的
// 主成本；被改动过的文件从仓库读 pristine 内容，保证 Files 是**快照**。
func (r *Repo) filesAtWorktree(ctx context.Context) ([]source.FileMeta, error) {
	entries, err := r.status(ctx)
	if err != nil {
		return nil, err
	}

	metas := make([]source.FileMeta, 0, len(entries))
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Path == "." {
			continue
		}
		abs, err := r.absPath(e.Path)
		if err != nil {
			return nil, err
		}
		info, statErr := os.Lstat(abs)
		if statErr != nil {
			// 本地已删除/缺失：工作区里没有这个路径，哈希不到内容。
			// 它是不是"变化"由 Changed 负责（工作区谓词），Files 只描述能读到的快照。
			continue
		}
		if info.IsDir() {
			continue // status -v 也列目录，覆盖集合只装文件
		}

		switch e.Item {
		case "unversioned", "ignored", "external", "added":
			// 未受控 / 用户显式忽略 / 外部定义 / 本地 add 未提交：
			// 都不是 base revision 的内容（§3.5）。
			continue
		case "modified", "replaced", "conflicted", "obstructed":
			// 工作区内容不是快照内容 → 从仓库读该节点的 base 内容（一次子进程/文件，
			// 这类文件在真实工程里通常是个位数）。
			content, err := r.pristineContent(ctx, e.Path)
			if err != nil {
				return nil, err
			}
			metas = append(metas, source.FileMeta{
				Path: filepath.ToSlash(e.Path), Size: int64(len(content)), Digest: hashBytes(content),
			})
			continue
		}

		meta, err := fileMetaOf(abs, filepath.ToSlash(e.Path), info)
		if err != nil {
			return nil, err
		}
		metas = append(metas, meta)
	}

	sort.Slice(metas, func(i, j int) bool { return metas[i].Path < metas[j].Path })
	return metas, nil
}

// filesAtRev 枚举历史修订：`svn export` 到临时目录，再本地遍历（一次子进程 +
// 本地哈希，而不是每个文件一个 `svn cat`——实测 22.6ms/文件会变成分钟级）。
//
// export 保留符号链接（实测），所以链接语义与工作副本路径完全一致。
func (r *Repo) filesAtRev(ctx context.Context, rev string) ([]source.FileMeta, error) {
	tmp, err := os.MkdirTemp("", "idx-svn-export-")
	if err != nil {
		return nil, fmt.Errorf("建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmp)

	if _, _, err := execSVN(ctx, r.root, "export", "-q", "--non-interactive", "--force",
		"-r", rev, r.url, tmp); err != nil {
		return nil, fmt.Errorf("导出修订 %s 失败: %w", rev, err)
	}

	var metas []source.FileMeta
	err = filepath.WalkDir(tmp, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("遍历导出结果 %s 失败: %w", p, walkErr)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(tmp, p)
		if err != nil {
			return fmt.Errorf("计算 %s 的相对路径失败: %w", p, err)
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("取 %s 的信息失败: %w", rel, err)
		}
		meta, err := fileMetaOf(p, filepath.ToSlash(rel), info)
		if err != nil {
			return err
		}
		metas = append(metas, meta)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].Path < metas[j].Path })
	return metas, nil
}

// pristineContent 读 path 在 base revision 上的内容（`svn cat -r BASE`，工作副本路径）。
//
// 只有**被本地改动过**的文件走这里，所以"每条一次子进程"在真实工程里是可接受的
// （典型 0–3 个文件）。已删除但工作区里已不存在的路径在 filesAtWorktree 里被跳过，
// 不会走到这（svn cat 对 missing 路径会失败，实测）。
func (r *Repo) pristineContent(ctx context.Context, rel string) ([]byte, error) {
	abs, err := r.absPath(rel)
	if err != nil {
		return nil, err
	}
	out, _, err := execSVN(ctx, r.root, "cat", "-r", "BASE", "--non-interactive", abs)
	if err != nil {
		return nil, fmt.Errorf("读 %s 的 base 内容失败（Files 必须是快照，不能退回工作区内容）: %w", rel, err)
	}
	// 与 Read（历史修订）共用同一条"是不是真链接"的判据：`svn cat` 对 svn:special
	// 给的是 `link <目标>`，而普通文件正文也可能恰好以 `link ` 开头。
	return r.normalizedContent(ctx, "BASE", abs, out), nil
}

// Changed 返回相对**记录的**快照变化的路径（工作区谓词，§3.4 / §3.5）。
//
// 三类都算：
//
//	本地改动     status 报告的 modified/added/replaced/deleted/missing/conflicted…
//	未版本控制   工作区里新出现、还没纳入版本控制的文件（§3.5 → 上层报 MISSING）
//	摘要不同     与 idx.Baselines 逐条比对（按**基线长度**比前缀，见 baselineMatches）
//
// 第三个来源不是冗余：实测把内容改成同样长度并恢复 mtime 之后，`svn status`
// **完全无输出**。只看 status 的 Changed 会把这类改动永久漏掉。
//
// 它**不过滤覆盖集合**——「漂移在集合内求值」（§9.1.4）是上层的事。
// 门禁也**不能**用它（§3.4：pre-commit 时工作区必然领先，用它必死锁）。
func (r *Repo) Changed(ctx context.Context, idx source.Indexed) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if idx.ID == "" {
		return nil, errors.New("记录的快照没有 src_id，无法比对（标记损坏？）")
	}

	entries, err := r.status(ctx)
	if err != nil {
		return nil, err
	}

	changed := map[string]bool{}
	versioned := map[string]bool{}

	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := filepath.ToSlash(e.Path)
		switch e.Item {
		case "normal", "modified", "replaced", "conflicted", "obstructed", "incomplete":
			// 受版本控制：记进"当前集合"，用于发现"索引里还没有"的新文件（§9.1 的 MISSING）。
			// 目录与文件都可能出现，非文件由下面的 Lstat 过滤。
			if r.isFile(e.Path) {
				versioned[path] = true
			}
		}
		switch e.Item {
		case "modified", "added", "replaced", "deleted", "missing", "conflicted", "obstructed", "unversioned":
			// `ignored` 不在其中：用户用 svn:ignore/global-ignores 显式排除了它，
			// 报出来只会制造一条永远消不掉的 MISSING（§3.5 说的是"未跟踪的新文件"，
			// 不是"用户明确不要的文件"）。
			if e.Item == "deleted" || e.Item == "missing" || !r.isDir(e.Path) {
				changed[path] = true
			}
		}
	}

	// 摘要比对：兜住 svn status 的 size+mtime 盲区，也兜住"基线是 12 位前缀"的形态。
	for path, base := range idx.Baselines {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if changed[path] {
			continue // 已被 status 判定为变化，不必再读一遍
		}
		cur, err := r.digestOfPath(ctx, path)
		if err != nil {
			return nil, err
		}
		if !baselineMatches(cur, base) {
			changed[path] = true
		}
	}

	// 当前有、基线里没有：本次新增并已提交的文件（sync 覆盖不到它）。
	for path := range versioned {
		if _, ok := idx.Baselines[path]; !ok {
			changed[path] = true
		}
	}

	out := make([]string, 0, len(changed))
	for path := range changed {
		out = append(out, path)
	}
	sort.Strings(out)
	return out, nil
}

// CoveredBy 报告记录的快照是否覆盖**最后一次定稿的状态**——门禁用的谓词（§3.4）。
//
// 它是**提交↔提交**的谓词，而且**只在 covered 内求值**（§9.1.4）：
//
//  1. 记录的修订 == 工作副本当前的 base revision  → true（快路径，不看工作区）
//  2. 否则 diff 两次修订之间变化的路径，**在客户端**与 covered 求交：
//     交集为空 → true；有交集 → false
//
// 为什么不能简单地"修订相等"：契约里有一条 `covered 之外的文件变化不该影响结论`
// ——提交了 covered 之外的文件（比如一张 PNG）之后，修订前进了，但索引**仍然**
// 覆盖着 covered 里的全部内容。只比修订会把这种情形判成"未覆盖"，于是改一个 PNG
// 就阻断提交（R10 的验收当场失败）。
//
// 为什么不能把 covered 拼进 `svn diff` 的 argv：与 git backend 同一条理由
// （ARCHITECTURE §3.0 的说明）——6,616 个路径约 400–550KB，10 万文件级必然超出
// ARG_MAX，而分批传会把 1 次子进程变成十几次，恰好毁掉这条路唯一的优点。
//
// 它**绝不看工作区**：改了文件不提交时修订没变 → 快路径直接 true
// （否则 pre-commit 每次都被自己的改动判死，§3.4）。
// `covered` 为空不是"无事发生"而是"无法判定"：上层映射为 exit 2（PRD §8）。
func (r *Repo) CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if idx.ID == "" {
		return false, errors.New("记录的快照没有 src_id，无法判定覆盖关系（标记损坏？）")
	}
	if len(covered) == 0 {
		return false, errors.New("覆盖集合为空，无法判定覆盖关系")
	}
	current, err := r.Identify(ctx)
	if err != nil {
		return false, err
	}
	if current == idx.ID {
		return true, nil // 快路径：修订没动 = 快照就是当前状态（一次 svnversion，不碰工作区）
	}

	// 修订动了：只关心 covered 里的路径变了没有。
	changed, err := r.changedBetween(ctx, idx.ID, current)
	if err != nil {
		return false, err
	}
	inCovered := make(map[string]bool, len(covered))
	for _, p := range covered {
		inCovered[filepath.ToSlash(p)] = true
	}
	for _, p := range changed {
		if inCovered[p] {
			return false, nil
		}
	}
	return true, nil
}

// changedBetween 返回两个修订之间变化的路径（**提交↔提交**，不碰工作区）。
//
// 它对应 git backend 的 `diff --name-only <id> HEAD`：路径在客户端与 covered 求交。
// 走 `--xml` 的理由与 status 相同——纯文本输出会把非 ASCII 路径转义成
// `{U+4E2D}...`，解析出来是假路径，求交必然落空。
//
// 目标用 "." 且 cwd 设在工作副本根：svn 回的是**相对路径**。
func (r *Repo) changedBetween(ctx context.Context, from, to string) ([]string, error) {
	out, _, err := execSVN(ctx, r.root, "diff", "--summarize", "--xml", "--non-interactive",
		"-r", from+":"+to, ".")
	if err != nil {
		return nil, fmt.Errorf("比较修订 %s:%s 失败: %w", from, to, err)
	}
	var doc diffXML
	if err := xml.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("解析 svn diff --xml 失败: %w", err)
	}
	paths := make([]string, 0, len(doc.Paths))
	for _, p := range doc.Paths {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			continue
		}
		paths = append(paths, filepath.ToSlash(name))
	}
	return paths, nil
}

// diffXML 是 `svn diff --summarize --xml` 的最小结构。
type diffXML struct {
	Paths []struct {
		Kind string `xml:"kind,attr"`
		Item string `xml:"item,attr"`
		Name string `xml:",chardata"`
	} `xml:"paths>path"`
}

// Read 读取 rev 上 path 的内容。
//
//	rev == ""  工作区（改了就读改后的）
//	rev != ""  快照：`svn cat -r <rev>`——**不跟随符号链接**，并把它还原成链接目标
//
// 契约（TESTING §4.0）：**Files 返回的每个路径都能 Read 成功**。所以：
//   - 不存在的路径 → 报错，**绝不返回空内容**（空内容会被上游当成合法的空文件）；
//   - 目录/非普通文件 → 报错；
//   - 符号链接 → 返回链接目标本身（svn 把它存成 `link <目标>`，要剥掉前缀）。
func (r *Repo) Read(ctx context.Context, rev, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	abs, err := r.absPath(path)
	if err != nil {
		return nil, err
	}

	if rev == "" {
		return readWorktreeFile(abs, path)
	}

	out, _, err := execSVN(ctx, r.root, "cat", "-r", rev, "--non-interactive", abs)
	if err != nil {
		return nil, fmt.Errorf("读取 %s@%s 失败: %w", path, rev, err)
	}
	// 仓库里的符号链接内容形如 `link <目标>`（svn:special）；blob 语义要求给出目标本身。
	return r.normalizedContent(ctx, rev, abs, out), nil
}

// normalizedContent 把 svn cat 的输出折成 blob 语义：符号链接返回链接目标字符串。
//
// 判据**不能只看 `link ` 前缀**：普通文件的正文也可能恰好以 `link ` 开头。
// 先用前缀做便宜的预筛，只有命中时才多问一条 `svn propget svn:special`
// （命中率极低，代价可忽略；`svn cat` 的输出里没有别的办法区分两者）。
//
// 依据：实测符号链接的 propget 输出 `*`、exit 0；普通文件是 warning + exit 1。
func (r *Repo) normalizedContent(ctx context.Context, rev, path string, content []byte) []byte {
	const prefix = "link "
	if !bytes.HasPrefix(content, []byte(prefix)) {
		return content
	}
	out, _, err := execSVN(ctx, r.root, "propget", "svn:special", "-r", rev, "--non-interactive", path)
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return content // 普通文件（或问不到属性）：原样返回，不猜
	}
	return content[len(prefix):]
}

// readWorktreeFile 读工作区文件，符号链接按 blob 语义返回链接目标。
func readWorktreeFile(abs, path string) ([]byte, error) {
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(abs)
		if err != nil {
			return nil, fmt.Errorf("读符号链接 %s 失败: %w", path, err)
		}
		return []byte(target), nil
	case info.IsDir():
		return nil, fmt.Errorf("%s 是目录，不是文件", path)
	case !info.Mode().IsRegular():
		// FIFO / socket / 设备文件：对 FIFO 调 ReadFile 会**永远阻塞**。
		return nil, fmt.Errorf("%s 不是普通文件（%s），svn backend 读不出内容", path, info.Mode().Type())
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return b, nil
}

// ——— 内部：status 与摘要 ———

// statusEntry 是 `svn status -v --xml` 里的一条。
type statusEntry struct {
	Path string
	Item string
}

// status 跑一次 `svn status -v --xml --no-ignore` 并解析。
//
// 为什么带 `--xml`：**输出路径会被 svn 转义**。实测非 ASCII 路径在纯文本输出里是
// `{U+4E2D}{U+6587}.go`，拿它去 Read 必定失败，还会在覆盖集合里留下永远 MISSING 的幽灵。
// XML 里 path 属性是原样 UTF-8。
//
// 为什么带 `--no-ignore`：不加的话被 svn:ignore/全局 ignore 的文件**根本不出现**，
// 于是"不在 status 输出里"会被误判成"受版本控制"，忽略文件悄悄进了覆盖集合（§9.1 那类静默）。
func (r *Repo) status(ctx context.Context) ([]statusEntry, error) {
	// -v 是必需的：只有它才会列出**未改动**的受控文件，而 Files 需要完整清单
	// （不是"只有变化的"），Changed 也需要它来判断"索引里还没有的新文件"。
	args := []string{"status", "-v", "--xml", "--no-ignore", "--non-interactive"}
	// ⚠️ 目标必须是 "."，且子进程的 cwd 设在工作副本根：实测把**绝对路径**当目标时，
	// svn 会在 `<entry path=...>` 里回**绝对路径**，于是所有路径都变成工作副本外的输入。
	args = append(args, ".")

	out, _, err := execSVN(ctx, r.root, args...)
	if err != nil {
		return nil, fmt.Errorf("svn status 失败: %w", err)
	}
	return parseStatusXML(out)
}

// statusXML 是 svn status --xml 的最小结构（只取我们用的两个字段）。
type statusXML struct {
	Targets []struct {
		Entries []struct {
			Path     string `xml:"path,attr"`
			WCStatus struct {
				Item string `xml:"item,attr"`
			} `xml:"wc-status"`
		} `xml:"entry"`
	} `xml:"target"`
}

func parseStatusXML(data []byte) ([]statusEntry, error) {
	var doc statusXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("解析 svn status --xml 失败: %w", err)
	}
	var out []statusEntry
	for _, t := range doc.Targets {
		for _, e := range t.Entries {
			out = append(out, statusEntry{Path: e.Path, Item: e.WCStatus.Item})
		}
	}
	return out, nil
}

// isFile / isDir 用一次 Lstat 判断条目是文件还是目录。
//
// status -v 会同时列目录与文件，而 XML 里没有 kind 字段（`svn ls --xml` 才有）。
// 对"已删除/缺失"的路径 Lstat 会失败：调用方据此决定是否包含（删掉的东西仍然
// 是一次变化，必须报出来，否则用户看不到自己的删除）。
func (r *Repo) isFile(rel string) bool {
	abs, err := r.absPath(rel)
	if err != nil {
		return false
	}
	info, err := os.Lstat(abs)
	return err == nil && !info.IsDir()
}

func (r *Repo) isDir(rel string) bool {
	abs, err := r.absPath(rel)
	if err != nil {
		return false
	}
	info, err := os.Lstat(abs)
	return err == nil && info.IsDir()
}

// digestOfPath 求单个路径的**工作区**摘要（符号链接走 blob 语义）。
//
// 路径不存在 → 返回空串且不报错：调用方（Changed）按"集合内被删了"处理，
// 那是**正常结论**，不是环境故障。
func (r *Repo) digestOfPath(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	abs, err := r.absPath(path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("取 %s 的信息失败: %w", path, err)
	}
	return digestOf(abs, info, path)
}

// absPath 把 INDEX.md 里的相对路径解析成绝对路径。
//
// path 是**外部输入**（来自 INDEX.md，可能被手改或损坏），所以越界必须当场拒绝：
// 绝对路径、`..` 逃逸、空串全部报错。用 filepath.IsLocal 的纯词法判定——
// 不解析符号链接，跟随链接会破坏 Read 的 blob 语义。
func (r *Repo) absPath(path string) (string, error) {
	if path == "" {
		return "", errors.New("路径为空")
	}
	local := filepath.FromSlash(path)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("路径 %q 不在工作副本内（svn backend 只接受工作副本内的相对路径）", path)
	}
	return filepath.Join(r.root, local), nil
}

// fileMetaOf 由一次 Lstat 得出体积与摘要（符号链接走 blob 语义，与 dirsrc 同源）。
func fileMetaOf(abs, rel string, info fs.FileInfo) (source.FileMeta, error) {
	digest, err := digestOf(abs, info, rel)
	if err != nil {
		return source.FileMeta{}, err
	}
	return source.FileMeta{Path: rel, Size: info.Size(), Digest: digest}, nil
}

// digestOf 是候选文件摘要的唯一实现：Files / Changed 必须同源，
// 否则"集合内摘要比对"会拿两个不同算法的结果互相比较。
func digestOf(abs string, info fs.FileInfo, rel string) (string, error) {
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(abs)
		if err != nil {
			return "", fmt.Errorf("读符号链接 %s 失败: %w", rel, err)
		}
		return hashBytes([]byte(target)), nil
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s 不是普通文件（%s），svn backend 无法为它算内容摘要", rel, info.Mode().Type())
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败（不可读文件必须报错，不得静默跳过）: %w", rel, err)
	}
	return hashBytes(b), nil
}

// hashBytes 是 svn 的摘要算法：内容 sha256，小写十六进制（与 dir 同族，§3.0 注）。
func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// baselineMatches 报告当前摘要是否与 INDEX.md 里的基线**同源**——按基线的长度比前缀。
//
// 口径与 internal/source/dirsrc / internal/statcache 完全一致：INDEX.md 的条目头
// 只有 12 位十六进制，而 Files 给出 64 位 sha256；逐位全等会让"刚 build 完"的索引
// 立刻判为漂移（§3.3）。这条规则只该有一份写法。
func baselineMatches(current, baseline string) bool {
	if baseline == "" {
		return false
	}
	if len(baseline) > len(current) {
		return false
	}
	return current[:len(baseline)] == baseline
}

// ——— 子进程入口 ———

// execSVN 是 svn 子进程的入口；execSvnversion 是 svnversion 的入口。
//
// 两个二进制共用 runTool：超时、ctx 取消、错误包装、WaitDelay 只有一处实现
// （照抄 gitrepo.execGit 的形状）。
func execSVN(ctx context.Context, dir string, args ...string) ([]byte, int, error) {
	return runTool(ctx, "svn", dir, args...)
}

// execSvnversion 跑 svnversion。它是独立二进制，但**只**用来问一件事：
// 这份工作副本的修订范围是什么（见 Identify 的理由）。
func execSvnversion(ctx context.Context, dir string, args ...string) ([]byte, int, error) {
	return runTool(ctx, "svnversion", dir, args...)
}

// runTool 是子进程的唯一实现。
//
// 返回的 code 只在正常退出（0）或工具自己以非零码退出时才有意义：
//
//	0   —— 成功
//	>0  —— 工具的退出码
//	-1  —— 进程根本没正常退出（启动失败 / 被 ctx 打断），此时 err 一定非空
func runTool(ctx context.Context, bin, dir string, args ...string) (stdout []byte, code int, err error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	// ⚠️ 强制一个 UTF-8 locale，**这是承重的**：svn 用 locale 决定 argv 与输出的
	// 字节编码。在 C/POSIX locale 下（CI、cron、ssh 非交互会话的默认），含非 ASCII
	// 字符的路径会被它判成"不是工作副本"（实测：`svn info --show-item wc-root /tmp/测试目录/wc`
	// 在 C locale 下 exit 1，而项目路径里完全可能有中文）。
	// git 不需要这一步（它按字节处理路径）；svn 需要。
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf

	// WaitDelay 让超时成为**硬上界**：Stdout 是 bytes.Buffer 时 Go 走 os.Pipe +
	// 拷贝 goroutine，若 svn 派生的子进程还攥着写端，Run() 会越过 deadline 一直等。
	cmd.WaitDelay = 2 * time.Second

	if runErr := cmd.Run(); runErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return out.Bytes(), -1, fmt.Errorf("%s %s 被中断: %w", bin, strings.Join(args, " "), ctxErr)
		}
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return out.Bytes(), exitErr.ExitCode(), fmt.Errorf("%s %s 退出码 %d: %s",
				bin, strings.Join(args, " "), exitErr.ExitCode(), strings.TrimSpace(errBuf.String()))
		}
		return nil, -1, fmt.Errorf("执行 %s %s 失败: %w", bin, strings.Join(args, " "), runErr)
	}
	return out.Bytes(), 0, nil
}

// withDefaultTimeout 在调用方没给 deadline 时兜底一个。
func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, svnTimeout)
}
