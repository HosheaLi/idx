package tomlx

import (
	"reflect"
	"strings"
	"testing"
)

// mustParse 解析文本并把失败当致命错误——绝大多数用例期望"能解析"。
func mustParse(t *testing.T, text string) Doc {
	t.Helper()
	doc, err := Parse(text)
	if err != nil {
		t.Fatalf("Parse 出错: %v\n原文:\n%s", err, text)
	}
	return doc
}

// scanErr 断言解析失败，并检查错误类型、行号与信息片段。
func scanErr(t *testing.T, text string, wantLine int, wantMsg string) *Error {
	t.Helper()
	_, err := Parse(text)
	if err == nil {
		t.Fatalf("Parse 应当失败，却成功了\n原文:\n%s", text)
	}
	var te *Error
	if !asError(err, &te) {
		t.Fatalf("错误类型 = %T, want *tomlx.Error", err)
	}
	if te.Line != wantLine {
		t.Errorf("错误行号 = %d, want %d（%s）", te.Line, wantLine, te.Msg)
	}
	if wantMsg != "" && !strings.Contains(te.Msg, wantMsg) {
		t.Errorf("错误信息 %q 未含 %q", te.Msg, wantMsg)
	}
	return te
}

// asError 是 errors.As 的薄包装：保持测试文件不额外依赖 errors 包的可读性。
func asError(err error, target **Error) bool {
	te, ok := err.(*Error)
	if ok {
		*target = te
	}
	return ok
}

const sampleTOML = `# 数据源与模型
# 第二行注释

backend = "git"
[model]
name = "deepseek-flash"
base_url = "https://api.deepseek.com/v1"
timeout_seconds = 30
retries = 2
verbose = true

[cache]
dir = "~/.cache/idx"

[[repo]]
path = "~/code/foo"
name = "foo"

[[repo]]
path = "~/code/bar"
`

// TestParse_Shape 是主形状测试：段头（普通与数组表）、键、四种值类型、行号、出现顺序。
//
// 期望值全部手数而来（上面 sampleTOML 的行号是写字面量时逐行数的），
// 不是用被测实现的算法算出来的（TESTING §1）。
func TestParse_Shape(t *testing.T) {
	doc := mustParse(t, sampleTOML)

	// 行号用 `nl -ba sample.toml` 数出来（独立工具，不是从实现反推）。
	wantSections := []Section{
		{Line: 5, Name: "model"},
		{Line: 12, Name: "cache"},
		{Line: 15, Name: "repo", Array: true},
		{Line: 19, Name: "repo", Array: true},
	}
	if !reflect.DeepEqual(doc.Sections, wantSections) {
		t.Fatalf("Sections = %+v\nwant %+v", doc.Sections, wantSections)
	}

	type want struct {
		line    int
		section string
		array   bool
		idx     int
		key     string
		kind    Kind
		str     string
		num     int64
		boolean bool
	}
	wants := []want{
		{4, "", false, 0, "backend", KindString, "git", 0, false},
		{6, "model", false, 0, "name", KindString, "deepseek-flash", 0, false},
		{7, "model", false, 0, "base_url", KindString, "https://api.deepseek.com/v1", 0, false},
		{8, "model", false, 0, "timeout_seconds", KindInt, "", 30, false},
		{9, "model", false, 0, "retries", KindInt, "", 2, false},
		{10, "model", false, 0, "verbose", KindBool, "", 0, true},
		{13, "cache", false, 0, "dir", KindString, "~/.cache/idx", 0, false},
		{16, "repo", true, 1, "path", KindString, "~/code/foo", 0, false},
		{17, "repo", true, 1, "name", KindString, "foo", 0, false},
		{20, "repo", true, 2, "path", KindString, "~/code/bar", 0, false},
	}
	if len(doc.Items) != len(wants) {
		t.Fatalf("Items 数量 = %d, want %d：%+v", len(doc.Items), len(wants), doc.Items)
	}
	for i, w := range wants {
		got := doc.Items[i]
		if got.Line != w.line || got.Section != w.section || got.Array != w.array ||
			got.ArrayIndex != w.idx || got.Key != w.key || got.Kind != w.kind {
			t.Errorf("Items[%d] 定位/类型 = %+v, want line=%d section=%q array=%v idx=%d key=%q kind=%v",
				i, got, w.line, w.section, w.array, w.idx, w.key, w.kind)
			continue
		}
		switch w.kind {
		case KindString:
			if got.Str != w.str {
				t.Errorf("Items[%d].Str = %q, want %q", i, got.Str, w.str)
			}
		case KindInt:
			if got.Int != w.num {
				t.Errorf("Items[%d].Int = %d, want %d", i, got.Int, w.num)
			}
		case KindBool:
			if got.Bool != w.boolean {
				t.Errorf("Items[%d].Bool = %v, want %v", i, got.Bool, w.boolean)
			}
		}
	}
}

// TestParse_ScanIsThinWrapper 钉住冻结签名 Scan 与 Parse 的一致性。
func TestParse_ScanIsThinWrapper(t *testing.T) {
	items, err := Scan(sampleTOML)
	if err != nil {
		t.Fatalf("Scan 出错: %v", err)
	}
	if !reflect.DeepEqual(items, mustParse(t, sampleTOML).Items) {
		t.Fatal("Scan 与 Parse().Items 不一致")
	}
	if _, err := Scan("[oops\n"); err == nil {
		t.Fatal("Scan 应当把语法错误上抛")
	}
}

// TestParse_CommentsAndWhitespace 钉住注释、空行、行内注释与字符串里的 #。
func TestParse_CommentsAndWhitespace(t *testing.T) {
	doc := mustParse(t, "\n# 整行注释\n   \n\t\nkey = \"a#b\" # 行内注释\n# 尾注释\n")
	if len(doc.Items) != 1 || doc.Items[0].Str != "a#b" {
		t.Fatalf("Items = %+v, want 一条 Str=a#b（# 在字符串里是字面量）", doc.Items)
	}
	if len(doc.Sections) != 0 {
		t.Fatalf("Sections = %+v, want 空", doc.Sections)
	}

	empty := mustParse(t, "")
	if len(empty.Items) != 0 || len(empty.Sections) != 0 {
		t.Fatalf("空文档应产出空 Doc，got %+v", empty)
	}
	if got := mustParse(t, "# 只有注释\n\n"); len(got.Items) != 0 || len(got.Sections) != 0 {
		t.Fatalf("只有注释的文档应产出空 Doc，got %+v", got)
	}
}

// TestParse_StringEscapes 钉住只支持 `\\` 与 `\"` 两种转义（子集边界，不是宽容模式）。
func TestParse_StringEscapes(t *testing.T) {
	doc := mustParse(t, `a = "x\\y"`+"\n"+`b = "qu\"ote"`+"\n")
	if got := doc.Items[0].Str; got != `x\y` {
		t.Errorf("a = %q, want x\\y（反斜杠转义）", got)
	}
	if got := doc.Items[1].Str; got != `qu"ote` {
		t.Errorf("b = %q, want qu\"ote（引号转义）", got)
	}

	scanErr(t, `a = "x\n"`+"\n", 1, "不支持的转义")
	scanErr(t, `a = "x`+"\n", 1, "没有闭合")
	scanErr(t, `a = "x\`+"\n", 1, "孤立的反斜杠")
}

// TestParse_StringArray 钉住字符串数组：单行、跨行、尾逗号、数组内注释、逐项行号。
func TestParse_StringArray(t *testing.T) {
	doc := mustParse(t, `ext = ["go", "py"]`+"\n")
	it := doc.Items[0]
	if it.Kind != KindStringArray {
		t.Fatalf("Kind = %v, want KindStringArray", it.Kind)
	}
	if !reflect.DeepEqual(it.Array_, []string{"go", "py"}) {
		t.Fatalf("Array_ = %q, want [go py]", it.Array_)
	}

	multi := `ext = ["go",   # 行内
        "py",
        "ts",   # 尾逗号
]` + "\n"
	doc = mustParse(t, multi)
	it = doc.Items[0]
	if !reflect.DeepEqual(it.Array_, []string{"go", "py", "ts"}) {
		t.Fatalf("Array_ = %q, want [go py ts]", it.Array_)
	}
	// 逐项行号：`"ts"` 在第 3 行。这条是"错误必须指向出错那一行"的依据。
	if len(it.ArrayItems) != 3 {
		t.Fatalf("ArrayItems = %+v, want 3 项", it.ArrayItems)
	}
	if it.ArrayItems[0].Line != 1 || it.ArrayItems[1].Line != 2 || it.ArrayItems[2].Line != 3 {
		t.Errorf("ArrayItems 行号 = %+v, want 1/2/3", it.ArrayItems)
	}

	scanErr(t, "ext = [\"a\" \"b\"]\n", 1, "缺少逗号")
	// 跨行也不能省逗号：`["a"\n"b"]` 不是合法 TOML，静默接受会把两个元素当成一个列表。
	scanErr(t, "ext = [\"a\"\n\"b\"]\n", 2, "缺少逗号")
	// 逗号本身可以在下一行——这是合法写法，不能被上面的判据误伤。
	commaNextLine := mustParse(t, "ext = [\"a\"\n, \"b\"]\n")
	if !reflect.DeepEqual(commaNextLine.Items[0].Array_, []string{"a", "b"}) {
		t.Fatalf("Array_ = %q, want [a b]（逗号在下一行是合法写法）", commaNextLine.Items[0].Array_)
	}
	// 值之后、逗号之前的行内注释也是合法写法。
	commentBeforeComma := mustParse(t, "ext = [\"a\" # 注释\n, \"b\"]\n")
	if !reflect.DeepEqual(commentBeforeComma.Items[0].Array_, []string{"a", "b"}) {
		t.Fatalf("Array_ = %q, want [a b]（逗号前的行内注释是合法写法）", commentBeforeComma.Items[0].Array_)
	}
	scanErr(t, "ext = [,\"a\"]\n", 1, "空项")
	scanErr(t, "ext = [1]\n", 1, "必须是双引号字符串")
	scanErr(t, "ext = [\"a\",\n", 1, "数组没有闭合")
}

// TestParse_CRLF 钉住 CRLF：行号不因 \r 错位，值里不残留 \r。
func TestParse_CRLF(t *testing.T) {
	crlf := strings.ReplaceAll(sampleTOML, "\n", "\r\n")
	doc := mustParse(t, crlf)
	if !reflect.DeepEqual(doc, mustParse(t, sampleTOML)) {
		t.Fatalf("CRLF 与 LF 的解析结果不一致\nCRLF: %+v", doc)
	}
}

// TestParse_Values 钉住整数边界与布尔。
func TestParse_Values(t *testing.T) {
	doc := mustParse(t, "a = -5\nb = 0\nc = 9223372036854775807\nd = true\ne = false\n")
	wants := []int64{-5, 0, 9223372036854775807}
	for i, w := range wants {
		if doc.Items[i].Int != w {
			t.Errorf("Items[%d].Int = %d, want %d", i, doc.Items[i].Int, w)
		}
	}
	if !doc.Items[3].Bool || doc.Items[4].Bool {
		t.Errorf("布尔值解析错：%+v %+v", doc.Items[3], doc.Items[4])
	}

	// TOML 的布尔只有小写字面量；`TRUE` 是"写错了"，不是"另一种真"。
	scanErr(t, "a = TRUE\n", 1, "无法识别")
	scanErr(t, "a = yes\n", 1, "无法识别")
	scanErr(t, "a = 9223372036854775808\n", 1, "不是合法整数")
}

// TestParse_SyntaxErrors 钉住语法错误一律带行号，且信息指出出错的东西。
func TestParse_SyntaxErrors(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		wantLine int
		wantMsg  string
	}{
		{"段头缺右括号", "[model\n", 1, "]"},
		{"空段名", "[]\n", 1, "段头"},
		{"数组表缺右括号", "[[repo]\n", 1, "]"},
		{"段头后有多余内容", "[model] x\n", 1, "多余内容"},
		{"缺等号", "key \"v\"\n", 1, "缺少 ="},
		{"缺值", "key =\n", 1, "缺少值"},
		{"缺键", "= \"v\"\n", 1, "键名"},
		{"值后有多余内容", "key = \"v\" extra\n", 1, "多余内容"},
		{"无法识别的值", "key = 256k\n", 1, "无法识别"},
		{"重复的键", "a = 1\na = 2\n", 2, "重复的键"},
		{"重复的段", "[m]\n[m]\n", 2, "重复的段"},
		{"跨行字符串", "a = \"x\n", 1, "没有闭合"},
		{"错误行号取真实行", "# c\n# c\n\na = 256k\n", 4, "无法识别"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			scanErr(t, c.text, c.wantLine, c.wantMsg)
		})
	}
}

// TestParse_ArraySectionInstances 钉住数组表可以重复出现（`[[repo]]` 多条），
// 且**同一实例内**的重复键仍然报错。
func TestParse_ArraySectionInstances(t *testing.T) {
	doc := mustParse(t, "[[repo]]\npath = \"a\"\n[[repo]]\npath = \"b\"\n")
	if len(doc.Items) != 2 {
		t.Fatalf("Items = %+v, want 2 条", doc.Items)
	}
	if doc.Items[0].ArrayIndex != 1 || doc.Items[1].ArrayIndex != 2 {
		t.Errorf("ArrayIndex = %d/%d, want 1/2", doc.Items[0].ArrayIndex, doc.Items[1].ArrayIndex)
	}
	// 不同实例里的同名列合法。
	if !reflect.DeepEqual(doc.Items[0].Key, doc.Items[1].Key) {
		t.Fatal("两个实例的键名应当都是 path")
	}

	scanErr(t, "[[repo]]\npath = \"a\"\npath = \"b\"\n", 3, "重复的键")
	// 普通段重复出现是错的；数组表重复出现是对的。
	scanErr(t, "[m]\n[m]\n", 2, "重复的段")
}

// TestError_Format 钉住错误串的形状：`<行号>: <说明>`。
//
// 调用方按这个约定用 `fmt.Errorf("%s:%w", path, err)` 拼出 `<文件>:<行号>: <说明>`
// （§2.2「指出出错的那一行」）——形状变了会让所有调用方的错误信息一起走样。
func TestError_Format(t *testing.T) {
	err := &Error{Line: 3, Msg: "未知键 max_file_byte"}
	if got, want := err.Error(), "3: 未知键 max_file_byte"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	// Parse 返回的错误必须同时满足 errors.As 与类型断言（调用方两种写法都要能用）。
	_, perr := Parse("a = 256k\n")
	if _, ok := perr.(*Error); !ok {
		t.Fatalf("Parse 的错误类型 = %T, want *tomlx.Error", perr)
	}
}

// TestParse_KeyCharacters 钉住裸键的字符集（子集只支持裸键）。
func TestParse_KeyCharacters(t *testing.T) {
	doc := mustParse(t, "max_file_bytes = 1\nTimeout_Seconds = 2\na-b = 3\n")
	want := []string{"max_file_bytes", "Timeout_Seconds", "a-b"}
	for i, w := range want {
		if doc.Items[i].Key != w {
			t.Errorf("Items[%d].Key = %q, want %q", i, doc.Items[i].Key, w)
		}
	}
	scanErr(t, "\"quoted\" = 1\n", 1, "键名")
	scanErr(t, "1key = 1\n", 1, "键名")
}
