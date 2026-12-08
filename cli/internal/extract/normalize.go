package extract

import "strings"

// trimCutset 是归一化时认的空白集合。
//
// 刻意只用 ASCII 空白，不用 unicode.IsSpace：`\u00a0` 这类"看起来像空格"的字符
// 在字符串字面量里是**内容**，把它当空白裁掉会让两份不同的数据归一化成同一串。
// 口径与 internal/indexfile 的 asciiSpace 一致。
const trimCutset = " \t\r\v\f"

// Normalize 去掉注释与空白后归一化（C0 的判据："去注释归一化后相同"，§7.1）。
//
// 已知语言的规则（逐条都有测试）：
//
//	1 剥离注释（字符串感知，见 lex.go）；
//	2 按行切分，去掉每行的**行首与行尾**空白；
//	3 丢掉空行；
//	4 用 "\n" 重新拼接（无尾随换行）。
//
// 于是"只改注释 / 只改缩进 / 只加空行 / 只改行尾空白"都归一化到同一串 → C0。
//
// **行内空白不折叠**：把 `a + b` 与 `a+b` 归一化成同一串需要折叠空白，而折叠会
// 连字符串字面量里的空格一起动（`"a  b"` 与 `"a b"` 是两份不同的数据），
// 那会造出假 C0——错误的相等比错误的不等危险得多（前者静默保留旧条目）。
// 代价：行内空格的增删不算 C0，落到 C1（`F` 重写，本来就安全）。
//
// LangOther（无声明文件类型）不猜语法：按 §3.2 返回**原文去行尾空白**——
// 保留空行、保留行首缩进，只裁掉行尾空白（CRLF 的 `\r` 也在这一步被吃掉）。
//
// 纯函数：同一输入任意次调用字节相同。
func Normalize(src []byte, lang Lang) string {
	text := codeOnly(src, lang)

	if lang == LangOther {
		var b strings.Builder
		b.Grow(len(text))
		for i, line := range strings.Split(text, "\n") {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(strings.TrimRight(line, trimCutset))
		}
		return b.String()
	}

	lines := make([]string, 0, 16)
	for _, line := range strings.Split(text, "\n") {
		line = strings.Trim(line, trimCutset)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}
