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
	"github.com/HosheaLi/idx/internal/source/gitrepo"
)

// project 是一次命令运行的全部装配结果。
//
// 装配与判断分开：这里只把「项目根 / 数据源 / 覆盖规则 / INDEX.md / 前置门结论」
// 凑齐，判断全部委托给 drift 与 coverage（TESTING §2 的分层）。
type project struct {
	root  string         // 项目根（git 下是 --show-toplevel 的物理路径）
	kind  indexfile.Kind // 现场探测到的 backend
	src   source.Source  // 只读命令只认这个接口
	git   *gitrepo.Repo  // 非 nil：M1 只实现 git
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
	repo, gitErr := gitrepo.Open(ctx, dir)
	if gitErr == nil {
		p.kind = source.KindGit
		p.git = repo
		p.src = repo
		p.root = repo.Root()
	} else {
		// 现场探测决定错误语义（§3.0.1）：是"git 仓库但打不开"，
		// 还是"这个目录本来就不是 git"（dir backend，排 M1.5）。
		// 两者对用户的下一步完全不同，不能合并成一句"失败了"。
		switch k := detectKind(dir); k {
		case indexfile.KindGit:
			return nil, fmt.Errorf("打开 git 仓库 %s 失败: %w", dir, gitErr)
		default:
			return nil, fmt.Errorf(
				"backend 为 %s，M1 尚未实现（当前只支持 git；无版本控制的目录排 M1.5，见 TESTING §5.1）", k)
		}
	}

	rules, err := coverage.LoadRules(p.root)
	if err != nil {
		return nil, err
	}
	p.rules = rules

	if err := p.loadIndex(); err != nil {
		return nil, err
	}

	if p.hasMarker {
		ok, err := p.git.HasCommit(ctx, p.marker.SrcID)
		if err != nil {
			return nil, err
		}
		p.verifiable = ok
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
// `.git` 在 worktree / submodule 里是**文件**，所以用 Lstat 而不是 Stat——
// 那正是 `mkdir -p .git/idx` 报 `Not a directory` 的同一个坑（§2.1）。
func detectKind(dir string) indexfile.Kind {
	for _, c := range []struct {
		name string
		kind indexfile.Kind
	}{
		{".git", indexfile.KindGit},
		{".svn", indexfile.KindSVN},
	} {
		if _, err := os.Lstat(filepath.Join(dir, c.name)); err == nil {
			return c.kind
		}
	}
	return indexfile.KindDir
}

// snapshot 是「当前状态」的一次求值结果（L1：提交↔提交，**不碰工作区**）。
type snapshot struct {
	head     string            // 当前状态标识（git: HEAD）
	covered  []string          // 覆盖集合（结构层求值后，已排序）
	excluded coverage.Excluded // 被排除者，按原因分桶（§9.1.2）
	digests  map[string]string // 路径 → 当前内容摘要前 12 位
	changed  []string          // src_id → head 的提交级变化路径
}

// snapshot 求值 L1。它是 status / verify / read 的公共前置。
//
// ⚠️ **Files 的 rev 必须是当前状态（HEAD）**，不是 src_id：否则「本次提交新增、
// 索引里还没有」的文件根本不在集合里，MISSING 恒为空（§9.1）。
func (p *project) snapshot(ctx context.Context) (*snapshot, error) {
	s, err := p.snapshotCoverage(ctx)
	if err != nil {
		return nil, err
	}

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
	return s, nil
}

// snapshotCoverage 只求覆盖集合与排除分类，**不查 HEAD、不比 diff**。
//
// `status --worktree` 用它：L2 的结论全部来自工作区遍历，提交级的
// `rev-parse` + `diff --name-only` 是白花的钱——实测这两条占 L1 成本的三分之一，
// 而 PRD R4 给 L2 热路径的门槛正是 150ms。
func (p *project) snapshotCoverage(ctx context.Context) (*snapshot, error) {
	files, err := p.src.Files(ctx, source.Current)
	if err != nil {
		return nil, err
	}
	covered, excluded := p.rules.Evaluate(files)

	s := &snapshot{
		covered:  covered,
		excluded: excluded,
		digests:  make(map[string]string, len(files)),
	}
	for _, f := range files {
		if d := shortDigest(f.Digest); d != "" {
			s.digests[f.Path] = d
		}
	}
	return s, nil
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
