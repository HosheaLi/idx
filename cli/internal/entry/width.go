// Package entry 是模型产物写进 INDEX.md 前的**机械闸门层**（ARCHITECTURE §6）：
// 显示宽度判据、两段式输出解析、G1/G2/G3 三条闸门，以及 G3 的三步升级流水线。
//
// 它是纯函数包：零 IO、零网络、零模型。唯一的外部能力是 Rewriter 接口——
// "带失败反馈重写一次"由调用方注入（modelfile.Generator），entry 只做判定。
// 于是三条闸门可以在**没有任何模型**的情况下被逐条单测（TESTING §2 的 S3）。
//
// 为什么闸门值钱：云端实测 G1 有 2/16 锚点不存在、G2 仅 9/16 特异、G3 顿号数
// 优 0.0 / 劣 2.8。闸门只能筛"存在且特异"，筛不了"语义上是否真的定位得住"——
// 后者是 §11 明确不做的部分，残留弱点写在 G2 的注释里。
package entry

import "strings"

// 全角与 CJK 的宽度判据是**规格给的一整句话**（§6："CJK 与全角标点算 2，其余算 1"），
// 不是逐码位表。下面按 Unicode 的**区块**划界，而不是抄一张几千行的宽度表：
// 零第三方依赖的约束下，一张完整 EAW 表（Go 标准库没有）会占掉几千行且要人工维护，
// 而闸门要的是"中英混排里的中文算 2"这一个判据。
//
// 划界依据（顺序即判定顺序，先命中先返回）：
//   - CJK 统一表意文字及扩展：U+3400–U+4DBF、U+4E00–U+9FFF、U+F900–U+FAFF、
//     U+20000–U+3FFFD
//   - CJK 标点与全角形式：U+3000–U+303F（、。「」等）、U+FF00–U+FF60 与
//     U+FFE0–U+FFE6（全角 ASCII 变体与全角货币）
//   - 韩文谚文 U+1100–U+115F、U+AC00–U+D7A3；日文假名 U+3040–U+30FF
//
// ⚠️ **U+FF61–U+FF9F 是半角片假名区，必须排除**：它夹在全角形式区块中间，
// 按"≥U+FF00 就算 2"整段实现会让 `ｱ` `｡` `､` 这些半角标点被算成 2，
// 而它们恰恰是"全角标点算 2"这句话的反例。width_test.go 里有一条专测。
//
// 已知限制见 Width 的文档注释（emoji / 组合字符）。
const (
	runeCJKIdeographExtA = 0x3400
	runeCJKIdeographEndA = 0x4DBF
	runeCJKIdeograph     = 0x4E00
	runeCJKIdeographEnd  = 0x9FFF
	runeCJKCompat        = 0xF900
	runeCJKCompatEnd     = 0xFAFF
	runeCJKPlane2        = 0x20000
	runeCJKPlane2End     = 0x3FFFD

	runeCJKSymbols    = 0x3000
	runeCJKSymbolsEnd = 0x303F
	runeFullwidth     = 0xFF00
	runeFullwidthEnd  = 0xFF60
	runeFullwidthCur  = 0xFFE0
	runeFullwidthCurE = 0xFFE6

	runeHangulJamo    = 0x1100
	runeHangulJamoEnd = 0x115F
	runeHangulSyl     = 0xAC00
	runeHangulSylEnd  = 0xD7A3
	runeKana          = 0x3040
	runeKanaEnd       = 0x30FF
)

// Width 返回按显示宽度算的长度：CJK 及全角标点算 2，其余算 1（§6）。
//
// 判据的用途是 §5.3 的长度预算与 M5 的 P9（硬上限 100，>100 才截断）：
// 若按字符数算，"40 字"会被理解成 40 个字符，而那正是 §10.2 判定为
// "可复现的 prompt 缺陷"的那处误读。
//
// **已知限制**（冻结文档 §3.1 明说"不做特殊处理"，此处记账）：
// emoji 算 1（终端里通常占 2）、组合字符不折叠（`e\u0301` 算 2 而非 1）。
//
// ponytail: 不做 EAW 表与 emoji 双宽，上限 = 手写区块判界；
// 升级时机 = 出现真实条目因 emoji/组合字符被判错长度（>100 误判成需要截断）的实测案例。
func Width(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

// runeWidth 是单个字符的宽度：2 = CJK / 全角，1 = 其余。
func runeWidth(r rune) int {
	if isWide(r) {
		return 2
	}
	return 1
}

// isWide 判定一个字符是否属于"CJK 与全角标点"。
func isWide(r rune) bool {
	switch {
	case r >= runeCJKIdeographExtA && r <= runeCJKIdeographEndA,
		r >= runeCJKIdeograph && r <= runeCJKIdeographEnd,
		r >= runeCJKCompat && r <= runeCJKCompatEnd,
		r >= runeCJKPlane2 && r <= runeCJKPlane2End:
		return true
	case r >= runeCJKSymbols && r <= runeCJKSymbolsEnd,
		r >= runeFullwidth && r <= runeFullwidthEnd,
		r >= runeFullwidthCur && r <= runeFullwidthCurE:
		return true
	case r >= runeHangulJamo && r <= runeHangulJamoEnd,
		r >= runeHangulSyl && r <= runeHangulSylEnd,
		r >= runeKana && r <= runeKanaEnd:
		return true
	}
	return false
}

// truncateWidth 把 s 截断到显示宽度不超过 limit，返回截断结果与是否发生了截断。
//
// 按 **rune** 走而不是按字节：截断结果必须是合法的 UTF-8 前缀，
// `s[:n]` 会把一个汉字劈成两半——那会写出一个既非原文、也无法解释的条目。
// 一个字符只要装不下就整体丢弃，不做"塞半个"。
func truncateWidth(s string, limit int) (string, bool) {
	if Width(s) <= limit {
		return s, false
	}
	// Width(s) > limit 时循环必然在某个字符上 break（每个 rune 宽度 ≥1，
	// 累计值最终一定超过 limit），所以循环后**只有"发生了截断"这一种可能**。
	// 把结果累积出来而不是 `s[:i]`：末尾就不需要一个永远不会走到的 return。
	w := 0
	var b strings.Builder
	for _, r := range s {
		if w+runeWidth(r) > limit {
			break
		}
		w += runeWidth(r)
		b.WriteRune(r)
	}
	return b.String(), true
}

// clauseCut 是截断时允许**落点**的子句边界（全角与半角都认）。
//
// 落在这里而不是任意字符上，是为了让截断结果读起来是"一句话说完了"而不是
// "说到一半断了"——M5 的 P9 的全部目的就在这一行。
//
// 刻意**不含** `)` `）` `.` `:`：前两个会切出不配对的括号，后两个会切进
// `internal.entry` / `a:b` 这类标识符的中间。
const clauseCut = "，,。；;、 "

// clauseTrim 是落点之前要剥掉的尾字符（不含空格：空白由 TrimSpace 收拾）。
const clauseTrim = "，,。；;、"

// truncateAtClause 把 s 截到显示宽度 ≤ limit，并尽量落在**最后一个子句边界**上。
//
// 三条规则（顺序即优先级）：
//  1. 先按宽度取合法前缀（truncateWidth，rune 安全）；
//  2. 前缀里最后一个边界若落在**半程之后**（≥ limit/2），截到它之前并剥掉
//     结尾的分隔符——切掉大半句只剩关键词，与"半句"是同一种损失；
//  3. 没有边界、或边界太靠前 → 退回按宽度截断（宁可断在字上，也不丢内容）。
//
// 返回的 bool 与 truncateWidth 同义：是否发生了截断（s 本身超限时恒为 true）。
func truncateAtClause(s string, limit int) (string, bool) {
	prefix, truncated := truncateWidth(s, limit)
	if !truncated {
		return s, false
	}
	cut := -1
	for i, r := range prefix {
		if strings.ContainsRune(clauseCut, r) {
			cut = i // 记住**最后**一个边界
		}
	}
	// 裁完仍须 ≥ limit/2：前导标点（`，，甲甲…`）或长串分隔符（`甲，，，…`）会让
	// TrimRight 把结果削得比半程还短，那种情况宁可断在字上也不交出一根关键词。
	if cut > 0 {
		if head := strings.TrimSpace(strings.TrimRight(prefix[:cut], clauseTrim)); Width(head) >= limit/2 {
			return head, true
		}
	}
	return prefix, true
}
