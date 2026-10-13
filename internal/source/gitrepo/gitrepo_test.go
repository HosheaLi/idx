package gitrepo_test

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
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
		Name: "git",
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

	if a, b := identify(t, ctx, fromRoot), identify(t, ctx, fromSub); a != b {
		t.Errorf("Identify 不一致: 根=%q 子目录=%q", a, b)
	}

	rootFiles := pathsOf(files(t, ctx, fromRoot))
	subFiles := pathsOf(files(t, ctx, fromSub))
	if len(rootFiles) != len(subFiles) {
		t.Fatalf("Files 数量不一致: 根=%v 子目录=%v", rootFiles, subFiles)
	}
	for i := range rootFiles {
		if rootFiles[i] != subFiles[i] {
			t.Errorf("第 %d 个路径不同: 根=%q 子目录=%q", i, rootFiles[i], subFiles[i])
		}
	}

	// 变更检测也必须锚定仓库根：改的文件在子目录之外，从子目录看一样要报出来。
	idx := indexOf(t, ctx, fromRoot)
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
	if got := identify(t, ctx, src); got == "" {
		t.Error("worktree 里 Identify 返回空值")
	}
	if got := pathsOf(files(t, ctx, src)); len(got) != len(sourcetest.FixturePaths()) {
		t.Errorf("worktree 里 Files = %v，期望 %v", got, sourcetest.FixturePaths())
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

// newTestRepo 建一个临时 git 仓库，返回**物理路径**。
//
// ⚠️ 必须解析符号链接（TESTING §4.1）：macOS 上 t.TempDir() 可能落在
// /var/folders/…，而 /tmp 是 /private/tmp 的符号链接——git 报告的仓库根
// 与传入路径不一致会触发边界失配。调研阶段与本机原型各踩过一次。
func newTestRepo(t *testing.T) string {
	t.Helper()
	root := evalSymlinks(t, t.TempDir())
	runGit(t, "", "init", "-q", "-b", "main", root)
	// 夹具里统一设 core.quotepath=false：否则非 ASCII 路径会被 git 转义成
	// `\345\233\276...`，而我们的语料里有中文文件名。
	runGit(t, root, "config", "core.quotepath", "false")
	return root
}

func writeFixture(t *testing.T, root string) {
	t.Helper()
	for rel, content := range sourcetest.FixtureFiles {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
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

func identify(t *testing.T, ctx context.Context, src source.Source) string {
	t.Helper()
	id, err := src.Identify(ctx)
	if err != nil {
		t.Fatalf("Identify 失败: %v", err)
	}
	return id
}

func files(t *testing.T, ctx context.Context, src source.Source) []source.FileMeta {
	t.Helper()
	metas, err := src.Files(ctx, source.Current)
	if err != nil {
		t.Fatalf("Files 失败: %v", err)
	}
	return metas
}

func indexOf(t *testing.T, ctx context.Context, src source.Source) source.Indexed {
	t.Helper()
	idx := source.Indexed{Kind: src.Kind(), ID: identify(t, ctx, src), Baselines: map[string]string{}}
	for _, m := range files(t, ctx, src) {
		idx.Baselines[m.Path] = m.Digest
	}
	return idx
}

func pathsOf(metas []source.FileMeta) []string {
	paths := make([]string, 0, len(metas))
	for _, m := range metas {
		paths = append(paths, m.Path)
	}
	return paths
}
