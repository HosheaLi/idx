// Package gitrepo 是 Source 接缝的 git backend。
//
// 它是**唯一**调用 `git` 的地方：上层（漂移检测、三个只读命令、写入路径）
// 只认 source.Source，不认识 git（ARCHITECTURE §3.0）。
//
// 所有命令都带 `-c core.quotepath=false`：否则非 ASCII 路径会被转义成
// `\345\233\276...`，而真实工程里恰好有中文文件名（§3.7 实测）。
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HosheaLi/idx/internal/source"
)

// gitTimeout 是单条 git 子进程的兜底超时。
//
// 调用方 ctx 上的 deadline 优先；没有时才用它。理由很实际：
// 这三个只读命令跑在 pre-commit 的**提交路径**上，一个挂死的 git
// （网络文件系统、被别的进程持有的锁）不该让用户的提交永远等下去。
const gitTimeout = 30 * time.Second

// Repo 是一个 git 数据源。
//
// 它本身**不持有任何缓存**：每次调用都去问 git。缓存是 §3.2 自建 stat 缓存的
// 职责，它有自己明确的"只用于证伪"规则，混进这里会让那套规则失效。
type Repo struct {
	// root 是项目根（`--show-toplevel` 的结果，物理路径）。
	//
	// ⚠️ **不是** Open 时传入的目录：从子目录调用时，两者不同。
	// 覆盖集合里的路径必须始终相对仓库根，否则同一个仓库在两个目录下
	// 会给出两份结论（TESTING §5 的回归防线）。
	root string

	// gitDir 是 `--absolute-git-dir` 的结果。git 下它就是 <状态目录> 的父目录
	// （per-worktree，§2.1）；worktree 里它是 `.git/worktrees/<name>`，
	// 所以上层**绝不能**硬编码 `<root>/.git/idx`。
	gitDir string
}

var _ source.Source = (*Repo)(nil)

// Open 打开 dir 所在的 git 仓库。dir 可以是仓库内的**任意目录**。
func Open(ctx context.Context, dir string) (*Repo, error) {
	rootOut, _, err := execGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s 不是 git 仓库（或没有提交历史）: %w", dir, err)
	}
	root := strings.TrimSpace(string(rootOut))
	if root == "" {
		return nil, fmt.Errorf("%s 不是 git 仓库：rev-parse --show-toplevel 返回空", dir)
	}

	// 用 --absolute-git-dir 而不是拼接 root/.git：worktree 与 submodule 里
	// `.git` 是一个**文件**（内容是 `gitdir: …`），拼接会得到
	// `mkdir: .git: Not a directory`（实测，§2.1）。
	gitDirOut, _, err := execGit(ctx, root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, fmt.Errorf("解析 %s 的 git 目录失败: %w", root, err)
	}

	return &Repo{root: root, gitDir: strings.TrimSpace(string(gitDirOut))}, nil
}

// Root 返回项目根（物理路径）。上层用它找 INDEX.md 与 `.idx.toml`。
func (r *Repo) Root() string { return r.root }

// GitDir 返回 per-worktree 的 git 目录。状态目录 `<git-dir>/idx/` 建在它下面（§2.1）。
func (r *Repo) GitDir() string { return r.gitDir }

func (r *Repo) Kind() source.Kind { return source.KindGit }

// Identify 返回 HEAD 的 commit sha。
func (r *Repo) Identify(ctx context.Context) (string, error) {
	out, _, err := execGit(ctx, r.root, "rev-parse", "HEAD")
	if err != nil {
		// unborn HEAD（只有 init、没有提交）会走到这里。上层据 PRD §8
		// 报「尚无提交，无可索引内容」并 exit 2——**不能**报成 CLEAN。
		return "", fmt.Errorf("取 HEAD 失败（仓库尚无提交？）: %w", err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", errors.New("HEAD 为空：仓库尚无提交，没有可索引的内容")
	}
	return id, nil
}

// Files 枚举 rev 上的全部被跟踪文件（含体积与 blob sha1）。
//
// 它**不做**白名单/体积/二进制过滤：那些是 §9.1 的覆盖集合规则，属于上层。
// 这里返回的是「候选」——一个有确定口径、可被独立复核的集合。
func (r *Repo) Files(ctx context.Context, rev string) ([]source.FileMeta, error) {
	if rev == source.Current {
		rev = "HEAD"
	}

	// `-l` 会按偏移读对象头，实测 `ls-tree -r` 14.6ms → `-r -l` 18.7ms（+4.1ms）。
	// 这 4ms 换来的是**不必对每个文件 stat**，值。
	out, _, err := execGit(ctx, r.root, "ls-tree", "-r", "-l", rev)
	if err != nil {
		return nil, fmt.Errorf("枚举 %s 的文件失败: %w", rev, err)
	}

	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	metas := make([]source.FileMeta, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		// ⚠️ metadata 与 path 之间是 **TAB**，metadata 内部是空格（§9.1.0 实测）。
		// 按空白切会把 `my file.go` 截成 `my`。
		meta, path, ok := strings.Cut(line, "\t")
		if !ok {
			return nil, fmt.Errorf("ls-tree 输出缺少 TAB 分隔，无法解析: %q", line)
		}
		fields := strings.Fields(meta)
		if len(fields) != 4 {
			return nil, fmt.Errorf("ls-tree 输出字段数不是 4: %q", line)
		}
		mode, digest, size := fields[0], fields[2], fields[3]

		// submodule（gitlink）的两个理由都要排除：
		//   1. 它的第 4 列是 `-`，ParseInt 会失败；
		//   2. 更根本的是内容根本不在本仓库里，Read 必定失败——
		//      契约要求「Files 返回的每个路径都能 Read」。
		// `ls-tree -r` 也不递归进 submodule，所以里面的文件本就不在覆盖集合里。
		if mode == "160000" {
			continue
		}

		n, err := strconv.ParseInt(size, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ls-tree 体积列无法解析（mode=%s）: %q", mode, line)
		}
		metas = append(metas, source.FileMeta{Path: path, Size: n, Digest: digest})
	}
	return metas, nil
}

// Changed 返回相对**记录的**快照变化的路径（含未提交改动）。
//
// 它是**工作区谓词**，不过滤覆盖集合（§9.1.4 的过滤是上层的事）。
// 门禁不得使用它——见 source.Source 的注释与 ARCHITECTURE §3.4。
func (r *Repo) Changed(ctx context.Context, idx source.Indexed) ([]string, error) {
	if idx.ID == "" {
		return nil, errors.New("记录的快照没有 src_id，无法比对（标记损坏？）")
	}

	// 只给一个 commit：另一端是**工作区**，因此包含未提交的改动。
	// 用内容比对而不是提交列表比对——后者在「改了又改回」时会误报（§3.7 实测）。
	tracked, _, err := execGit(ctx, r.root, "diff", "--name-only", idx.ID)
	if err != nil {
		return nil, fmt.Errorf("比对 %s 与工作区失败: %w", idx.ID, err)
	}
	// 未跟踪文件：它们不属于任何提交，sync 永远覆盖不到，
	// 上层据此报 MISSING 而不是 STALE，否则就是永久 STALE（§3.5）。
	untracked, _, err := execGit(ctx, r.root, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, fmt.Errorf("枚举未跟踪文件失败: %w", err)
	}

	seen := map[string]bool{}
	var paths []string
	for _, out := range [][]byte{tracked, untracked} {
		for _, p := range splitLines(out) {
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// CoveredBy 报告记录的快照是否覆盖 HEAD——**门禁用的谓词**。
//
// 两段式，因为这两个成本差一个量级，而门禁跑在用户的提交路径上：
//
//	快路径  git diff --quiet <id> HEAD            —— 无差异就返回，实测 9.4ms、不随规模变
//	慢路径  git diff --name-only <id> HEAD + 客户端求交 —— 只有真落后时才走
//
// ⚠️ **不把 covered 当命令行 pathspec**（虽然 R8 的验收公式是那个形状）：
// 6,616 个路径 ≈ 200KB，逼近 macOS 的 ARG_MAX（256KB）；而 `git diff` 也不支持
// `--pathspec-from-file`（实测 exit 129，Apple Git 2.54）。分批调用会把 1 次
// 子进程变成十几次，恰好毁掉这条路唯一的优点。
func (r *Repo) CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error) {
	if idx.ID == "" {
		return false, errors.New("记录的快照没有 src_id，无法判定覆盖关系（标记损坏？）")
	}
	// 空覆盖集合不是「无事发生」，而是「无法判定」：上层映射为 exit 2
	// （PRD §8：覆盖集合为空不报 CLEAN）。
	if len(covered) == 0 {
		return false, errors.New("覆盖集合为空，无法判定覆盖关系")
	}

	_, code, err := execGit(ctx, r.root, "diff", "--quiet", idx.ID, "HEAD")
	switch {
	case err == nil:
		return true, nil // 两个提交之间没有任何差异
	case code == 1:
		// 有差异——但要回到**覆盖集合内**判断（§9.1.4）：
		// 否则改一个 PNG、改一个构建产物都会阻断提交，直接违反 R10 的验收。
	default:
		return false, fmt.Errorf("比对 %s 与 HEAD 失败: %w", idx.ID, err)
	}

	diffOut, _, err := execGit(ctx, r.root, "diff", "--name-only", idx.ID, "HEAD")
	if err != nil {
		return false, fmt.Errorf("取 %s 与 HEAD 的差异清单失败: %w", idx.ID, err)
	}
	inCovered := make(map[string]bool, len(covered))
	for _, p := range covered {
		inCovered[p] = true
	}
	for _, p := range splitLines(diffOut) {
		if inCovered[p] {
			return false, nil
		}
	}
	return true, nil
}

// Read 读取 rev 对应状态下 path 的内容。
func (r *Repo) Read(ctx context.Context, rev, path string) ([]byte, error) {
	if rev == source.Current {
		rev = "HEAD"
	}
	// `cat-file blob <rev>:<path>`：path 里的冒号不会造成歧义（git 按第一个冒号
	// 切分 rev），而这里传进来的路径来自 ls-tree，永远是相对仓库根的相对路径。
	out, _, err := execGit(ctx, r.root, "cat-file", "blob", rev+":"+path)
	if err != nil {
		return nil, fmt.Errorf("读取 %s:%s 失败: %w", rev, path, err)
	}
	return out, nil
}

// execGit 是所有 git 子进程的唯一入口。
//
// 返回值里的 code 只在命令以非零退出时才有意义：调用方按需解释
// （`diff --quiet` 的 1 表示"有差异"，不是错误）。
func execGit(ctx context.Context, dir string, args ...string) (stdout []byte, code int, err error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	full := append([]string{"-C", dir, "-c", "core.quotepath=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf

	if runErr := cmd.Run(); runErr != nil {
		// 被 ctx 打断（超时/取消）与 git 自己失败要分开：前者是环境问题，
		// 后者多半是命令用错了。
		if ctxErr := ctx.Err(); ctxErr != nil {
			return out.Bytes(), -1, fmt.Errorf("git %s 被中断: %w", strings.Join(args, " "), ctxErr)
		}
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return out.Bytes(), exitErr.ExitCode(), fmt.Errorf(
				"git %s 退出码 %d: %s",
				strings.Join(args, " "), exitErr.ExitCode(), strings.TrimSpace(errBuf.String()))
		}
		return nil, -1, fmt.Errorf("执行 git %s 失败: %w", strings.Join(args, " "), runErr)
	}
	return out.Bytes(), 0, nil
}

// withDefaultTimeout 在调用方没给 deadline 时兜底一个。
func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, gitTimeout)
}

// splitLines 把 git 的输出切成非空行。git 的路径输出是**一行一个**的。
func splitLines(out []byte) []string {
	text := strings.TrimRight(string(out), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
