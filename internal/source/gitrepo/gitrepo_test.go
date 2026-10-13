package gitrepo_test

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/source/gitrepo"
	"github.com/HosheaLi/idx/internal/source/sourcetest"
)

// 切片 4：git backend 的契约测试（TESTING §4.0）。
//
// **契约先立住，再谈具体命令怎么拼**——顺序反过来就是让实现来定义契约，
// 而实现只想让它自己通过。
func TestGitBackend_契约(t *testing.T) {
	sourcetest.RunContract(t, gitFactory())
}

func gitFactory() sourcetest.Factory {
	return sourcetest.Factory{
		Kind: source.KindGit,

		Setup: func(t *testing.T) (source.Source, string) {
			t.Helper()
			root := newTestRepo(t)
			writeFixture(t, root)
			runGit(t, root, "add", "-A")
			commit(t, root, "夹具")
			return open(t, root), root
		},

		Copy: func(t *testing.T, root string) (source.Source, string) {
			t.Helper()
			dst := filepath.Join(t.TempDir(), "clone")
			// **必须 file://**：默认的本地路径克隆是 --local，它硬链源仓库的
			// 全部对象、含不被任何 ref 引用的不可达对象——于是「标记里存了
			// 不可达 oid」这类缺陷在测试里完全看不见（TESTING §4.1 的实测教训）。
			runGit(t, "", "clone", "-q", fileURL(root), dst)
			dst = evalSymlinks(t, dst)
			return open(t, dst), dst
		},

		Edit: func(t *testing.T, root, relPath, content string) {
			t.Helper()
			abs := filepath.Join(root, filepath.FromSlash(relPath))
			if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
				t.Fatalf("改文件失败: %v", err)
			}
		},

		Commit: func(t *testing.T, root, msg string) {
			t.Helper()
			runGit(t, root, "add", "-A")
			commit(t, root, msg)
		},

		AddGitlink: addGitlink,
	}
}

// 切片 4 的集成测试：从子目录调用，结果必须与从仓库根调用完全一致。
//
// 这条防的是 `:/` 与 `.` 的 pathspec 失配——git 的 pathspec 默认相对**当前目录**，
// 而覆盖集合的路径必须始终相对**仓库根**，否则同一个仓库在两个目录下会给出两份结论。
func TestGitBackend_从子目录调用结果一致(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "夹具")

	fromRoot := open(t, root)
	fromSub := open(t, filepath.Join(root, "pkg")) // 子目录

	if a, b := sourcetest.Identify(t, ctx, fromRoot), sourcetest.Identify(t, ctx, fromSub); a != b {
		t.Errorf("Identify 不一致: 根=%q 子目录=%q", a, b)
	}
	if a, b := filesFrom(ctx, t, fromRoot), filesFrom(ctx, t, fromSub); !slices.Equal(a, b) {
		t.Errorf("Files 不一致:\n 根     %v\n 子目录 %v", a, b)
	}

	// 变更检测也必须锚定仓库根：改的文件在子目录之外，从子目录看一样要报出来。
	idx := sourcetest.IndexOf(t, ctx, fromRoot)
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\n// 改了。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := fromSub.Changed(ctx, idx); err != nil {
		t.Fatalf("Changed 失败: %v", err)
	} else if len(got) != 1 || got[0] != "main.go" {
		t.Errorf("从子目录检测变更得到 %v，期望 [main.go]", got)
	}
}

// `git worktree` 的工作树里 `.git` 是一个**文件**（内容是 `gitdir: …`）。
// 硬编码 `<root>/.git/idx/` 会得到 `mkdir: .git: Not a directory`（实测）。
// Source 本身不写状态目录，但它的根解析必须走 `--show-toplevel`，否则同一条假设
// 会在上层以别的形式再犯一次。
func TestGitBackend_worktree工作树可用(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "夹具")

	wt := filepath.Join(evalSymlinks(t, t.TempDir()), "wt")
	runGit(t, root, "worktree", "add", "-q", "--detach", wt)

	src := open(t, wt)
	if got := sourcetest.Identify(t, ctx, src); got == "" {
		t.Error("worktree 里 Identify 返回空值")
	}
	// 比**集合**而不是数量：数量相等而路径全错也能"通过"。
	got, want := filesFrom(ctx, t, src), sourcetest.FixturePaths()
	if !slices.Equal(got, want) {
		t.Errorf("worktree 里 Files 与语料不一致:\n 得到 %v\n 期望 %v", got, want)
	}
}

// §2.1 的坑：`<root>/.git` 只是**默认位置**。worktree 与 submodule 里 `.git`
// 是一个**文件**（内容是 `gitdir: …`），硬编码拼接会得到
// `mkdir: .git: Not a directory`（实测）。状态目录因此必须由 git 自己说了算。
func TestGitBackend_根与状态目录由git解析(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "夹具")

	// 从子目录打开：Root 必须是**仓库根**，不是传入的那个目录。
	repo, err := gitrepo.Open(ctx, filepath.Join(root, "pkg"))
	if err != nil {
		t.Fatalf("从子目录打开失败: %v", err)
	}
	if repo.Root() != root {
		t.Errorf("Root() = %q，期望仓库根 %q——覆盖集合的路径必须始终相对仓库根", repo.Root(), root)
	}
	if want := filepath.Join(root, ".git"); repo.GitDir() != want {
		t.Errorf("GitDir() = %q，期望 %q", repo.GitDir(), want)
	}

	// worktree：.git 是文件，真正的 git 目录在 <common>/worktrees/<name>。
	wt := filepath.Join(evalSymlinks(t, t.TempDir()), "wt")
	runGit(t, root, "worktree", "add", "-q", "--detach", wt)

	wtRepo, err := gitrepo.Open(ctx, wt)
	if err != nil {
		t.Fatalf("打开 worktree 失败: %v", err)
	}
	if wtRepo.GitDir() == filepath.Join(wt, ".git") {
		t.Error("worktree 下 GitDir() 仍是 <root>/.git：那是个文件，状态目录会建不进去")
	}
	if !strings.Contains(wtRepo.GitDir(), "worktrees") {
		t.Errorf("worktree 的 git 目录应位于 <common>/worktrees/ 下，得到 %q", wtRepo.GitDir())
	}
}

// 空仓库（只有 init、没有提交）必须报错，且**不能**报成"不是 git 仓库"。
//
// 实测：unborn HEAD 上 `rev-parse --show-toplevel` 是 exit 0，所以仓库解析成功、
// 失败发生在 Identify——PRD §8 要求这种情况报「尚无提交，无可索引内容」。
func TestGitBackend_空仓库报错(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t) // 只 init，不提交

	repo, err := gitrepo.Open(ctx, root)
	if err != nil {
		t.Fatalf("unborn HEAD 也是合法仓库，Open 不该失败: %v", err)
	}
	if _, err := repo.Identify(ctx); err == nil {
		t.Error("没有提交时必须报错，不能返回空 src_id——空值会让下游去跑 `git diff \"\"`")
	}
}

// newTestRepo 建一个临时 git 仓库，返回**物理路径**。
//
// ⚠️ 必须解析符号链接（TESTING §4.1）：macOS 上 t.TempDir() 可能落在
// /var/folders/…，而 /tmp 是 /private/tmp 的符号链接——git 报告的仓库根
// 与传入路径不一致会触发边界失配。调研阶段与本机原型各踩过一次。
//
// ⚠️ **刻意**把仓库配置设成 `true`（转义非 ASCII），与实现所需的值**相反**：
//
//   - 夹具一旦替实现兜底（设成 `false`），契约就抓不到"实现忘了处理路径转义"的回归
//     ——实测过：删掉实现里的防护，契约照样全绿；
//   - 设成显式值也让结果**不依赖跑测试那台机器的全局 git 配置**
//     （用户完全可能全局设了 `core.quotepath=false`）。
//
// 注意真正承重的是实现侧的 `-z`（它抑制**全部**转义），`-c core.quotepath=false` 只是兜底。
func newTestRepo(t *testing.T) string {
	t.Helper()
	root := evalSymlinks(t, t.TempDir())
	runGit(t, "", "init", "-q", "-b", "main", root)
	runGit(t, root, "config", "core.quotepath", "true")
	return root
}

// writeFixture 把语料原样落盘，外加一条**符号链接**。
//
// 符号链接是契约的一部分：它的体积是链接目标的字节数（`os.Stat` 会跟随、
// 算成目标文件的大小），它的 Read 返回链接目标本身（blob 语义）。
func writeFixture(t *testing.T, root string) {
	t.Helper()
	for rel, content := range sourcetest.Fixture() {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(sourcetest.FileMain, filepath.Join(root, sourcetest.FileLink)); err != nil {
		t.Fatalf("创建符号链接失败: %v", err)
	}
}

// addGitlink 造一个 submodule 条目（mode 160000）并提交，返回它的路径。
//
// **不需要真的 submodule**：`ls-tree` 对它输出的 size 列是 `-`，而它的内容
// 根本不在本仓库里——正是 `Files` 必须排除它的那两个理由。
func addGitlink(t *testing.T, root string) string {
	t.Helper()
	head := strings.TrimSpace(runGit(t, root, "rev-parse", "HEAD"))
	runGit(t, root, "update-index", "--add", "--cacheinfo", "160000,"+head+","+sourcetest.Submodule)
	commit(t, root, "加上 gitlink")
	return sourcetest.Submodule
}

// commit 的**全部身份信息走 -c**：绝不写、也不依赖用户的全局 git 配置
// （那会让测试在别人的机器上因缺 user.name 而失败，或者反过来改坏他的配置）。
func commit(t *testing.T, root, msg string) {
	t.Helper()
	runGit(t, root,
		"-c", "user.name=idx-test",
		"-c", "user.email=idx-test@example.invalid",
		"-c", "commit.gpgsign=false",
		"commit", "-q", "--no-verify", "-m", msg)
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := args
	if dir != "" {
		full = append([]string{"-C", dir}, args...)
	}
	cmd := exec.Command("git", full...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 失败: %v\n%s", args, err, out)
	}
	return string(out)
}

func evalSymlinks(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("解析符号链接失败 %s: %v", path, err)
	}
	return resolved
}

// fileURL 把本地路径转成 `file://` URL。
//
// 不拼字符串：用户目录名里可能有空格或非 ASCII，裸拼出来的 URL git 解析不了，
// 而那会表现成一次莫名其妙的 clone 失败。
func fileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func open(t *testing.T, dir string) source.Source {
	t.Helper()
	repo, err := gitrepo.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("打开仓库失败 %s: %v", dir, err)
	}
	return repo
}

// filesFrom 是 sourcetest.Files 在当前状态上的简写。
func filesFrom(ctx context.Context, t *testing.T, src source.Source) []string {
	t.Helper()
	return sourcetest.PathsOf(sourcetest.Files(t, ctx, src, source.Current))
}
