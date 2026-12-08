package extract

import (
	"fmt"
	"slices"
)

// Class 是 §7.1 的变更五分类（D25 的落地顺序）。
//
// C0 不在这个类型里：它是"去注释归一化后相同"，由调用方拿 Normalize 判
// （§3.2 的 Classify 签名里没有 C0 的位置，而且 C0 的判据是"两份文本相等"，
// 不是"这次变更属于哪一类"）。
type Class int

const (
	C1 Class = iota // 只改实现体
	C2              // 接口变了
	C3              // 只改导入：C1 且导入集合也变了
	C4              // 增 / 删 / 改名
)

// String 返回 "C1" "C2" "C3" "C4"。
//
// 越界值印成 `Class(<n>)` 而不是硬凑一个分类号：分类号会被写进日志与报告，
// 一个"看起来合法"的错号比一个明显的越界值危险得多。
func (c Class) String() string {
	switch c {
	case C1:
		return "C1"
	case C2:
		return "C2"
	case C3:
		return "C3"
	case C4:
		return "C4"
	default:
		return fmt.Sprintf("Class(%d)", int(c))
	}
}

// Classify 判定一次内容变化属于哪一类。status 是状态位（'A' 'D' 'R' 之一表示
// 增量/删除/改名，其余按 'M' 处理）。oldSrc 为空表示新增。
//
// 顺序（D25）：C4 > C0 > C1(含 C3) > C2。
// C0 不在这里返回——它由调用方用 Normalize 的相等性判定（见下）。
//
//	1 状态位 A/D/R 或 oldSrc 为空 → C4（内容是什么都不看）；
//	2 任一侧的声明抽取判不准 → C4（§7.1 末的保守降级，触发条件见包注释）；
//	3 导出集合不同 → C2；
//	4 导出集合相同、导入集合不同 → C3（D25：C3 是 C1 的子情形）；
//	5 其余 → C1。
//
// 第 2 步是**在比较之前**做的：只要有一侧读不准，后面所有"集合相等"的结论都不可信。
// 注意它不覆盖 Imports —— 导入漏抽会让一次 C3 退化成 C1（`R` 被保留而不是重算），
// 这是本包已知的偏差，记在报告里。
//
// newSrc 为空而状态位又不是 'D' 时按普通变更走（导出集合不同 → C2）：状态位是
// 调用方的输入，本包不为它兜底，否则"状态位与内容不一致"会被悄悄抹平。
func Classify(oldSrc, newSrc []byte, lang Lang, status byte) Class {
	switch status {
	case 'A', 'D', 'R':
		return C4
	}
	if len(oldSrc) == 0 {
		return C4
	}

	oldDecls := extractDecls(oldSrc, lang)
	newDecls := extractDecls(newSrc, lang)
	if oldDecls.uncertain || newDecls.uncertain {
		return C4
	}

	if !slices.Equal(sortedSet(oldDecls.items), sortedSet(newDecls.items)) {
		return C2
	}
	if !slices.Equal(Imports(oldSrc, lang), Imports(newSrc, lang)) {
		return C3
	}
	return C1
}
