// Package dirsrc 是 Source 接缝的 dir backend：**无版本控制**的裸目录。
//
// 它覆盖最高频的场景——「我拿到一个项目，它既没有 .git 也没有 .svn」
// （ARCHITECTURE §3.0.1：dir 是三个 backend 里最重要的一个）。ADR-0003 §8 的
// 两条"不做"在这里落成代码：**不猜父目录、不自动 git init**。
//
// 与 git/svn 的根本差别是**没有"提交"这个参照物**，于是：
//
//   - 身份只能是内容的函数（§3.1 / I7′）：Identify 返回覆盖集合的清单 sha256
//     （决策 D11）。取"覆盖集合"而非"全部文件"是硬要求——否则改一个 PNG
//     就会让覆盖谓词变假，违反 R10 / §9.1.4。
//   - 「哪些文件变了」不能靠 diff 反查（哈希不可反查，ADR-0003 §5），
//     只能与 INDEX.md 里记下的逐文件基线比对（Changed / CoveredBy）。
//
// 三条实测口径写在这里，免得后来者按"看起来应该"改掉：
//
//  1. **状态目录跳过名单**（.git / .svn / .idx）必须与 sourcetest.walkProject 的
//     stateDirs 完全一致。契约拿"独立遍历"当 Files 的事实源，两边不一致会在
//     真实目录上假失败。
//  2. **Size 取 Lstat**：符号链接的体积是链接目标**字符串**的字节数，
//     os.Stat 会跟随链接、算成目标文件的大小（TESTING §4.0 实测 17 vs 18）。
//  3. **符号链接按 blob 语义**：摘要与 Read 的对照物都是 os.Readlink 的结果，
//     不是目标文件的内容——git 的 blob 存的就是链接目标。
//
// 本包**零第三方依赖、零子进程**：它就是一个目录遍历器。
package dirsrc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/HosheaLi/idx/internal/source"
)

// Filter 决定一个候选文件是否属于覆盖集合。
//
// 为什么是函数类型而不是接口：覆盖规则由 coverage 包持有，而 coverage 已经
// import source（要 FileMeta）——反向 import 就是循环。注入一个判定函数既解环，
// 又不用把规则复制一份（两份规则必然漂移）。决策 D12。
type Filter func(source.FileMeta) bool

// stateDirs 是遍历时**整体跳过**的目录：它们属于 backend 的状态/元数据，
// 不是被索引的内容（ARCHITECTURE §9.1）。
//
// ⚠️ 必须与 internal/source/sourcetest 的 stateDirs 完全一致。那份是套件的
// 独立事实源（walkProject），这份是实现的跳过名单——两处不一致时，"Files 与
// 文件系统遍历一致"这条契约会在真实目录上假失败，而错的那一方无从分辨。
var stateDirs = map[string]bool{".git": true, ".svn": true, ".idx": true}

// Repo 是一个无版本控制的数据源。
//
// 它本身**不持有任何缓存**：每次调用都重新遍历（缓存是 §3.2 自建 stat 缓存的
// 职责，它有自己的"只用于证伪"规则，混进来会让那套规则失效）。
type Repo struct {
	// root 是项目根的**物理路径**（符号链接已解析）。
	//
	// 调用方拿它拼 `<root>/.idx`（§2.1）与 `<root>/INDEX.md`；不解析的话
	// macOS 上 /var/... 与 /private/var/... 会被当成两个不同的项目根
	// （TESTING §4.1 踩过同类边界失配）。
	root string

	// filter 是覆盖规则。为 nil 表示"全部候选都算覆盖"。
	// 它**只作用于 Identify**——Files 返回候选、Changed 是工作区谓词，
	// 两者都不做覆盖集合过滤（§3.0 / §9.1.4）。
	filter Filter
}

var _ source.Source = (*Repo)(nil)

// Open 打开一个无版本控制的项目根。filter 为 nil 表示"全部候选都算覆盖"。
//
// 它不检查 .git/.svn 是否存在：**没有 VCS 是正常场景，不是错误**
// （PRD §8 第一行）。backend 的选择是上层的事（§3.0.1 的探测顺序）。
func Open(root string, filter Filter) (*Repo, error) {
	if root == "" {
		return nil, errors.New("dir backend 的项目根为空")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("解析项目根 %s 失败: %w", root, err)
	}
	// EvalSymlinks 解析的是**根路径本身**，不深入树内——树内的符号链接必须
	// 保持链接语义（blob 语义），跟随它们会把"链接"和"文件"混为一谈。
	phys, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("项目根 %s 不可用: %w", root, err)
	}
	info, err := os.Stat(phys)
	if err != nil {
		return nil, fmt.Errorf("取项目根 %s 的信息失败: %w", phys, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("项目根 %s 不是目录", phys)
	}
	return &Repo{root: phys, filter: filter}, nil
}

// Kind 恒为 source.KindDir。
func (r *Repo) Kind() source.Kind { return source.KindDir }

// Root 返回项目根（物理路径，符号链接已解析）。
func (r *Repo) Root() string { return r.root }

// StateDir 返回 `<root>/.idx`（§2.1 的 dir 行）。
//
// 它**不创建目录**：status / read 是只读命令，算一个路径不该在用户的项目里
// 留下东西（与 gitrepo.StateDir 同一条纪律）。
//
// 它是项目根下的**可见目录**，这是无 VCS 场景的必然代价（§2.1）；
// `idx init` 会在存在 .gitignore 时追加一行，那不属于 M1.5。
func (r *Repo) StateDir() string { return filepath.Join(r.root, ".idx") }

// Manifest 从一次**已经求值过**的枚举结果算清单 sha256（dir 的 src_id，决策 D13）。
//
// 规范形式（I7′：任何副本上都能独立重算；M1.5 §3.1 逐字节冻结）：
//
//	files 按 Path 的字节序排序，逐条拼 "len(path):path\x00digest\n"，
//	对整体取 sha256，小写十六进制。
//
// 长度前缀是**字节数**，且是必需的：路径里可以含 \n 与制表符，只有长度前缀
// 能让拼接自描述（没有它，解析方只能靠猜边界）。摘要用 Files 给出的那个。
//
// 入参不被改写（D13 的调用方还要用同一份枚举结果去填 Baselines）；
// 同一条记录重复出现不在契约里——Files 的路径天然唯一。
func Manifest(files []source.FileMeta) string {
	sorted := make([]source.FileMeta, len(files))
	copy(sorted, files)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })

	h := sha256.New()
	for _, f := range sorted {
		h.Write([]byte(strconv.Itoa(len(f.Path))))
		h.Write([]byte{':'})
		h.Write([]byte(f.Path))
		h.Write([]byte{0})
		h.Write([]byte(f.Digest))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Identify 返回 Manifest(Files 中 filter 通过的那些)。
//
// filter 为 nil → 全部候选。**这是唯一应用 filter 的地方**：身份必须是
// *覆盖集合*的函数（D11），而 Files/Changed 分别是"候选"与"工作区谓词"，
// 都不做覆盖集合过滤。
func (r *Repo) Identify(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	metas, err := r.enumerate(ctx)
	if err != nil {
		return "", fmt.Errorf("枚举项目文件失败: %w", err)
	}
	return Manifest(r.filtered(metas)), nil
}

// Files 遍历工作区，返回全部候选（`/` 分隔的相对路径、Lstat 体积、内容 sha256）。
//
// `rev` **一律忽略**：dir 没有历史（§3.0 表：svn/dir 遍历工作副本）。这里不报错
// ——"dir 下用了 --rev"（PRD §8，exit 2）是 cmd 层的判定（§3.0.1），
// 接口层拒绝会让契约里"同一状态换 rev 给同一集合"那条无从断言。
//
// 它**不做**白名单/体积/二进制过滤：那些是 §9.1 的覆盖集合规则，属于上层
// （coverage 包）。这里返回的是"候选"——一个有确定口径、可被独立复核的集合。
func (r *Repo) Files(ctx context.Context, rev string) ([]source.FileMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return r.enumerate(ctx)
}

// Changed 返回相对**记录的**快照变化的路径（工作区谓词）。
//
// 三类都算（`idx.Baselines` 与当前摘要逐条比对）：
//
//	内容变了        两边都有、摘要不同（按**基线长度**比前缀，见 baselineMatches——
//	                条目头只有 12 位，拿它跟 64 位 sha256 全等比会全部误报）
//	新增（无基线）  当前有、Baselines 里没有——它不属于任何提交，sync 覆盖不到，
//	                上层据此报 MISSING 而非 STALE（§3.5 / Dir 下全部文件都是候选）
//	删除（有基线）  Baselines 里有、当前枚举不到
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

	metas, err := r.enumerate(ctx)
	if err != nil {
		return nil, fmt.Errorf("枚举项目文件失败: %w", err)
	}
	current := make(map[string]string, len(metas))
	for _, m := range metas {
		current[m.Path] = m.Digest
	}

	var changed []string
	for path, base := range idx.Baselines {
		// `!ok` = 有基线但当前枚举不到 → 被删了，算变化。
		// 其余交给 baselineMatches：它按**基线的长度**比前缀，并拒绝空基线。
		cur, ok := current[path]
		if !ok || !baselineMatches(cur, base) {
			changed = append(changed, path)
		}
	}
	for path := range current {
		if _, ok := idx.Baselines[path]; !ok {
			changed = append(changed, path)
		}
	}
	sort.Strings(changed)
	return changed, nil
}

// CoveredBy 报告记录的快照是否覆盖"最后一次定稿的状态"——**门禁用的谓词**。
//
// dir 没有"提交"概念（§3.4），所以它退化为「`covered` 内的摘要是否都没变」：
// 改了集合内的文件就返回 false。`covered` 取全部文件时等价于 Changed，
// 但**只在集合内求值**是硬要求（§9.1.4）——否则改一个 PNG 就阻断提交，
// 直接违反 R10 的验收。
//
// 它只读取 `covered` 里的路径，不整树重新哈希：谓词的语义范围就是覆盖集合，
// 集合外的东西读得再多也不影响结论（代价差一个量级，见 §3.0 表的 dir 行）。
func (r *Repo) CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if idx.ID == "" {
		return false, errors.New("记录的快照没有 src_id，无法判定覆盖关系（标记损坏？）")
	}
	// 空覆盖集合不是「无事发生」，而是「无法判定」：上层映射为 exit 2
	// （PRD §8：覆盖集合为空不报 CLEAN）。
	if len(covered) == 0 {
		return false, errors.New("覆盖集合为空，无法判定覆盖关系")
	}

	for _, path := range covered {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		base, ok := idx.Baselines[path]
		// 没有基线（新增）或基线为空/非法（§3.3 判为已变）→ 没覆盖。
		// 空基线在**读盘前**短路：baselineMatches 对空基线同样返回 false，
		// 但先读盘会把"标记坏了"变成一次多余的 IO（甚至一次不可读报错）。
		if !ok || base == "" {
			return false, nil
		}
		cur, err := r.digestOfPath(ctx, path)
		if err != nil {
			return false, err
		}
		// 按**基线的长度**比前缀（见 baselineMatches）：逐位全等会让 12 位基线与
		// 64 位 sha256 永远不相等 → dir 上刚 build 完 verify 就 exit 1。
		if !baselineMatches(cur, base) {
			// 集合内被删（cur == ""）也算不一致。
			return false, nil
		}
	}
	return true, nil
}

// Read 读取工作区中 path 的内容（dir 没有历史，rev 一律忽略）。
//
// 契约（TESTING §4.0）：**Files 返回的每个路径都能 Read 成功**。所以
//   - 不存在的路径 → 报错，**绝不返回空内容**：空内容会被上游当成一个合法的
//     空文件，于是"读不到"变成"读到空的"，静默错下去；
//   - 目录/非普通文件 → 报错（Files 也不会把它们列进来）；
//   - 符号链接 → 返回**链接目标本身**，与 Files 的摘要同源（blob 语义）。
func (r *Repo) Read(ctx context.Context, rev, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	abs, err := r.absPath(path)
	if err != nil {
		return nil, err
	}
	// Lstat 而不是 Stat：Stat 会跟随符号链接、返回目标文件的内容，
	// 与 Files 的 blob 语义直接矛盾（契约会当场抓到）。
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
		// FIFO / socket / 设备文件：对 FIFO 调 ReadFile 会**永远阻塞**，
		// 报错比把调用方挂死好（PRD §8 的"不可读 → UNVERIFIABLE"）。
		return nil, fmt.Errorf("%s 不是普通文件（%s），dir backend 读不出内容", path, info.Mode().Type())
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return b, nil
}

// enumerate 遍历工作区，返回**全部候选**（未过滤，已按 Path 排序）。
//
// 所有需要看文件内容的公开方法都走这里，于是三条纪律只有一处实现：
// 状态目录跳过、Lstat 体积、符号链接 blob 语义。
func (r *Repo) enumerate(ctx context.Context) ([]source.FileMeta, error) {
	metas := make([]source.FileMeta, 0, 128)
	err := filepath.WalkDir(r.root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			// 目录不可读 / 条目 stat 失败：**报错，不跳过**。跳过会让清单哈希
			// 不可重算，I7′ 当场失效（PRD §8 的 dir 行）。
			return fmt.Errorf("遍历 %s 失败: %w", p, walkErr)
		}
		// 每个条目都查一次取消：这些调用跑在 pre-commit 的提交路径上，
		// 一个 6.8k 文件的项目遍历到一半被打断也不该继续跑完。
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if p != r.root && stateDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(r.root, p)
		if err != nil {
			return fmt.Errorf("计算 %s 的相对路径失败: %w", p, err)
		}
		meta, err := fileMetaOf(p, filepath.ToSlash(rel), d)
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

// filtered 应用覆盖规则。filter 为 nil 时**原样返回**（调用方视为只读）。
func (r *Repo) filtered(metas []source.FileMeta) []source.FileMeta {
	if r.filter == nil {
		return metas
	}
	out := make([]source.FileMeta, 0, len(metas))
	for _, m := range metas {
		if r.filter(m) {
			out = append(out, m)
		}
	}
	return out
}

// digestOfPath 求单个路径的当前摘要（符号链接走 blob 语义）。
//
// 路径不存在 → 返回空串且不报错：调用方（CoveredBy）按"集合内被删了"处理，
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
// 绝对路径、`..` 逃逸、空串全部报错（PRD §8：请求的路径不在项目中 → 报错）。
// 用 filepath.IsLocal 的纯词法判定——**不解析符号链接**，跟随链接会破坏
// Read 的 blob 语义（`link.go -> ../../etc/passwd` 这类条目必须按链接本身读）。
func (r *Repo) absPath(path string) (string, error) {
	if path == "" {
		return "", errors.New("路径为空")
	}
	local := filepath.FromSlash(path)
	if !filepath.IsLocal(local) {
		return "", fmt.Errorf("路径 %q 不在项目内（dir backend 只接受项目内的相对路径）", path)
	}
	return filepath.Join(r.root, local), nil
}

// baselineMatches 报告当前摘要是否与 INDEX.md 里的基线**同源**——按基线的长度比前缀。
//
// 两侧形态不同是设计如此，不是缺陷：INDEX.md 的条目头只有 **12 位十六进制**
// （§3.3：+13 字节/条目的可移植基线），而 dir 的 Files 给出的是完整内容 sha256
// （64 位）。逐位全等会让 dir 上**刚 build 完**的索引立刻被判 STALE，
// 而两侧打印的 src_id 一模一样——CLI 层的表现就是 `idx verify` 无端 exit 1（实测）。
// 口径与 internal/statcache 的 digestMatches 完全一致：这条规则只该有一份写法，
// 两处实现漂移的表现是"缓存说没变、谓词说变了"。
//
// 两个边界都是承重的：
//   - baseline == ""（条目摘要缺失/非法）→ **判为已变**（§3.3）。不能因为
//     "空前缀恒等于任何串"而放行，那是把"读不回来的基线"当成"没变"。
//   - baseline 比当前摘要长 → 形态不对，判为已变（顺带避免切片越界 panic）。
func baselineMatches(current, baseline string) bool {
	if baseline == "" {
		return false
	}
	if len(baseline) > len(current) {
		return false
	}
	return current[:len(baseline)] == baseline
}

// fileMetaOf 由一次 Lstat 得出体积与摘要。
//
// 三个分支的判据都来自实测，不是"看起来应该"：
//   - d.Info() 是 **lstat** 语义（WalkDir 的 DirEntry 不跟随符号链接），
//     所以符号链接的体积天然就是链接目标字符串的字节数；
//   - 摘要对链接取 os.Readlink 的结果（git blob 语义）；
//   - 非普通文件（FIFO/socket/设备）**直接报错**：对 FIFO 调 ReadFile 会永久阻塞。
func fileMetaOf(abs, rel string, d fs.DirEntry) (source.FileMeta, error) {
	info, err := d.Info()
	if err != nil {
		return source.FileMeta{}, fmt.Errorf("取 %s 的信息失败: %w", rel, err)
	}
	digest, err := digestOf(abs, info, rel)
	if err != nil {
		return source.FileMeta{}, err
	}
	return source.FileMeta{Path: rel, Size: info.Size(), Digest: digest}, nil
}

// digestOf 是候选文件摘要的**唯一**实现：Files 与 CoveredBy 必须同源，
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
		return "", fmt.Errorf("%s 不是普通文件（%s），dir backend 无法为它算内容摘要", rel, info.Mode().Type())
	}
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败（dir backend 下不可读文件必须报错，不得静默跳过）: %w", rel, err)
	}
	return hashBytes(b), nil
}

// hashBytes 是 dir/svn 的摘要算法：内容 sha256，小写十六进制（§3.0 的 FileMeta 注）。
func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
