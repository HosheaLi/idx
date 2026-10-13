package extract

import (
	"strings"
	"testing"
)

// Normalize 的期望值全部是**手算的字面量**，依据是各语言自己的词法规则
// （TESTING §1：期望值不得来自实现）：
//
//   - Go：`//` 与 `/* */` 是注释；`"…"`/`'…'`/“ `…` “ 是字符串，**字符串里的
//     `//` 不是注释**，反引号原始字符串可跨行（Go 语言规范 String literals）；
//   - Python：`#` 到行尾是注释；三引号字符串按**文档字符串**处理（PEP 257 的惯例，
//     §3.2 明说了"Python 的 `#` 与 docstring 都要有样料"）；
//   - Java：`//` 与 `/* */`；`"…"` 是字符串，**字符串里的 `//` 不是注释**
//     （JLS §3.6/§3.10）；
//   - TS/JS：`//`、`/* */`、以及模板字符串 “ `…` “（ECMA-262 11.8.6，可跨行）；
//   - Rust：`//` 与 `/* */`；**`'` 不当作字符串定界符**——Rust 里 `'a` 是生命周期
//     参数（Reference: Lifetimes），把它当引号会吞掉后半行。
func TestNormalize_字面量(t *testing.T) {
	cases := []struct {
		name string
		lang Lang
		in   string
		want string
	}{
		{
			name: "Go 行注释、空行、制表缩进都消失",
			lang: LangGo,
			in:   "package a\n\n// Add 返回和\nfunc Add(a, b int) int {\n\treturn a + b\n}\n",
			want: "package a\nfunc Add(a, b int) int {\nreturn a + b\n}",
		},
		{
			name: "Go 字符串里的 // 不是注释",
			lang: LangGo,
			in:   "var u = \"http://x\" // 注释\n",
			want: "var u = \"http://x\"",
		},
		{
			name: "Go 反引号原始字符串跨行且内容原样保留",
			lang: LangGo,
			in:   "const q = `\n// 不是注释\nSELECT 1\n`\n",
			want: "const q = `\n// 不是注释\nSELECT 1\n`",
		},
		{
			name: "Go 块注释跨行时换行被保留（行结构不塌）",
			lang: LangGo,
			in:   "a /* x\ny */ b\n",
			want: "a\nb",
		},
		{
			// 如实记账：本包**不折叠行内空白**（折叠会动到字符串里的数据）。
			// 代价是"删掉行中间的块注释"会留下两个空格，见包注释的已知误判清单。
			name: "Go 行内块注释留下原空格",
			lang: LangGo,
			in:   "x /* c */ y\n",
			want: "x  y",
		},
		{
			name: "Python docstring 被当注释去掉",
			lang: LangPython,
			in:   "def f():\n    \"\"\"文档。\"\"\"\n    return 1\n",
			want: "def f():\nreturn 1",
		},
		{
			name: "Python 单引号三引号同样处理",
			lang: LangPython,
			in:   "def f():\n    '''文档。'''\n    return 1\n",
			want: "def f():\nreturn 1",
		},
		{
			name: "Python # 注释",
			lang: LangPython,
			in:   "x = 1  # 注释\n# 整行注释\ny = 2\n",
			want: "x = 1\ny = 2",
		},
		{
			name: "Python 字符串里的 # 不是注释",
			lang: LangPython,
			in:   "s = \"# 不是注释\"\n",
			want: "s = \"# 不是注释\"",
		},
		{
			name: "Java 行注释与块注释",
			lang: LangJava,
			in:   "public class A { // 注释\n    /* 块 */\n    public int f() { return 1; }\n}\n",
			want: "public class A {\npublic int f() { return 1; }\n}",
		},
		{
			name: "TS 模板字符串里的 // 不是注释",
			lang: LangTS,
			in:   "const s = `a // b`\n// c\n",
			want: "const s = `a // b`",
		},
		{
			name: "Rust 的生命周期 'a 不被当引号",
			lang: LangRust,
			in:   "pub fn f<'a>(x: &'a str) -> &'a str { // 注释\n    x\n}\n",
			want: "pub fn f<'a>(x: &'a str) -> &'a str {\nx\n}",
		},
		{
			name: "C 的 CRLF 被行尾空白规则吃掉",
			lang: LangC,
			in:   "int f() {\r\n    return 0;\r\n}\r\n",
			want: "int f() {\nreturn 0;\n}",
		},
		{
			name: "LangOther 只去行尾空白，空行与行首缩进原样保留",
			lang: LangOther,
			in:   "# 标题  \n\n  正文\t\n",
			want: "# 标题\n\n  正文\n",
		},
		{
			name: "空输入",
			lang: LangGo,
			in:   "",
			want: "",
		},
		{
			name: "空输入 LangOther",
			lang: LangOther,
			in:   "",
			want: "",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Normalize([]byte(c.in), c.lang); got != c.want {
				t.Errorf("Normalize(%q, %s)\n got: %q\nwant: %q", c.in, c.lang, got, c.want)
			}
		})
	}
}

// C0 的判据是"去注释归一化后相同"（ARCHITECTURE §7.1）。三份样料各覆盖一种
// 注释语法（Go 的 //、Java 的 // 与 /* */、Python 的 # 与 docstring），
// 改动内容**只有注释、缩进与空行**——所以两边必须归一化到同一串。
func TestNormalize_C0判据_仅注释与空白变化(t *testing.T) {
	cases := []struct {
		name    string
		lang    Lang
		oldSrc  string
		newSrc  string
		comment string
	}{
		{
			name:    "Go 注释改写 + 缩进由 Tab 变空格 + 多一个空行",
			lang:    LangGo,
			oldSrc:  "package a\n\n// Add 返回两数之和。\nfunc Add(a, b int) int {\n\treturn a + b\n}\n",
			newSrc:  "package a\n// Add 返回 a+b。\nfunc Add(a, b int) int {\n        return a + b\n}\n\n",
			comment: "Go 语言规范：注释不是 token，缩进与空行不参与语法",
		},
		{
			name:    "Java 注释由行注释改成块注释",
			lang:    LangJava,
			oldSrc:  "public class A {\n    // 计数\n    public int f() { return 1; }\n}\n",
			newSrc:  "public class A {\n    /* 计数（改写成块注释） */\n    public int f() { return 1; }\n}\n",
			comment: "JLS §3.6：// 与 /* */ 都是空白",
		},
		{
			name:    "Python docstring 改写",
			lang:    LangPython,
			oldSrc:  "def issue(user_id):\n    \"\"\"签发会话。\"\"\"\n    return Token(user_id)\n",
			newSrc:  "def issue(user_id):\n    \"\"\"签发会话并返回 Token。\"\"\"\n    return Token(user_id)\n",
			comment: "PEP 257：docstring 是文档不是运行语义",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Logf("依据：%s", c.comment)
			oldN := Normalize([]byte(c.oldSrc), c.lang)
			newN := Normalize([]byte(c.newSrc), c.lang)
			if oldN != newN {
				t.Errorf("仅注释/空白变化却归一化不等\nold: %q\nnew: %q", oldN, newN)
			}
		})
	}
}

// 反面对照：真正改了代码就必须归一化不等——否则 C0 会把真实变更吃掉。
// 每一条都是"注释里也能写出的字面量对比"：值改了、标识符改名、语句顺序变了。
func TestNormalize_非C0必须不等(t *testing.T) {
	cases := []struct {
		name   string
		lang   Lang
		oldSrc string
		newSrc string
	}{
		{"Go 返回值改了", LangGo, "func f() int { return 1 }", "func f() int { return 2 }"},
		{"Go 字符串里改了一个字", LangGo, "var u = \"http://x\"", "var u = \"http://y\""},
		{"Go 标识符改名", LangGo, "func f() { return a + b }", "func f() { return a + c }"},
		{"Python 实参改了", LangPython, "issue(1)", "issue(2)"},
		{"Java 常量改了", LangJava, "int a = 1;", "int a = 2;"},
		{"Go 加了一个函数", LangGo, "func f() {}", "func f() {}\nfunc g() {}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if Normalize([]byte(c.oldSrc), c.lang) == Normalize([]byte(c.newSrc), c.lang) {
				t.Errorf("真实变更被判成归一化相同：%q vs %q", c.oldSrc, c.newSrc)
			}
		})
	}
}

// 纯函数 + 稳定性：同一输入连算多次必须字节相同（§3.2 的"纯函数"条）。
func TestNormalize_稳定(t *testing.T) {
	src := []byte("package a\n\n// c\nfunc f() { /* x */ return }\n")
	first := Normalize(src, LangGo)
	for i := 0; i < 5; i++ {
		if got := Normalize(src, LangGo); got != first {
			t.Fatalf("第 %d 次调用结果不同：%q != %q", i, got, first)
		}
	}
}

// 边界：空文件、只有注释的文件、非 UTF-8 字节都不能 panic（任务判据）。
func TestNormalize_边界(t *testing.T) {
	if got := Normalize(nil, LangGo); got != "" {
		t.Errorf("nil 输入 = %q, want \"\"", got)
	}
	// 只有注释：全部行被去掉 → 空串。
	if got := Normalize([]byte("// a\n/* b */\n"), LangGo); got != "" {
		t.Errorf("只有注释 = %q, want \"\"", got)
	}
	if got := Normalize([]byte("# a\n"), LangPython); got != "" {
		t.Errorf("只有注释 = %q, want \"\"", got)
	}
	// 非 UTF-8：只要求不 panic 且稳定（内容本身由正则按字节处理）。
	bad := []byte{0xff, 0xfe, '\n', '#', ' ', 0x80, '\n'}
	first := Normalize(bad, LangPython)
	if first != Normalize(bad, LangPython) {
		t.Error("非 UTF-8 输入两次调用结果不同")
	}
	// 按字节查 U+FFFD 的编码（EF BF BD）：用 ContainsRune 会把 0xff 这类
	// 非法字节**解码**成 RuneError，于是永远为真，测不出东西。
	if strings.Contains(first, "\uFFFD") {
		t.Error("非法字节不应被替换成 U+FFFD：那会让两份不同的字节流归一化成同一串")
	}
}
