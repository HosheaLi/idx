package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// svnFixture 是一个真实的 svn 工作副本（`svnadmin create` + `file://` checkout）。
//
// 为什么要真 svn 而不是打桩：契约测试覆盖的是 backend 的五个方法，
// **CLI 的接线**（openProject 选 backend、stateWord、L1/L2 的口径、`--rev` 的拒绝）
// 一条都不在契约里。M3 的接线错误恰好会出现在这些地方——比如 `snapshot()` 里
// 把 svn 落到 `dirsrc.Manifest` 分支（那会算出一个**错的 src_id**）。
type svnFixture struct {
	t    *testing.T
	root string // 工作副本根
	url  string
}

func newSVNFixture(t *testing.T) *svnFixture {
	t.Helper()
	requireTool(t, "svn")
	requireTool(t, "svnadmin")
	// 同 newDirFixture：不钉住本机配置目录，就会读开发者真实的 config.toml
	// ——配了模型的人跑 make check 会在这里真发请求（TESTING §4.2）。
	t.Setenv("IDX_CONFIG_DIR", t.TempDir())

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repoDir := filepath.Join(base, "repo")
	run(t, "", "svnadmin", "create", repoDir)
	url := "file://" + filepath.ToSlash(repoDir)

	wc := filepath.Join(base, "wc")
	run(t, "", "svn", "checkout", "-q", url, wc)

	f := &svnFixture{t: t, root: wc, url: url}
	return f
}

// write 落一个文件（路径用 `/` 分隔）。
func (f *svnFixture) write(rel, content string) {
	f.t.Helper()
	abs := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// commit 把工作副本的改动提交，返回新的修订号（svn 自己的权威输出）。
func (f *svnFixture) commit(msg string) string {
	f.t.Helper()
	out := run(f.t, f.root, "svn", "-q", "add", "--force", ".")
	_ = out
	run(f.t, f.root, "svn", "-q", "commit", "-m", msg)
	return f.revision()
}

// revision 取 `svnversion` 的**最大**修订（它给的是范围 `0:4`，还可能带 M/S/P 后缀）。
//
// 这正是 backend 的 Identify 口径（M3 的 P1）：根节点自己的修订永远是 0，
// 拿它当身份会让覆盖谓词恒真。
func (f *svnFixture) revision() string {
	f.t.Helper()
	raw := strings.TrimSpace(run(f.t, f.root, "svnversion", f.root))
	raw = strings.TrimRight(raw, "MSP")
	if i := strings.LastIndex(raw, ":"); i >= 0 {
		raw = raw[i+1:]
	}
	return raw
}

func (f *svnFixture) run(args ...string) (int, string, string) {
	f.t.Helper()
	full := append([]string{args[0], "--repo", f.root}, args[1:]...)
	var out, errb bytes.Buffer
	code := Main(full, &out, &errb)
	return code, out.String(), errb.String()
}

func requireTool(t *testing.T, name string) {
	t.Helper()
	if _, err := exec.LookPath(name); err != nil {
		t.Skipf("本机没有 %s，跳过（这是环境依赖，不是被测行为）", name)
	}
}

func run(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	// locale 是承重事实：`C` locale 下 svn 会把含非 ASCII 的路径判成"不是工作副本"
	// （实测；见 ARCHITECTURE §3.0 的 S3）。夹具自己也用同一套环境。
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s 失败: %v\nstderr: %s", name, strings.Join(args, " "), err, errb.String())
	}
	return out.String()
}

// TestSVNBackend_CLI全链路 钉住 CLI 与 svn backend 的接线。
//
// M3 的契约测试只覆盖 `source.Source` 的五个方法，**接线本身**在契约之外：
// `openProject` 选哪个 backend、`snapshot()` 的 head 从哪来、`stateWord()` 说哪个词、
// `--rev` 是否被拒。其中 `snapshot()` 那一处最容易错——svn 若落进 dir 的分支，
// `src_id` 会变成"覆盖集合的清单哈希"，与标记里的修订号语义冲突，而
// `status` 会报 STALE 却看不出为什么。
func TestSVNBackend_CLI全链路(t *testing.T) {
	f := newSVNFixture(t)
	withoutModelConfig(t) // 骨架索引：不需要模型（M3 的判据不涉及生成层）

	f.write("a.go", "package main\n\nfunc A() int { return 1 }\n")
	f.write("pkg/b.go", "package pkg\n\nfunc B() int { return 2 }\n")
	rev := f.commit("init")

	// ① build → 标记里的 src_id 必须是**修订号**，不是清单哈希。
	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	index := f.readFile(indexFileName)
	if !strings.Contains(index, `"src_kind":"svn"`) {
		t.Fatalf("标记的 src_kind 应当是 svn:\n%s", index)
	}
	if !strings.Contains(index, `"src_id":"`+rev+`"`) {
		t.Errorf("src_id 应当是 svnversion 的最大修订 %q（而不是 dir 的清单哈希、也不是根节点的 0）:\n%s", rev, index)
	}

	// ② status CLEAN / verify 放行（覆盖谓词：修订相等）。
	if code, out, _ := f.run("status"); code != exitOK {
		t.Fatalf("status exit = %d\n%s", code, out)
	}
	if code, out, errs := f.run("verify"); code != exitOK {
		t.Fatalf("verify exit = %d（覆盖谓词：修订相等就放行）\nstdout=%s\nstderr=%s", code, out, errs)
	}

	// ③ read 的"当前状态"这个词不能是 HEAD（svn 没有那个概念）。
	code, out, _ := f.run("read", "a.go")
	if code != exitOK {
		t.Fatalf("read exit = %d\n%s", code, out)
	}
	if !strings.HasPrefix(out, "CLEAN") {
		t.Errorf("read 首行应当是 CLEAN:\n%s", out)
	}
	if strings.Contains(out, "HEAD") {
		t.Errorf("svn 下不该出现 HEAD 这个词（索引断言的是工作副本的修订）:\n%s", out)
	}

	// ④ 未提交的本地改动：**L1 看不见、L2 看得见**。
	//
	// 这条是 svn 与 git 最容易被接错的地方：svn 的 `Files(Current)` 对本地改动过的
	// 文件读的是仓库里的 **pristine（base revision）内容**——`Files` 描述的是那个修订的
	// **快照**，不是工作区。所以 L1（提交↔提交）必须是 CLEAN，而 `--worktree` 必须报 STALE。
	// 把这两条接反，就是 §3.4 那条死锁的入口（门禁接到工作区谓词上）。
	f.write("a.go", "package main\n\nfunc A() int { return 42 }\n")
	code, out, _ = f.run("status")
	if code != exitOK {
		t.Fatalf("未提交的改动不该让 L1 报漂移（L1 是提交↔提交），实际 exit = %d\n%s", code, out)
	}
	code, out, _ = f.run("status", "--worktree")
	if code != exitDrift {
		t.Fatalf("--worktree 应当报出未提交的改动，实际 exit = %d\n%s", code, out)
	}
	if !strings.Contains(out, "STALE        漂移 1 个       a.go") {
		t.Errorf("--worktree 应当精确报出 a.go:\n%s", out)
	}
	// 而门禁（覆盖谓词）此刻**仍然是放行**的——它只看提交↔提交（§3.4）。
	// 这一条是"两个谓词不能混用"在 svn 上的回归。
	if code, out, errs := f.run("verify"); code != exitOK {
		t.Errorf("未提交改动不得阻断门禁：verify exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}

	// ⑤ 提交后 sync：重新同步到新修订。
	f.commit("改 A")
	if code, out, errs := f.run("sync"); code != exitOK {
		t.Fatalf("sync exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if code, out, _ := f.run("status"); code != exitOK {
		t.Errorf("同步后 status 应当 CLEAN，实际 exit=%d\n%s", code, out)
	}

	// ⑥ `--rev` 在 svn 下**未实现**（历史枚举未在大树上实测，M3 的 P7）——
	//    必须显式拒绝，且理由不能与 dir 混用（两者下一步动作不同）。
	code, _, errs := f.run("sync", "--rev", rev)
	if code != exitUnknown {
		t.Errorf("svn 下 --rev 应 exit %d，实际 %d", exitUnknown, code)
	}
	if !strings.Contains(errs, "export") {
		t.Errorf("拒绝理由应当说明是「未实现」而不是「没有 revision 概念」:\n%s", errs)
	}
}

// TestSVNBackend_覆盖集合只含受版本控制的文件 是 §3.5 在 svn 上的回归。
//
// 依据：未版本控制的文件**永远** sync 不到（它们不属于任何修订），算作 STALE 就是
// 永久 STALE；§3.5 定为 MISSING。而 MISSING 的前提是它**不在覆盖集合里**——
// 若覆盖集合来自工作区遍历（而不是 `svn status -v`），它就会被收进索引，
// 于是"别人的副本上没有这个文件"会让条目变成幽灵。
func TestSVNBackend_覆盖集合只含受版本控制的文件(t *testing.T) {
	f := newSVNFixture(t)
	withoutModelConfig(t)
	f.write("a.go", "package main\n\nfunc A() int { return 1 }\n")
	f.commit("init")

	f.write("untracked.go", "package main\n\nfunc U() int { return 0 }\n")
	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	index := f.readFile(indexFileName)
	if strings.Contains(index, "## untracked.go") {
		t.Errorf("未版本控制的文件不该进索引（它不属于任何修订）:\n%s", index)
	}
	if !strings.Contains(index, "## a.go") {
		t.Errorf("受版本控制的文件应当进索引:\n%s", index)
	}
}

func (f *svnFixture) readFile(rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

// TestSVNBackend_子目录调用锚定到工作副本根 钉住根解析：
// SVN 1.7+ 只在工作副本根放 `.svn`，从子目录执行 build/status 必须指向 WC 根，
// 而不是把子目录当成一个 dir 项目（那会另写一份子目录里的 INDEX.md/.idx）。
func TestSVNBackend_子目录调用锚定到工作副本根(t *testing.T) {
	f := newSVNFixture(t)
	f.write("src/a.go", "package a\n")
	f.commit("init")

	sub := filepath.Join(f.root, "src")
	var out, errb bytes.Buffer
	if code := Main([]string{"build", "--repo", sub}, &out, &errb); code != exitOK {
		t.Fatalf("build exit = %d，want 0\nstdout: %s\nstderr: %s", code, out.String(), errb.String())
	}
	if _, err := os.Stat(filepath.Join(f.root, indexFileName)); err != nil {
		t.Fatalf("INDEX.md 应写在 WC 根: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sub, indexFileName)); err == nil {
		t.Fatal("子目录里不该出现 INDEX.md")
	}
	if _, err := os.Stat(filepath.Join(sub, ".idx")); err == nil {
		t.Fatal("子目录里不该出现状态目录 .idx")
	}

	out.Reset()
	errb.Reset()
	if code := Main([]string{"status", "--repo", sub}, &out, &errb); code != exitOK {
		t.Fatalf("status exit = %d，want 0\nstdout: %s\nstderr: %s", code, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "工作副本") {
		t.Fatalf("svn 裁决行应使用「工作副本」而不是子目录清单：\n%s", out.String())
	}
}

// TestSVNBackend_普通文件以link开头不被当成符号链接 钉住 svn:special 判据：
// `svn cat` 对符号链接给 `link <目标>`，但**普通文件的正文也可能以 `link ` 开头**。
// 只看前缀会把后者的摘要算成目标串，于是条目头记录的基线与文件内容无关。
func TestSVNBackend_普通文件以link开头不被当成符号链接(t *testing.T) {
	f := newSVNFixture(t)
	content := "link target\n"
	f.write("notes.go", content)
	f.commit("init")

	code, out, errb := f.run("build")
	if code != exitOK {
		t.Fatalf("build exit = %d，want 0\nstdout: %s\nstderr: %s", code, out, errb)
	}
	index := f.readFile(indexFileName)
	sum := sha256.Sum256([]byte(content))
	want := hex.EncodeToString(sum[:])[:12]
	var got string
	for _, line := range strings.Split(index, "\n") {
		if strings.HasPrefix(line, "## notes.go ") {
			got = strings.TrimSpace(strings.TrimPrefix(line, "## notes.go "))
			break
		}
	}
	if got != want {
		t.Fatalf("notes.go 的条目摘要 = %q，want %q（普通文件的摘要必须是正文，不是 link 之后的目标串）", got, want)
	}
}
