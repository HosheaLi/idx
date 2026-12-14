package extract

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 本文件是 A（契约）的抽取层：Exported / Contract 与它们的共享机器。
//
// A 的形态是**声明头**，不是实现：函数/方法止于函数体，类型止于类体，变量/常量
// 保留整行（常量值本身就是契约的一部分）。于是 `A` 的可读性稳定，且
// "改函数体" 与 "改签名" 在字符串层面天然可区分——这正是 C1/C2 判定要的东西。
//
// ponytail: 上限 = 类型体（Go 结构体字段、Java 字段）不进 A；升级时机 =
// agent 因为读到不含字段的 A 而判断错，那时把类型体纳入声明文本。
//
// 已知偏差（都记在包注释里，不在此重复）：类体成员是否单列取决于语言有没有
// 显式可见性关键字（Java/C#/Swift 有，TS/JS 没有）；Go 的结构体字段与 Java 的
// 字段不在 A 里——A 是"声明了哪些符号"的摘要，不是完整的类型定义。

// maxJoinLines 是一次声明头最多往后接几行。
//
// 正常的多行签名（参数每行一个、`throws` 换行）是 2–5 行；给到 20 行还接不齐，
// 说明这不是正则能理解的声明形态（宏、拼接、生成代码），判不准 → 由调用方降级 C4。
const maxJoinLines = 20

// declResult 是一次声明抽取的结果。
//
// items 按**出现顺序**（Contract 要的就是顺序）；uncertain 表示"这段内容里存在
// 本包读不准的声明形态"——它只影响 Classify（→ C4），不影响 Exported/Contract
// 的返回值（部分结果照给，见包注释）。
type declResult struct {
	items     []string
	uncertain bool
}

// Exported 返回导出/公开声明的规范化集合（排序、去重、稳定）：
// 它是 C1/C2 判定的依据，也是 A 的"集合形态"。
//
// 空集合返回 nil；比较两个集合用 slices.Equal。
// 纯函数：不含任何 map 迭代或时间来源，同一输入任意次调用字节相同。
func Exported(src []byte, lang Lang) []string {
	return sortedSet(extractDecls(src, lang).items)
}

// maxContractRunes 是 A 字段的**预算**（M5 的 P4，2026-10-15）。
//
// 真机实测（RepoA，392 文件）：A 占索引体积 **84%**（89,252 字符），单条最长 ≈1,900 字符
// —— 一份 Swift 快照测试库的全部公开符号、每个静态属性、每个 `init` 的默认参数都列上了。
// 而 PRD R2 的体积模型只算了 F+S，于是"500 文件 ≈ 28K token"低估了 6.4×
// （实测全量 58.7K token）。压 A 不损失任何模型产出，是最划算的那一刀。
//
// **单位是 rune 而不是显示宽度**：A 是代码符号（ASCII 为主），而显示宽度判据
// （entry.Width）住在 entry 包——为它建一条 extract → entry 的依赖不划算。
// 预算放在 Contract **内部**（而不是让调用方各自截断）是刻意的：写索引的 cmd
// 与校验 I1 的 invariant 都调这个函数，截断规则只要有一处不同，I1 就会对每一条
// 超长 A 报 FAIL——同源是这里唯一安全的做法。
const maxContractRunes = 600

// Contract 返回 A 字段的文本（"契约：对外暴露什么"，§4.2）。
// 纯函数：同一份内容连算多次字节相同；按声明出现顺序、`; ` 分隔；无导出 → 空串。
//
// 不做跨语言统一美化：ARCHITECTURE §4 只给了 Go 的 A 形态样本，其余语言按
// "声明原文 + 空白归一"处理——统一成一种形态同样没有规格依据，却会丢掉语言自身的
// 可见性信息（`public`/`pub`/`export`）。
//
// 超过 maxContractRunes 时**按声明边界截断**并标注剩余条数：
//
//	A: func A(); func B(); …（另有 37 个声明，见源文件）
//
// 只截在 `; ` 上，绝不切开一条声明；也**不猜"声明名"**——跨语言猜名字必然出错
// （`func (r *Repo) Files(...)` 的第一个 `(` 是接收者），而错误的名字比"另有 N 个"
// 更坏：读者会以为那就是全部。
func Contract(src []byte, lang Lang) string {
	return trimContract(extractDecls(src, lang).items)
}

// trimContract 是 Contract 的预算实现（拆出来便于单独测边界）。
func trimContract(items []string) string {
	join := func(n int) string { return strings.Join(items[:n], "; ") }
	full := join(len(items))
	if utf8.RuneCountInString(full) <= maxContractRunes {
		return full
	}

	// 先贪心装到预算满（不切声明）。
	used, kept := 0, 0
	for i, it := range items {
		sep := ""
		if i > 0 {
			sep = "; "
		}
		w := utf8.RuneCountInString(sep + it)
		if used+w > maxContractRunes {
			break
		}
		used += w
		kept++
	}
	// 标注也要占位置：装不下就从尾部逐条让位（每次让位都严格减小 used，必然终止）。
	for kept > 0 {
		if m := droppedMarker(len(items) - kept); used+utf8.RuneCountInString(m) <= maxContractRunes {
			return join(kept) + m
		}
		kept--
		if kept > 0 {
			used = utf8.RuneCountInString(join(kept))
		}
	}
	return droppedMarker(len(items))
}

// droppedMarker 说明"还有多少条没放进索引"。
//
// 它必须含"见源文件"：A 是**定位辅助**，不是契约的全部——读者要的是"知道还有东西
// 没看到，以及去哪儿看"，而不是被一份截断的清单误导成"就这些"。
func droppedMarker(n int) string {
	return fmt.Sprintf("…（另有 %d 个声明，见源文件）", n)
}

// extractDecls 按语言分派声明抽取。
//
// 三条**判不准**的触发条件在这里与各语言分支里：
//  1. 输入不是合法 UTF-8（正则按字节跑，声明边界无法保证）；
//  2. 声明跨界且续行超过 maxJoinLines；
//  3. JavaScript 的 `module.exports = {` 多行对象字面量。
func extractDecls(src []byte, lang Lang) declResult {
	if lang == LangOther {
		return declResult{}
	}
	// 非法 UTF-8 不 panic（任务判据），但也不硬撑着判：声明边界不可信 → 交给
	// Classify 降级 C4。正常仓库里 UTF-8 之外的文件本来就进不了白名单。
	if !utf8.Valid(src) {
		return declResult{uncertain: true}
	}

	lines := strings.Split(codeScoped(src, lang), "\n")
	switch lang {
	case LangGo:
		return goDecls(lines)
	case LangPython:
		return pythonDecls(lines)
	case LangTS, LangJS, LangVue, LangSvelte:
		return esDecls(lines)
	case LangJava:
		return modifierDecls(lines, isJavaDecl)
	case LangCSharp:
		return modifierDecls(lines, isCSharpDecl)
	case LangKotlin:
		return regexDecls(lines, kotlinDeclRE, kotlinSkip, "{=")
	case LangSwift:
		return regexDecls(lines, swiftDeclRE, swiftSkip, "{")
	case LangRust:
		return regexDecls(lines, rustDeclRE, nil, "{")
	case LangRuby:
		return regexDecls(lines, rubyDeclRE, nil, ";")
	case LangC, LangCPP:
		return cDecls(lines)
	default:
		return declResult{}
	}
}

// headDecl 从 lines[start] 的 col 列起读一条**声明头**。
//
// 终止条件是 stops 里的任一字符在**括号深度 0** 处出现（所以 `fun f(x: Int = 1): Int`
// 里的 `=` 不会提前截断，而表达式体的 `=` 会）。括号不平衡就接上后续行，
// 直到平衡（正常的多行签名）或超过 maxJoinLines（判不准 → ok=false）。
//
// 返回值 next 是"下一条待扫的行号"，调用方据此跳过已被吃掉的行，避免把续行
// （如多行参数表）当成独立声明重复计数。
func headDecl(lines []string, start, col int, stops string) (text string, next int, ok bool) {
	var parts []string
	next = start + 1 // 至少前进一行：调用方靠 next 推进扫描，next == start 会死循环
	for i := start; i < len(lines) && i < start+maxJoinLines; i++ {
		seg := lines[i]
		if i == start {
			if col >= len(seg) {
				return "", start + 1, true
			}
			seg = seg[col:]
		}
		if seg = strings.TrimSpace(cutAtDepth0(seg, stops)); seg != "" {
			parts = append(parts, seg)
		}
		next = i + 1
		if balanced(strings.Join(parts, " ")) {
			break
		}
	}
	joined := strings.Join(parts, " ")
	return squash(joined), next, balanced(joined)
}

// cutAtDepth0 在 s 里找到 stops 中任一字符**位于括号深度 0** 的第一次出现，截到它之前。
//
// 深度按 ()[]{} 计。它同时解决两类误截：C++/Kotlin 的参数默认值里有 `=`，
// Python 的字典默认值里有 `:` 与 `{}`——那些都在深度 >0 处。
func cutAtDepth0(s, stops string) string {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '(', '[', '{':
			if depth == 0 && strings.IndexByte(stops, c) >= 0 {
				return s[:i]
			}
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && strings.IndexByte(stops, c) >= 0 {
				return s[:i]
			}
		}
	}
	return s
}

// balanced 报告括号是否配平（`)"` 这类多余右括号也算不配平）。
func balanced(s string) bool {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

// squash 把空白压成单空格并去掉首尾空白。
//
// 代价必须说清楚：字符串字面量**内部**的连续空白也会被压掉（`"a  b"` → `"a b"`）。
// 它只影响 A 的显示文本；参与判定的两侧做的是同一变换，不会造成假相等
// （真值不同、压空白后仍不同的情形远多于相反的情形）。
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// indentWidth 返回行首空白宽度（Tab 记 1 列）。
//
// 缩进不参与任何"导出"判定（见包注释：不做树解析，就没有作用域），
// 它只用来把声明头从行首缩进之后开始读。
func indentWidth(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// firstIdent 返回文本开头的标识符（无则空串）。首字符必须是字母或下划线。
func firstIdent(s string) string {
	if s == "" || !(s[0] == '_' || isLetter(s[0])) {
		return ""
	}
	end := 0
	for end < len(s) && isIdentByte(s[end]) {
		end++
	}
	return s[:end]
}

func isLetter(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }

// isIdentByte 报告字节是否可作标识符的一部分（ASCII 范围；Unicode 标识符首字符
// 的判定走 isExportedGo 的 rune 路径）。
func isIdentByte(b byte) bool {
	return b == '_' || isLetter(b) || isDigit(b)
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// isExportedGo 报告 Go 标识符是否导出（Go 规范：首字符是 Unicode 大写字母）。
func isExportedGo(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

// regexDecls 是"按行正则识别声明 + headDecl 取声明头"的通用实现。
//
// re 决定这一行是不是声明；skip 为真时跳过该行（如 Kotlin/Swift 的 private）。
// 声明文本由 headDecl 从**行首**整段取，不做拼接，避免把语言自身的修饰符
// （`public`/`open`/`export`）丢掉。
func regexDecls(lines []string, re *regexp.Regexp, skip func(line string) bool, stops string) declResult {
	var r declResult
	for i := 0; i < len(lines); {
		line := lines[i]
		trim := strings.TrimSpace(line)
		if re.MatchString(trim) && !(skip != nil && skip(trim)) {
			text, next, ok := headDecl(lines, i, indentWidth(line), stops)
			if !ok {
				r.uncertain = true
			}
			if text != "" {
				r.items = append(r.items, strings.TrimSuffix(text, ";"))
			}
			i = next
			continue
		}
		i++
	}
	return r
}
