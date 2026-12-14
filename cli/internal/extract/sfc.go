package extract

import (
	"regexp"
	"strings"
)

// 本文件是 SFC（单文件组件：`.vue` / `.svelte`）的**代码范围裁剪**。
//
// SFC 把模板、样式与脚本放在同一个文件里，而 A/R 只应该从脚本块里抽：
// 模板里的 `{{ expr }}`、`v-for`、Svelte 的 `{#each}` 都不是导出声明，按正则扫
// 会把它们当成代码——一个 `import` 出现在模板文本里就会变成假依赖。
//
// 裁剪口径只有一条：**只保留 `<script>` 的内容**，其余文本替换成等量换行。
// 保留换行的理由与 lex.go 剥块注释时相同：行结构塌掉会让"第几行"在续行声明与
// 多行 import 上失去意义。
//
// 已知不处理的（如实记账，与 lex.go 同一风格）：
//   - HTML 注释里的 `<script>` 会被当成真的脚本块（合法 SFC 里不会出现）；
//   - 属性值里带 `>` 的 `<script>` 开标签（`<script type="x>y">`）会被截断；
//   - `<script src="…">` 没有内联内容，自然抽不到任何声明（本来就是外部文件）。
var sfcScriptRE = regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script\s*>`)

// sfcScript 返回 SFC 里所有脚本块内容拼成的文本；块外的文本只剩换行。
//
// 纯函数：同一输入任意次调用字节相同，且输出行数与输入严格相等。
func sfcScript(src []byte) []byte {
	matches := sfcScriptRE.FindAllSubmatchIndex(src, -1)
	if len(matches) == 0 {
		// 没有脚本块的 SFC（纯模板组件）：返回全换行文本——Exported/Imports 得空集，
		// 而不是让模板内容被当成代码。行数照旧保留。
		return blankKeepLines(src)
	}
	var b strings.Builder
	b.Grow(len(src))
	cursor := 0
	for _, m := range matches {
		// m[2], m[3] 是第一个捕获组（脚本内容）的区间。
		if m[2] < 0 {
			continue
		}
		writeNewlines(&b, src[cursor:m[2]])
		b.Write(src[m[2]:m[3]])
		cursor = m[3]
	}
	writeNewlines(&b, src[cursor:])
	return []byte(b.String())
}

// blankKeepLines 把每个换行原样保留，其余字节全部丢弃。
func blankKeepLines(src []byte) []byte {
	var b strings.Builder
	b.Grow(len(src))
	writeNewlines(&b, src)
	return []byte(b.String())
}

// writeNewlines 只写 seg 里的换行，其余字节丢掉。
func writeNewlines(b *strings.Builder, seg []byte) {
	for _, c := range seg {
		if c == '\n' {
			b.WriteByte('\n')
		}
	}
}
