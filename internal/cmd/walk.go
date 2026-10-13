package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/HosheaLi/idx/internal/coverage"
	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/statcache"
)

// walkResult 是一次「遍历工作区 + 求摘要 + 求覆盖集合」的结果。
type walkResult struct {
	covered  []string
	excluded coverage.Excluded
	digests  map[string]string // 路径 → 摘要前 12 位
	files    []source.FileMeta // 覆盖集合内的候选（含完整摘要），dir 的清单复用它（D13）
}

func (w *walkResult) snapshot() *snapshot {
	return &snapshot{
		covered:  w.covered,
		excluded: w.excluded,
		digests:  w.digests,
		files:    w.files,
	}
}

// cachedWalk 遍历工作区求值覆盖集合与当前摘要（ARCHITECTURE §3.2 / §9.1.3.1）。
//
// 两条消费者：dir 的 L1（决策 D14）与 git 的 `status --worktree`（L2）。
// 它也是**不调 git diff** 的那条路——那正是自建缓存存在的理由：clone 之后工作区
// mtime 与 `.git/index` 相等，git 判定 racy，每次 diff 都要重算内容哈希（实测
// 447.3ms），而自建缓存冷路径只要 324ms，且**不写 `.git/index`**（I9）。
func (p *project) cachedWalk() (*walkResult, error) {
	stateDir := p.stateDir()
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
	// 这里用**原始**的条目基线就够：缓存查表只需要"有没有可比的基线"，
	// 而 §4.1.1 的兜底（整行才是一条路径）要拿覆盖集合求值——那一步在
	// worktreeInput / baseInput 里做。查不到基线只会让缓存不命中（重新哈希），
	// 不会给出错误结论（§3.2.1：缓存只用于证伪）。
	baselines := p.doc.Baselines()

	type cand struct {
		meta  source.FileMeta
		abs   string
		mtime int64
	}
	var cands []cand
	root := p.root
	statePrefix := p.stateDirPrefix()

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
			// 物理状态目录必须显式剪掉（§9.1：只靠后缀白名单会出事的自漂移）。
			if underStateDir(rel, statePrefix) {
				return fs.SkipDir
			}
			// 其余按**目录规则**剪枝：VCS 元数据（`.git/` `.svn/` `.hg/`）与
			// node_modules/ 这类都在内置规则里，所以这里不另抄一份目录名清单
			// ——两份清单必然漂移，而漂移的表现是"同一个目录在两处给出不同的集合"。
			if p.rules.MatchDir(rel) != "" {
				return fs.SkipDir
			}
			return nil
		}

		info, ierr := d.Info()
		if ierr != nil {
			// stat 不到的文件**不能**当成"未变"：那是静默漏报。
			// PRD §8 对 dir 的要求更硬：跳过会让清单哈希不可重算（I7′ 当场失效）。
			return fmt.Errorf("无法读取 %s 的文件信息: %w", rel, ierr)
		}
		// 符号链接要收录（它是被跟踪的文件，Read 返回链接目标本身）；
		// WalkDir 不跟随符号链接，所以不会绕成环。
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			// FIFO / socket / 设备节点：不是可索引的内容，但**不能静默跳过**——
			// 静默跳过会让"我没看到它"与"它不存在"变得无法区分（§9.1.2 的可见性原则），
			// 而且 dirsrc 在同一批文件上会报错：两处口径不一致，清单与条目描述的
			// 就不是同一批文件。更不能去读它：`os.ReadFile` 对 FIFO **永久阻塞**，
			// 那是把用户的命令挂死。
			return fmt.Errorf("%s 不是普通文件（%s）：请用 .idx.toml 的 exclude 把它排除，或移出项目",
				rel, info.Mode().Type())
		}
		cands = append(cands, cand{
			meta:  source.FileMeta{Path: rel, Size: info.Size()},
			abs:   abs,
			mtime: info.ModTime().UnixNano(),
		})
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}

	metas := make([]source.FileMeta, len(cands))
	for i, c := range cands {
		metas[i] = c.meta
	}
	// 覆盖集合用**工作区**的候选集求值：这里的消费者问的都是"工作区现在是什么样"
	// （dir 的 L1 / git 的 L2），所以未跟踪的新文件也在集合里（它们进 MISSING，§3.5）。
	covered, excluded := p.rules.Evaluate(metas)
	inCovered := make(map[string]bool, len(covered))
	for _, c := range covered {
		inCovered[c] = true
	}

	w := &walkResult{
		covered:  covered,
		excluded: excluded,
		digests:  make(map[string]string, len(covered)),
		files:    make([]source.FileMeta, 0, len(covered)),
	}
	for _, c := range cands {
		if !inCovered[c.meta.Path] {
			continue
		}
		d := ""
		baseline := baselines[c.meta.Path]
		// 四项全等 + 不在 racy 窗口内 → 跳过哈希（这才是要省的那一步）。
		if cache != nil && cache.Unchanged(c.meta.Path, c.meta.Size, c.mtime, baseline, now, granularity) {
			if rec, ok := cache.Lookup(c.meta.Path); ok {
				d = rec.Digest
			}
		}
		if d == "" {
			var herr error
			d, herr = statcache.Hash(c.abs, p.kind)
			if herr != nil {
				// 读不到内容 → 这个文件无法判定。上抛而不是当作"未变"：
				// 静默跳过会让清单不可重算（I7′ 当场失效，PRD §8）。
				return nil, fmt.Errorf("读取 %s 的工作区内容失败: %w", c.meta.Path, herr)
			}
			if cache != nil {
				cache.Put(statcache.Record{Path: c.meta.Path, Digest: d, Size: c.meta.Size, MTime: c.mtime})
			}
		}
		w.digests[c.meta.Path] = shortDigest(d)
		w.files = append(w.files, source.FileMeta{Path: c.meta.Path, Size: c.meta.Size, Digest: d})
	}
	if cache != nil {
		if err := cache.Save(); err != nil {
			return nil, err
		}
	}
	return w, nil
}

// worktreeInput 组装 L2 的分类输入（git 的 `status --worktree`）。
func (p *project) worktreeInput() (drift.Input, error) {
	w, err := p.cachedWalk()
	if err != nil {
		return drift.Input{}, err
	}
	_, baselines := p.resolveEntries(w.covered)
	return drift.Input{
		Indexed:    baselines,
		Covered:    w.covered,
		Digests:    w.digests,
		Verifiable: p.verifiable,
	}, nil
}

// stateDir 返回**物理**状态目录（§2.1）：git 是 `<git-dir>/idx`（per-worktree），
// dir 是 `<root>/.idx`。它只用来放缓存，丢了只损失速度（§2.1 末）。
func (p *project) stateDir() string {
	if p.kind == "git" && p.git != nil {
		return p.git.StateDir()
	}
	return filepath.Join(p.root, ".idx")
}
