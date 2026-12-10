package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/HosheaLi/idx/internal/coverage"
	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/localcfg"
	"github.com/HosheaLi/idx/internal/source/gitrepo"
	"github.com/HosheaLi/idx/internal/source/svnsrc"
)

// runReposRemove 实现 `idx repos rm [--keep-state] <name|path>...`。
//
// 它只动**本机**的东西，三样都不碰：
//   - `INDEX.md` / `.idx.toml`：它们属于项目、随代码入库（§2），删它们等于替项目
//     决定"不要再索引了"——那是另一个命令（而且该由项目的提交历史说了算）。
//   - pre-commit 钩子：钩子调用的 `verify` 只读 `INDEX.md`，项目还带着索引时它仍然有效。
//   - `~/.cache/idx` 内容寻址缓存：**跨仓库共享**，缓存键里没有"仓库"这一维，
//     删一个仓库的清单不可能知道哪些缓存只属于它（§5.4 的键就是内容+prompt+模型）。
//
// 默认删除本地状态目录（stat 缓存 / rejected / retired 墓碑）：丢了只损失速度与
// "模型别再发明同一条错约束"的提示（§2.1 末），正确性只来自 `INDEX.md`。
// 想留着墓碑就 `--keep-state`。
func runReposRemove(args []string, stdout, stderr io.Writer) int {
	flags := newFlagSet("repos rm", stderr)
	keepState := flags.Bool("keep-state", false, "保留本地状态目录（stat 缓存 / 墓碑），只改仓库清单")
	if err := flags.Parse(args); err != nil {
		return exitUnknown
	}
	targets := flags.Args()
	if len(targets) == 0 {
		fmt.Fprintln(stderr, "用法: idx repos rm [--keep-state] <name|path>...")
		return exitUnknown
	}

	cfg, err := localcfg.Load()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if len(cfg.Repos) == 0 {
		fmt.Fprintf(stderr, "仓库清单为空（%s 里没有 [[repo]]），没有可删除的仓库\n", localcfg.Path())
		return exitUnknown
	}

	// 先把**所有**目标解析完再动配置文件：解析到一半发现歧义就写盘，
	// 等于让用户拿到一份"删了一半"的清单，还得自己对着输出拼回去。
	picked, err := resolveRemoveTargets(cfg.Repos, targets)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	removed, err := localcfg.RemoveRepos(picked)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	for _, r := range removed {
		fmt.Fprintf(stdout, "已移除 %s（%s）\n", repoDisplayName(r), expandHome(r.Path))
	}

	code := exitOK
	if *keepState {
		for _, r := range removed {
			fmt.Fprintf(stdout, "已保留本地状态（--keep-state）：%s\n", expandHome(r.Path))
		}
	} else {
		ctx := context.Background()
		for _, r := range removed {
			_, note, failed := purgeRepoState(ctx, expandHome(r.Path))
			if failed {
				fmt.Fprintln(stderr, note)
				code = exitUnknown
				continue
			}
			fmt.Fprintln(stdout, note)
		}
	}

	// 一句话解释为什么缓存没跟着走：用户删仓库时最可能期待"顺手把缓存也清了"，
	// 而这里刻意不清（共享缓存没有仓库维度）。不说，就是一个看起来像漏做的行为。
	if len(removed) > 0 {
		fmt.Fprintln(stdout, "注：内容寻址缓存跨仓库共享，未随仓库删除（清理用 idx cache gc）")
	}
	return code
}

// resolveRemoveTargets 把用户给的名字/路径解析成 `Config.Repos` 的下标（升序去重）。
//
// 匹配顺序先路径后名字：路径是唯一的，名字可能重名（两个不同目录都叫 `proj`）。
// 重名时**不猜**，列出候选让用户改用完整路径——猜错一次就是删掉别人的仓库条目。
func resolveRemoveTargets(repos []localcfg.Repo, targets []string) ([]int, error) {
	picked := make(map[int]bool, len(targets))
	for _, t := range targets {
		matches := matchRepos(repos, t)
		switch len(matches) {
		case 0:
			return nil, fmt.Errorf("仓库清单里没有 %q\n%s", t, repoListText(repos, nil))
		case 1:
			picked[matches[0]] = true
		default:
			// 同一个路径被声明了多条时，它们就是同一个仓库的多余条目——一起删掉。
			// 名字撞车才是真歧义：那两条指向不同目录，猜错就是删别人的条目。
			if allSameRepoPath(repos, matches) {
				for _, i := range matches {
					picked[i] = true
				}
				continue
			}
			return nil, fmt.Errorf("%q 匹配到 %d 个仓库，无法确定删哪个（请改用完整路径）\n%s",
				t, len(matches), repoListText(repos, matches))
		}
	}
	out := make([]int, 0, len(picked))
	for i := range picked {
		out = append(out, i)
	}
	sort.Ints(out)
	return out, nil
}

// allSameRepoPath 报告这些下标是否指向同一个物理路径（重复声明）。
func allSameRepoPath(repos []localcfg.Repo, idxs []int) bool {
	if len(idxs) == 0 {
		return false
	}
	want := filepath.Clean(expandHome(repos[idxs[0]].Path))
	for _, i := range idxs[1:] {
		if filepath.Clean(expandHome(repos[i].Path)) != want {
			return false
		}
	}
	return true
}

// matchRepos 返回与 target 匹配的仓库下标：先按完整路径，命中就不再按名字匹配。
func matchRepos(repos []localcfg.Repo, target string) []int {
	want := filepath.Clean(expandHome(target))
	var byPath []int
	for i, r := range repos {
		if filepath.Clean(expandHome(r.Path)) == want {
			byPath = append(byPath, i)
		}
	}
	if len(byPath) > 0 {
		return byPath
	}
	var byName []int
	for i, r := range repos {
		if repoDisplayName(r) == target {
			byName = append(byName, i)
		}
	}
	return byName
}

// repoDisplayName 是仓库对外的名字：配置里写了 name 用它，否则取目录基名（§2.2）。
func repoDisplayName(r localcfg.Repo) string {
	if r.Name != "" {
		return r.Name
	}
	return filepath.Base(filepath.Clean(expandHome(r.Path)))
}

// repoListText 把仓库清单渲染成缩进列表；only 为空表示全部，否则只列指定下标。
func repoListText(repos []localcfg.Repo, only []int) string {
	pick := func(i int) bool {
		if only == nil {
			return true
		}
		for _, x := range only {
			if x == i {
				return true
			}
		}
		return false
	}
	var b strings.Builder
	b.WriteString("可选仓库：\n")
	for i, r := range repos {
		if !pick(i) {
			continue
		}
		fmt.Fprintf(&b, "  %s\t%s\n", repoDisplayName(r), expandHome(r.Path))
	}
	return strings.TrimRight(b.String(), "\n")
}

// purgeRepoState 删除一个仓库的本地状态目录。
//
// 返回 (状态目录, 给用户的说明, 是否失败)。失败不吞：改配置已经成功，状态删不掉
// 是环境问题，调用方要把它变成 exit 2 让人看见——但也不回滚配置（回滚会让用户
// 看到一份"明明说删了却还在清单里"的清单）。
func purgeRepoState(ctx context.Context, path string) (dir, note string, failed bool) {
	dir, err := repoStateDir(ctx, path)
	if err != nil {
		return "", fmt.Sprintf("无法定位本地状态（%s）：%v", path, err), true
	}
	if dir == "" {
		return "", fmt.Sprintf("路径不存在，跳过本地状态清理：%s", path), false
	}
	// 最后一道闸：三种 backend 的状态目录基名只有两种（§2.1）——
	// git/svn 是 `<git-dir>/idx`、`<root>/.svn/idx`，dir 是 `<root>/.idx`。
	// 拼错路径时宁可报错，也不对任意目录执行 RemoveAll。
	if base := filepath.Base(filepath.Clean(dir)); base != "idx" && base != ".idx" {
		return dir, fmt.Sprintf("拒绝删除非 idx 状态目录：%s", dir), true
	}
	if _, err := os.Stat(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return dir, fmt.Sprintf("本地状态不存在：%s", dir), false
		}
		return dir, fmt.Sprintf("检查本地状态 %s 失败：%v", dir, err), true
	}
	if err := os.RemoveAll(dir); err != nil {
		return dir, fmt.Sprintf("删除本地状态 %s 失败：%v", dir, err), true
	}
	return dir, fmt.Sprintf("已删除本地状态 %s", dir), false
}

// repoStateDir 求一个仓库的物理状态目录（§2.1）；空串 = 没有可清理的状态。
//
// 刻意**不做完整的 openProject**：删清单不该要求仓库还能被索引（索引损坏、
// backend 配置矛盾都不该挡住"从本机清单里摘掉它"）。这里只回答"状态在哪"。
func repoStateDir(ctx context.Context, path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	// `.idx.toml` 的 backend 可以盖住现场探测（§3.0.1）——只有 dir 这一个方向
	// 是合法的：git 仓库声明 backend = "dir" 时，状态目录是 `<root>/.idx` 而不是
	// `<git-dir>/idx`。读不懂配置就按现场探测走：删清单不该被一份坏配置挡住。
	kind := detectKind(path)
	if rules, rerr := coverage.LoadRules(root); rerr == nil && rules.Backend == indexfile.KindDir {
		kind = indexfile.KindDir
	}
	switch kind {
	case indexfile.KindGit:
		repo, err := gitrepo.Open(ctx, path)
		if err != nil {
			return "", err
		}
		return repo.StateDir(), nil
	case indexfile.KindSVN:
		// detectKind 会向上找到 WC 根的 `.svn`，所以 path 可能是子目录；
		// 状态目录在 WC 根下，必须让 svnsrc 解析出真实根。
		repo, err := svnsrc.Open(ctx, path)
		if err != nil {
			return "", err
		}
		return filepath.Join(repo.Root(), ".svn", "idx"), nil
	default:
		return filepath.Join(root, ".idx"), nil
	}
}
