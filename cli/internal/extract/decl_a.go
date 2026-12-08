package extract

import (
	"regexp"
	"strings"
)

// 本文件是 Go / Python / TypeScript / JavaScript 的声明抽取。
//
// 四个语言的共同点：声明的可见性由**文件名之下的一行文本**就能判定
// （Go 的首字母大写、Python 的前导下划线、TS/JS 的 `export` 关键字），
// 不需要知道"这一行在哪个作用域里"。需要作用域的语言在 decl_b.go。

// ---------------------------------------------------------------------------
// Go
// ---------------------------------------------------------------------------

// goDecls 抽 Go 的导出声明（Go 规范 "Exported identifiers"：首字符大写的
// 标识符才是导出的；`_` 开头不是）。
//
// ponytail: 上限 = 行级正则 + 括号平衡，不建语法树（ARCH §11：M2 用正则起步）；
// 升级时机 = 实测误判率影响实际使用，那时换 tree-sitter。
//
// A 的形态取自 ARCHITECTURE §4 的示例：函数 → `Name(参数) 返回值`，
// 方法 → `接收者类型.Name(参数) 返回值`。保留接收者类型是刻意的：
// 少了它，"把方法从 A 挪到 B"会判成 C1（A 保留）而不是 C2（A 重算），
// 而那是实打实的接口变更。
func goDecls(lines []string) declResult {
	var r declResult
	for i := 0; i < len(lines); {
		line := lines[i]
		trim := strings.TrimSpace(line)
		kind := goDeclKind(trim)

		switch kind {
		case "func":
			text, next, ok := goFuncDecl(lines, i, indentWidth(line))
			r.add(text, ok)
			i = next
		case "type", "var", "const":
			if goGroupOpen(trim, kind) {
				items, next, ok := goGroupDecls(lines, i)
				r.items = append(r.items, items...)
				if !ok {
					r.uncertain = true
				}
				i = next
				continue
			}
			text, next, ok := goSingleDecl(lines, i, indentWidth(line), kind)
			r.add(text, ok)
			i = next
		default:
			i++
		}
	}
	return r
}

// add 把一次抽取结果并进集合（text 为空表示"识别了但没导出"，不是失败）。
func (r *declResult) add(text string, ok bool) {
	if !ok {
		r.uncertain = true
	}
	if text != "" {
		r.items = append(r.items, text)
	}
}

// goDeclKind 返回行首的声明关键字（func/type/var/const），没有则空串。
// 它必须拒绝 `constraints := …` 这类"看起来像但多了字母"的行。
func goDeclKind(trim string) string {
	for _, kw := range []string{"func", "type", "var", "const"} {
		if trim == kw || strings.HasPrefix(trim, kw+" ") || strings.HasPrefix(trim, kw+"\t") || strings.HasPrefix(trim, kw+"(") {
			return kw
		}
	}
	return ""
}

// goGroupOpen 报告这一行是不是成组声明块的开头（`var (` / `const (` / `type (`）。
func goGroupOpen(trim, kind string) bool {
	return strings.HasPrefix(trim, kind+"(") || strings.HasPrefix(trim, kind+" (")
}

// goSingleDecl 处理单条 `type` / `var` / `const` 声明，只保留导出的。
//
// 文本**去掉声明关键字**：A 列的是"签名形态"，与同一份 A 里的 `Issue(...)`（已去掉
// `func`）保持一致，形态依据是 ARCHITECTURE §4 的 A 示例。
func goSingleDecl(lines []string, i, indent int, kind string) (string, int, bool) {
	stops := ""
	if kind == "type" {
		stops = "{" // `type X struct {` → 声明头到 `{` 之前
	}
	text, next, ok := headDecl(lines, i, indent, stops)
	if !ok {
		return "", next, false
	}
	body := strings.TrimSpace(strings.TrimPrefix(text, kind))
	name := firstIdent(body)
	if name == "" || !isExportedGo(name) {
		return "", next, true
	}
	return body, next, true
}

// goGroupDecls 处理成组声明：块内**花括号深度为 0** 的每一行是一个成员。
//
// 深度是必需的，不是打磨：`type (\n\tServer struct {\n\t\tAddr string\n\t}\n)` 里
// 的 `Addr string` 也是一个"大写开头的标识符"，不判深度就会把它抄成
// `type Addr string`——一条凭空出现的假导出。
//
// 返回 ok=false 表示块没有闭合（`type (` 到文件尾就没了），交给调用方降级 C4。
func goGroupDecls(lines []string, start int) (items []string, next int, ok bool) {
	depth := 0
	for i := start + 1; i < len(lines); i++ {
		trim := strings.TrimSpace(lines[i])
		if depth == 0 && strings.HasPrefix(trim, ")") {
			return items, i + 1, true
		}
		if depth == 0 && trim != "" {
			if name := firstIdent(trim); isExportedGo(name) {
				text, memberNext, memberOK := headDecl(lines, i, indentWidth(lines[i]), "{")
				if !memberOK {
					ok = false
				}
				// 成员文本同样不带声明关键字（与 goSingleDecl 同口径）。
				if text != "" {
					items = append(items, text)
				}
				// 成员自己可能就带一个花括号块（type 组里的 struct），
				// 用它的结束行推进外层扫描，避免把块体当成员。
				for j := i; j < memberNext; j++ {
					depth += strings.Count(lines[j], "{") - strings.Count(lines[j], "}")
				}
				i = memberNext - 1
				continue
			}
		}
		depth += strings.Count(trim, "{") - strings.Count(trim, "}")
	}
	return items, len(lines), false
}

// goFuncDecl 解析一条 func 声明（含方法），产出 A 用的形态。
//
// 顺序：去 `func` → 有接收者就先取接收者类型 → 取方法名 → 剩下的是参数与返回值。
// 参数/返回值整段原样保留（默认值、泛型、可变参数都在里面）。
func goFuncDecl(lines []string, i, indent int) (string, int, bool) {
	text, next, ok := headDecl(lines, i, indent, "{")
	if !ok || text == "" {
		return "", next, ok
	}
	rest := strings.TrimSpace(strings.TrimPrefix(text, "func"))
	recv := ""
	if strings.HasPrefix(rest, "(") {
		end := matchParen(rest, 0)
		if end < 0 {
			return "", next, false // 接收者没闭合：判不准
		}
		recv = receiverType(rest[1:end])
		rest = strings.TrimSpace(rest[end+1:])
	}
	name := firstIdent(rest)
	if name == "" || !isExportedGo(name) {
		return "", next, true
	}
	sig := strings.TrimSpace(rest[len(name):])
	if recv != "" {
		name = recv + "." + name
	}
	return name + sig, next, true
}

// receiverType 从接收者文本里取类型名：`i *Issuer` → `Issuer`，`s Server[T]` → `Server`。
func receiverType(inner string) string {
	fields := strings.Fields(inner)
	if len(fields) == 0 {
		return ""
	}
	t := strings.TrimLeft(fields[len(fields)-1], "*")
	if j := strings.IndexByte(t, '['); j >= 0 {
		t = t[:j]
	}
	return t
}

// matchParen 返回 s[open] 处 `(` 对应的 `)` 下标；不配平返回 -1。
func matchParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// ---------------------------------------------------------------------------
// Python
// ---------------------------------------------------------------------------

var (
	// pythonDefRE 命中 `def name(` 与 `async def name(`（Language Reference）。
	pythonDefRE = regexp.MustCompile(`^(?:async\s+)?def\s+[A-Za-z_]\w*`)
	// pythonClassRE 命中 `class Name(` / `class Name:`。
	pythonClassRE = regexp.MustCompile(`^class\s+[A-Za-z_]\w*`)
	// pythonConstRE 命中顶格的常量赋值 `MAX_SIZE = 10`（PEP 8 的大写常量约定）。
	pythonConstRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]*(?:\s*:[^=]*)?\s*=`)
	// pythonNameRE 从声明头里取名字，供"前导下划线 = 非公开"判定用。
	pythonNameRE = regexp.MustCompile(`^(?:async\s+)?(?:def|class)\s+([A-Za-z_]\w*)`)
)

// pythonDecls 抽 Python 的公开声明。
//
// 判定规则：
//   - `def`/`class` 且名字不以 `_` 开头（PEP 8 的非公开约定）；
//   - 顶格（第 0 列）的大写常量赋值。
//
// 嵌套作用域不跟踪：类里的方法与模块级函数在行形态上无法靠正则区分，
// 而"多列一个方法"只会让 A 多一行、让真实变更落到 C2 而不是 C1（安全方向），
// 所以一律按公开处理。`_` 前缀是唯一被排除的。
func pythonDecls(lines []string) declResult {
	var r declResult
	for i := 0; i < len(lines); {
		line := lines[i]
		trim := strings.TrimSpace(line)
		indent := indentWidth(line)

		switch {
		case pythonDefRE.MatchString(trim), pythonClassRE.MatchString(trim):
			text, next, ok := headDecl(lines, i, indent, ":")
			if !ok {
				r.uncertain = true
			}
			if name := pythonNameRE.FindStringSubmatch(text); name != nil && !strings.HasPrefix(name[1], "_") {
				r.items = append(r.items, text)
			}
			i = next
		case indent == 0 && pythonConstRE.MatchString(trim):
			// 常量值保留在声明里：`MAX_SIZE = 10` 的 10 就是契约的一部分。
			text, next, ok := headDecl(lines, i, 0, "")
			if !ok {
				r.uncertain = true
			}
			if text != "" {
				r.items = append(r.items, text)
			}
			i = next
		default:
			i++
		}
	}
	return r
}

// ---------------------------------------------------------------------------
// TypeScript / JavaScript
// ---------------------------------------------------------------------------

// esExportKind 返回 `export` 声明里的关键字（class/function/…）；不是声明返回 ""。
//
// 只有**声明式**导出在这里：`export { a } from "x"` 与 `export * from "x"` 是
// 再导出，属于 Imports（R）的范畴，抄进 A 只会重复。
func esExportKind(trim string) string {
	if !strings.HasPrefix(trim, "export ") {
		return ""
	}
	toks := strings.Fields(trim)
	i := 1
	// `default` 是导出方式，`abstract`/`declare`/`async` 是修饰符——它们都不是"声明关键字"。
	for i < len(toks) && (toks[i] == "default" || toks[i] == "abstract" || toks[i] == "declare" || toks[i] == "async") {
		i++
	}
	if i >= len(toks) {
		return ""
	}
	switch toks[i] {
	case "class", "function", "interface", "enum", "type", "const", "let", "var":
		return toks[i]
	}
	return ""
}

// esDecls 抽 TS/JS 的导出声明。
//
// ponytail: 上限 = 只抽顶层 `export` 声明；升级时机 = 需要类方法级契约时，
// 上 tree-sitter 做作用域分析（正则区分不了方法声明与方法体里的调用语句）。
//
// 为什么类的方法不在 A 里：TS/JS 没有可见性关键字，方法的行形态与函数体里的
// 函数调用语句不可区分（`doIt();` 与 `doIt() {` 只差一个字符），硬抽会把
// 方法体当成声明列表。这条限制写在包注释里。
//
// CommonJS 的两条形态都处理：`exports.x = …` 与 `module.exports = …`。
// 后者是**多行对象字面量**（`module.exports = {`）时正则枚举不出导出名——
// 这是 §7.1 末"判不准就降级 C4"的第三个触发条件（写在包注释里）。
func esDecls(lines []string) declResult {
	var r declResult
	for i := 0; i < len(lines); {
		line := lines[i]
		trim := strings.TrimSpace(line)
		indent := indentWidth(line)

		switch kind := esExportKind(trim); {
		case kind != "":
			stops := ""
			switch kind {
			case "class", "function", "interface", "enum":
				stops = "{" // 类体/函数体不是声明
			}
			text, next, ok := headDecl(lines, i, indent, stops)
			if !ok {
				r.uncertain = true
			}
			if text != "" {
				r.items = append(r.items, strings.TrimSuffix(text, ";"))
			}
			i = next
		case strings.HasPrefix(trim, "module.exports"), strings.HasPrefix(trim, "exports."):
			i++
			if esMultilineObject(trim) {
				r.uncertain = true
				continue
			}
			text := trim
			if !strings.Contains(text, "{") || strings.Contains(text, "}") {
				// 单行对象字面量整体保留（把它拆成导出名要靠对象语法，正则拆不准）。
				text = strings.TrimSuffix(squash(text), ";")
			} else {
				text = strings.TrimSuffix(squash(cutAtDepth0(text, "{")), ";")
			}
			if text != "" {
				r.items = append(r.items, text)
			}
		default:
			i++
		}
	}
	return r
}

// esMultilineObject 报告 `module.exports = {` 这类"对象字面量跨行"的形态。
//
// 只看 `=` 右侧：`exports.foo = function() {` 的右侧是 `function() {`，
// 不是对象字面量——函数体跨行是正常的，不该判不准。
func esMultilineObject(trim string) bool {
	_, rest, _ := strings.Cut(trim, "=")
	rest = strings.TrimSpace(rest)
	return strings.HasPrefix(rest, "{") && !strings.Contains(rest, "}")
}
