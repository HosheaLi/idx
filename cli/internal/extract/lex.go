package extract

import (
	"bytes"
	"strings"
)

// 本文件是"把源码变成可正则扫的文本"的唯一入口：一个**极简的、字符串感知的**
// 注释剥离器。它不是词法分析器，只做一件事——保证 `//`、`#` 这些注释标记
// 出现在字符串字面量里时**不被当成注释**。
//
// 为什么非要有这一层（而不是直接 `regexp` 扫原文）：Go 的反引号原始字符串里
// 逐行放着 SQL；那里面的一行 `-- x` 或 `// x` 会被行注释规则吃掉后半段，
// 如果变更正好落在被吃掉的部分，两个不同的文件会归一化成同一串 → 假 C0 →
// 真实变更被静默保留旧条目。**字符串感知是这个包最便宜的一道防线。**
//
// 已知不处理的（如实记账，见包注释）：
//   - C++ `R"(...)"`、Rust `r#"..."#`、C# `@"..."` 原始字符串；
//   - Ruby 的 `=begin/=end` 块注释与 heredoc；
//   - Rust 的嵌套块注释 `/* /* */ */`（本实现遇到第一个 `*/` 就收）；
//   - JS 的正则字面量 `/…/`（其中出现 `//` 会被误判为注释）。

// blockToken 是一对块定界符（内容整体剥离，但换行保留）。
type blockToken struct{ open, close string }

// quoteToken 是一种字符串定界符。
type quoteToken struct {
	open string
	// raw 为真表示串内没有反斜杠转义（Go 的反引号原始字符串）。
	raw bool
	// multiLine 为真表示可以跨行；为假时遇到行尾即视为"这个引号没配成对"。
	multiLine bool
}

// lexSpec 是一门语言的注释与字符串构词表。
type lexSpec struct {
	lines  []string     // 行注释标记
	blocks []blockToken // 块注释（Python 的三引号也走这里，理由见 lexByLang）
	quotes []quoteToken // 字符串定界符
}

// cLikeQuotes 是 C 家族共用的字符串定界符（`"` 与 `'`）。
var cLikeQuotes = []quoteToken{{open: `"`}, {open: `'`}}

// lexByLang 是语言 → 构词表。**只读**，不迭代。
//
// 几处刻意的取舍：
//   - Rust 不含 `'`：`'a` 是生命周期参数，把它当引号会吞掉后半行，
//     而 Rust 的字符字面量里不可能出现 `//` 或 `/*`；
//   - Java / Kotlin / Swift 的 `"""` **不特判**：按 `"` 两两配对扫描时，
//     文本块的内容恰好落在某一对引号之间而被原样保留（数据就是数据）；
//   - 只有 Python 的三引号当"块注释"剥离：那里它绝大多数时候是 docstring，
//     而 §3.2 明确要求 docstring 变化判 C0。代价是当数据用的三引号字符串
//     内容变化会被判成 C0——记在包注释的已知误判里。
var lexByLang = map[Lang]lexSpec{
	LangGo: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: []quoteToken{{open: `"`}, {open: `'`}, {open: "`", raw: true, multiLine: true}},
	},
	LangSwift: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: cLikeQuotes,
	},
	LangPython: {
		lines:  []string{"#"},
		blocks: []blockToken{{`"""`, `"""`}, {`'''`, `'''`}},
		quotes: cLikeQuotes,
	},
	LangTS: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: []quoteToken{{open: "`", multiLine: true}, {open: `"`}, {open: `'`}},
	},
	LangJS: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: []quoteToken{{open: "`", multiLine: true}, {open: `"`}, {open: `'`}},
	},
	LangJava: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: cLikeQuotes,
	},
	LangKotlin: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: cLikeQuotes,
	},
	LangRust: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: []quoteToken{{open: `"`}},
	},
	LangRuby: {
		lines:  []string{"#"},
		quotes: cLikeQuotes,
	},
	LangC: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: cLikeQuotes,
	},
	LangCPP: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: cLikeQuotes,
	},
	LangCSharp: {
		lines:  []string{"//"},
		blocks: []blockToken{{"/*", "*/"}},
		quotes: cLikeQuotes,
	},
}

// codeOnly 返回"注释已剥离、**字符串原样保留**、行结构不变"的文本。
//
// 它是 Normalize 的前处理：字符串是数据，数据变了就不能算 C0。
func codeOnly(src []byte, lang Lang) string {
	if isSFC(lang) {
		// C0 判据要看见**整份** SFC 的变化：模板改了、样式改了，F 都该重写。
		// 这里刻意不裁到脚本块——裁掉模板会让"只改模板"判成 C0（静默保留旧 F）。
		// 代价是脚本里的注释变化也算 C1（多花一次 F 重写），方向选保守的一侧。
		return string(src)
	}
	return scanCode(src, lang, false)
}

// codeScoped 与 codeOnly 同源，但**跨行字符串的串内内容被置空**（只保留换行）。
//
// 它是 Exported / Contract / Imports 的前处理。理由：本包的声明与导入识别都是
// **按行**扫的，而 Go 的反引号原始字符串、TS 的模板字符串允许逐行的代码文本——
// 一个代码生成器把 `func Fake() {}` 放进原始字符串里，按行扫就会把它当成一条
// 真的导出声明。置空串内内容既挡住了这类假声明，又保留了行号与串外的代码。
//
// 两个函数都不该看见注释；LangOther 没有构词表，返回原文（未知语言不做任何猜测）。
func codeScoped(src []byte, lang Lang) string {
	if isSFC(lang) {
		// 只保留 <script> 内容再交给 TS/JS 的构词表：模板与样式里的
		// `import`、`function` 字样不是代码，不能变成声明或依赖。
		return scanCode(sfcScript(src), LangTS, true)
	}
	return scanCode(src, lang, true)
}

// isSFC 报告 lang 是否是单文件组件（`.vue` / `.svelte`）。
func isSFC(lang Lang) bool { return lang == LangVue || lang == LangSvelte }

// scanCode 是上面两个入口的实现。maskMultiLineStrings 为真时，跨行字符串的内部
// 内容被置空（换行保留），定界符与串外文本照旧。
func scanCode(src []byte, lang Lang, maskMultiLineStrings bool) string {
	spec, ok := lexByLang[lang]
	if !ok {
		return string(src)
	}

	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); {
		if end, ok := skipBlock(src, i, spec.blocks); ok {
			// 块注释整体删除，但**换行保留**：行结构塌掉会让"第几行"这件事
			// 在声明续行与多行 import 上失去意义。
			for _, c := range src[i:end] {
				if c == '\n' {
					b.WriteByte('\n')
				}
			}
			i = end
			continue
		}
		if tok := matchLongest(src, i, spec.lines); tok != "" {
			j := i + len(tok)
			for j < len(src) && src[j] != '\n' {
				j++
			}
			i = j // 不吞换行：主循环照样把它写出去
			continue
		}
		if q, end, ok := matchString(src, i, spec.quotes); ok {
			switch {
			case !maskMultiLineStrings || bytes.IndexByte(src[i:end], '\n') < 0:
				b.Write(src[i:end])
			default:
				writeMaskedString(&b, src[i+len(q.open):end-len(q.open)])
			}
			i = end
			continue
		}
		b.WriteByte(src[i])
		i++
	}
	return b.String()
}

// writeMaskedString 只保留跨行字符串内部的换行，其余字节（含定界符）丢掉。
func writeMaskedString(b *strings.Builder, inner []byte) {
	for _, c := range inner {
		if c == '\n' {
			b.WriteByte('\n')
		}
	}
}

// skipBlock 报告位置 i 是否是一个块注释的开头；是则返回结束定界符之后的下标
// （未闭合 → 文本末尾，与 C 家族"未闭合注释到文件尾"的行为一致）。
func skipBlock(src []byte, i int, blocks []blockToken) (int, bool) {
	for _, bt := range blocks {
		if !hasPrefixAt(src, i, bt.open) {
			continue
		}
		start := i + len(bt.open)
		if j := bytes.Index(src[start:], []byte(bt.close)); j >= 0 {
			return start + j + len(bt.close), true
		}
		return len(src), true
	}
	return 0, false
}

// matchString 报告位置 i 是否是一个字符串字面量的开头；是则返回命中的定界符与
// 收尾定界符之后的下标（未闭合的多行定界符 → 文件尾）。
//
// 单行引号在行尾仍未闭合时返回 ok=false（"这个引号不是字符串"）：一个落单的 `'`
// 若是被当作字符串起点，会一路吞到下一个 `'`，那是比"少剥一处注释"严重得多的
// 误判方向。
func matchString(src []byte, i int, quotes []quoteToken) (quoteToken, int, bool) {
	for _, q := range quotes {
		if !hasPrefixAt(src, i, q.open) {
			continue
		}
		j := i + len(q.open)
		for j < len(src) {
			if !q.raw && src[j] == '\\' && j+1 < len(src) {
				// 行尾的反斜杠不能吃掉换行：单行引号跨过行尾就等于把后面几行
				// 全当成字符串内容，那是"吞掉文件"级的误判。
				if !q.multiLine && src[j+1] == '\n' {
					break
				}
				j += 2
				continue
			}
			if hasPrefixAt(src, j, q.open) {
				return q, j + len(q.open), true
			}
			if src[j] == '\n' && !q.multiLine {
				break
			}
			j++
		}
		if q.multiLine {
			return q, len(src), true // 未闭合的多行串：吃到文件尾
		}
		return q, 0, false
	}
	return quoteToken{}, 0, false
}

// matchLongest 返回位置 i 命中的最长标记（没有命中返回 ""）。
// 取最长是因为 `//` 与 `/`、`'` 与 `”'` 这类前缀关系只能靠长度消歧。
func matchLongest(src []byte, i int, toks []string) string {
	best := ""
	for _, tok := range toks {
		if len(tok) > len(best) && hasPrefixAt(src, i, tok) {
			best = tok
		}
	}
	return best
}

// hasPrefixAt 报告 src 在下标 i 处是否以 tok 开头（不分配、按字节比）。
func hasPrefixAt(src []byte, i int, tok string) bool {
	if i < 0 || i+len(tok) > len(src) {
		return false
	}
	for k := 0; k < len(tok); k++ {
		if src[i+k] != tok[k] {
			return false
		}
	}
	return true
}
