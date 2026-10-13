package svnsrc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 白盒测试：这些是纯函数/常量逻辑，不需要 svn 夹具，所以放在包内。
// 夹具类测试在 svnsrc_test.go（外部包，只走公共 API）。

// TestParseSvnversion 钉住 Identify 的解析口径。
//
// 期望值来自 `svnversion` 的**权威输出形态**（`svnversion --help` 的示例：
// `4168M` / `4123:4168MS`），以及本机实测（混合修订的仓库根节点停在 r0，
// 所以常态是 `0:4168` 这种范围）。
func TestParseSvnversion(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"4168", "4168", false},        // 单一修订
		{"0:4168", "4168", false},      // 混合修订（svn 常态）
		{"4168M", "4168", false},       // 有本地改动 → 后缀必须丢掉
		{"4123:4168MS", "4168", false}, // 混合 + 改动 + 切换
		{"4168S", "4168", false},       // switched
		{"4168P", "4168", false},       // partial
		{"0", "0", false},              // 刚建的工作副本
		{" 4168 ", "", true},           // 调用方负责 TrimSpace；这里不接受空白
		{"", "", true},
		{"目录 未版本控制", "", true}, // 实测：非工作副本上 svnversion 是 exit 0 + 本地化文本
		{"Unversioned directory", "", true},
		{"1:2:3", "", true},
		{"x4168", "", true},
	}
	for _, c := range cases {
		got, err := parseSvnversion(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("parseSvnversion(%q) = %q, want error", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseSvnversion(%q) 出错: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("parseSvnversion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestSvnSymlinkTarget 钉住 svn 的符号链接表示。
//
// 依据：实测 `svn cat -r HEAD link.go` 的字节是 `link ` 前缀 + 目标（无换行）。
// 剥离它才能满足契约里"Read 返回链接目标本身"（blob 语义）。
func TestSvnSymlinkTarget(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"link main.go", "main.go", true},
		{"link .../../etc/passwd", ".../../etc/passwd", true},
		{"link ", "", true}, // 空目标：形态上仍是链接
		{"linka.txt", "", false},
		{"link", "", false},
		{"LINK a.txt", "", false},
		{"package main\n", "", false},
		{"", "", false},
		{"link target\n", "target\n", true}, // 换行是目标的一部分（svn 不补换行，收到什么就是什么）
	}
	for _, c := range cases {
		got, ok := svnSymlinkTarget([]byte(c.in))
		if ok != c.wantOK || got != c.want {
			t.Errorf("svnSymlinkTarget(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.wantOK)
		}
	}
}

// TestBaselineMatches 钉住 12 位前缀基线的比较口径（与 dirsrc/statcache 同一条规则）。
func TestBaselineMatches(t *testing.T) {
	const full = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := []struct {
		current, baseline string
		want              bool
	}{
		{full, full, true},
		{full, full[:12], true}, // INDEX.md 里的形态：12 位前缀
		{full, "", false},       // 基线缺失/非法 → 判为已变（不能因为"空前缀恒等"放行）
		{full, "ffffffffffff", false},
		{full, strings.Repeat("0", 80), false}, // 基线比当前还长 → 形态不对，判为已变
		{"", "0123456789ab", false},            // 文件没了（cur 为空）
		{full, full[:1], true},
	}
	for _, c := range cases {
		if got := baselineMatches(c.current, c.baseline); got != c.want {
			t.Errorf("baselineMatches(%q, %q) = %v, want %v", c.current, c.baseline, got, c.want)
		}
	}
}

// TestWithDefaultTimeout 钉住兜底超时：调用方给了 deadline 就不覆盖（否则会把
// CLI 的 --timeout 悄悄改短，或者把提交路径卡在我们的常量上）。
func TestWithDefaultTimeout(t *testing.T) {
	noDeadline, cancel := withDefaultTimeout(context.Background())
	defer cancel()
	dl, ok := noDeadline.Deadline()
	if !ok {
		t.Fatal("没有 deadline 时必须兜底一个")
	}
	if remaining := time.Until(dl); remaining <= 0 || remaining > svnTimeout {
		t.Errorf("兜底 deadline 剩余 %v，want (0, %v]", remaining, svnTimeout)
	}

	parent, parentCancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer parentCancel()
	inherited, cancel2 := withDefaultTimeout(parent)
	defer cancel2()
	got, ok := inherited.Deadline()
	want, _ := parent.Deadline()
	if !ok || !got.Equal(want) {
		t.Errorf("调用方已有 deadline 时必须保持：got %v, want %v", got, want)
	}
}

// TestParseStatusXML 用一段**照实测抄下来的** svn status --xml 输出驱动解析器。
//
// 期望值手数自这段文本（4 个 entry：目录 .、受控 normal、已忽略 ignored、未版本控制 unversioned）。
func TestParseStatusXML(t *testing.T) {
	const sample = `<?xml version="1.0" encoding="UTF-8"?>
<status>
<target
   path=".">
<entry
   path=".">
<wc-status
   item="normal"
   revision="0"
   props="none">
</wc-status>
</entry>
<entry
   path="a.txt">
<wc-status
   item="modified"
   revision="1"
   props="none">
</wc-status>
</entry>
<entry
   path="ignored.log">
<wc-status
   props="none"
   item="ignored">
</wc-status>
</entry>
<entry
   path="unver.txt">
<wc-status
   item="unversioned"
   props="none">
</wc-status>
</entry>
</target>
</status>
`
	entries, err := parseStatusXML([]byte(sample))
	if err != nil {
		t.Fatalf("parseStatusXML 出错: %v", err)
	}
	want := []statusEntry{
		{Path: ".", Item: "normal"},
		{Path: "a.txt", Item: "modified"},
		{Path: "ignored.log", Item: "ignored"},
		{Path: "unver.txt", Item: "unversioned"},
	}
	if len(entries) != len(want) {
		t.Fatalf("entries = %+v, want %+v", entries, want)
	}
	for i, w := range want {
		if entries[i] != w {
			t.Errorf("entries[%d] = %+v, want %+v", i, entries[i], w)
		}
	}

	if _, err := parseStatusXML([]byte("这不是 XML")); err == nil {
		t.Error("非法 XML 必须报错，不能静默返回空清单（那会让 Files 变成空集合）")
	}
	if got, err := parseStatusXML([]byte(`<?xml version="1.0"?><status></status>`)); err != nil || len(got) != 0 {
		t.Errorf("空状态应当是空清单 + nil 错误：%v %v", got, err)
	}
}

// TestRunTool_FailureModes 钉住子进程入口的三条失败分支，它们的区别是有意义的：
//
//	找不到可执行文件 / 启动失败 → -1 + err（环境问题）
//	退出码非零                  → 真实退出码 + err（命令用错了）
//	ctx 被取消                  → -1 + err（超时/中断，不是 svn 的错）
//
// 把"没装 svn"报成"svn 退出码 1"会让用户按错的线索查（这是 §3.0 的实测教训）。
func TestRunTool_FailureModes(t *testing.T) {
	ctx := context.Background()

	if _, code, err := runTool(ctx, "definitely-not-a-real-binary-xyz", "", "--help"); err == nil || code != -1 {
		t.Errorf("不存在的二进制：code = %d, err = %v, want -1 + error", code, err)
	}

	if _, code, err := runTool(ctx, "false", ""); err == nil || code != 1 {
		t.Errorf("退出码 1：code = %d, err = %v, want 1 + error", code, err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, code, err := runTool(cancelled, "svn", "", "--version"); err == nil || code != -1 {
		t.Errorf("已取消的 ctx：code = %d, err = %v, want -1 + error", code, err)
	}
}

// TestRepo_AbsPathRejectsEscapes 钉住路径校验：INDEX.md 是外部输入，
// `..` 逃逸与绝对路径必须在**读盘之前**被拒（否则 Read 能读工作副本外的文件）。
func TestRepo_AbsPathRejectsEscapes(t *testing.T) {
	r := &Repo{root: t.TempDir()}
	for _, bad := range []string{"", "../x", "/etc/passwd", "a/../../x"} {
		if _, err := r.absPath(bad); err == nil {
			t.Errorf("absPath(%q) = nil error, want error", bad)
		}
	}
	// 越界路径在 isFile/isDir 上必须退化成 false（它们是 Changed 的过滤器）。
	if r.isFile("../x") || r.isDir("../x") {
		t.Error("越界路径必须被判为「不是文件、也不是目录」")
	}

	// 正常相对路径：文件/目录都认得出来。
	if err := os.MkdirAll(filepath.Join(r.root, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.root, "a.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !r.isFile("a.go") || !r.isDir("pkg") {
		t.Error("isFile/isDir 认不出普通文件与目录")
	}
	if r.isFile("pkg") || r.isDir("a.go") {
		t.Error("isFile/isDir 把文件与目录搞反了")
	}
}

// TestDigestOfPath_NonRegularFile 钉住"非普通文件算不了摘要就报错"：
// 对 FIFO 调 ReadFile 会永久阻塞，静默返回空摘要则会把"读不到"变成"没变化"。
func TestDigestOfPath_NonRegularFile(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "pipe")
	if err := exec.Command("mkfifo", pipe).Run(); err != nil {
		t.Skipf("本机没有 mkfifo：%v", err)
	}
	r := &Repo{root: root}
	if _, err := r.digestOfPath(context.Background(), "pipe"); err == nil {
		t.Error("FIFO 摘要必须报错")
	}
	// 不存在的路径是**正常结论**（集合内被删了），不是环境故障 → 空摘要 + nil。
	digest, err := r.digestOfPath(context.Background(), "gone.txt")
	if err != nil || digest != "" {
		t.Errorf("不存在的路径应当返回 (\"\", nil)，得到 (%q, %v)", digest, err)
	}
}

// TestOpen_WithoutPATH 钉住"svn 不在 PATH"报的是环境问题，而不是
// 伪装成"这不是工作副本"（两者对用户的行动完全不同：装工具 vs 换目录）。
func TestOpen_WithoutPATH(t *testing.T) {
	t.Setenv("PATH", "")
	_, err := Open(context.Background(), t.TempDir())
	if err == nil {
		t.Fatal("PATH 里没有 svn 时 Open 必须报错")
	}
	if !strings.Contains(err.Error(), "svn") {
		t.Errorf("错误信息应当点明是 svn 可执行文件的问题：%v", err)
	}
}

// TestDigestOfPath_StatError 钉住"取不到文件信息"（不是"不存在"）必须报错：
// 权限不足与文件被删是两回事，后者是正常结论（集合内被删了），前者是环境故障。
func TestDigestOfPath_StatError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("以 root 运行时权限位无效")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)
	if _, err := os.Lstat(filepath.Join(locked, "x")); err == nil {
		t.Skip("权限位在这个文件系统上无效")
	}

	r := &Repo{root: root}
	if _, err := r.digestOfPath(context.Background(), "locked/x"); err == nil {
		t.Error("取不到文件信息时必须报错，不能当成「没变化」")
	}
}
