package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/indexfile"
)

// dirFixture 是一个**没有任何版本控制**的临时目录（M1.5 的主场景：
// "我拿到一个项目，它没有 git 也没有 svn"）。
type dirFixture struct {
	t    *testing.T
	root string
}

func newDirFixture(t *testing.T) *dirFixture {
	t.Helper()
	// **必须钉住本机配置目录**（同 cli_test.go 的 newFixture）：不钉就会去读开发者真实的
	// `~/.config/idx/config.toml`。按文档配好模型的人（这是推荐配置）跑 `make check` 时，
	// 下面那些"期望骨架条目、exit 0"的用例会去**真发网络请求**，然后按 exit 3 全红。
	// 2026-10-15 真机验收（第一次真的配了 key）当场踩到——测试必须自洽（TESTING §4.2）。
	t.Setenv("IDX_CONFIG_DIR", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", root, err)
	}
	return &dirFixture{t: t, root: root}
}

func (f *dirFixture) write(rel, content string) {
	f.t.Helper()
	abs := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *dirFixture) readIndex() string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, indexFileName))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

// run 在进程内跑 CLI（`--repo` 插在子命令之后、位置参数之前，见 cli_test.go 的说明）。
func (f *dirFixture) run(args ...string) (int, string, string) {
	f.t.Helper()
	full := append([]string{args[0], "--repo", f.root}, args[1:]...)
	var out, errb bytes.Buffer
	code := Main(full, &out, &errb)
	return code, out.String(), errb.String()
}

// copyTree 复制一棵目录树（**保留符号链接**），用于 I7′：`cp -r` 到别处后身份必须仍匹配。
//
// 语义等价 `cp -R`，**不是** BSD 的 `cp -r`：实测 macOS 27.0.1 上 `cp -r` 会跟随
// 符号链接，把 `link.go` 复制成普通文件（`islink=False`、`lstat_size` = 目标正文长度），
// 于是 `Identify` 必变、I7′ 断言变成"复制命令丢了链接语义"的假红。
// 所以这里对 `os.ModeSymlink` 走 Readlink + Symlink，并且测试里**真的放一个符号链接**——
// 否则这个验证场会退化成"复制一棵没有链接的树"。
func copyTree(t *testing.T, src string) string {
	t.Helper()
	dst, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dst = filepath.Join(dst, "copy")
	err = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type()&os.ModeSymlink != 0:
			link, lerr := os.Readlink(p)
			if lerr != nil {
				return lerr
			}
			return os.Symlink(link, target)
		default:
			in, oerr := os.Open(p)
			if oerr != nil {
				return oerr
			}
			defer in.Close()
			out, cerr := os.Create(target)
			if cerr != nil {
				return cerr
			}
			defer out.Close()
			_, werr := io.Copy(out, in)
			return werr
		}
	})
	if err != nil {
		t.Fatalf("复制目录树失败: %v", err)
	}
	return dst
}

// ── 判据 ①：无 VCS 目录上 build → status → read 全链路可用 ──────────

func TestDirBuildStatusReadLoop(t *testing.T) {
	f := newDirFixture(t)
	f.write("main.go", "package main\n\nfunc main() {}\n")
	f.write("pkg/util.md", "# 说明\n")

	// build：写骨架条目
	code, out, errb := f.run("build")
	if code != exitOK {
		t.Fatalf("build exit = %d，期望 0\nstdout:%s\nstderr:%s", code, out, errb)
	}
	// M2 起 build 的摘要带模式前缀（完整条目 / 骨架条目）——它必须**可见**：
	// 降级到骨架是"标记里不带 model/prompt"的合法状态（§4.1），但用户得看得见。
	if !strings.HasPrefix(out, "已建立索引（骨架条目（无模型））：2 个条目 | src_id ") {
		t.Errorf("build 应报出条目数，实际 %q", out)
	}
	if !strings.Contains(out, "cov "+defaultCov()) {
		t.Errorf("build 的 cov 必须是当前规则指纹(%s)，实际 %q", defaultCov(), out)
	}
	if !strings.Contains(out, "覆盖集合 2 个文件") {
		t.Errorf("build 应报出覆盖集合规模，实际 %q", out)
	}

	// 写出来的 INDEX.md 必须能被自己读回（标记 + 骨架条目）
	raw := f.readIndex()
	doc, err := indexfile.ParseDoc([]byte(raw))
	if err != nil {
		t.Fatalf("build 写出的 INDEX.md 读不回来: %v\n%s", err, raw)
	}
	if !doc.HasMarker || doc.Marker.SrcKind != indexfile.KindDir {
		t.Fatalf("标记应为 dir backend，实际 %+v", doc.Marker)
	}
	if len(doc.Entries) != 2 {
		t.Fatalf("应有 2 个骨架条目，实际 %d:\n%s", len(doc.Entries), raw)
	}
	// 骨架条目只有头行：没有 F/R/A/S（那是 M2 的事，决策 D10）
	for _, e := range doc.Entries {
		if !e.DigestOK {
			t.Errorf("%s 的条目头没有合法摘要", e.Path)
		}
		if strings.Contains(e.Raw, "F:") || strings.Contains(e.Raw, "S:") {
			t.Errorf("M1.5 的骨架条目不该有正文，实际 %q", e.Raw)
		}
	}

	// status：刚 build 完必须 CLEAN
	code, out, errb = f.run("status")
	if code != exitOK {
		t.Fatalf("status exit = %d，期望 0\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.Contains(out, "STALE        漂移 0 个") || !strings.Contains(out, "MISSING      缺条目 0 个") {
		t.Errorf("build 之后应无漂移:\n%s", out)
	}

	// verify：门禁语义 —— `CoveredBy` 必须按**前缀**比较基线。
	//
	// INDEX.md 里记的是 12 位摘要，而 dir 的 Files 给出 64 位 sha256：
	// 拿两者直接全等比较会永远判"已变"，于是刚 build 完 verify 就 exit 1
	// （而它打印的两个 src_id 一模一样）。这条断言就是那次端到端才暴露的缺陷的回归防线。
	if code, out, errb := f.run("verify"); code != exitOK {
		t.Fatalf("刚 build 完 verify 必须放行，实际 exit=%d\nstdout:%s\nstderr:%s", code, out, errb)
	}

	// read：条目正文原样、头行为 CLEAN
	code, out, errb = f.run("read", "main.go")
	if code != exitOK {
		t.Fatalf("read exit = %d，期望 0\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.HasPrefix(out, "CLEAN 覆盖集合与 当前清单 一致（索引建于 ") {
		t.Errorf("read 头行应恒为 CLEAN/STALE/...，且 dir 下不写 HEAD，实际 %q", strings.SplitN(out, "\n", 2)[0])
	}
	if !strings.Contains(out, "## main.go ") {
		t.Errorf("read 应给出条目块:\n%s", out)
	}
}

// I7′：身份必须是"源的函数"——`cp -R` 到别处（连 INDEX.md 一起）后仍然匹配。
//
// 夹具里刻意放一条**符号链接**：它是"复制方式是否保留链接语义"的探针，
// 没有它就测不出 `cp -r` 跟随链接造成的那种失效（见 copyTree 的注释）。
func TestDirCopyKeepsIdentity(t *testing.T) {
	f := newDirFixture(t)
	f.write("a.go", "package a\n")
	f.write("b/c.md", "# c\n")
	if err := os.Symlink("a.go", filepath.Join(f.root, "link.go")); err != nil {
		t.Fatal(err)
	}
	if code, out, errb := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\n%s\n%s", code, out, errb)
	}
	if !strings.Contains(f.readIndex(), "## link.go ") {
		t.Fatalf("符号链接必须被收录（它是项目里的一个文件）:\n%s", f.readIndex())
	}

	dst := copyTree(t, f.root)

	var out, errb bytes.Buffer
	if code := Main([]string{"status", "--repo", dst}, &out, &errb); code != exitOK {
		t.Fatalf("副本上的 status exit = %d，期望 0（I7′）\nstdout:%s\nstderr:%s", code, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "STALE        漂移 0 个") {
		t.Errorf("副本上不该报漂移:\n%s", out.String())
	}
}

// 自漂移回归：跑过命令之后 `<root>/.idx/stat.tsv` 会出现，
// 它**不能**让下一次 status 变脏（§9.1：写状态 → 清单变 → 报 STALE 的自激循环）。
func TestDirStateDirDoesNotSelfDrift(t *testing.T) {
	f := newDirFixture(t)
	f.write("a.go", "package a\n")
	if code, _, errb := f.run("build"); code != exitOK {
		t.Fatalf("build 失败: %s", errb)
	}

	// --worktree 会写 stat 缓存（dir 下它的状态目录是 <root>/.idx/）
	if code, out, errb := f.run("status", "--worktree"); code != exitOK {
		t.Fatalf("status --worktree exit = %d\n%s\n%s", code, out, errb)
	}
	if _, err := os.Stat(filepath.Join(f.root, ".idx", "stat.tsv")); err != nil {
		t.Fatalf("dir 下应把缓存写到 <root>/.idx/stat.tsv: %v", err)
	}

	code, out, errb := f.run("status")
	if code != exitOK {
		t.Fatalf("写状态之后 status exit = %d，期望 0（自漂移）\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if strings.Contains(f.readIndex(), ".idx/") {
		t.Errorf("状态目录不该出现在索引里:\n%s", f.readIndex())
	}
}

func TestDirEditMakesItStale(t *testing.T) {
	f := newDirFixture(t)
	f.write("a.go", "package a\n")
	if code, _, errb := f.run("build"); code != exitOK {
		t.Fatalf("build 失败: %s", errb)
	}

	f.write("a.go", "package a\n\n// 改了。\n")

	code, out, _ := f.run("status")
	if code != exitDrift {
		t.Fatalf("改文件后 status exit = %d，期望 1\n%s", code, out)
	}
	if !strings.Contains(out, "STALE        漂移 1 个       a.go") {
		t.Errorf("应精确报出 a.go:\n%s", out)
	}

	// read 的 dir 变体头行：`未覆盖 **当前清单**`（不是 HEAD，决策 D16）
	code, out, _ = f.run("read", "a.go")
	if code != exitDrift {
		t.Fatalf("read exit = %d，期望 1\n%s", code, out)
	}
	if !strings.HasPrefix(out, "STALE 未覆盖 当前清单（") {
		t.Errorf("dir 下头行不该写 HEAD，实际 %q", strings.SplitN(out, "\n", 2)[0])
	}
}

// 新增文件 → MISSING（不是 STALE）；删掉文件 → ORPHAN。
func TestDirMissingAndOrphan(t *testing.T) {
	f := newDirFixture(t)
	f.write("a.go", "package a\n")
	f.write("b.go", "package b\n")
	if code, _, errb := f.run("build"); code != exitOK {
		t.Fatalf("build 失败: %s", errb)
	}

	f.write("new.go", "package new\n")
	if err := os.Remove(filepath.Join(f.root, "b.go")); err != nil {
		t.Fatal(err)
	}

	code, out, _ := f.run("status")
	// MISSING/ORPHAN 是正常状态，不是漂移 → exit 0（D2）
	if code != exitOK {
		t.Fatalf("status exit = %d，期望 0（MISSING/ORPHAN 不是错误）\n%s", code, out)
	}
	if !strings.Contains(out, "MISSING      缺条目 1 个     new.go") {
		t.Errorf("新增文件应报 MISSING:\n%s", out)
	}
	if !strings.Contains(out, "ORPHAN       幽灵条目 1 个   b.go") {
		t.Errorf("删掉的文件应报 ORPHAN:\n%s", out)
	}
}

// build 是源的函数：同一份内容重跑必须字节相同（§4.1 第 2 条：标记里不能有时间戳）。
func TestDirBuildIsIdempotent(t *testing.T) {
	f := newDirFixture(t)
	f.write("a.go", "package a\n")
	if code, _, errb := f.run("build"); code != exitOK {
		t.Fatalf("第一次 build 失败: %s", errb)
	}
	first := f.readIndex()

	if code, _, errb := f.run("build"); code != exitOK {
		t.Fatalf("第二次 build 失败: %s", errb)
	}
	if second := f.readIndex(); second != first {
		t.Errorf("同一份内容重跑 build 必须字节相同（否则每次重跑都是一个 diff）:\n第一次:\n%s\n第二次:\n%s", first, second)
	}
}

func TestDirBuildRevFlagRejected(t *testing.T) {
	f := newDirFixture(t)
	f.write("a.go", "package a\n")

	code, out, errb := f.run("build", "--rev", "HEAD")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2", code)
	}
	if out != "" {
		t.Errorf("stdout 应为空，实际 %q", out)
	}
	// G2 已在 M2 定义（D30）：`--rev` 在 dir 下被拒的理由不再是"语义未定义"，
	// 而是"这个 backend 没有 revision 概念"（§3.0.1 / D15）。
	if !strings.Contains(errb, "revision") {
		t.Errorf("应说明 dir 没有 revision 概念，实际 %q", errb)
	}
	if _, err := os.Stat(filepath.Join(f.root, indexFileName)); err == nil {
		t.Error("被拒绝的 build 不该写出 INDEX.md")
	}
}

// 覆盖集合为空 → 报错且**不写空索引**（PRD §8）。
func TestBuildRefusesEmptyCoverage(t *testing.T) {
	f := newDirFixture(t)
	f.write("logo.png", "\x89PNG\r\n\x1a\n")

	code, out, errb := f.run("build")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2\nstdout:%s", code, out)
	}
	if !strings.Contains(errb, "覆盖集合为空") {
		t.Errorf("应报覆盖集合为空，实际 %q", errb)
	}
	if _, err := os.Stat(filepath.Join(f.root, indexFileName)); err == nil {
		t.Error("覆盖集合为空时不许写空索引")
	}
}

// ── git 侧：build 与既有三个命令同源 ─────────────────────────────

func TestGitBuildLoop(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("pkg/b.md", "# b\n")
	head := f.commit("init")

	code, out, errb := f.run("build")
	if code != exitOK {
		t.Fatalf("build exit = %d，期望 0\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.Contains(out, "src_id "+head) {
		t.Errorf("git 的 src_id 必须是 HEAD 的 commit sha：\n%s", out)
	}

	// 刚 build 完 → 覆盖谓词为真 → verify 放行、status 无漂移
	if code, out, errb := f.run("verify"); code != exitOK {
		t.Fatalf("build 之后 verify 应放行，实际 exit=%d\n%s\n%s", code, out, errb)
	}
	code, out, _ = f.run("status")
	if code != exitOK || !strings.Contains(out, "STALE        漂移 0 个") {
		t.Fatalf("build 之后应无漂移（exit=%d）:\n%s", code, out)
	}

	// 条目头里的摘要必须来自 ls-tree（独立事实源）
	doc, err := indexfile.ParseDoc([]byte(f.read("INDEX.md")))
	if err != nil {
		t.Fatalf("INDEX.md 读不回来: %v", err)
	}
	for _, e := range doc.Entries {
		if e.Path == "a.go" && e.Digest != f.blobDigest("a.go") {
			t.Errorf("a.go 的基线摘要 %s != ls-tree 的 %s", e.Digest, f.blobDigest("a.go"))
		}
	}
}

// build 只索引**提交**，不索引工作区：改了没提交的内容不该进索引，
// 但工作区谓词（read/--worktree）必须看得见它。
func TestGitBuildIndexesCommitNotWorktree(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.commit("init")
	f.write("a.go", "package main\n\n// 未提交。\n")

	if code, out, errb := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\n%s\n%s", code, out, errb)
	}
	doc, err := indexfile.ParseDoc([]byte(f.read("INDEX.md")))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range doc.Entries {
		if e.Path != "a.go" {
			continue
		}
		if e.Digest != f.blobDigest("a.go") {
			t.Errorf("条目基线应来自提交，实际 %s != %s", e.Digest, f.blobDigest("a.go"))
		}
	}
	// 未提交的改动在读取时刻必须可见（PRD §7 判据 3）
	if code, out, _ := f.run("read", "a.go"); code != exitDrift {
		t.Errorf("未提交的改动必须被 read 看见，实际 exit=%d\n%s", code, out)
	}
}
