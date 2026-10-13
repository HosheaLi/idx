package indexfile

import (
	"reflect"
	"strings"
	"testing"
)

// 切片 3 / 6c：INDEX.md 条目区的读写（含每条目摘要）。
//
// 期望值全部来自**规格文本**（ARCHITECTURE §4 / §4.1.1 / §3.3）与手算字面量，
// 不用被测实现反推——构造上永远通过等于没测（TESTING §1）。

// 切片 A：条目头解析（§4.1.1）。
//
// 解析规则三条：
//   - 摘要 = 最后一个空白分隔的 token，须匹配 ^[0-9a-f]{12}$；
//   - 无空格路径（没有分隔符）→ 整段视为路径，不是"路径为空 + 摘要是整段"；
//   - 路径含空格 → 拆分后若路径不在覆盖集合里，调用方拿 HeaderPath 的**整段原文**
//     兜底报 ORPHAN（§4.1.1 的"唯一歧义"）。
func TestParseEntries_条目头解析(t *testing.T) {
	cases := []struct {
		name       string
		header     string // 完整条目头行（含 "## "）
		wantPath   string
		wantDigest string
		wantOK     bool
		wantHeader string // HeaderPath：恒为 "## " 之后的整段原文
	}{
		{
			name:       "无空格路径_合法摘要",
			header:     "## src/a.go 8f4b2c1d9e0a",
			wantPath:   "src/a.go",
			wantDigest: "8f4b2c1d9e0a",
			wantOK:     true,
			wantHeader: "src/a.go 8f4b2c1d9e0a",
		},
		{
			name:       "含空格路径_合法摘要",
			header:     "## src/my file.go 8f4b2c1d9e0a",
			wantPath:   "src/my file.go",
			wantDigest: "8f4b2c1d9e0a",
			wantOK:     true,
			wantHeader: "src/my file.go 8f4b2c1d9e0a",
		},
		{
			name:       "多个空格分隔",
			header:     "## src/a.go   8f4b2c1d9e0a",
			wantPath:   "src/a.go",
			wantDigest: "8f4b2c1d9e0a",
			wantOK:     true,
			wantHeader: "src/a.go   8f4b2c1d9e0a",
		},
		{
			// 摘要被人工删掉：最后一个 token 是路径的一部分，不是非法摘要。
			// 没有分隔符 → 整段是路径（§4.1.1 "无空格的路径"）。
			name:       "摘要缺失_无分隔符",
			header:     "## src/a.go",
			wantPath:   "src/a.go",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "src/a.go",
		},
		{
			name:       "摘要缺失_尾随空格",
			header:     "## src/a.go ",
			wantPath:   "src/a.go",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "src/a.go",
		},
		{
			// 大写不是合法摘要（§3.3：解析不出 ^[0-9a-f]{12}$ 即判非法）。
			// 有分隔符 → 末段是"摘要槽"，非法即 Digest 为空，而不是并进路径。
			name:       "摘要大写",
			header:     "## src/a.go 8F4B2C1D9E0A",
			wantPath:   "src/a.go",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "src/a.go 8F4B2C1D9E0A",
		},
		{
			name:       "摘要11位",
			header:     "## src/a.go 8f4b2c1d9e0",
			wantPath:   "src/a.go",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "src/a.go 8f4b2c1d9e0",
		},
		{
			name:       "摘要13位",
			header:     "## src/a.go 8f4b2c1d9e0a1",
			wantPath:   "src/a.go",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "src/a.go 8f4b2c1d9e0a1",
		},
		{
			name:       "摘要非十六进制",
			header:     "## src/a.go 8f4b2c1d9e0z",
			wantPath:   "src/a.go",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "src/a.go 8f4b2c1d9e0z",
		},
		{
			// 承重用例：整行的唯一 token 恰是 12 位小写 hex。
			// 若按"最后一个 token 是摘要"硬拆，Path 会变成空串——那正是 §4.1.1
			// "无空格的路径 → rpartition 返回空 path，整行视为路径"要拦掉的形态。
			name:       "无空格路径_整段恰为12hex",
			header:     "## 8f4b2c1d9e0a",
			wantPath:   "8f4b2c1d9e0a",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "8f4b2c1d9e0a",
		},
		{
			name:       "无空格路径_目录加12hex文件名",
			header:     "## src/8f4b2c1d9e0a",
			wantPath:   "src/8f4b2c1d9e0a",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "src/8f4b2c1d9e0a",
		},
		{
			// 分隔符只用 ASCII 空白（§4.1.1 的 `rpartition(" ")`）。
			// U+3000（表意空格）在 unicode.IsSpace 里是空白、在路径里却可以是真字符；
			// 若用 strings.Fields，这条会被切成 "src/a" + "b.go" + 摘要三段，
			// 路径被劈成两半。这条钉住"按 ASCII 判分隔符"的口径。
			name:       "路径含表意空格_U3000",
			header:     "## src/a\u3000b.go 8f4b2c1d9e0a",
			wantPath:   "src/a\u3000b.go",
			wantDigest: "8f4b2c1d9e0a",
			wantOK:     true,
			wantHeader: "src/a\u3000b.go 8f4b2c1d9e0a",
		},
		{
			name:       "中文路径",
			header:     "## 中文/目录/文件.go 8f4b2c1d9e0a",
			wantPath:   "中文/目录/文件.go",
			wantDigest: "8f4b2c1d9e0a",
			wantOK:     true,
			wantHeader: "中文/目录/文件.go 8f4b2c1d9e0a",
		},
		{
			name:       "空条目头",
			header:     "## ",
			wantPath:   "",
			wantDigest: "",
			wantOK:     false,
			wantHeader: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			entries, err := ParseEntries([]byte(c.header + "\n"))
			if err != nil {
				t.Fatalf("宽容解析不该报错，得到: %v", err)
			}
			if len(entries) != 1 {
				t.Fatalf("期望 1 个条目，得到 %d 个: %+v", len(entries), entries)
			}
			e := entries[0]
			if e.Path != c.wantPath {
				t.Errorf("Path = %q，期望 %q", e.Path, c.wantPath)
			}
			if e.Digest != c.wantDigest {
				t.Errorf("Digest = %q，期望 %q", e.Digest, c.wantDigest)
			}
			if e.DigestOK != c.wantOK {
				t.Errorf("DigestOK = %v，期望 %v", e.DigestOK, c.wantOK)
			}
			if got := e.HeaderPath(); got != c.wantHeader {
				t.Errorf("HeaderPath() = %q，期望 %q", got, c.wantHeader)
			}
			if e.Raw != c.header {
				t.Errorf("Raw = %q，期望原始头行 %q", e.Raw, c.header)
			}
		})
	}
}

// 块的边界：条目头起、到下一个条目头止；**尾部空行不进 Raw**，块内空行保留。
// 块之间的空行是分隔符，不是任何块的内容——吞进 Raw 会让 read 多输出空行。
func TestParseEntries_块范围与Raw(t *testing.T) {
	doc := "# 代码索引\n" +
		"\n" +
		"## src/a.go 111111111111\n" +
		"F: 甲\n" +
		"S?: 乙\n" +
		"\n" +
		"\n" +
		"## src/b.go 222222222222\n" +
		"F!: 丙\n" +
		"\n"

	want := []Entry{
		{
			Path:     "src/a.go",
			Digest:   "111111111111",
			DigestOK: true,
			Raw:      "## src/a.go 111111111111\nF: 甲\nS?: 乙",
		},
		{
			Path:     "src/b.go",
			Digest:   "222222222222",
			DigestOK: true,
			Raw:      "## src/b.go 222222222222\nF!: 丙",
		},
	}
	got, err := ParseEntries([]byte(doc))
	if err != nil {
		t.Fatalf("宽容解析不该报错，得到: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("解析结果不符:\n 得到 %#v\n 期望 %#v", got, want)
	}
}

// 块内的空行保留（只有**尾部**空行被去掉）：字段之间可能有视觉分段，
// 重排它等于篡改 read 的原样输出。
func TestParseEntries_块内空行保留(t *testing.T) {
	raw := "## src/a.go 111111111111\nF: 甲\n\nS: 乙"
	got, err := ParseEntries([]byte(raw + "\n\n"))
	if err != nil {
		t.Fatalf("宽容解析不该报错，得到: %v", err)
	}
	if len(got) != 1 || got[0].Raw != raw {
		t.Fatalf("块内空行必须保留，Raw = %q，期望 %q", got[0].Raw, raw)
	}
}

// 条目头紧跟下一个条目头（无字段行）也是合法输入——不能因此产生空块或吃掉块。
func TestParseEntries_头紧跟头(t *testing.T) {
	got, err := ParseEntries([]byte("## a.go 111111111111\n## b.go 222222222222\n"))
	if err != nil {
		t.Fatalf("宽容解析不该报错，得到: %v", err)
	}
	want := []Entry{
		{Path: "a.go", Digest: "111111111111", DigestOK: true, Raw: "## a.go 111111111111"},
		{Path: "b.go", Digest: "222222222222", DigestOK: true, Raw: "## b.go 222222222222"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("解析结果不符:\n 得到 %#v\n 期望 %#v", got, want)
	}
}

// 没有条目的文档（只有标题 / 只有标记 / 空文档）→ 零条目，不 panic、不报错。
func TestParseEntries_无条目文档(t *testing.T) {
	for _, doc := range []string{
		"",
		"# 代码索引\n",
		"<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\":\"abc\",\"cov\":\"8f4b2c1d9e0a\"} -->\n",
		"> 说明文字\n\n三 级标题不是条目头\n",
		"### src/a.go 111111111111\n",
		"##src/a.go 111111111111\n", // 少了 "## " 的那个空格 → 不是条目头
	} {
		got, err := ParseEntries([]byte(doc))
		if err != nil {
			t.Errorf("doc=%q 不该报错: %v", doc, err)
		}
		if len(got) != 0 {
			t.Errorf("doc=%q 期望零条目，得到 %+v", doc, got)
		}
	}
}

// CRLF 口径（明确选择并钉住）：**Raw 保留原字节**（含 `\r`），
// 路径/摘要的拆分把 `\r` 当空白吃掉。
//
// 为什么保留而不是规范化：Entry.Raw 的契约是"条目块原样字节"，
// read 的承诺是"读出来的东西必须与写进去的逐字节相同"（§1.1）。
// 代价：CRLF 的 INDEX.md 经 idx 读出时行尾带 `\r`——但那是文件本身的事实，
// 不是 idx 重排出来的。序列化端（FormatEntries）恒用 LF，见下一组测试。
func TestParseEntries_CRLF(t *testing.T) {
	doc := "## src/a.go 111111111111\r\nF: 甲\r\n\r\n## src/b.go 222222222222\r\n"
	got, err := ParseEntries([]byte(doc))
	if err != nil {
		t.Fatalf("宽容解析不该报错，得到: %v", err)
	}
	want := []Entry{
		{Path: "src/a.go", Digest: "111111111111", DigestOK: true, Raw: "## src/a.go 111111111111\r\nF: 甲\r"},
		{Path: "src/b.go", Digest: "222222222222", DigestOK: true, Raw: "## src/b.go 222222222222\r"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CRLF 解析结果不符:\n 得到 %#v\n 期望 %#v", got, want)
	}
}

// —— 切片 B：序列化与往返契约（冻结文档 §3.1）——
//
// 往返契约两条：
//   ParseEntries(FormatEntries(es)) 与 es 逐字段相等；
//   FormatEntries(ParseEntries(x)) 对**条目区**逐字节稳定。
// 第二条是 read 的根基：读出来的东西必须与写进去的逐字节相同（§1.1），
// 所以序列化不能重排、不能"顺手美化"。

// 条目区形态：块间一个空行，末尾一个换行（冻结签名注释）。
func TestFormatEntries_块间空行与末尾换行(t *testing.T) {
	a := Entry{Path: "a.go", Digest: "111111111111", DigestOK: true, Raw: "## a.go 111111111111\nF: 甲"}
	b := Entry{Path: "b.go", Digest: "222222222222", DigestOK: true, Raw: "## b.go 222222222222"}

	want := "## a.go 111111111111\nF: 甲\n\n## b.go 222222222222\n"
	if got := FormatEntries([]Entry{a, b}); got != want {
		t.Errorf("序列化结果不符:\n 得到 %q\n 期望 %q", got, want)
	}
}

// 空条目区序列化为空串——不能产出孤立的空行：
// `idx read` 的输出是"分隔线 + 条目块"，凭空多一个空行就是格式漂移。
func TestFormatEntries_空与单条目(t *testing.T) {
	if got := FormatEntries(nil); got != "" {
		t.Errorf("空切片应序列化为空串，得到 %q", got)
	}
	if got := FormatEntries([]Entry{}); got != "" {
		t.Errorf("空切片应序列化为空串，得到 %q", got)
	}

	one := Entry{Path: "a.go", Digest: "111111111111", DigestOK: true, Raw: "## a.go 111111111111"}
	if got, want := FormatEntries([]Entry{one}), "## a.go 111111111111\n"; got != want {
		t.Errorf("单条目 = %q，期望 %q", got, want)
	}
}

// 人工构造的条目（Raw 为空）没有"原样字节"可用，按字段重建头行。
// 非法摘要**不写出**：写一个读不回来的摘要，等于把"索引被改坏"伪装成"一切正常"，
// 与 FormatMarker 拒绝非法标记是同一条理由。
func TestFormatEntries_按字段重建头行(t *testing.T) {
	cases := []struct {
		name  string
		entry Entry
		want  string
	}{
		{
			name:  "路径加合法摘要",
			entry: Entry{Path: "src/a.go", Digest: "8f4b2c1d9e0a", DigestOK: true},
			want:  "## src/a.go 8f4b2c1d9e0a\n",
		},
		{
			name:  "含空格路径",
			entry: Entry{Path: "src/my file.go", Digest: "8f4b2c1d9e0a", DigestOK: true},
			want:  "## src/my file.go 8f4b2c1d9e0a\n",
		},
		{
			name:  "无摘要",
			entry: Entry{Path: "src/a.go"},
			want:  "## src/a.go\n",
		},
		{
			name:  "DigestOK 为假时即使 Digest 非空也不写出",
			entry: Entry{Path: "src/a.go", Digest: "8F4B2C1D9E0A"},
			want:  "## src/a.go\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FormatEntries([]Entry{c.entry}); got != c.want {
				t.Errorf("得到 %q，期望 %q", got, c.want)
			}
		})
	}
}

// 带 Raw 的条目以 Raw 为准（Raw 是"原样字节"，字段是从它解析出来的）。
func TestFormatEntries_Raw优先(t *testing.T) {
	e := Entry{
		Path:     "src/a.go",
		Digest:   "8f4b2c1d9e0a",
		DigestOK: true,
		Raw:      "## src/a.go 8f4b2c1d9e0a\nF: 甲\nS?: 乙",
	}
	want := "## src/a.go 8f4b2c1d9e0a\nF: 甲\nS?: 乙\n"
	if got := FormatEntries([]Entry{e}); got != want {
		t.Errorf("得到 %q，期望 %q", got, want)
	}
}

// 往返第一条：解析 → 序列化 → 解析，逐字段相等。
// 覆盖含空格路径、缺摘要条目、块内空行、字段行。
func TestFormatEntries_往返逐字段相等(t *testing.T) {
	doc := "# 代码索引\n" +
		"\n" +
		"> 说明文字\n" +
		"\n" +
		"## src/a.go 111111111111\n" +
		"F: 甲\n" +
		"S?: 乙\n" +
		"\n" +
		"## src/my file.go 222222222222\n" +
		"F: 含空格路径\n" +
		"\n" +
		"## src/c.go\n" +
		"F: 缺摘要\n"

	first, err := ParseEntries([]byte(doc))
	if err != nil {
		t.Fatalf("宽容解析不该报错: %v", err)
	}
	if len(first) != 3 {
		t.Fatalf("期望 3 个条目，得到 %d 个: %+v", len(first), first)
	}

	second, err := ParseEntries([]byte(FormatEntries(first)))
	if err != nil {
		t.Fatalf("宽容解析不该报错: %v", err)
	}
	if !reflect.DeepEqual(second, first) {
		t.Errorf("往返后逐字段不相等:\n 得到 %#v\n 期望 %#v", second, first)
	}
}

// 往返第二条：条目区逐字节稳定。期望值是**手算字面量**，来自 doc 的条目区原文。
func TestFormatEntries_条目区逐字节稳定(t *testing.T) {
	doc := "# 代码索引\n" +
		"\n" +
		"> 说明文字\n" +
		"\n" +
		"## src/a.go 111111111111\n" +
		"F: 甲\n" +
		"S?: 乙\n" +
		"\n" +
		"## src/b.go 222222222222\n" +
		"F!: 丙\n"

	// 条目区 = 从第一个条目头到文件末尾（去掉尾部空行后再补回末尾换行）。
	wantRegion := "## src/a.go 111111111111\nF: 甲\nS?: 乙\n\n## src/b.go 222222222222\nF!: 丙\n"

	entries, err := ParseEntries([]byte(doc))
	if err != nil {
		t.Fatalf("宽容解析不该报错: %v", err)
	}
	got := FormatEntries(entries)
	if got != wantRegion {
		t.Errorf("条目区不逐字节稳定:\n 得到 %q\n 期望 %q", got, wantRegion)
	}
	if !strings.Contains(doc, wantRegion) {
		t.Fatalf("夹具本身有问题：条目区原文与手算字面量不符\n doc=%q", doc)
	}
}

// 人工构造（Raw 为空）的条目往返：Raw 会被补全，Path/Digest 必须原样回来。
// 这是"没有原样字节时也能写出可读回的条目"的保证。
func TestFormatEntries_重建条目往返(t *testing.T) {
	cases := []Entry{
		{Path: "src/a.go", Digest: "8f4b2c1d9e0a", DigestOK: true},
		{Path: "src/my file.go", Digest: "1a2b3c4d5e6f", DigestOK: true},
		{Path: "src/c.go"},
	}
	got, err := ParseEntries([]byte(FormatEntries(cases)))
	if err != nil {
		t.Fatalf("宽容解析不该报错: %v", err)
	}
	if len(got) != len(cases) {
		t.Fatalf("往返后条目数 = %d，期望 %d", len(got), len(cases))
	}
	for i := range cases {
		if got[i].Path != cases[i].Path || got[i].Digest != cases[i].Digest || got[i].DigestOK != cases[i].DigestOK {
			t.Errorf("第 %d 条往返不一致:\n 得到 %+v\n 期望 Path=%q Digest=%q DigestOK=%v",
				i, got[i], cases[i].Path, cases[i].Digest, cases[i].DigestOK)
		}
	}
}

// —— 切片 C：整份文档（ParseDoc / Find / Baselines）——

// 全字段行必须原样进 Raw：F / R / A / S / S? / F! 六种行首都是契约的一部分，
// 少一种都会让 read 读回来的东西与写进去的不同。
func TestParseEntries_全字段行原样保留(t *testing.T) {
	raw := "## src/auth/session.go 8f4b2c1d9e0a\n" +
		"F: 管理登录会话的签发与校验，是 auth 层唯一的会话入口\n" +
		"R: src/auth/token.go, src/store/redis.go, [[src/api/middleware.go]]\n" +
		"A: Issue(userID string) (Token, error); Verify(t string) (Session, error)\n" +
		"S: 会话 TTL 必须 ≤ token 自身 exp @issueTTL\n" +
		"S?: Redis key 前缀改动会同时影响 api/middleware.go 的登出逻辑 @keyPrefix\n" +
		"F!: 管理登录会话"

	got, err := ParseEntries([]byte(raw))
	if err != nil {
		t.Fatalf("宽容解析不该报错: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("期望 1 个条目，得到 %d", len(got))
	}
	if got[0].Raw != raw {
		t.Errorf("Raw 被改写:\n 得到 %q\n 期望 %q", got[0].Raw, raw)
	}
	if got[0].Path != "src/auth/session.go" || got[0].Digest != "8f4b2c1d9e0a" || !got[0].DigestOK {
		t.Errorf("字段解析不符: %+v", got[0])
	}
}

// 测试夹具：一份带标记、四个条目的完整 INDEX.md 文本。
// 期望值全是手算字面量。
const docFixture = "# 代码索引\n" +
	"\n" +
	"<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\":\"0123456789abcdef0123456789abcdef01234567\",\"cov\":\"8f4b2c1d9e0a\",\"model\":\"deepseek-flash\",\"prompt\":\"v2\"} -->\n" +
	"\n" +
	"> 本文件是索引快照。\n" +
	"\n" +
	"## src/a.go 111111111111\n" +
	"F: 甲\n" +
	"\n" +
	"## src/dup.go 222222222222\n" +
	"\n" +
	"## src/dup.go\n" +
	"\n" +
	"## src/my file.go 333333333333\n" +
	"F: 含空格路径\n" +
	"\n" +
	"## src/c.go 8F4B2C1D9E0A\n" +
	"F: 摘要被人工改坏\n"

// 夹具的标记解析结果（手算字面量）。
var fixtureMarker = Marker{
	Version: 4,
	SrcKind: KindGit,
	SrcID:   "0123456789abcdef0123456789abcdef01234567",
	Cov:     "8f4b2c1d9e0a",
	Model:   "deepseek-flash",
	Prompt:  "v2",
}

func TestParseDoc_正常文档(t *testing.T) {
	doc, err := ParseDoc([]byte(docFixture))
	if err != nil {
		t.Fatalf("合法文档不该报错: %v", err)
	}
	if !doc.HasMarker {
		t.Fatal("HasMarker 应为 true")
	}
	if doc.Marker != fixtureMarker {
		t.Errorf("Marker 不符:\n 得到 %+v\n 期望 %+v", doc.Marker, fixtureMarker)
	}

	want := []Entry{
		{Path: "src/a.go", Digest: "111111111111", DigestOK: true, Raw: "## src/a.go 111111111111\nF: 甲"},
		{Path: "src/dup.go", Digest: "222222222222", DigestOK: true, Raw: "## src/dup.go 222222222222"},
		{Path: "src/dup.go", Raw: "## src/dup.go"},
		{Path: "src/my file.go", Digest: "333333333333", DigestOK: true, Raw: "## src/my file.go 333333333333\nF: 含空格路径"},
		{Path: "src/c.go", Raw: "## src/c.go 8F4B2C1D9E0A\nF: 摘要被人工改坏"},
	}
	if !reflect.DeepEqual(doc.Entries, want) {
		t.Errorf("条目不符:\n 得到 %#v\n 期望 %#v", doc.Entries, want)
	}
}

// 标记损坏必须上抛错误，**不能静默当成"没有标记"**（ParseMarker 的语义，§4.1）。
// 静默降级的后果：漂移检测退化成"全量重建"，而用户不知道索引已被改坏。
func TestParseDoc_标记损坏_必须报错(t *testing.T) {
	for _, doc := range []string{
		"<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\":\"abc\"} -->\n\n## src/a.go\n", // 缺 cov
		"<!-- idx-state: {\"v\":2,\"src_commit\":\"abc\"} -->\n\n## src/a.go\n",                  // 版本不认识
		"<!-- idx-state: {oops} -->\n\n## src/a.go\n",                                            // JSON 损坏
	} {
		t.Run(doc, func(t *testing.T) {
			got, err := ParseDoc([]byte(doc))
			if err == nil {
				t.Fatal("标记损坏必须报错，却返回 nil")
			}
			if got.HasMarker {
				t.Error("报错时不该同时报告找到标记")
			}
			// 不产出半份结果：调用方忽略 err 也拿不到"看起来正常"的条目列表。
			if len(got.Entries) != 0 {
				t.Errorf("报错时不该返回条目，得到 %+v", got.Entries)
			}
		})
	}
}

// 没有标记是**正常状态**（从未建立过索引），不是错误：
// 文档里可能已经有条目，调用方据此走"全量建索引"分支（ParseMarker 的语义）。
func TestParseDoc_无标记_不报错且仍解析条目(t *testing.T) {
	doc, err := ParseDoc([]byte("# 代码索引\n\n## src/a.go 111111111111\nF: 甲\n"))
	if err != nil {
		t.Fatalf("没有标记不是错误，得到: %v", err)
	}
	if doc.HasMarker {
		t.Error("HasMarker 应为 false")
	}
	if doc.Marker != (Marker{}) {
		t.Errorf("无标记时 Marker 应为零值，得到 %+v", doc.Marker)
	}
	if len(doc.Entries) != 1 || doc.Entries[0].Path != "src/a.go" {
		t.Errorf("条目仍应被解析，得到 %+v", doc.Entries)
	}
}

// 只有标记没有条目：合法且常见（骨架阶段 / 刚建索引还没生成条目）。
func TestParseDoc_只有标记没有条目(t *testing.T) {
	doc, err := ParseDoc([]byte("# 代码索引\n\n<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\":\"abc\",\"cov\":\"8f4b2c1d9e0a\"} -->\n"))
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	if !doc.HasMarker {
		t.Error("HasMarker 应为 true")
	}
	if len(doc.Entries) != 0 {
		t.Errorf("期望零条目，得到 %+v", doc.Entries)
	}
}

// ParseDoc 的标记部分必须与 ParseMarker 逐字段一致——
// 两处各解析一遍就会漂移，而漂移的表现是"同一份文档两个结论"。
func TestParseDoc_标记与ParseMarker一致(t *testing.T) {
	m, ok, err := ParseMarker([]byte(docFixture))
	if err != nil || !ok {
		t.Fatalf("夹具的标记应可解析: ok=%v err=%v", ok, err)
	}
	doc, err := ParseDoc([]byte(docFixture))
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	if doc.Marker != m || doc.HasMarker != ok {
		t.Errorf("ParseDoc 与 ParseMarker 不一致: %+v / %v vs %+v / %v", doc.Marker, doc.HasMarker, m, ok)
	}
}

func TestFind(t *testing.T) {
	doc, err := ParseDoc([]byte(docFixture))
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}

	e, ok := doc.Find("src/a.go")
	if !ok {
		t.Fatal("src/a.go 应当能找到")
	}
	if e.Digest != "111111111111" || e.Raw != "## src/a.go 111111111111\nF: 甲" {
		t.Errorf("找到的条目不符: %+v", e)
	}

	// 键是 Path，不是 HeaderPath：含空格路径的完整原文能直接查到。
	if e, ok := doc.Find("src/my file.go"); !ok || e.Digest != "333333333333" {
		t.Errorf("含空格路径应当按 Path 查到: ok=%v entry=%+v", ok, e)
	}

	// 重复条目：返回**第一个**（与 Baselines 的首个胜出口径一致，
	// 见 TestBaselines_重复路径取第一个）。重复条目本身是文档病态，
	// 但两个 API 必须给出同一个答案，否则 Find 说 A、漂移比对用 B。
	e, ok = doc.Find("src/dup.go")
	if !ok || e.Digest != "222222222222" {
		t.Errorf("重复路径应返回第一个条目: ok=%v entry=%+v", ok, e)
	}

	if e, ok := doc.Find("src/nope.go"); ok {
		t.Errorf("不存在的路径应报 false，却返回 %+v", e)
	}
	if e, ok := doc.Find(""); ok {
		t.Errorf("空路径应报 false，却返回 %+v", e)
	}
}

// Baselines：路径 → 记录摘要；**摘要缺失/非法时值为 ""**（冻结签名）。
// "" 不是"没有这个路径"，而是"这条的基线不可断言"——
// drift 见到 "" 就必须同时计入 Stale 与 DigestMissing（§3.3 的漏报防线）。
func TestBaselines(t *testing.T) {
	doc, err := ParseDoc([]byte(docFixture))
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	want := map[string]string{
		"src/a.go":       "111111111111",
		"src/dup.go":     "222222222222", // 重复路径：第一个胜出
		"src/my file.go": "333333333333",
		"src/c.go":       "", // 大写摘要 = 非法 → ""
	}
	got := doc.Baselines()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Baselines 不符:\n 得到 %#v\n 期望 %#v", got, want)
	}
}

func TestBaselines_空文档返回非nil(t *testing.T) {
	var doc Doc
	got := doc.Baselines()
	if got == nil {
		t.Fatal("应返回非 nil map：调用方直接赋值不该 panic")
	}
	if len(got) != 0 {
		t.Errorf("期望空 map，得到 %#v", got)
	}
}

// Baselines 用的是解析出的 Path，**不做**覆盖集合兜底（它拿不到覆盖集合）。
// §4.1.1 的兜底由调用方完成：Path 不在覆盖集合里 → 改用 HeaderPath 整段原文。
// 这条把职责边界钉住：`## src/my 555555555555` 这条歧义行，
// Baselines 给键 "src/my"（可能不在集合里），而 HeaderPath 给回整段原文。
func TestBaselines_兜底是调用方的职责(t *testing.T) {
	doc, err := ParseDoc([]byte("## src/my 555555555555\nF: 路径末段恰是 12hex\n"))
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	entries := doc.Entries
	if len(entries) != 1 {
		t.Fatalf("期望 1 个条目，得到 %d", len(entries))
	}
	if entries[0].Path != "src/my" {
		t.Errorf("Path = %q，期望按 §4.1.1 拆分出的 %q", entries[0].Path, "src/my")
	}
	if got := entries[0].HeaderPath(); got != "src/my 555555555555" {
		t.Errorf("HeaderPath() = %q，兜底必须能拿回整段原文 %q", got, "src/my 555555555555")
	}
	if got := doc.Baselines()["src/my"]; got != "555555555555" {
		t.Errorf("Baselines 应按 Path 建键，得到 %q", got)
	}
}

// HeaderPath 的退路：Raw 不可用（人工构造的条目 / Raw 不是条目头文本）时按字段重建。
// 这条退路只在"没有原样字节"时走，但必须有——否则调用方拿到空的兜底路径，
// 就会把这条件报成 ORPHAN ""，等于把异常信息丢掉。
func TestHeaderPath_无Raw时按字段重建(t *testing.T) {
	cases := []struct {
		name  string
		entry Entry
		want  string
	}{
		{"有合法摘要", Entry{Path: "src/a.go", Digest: "8f4b2c1d9e0a", DigestOK: true}, "src/a.go 8f4b2c1d9e0a"},
		{"无摘要", Entry{Path: "src/a.go"}, "src/a.go"},
		{"摘要非法", Entry{Path: "src/a.go", Digest: "8F4B2C1D9E0A"}, "src/a.go"},
		{"Raw 不是条目头", Entry{Path: "src/a.go", Raw: "# 标题"}, "src/a.go"},
		{"零值条目", Entry{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.entry.HeaderPath(); got != c.want {
				t.Errorf("HeaderPath() = %q，期望 %q", got, c.want)
			}
		})
	}
}
