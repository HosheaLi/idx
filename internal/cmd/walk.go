package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/statcache"
)

// worktreeInput 求值 L2（ARCHITECTURE §3.2 / §9.1.3.1）：遍历工作区，
// 用自建 stat 缓存决定"要不要重新哈希"。
//
// **不调 git diff**——那正是自建缓存存在的理由：`git clone` 之后工作区 mtime 与
// `.git/index` 相等，git 判定 racy，每次 diff 都要重算内容哈希（实测 447.3ms），
// 而自建缓存冷路径只要 324ms，且它**不写 `.git/index`**（I9：确定性层对仓库只读）。
//
// 它同时是 `dir` backend 将来复用的那条路径：这里已经是后端无关的形态
// （遍历 + 摘要 + 基线比对），换成 dir 只是把 Hash 的算法从 blob sha1 换成 sha256。
func (p *project) worktreeInput() (drift.Input, error) {
	stateDir := p.git.StateDir()
	cache, err := statcache.Open(filepath.Join(stateDir, "stat.tsv"), p.kind)
	if err != nil {
		// 缓存坏了只该变慢，不该让命令失败（§3.2.1）。丢掉它就等于冷路径。
		cache = nil
	}
	granularity, err := statcache.FileSystemMTimeGranularity(p.root)
	if err != nil {
		// 探测失败就按 1 秒保守处理：宁可多哈希，不可漏报——
		// HFS+ 的 mtime 粒度本来就是 1 秒（§3.2.1 的 racy 规则）。
		granularity = time.Second
	}
	now := time.Now()
	baselines := p.doc.Baselines()

	type cand struct {
		meta  source.FileMeta
		abs   string
		mtime int64
	}
	var cands []cand
	root := p.root

	walkErr := filepath.WalkDir(root, func(abs string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, abs)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if rel == "." {
				return nil
			}
			// 按目录规则剪枝。不剪的话会走进 node_modules/ 这类十万级目录，
			// 而"剪枝"这件事必须由覆盖规则的拥有者判定（rules.MatchDir），
			// 不能在 CLI 里复制一份匹配逻辑。
			if p.rules.MatchDir(rel) != "" {
				return fs.SkipDir
			}
			return nil
		}

		info, ierr := d.Info()
		if ierr != nil {
			// stat 不到的文件不收录，**不能**当成"未变"：那是静默漏报。
			return nil
		}
		// 符号链接要收录（它是被跟踪的文件，Read 返回链接目标本身）；
		// WalkDir 不跟随符号链接，所以不会绕成环。
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return nil
		}
		cands = append(cands, cand{
			meta:  source.FileMeta{Path: rel, Size: info.Size()},
			abs:   abs,
			mtime: info.ModTime().UnixNano(),
		})
		return nil
	})
	if walkErr != nil {
		return drift.Input{}, walkErr
	}

	metas := make([]source.FileMeta, len(cands))
	for i, c := range cands {
		metas[i] = c.meta
	}
	// 覆盖集合用**工作区**的候选集求值：L2 问的是"工作区自索引以来改了什么"，
	// 所以未跟踪的新文件也在集合里（它们会进 MISSING，见 §3.5）。
	covered, _ := p.rules.Evaluate(metas)
	inCovered := make(map[string]bool, len(covered))
	for _, c := range covered {
		inCovered[c] = true
	}

	digests := make(map[string]string, len(covered))
	for _, c := range cands {
		if !inCovered[c.meta.Path] {
			continue
		}
		baseline := baselines[c.meta.Path]
		// 四项全等 + 不在 racy 窗口内 → 跳过哈希（这才是要省的那一步）。
		if cache != nil && cache.Unchanged(c.meta.Path, c.meta.Size, c.mtime, baseline, now, granularity) {
			if rec, ok := cache.Lookup(c.meta.Path); ok {
				digests[c.meta.Path] = shortDigest(rec.Digest)
				continue
			}
		}
		d, herr := statcache.Hash(c.abs, p.kind)
		if herr != nil {
			// 读不到内容 → 这个文件无法判定。上抛而不是当作"未变"：
			// 静默跳过会让清单不可重算（I7′ 当场失效，PRD §8）。
			return drift.Input{}, fmt.Errorf("读取 %s 的工作区内容失败: %w", c.meta.Path, herr)
		}
		digests[c.meta.Path] = shortDigest(d)
		if cache != nil {
			cache.Put(statcache.Record{Path: c.meta.Path, Digest: d, Size: c.meta.Size, MTime: c.mtime})
		}
	}
	if cache != nil {
		if err := cache.Save(); err != nil {
			return drift.Input{}, err
		}
	}

	return drift.Input{
		Indexed:    baselines,
		Covered:    covered,
		Digests:    digests,
		Verifiable: p.verifiable,
	}, nil
}
