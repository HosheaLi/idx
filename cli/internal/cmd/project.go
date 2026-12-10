package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/HosheaLi/idx/internal/coverage"
	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/source/dirsrc"
	"github.com/HosheaLi/idx/internal/source/gitrepo"
	"github.com/HosheaLi/idx/internal/source/svnsrc"
)

// project 是一次命令运行的全部装配结果。
//
// 装配与判断分开：这里只把「项目根 / 数据源 / 覆盖规则 / INDEX.md / 前置门结论」
// 凑齐，判断全部委托给 drift 与 coverage（TESTING §2 的分层）。
type project struct {
	root  string         // 项目根（git 下是 --show-toplevel 的物理路径）
	kind  indexfile.Kind // 生效的 backend（--backend > .idx.toml > 现场探测，§3.0.1）
	src   source.Source  // 只读命令只认这个接口
	git   *gitrepo.Repo  // 非 nil 当 backend 是 git（只有 git 有提交级比对）
	svn   *svnsrc.Repo   // 非 nil 当现场探测到 svn（提前打开，根已解析到工作副本根）
	rules coverage.Rules // 生效的覆盖规则（含 cov 指纹）

	hasMarker bool // INDEX.md 存在且解析出标记
	marker    indexfile.Marker
	markerErr error         // 非 nil = 标记损坏（不退化成"没有标记"）
	doc       indexfile.Doc // 条目区（标记损坏时不使用）

	verifiable bool          // src_id 能在本副本上重算（§3.7 探活）
	verdict    drift.Verdict // 前置门结论（§9.2）
}

// openProject 装配一次运行。任何装配失败都返回 error，由调用方映射成 exit 2。
func openProject(ctx context.Context, repoFlag string) (*project, error) {
	dir := repoFlag
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("取当前目录失败: %w", err)
		}
		dir = wd
	}

	p := &project{}
	// ① 现场探测：`.git` → git（root 取 toplevel，从子目录调用也锚定仓库根）。
	//    `dir` 的 root 就是传进来的那个目录本身。
	repo, gitErr := gitrepo.Open(ctx, dir)
	if gitErr == nil {
		p.kind, p.git, p.root = source.KindGit, repo, repo.Root()
	} else {
		switch k := detectKind(dir); k {
		case indexfile.KindGit:
			// "是 git 仓库但打不开"与"这个目录不是 git"对用户的下一步完全不同，
			// 不能合并成一句"失败了"（§3.0.1）。
			return nil, fmt.Errorf("打开 git 仓库 %s 失败: %w", dir, gitErr)
		case indexfile.KindSVN:
			// svn 与 git 一样要**向上锚定到工作副本根**：从子目录调用时，
			// `.svn` 只在 WC 根有一份（SVN 1.7+）。svnsrc.Open 会问 svn 要
			// `wc-root`，这里连根一起收下，避免后面再从子目录算状态目录。
			sr, serr := svnsrc.Open(ctx, dir)
			if serr != nil {
				return nil, serr
			}
			p.kind, p.svn, p.root = k, sr, sr.Root()
		default:
			root, rerr := filepath.EvalSymlinks(dir)
			if rerr != nil {
				return nil, fmt.Errorf("解析目录 %s 失败: %w", dir, rerr)
			}
			p.kind, p.root = k, root
		}
	}

	rules, err := coverage.LoadRules(p.root)
	if err != nil {
		return nil, err
	}
	p.rules = rules

	// ② `.idx.toml` 的 backend 优先于现场探测（§3.0.1）。M1.5 只认 git / dir：
	//    它决定"从哪里枚举"，不改变覆盖集合的语义（所以 backend 不进 cov 指纹）。
	if decl := rules.Backend; decl != "" && decl != p.kind {
		switch decl {
		case indexfile.KindDir:
			p.kind, p.git = indexfile.KindDir, nil
		case indexfile.KindGit:
			return nil, fmt.Errorf("配置声明 backend = git，但现场探测为 %s：不静默按现场 backend 重读（§3.0.1）", p.kind)
		default:
			// svn 与 git 一样"声明的 backend 盖不住现场"：两者的 src_id 语义不同，
			// 混用会给出错误结论。现场探测说是什么就用什么（§3.0.1）。
			return nil, fmt.Errorf("配置声明 backend = %s，但现场探测为 %s：不静默按配置 backend 重读（§3.0.1）", decl, p.kind)
		}
	}

	switch p.kind {
	case indexfile.KindGit:
		p.src = p.git
	case indexfile.KindSVN:
		sr := p.svn
		if sr == nil {
			var serr error
			sr, serr = svnsrc.Open(ctx, p.root)
			if serr != nil {
				return nil, serr
			}
		}
		p.src = sr
	case indexfile.KindDir:
		// 覆盖规则以判定函数注入：dirsrc 不能 import coverage（coverage 已 import
		// source，反向依赖就是循环），而规则只能有一份（决策 D12）。
		// 判定函数与 cachedWalk 的剪枝必须完全一致——两处不一致，清单与条目
		// 描述的就不是同一批文件。
		dr, derr := dirsrc.Open(p.root, p.dirFilter())
		if derr != nil {
			return nil, derr
		}
		p.src = dr
	default:
		return nil, fmt.Errorf("backend %s 尚未实现（当前支持 git 与 dir；svn 排 M3，见 TESTING §5.1）", p.kind)
	}

	if err := p.loadIndex(); err != nil {
		return nil, err
	}

	if p.hasMarker {
		// 身份能不能在本副本上重算（§3.7）：git 要探活那个对象；dir 的清单
		// 永远可重算（它只依赖内容与随项目走的规则），所以恒为 true。
		switch p.kind {
		case indexfile.KindGit:
			ok, err := p.git.HasCommit(ctx, p.marker.SrcID)
			if err != nil {
				return nil, err
			}
			p.verifiable = ok
		default:
			// svn 与 dir 的 src_id 都在本副本上**直接可求值**（修订号 / 清单哈希），
			// 没有"对象是否还在本副本"这个问题——那正是 git 特有的失败模式（§3.7）。
			p.verifiable = true
		}
	}

	p.verdict = drift.Precheck(drift.PrecheckInput{
		MarkerOK:   p.hasMarker,
		Marker:     p.marker,
		MarkerErr:  p.markerErr,
		Detected:   p.kind,
		Cov:        p.rules.Fingerprint(),
		Model:      "", // M1 没有本机配置层（config.toml 属 M2）：该维度不参与判定
		Prompt:     "",
		Verifiable: p.verifiable,
	})
	return p, nil
}

// loadIndex 读并解析 INDEX.md。
//
// 三种情形必须分开：文件不存在 / 没有标记（= 未建立索引）/ 标记损坏。
// 第三种**绝不能**退化成第二种——静默当成"没有标记"会让漂移检测悄悄失效（§4.1）。
func (p *project) loadIndex() error {
	raw, err := os.ReadFile(filepath.Join(p.root, indexFileName))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil // 未建立索引：交给前置门报，不是装配错误
	case err != nil:
		return fmt.Errorf("读取 %s 失败: %w", indexFileName, err)
	}

	doc, perr := indexfile.ParseDoc(raw)
	p.doc = doc
	if perr != nil {
		p.markerErr = perr
		return nil
	}
	p.hasMarker = doc.HasMarker
	p.marker = doc.Marker
	return nil
}

// detectKind 是 §3.0.1 的现场探测（③）：`.git/` → git，`.svn/` → svn，都没有 → dir。
//
// 它**向上找标记**（与 `git rev-parse --show-toplevel` 的锚定语义一致）：
// SVN 1.7+ 只在工作副本根放 `.svn`，从子目录调用时当前目录里没有——只查一层会把
// 子目录误判成 dir，于是 `idx build` 在工作副本子目录里另起一份 INDEX.md/.idx。
//
// `.git` 在 worktree / submodule 里是**文件**，所以用 Lstat 而不是 Stat——
// 那正是 `mkdir -p .git/idx` 报 `Not a directory` 的同一个坑（§2.1）。
func detectKind(dir string) indexfile.Kind {
	for current := dir; ; {
		for _, c := range []struct {
			name string
			kind indexfile.Kind
		}{
			{".git", indexfile.KindGit},
			{".svn", indexfile.KindSVN},
		} {
			if _, err := os.Lstat(filepath.Join(current, c.name)); err == nil {
				return c.kind
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return indexfile.KindDir
		}
		current = parent
	}
}

// snapshot 是「当前状态」的一次求值结果。
//
// 两个 backend 的**求值路径不同**，这是 §9.1.3.1 明确定下的：
//
//	git：L1 = 覆盖谓词（提交↔提交，9.4ms 不随规模变）；digests 免费来自 ls-tree
//	dir：L1 = 摘要全量比对（热 122ms / 冷 324ms）；没有提交可 diff
type snapshot struct {
	head     string            // 当前状态标识（git: HEAD sha；dir: 当前清单 sha256）
	covered  []string          // 覆盖集合（结构层求值后，已排序）
	excluded coverage.Excluded // 被排除者，按原因分桶（§9.1.2）
	digests  map[string]string // 路径 → 当前内容摘要前 12 位
	changed  []string          // src_id → head 的提交级变化路径（仅 git）
	files    []source.FileMeta // 本次求值用到的候选集（dir 用它算清单，D13）

	// submodules 是 gitlink 路径（M5 的 G2）。非 git backend 恒空——
	// 它们不进覆盖集合（内容不在本仓库），但要能被报出来。
	submodules []string
}

// snapshot 求值当前状态。它是 status / verify / read 的公共前置。
func (p *project) snapshot(ctx context.Context) (*snapshot, error) {
	s, err := p.snapshotCoverage(ctx)
	if err != nil {
		return nil, err
	}

	switch p.kind {
	case indexfile.KindGit:
		// ⚠️ **Files 的 rev 必须是当前状态（HEAD）**，不是 src_id：否则「本次提交新增、
		// 索引里还没有」的文件根本不在集合里，MISSING 恒为空（§9.1）。
		head, err := p.src.Identify(ctx)
		if err != nil {
			return nil, err
		}
		s.head = head

		// 覆盖谓词的变化清单：提交↔提交。用内容比对（diff）而不是提交列表比对——
		// 后者在「改了又改回」时会误报（§3.7）。
		changed, err := p.git.ChangedBetween(ctx, p.marker.SrcID, head)
		if err != nil {
			return nil, err
		}
		s.changed = changed
	case indexfile.KindSVN:
		// svn：当前状态 = 工作副本的修订（`svnversion` 的最大值）。
		//
		// ⚠️ `changed` **留空**，这不是遗漏：svnsrc 的 `Files(Current)` 对本地改动过的
		// 文件读的是仓库里的 **pristine（base revision）内容**——所以"提交之间变了什么"
		// 已经在摘要比对里现形（基线与 pristine 摘要不同 → STALE），不需要再跑一次
		// `svn diff --summarize`。未提交的改动**不由 L1 负责**，它在 `--worktree`（L2）里。
		//
		// 换句话说：svn 的 L1 是**快照**语义（与 git 同构），不是 dir 那种"工作区摘要比对"。
		// 把这两者接反就是把工作区谓词接到 L1 上，而门禁一旦接上它就是 §3.4 的死锁。
		head, herr := p.src.Identify(ctx)
		if herr != nil {
			return nil, herr
		}
		s.head = head
	default:
		// dir：当前状态 = 覆盖集合的清单哈希，**从这一次已经枚举过的结果算**
		// （决策 D13：再走一遍工作区会让热路径翻倍，300ms 门槛当场不可达）。
		s.head = dirsrc.Manifest(coveredFiles(s))
	}
	return s, nil
}

// snapshotCoverage 只求覆盖集合、排除分类与当前摘要，**不查状态标识、不比提交**。
//
// `status --worktree` 用它：L2 的结论全部来自工作区遍历，提交级的
// `rev-parse` + `diff --name-only` 是白花的钱——实测这两条占 L1 成本的三分之一，
// 而 PRD R4 给 L2 热路径的门槛正是 150ms。
//
// **dir 也走它**（决策 D14）：dir 的 L1 本身就是"摘要全量比对"，而 `src.Files`
// 每次都要重算 sha256（没有缓存）→ 冷路径永远跑，热路径门槛不可达。
// 这里走的是自建 stat 缓存的那条遍历（§3.2）。
func (p *project) snapshotCoverage(ctx context.Context) (*snapshot, error) {
	return p.snapshotCoverageAt(ctx, source.Current)
}

// snapshotCoverageAt 是 snapshotCoverage 的 rev 版本（`sync --rev R` / `build --rev R`）。
//
// git 下 rev 决定"在哪个提交上枚举"：`Files(rev)` 的摘要就是那个提交的内容摘要，
// 而条目头记的基线必须是**目标状态**的（§3.3）。dir 忽略 rev（D15）。
func (p *project) snapshotCoverageAt(ctx context.Context, rev string) (*snapshot, error) {
	if p.kind == indexfile.KindDir {
		w, err := p.cachedWalk()
		if err != nil {
			return nil, err
		}
		return w.snapshot(), nil
	}

	files, err := p.src.Files(ctx, rev)
	if err != nil {
		return nil, err
	}
	covered, excluded := p.rules.Evaluate(files)

	s := &snapshot{
		covered:  covered,
		excluded: excluded,
		digests:  make(map[string]string, len(files)),
		files:    files,
	}
	// 可选能力：只有 git 实现了 Submoduler（dir/svn 没有 gitlink 概念）。
	if sm, ok := p.src.(source.Submoduler); ok {
		subs, serr := sm.Submodules(ctx, rev)
		if serr != nil {
			return nil, serr
		}
		s.submodules = subs
	}
	for _, f := range files {
		if d := shortDigest(f.Digest); d != "" {
			s.digests[f.Path] = d
		}
	}
	return s, nil
}

// stateWord 是头行里"当前状态"那个词（决策 D16）：
// git 是 `HEAD`，dir 没有提交可言 → `当前清单`。
//
// §1.1 的头行模板是在只有 git 时写的；在无版本控制的目录里打 `未覆盖 HEAD`
// 是个**错的标签**——读者会去找一个不存在的 HEAD。模板结构不变，只换这个词。
func (p *project) stateWord() string {
	switch p.kind {
	case indexfile.KindDir:
		return "当前清单"
	case indexfile.KindSVN:
		// svn 没有 git 那种"HEAD"（仓库最新）与工作副本之分：索引断言的是
		// **工作副本的修订**。打 `未覆盖 HEAD` 会把读者指向一个不存在的概念。
		return "工作副本"
	}
	return "HEAD"
}

// coverPointClause 渲染裁决行里的"覆盖点"括号：`（索引建于 <src_id>）`；
// 现场的状态标识与它不同时补 `，当前 <stateWord> <head>`。
//
// **为什么不能写 `覆盖 HEAD（<src_id>）`**（2026-10-15 修，冻结修订 R-8）：
// `<src_id>` 是**索引的建点**，不是 HEAD——而写入 `INDEX.md` 的那次提交本身就会让
// HEAD 前进一格。于是干净索引的裁决行说"覆盖 HEAD（75104703…）"，`git rev-parse HEAD`
// 却是 509ae47f：一行**字面撒谎**的总结，读者得自己写一段解释（真机审查里就这么发生了）。
// 补上现场标识后"索引落后多少"一眼可见，而它**不新增任何子进程**——`s.head` 是
// snapshot 里为了覆盖谓词已经算好的那一个。
//
// 两者相同时不带后半句：常见情形（索引就建在当前状态上）不多出任何字节。
func coverPointClause(p *project, s *snapshot) string {
	if s.head == "" || s.head == p.marker.SrcID {
		return "（索引建于 " + p.marker.SrcID + "）"
	}
	return fmt.Sprintf("（索引建于 %s，当前 %s %s）", p.marker.SrcID, p.stateWord(), s.head)
}

// coveredFiles 从一次求值结果里取出覆盖集合内、且摘要完整的候选，
// 顺序与覆盖集合一致（已排序）。dir 的清单必须建立在**同一个**求值结果上，
// 否则清单与覆盖集合可能来自两次不同的遍历（D13）。
func coveredFiles(s *snapshot) []source.FileMeta {
	byPath := make(map[string]source.FileMeta, len(s.files))
	for _, f := range s.files {
		byPath[f.Path] = f
	}
	out := make([]source.FileMeta, 0, len(s.covered))
	for _, c := range s.covered {
		if f, ok := byPath[c]; ok {
			out = append(out, f)
		}
	}
	return out
}

// baseInput 组装 L1 的分类输入。digest 用的是 HEAD 的内容摘要，
// 因此「人工改坏条目摘要」也会被判为已变（§3.3）。
func (p *project) baseInput(s *snapshot) drift.Input {
	_, baselines := p.resolveEntries(s.covered)
	return drift.Input{
		Indexed:    baselines,
		Covered:    s.covered,
		Digests:    s.digests,
		Changed:    s.changed,
		Verifiable: p.verifiable,
	}
}

// resolveEntries 把 INDEX.md 的条目整理成「路径 → 条目」与「路径 → 基线」两张表，
// 并在这里落地 §4.1.1 的兜底规则（indexfile 拿不到覆盖集合，这条只能由调用方做）：
//
//	条目头解析出的 Path 不在覆盖集合里，而整行 HeaderPath **在**覆盖集合里
//	→ 以整行为路径。那说明末段那个"12 hex"其实是路径的一部分，不是摘要
//	  （唯一歧义：路径含空格、末段恰好是 12 位小写 hex；真实语料 0 例）。
//
// **两个条件缺一不可。** 只看"Path 不在覆盖集合里"会把真被删掉的文件
// （摘要是合法的，Path 当然也不在覆盖集合里）也改成整行，于是 ORPHAN 会打出
// `src/old.go 1a2b3c4d5e0a` 这种假路径——兜底反而制造了新的可见异常。
func (p *project) resolveEntries(covered []string) (map[string]indexfile.Entry, map[string]string) {
	inCovered := make(map[string]struct{}, len(covered))
	for _, c := range covered {
		inCovered[c] = struct{}{}
	}

	entries := make(map[string]indexfile.Entry, len(p.doc.Entries))
	baselines := make(map[string]string, len(p.doc.Entries))
	for _, e := range p.doc.Entries {
		rel := e.Path
		if _, ok := inCovered[rel]; !ok {
			if hp := e.HeaderPath(); hp != rel {
				if _, ok := inCovered[hp]; ok {
					rel = hp
				}
			}
		}
		if _, dup := entries[rel]; dup {
			continue // 重复条目取第一个，与 indexfile.Find 的口径一致
		}
		entries[rel] = e
		// 摘要缺失或非法时基线是 ""：drift 据此判"已变"并计入 DIGEST_MISSING（§3.3）。
		if e.DigestOK {
			baselines[rel] = e.Digest
		} else {
			baselines[rel] = ""
		}
	}
	return entries, baselines
}

// shortDigest 取摘要前 12 位：条目头里记的就是 12 个十六进制字符（§3.3）。
//
// git 的 blob sha1 是 40 位，比基线长，必须截断后才能比；截断不引入新风险——
// 基线本身就只有 48 位（500 文件的生日碰撞概率 ≈4.4×10⁻¹⁰）。
func shortDigest(d string) string {
	if len(d) > 12 {
		return d[:12]
	}
	return d
}
