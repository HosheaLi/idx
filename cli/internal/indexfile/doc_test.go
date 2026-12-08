package indexfile

import (
	"reflect"
	"strings"
	"testing"
)

// 切片 8：骨架条目构造（NewEntry）与整份 INDEX.md 序列化（FormatDoc）。
//
// 依据：docs/plan/archive/M1.5-接口冻结.md §3.2（签名与往返契约冻结）、
// ARCHITECTURE §4（INDEX.md 完整格式：标题行、标记行、说明引用、条目块）、
// §4.1（标记三条硬规则，第 2 条：不得含时间戳）、§4.1.1、§3.3（每条目摘要 12 hex）。
//
// 本文件的期望值全部是**手算字面量**，抄自 ARCHITECTURE §4 的代码块与冻结文档，
// 不从被测实现反推：标题与说明文本各写一份，实现改错时测试必须红。

// 固定文本（手抄自 ARCHITECTURE §4 的 markdown 代码块，逐字节）。
const (
	wantTitle = "# 代码索引"
	wantHint  = "> 本文件是索引快照，不包含新鲜度信息。请用 `idx read <path>` 读取（会先报新鲜度），\n" +
		"> 或先跑 `idx status`。"
)

// FormatDoc 用的标记与它序列化后的那一行（手算：json.Marshal 按结构体字段序输出
// v / src_kind / src_id / cov，Model/Prompt 为空被 omitempty 省略）。
var (
	docTestMarker = Marker{
		Version: MarkerVersion,
		SrcKind: KindGit,
		SrcID:   "0123456789abcdef0123456789abcdef01234567",
		Cov:     "8f4b2c1d9e0a",
	}
	wantMarkerLine = `<!-- idx-state: {"v":4,"src_kind":"git","src_id":"0123456789abcdef0123456789abcdef01234567","cov":"8f4b2c1d9e0a"} -->`
)

// 两条骨架条目的期望值（手算字面量）。
var (
	wantEntryA = Entry{Path: "src/a.go", Digest: "111111111111", DigestOK: true, Raw: "## src/a.go 111111111111"}
	wantEntryB = Entry{Path: "src/b/c.go", Digest: "222222222222", DigestOK: true, Raw: "## src/b/c.go 222222222222"}
)

// 往返：ParseDoc(FormatDoc(m, es)) 得到同一个 Marker（HasMarker == true）与逐字段相等的
// entries（冻结文档 §3.2）。
func TestFormatDoc_往返两条目(t *testing.T) {
	out, err := FormatDoc(docTestMarker, []Entry{wantEntryA, wantEntryB})
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}

	got, err := ParseDoc([]byte(out))
	if err != nil {
		t.Fatalf("FormatDoc 的输出必须能被 ParseDoc 读回，却报错: %v", err)
	}
	if !got.HasMarker {
		t.Fatal("HasMarker 应为 true")
	}
	if got.Marker != docTestMarker {
		t.Errorf("Marker 不符:\n 得到 %+v\n 期望 %+v", got.Marker, docTestMarker)
	}
	if !reflect.DeepEqual(got.Entries, []Entry{wantEntryA, wantEntryB}) {
		t.Errorf("条目不符:\n 得到 %#v\n 期望 %#v", got.Entries, []Entry{wantEntryA, wantEntryB})
	}
}

// 零条目：骨架阶段 / 刚建索引还没生成条目时就是这个形状——标记在、条目区为空。
func TestFormatDoc_往返零条目(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []Entry
	}{
		{"空切片", []Entry{}},
		{"nil 切片", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := FormatDoc(docTestMarker, tc.entries)
			if err != nil {
				t.Fatalf("合法输入不该报错: %v", err)
			}

			got, err := ParseDoc([]byte(out))
			if err != nil {
				t.Fatalf("零条目的输出必须能被 ParseDoc 读回，却报错: %v", err)
			}
			if !got.HasMarker {
				t.Fatal("HasMarker 应为 true")
			}
			if got.Marker != docTestMarker {
				t.Errorf("Marker 不符:\n 得到 %+v\n 期望 %+v", got.Marker, docTestMarker)
			}
			if len(got.Entries) != 0 {
				t.Errorf("期望零条目，得到 %#v", got.Entries)
			}
		})
	}
}

// 输出字节精确：标题 + 标记行 + 说明引用 + 条目区，块间恰好一个空行，末尾单个 \n。
func TestFormatDoc_输出字节精确(t *testing.T) {
	got, err := FormatDoc(docTestMarker, []Entry{wantEntryA, wantEntryB})
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}

	want := wantTitle + "\n" +
		"\n" +
		wantMarkerLine + "\n" +
		"\n" +
		wantHint + "\n" +
		"\n" +
		"## src/a.go 111111111111\n" +
		"\n" +
		"## src/b/c.go 222222222222\n"
	if got != want {
		t.Errorf("整份文档不符:\n 得到 %q\n 期望 %q", got, want)
	}

	// 末尾单个 \n：多一个就多一行空行，少一个就不是"行尾为 LF"的文本文件。
	if !strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n") {
		t.Errorf("输出必须以单个 \\n 结尾，得到结尾 %q", got[len(got)-3:])
	}
	// 任何位置都不许出现连续两个空行（块间恰好一个空行）。
	if strings.Contains(got, "\n\n\n") {
		t.Errorf("出现连续空行（块间应恰好一个空行）:\n%q", got)
	}
}

// 零条目的输出同样以单个 \n 结尾：说明引用之后直接收尾，不留孤立空行。
func TestFormatDoc_零条目输出字节精确(t *testing.T) {
	got, err := FormatDoc(docTestMarker, nil)
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}

	want := wantTitle + "\n" +
		"\n" +
		wantMarkerLine + "\n" +
		"\n" +
		wantHint + "\n"
	if got != want {
		t.Errorf("整份文档不符:\n 得到 %q\n 期望 %q", got, want)
	}
	if !strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n") {
		t.Errorf("输出必须以单个 \\n 结尾，得到结尾 %q", got[len(got)-3:])
	}
}

// 条目正文按原样字节写出：read 的承诺是"读出来的东西必须与写进去的逐字节相同"（§1.1），
// 重新序列化会重排字段行，那是格式漂移而不是格式化。
func TestFormatDoc_保留条目正文原样字节(t *testing.T) {
	full := Entry{
		Path:     "src/auth/session.go",
		Digest:   "8f4b2c1d9e0a",
		DigestOK: true,
		Raw: "## src/auth/session.go 8f4b2c1d9e0a\n" +
			"F: 管理登录会话的签发与校验，是 auth 层唯一的会话入口\n" +
			"S: 会话 TTL 必须 ≤ token 自身 exp @issueTTL",
	}
	out, err := FormatDoc(docTestMarker, []Entry{full})
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	if !strings.Contains(out, full.Raw) {
		t.Errorf("条目正文未被原样保留:\n得到 %q\n期望包含 %q", out, full.Raw)
	}

	got, err := ParseDoc([]byte(out))
	if err != nil {
		t.Fatalf("读回报错: %v", err)
	}
	if len(got.Entries) != 1 || got.Entries[0].Raw != full.Raw {
		t.Errorf("往返后正文被改写:\n 得到 %#v\n 期望 Raw=%q", got.Entries, full.Raw)
	}
}

// FormatDoc 是源的函数（ARCHITECTURE §4.1 第 2 条）：同一输入连算两次字节相同——
// 含时间戳会让每次重跑都产生一个 diff，实测导致无限提交循环。
func TestFormatDoc_幂等连算两次字节相同(t *testing.T) {
	first, err := FormatDoc(docTestMarker, []Entry{wantEntryA, wantEntryB})
	if err != nil {
		t.Fatalf("第一次调用不该报错: %v", err)
	}
	second, err := FormatDoc(docTestMarker, []Entry{wantEntryA, wantEntryB})
	if err != nil {
		t.Fatalf("第二次调用不该报错: %v", err)
	}
	if first != second {
		t.Errorf("连算两次字节不同:\n 第一次 %q\n 第二次 %q", first, second)
	}
}

// FormatDoc 不得就地改写调用方的切片（条目的 Raw 是 read 的原样字节来源，被改写会
// 让"读出来的与写进去的相同"当场失效）。
func TestFormatDoc_不修改调用方切片(t *testing.T) {
	entries := []Entry{wantEntryA, wantEntryB}
	snapshot := append([]Entry(nil), entries...)

	if _, err := FormatDoc(docTestMarker, entries); err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	if !reflect.DeepEqual(entries, snapshot) {
		t.Errorf("调用方切片被改写:\n 得到 %#v\n 期望 %#v", entries, snapshot)
	}
}

// 非法标记必须拒绝序列化（沿用 FormatMarker 的判据，§3.2），且**不返回半份文档**：
// 返回半截文本会被当成"写成功了"，把"索引被改坏"伪装成"一切正常"。
func TestFormatDoc_非法标记_报错且不返回半份文档(t *testing.T) {
	valid := Marker{Version: MarkerVersion, SrcKind: KindGit, SrcID: "abc", Cov: "8f4b2c1d9e0a"}
	with := func(mut func(*Marker)) Marker {
		m := valid
		mut(&m)
		return m
	}

	tests := []struct {
		name string
		m    Marker
	}{
		{"版本 v2", with(func(m *Marker) { m.Version = 2 })},
		{"版本 v3", with(func(m *Marker) { m.Version = 3 })},
		{"版本 v5 未来版本", with(func(m *Marker) { m.Version = 5 })},
		{"src_kind 不认识", with(func(m *Marker) { m.SrcKind = Kind("hg") })},
		{"src_kind 为空", with(func(m *Marker) { m.SrcKind = Kind("") })},
		{"缺 src_id", with(func(m *Marker) { m.SrcID = "" })},
		{"cov 只有 11 位", with(func(m *Marker) { m.Cov = "8f4b2c1d9e0" })},
		{"cov 13 位", with(func(m *Marker) { m.Cov = "8f4b2c1d9e0ab" })},
		{"cov 大写", with(func(m *Marker) { m.Cov = "8F4B2C1D9E0A" })},
		{"cov 为空", with(func(m *Marker) { m.Cov = "" })},
		{"整体零值", Marker{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// 条目合法，确保失败只可能来自标记——否则测不出"标记非法"这一支。
			got, err := FormatDoc(tc.m, []Entry{wantEntryA})
			if err == nil {
				t.Fatalf("非法标记必须报错，却返回 nil（输出 %q）", got)
			}
			if got != "" {
				t.Errorf("报错时不该返回半份文档，得到 %q", got)
			}
		})
	}
}

// NewEntry：合法摘要（12 位小写十六进制）→ 四个字段全部正确，Raw 就是头行。
func TestNewEntry_合法(t *testing.T) {
	tests := []struct {
		name            string
		path, digest    string
		wantPath        string
		wantRaw         string
		wantDigest      string
		wantDigestIsSet bool
	}{
		{
			name: "普通路径", path: "src/auth/session.go", digest: "8f4b2c1d9e0a",
			wantPath: "src/auth/session.go", wantDigest: "8f4b2c1d9e0a", wantDigestIsSet: true,
			wantRaw: "## src/auth/session.go 8f4b2c1d9e0a",
		},
		{
			// 路径含空格：§4.1.1 的 rpartition 兜底要能把它切回来。
			name: "路径含空格", path: "src/my file.go", digest: "333333333333",
			wantPath: "src/my file.go", wantDigest: "333333333333", wantDigestIsSet: true,
			wantRaw: "## src/my file.go 333333333333",
		},
		{
			name: "全零摘要", path: "a.go", digest: "000000000000",
			wantPath: "a.go", wantDigest: "000000000000", wantDigestIsSet: true,
			wantRaw: "## a.go 000000000000",
		},
		{
			name: "全 f 摘要", path: "a.go", digest: "ffffffffffff",
			wantPath: "a.go", wantDigest: "ffffffffffff", wantDigestIsSet: true,
			wantRaw: "## a.go ffffffffffff",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewEntry(tc.path, tc.digest)
			if err != nil {
				t.Fatalf("合法输入不该报错: %v", err)
			}
			want := Entry{Path: tc.wantPath, Digest: tc.wantDigest, DigestOK: tc.wantDigestIsSet, Raw: tc.wantRaw}
			if got != want {
				t.Errorf("条目不符:\n 得到 %+v\n 期望 %+v", got, want)
			}
		})
	}
}

// 非法摘要（大写 / 11 位 / 13 位 / 非 hex / 空）→ error，且不返回半个条目。
// 写一个读不回来的条目与写一个读不回来的标记是同一类错误（冻结文档 §3.2）。
func TestNewEntry_非法摘要_报错(t *testing.T) {
	tests := []struct {
		name   string
		digest string
	}{
		{"大写", "8F4B2C1D9E0A"},
		{"11 位", "8f4b2c1d9e0"},
		{"13 位", "8f4b2c1d9e0ab"},
		{"非十六进制", "8f4b2c1d9e0g"},
		{"空", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewEntry("src/a.go", tc.digest)
			if err == nil {
				t.Fatalf("非法摘要必须报错，却返回 nil（条目 %+v）", got)
			}
			if got != (Entry{}) {
				t.Errorf("报错时不该返回半个条目，得到 %+v", got)
			}
		})
	}
}

// NewEntry + FormatEntries 的组合：ParseEntries 必须能读回同形条目。
// 这是 write 路径（build 造骨架）与 read 路径（status/read 读条目）的接缝。
func TestNewEntry_与FormatEntries组合可被ParseEntries读回(t *testing.T) {
	e1, err := NewEntry("src/a.go", "111111111111")
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	e2, err := NewEntry("src/my file.go", "333333333333")
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}

	got, err := ParseEntries([]byte(FormatEntries([]Entry{e1, e2})))
	if err != nil {
		t.Fatalf("宽容解析不该报错: %v", err)
	}
	if !reflect.DeepEqual(got, []Entry{e1, e2}) {
		t.Errorf("条目不符:\n 得到 %#v\n 期望 %#v", got, []Entry{e1, e2})
	}
}

// 整份文档里的骨架条目同样要读得回来——含空格路径这一支（§4.1.1 的唯一歧义来源）。
func TestNewEntry_含空格路径在整份文档里往返(t *testing.T) {
	e, err := NewEntry("src/my file.go", "333333333333")
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}

	out, err := FormatDoc(docTestMarker, []Entry{e})
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	got, err := ParseDoc([]byte(out))
	if err != nil {
		t.Fatalf("读回报错: %v", err)
	}
	if !reflect.DeepEqual(got.Entries, []Entry{e}) {
		t.Errorf("条目不符:\n 得到 %#v\n 期望 %#v", got.Entries, []Entry{e})
	}
}
