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

// ===== 切片 6 余：ChangedBetween / HasCommit / StateDir =====

// ChangedBetween 是 status 的 **L1 判据**（§9.1.3.1）：提交↔提交，
// 用内容比对而不是提交列表比对——否则「改了又改回」会误报（§3.7 实测）。
func TestChangedBetween_提交间精确且可归零(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "c1 夹具")
	c1 := head(t, root)

	mainAbs := filepath.Join(root, "main.go")
	orig := sourcetest.Fixture()[sourcetest.FileMain]

	// c2：改 main.go
	if err := os.WriteFile(mainAbs, []byte("package main\n\n// 改了。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	commit(t, root, "c2 改 main.go")
	c2 := head(t, root)

	// c3：改回原内容（净变化为零）
	if err := os.WriteFile(mainAbs, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	commit(t, root, "c3 改回")
	c3 := head(t, root)

	// c4：新增两个文件（验证排序）；c5：再动其中一个（验证去重）
	if err := os.WriteFile(filepath.Join(root, "z.go"), []byte("package z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	commit(t, root, "c4 新增两个文件")
	if err := os.WriteFile(filepath.Join(root, "z.go"), []byte("package z\n\n// 再改一次。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	commit(t, root, "c5 再改 z.go")
	c5 := head(t, root)

	repo := openRepo(t, root)

	// 精确：只报改过的那个文件。
	assertChangedBetween(t, ctx, repo, c1, c2, []string{"main.go"})

	// 「改了又改回」→ 空。这条区分「内容比对」与「提交列表比对」：
	// 后者会因为中间确实提交过而误报（§3.7 实测 2000 文件 → CLEAN 无误报）。
	assertChangedBetween(t, ctx, repo, c1, c3, nil)

	// 排序 + 去重：c4 新增 a.go/z.go，c5 又改了 z.go。
	assertChangedBetween(t, ctx, repo, c1, c5, []string{"a.go", "z.go"})

	// **不碰工作区**：只改工作区、不提交，提交↔提交的结论必须一个字节都不变。
	if err := os.WriteFile(mainAbs, []byte("package main\n\n// 只改工作区。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertChangedBetween(t, ctx, repo, c1, c5, []string{"a.go", "z.go"})
}

// 同一条 L1 判据从子目录调用必须锚定仓库根：git 的 pathspec 默认相对当前目录。
func TestChangedBetween_从子目录调用一致(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "c1")
	from := head(t, root)

	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\n// 改了。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	commit(t, root, "c2")
	to := head(t, root)

	sub := openRepo(t, filepath.Join(root, "pkg"))
	assertChangedBetween(t, ctx, sub, from, to, []string{"main.go"})
}

// 参数缺失必须**报错**，不能退化成「一个 rev = 与工作区比对」。
//
// `git diff <from>`（只给一个 rev）比的是 from↔工作区，那正好是切片 6 禁用的
// 工作区谓词；一旦空参数被放行，这个必须「不碰工作区」的 L1 判据会静默变成
// 工作区谓词，而门禁接上它就是死锁（§3.4）。
func TestChangedBetween_参数缺失或提交不存在时报错(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "c1")
	head := head(t, root)
	repo := openRepo(t, root)

	for _, tc := range []struct{ name, from, to string }{
		{"from 为空", "", head},
		{"to 为空", head, ""},
		{"两个都空", "", ""},
		{"提交不存在", "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", head},
		{"to 不存在", head, "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"},
	} {
		if got, err := repo.ChangedBetween(ctx, tc.from, tc.to); err == nil {
			t.Errorf("%s：必须报错，却返回 %v", tc.name, got)
		}
	}
}

// HasCommit 是 §3.7 的探活：src_id 能不能在**本副本**上重算。
// 这里是正常库上的探活边界——缺失、非提交、非法 id 都必须走 (false, nil)，
// 而不是让调用方拿到一个 error 以为「git 坏了」。
func TestHasCommit_正常提交与探活边界(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "夹具")
	repo := openRepo(t, root)

	if ok, err := repo.HasCommit(ctx, head(t, root)); err != nil || !ok {
		t.Errorf("HEAD 必须探活成功: ok=%v err=%v", ok, err)
	}
	if ok, err := repo.HasCommit(ctx, "HEAD"); err != nil || !ok {
		t.Errorf("符号名也应可用（rev-parse 系的探活）：ok=%v err=%v", ok, err)
	}

	// 存在的 blob 不是提交 → (false, nil)：它同样是「这个 src_id 在本副本上
	// 没法当提交用」，映射到 UNVERIFIABLE，而不是 error。
	blob := strings.TrimSpace(runGit(t, root, "hash-object", "-w", "main.go"))
	if ok, err := repo.HasCommit(ctx, blob); err != nil || ok {
		t.Errorf("blob oid 不是提交，必须 (false, nil)，得到 ok=%v err=%v", ok, err)
	}

	for _, id := range []string{
		"0000000000000000000000000000000000000000",
		"deadbeef",
		"0000000000000000000000000000000000000000^{commit}",
	} {
		ok, err := repo.HasCommit(ctx, id)
		if err != nil {
			t.Errorf("缺失的对象 %q 必须是 (false, nil)，得到 error（exit 1 不是错误）: %v", id, err)
		}
		if ok {
			t.Errorf("缺失的对象 %q 必须探活为 false", id)
		}
	}

	// 空 id 与已取消的 ctx 是调用方/环境错误，必须报错：
	// 前者会让 git 去解释一个空串，后者跑在用户的提交路径上。
	if ok, err := repo.HasCommit(ctx, ""); err == nil {
		t.Errorf("空 id 必须报错，不能当成「没有这个提交」而静默降级: ok=%v", ok)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if ok, err := repo.HasCommit(cancelled, head(t, root)); err == nil {
		t.Errorf("已取消的 ctx 必须报错: ok=%v", ok)
	}
}

// 浅克隆（`git clone --depth=1`）上，边界提交不在本副本里。
//
// 实测：本机 Apple Git 2.54 对**缺失对象**的 `cat-file -e` 返回 exit **128**
// 加 `fatal: Not a valid object name`，不是文档化的 exit 1——所以这条用例必须
// 断言 (false, nil)：按退出码一刀切会把「索引不可验」报成「git 故障」。
func TestHasCommit_浅克隆的边界提交缺失(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "c1")

	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\n// c2。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "add", "-A")
	commit(t, root, "c2")
	headSha := head(t, root)
	parentSha := strings.TrimSpace(runGit(t, root, "rev-parse", "HEAD~1"))

	dst := filepath.Join(evalSymlinks(t, t.TempDir()), "shallow")
	// 必须 file://：默认本地克隆会硬链源仓库的全部对象，浅克隆就不再是浅的。
	runGit(t, "", "clone", "-q", "--depth=1", fileURL(root), dst)
	// 夹具自证：「边界提交不在本副本」这个前提不能由被测实现自己回答。
	gitFails(t, dst, "cat-file", "-e", parentSha)
	shallow := openRepo(t, dst)

	if ok, err := shallow.HasCommit(ctx, headSha); err != nil || !ok {
		t.Errorf("浅克隆里 HEAD 必须在: ok=%v err=%v", ok, err)
	}
	ok, err := shallow.HasCommit(ctx, parentSha)
	if err != nil {
		t.Fatalf("浅克隆里缺失的边界提交必须是 (false, nil)，得到 error: %v", err)
	}
	if ok {
		t.Errorf("边界提交 %s 不在浅克隆里，探活必须为 false", parentSha)
	}
}

// **amend 才是主因，浅克隆是少数情况**（§3.7）：一次普通的
// `git commit --amend -m "改个提交信息"` 就让基线提交不被任何 ref 引用，
// `git gc` 之后对象彻底消失。门禁此时必须走 UNVERIFIABLE（exit 2 放行），
// 所以这里的探活必须是 (false, nil)，而不是让一次 amend 把用户挡在提交之外。
func TestHasCommit_amend与gc后旧提交消失(t *testing.T) {
	ctx := context.Background()
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "夹具")
	oldSha := head(t, root)

	runGit(t, root,
		"-c", "user.name=idx-test",
		"-c", "user.email=idx-test@example.invalid",
		"-c", "commit.gpgsign=false",
		"commit", "-q", "--amend", "--no-verify", "-m", "改个提交信息")
	newSha := head(t, root)
	if newSha == oldSha {
		t.Fatal("amend 之后 HEAD 必须变——否则这条用例没测到目标场景")
	}

	// 旧提交此刻还被 reflog 兜着，`gc` 不会删它：必须先让 reflog 过期。
	runGit(t, root, "reflog", "expire", "--expire=now", "--all")
	runGit(t, root, "gc", "--prune=now", "-q")
	// 夹具自证：旧提交真的从对象库消失了。没有这条断言，一次"gc 没删掉"
	// 的环境差异会让下面的 case 变成同义反复（探活永远为 true，用例照样红/绿）。
	gitFails(t, root, "cat-file", "-e", oldSha)

	repo := openRepo(t, root)
	if ok, err := repo.HasCommit(ctx, newSha); err != nil || !ok {
		t.Errorf("amend 后的 HEAD 必须在: ok=%v err=%v", ok, err)
	}
	ok, err := repo.HasCommit(ctx, oldSha)
	if err != nil {
		t.Fatalf("gc 掉的旧提交必须是 (false, nil)——这让 status 走 UNVERIFIABLE 而不是崩: %v", err)
	}
	if ok {
		t.Errorf("被 amend+gc 掉的 %s 不该还在", oldSha)
	}
}

// StateDir 是 §2.1 的 per-worktree 状态目录：`<git-dir>/idx`。
//
// 它**纯计算、不创建目录**：这三个只读命令里的 status/read 不该因为算了一个
// 路径就在仓库里留下东西（D9 只允许写 stat.tsv 这个缓存）。
func TestStateDir_按gitdir解析且不创建(t *testing.T) {
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "夹具")

	want := filepath.Join(root, ".git", "idx")
	repo := openRepo(t, root)
	if got := repo.StateDir(); got != want {
		t.Errorf("StateDir() = %q，期望 %q", got, want)
	}
	// 从子目录打开同一个仓库：状态目录仍必须是 per-worktree 的那个。
	if got := openRepo(t, filepath.Join(root, "pkg")).StateDir(); got != want {
		t.Errorf("从子目录调用 StateDir() = %q，期望 %q", got, want)
	}
	if _, err := os.Stat(repo.StateDir()); !os.IsNotExist(err) {
		t.Errorf("StateDir 不该创建目录（只读命令不许留下副作用）: %v", err)
	}

	// worktree：`.git` 是文件，状态目录必须落在 <common>/worktrees/<name>/ 下，
	// 否则 `mkdir -p .git/idx` 会得到 `mkdir: .git: Not a directory`（实测）。
	wt := filepath.Join(evalSymlinks(t, t.TempDir()), "wt")
	runGit(t, root, "worktree", "add", "-q", "--detach", wt)
	wtRepo := openRepo(t, wt)
	if got, want := wtRepo.StateDir(), filepath.Join(wtRepo.GitDir(), "idx"); got != want {
		t.Errorf("worktree 里 StateDir() = %q，期望 %q", got, want)
	}
	if !strings.Contains(wtRepo.StateDir(), "worktrees") {
		t.Errorf("worktree 的状态目录必须在 <common>/worktrees/ 下，得到 %q", wtRepo.StateDir())
	}
	if _, err := os.Stat(wtRepo.StateDir()); !os.IsNotExist(err) {
		t.Errorf("worktree 里 StateDir 同样不该创建目录: %v", err)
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

// openRepo 返回**具体类型**：切片 6 余的三个方法不在 source.Source 接口上——
// 接口是三 backend 的共同语义，而它们只对 git 有意义（§3.0 的接口不变）。
func openRepo(t *testing.T, dir string) *gitrepo.Repo {
	t.Helper()
	repo, err := gitrepo.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("打开仓库失败 %s: %v", dir, err)
	}
	return repo
}

// head 取 HEAD 的 commit sha。
func head(t *testing.T, root string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, root, "rev-parse", "HEAD"))
}

// assertChangedBetween 断言提交↔提交的差异清单**逐元素相等**。
//
// 逐元素而不是比集合：§3.4 冻结的契约里「排序、去重」各自都要有断言，
// 只比集合会让「忘了排序」这种回归静默通过。
func assertChangedBetween(t *testing.T, ctx context.Context, repo *gitrepo.Repo, from, to string, want []string) {
	t.Helper()
	got, err := repo.ChangedBetween(ctx, from, to)
	if err != nil {
		t.Fatalf("ChangedBetween(%s, %s) 失败: %v", from, to, err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("ChangedBetween(%s…, %s…) = %v，期望 %v（要排序、去重）", from[:8], to[:8], got, want)
	}
}

// gitFails 断言某条 git 命令**失败**——用于夹具自证。
//
// 「这个对象真的不在本副本上」这类前提不能由被测实现来回答：实现答错了，
// 断言就变成同义反复。用 git 自己确认前提成立，测的才是实现。
func gitFails(t *testing.T, root string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
	if err == nil {
		t.Fatalf("夹具前提不成立：git %v 本应失败却成功了:\n%s", args, out)
	}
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
