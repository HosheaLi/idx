package indexfile

import (
	"reflect"
	"strings"
	"testing"
)

// 切片 21：条目正文的序列化与解析（Body / SLine / NewEntryWithBody / ParseBody）。
//
// 依据：docs/plan/M2-接口冻结.md §3.4（冻结签名）、ARCHITECTURE §4 的代码块
// （F/R/A/S/S? 五行原文）、§4.2（F! 与 S? 的含义）、§6 G2①（锚点 = 单一标识符）、
// §3.3/§4.1.1（条目头）。
//
// 期望值全部是手算字面量或规格原文：测试里的 wantRaw 与 ARCHITECTURE §4 逐字节一致
// （另有独立核对脚本，见任务报告），不从被测实现反推。

// archFixtureRaw 是 ARCHITECTURE.md §4 代码块里那个 session.go 条目的六行原文，
// 逐字节抄自 764–769 行（注意 S 行是长版：§1.1 的 read 样例另有一个短版，别抄错）。
const archFixtureRaw = "## src/auth/session.go 8f4b2c1d9e0a\n" +
	"F: 管理登录会话的签发与校验，是 auth 层唯一的会话入口\n" +
	"R: src/auth/token.go, src/store/redis.go, [[src/api/middleware.go]]\n" +
	"A: Issue(userID string) (Token, error); Verify(t string) (Session, error)\n" +
	"S: 会话 TTL 必须 ≤ token 自身 exp，否则出现\"token 有效但会话已过期\" @issueTTL\n" +
	"S?: Redis key 前缀改动会同时影响 api/middleware.go 的登出逻辑 @keyPrefix"

// archFixtureBody 是上面六行的结构形式（手算字面量）。
var archFixtureBody = Body{
	F: "管理登录会话的签发与校验，是 auth 层唯一的会话入口",
	R: "src/auth/token.go, src/store/redis.go, [[src/api/middleware.go]]",
	A: "Issue(userID string) (Token, error); Verify(t string) (Session, error)",
	S: []SLine{
		{Text: "会话 TTL 必须 ≤ token 自身 exp，否则出现\"token 有效但会话已过期\"", Anchor: "issueTTL"},
		{Text: "Redis key 前缀改动会同时影响 api/middleware.go 的登出逻辑", Anchor: "keyPrefix", Uncertain: true},
	},
}

// 与 §4 代码块逐字节比对：这是"格式定义"唯一的机器可验形式。
// 同时断言解析侧把它读回成同一个 Body（写读两半共用一套形状）。
func TestNewEntryWithBody_与ARCHITECTURE_4代码块逐字节一致(t *testing.T) {
	got, err := NewEntryWithBody("src/auth/session.go", "8f4b2c1d9e0a", archFixtureBody)
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	if got.Raw != archFixtureRaw {
		t.Errorf("条目块与 §4 代码块不一致:\n 得到 %q\n 期望 %q", got.Raw, archFixtureRaw)
	}
	if got.Path != "src/auth/session.go" || got.Digest != "8f4b2c1d9e0a" || !got.DigestOK {
		t.Errorf("头行字段不符: %+v", got)
	}
	if back := ParseBody(got); !reflect.DeepEqual(back, archFixtureBody) {
		t.Errorf("解析结果不符:\n 得到 %#v\n 期望 %#v", back, archFixtureBody)
	}
}

// 往返 + 逐字节：每条用例的 wantRaw 都是手算的规范形式。
// 覆盖冻结文档点名的几类：FTruncated / Uncertain / 空 R / 空 A / 空 S。
func TestNewEntryWithBody_往返逐字段(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		digest   string
		body     Body
		wantBody Body // 规范形式（空 S 的规范形式是 nil）
		wantRaw  string
	}{
		{
			name: "四段齐全", path: "src/auth/session.go", digest: "8f4b2c1d9e0a",
			body: Body{
				F: "职责一句话", R: "src/a.go, src/b.go", A: "Issue() error",
				S: []SLine{{Text: "约束一", Anchor: "a1"}, {Text: "约束二", Anchor: "a2"}},
			},
			wantBody: Body{
				F: "职责一句话", R: "src/a.go, src/b.go", A: "Issue() error",
				S: []SLine{{Text: "约束一", Anchor: "a1"}, {Text: "约束二", Anchor: "a2"}},
			},
			wantRaw: "## src/auth/session.go 8f4b2c1d9e0a\n" +
				"F: 职责一句话\nR: src/a.go, src/b.go\nA: Issue() error\nS: 约束一 @a1\nS: 约束二 @a2",
		},
		{
			name: "F 截断写 F!:", path: "src/a.go", digest: "111111111111",
			body:     Body{F: "管理登录会话", FTruncated: true},
			wantBody: Body{F: "管理登录会话", FTruncated: true},
			wantRaw:  "## src/a.go 111111111111\nF!: 管理登录会话",
		},
		{
			name: "F 截断且文本为空", path: "src/a.go", digest: "111111111111",
			body:     Body{FTruncated: true},
			wantBody: Body{FTruncated: true},
			wantRaw:  "## src/a.go 111111111111\nF!:",
		},
		{
			name: "空 R 不写行", path: "src/a.go", digest: "111111111111",
			body:     Body{F: "职责", A: "A() error"},
			wantBody: Body{F: "职责", A: "A() error"},
			wantRaw:  "## src/a.go 111111111111\nF: 职责\nA: A() error",
		},
		{
			name: "空 A 不写行", path: "src/a.go", digest: "111111111111",
			body:     Body{F: "职责", R: "src/a.go"},
			wantBody: Body{F: "职责", R: "src/a.go"},
			wantRaw:  "## src/a.go 111111111111\nF: 职责\nR: src/a.go",
		},
		{
			name: "空 S（nil）不写段", path: "src/a.go", digest: "111111111111",
			body:     Body{F: "职责", R: "src/a.go", A: "A()"},
			wantBody: Body{F: "职责", R: "src/a.go", A: "A()"},
			wantRaw:  "## src/a.go 111111111111\nF: 职责\nR: src/a.go\nA: A()",
		},
		{
			// 零长度切片与 nil 同义：都不写 S 段，都读回 nil（Body.S 的规范形式）。
			name: "空 S（零长度切片）同样不写段", path: "src/a.go", digest: "111111111111",
			body:     Body{F: "职责", S: []SLine{}},
			wantBody: Body{F: "职责"},
			wantRaw:  "## src/a.go 111111111111\nF: 职责",
		},
		{
			name: "F 为空且未截断则不写 F 行", path: "src/a.go", digest: "111111111111",
			body:     Body{R: "src/a.go"},
			wantBody: Body{R: "src/a.go"},
			wantRaw:  "## src/a.go 111111111111\nR: src/a.go",
		},
		{
			name: "正文全空只剩头行", path: "src/a.go", digest: "111111111111",
			body:     Body{},
			wantBody: Body{},
			wantRaw:  "## src/a.go 111111111111",
		},
		{
			name: "不确定的 S 带锚点", path: "src/a.go", digest: "111111111111",
			body:     Body{S: []SLine{{Text: "不确定的约束", Anchor: "keyPrefix", Uncertain: true}}},
			wantBody: Body{S: []SLine{{Text: "不确定的约束", Anchor: "keyPrefix", Uncertain: true}}},
			wantRaw:  "## src/a.go 111111111111\nS?: 不确定的约束 @keyPrefix",
		},
		{
			name: "不确定的 S 无锚点", path: "src/a.go", digest: "111111111111",
			body:     Body{S: []SLine{{Text: "不确定的约束", Uncertain: true}}},
			wantBody: Body{S: []SLine{{Text: "不确定的约束", Uncertain: true}}},
			wantRaw:  "## src/a.go 111111111111\nS?: 不确定的约束",
		},
		{
			// 行内其余内容原样保留：制表符不是分隔符，不得被吞掉或改写。
			name: "文本含制表符", path: "src/a.go", digest: "111111111111",
			body:     Body{F: "职责\t带制表符", S: []SLine{{Text: "约束\t带制表符", Anchor: "x"}}},
			wantBody: Body{F: "职责\t带制表符", S: []SLine{{Text: "约束\t带制表符", Anchor: "x"}}},
			wantRaw:  "## src/a.go 111111111111\nF: 职责\t带制表符\nS: 约束\t带制表符 @x",
		},
		{
			// 前缀后只吃掉一个分隔空格，其余空白属于内容（"行内其余内容原样保留"）。
			name: "F 首尾空格保留", path: "src/a.go", digest: "111111111111",
			body:     Body{F: " 保留两端空格 "},
			wantBody: Body{F: " 保留两端空格 "},
			wantRaw:  "## src/a.go 111111111111\nF:  保留两端空格 ",
		},
		{
			// 值里的尾部空白属于内容：切锚点只吃掉紧邻锚点的那一个分隔空格。
			name: "S 文本尾部空格带锚点", path: "src/a.go", digest: "111111111111",
			body:     Body{S: []SLine{{Text: "约束 ", Anchor: "x"}}},
			wantBody: Body{S: []SLine{{Text: "约束 ", Anchor: "x"}}},
			wantRaw:  "## src/a.go 111111111111\nS: 约束  @x",
		},
		{
			name: "空的 S 行", path: "src/a.go", digest: "111111111111",
			body:     Body{S: []SLine{{}}},
			wantBody: Body{S: []SLine{{}}},
			wantRaw:  "## src/a.go 111111111111\nS:",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewEntryWithBody(tc.path, tc.digest, tc.body)
			if err != nil {
				t.Fatalf("合法输入不该报错: %v", err)
			}
			if got.Raw != tc.wantRaw {
				t.Errorf("条目块不符:\n 得到 %q\n 期望 %q", got.Raw, tc.wantRaw)
			}
			if got.Path != tc.path || got.Digest != tc.digest || !got.DigestOK {
				t.Errorf("头行字段不符: %+v", got)
			}
			if back := ParseBody(got); !reflect.DeepEqual(back, tc.wantBody) {
				t.Errorf("往返不符:\n 得到 %#v\n 期望 %#v", back, tc.wantBody)
			}
		})
	}
}

// 全空正文 = 骨架条目（D21 的降级路径）：与 NewEntry 的输出必须逐字节相同，
// 否则"降级为骨架"会变成两种不同的形状。
func TestNewEntryWithBody_全空正文等价于NewEntry(t *testing.T) {
	withBody, err := NewEntryWithBody("src/a.go", "111111111111", Body{})
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	skeleton, err := NewEntry("src/a.go", "111111111111")
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	if withBody != skeleton {
		t.Errorf("空正文条目与骨架条目不符:\n 得到 %+v\n 期望 %+v", withBody, skeleton)
	}
}

// 非法输入：摘要（判据同 NewEntry）与"写出去就读不回来"的正文形状。
// 全部要求返回零值条目——半个条目会被当成"这条写成功了"。
func TestNewEntryWithBody_非法输入_报错且返回零值(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		digest string
		body   Body
	}{
		{"摘要大写", "src/a.go", "8F4B2C1D9E0A", Body{F: "职责"}},
		{"摘要 11 位", "src/a.go", "8f4b2c1d9e0", Body{F: "职责"}},
		{"摘要非十六进制", "src/a.go", "8f4b2c1d9e0g", Body{F: "职责"}},
		{"摘要为空", "src/a.go", "", Body{F: "职责"}},
		{"F 含换行", "src/a.go", "111111111111", Body{F: "第一行\n第二行"}},
		{"R 含换行", "src/a.go", "111111111111", Body{R: "src/a.go\nsrc/b.go"}},
		{"A 含回车", "src/a.go", "111111111111", Body{A: "A()\r"}},
		{"S 文本含换行", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束\n还有一行"}}}},
		{"S 文本含回车", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束\r"}}}},
		{"锚点含空格", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束", Anchor: "a b"}}}},
		{"锚点含连字符", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束", Anchor: "a-b"}}}},
		{"锚点以数字开头", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束", Anchor: "1abc"}}}},
		{"锚点含点号", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束", Anchor: "a.b"}}}},
		{"锚点自带 @", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束", Anchor: "@x"}}}},
		{"锚点非 ASCII", "src/a.go", "111111111111", Body{S: []SLine{{Text: "约束", Anchor: "锚点"}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewEntryWithBody(tc.path, tc.digest, tc.body)
			if err == nil {
				t.Fatalf("必须报错，却返回 nil（条目 %+v）", got)
			}
			if got != (Entry{}) {
				t.Errorf("报错时不该返回半个条目，得到 %+v", got)
			}
		})
	}
}

// 合法锚点边界：§6 G2① 的形状 ^[A-Za-z_][A-Za-z0-9_]*$。
func TestNewEntryWithBody_合法锚点边界(t *testing.T) {
	for _, anchor := range []string{"x", "X1", "_", "_x", "issueTTL", "keyPrefix", "a1b2C3"} {
		t.Run(anchor, func(t *testing.T) {
			body := Body{S: []SLine{{Text: "约束", Anchor: anchor}}}
			got, err := NewEntryWithBody("src/a.go", "111111111111", body)
			if err != nil {
				t.Fatalf("合法锚点 %q 不该报错: %v", anchor, err)
			}
			if back := ParseBody(got); !reflect.DeepEqual(back, body) {
				t.Errorf("往返不符:\n 得到 %#v\n 期望 %#v", back, body)
			}
		})
	}
}

// 路径变体（§4.1.1 的承重场景）：含空格、含中文、含制表符都要能走完整条链路。
func TestNewEntryWithBody_路径变体往返(t *testing.T) {
	for _, path := range []string{"src/my file.go", "src/中文目录/文件.go", "src/a\tb.go", "src/我的 文件.go"} {
		t.Run(path, func(t *testing.T) {
			body := Body{F: "职责", S: []SLine{{Text: "约束", Anchor: "x"}}}
			e, err := NewEntryWithBody(path, "333333333333", body)
			if err != nil {
				t.Fatalf("合法路径 %q 不该报错: %v", path, err)
			}

			// 逐条链路：FormatEntries → ParseEntries。
			entries, err := ParseEntries([]byte(FormatEntries([]Entry{e})))
			if err != nil {
				t.Fatalf("解析不该报错: %v", err)
			}
			if len(entries) != 1 || entries[0] != e {
				t.Errorf("FormatEntries 往返不符:\n 得到 %#v\n 期望 %#v", entries, e)
			}

			// 整份文档链路：FormatDoc → ParseDoc → ParseBody。
			doc, err := FormatDoc(docTestMarker, []Entry{e})
			if err != nil {
				t.Fatalf("组装文档不该报错: %v", err)
			}
			parsed, err := ParseDoc([]byte(doc))
			if err != nil {
				t.Fatalf("解析文档不该报错: %v", err)
			}
			if len(parsed.Entries) != 1 {
				t.Fatalf("期望 1 个条目，得到 %#v", parsed.Entries)
			}
			if parsed.Entries[0].Path != path || parsed.Entries[0].Digest != "333333333333" {
				t.Errorf("字段不符: %+v", parsed.Entries[0])
			}
			if back := ParseBody(parsed.Entries[0]); !reflect.DeepEqual(back, body) {
				t.Errorf("正文往返不符:\n 得到 %#v\n 期望 %#v", back, body)
			}
		})
	}
}

// 骨架条目 → 零值 Body（冻结文档 §3.4）。
func TestParseBody_骨架条目_零值Body(t *testing.T) {
	for _, e := range []Entry{
		{Raw: "## src/a.go 111111111111"},
		{Path: "src/a.go", Digest: "111111111111", DigestOK: true},
		{},
	} {
		if got := ParseBody(e); !reflect.DeepEqual(got, Body{}) {
			t.Errorf("骨架条目应读回零值 Body，得到 %#v", got)
		}
	}
}

// 六种行首 + 行内原样保留 + 不认的行忽略（比如正文里的解释性文字）。
func TestParseBody_六种行首与未知行(t *testing.T) {
	raw := "## src/a.go 111111111111\n" +
		"F: 职责文本\n" +
		"解释性文字：这一行不属于任何字段\n" +
		"R: src/b.go, src/c.go\n" +
		"A: A() error\n" +
		"S: 约束一 @a1\n" +
		"S?: 约束二 @a2\n" +
		"## 这不是头行吗\n"
	want := Body{
		F: "职责文本",
		R: "src/b.go, src/c.go",
		A: "A() error",
		S: []SLine{
			{Text: "约束一", Anchor: "a1"},
			{Text: "约束二", Anchor: "a2", Uncertain: true},
		},
	}
	if got := ParseBody(Entry{Raw: raw}); !reflect.DeepEqual(got, want) {
		t.Errorf("解析结果不符:\n 得到 %#v\n 期望 %#v", got, want)
	}
}

// F! 与 F: 必须分辨：先认 "F!:"，否则截断标记被当成普通 F。
func TestParseBody_F截断(t *testing.T) {
	got := ParseBody(Entry{Raw: "## src/a.go 111111111111\nF!: 被截断的职责"})
	if !got.FTruncated || got.F != "被截断的职责" {
		t.Errorf("F! 解析不符: %#v", got)
	}
}

// 行内其余内容原样保留：前缀后只吃掉一个分隔空格。
func TestParseBody_行内内容原样保留(t *testing.T) {
	got := ParseBody(Entry{Raw: "## src/a.go 111111111111\nF:  两个空格\nR: \t制表符开头"})
	if got.F != " 两个空格" {
		t.Errorf("F = %q，期望 %q", got.F, " 两个空格")
	}
	if got.R != "\t制表符开头" {
		t.Errorf("R = %q，期望 %q", got.R, "\t制表符开头")
	}
}

// 重复字段取首个：与本包 Find / Baselines 的既有口径一致（两处必须同答案）。
func TestParseBody_重复字段取首个(t *testing.T) {
	got := ParseBody(Entry{Raw: "## src/a.go 111111111111\nF: 第一个\nF: 第二个\nR: 第一个 R\nR: 第二个 R"})
	if got.F != "第一个" || got.R != "第一个 R" {
		t.Errorf("重复字段应取首个，得到 %#v", got)
	}
}

// 锚点只在末尾且必须是标识符形状（§6 G2①）：正文里出现的 @ 不算锚点。
func TestParseBody_锚点形状判定(t *testing.T) {
	tests := []struct {
		line       string
		wantText   string
		wantAnchor string
	}{
		{"S: 约束 @anchor", "约束", "anchor"},
		{"S: 约束 @2x", "约束 @2x", ""},         // 以数字开头 → 不是锚点
		{"S: 邮件 a@b.com", "邮件 a@b.com", ""}, // 末段不以 @ 开头
		{"S: 见 @redacted-anchor(of:)", "见 @redacted-anchor(of:)", ""},
		{"S: 约束   ", "约束   ", ""}, // 尾部空白 → 不切锚点，且原样保留
		{"S: @x", "", "x"},        // 只有锚点、无正文
	}
	for _, tc := range tests {
		t.Run(tc.line, func(t *testing.T) {
			got := ParseBody(Entry{Raw: "## src/a.go 111111111111\n" + tc.line})
			if len(got.S) != 1 {
				t.Fatalf("期望 1 条 S，得到 %#v", got.S)
			}
			if got.S[0].Text != tc.wantText || got.S[0].Anchor != tc.wantAnchor {
				t.Errorf("得到 Text=%q Anchor=%q，期望 Text=%q Anchor=%q",
					got.S[0].Text, got.S[0].Anchor, tc.wantText, tc.wantAnchor)
			}
		})
	}
}

// CRLF 容错：Raw 里可能带 \r（entries.go 的口径：CRLF 只出现在 Raw 里），
// 解析字段值时行尾的 \r 是行尾噪声，不是内容。
func TestParseBody_CRLF行尾(t *testing.T) {
	got := ParseBody(Entry{Raw: "## src/a.go 111111111111\r\nF: 职责\r\nS: 约束 @x\r"})
	want := Body{F: "职责", S: []SLine{{Text: "约束", Anchor: "x"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CRLF 解析不符:\n 得到 %#v\n 期望 %#v", got, want)
	}
}

// 整份文档里的带正文条目往返（FormatDoc → ParseDoc → ParseBody）。
func TestNewEntryWithBody_整份文档往返(t *testing.T) {
	e, err := NewEntryWithBody("src/auth/session.go", "8f4b2c1d9e0a", archFixtureBody)
	if err != nil {
		t.Fatalf("合法输入不该报错: %v", err)
	}
	doc, err := FormatDoc(docTestMarker, []Entry{e})
	if err != nil {
		t.Fatalf("组装文档不该报错: %v", err)
	}
	if !strings.Contains(doc, archFixtureRaw) {
		t.Errorf("文档里没有出现条目块的原文:\n%q", doc)
	}

	parsed, err := ParseDoc([]byte(doc))
	if err != nil {
		t.Fatalf("解析文档不该报错: %v", err)
	}
	if len(parsed.Entries) != 1 {
		t.Fatalf("期望 1 个条目，得到 %#v", parsed.Entries)
	}
	if parsed.Entries[0].Raw != archFixtureRaw {
		t.Errorf("往返后条目原文被改写:\n 得到 %q\n 期望 %q", parsed.Entries[0].Raw, archFixtureRaw)
	}
	if back := ParseBody(parsed.Entries[0]); !reflect.DeepEqual(back, archFixtureBody) {
		t.Errorf("正文往返不符:\n 得到 %#v\n 期望 %#v", back, archFixtureBody)
	}
}
