package extract

import (
	"regexp"
	"strings"
)

// 本文件是 Java / C# / Kotlin / Swift / Rust / Ruby / C / C++ 的声明抽取。
//
// 与 decl_a.go 的差别在于可见性怎么判：
//   - Java / C# 有关键字（`public` / `protected` / `internal`），逐行就能判；
//   - Kotlin / Swift 的默认可见性是"模块内可见"，且函数内的局部变量与类属性
//     在行形态上完全一样——所以 `val`/`let`/`var` 只在**显式写了可见性**时才抽；
//   - Rust 有 `pub`；Ruby 没有可见性概念（`private` 是运行时调用，不跟踪）；
//   - C/C++ 靠"顶格 + 有返回类型"区分声明与函数体里的语句，`static` 一律不算导出。

// 各语言的"声明识别器"与"跳过规则"。全部是包级只读字面量，不迭代。
var (
	// Kotlin：修饰符前缀 + 声明关键字 + 名字。val/var 另见 kotlinSkip。
	kotlinDeclRE = regexp.MustCompile(`^(?:(?:public|internal|protected|private|open|abstract|final|override|suspend|inline|operator|infix|tailrec|const|lateinit|data|sealed|enum|annotation|value|companion|external|actual|expect|noinline|crossinline|reified|vararg)\s+)*(?:fun|class|object|interface|val|var|typealias)\s+[A-Za-z_]\w*`)
	kotlinVisRE  = regexp.MustCompile(`^(?P<mods>(?:(?:public|internal|protected|private|open|abstract|final|override|suspend|inline|operator|infix|tailrec|const|lateinit|data|sealed|enum|annotation|value|companion|external|actual|expect|noinline|crossinline|reified|vararg)\s+)*)(?P<kind>fun|class|object|interface|val|var|typealias)\s`)

	// Swift：`[修饰符] func|init|class|struct|enum|protocol|extension|typealias|var|let|subscript`。
	swiftDeclRE = regexp.MustCompile(`^(?:(?:public|open|internal|private|fileprivate|final|static|class|mutating|nonmutating|override|required|convenience|indirect|lazy|weak|unowned|dynamic|@\w+)\s+)*(?:func|init|class|struct|enum|protocol|extension|typealias|var|let|subscript)\b`)
	swiftVisRE  = regexp.MustCompile(`^(?P<mods>(?:(?:public|open|internal|private|fileprivate|final|static|class|mutating|nonmutating|override|required|convenience|indirect|lazy|weak|unowned|dynamic|@\w+)\s+)*)(?P<kind>func|init|class|struct|enum|protocol|extension|typealias|var|let|subscript)\b`)

	// Rust：`pub` / `pub(crate)` / `pub(in path)` 开头的声明才导出。
	rustDeclRE = regexp.MustCompile(`^pub(?:\s*\([^)]*\))?\s+(?:(?:async|const|unsafe|extern|default)\s+)*(?:fn|struct|enum|trait|type|const|static|mod|union)\s+[A-Za-z_]\w*`)

	// Ruby：`def` / `class` / `module`。
	// ponytail: 上限 = 不跟踪 `private`/`protected`（它们是运行时调用，不是修饰符），
	// 所以私有方法也会进 A；升级时机 = Ruby 项目出现因私有方法变动而误报 C2。
	rubyDeclRE = regexp.MustCompile(`^(?:def\s+[A-Za-z_]\w*[?!=]?|class\s+[A-Z]\w*|module\s+[A-Z]\w*)`)

	// C/C++：顶格的类型声明与函数声明。
	cTypeDeclRE = regexp.MustCompile(`^(?:class|struct|union|enum|namespace)\s+[A-Za-z_]\w*`)
	cFuncDeclRE = regexp.MustCompile(`^[A-Za-z_][\w \t:*]*[*& \t][A-Za-z_]\w*\s*\(`)
)

// cLeaderBlock 是"顶格出现但不是声明"的关键字。
//
// `static` 在里面是**语义决定**：C 的 static 函数/变量是文件局部的，不是导出。
// `typedef`/`extern`/`using`/`template` 在里面是**能力决定**：它们的声明头
// 与宏、模板参数、链接指示揉在一行，正则判不准就不猜（记在包注释里）。
var cLeaderBlock = map[string]bool{
	"return": true, "if": true, "for": true, "while": true, "switch": true,
	"else": true, "do": true, "goto": true, "break": true, "continue": true,
	"case": true, "default": true, "static": true, "typedef": true,
	"using": true, "template": true, "extern": true, "inline": true,
	"sizeof": true, "throw": true, "new": true, "delete": true,
}

// modifierDecls 处理"可见性由行首关键字给出"的语言（Java / C#）。
//
// 只列显式写了可见性关键字的声明：包私有/默认可见的成员在真实工程里数量巨大，
// 而且与函数体里的语句无法靠行形态区分。
func modifierDecls(lines []string, isDecl func(string) bool) declResult {
	var r declResult
	for i := 0; i < len(lines); {
		line := lines[i]
		if !isDecl(strings.TrimSpace(line)) {
			i++
			continue
		}
		text, next, ok := headDecl(lines, i, indentWidth(line), "{};")
		if !ok {
			r.uncertain = true
		}
		if text = strings.TrimSuffix(cutArrowAtDepth0(text), ";"); text != "" {
			r.items = append(r.items, text)
		}
		i = next
	}
	return r
}

// cutArrowAtDepth0 截掉 C# 的表达式体（`public int F() => 1;` 里的 `=> 1`）：
// 那是实现，不是签名。Java 没有 `=>`（lambda 是 `->`），所以这个函数对 Java 是无操作。
//
// 只认深度 0 的箭头：`public void F(Func<int, int> g = x => x)` 里的箭头在参数表的
// 括号里，不该截。
func cutArrowAtDepth0(s string) string {
	depth := 0
	for i := 0; i+1 < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && s[i] == '=' && s[i+1] == '>' {
			return strings.TrimSpace(s[:i])
		}
	}
	return s
}

// isJavaDecl 报告一行是否是 Java 的公开声明（JLS §6.6：public / protected）。
func isJavaDecl(trim string) bool {
	return strings.HasPrefix(trim, "public ") || strings.HasPrefix(trim, "protected ")
}

// isCSharpDecl 报告一行是否是 C# 的公开声明。
// `internal` 也算：它的可见范围是"本程序集"，而索引的读者就是同一个程序集里的 agent。
func isCSharpDecl(trim string) bool {
	return strings.HasPrefix(trim, "public ") || strings.HasPrefix(trim, "protected ") ||
		strings.HasPrefix(trim, "internal ")
}

// kotlinSkip 报告一条 Kotlin 声明是否该跳过。
//
//   - `private` 一律跳过；
//   - `val`/`var` 只在显式写了可见性 / `const` / `override` 时才抽：函数体内的
//     局部 `val x = 1` 与类属性在行形态上一模一样，抽了就是把局部变量当契约。
func kotlinSkip(line string) bool {
	m := kotlinVisRE.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	mods, kind := m[1], m[2]
	if strings.Contains(mods, "private") {
		return true
	}
	if kind == "val" || kind == "var" {
		return !hasAny(mods, "public", "internal", "protected", "const", "override")
	}
	return false
}

// swiftSkip 报告一条 Swift 声明是否该跳过。规则与 kotlinSkip 同构：
// `private`/`fileprivate` 跳过；`var`/`let` 只在显式可见性（或 static/lazy/override）时才抽。
func swiftSkip(line string) bool {
	m := swiftVisRE.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	mods, kind := m[1], m[2]
	if strings.Contains(mods, "private") || strings.Contains(mods, "fileprivate") {
		return true
	}
	if kind == "var" || kind == "let" {
		return !hasAny(mods, "public", "open", "internal", "static", "lazy", "override")
	}
	return false
}

// cDecls 抽 C/C++ 的导出声明：类型声明与函数声明/定义。
//
// 三条判定，缺一不可：
//  1. **顶格**：函数体里的语句是缩进的，声明按惯例从第 0 列开始；
//  2. 行首关键字不在 cLeaderBlock 里（`static` 是文件局部，控制流不是声明）；
//  3. 函数形态必须是"返回类型 + 名字 + `(`"——名字前必须有一个空白或 `*`/`&`
//     作分隔，否则 `init();` 这种顶格调用会被读成"返回类型 ini + 函数名 t"。
//
// 不抽的：宏、函数指针声明、typedef、extern、全局变量（都在包注释的已知误判里）。
//
// ponytail: 上限 = 顶格的类型声明 + 函数声明；升级时机 = C/C++ 成为主要语料，
// 那时上真正的预处理器与声明解析（现在的取舍是宁可漏列宏，也不把宏体当声明）。
func cDecls(lines []string) declResult {
	var r declResult
	for i := 0; i < len(lines); {
		line := lines[i]
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			i++
			continue
		}
		trim := strings.TrimSpace(line)
		if cLeaderBlock[firstIdent(trim)] {
			i++
			continue
		}
		if !cTypeDeclRE.MatchString(trim) && !cFuncDeclRE.MatchString(trim) {
			i++
			continue
		}
		text, next, ok := headDecl(lines, i, 0, "{;")
		if !ok {
			r.uncertain = true
		}
		if text != "" {
			r.items = append(r.items, strings.TrimSuffix(text, ";"))
		}
		i = next
	}
	return r
}

// hasAny 报告 s 里是否出现任意一个子串（用于修饰符集合的判定）。
func hasAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
