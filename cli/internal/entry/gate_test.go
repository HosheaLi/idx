package entry

import (
	"reflect"
	"testing"
	"unicode/utf8"
)

// 本文件钉住 ARCHITECTURE §6 的三条机械闸门与冻结签名里的 MainType / SItem / Veto。
//
// 期望值来源（每条测试的注释里再写一遍）：
//   - G1 2/16、G2 仅 9/16 特异、G3 优 0.0 / 劣 2.8 —— §6 末的实测依据
//   - G2 ① 的正则字面量来自 §6 表格："锚点匹配 ^[A-Za-z_][A-Za-z0-9_]*$"
//   - 出现次数（>3 / 恰好 3）是**手数**出来的，不是被测实现算的
//   - MainType 的匹配用例（Java/Python/Go/TS 四行）来自 §6 更正块的表格**逐字**

// srcWithAnchor 是 G1/G2 共用的源文件夹具：锚点在这段文本里恰好出现 1 次。
const srcWithAnchor = `package session

// issueTTL 是会话票据的有效期上限。
const issueTTL = 30 * time.Minute

func Issue(userID string) (Token, error) { return newToken(userID, issueTTL) }
`

// TestG1_AnchorMustExist 钉住 G1（§6 表格）：锚点在源文件里真实出现才放行。
//
// 实测依据：云端 2/16 的锚点不存在。
func TestG1_AnchorMustExist(t *testing.T) {
	cases := []struct {
		name   string
		anchor string
		src    []byte
		wantOK bool
	}{
		{"存在", "issueTTL", []byte(srcWithAnchor), true},
		{"不存在", "tokenExpiry", []byte(srcWithAnchor), false},
		{"源为空", "issueTTL", nil, false},
		{"大小写不同即不存在", "issuettl", []byte(srcWithAnchor), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SourceHas(tc.src, tc.anchor); got != tc.wantOK {
				t.Fatalf("SourceHas(anchor=%q) = %v，want %v", tc.anchor, got, tc.wantOK)
			}
		})
	}
}

// TestG2_AnchorShape 钉住 G2① 的判据：`^[A-Za-z_][A-Za-z0-9_]*$`（§6 表格逐字）。
//
// 这里**直接测那条判据**（`identifierRE`，它的模式就是 §6 表格里的正则原文），
// 而不是绕过 CheckAnchor 走一遍 G1：形状与存在性是两条独立判据，
// 混在一起测会让"含 ( ) : 的锚点被拒"这条断言实际测的是"它不在源文件里"。
// 两条判据在 CheckAnchor 里的**顺序**由 TestGateOrder_G1BeforeG2 单独钉住。
//
// 表格同时点名 `@redacted-anchor(of:)` 必须在此被拒——含 `(` `)` `:`。
func TestG2_AnchorShape(t *testing.T) {
	cases := []struct {
		anchor string
		want   bool
		why    string
	}{
		{"issueTTL", true, "字母开头 + 字母数字 → 匹配"},
		{"_tmp1", true, "下划线开头 + 数字 → 匹配"},
		{"a_1", true, "下划线在中间 → 匹配"},
		{"redacted-anchor(of:)", false, "含 ( ) : → §6 表格点名的 @redacted-anchor(of:) 被拒"},
		{"a.b", false, "含 . → 拒"},
		{"a b", false, "含空格 → 拒"},
		{"1abc", false, "数字开头 → ^[A-Za-z_] 不匹配"},
		{"", false, "空锚点 → 不匹配（它连标识符都不是）"},
		{"甲", false, "CJK 不在 [A-Za-z_] → 拒"},
		{"a-b", false, "含 - → 拒（分隔符不算标识符字符）"},
	}
	for _, tc := range cases {
		t.Run(tc.anchor, func(t *testing.T) {
			if got := identifierRE.MatchString(tc.anchor); got != tc.want {
				t.Fatalf("identifierRE(%q) = %v，want %v（%s）", tc.anchor, got, tc.want, tc.why)
			}
		})
	}
}

// TestGateOrder_G1BeforeG2 钉住 G1 与 G2 的**顺序**：一个"形状合法但不存在"的锚点
// 上报 G1，而不是 G2。
//
// 依据：D23 的闸门列是 `status --why` 的归因依据。模型编造一个标识符时，
// 报 G2 会把"锚点不存在"说成"锚点不够特异"，归因就错了。
func TestGateOrder_G1BeforeG2(t *testing.T) {
	v, ok := CheckAnchor([]byte(srcWithAnchor), "nope", "")
	if ok {
		t.Fatal("源文件里没有 nope，必须被拒")
	}
	if v.Gate != "G1" {
		t.Fatalf("闸门 = %q，want G1（存在性先于特异性）", v.Gate)
	}
	// 反向：形状不合法但**存在**于源文件里 → 必须归 G2。
	src3 := []byte("// @redacted-anchor(of:) 出现在注释里\n")
	v3, ok3 := CheckAnchor(src3, "redacted-anchor(of:)", "")
	if ok3 {
		t.Fatal("含括号的锚点在源文件里出现过，仍必须被拒")
	}
	if v3.Gate != "G2" {
		t.Fatalf("闸门 = %q，want G2（存在性过了、形状不过）", v3.Gate)
	}
}

// TestG2_AnchorTooCommon 钉住 G2②：整词出现 **>3** 次即拒；**恰好 3 次放行**。
//
// 次数是手数的：
//   - srcThree = `series` 出现 3 次（3 行注释各 1 次）
//   - srcFour  = `series` 出现 4 次（第 4 次在 `let series` 里）
//   - srcTimesTypo = `series` 1 次 + `seriesOf` 1 次 → 整词只 1 次
//     （`\bseries\b` 不匹配 `seriesOf`，因为 `_`/字母都是词字符）
//
// 实测依据：§6 点名 `@redacted-anchor`（类型名，出现 4 次）这类"存在但定位弱"的锚点。
func TestG2_AnchorTooCommon(t *testing.T) {
	srcThree := []byte("// series 说明\n// series 再次\n// series 收尾\n")
	srcFour := []byte("// series 说明\n// series 再次\n// series 收尾\nlet series = 1\n")
	srcTimesTypo := []byte("// series 说明\n// seriesOf 是另一个名字\n")

	cases := []struct {
		name   string
		src    []byte
		anchor string
		wantOK bool
	}{
		{"恰好 3 次放行（边界是 >3）", srcThree, "series", true},
		{"4 次被拒", srcFour, "series", false},
		{"整词 1 次 + 前缀 1 次 → 放行", srcTimesTypo, "series", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 用 Keep 而不是 CheckAnchor：两者共用 checkAnchor，而 Keep 自己
			// 取 MainType(src, path)——这里 path 用 .go 且源里没有同名类型声明，
			// 于是这条测试只压 G2② 那一支。
			if got := Keep(tc.src, "series.go", tc.anchor); got != tc.wantOK {
				t.Fatalf("Keep(%q) = %v，want %v", tc.anchor, got, tc.wantOK)
			}
		})
	}
}

// TestG2_AnchorIsMainType 钉住 G2③：锚点等于**传入的主类型名** → 拒（§6 表格 + D24）。
//
// 这里传 mainType 而不是靠 MainType(src, path) 推：这条测试压的是 G2③ 本身。
// "基名↔声明名"的归一化匹配（大小写/分隔符）由 TestMainType_* 压；
// "非精确大小写的同名锚点放行"由 upgrade_test.go 的 TestUpgrade_G2③_ExactMatchOnly 压。
func TestG2_AnchorIsMainType(t *testing.T) {
	src := []byte("package p\n\ntype Session struct{}\n\nfunc (s Session) TTL() int { return 0 }\n")

	if _, ok := CheckAnchor(src, "Session", "Session"); ok {
		t.Fatal("锚点等于主类型名 Session，应被 G2③ 拒")
	}
	if _, ok := CheckAnchor(src, "TTL", "Session"); !ok {
		t.Fatal("方法名 TTL 不是主类型名，应放行")
	}
	// 主类型名为空（无同名声明，D24）→ 不排除任何锚点。
	if _, ok := CheckAnchor(src, "Session", ""); !ok {
		t.Fatal("MainType 为空时不得排除任何锚点（D24：宁可放过，不可错杀）")
	}
}

// TestG1_TakesPrecedenceOverG2 钉住闸门顺序：G1 先判存在性，不存在时上报 G1 而不是 G2。
//
// 依据：D23 的闸门列取值固定，`status --why` 要靠它归因；
// 一个不存在的锚点同时"形状合法、出现 0 次"，若先报 G2 就会把
// "模型编了一个标识符"说成"锚点不够特异"，归因错了。
func TestG1_TakesPrecedenceOverG2(t *testing.T) {
	v, ok := CheckAnchor([]byte(srcWithAnchor), "nope", "")
	if ok {
		t.Fatal("不存在的锚点必须被拒")
	}
	if v.Gate != "G1" {
		t.Fatalf("闸门 = %q，want G1（存在性先于特异性）", v.Gate)
	}
}

// TestCheckAnchor_VetoCarriesBareAnchor 钉住 CheckAnchor 这一层的 Veto 只记**裸锚点**：
// 它手上只有锚点，没有整行。整行由 Upgrade（手上有 S 行原文）替换后再进 rejected.tsv，
// 那条断言在 upgrade_test.go 的 TestUpgrade_VetoTextIsWholeLine。
func TestCheckAnchor_VetoCarriesBareAnchor(t *testing.T) {
	v, ok := CheckAnchor([]byte(srcWithAnchor), "nope", "")
	if ok {
		t.Fatal("不存在的锚点必须被拒")
	}
	if v.Text != "nope" {
		t.Fatalf("Veto.Text = %q，want %q（裸锚点）", v.Text, "nope")
	}
}

// TestSplitSLine 钉住 S 行原文 →（约束文本，锚点）的拆分。
//
// 依据：`SItem.Text` 的注释"约束文本，不含锚点"+ §4 的条目示例
// `S: 会话 TTL 必须 ≤ token 自身 exp @issueTTL`。
func TestSplitSLine(t *testing.T) {
	cases := []struct {
		name       string
		line       string
		wantText   string
		wantAnchor string
	}{
		{"规范形态", "会话 TTL 必须 ≤ token 自身 exp @issueTTL", "会话 TTL 必须 ≤ token 自身 exp", "issueTTL"},
		{"无锚点", "没有锚点的一条约束", "没有锚点的一条约束", ""},
		{"锚点在中间（取最后一个 @ 之后）", "甲 @a 乙 @b", "甲 @a 乙", "b"},
		{"@ 后紧接空白", "甲 @ b", "甲 @ b", ""},
		{"只有 @", "甲 @", "甲 @", ""},
		{"锚点带语法后缀", "约束 @redacted-anchor(of:)", "约束", "redacted-anchor(of:)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotText, gotAnchor := SplitSLine(tc.line)
			if gotText != tc.wantText || gotAnchor != tc.wantAnchor {
				t.Fatalf("SplitSLine(%q) = (%q, %q)，want (%q, %q)",
					tc.line, gotText, gotAnchor, tc.wantText, tc.wantAnchor)
			}
		})
	}
}

// TestMainType_SpecTable 钉住 §6 更正块的**四行表格**（忽略大小写与 `_`/`-` 后比较，
// 且分隔符集合必须包含 `.`）。
func TestMainType_SpecTable(t *testing.T) {
	cases := []struct {
		name string
		src  string
		path string
		want string
		why  string
	}{
		{
			"Java", "public class SampleController {\n}\n", "SampleController.java", "SampleController",
			"§6 表格第 1 行",
		},
		{
			"Python 下划线基名", "class FooBar:\n    pass\n", "foo_bar.py", "FooBar",
			"§6 表格第 2 行（foo_bar → foobar）",
		},
		{
			"Go 下划线基名", "package p\n\ntype HTTPServer struct{}\n", "http_server.go", "HTTPServer",
			"§6 表格第 3 行（http_server → httpserver）",
		},
		{
			"TS 点号基名", "export class UserService {\n}\n", "user.service.ts", "UserService",
			"§6 表格第 4 行——只剥最后一个扩展名，`user.service` → userservice；" +
				"漏了 `.` 就匹配不上",
		},
		{
			"同名之外的声明不算主类型", "type Other struct{}\n", "session.go", "",
			"D24：只做\"与文件基名同名\"的匹配",
		},
		{
			"无声明", "# 说明\n", "README.md", "",
			"§6 更正块第 2 处缺口：无声明 → 空（不排除任何锚点）",
		},
		{
			"找不到同名就当没有兜底支", "type First struct{}\n", "second.go", "",
			"D24：关闭\"第一个顶层声明\"兜底支",
		},
		{
			"连字符基名", "package p\n\ntype HTTPServer struct{}\n", "http-server.go", "HTTPServer",
			"提示词任务书要求忽略 `_`/`-`；§6 表格只给了下划线，此处按提示词取定（已记歧义）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MainType([]byte(tc.src), tc.path); got != tc.want {
				t.Fatalf("MainType(%q) = %q，want %q（%s）", tc.path, got, tc.want, tc.why)
			}
		})
	}
}

// TestMainType_TopLevelMeansNoIndent 钉住 D24 的"顶层 = 行首无缩进"机械代理。
//
// 三个反例正是 D24 点名的那三处缺口：Go 的方法声明（带 receiver）、
// Python 的嵌套 class、Java 的内部类。
func TestMainType_TopLevelMeansNoIndent(t *testing.T) {
	cases := []struct {
		name string
		src  string
		path string
		want string
	}{
		{
			"Go 顶层类型",
			"package p\n\ntype Session struct{}\n",
			"session.go", "Session",
		},
		{
			"Go 方法收在类型里（方法名不是类型名，且不在行首）",
			"package p\n\ntype S struct{}\n\nfunc (s S) Session() {}\n",
			"session.go", "",
		},
		{
			"Python 嵌套 class",
			"class Outer:\n    class Session:\n        pass\n",
			"session.py", "",
		},
		{
			"Java 内部类",
			"public class Outer {\n    class Session {}\n}\n",
			"session.java", "",
		},
		{
			"Java 带注解的顶层类",
			"@RestController\npublic class SampleController {}\n",
			"SampleController.java", "SampleController",
		},
		{
			"TS 装饰器 + export 的顶层类",
			"@Component()\nexport class UserService {}\n",
			"user.service.ts", "UserService",
		},
		{
			"Swift 协议",
			"protocol SessionStore {\n}\n",
			"sessionstore.swift", "SessionStore",
		},
		{
			"Kotlin object",
			"object SessionStore\n",
			"sessionstore.kt", "SessionStore",
		},
		{
			"Rust enum",
			"pub enum SessionState {\n    Open,\n}\n",
			"session_state.rs", "SessionState",
		},
		{
			"未知扩展名不排除任何锚点",
			"type Session struct{}\n",
			"session.zzz", "",
		},
		{
			"无扩展名不排除任何锚点",
			"type Session struct{}\n",
			"Makefile", "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MainType([]byte(tc.src), tc.path); got != tc.want {
				t.Fatalf("MainType(%q) = %q，want %q", tc.path, got, tc.want)
			}
		})
	}
}

// TestTruncateWidth 钉住 truncateWidth 这个**底层原语**：按显示宽度截出合法 UTF-8 前缀。
//
// 它是 truncateAtClause 的第一层（子句边界落点建在它上面），所以期望值只测
// "宽度上限"本身，不测落点策略——落点由 TestTruncateAtClause 钉住。
// helper 的期望值全部是手算的字面量（每个汉字 2、ASCII 1）。
func TestTruncateWidth(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		limit   int
		want    string
		wantCut bool
		why     string
	}{
		{"不超限原样返回", "甲乙丙", 6, "甲乙丙", false, "3 字 ×2 = 6 ≤ 6"},
		{"恰好超一个字符就整体丢弃", "甲乙丙", 5, "甲乙", true, "甲乙=4 ≤5，再加丙=6 >5 → 舍丙"},
		{"ASCII 按 1 算", "abcdef", 4, "abcd", true, "6 个 ASCII > 4 → 取前 4"},
		{"右侧不留半个多字节字符", "a甲", 2, "a", true, "a=1 ≤2，甲=2 会到 3 → 只留 a"},
		{"空串", "", 0, "", false, "0 ≤ 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, cut := truncateWidth(tc.in, tc.limit)
			if got != tc.want || cut != tc.wantCut {
				t.Fatalf("truncateWidth(%q, %d) = (%q, %v)，want (%q, %v)：%s",
					tc.in, tc.limit, got, cut, tc.want, tc.wantCut, tc.why)
			}
		})
	}
}

// TestTruncateWidth_ResultIsValidUTF8Prefix 钉住"按 rune 走而不是按字节"：
// `s[:n]` 会把汉字劈成半个，写出一个既非原文也无法解释的条目。
func TestTruncateWidth_ResultIsValidUTF8Prefix(t *testing.T) {
	s := "甲乙丙丁"
	for limit := 0; limit <= Width(s); limit++ {
		got, _ := truncateWidth(s, limit)
		if Width(got) > limit {
			t.Fatalf("limit=%d 结果 %q 宽度 %d 超限", limit, got, Width(got))
		}
		if !utf8.ValidString(got) {
			t.Fatalf("limit=%d 结果 %q 不是合法 UTF-8", limit, got)
		}
	}
}

// TestSplitSLine_Empty 是 SplitSLine 的补充：空字符串行。
func TestSplitSLine_Empty(t *testing.T) {
	text, anchor := SplitSLine("")
	if text != "" || anchor != "" {
		t.Fatalf("SplitSLine(\"\") = (%q, %q)，want 空", text, anchor)
	}
}

// TestVetoAndItemZeroValues 钉住冻结签名里的字段名与零值语义，
// 让"改名/加字段"这类契约改动在编译期或这里现形。
func TestVetoAndItemZeroValues(t *testing.T) {
	var it Item
	if it.F != "" || it.FTruncated || it.S != nil {
		t.Fatalf("Item 零值 = %+v，want 全零（空 F = 生成失败，调用方据此不写标记）", it)
	}
	var v Veto
	if v.Gate != "" || v.Text != "" {
		t.Fatalf("Veto 零值 = %+v", v)
	}
	var s SItem
	if s.Text != "" || s.Anchor != "" || s.Uncertain {
		t.Fatalf("SItem 零值 = %+v", s)
	}
}

// TestMainType_ReflectTableShape 用 reflect 钉住 MainType 的签名形态：
// 进 ([]byte, string) 出 string——G2③ 的全部依据就这两个参数。
func TestMainType_ReflectTableShape(t *testing.T) {
	var fn func([]byte, string) string = MainType
	if reflect.TypeOf(fn).NumIn() != 2 || reflect.TypeOf(fn).NumOut() != 1 {
		t.Fatalf("MainType 签名变了：%v", reflect.TypeOf(fn))
	}
}

// TestMatchTypeDeclaration_DefensiveBranches 钉住 matchTypeDeclaration 的两条
// "宁可漏认，不可错认"的分支（返回 ok=false，于是 MainType 返回 ""，
// 不排除任何锚点，D24 的保守方向）：
//  1. 关键字在行尾、后面没有名字
//  2. 后面跟的不是标识符形态（`class 42`）
//
// 这两条都不会误杀锚点，只会漏掉一次"主类型名"的排除——方向是安全的。
func TestMatchTypeDeclaration_DefensiveBranches(t *testing.T) {
	cases := []struct {
		name     string
		line     string
		kinds    []string
		wantName string
		wantOK   bool
	}{
		{"关键字在行尾", "type", []string{"type"}, "", false},
		{"名字不是标识符", "class 42", []string{"class"}, "", false},
		{"泛型参数只取参数前的名字", "class Foo<T> extends Base {", []string{"class"}, "Foo", true},
		{"Python 构造函数形态", "class Foo():", []string{"class"}, "Foo", true},
		{"名字后带分号", "struct Foo;", []string{"struct"}, "Foo", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name, ok := matchTypeDeclaration(tc.line, tc.kinds)
			if ok != tc.wantOK || name != tc.wantName {
				t.Fatalf("matchTypeDeclaration(%q) = (%q, %v)，want (%q, %v)",
					tc.line, name, ok, tc.wantName, tc.wantOK)
			}
		})
	}
}

// TestBaseNameAndExt 直接钉住两个路径助手的行为：MainType 的全部输入就
// （src 的内容、path 的基名与扩展名）这两样，基名剥错一处整条 G2③ 就废了。
//
// 期望值是**手算**的字符串切分（§6 更正块第 3 处缺口：只剥最后一个扩展名）。
func TestBaseNameAndExt(t *testing.T) {
	baseCases := []struct {
		path string
		want string
	}{
		{"session.go", "session"},
		{"src/auth/session.go", "session"},
		{"user.service.ts", "user.service"},
		{"src\\win\\path.go", "path"},
		{".gitignore", ".gitignore"}, // 前导点是隐藏文件，不是扩展名
		{"Makefile", "Makefile"},
		{"a.b.c", "a.b"},
	}
	for _, tc := range baseCases {
		t.Run("base/"+tc.path, func(t *testing.T) {
			if got := baseNameWithoutExt(tc.path); got != tc.want {
				t.Fatalf("baseNameWithoutExt(%q) = %q，want %q", tc.path, got, tc.want)
			}
		})
	}
	extCases := []struct {
		path string
		want string
	}{
		{"session.go", "go"},
		{"src/auth/Session.JAVA", "java"},
		{"user.service.ts", "ts"},
		{"Makefile", ""},
		{".gitignore", ""}, // 隐藏文件没有扩展名
		{"a.", ""},
	}
	for _, tc := range extCases {
		t.Run("ext/"+tc.path, func(t *testing.T) {
			if got := extOf(tc.path); got != tc.want {
				t.Fatalf("extOf(%q) = %q，want %q", tc.path, got, tc.want)
			}
		})
	}
}

// TestSourceHas_EmptyAnchor 钉住空锚点恒为 false：空串是任何字符串的子串，
// 不特判就会让"没有锚点的 S"通过 G1（而那正是 S? 与 S: 的分界）。
func TestSourceHas_EmptyAnchor(t *testing.T) {
	if SourceHas([]byte("anything"), "") {
		t.Fatal("空锚点必须判不存在（空串是一切的子串）")
	}
	if SourceHas(nil, "x") {
		t.Fatal("nil 源文本里不存在任何锚点")
	}
}

// TestMainType_EmptyBaseName 钉住"基名为空 → 返回空"这条防御分支：
// 路径只剩一个扩展名（`go`）时基名空，不得把它当成主类型名去排除锚点。
func TestMainType_EmptyBaseName(t *testing.T) {
	if got := MainType([]byte("type Go struct{}\n"), "go"); got != "" {
		t.Fatalf("MainType(%q) = %q，want 空（基名为空）", "go", got)
	}
	if got := MainType([]byte("type Go struct{}\n"), ""); got != "" {
		t.Fatalf("空路径 = %q，want 空（无扩展名 → 不排除任何锚点）", got)
	}
}

// TestMainType_NormalizedNameDegenerates 钉住 MainType 的一条**可达**防御分支：
// 路径的基名归一化后为空（`_.go` —— 只有一个下划线）时返回 ""，不排除任何锚点。
//
// 注意 `go` 这个路径**不是**这条分支：`baseNameWithoutExt("go")` 返回 "go"
// （最后一个点不在下标 0 之后），归一化后是 "go"，非空。
func TestMainType_NormalizedNameDegenerates(t *testing.T) {
	src := []byte("package p\n\ntype Go struct{}\n")
	if got := MainType(src, "_.go"); got != "" {
		t.Fatalf("MainType(%q) = %q，want 空（基名归一化后为空，不排除任何锚点）", "_.go", got)
	}
}

// TestSplitSLine_AnchorFollowedByMoreText 钉住 SplitSLine 里"锚点后面还有话"
// 的那条分支：后面的文字回到约束文本里，**不静默丢掉**。
func TestSplitSLine_AnchorFollowedByMoreText(t *testing.T) {
	text, anchor := SplitSLine("甲 @a 乙丙")
	if anchor != "a" {
		t.Fatalf("anchor = %q，want %q", anchor, "a")
	}
	if text != "甲 乙丙" {
		t.Fatalf("text = %q，want %q（锚点后的文字必须回到约束文本里）", text, "甲 乙丙")
	}
}
