package indexfile

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// 切片 22：状态文件 rejected.tsv / retired.tsv（D27 / D28 / G9 收口）。
//
// 依据：ARCHITECTURE §6“丢弃的单条 S 写入 rejected.tsv（`<时间>\t<文件>\t<闸门>\t<原文>`）”、
// §2 布局、§4.1 第 2 条（标记里绝不能出现时间戳）、docs/plan/M2-接口冻结.md §3.4
// （Rejected/Retired 结构与 RFC3339 时间格式）、D27（retired 的原因列）、D28（闸门列取值）。
//
// 期望值全部是手算字面量：时间用 FixedZone 固定，格式串手算，不从被测实现反推。

// stateTime 是固定时间（+08:00），RFC3339 写法手算为 2026-10-13T16:09:56+08:00。
var stateTime = time.Date(2026, 10, 13, 16, 9, 56, 0, time.FixedZone("CST", 8*3600))

// 写一个状态文件夹具（不经被测实现）。
func writeStateFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("写夹具失败: %v", err)
	}
}

func readStateFile(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("读状态文件失败: %v", err)
	}
	return string(data)
}

// 与 §6 的格式定义逐字节一致：`<时间>\t<文件>\t<闸门>\t<原文>`，RFC3339，行尾 LF。
func TestAppendRejected_写入格式与规格一致(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "idx")
	if err := AppendRejected(dir, Rejected{Time: stateTime, Path: "src/a.go", Gate: "G1", Text: "约束 @issueTTL"}); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}

	want := "2026-10-13T16:09:56+08:00\tsrc/a.go\tG1\t约束 @issueTTL\n"
	if got := readStateFile(t, dir, "rejected.tsv"); got != want {
		t.Errorf("文件内容不符:\n 得到 %q\n 期望 %q", got, want)
	}

	// 权限：父目录 0700、文件 0600（冻结文档 §3.4）。
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat 状态目录失败: %v", err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("状态目录权限 = %v，期望 0700", fi.Mode().Perm())
	}
	fi, err = os.Stat(filepath.Join(dir, "rejected.tsv"))
	if err != nil {
		t.Fatalf("stat 状态文件失败: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("状态文件权限 = %v，期望 0600", fi.Mode().Perm())
	}
}

// 退役记录：D27 的 `<时间>\t<文件>\t<原因>\t<原文>`。
func TestAppendRetired_写入格式与规格一致(t *testing.T) {
	dir := t.TempDir()
	if err := AppendRetired(dir, Retired{
		Time: stateTime, Path: "src/b.go", Reason: "锚点消失",
		Text: "Redis key 前缀改动会同时影响登出逻辑 @keyPrefix",
	}); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}

	want := "2026-10-13T16:09:56+08:00\tsrc/b.go\t锚点消失\tRedis key 前缀改动会同时影响登出逻辑 @keyPrefix\n"
	if got := readStateFile(t, dir, "retired.tsv"); got != want {
		t.Errorf("文件内容不符:\n 得到 %q\n 期望 %q", got, want)
	}
}

// 转义安全：原文里的 TAB 与换行必须转义成 `\t` / `\n`（否则自己写出的文件会被
// “列数不符”判据误伤），且读回必须与原字符串逐字节相同。
func TestAppendRead_含制表符与换行的原文原样读回(t *testing.T) {
	dirty := "含\t制表符、含\n换行、含\\反斜杠、含\r回车 @anchor"

	dir := t.TempDir()
	in := Rejected{Time: stateTime, Path: "src/a\tb.go", Gate: "S3:长度", Text: dirty}
	if err := AppendRejected(dir, in); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}

	// 写入形态：一条记录恒占一行、恒四列——TAB 只出现在分隔位上。
	raw := readStateFile(t, dir, "rejected.tsv")
	if n := strings.Count(raw, "\t"); n != 3 {
		t.Errorf("写入行含 %d 个 TAB，期望恰好 3 个（4 列）: %q", n, raw)
	}
	if n := strings.Count(raw, "\n"); n != 1 {
		t.Errorf("写入内容含 %d 个换行，期望恰好 1 个（记录末尾）: %q", n, raw)
	}
	if !strings.HasSuffix(raw, "\\t制表符、含\\n换行、含\\\\反斜杠、含\\r回车 @anchor\n") {
		t.Errorf("转义形态不符: %q", raw)
	}

	got, err := ReadRejected(dir)
	if err != nil {
		t.Fatalf("读取不该报错: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("期望 1 条记录，得到 %d 条: %#v", len(got), got)
	}
	if !got[0].Time.Equal(in.Time) || got[0].Path != in.Path || got[0].Gate != in.Gate || got[0].Text != in.Text {
		t.Errorf("往返不符:\n 得到 %#v\n 期望 %#v", got[0], in)
	}
}

// 退役记录走同一套转义规则。
func TestAppendRead_Retired往返(t *testing.T) {
	in := Retired{Time: stateTime, Path: "src/中文 目录/文件.go", Reason: "锚点消失", Text: "第一条\n第二条\t带制表符"}
	dir := t.TempDir()
	if err := AppendRetired(dir, in); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}
	got, err := ReadRetired(dir)
	if err != nil {
		t.Fatalf("读取不该报错: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("期望 1 条记录，得到 %d 条", len(got))
	}
	if !got[0].Time.Equal(in.Time) || got[0].Path != in.Path || got[0].Reason != in.Reason || got[0].Text != in.Text {
		t.Errorf("往返不符:\n 得到 %#v\n 期望 %#v", got[0], in)
	}
}

// Append 是纯追加：已有行一个字节都不动（O_APPEND，不重写、不排序）。
func TestAppend_纯追加_已有行不动(t *testing.T) {
	dir := t.TempDir()
	first := Rejected{Time: stateTime, Path: "src/a.go", Gate: "G1", Text: "第一条 @x"}
	second := Rejected{Time: stateTime.Add(time.Second), Path: "src/b.go", Gate: "G2", Text: "第二条 @y"}
	third := Rejected{Time: stateTime.Add(2 * time.Second), Path: "src/c.go", Gate: "S4:条数", Text: "第三条 @z"}

	if err := AppendRejected(dir, first); err != nil {
		t.Fatalf("追加第一条不该报错: %v", err)
	}
	if err := AppendRejected(dir, second); err != nil {
		t.Fatalf("追加第二条不该报错: %v", err)
	}
	before := readStateFile(t, dir, "rejected.tsv")

	if err := AppendRejected(dir, third); err != nil {
		t.Fatalf("追加第三条不该报错: %v", err)
	}
	after := readStateFile(t, dir, "rejected.tsv")
	if !strings.HasPrefix(after, before) {
		t.Errorf("追加改动了已有行:\n 追加前 %q\n 追加后 %q", before, after)
	}
	if after != before+"2026-10-13T16:09:58+08:00\tsrc/c.go\tS4:条数\t第三条 @z\n" {
		t.Errorf("追加结果不符:\n 得到 %q", after)
	}
}

// 文件不存在 → (nil, nil)：没被丢弃过不是错误（与 localcfg 的“没配过模型”同构）。
func TestRead_文件不存在_返回nil且不报错(t *testing.T) {
	dir := t.TempDir()
	gotRejected, err := ReadRejected(dir)
	if err != nil {
		t.Fatalf("rejected.tsv 不存在不该报错: %v", err)
	}
	if gotRejected != nil {
		t.Errorf("期望 nil，得到 %#v", gotRejected)
	}

	gotRetired, err := ReadRetired(filepath.Join(dir, "根本没有这个目录"))
	if err != nil {
		t.Fatalf("retired.tsv 不存在不该报错: %v", err)
	}
	if gotRetired != nil {
		t.Errorf("期望 nil，得到 %#v", gotRetired)
	}
}

// 存在但为空 → 空结果（不是错误，也不是一条空记录）。
func TestRead_空文件_返回空且不报错(t *testing.T) {
	dir := t.TempDir()
	writeStateFile(t, dir, "rejected.tsv", "")
	writeStateFile(t, dir, "retired.tsv", "\n")

	gotRejected, err := ReadRejected(dir)
	if err != nil || gotRejected != nil {
		t.Errorf("空文件应读回 nil 且不报错，得到 %#v, %v", gotRejected, err)
	}
	gotRetired, err := ReadRetired(dir)
	if err != nil || gotRetired != nil {
		t.Errorf("只有空行的文件应读回 nil 且不报错，得到 %#v, %v", gotRetired, err)
	}
}

// 列数不符 → error：让“文件被改坏”可见，而不是静默少几条（冻结文档 §3.4）。
func TestRead_列数不符_报错(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"三列", "2026-10-13T16:09:56+08:00\tsrc/a.go\tG1\n"},
		{"五列", "2026-10-13T16:09:56+08:00\tsrc/a.go\tG1\t文本\t多出来的一列\n"},
		{"只有一列", "2026-10-13T16:09:56+08:00\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeStateFile(t, dir, "rejected.tsv", tc.content)
			got, err := ReadRejected(dir)
			if err == nil {
				t.Fatalf("列数不符必须报错，却返回 %#v", got)
			}
			if got != nil {
				t.Errorf("报错时不该返回半份结果，得到 %#v", got)
			}
		})
	}
}

// 时间列不是 RFC3339 → error（时间格式是冻结契约的一部分，读不回来就必须说）。
func TestRead_时间格式非法_报错(t *testing.T) {
	dir := t.TempDir()
	writeStateFile(t, dir, "retired.tsv", "昨天\tsrc/a.go\t锚点消失\t约束 @x\n")
	got, err := ReadRetired(dir)
	if err == nil {
		t.Fatalf("非法时间必须报错，却返回 %#v", got)
	}
	if got != nil {
		t.Errorf("报错时不该返回半份结果，得到 %#v", got)
	}

	// rejected.tsv 走的是另一条分支（两个读函数各自解析时间列），同样要有反例。
	dirRejected := t.TempDir()
	writeStateFile(t, dirRejected, "rejected.tsv", "昨天\tsrc/a.go\tG1\t约束 @x\n")
	if got, err := ReadRejected(dirRejected); err == nil {
		t.Fatalf("rejected.tsv 的非法时间必须报错，却返回 %#v", got)
	}
}

// 列数不符在 retired.tsv 上同样报错（两个读函数各自的错误分支都要有反例）。
func TestReadRetired_列数不符_报错(t *testing.T) {
	dir := t.TempDir()
	writeStateFile(t, dir, "retired.tsv", "2026-10-13T16:09:56+08:00\tsrc/a.go\t锚点消失\n")
	if got, err := ReadRetired(dir); err == nil {
		t.Fatalf("列数不符必须报错，却返回 %#v", got)
	}
}

// 文件存在但读不出来（权限）→ error：读不出来与"没记录过"是两回事，不能静默当空。
func TestRead_文件不可读时报错(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("以 root 运行时权限位对读操作无效，这条测试没有意义")
	}
	dir := t.TempDir()
	writeStateFile(t, dir, "rejected.tsv", "2026-10-13T16:09:56+08:00\tsrc/a.go\tG1\t约束 @x\n")
	if err := os.Chmod(filepath.Join(dir, "rejected.tsv"), 0o000); err != nil {
		t.Fatalf("改权限失败: %v", err)
	}
	if got, err := ReadRejected(dir); err == nil {
		t.Fatalf("不可读的状态文件必须报错，却返回 %#v", got)
	}
}

// 写失败必须报错：不可复现的 IO 失败用插入点构造（见 state.go 的 appendWrite）。
// 本测试临时替换包级插入点并在结束时恢复——它不与其他测试共享可变状态（无 t.Parallel）。
func TestAppend_写入失败时报错(t *testing.T) {
	orig := appendWrite
	appendWrite = func(*os.File, string) (int, error) { return 0, errors.New("磁盘满") }
	defer func() { appendWrite = orig }()

	dir := t.TempDir()
	if err := AppendRejected(dir, Rejected{Time: stateTime, Path: "a.go", Gate: "G1", Text: "x"}); err == nil {
		t.Error("写入失败时必须报错（否则就是静默丢失一条丢弃记录）")
	}
	if err := AppendRetired(dir, Retired{Time: stateTime, Path: "a.go", Reason: "锚点消失", Text: "x"}); err == nil {
		t.Error("写入失败时必须报错")
	}
}

// 未知转义序列 → error：写入端只可能产生 `\\` `\t` `\n` `\r` 四种，
// 别的一律说明文件被人工改坏（对应“孤立的反斜杠”同理）。
func TestRead_未知转义_报错(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"未知转义", "2026-10-13T16:09:56+08:00\tsrc/a.go\tG1\t文本\\q结尾\n"},
		{"孤立反斜杠", "2026-10-13T16:09:56+08:00\tsrc/a.go\tG1\t文本\\\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeStateFile(t, dir, "rejected.tsv", tc.content)
			if got, err := ReadRejected(dir); err == nil {
				t.Fatalf("必须报错，却返回 %#v", got)
			}
		})
	}
}

// 空行跳过、CRLF 容错：手工编辑器会留下行尾与空行，这些不是记录也不是损坏。
func TestRead_空行与CRLF容错(t *testing.T) {
	dir := t.TempDir()
	content := "2026-10-13T16:09:56+08:00\tsrc/a.go\tG1\t第一条 @x\r\n" +
		"\r\n" +
		"2026-10-13T16:09:57+08:00\tsrc/b.go\tG2\t第二条 @y\n"
	writeStateFile(t, dir, "rejected.tsv", content)

	got, err := ReadRejected(dir)
	if err != nil {
		t.Fatalf("读取不该报错: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("期望 2 条记录，得到 %d 条: %#v", len(got), got)
	}
	if got[0].Text != "第一条 @x" || got[1].Text != "第二条 @y" {
		t.Errorf("记录内容不符: %#v", got)
	}
}

// 追加时状态目录不存在 → 创建（0700），父目录层级也要建出来。
func TestAppend_创建缺失的状态目录(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b", "idx")
	if err := AppendRetired(dir, Retired{Time: stateTime, Path: "src/a.go", Reason: "锚点消失", Text: "约束 @x"}); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("状态目录应被创建: %v", err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("状态目录权限 = %v，期望 0700", fi.Mode().Perm())
	}
}

// 追加失败必须报错：状态目录被一个同名文件占住时，MkdirAll 会失败。
func TestAppend_状态目录不可用时报错(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "blocked")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("造夹具失败: %v", err)
	}
	if err := AppendRejected(filepath.Join(blocker, "idx"), Rejected{Time: stateTime, Path: "a.go", Gate: "G1", Text: "x"}); err == nil {
		t.Error("状态目录建不出来时必须报错")
	}
}

// 目标文件路径已被一个目录占住 → OpenFile 失败，必须报错而不是静默丢记录。
func TestAppend_目标文件不可写时报错(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "rejected.tsv"), 0o700); err != nil {
		t.Fatalf("造夹具失败: %v", err)
	}
	if err := AppendRejected(dir, Rejected{Time: stateTime, Path: "a.go", Gate: "G1", Text: "x"}); err == nil {
		t.Error("目标文件打不开时必须报错")
	}
}

// §4.1 第 2 条：标记里绝不能出现时间戳。整份 INDEX.md 的字节与状态记录的时间无关——
// 换一个时间重来一遍，文档必须逐字节相同，且不含任何时间戳字样。
func TestFormatDoc_时间戳绝不进INDEX(t *testing.T) {
	e, err := NewEntryWithBody("src/auth/session.go", "8f4b2c1d9e0a", archFixtureBody)
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	entries := []Entry{e}

	// 第一次：状态记录用 stateTime。
	dirA := t.TempDir()
	if err := AppendRejected(dirA, Rejected{Time: stateTime, Path: "src/auth/session.go", Gate: "G1", Text: "约束 @issueTTL"}); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}
	if err := AppendRetired(dirA, Retired{Time: stateTime, Path: "src/auth/session.go", Reason: "锚点消失", Text: "约束 @issueTTL"}); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}
	docA, err := FormatDoc(docTestMarker, entries)
	if err != nil {
		t.Fatalf("组装文档不该报错: %v", err)
	}

	// 第二次：换一个时间。
	dirB := t.TempDir()
	if err := AppendRejected(dirB, Rejected{Time: stateTime.Add(48 * time.Hour), Path: "src/auth/session.go", Gate: "G1", Text: "约束 @issueTTL"}); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}
	docB, err := FormatDoc(docTestMarker, entries)
	if err != nil {
		t.Fatalf("组装文档不该报错: %v", err)
	}

	if docA != docB {
		t.Errorf("INDEX.md 随状态记录的时间变了:\n %q\n %q", docA, docB)
	}
	if !strings.Contains(docA, archFixtureRaw) {
		t.Errorf("夹具条目未出现在文档里:\n%q", docA)
	}
	for _, bad := range []string{"2026", "2026-10-13", "16:09:56", "CST", "T16:"} {
		if strings.Contains(docA, bad) {
			t.Errorf("INDEX.md 里出现了时间戳字样 %q:\n%q", bad, docA)
		}
	}
	if re := regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}`); re.MatchString(docA) {
		t.Errorf("INDEX.md 里出现了 RFC3339 形状的时间戳:\n%q", docA)
	}
}

// 时间格式是 time.RFC3339：与手工算出的字面量比对（不靠 Go 常量自身反推）。
func TestAppend_时间格式为RFC3339(t *testing.T) {
	dir := t.TempDir()
	if err := AppendRejected(dir, Rejected{Time: stateTime, Path: "a.go", Gate: "G1", Text: "x"}); err != nil {
		t.Fatalf("追加不该报错: %v", err)
	}
	line := readStateFile(t, dir, "rejected.tsv")
	ts := strings.SplitN(strings.TrimSuffix(line, "\n"), "\t", 2)[0]
	if ts != "2026-10-13T16:09:56+08:00" {
		t.Errorf("时间列 = %q，期望 2026-10-13T16:09:56+08:00", ts)
	}
}

// 读回的记录顺序 = 文件顺序（状态文件是追加日志，不改写、不重排）。
func TestRead_保持文件顺序(t *testing.T) {
	dir := t.TempDir()
	want := []Rejected{
		{Time: stateTime, Path: "src/a.go", Gate: "G1", Text: "第一条 @x"},
		{Time: stateTime.Add(time.Second), Path: "src/b.go", Gate: "G2", Text: "第二条 @y"},
		{Time: stateTime.Add(2 * time.Second), Path: "src/c.go", Gate: "G3", Text: "第三条 @z"},
	}
	for _, r := range want {
		if err := AppendRejected(dir, r); err != nil {
			t.Fatalf("追加不该报错: %v", err)
		}
	}
	got, err := ReadRejected(dir)
	if err != nil {
		t.Fatalf("读取不该报错: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("期望 %d 条，得到 %d 条", len(want), len(got))
	}
	for i := range want {
		// 时间用 Equal（读回来的 Location 是重建的，指针不可比），其余字段逐个比。
		if !got[i].Time.Equal(want[i].Time) || got[i].Path != want[i].Path ||
			got[i].Gate != want[i].Gate || got[i].Text != want[i].Text {
			t.Errorf("第 %d 条不符:\n 得到 %#v\n 期望 %#v", i, got[i], want[i])
		}
	}
}
