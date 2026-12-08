// Package invariant 逐条检查 ARCHITECTURE §8 的正确性不变量，供 `idx verify --deep` 使用（G10）。
//
// 它是**纯函数包**：零 IO、零模型、零网络。读文件、读状态文件都是 internal/cmd 的事——
// 只有这样，"哪些不变量能机械断言"才是可测的，而不是散在 IO 里。
//
// # 为什么只机械断言三条（G10 的核心裁决）
//
// §8 的表头写着"可机械断言，`idx verify --deep` 逐条检查"，但这句话对其中六条**不成立**：
// I4/I5/I5′/I7′/I8/I9 描述的是**运行之间**的性质，而证据不在这一份 INDEX.md 里。
// 它们必须固定报 Unverifiable（`RuntimeOnly`），**绝不能报 Pass**——
// 把"无法判定"伪装成"通过"正是 PRD §8 最后点名的失败模式。
//
// 能机械断言的三条**都是"拿一份已经写好的 INDEX.md 与它描述的那份内容比对"**：
//
//	I1  A == 从内容从零重算的契约（逐字）
//	I2  R 的内部双射（条目之间自洽）
//	I3  状态文件在不在（不在 → 无从判定，见下）
//
// 而 I3 自己也有一个"报 Unverifiable 才算诚实"的分支：retired.tsv / rejected.tsv
// 住在 `<git-dir>/idx/` 里，**不随克隆传播**（§2）。一份全新克隆上无从判定某个 S
// 有没有被静默丢弃 → 必须报 Unverifiable（§8 的 I3 行就是这么写的）。
package invariant

import (
	"fmt"
	"sort"
	"strings"

	"github.com/HosheaLi/idx/internal/extract"
	"github.com/HosheaLi/idx/internal/indexfile"
)

// Verdict 是一条不变量的结论。
//
// 零值是 Pass——这是按冻结签名给的常量顺序落地的（`Pass / Fail / Unverifiable`）。
// 本包的四个构造函数**每一条路径都显式给出 Verdict**，没有任何"忘了赋值"的分支；
// 这一点是有意的：让零值冒充 PASS 正是本包要防的失败模式，所以不留隐式路径。
type Verdict int

const (
	// Pass 表示"已判定且成立"。
	Pass Verdict = iota
	// Fail 表示"已判定且不成立"。
	Fail
	// Unverifiable 表示"本副本 / 本次运行无从判定"——**它不是通过**。
	Unverifiable
)

// String 返回打印形态（cmd 的逐行输出是 `<ID> PASS|FAIL|UNVERIFIABLE <说明>`）。
func (v Verdict) String() string {
	switch v {
	case Pass:
		return "PASS"
	case Fail:
		return "FAIL"
	case Unverifiable:
		return "UNVERIFIABLE"
	}
	// 未知取值绝不打印成 PASS：那会把"不认识"伪装成"没问题"。
	return "UNKNOWN"
}

// Finding 是一条不变量的结论。Detail 必须**具体**（哪个文件、哪条引用、差在哪），
// 不许写"检查失败"——逐行输出是给人看的，含糊的说明等于没有说明。
type Finding struct {
	ID      string // "I1" / "I2" / "I3" / "I4" / "I5" / "I5′" / "I7′" / "I8" / "I9"
	Verdict Verdict
	Detail  string
}

// CheckA 检查 I1：`A` 是文件内容的纯函数（§8）。
//
// 判据是**逐字比对**：把条目里记着的 A 与从 src 从零重算的 extract.Contract 比。
//
// 两种"没有可比的旧值"的情形分开处理，都不许报 PASS（除非真的两边都空）：
//
//	entryA == "" 且重算也为空 → Pass：那个文件确实没有导出声明，两边一致；
//	entryA == "" 但重算非空   → Unverifiable：条目没有 A 段（骨架条目 / D21 降级路径），
//	                            没有旧值可比——报 PASS 就是给一份从没生成过 A 的索引盖章。
//
// 注意 CheckA 看不到路径（签名里没有），所以 Detail 里不带文件名；
// 文件名由调用方（cmd）在聚合时补上（"第 3 条条目 xxx.go 的 A 与重算结果不同"）。
func CheckA(entryA string, src []byte, lang extract.Lang) Finding {
	const id = "I1"
	got := extract.Contract(src, lang)
	switch {
	case entryA == "" && got == "":
		return Finding{ID: id, Verdict: Pass,
			Detail: "该文件没有导出声明，条目 A 为空与重算结果一致"}
	case entryA == "":
		return Finding{ID: id, Verdict: Unverifiable, Detail: fmt.Sprintf(
			"条目没有 A 段（骨架条目 / D21 的降级路径），而内容重算出 %d 个字符的契约——没有可比的旧值",
			len([]rune(got)))}
	case entryA == got:
		return Finding{ID: id, Verdict: Pass, Detail: "A 与从内容重算的契约逐字相同"}
	default:
		return Finding{ID: id, Verdict: Fail, Detail: fmt.Sprintf(
			"A 与从内容重算的契约不同：条目 %q，重算 %q", quote(entryA), quote(got))}
	}
}

// CheckI2 检查 I2：`R` 的内部双射（§8）。
//
// 判据（**只对已生成条目的文件**）：X 的正向引用含 Y ⇒ Y 的反向引用里有 `[[X]]`；
// 反过来，X 的反向引用含 `[[Y]]` ⇒ Y 的正向引用里有 X。
//
// 两条**刻意不做**的断言（写下来免得后来者"补全"）：
//
//   - **不对索引完备性作断言**：对端不在条目集合里（MISSING / ORPHAN）时跳过。
//     那是 §9.2 的**正常状态**，由 `status` 报；把它算成 I2 违反会让 --deep
//     在健康仓库上乱报（§8 的 I2 行原文：不对索引完备性作断言）。
//   - **不要求 R 与源码导入集合一致**：那是生成层（extract + relationResolver）的事；
//     对不上只会让 R 少一条关系，不会让漂移漏报。
//
// 返回的清单**顺序稳定**（按路径排序后遍历）：map 遍历顺序是随机的，
// 而 cmd 要逐行断言输出。
func CheckI2(entries map[string]indexfile.Body) []Finding {
	type rel struct{ forward, reverse []string }

	findings := []Finding{}
	rels := make(map[string]rel, len(entries))
	paths := make([]string, 0, len(entries))
	for p, b := range entries {
		fwd, rev := parseRelations(b.R)
		rels[p] = rel{forward: fwd, reverse: rev}
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, x := range paths {
		// 正向 ⇒ 对端的反向表必须有我。
		for _, y := range rels[x].forward {
			other, ok := rels[y]
			if !ok {
				continue // 对端不在索引里：不完备，不是 I2 违反
			}
			if !containsPath(other.reverse, x) {
				findings = append(findings, Finding{ID: "I2", Verdict: Fail, Detail: fmt.Sprintf(
					"%s 的正向引用含 %s，但 %s 的反向引用里没有 [[%s]]", x, y, y, x)})
			}
		}
		// 反向 ⇒ 我声称被引用的那一方必须有对应的正向引用。
		for _, y := range rels[x].reverse {
			other, ok := rels[y]
			if !ok {
				continue
			}
			if !containsPath(other.forward, x) {
				findings = append(findings, Finding{ID: "I2", Verdict: Fail, Detail: fmt.Sprintf(
					"%s 的反向引用含 [[%s]]，但 %s 的正向引用里没有 %s", x, y, y, x)})
			}
		}
	}
	return findings
}

// CheckI3 检查 I3：无静默丢失（§8）。
//
// ⚠️ 状态文件（retired.tsv / rejected.tsv）**不随克隆传播**（§2）：它们住在
// `<git-dir>/idx/` 里，而克隆只带走被跟踪的文件。于是一份全新克隆上，
// "某个 S 消失了有没有记录"**根本无从判定**——`stateFilesPresent == false` 时
// 必须报 Unverifiable。**这是本包存在的理由（G10）**：把无法判定报成 Pass，
// 等于给一个可能已经丢过约束的索引盖章，正是 PRD §8 最后一句点名的失败模式。
//
// 两份状态文件都在时才有资格给结论：记录本身就是"未静默丢失"的落点
// （"有记录即算未静默丢失"）。
//
// **在本签名下 Fail 不可达**，这不是省略，而是签名的信息上界：入参只有
// "两份记录"与"文件在不在"，没有第三个可比对的事实源（比如上一次的条目快照）。
// 要机械判"某条 S 是被丢弃的还是静默消失的"，得把上一版条目一起传进来——
// 那属于扩签，见任务报告。
func CheckI3(retired []indexfile.Retired, rejected []indexfile.Rejected, stateFilesPresent bool) Finding {
	const id = "I3"
	if !stateFilesPresent {
		return Finding{ID: id, Verdict: Unverifiable, Detail: "状态文件（retired.tsv / rejected.tsv）不在本副本上" +
			"（§2：它们不随克隆传播），无从判定有没有 S 被静默丢失"}
	}
	return Finding{ID: id, Verdict: Pass, Detail: fmt.Sprintf(
		"状态文件在（退役 %d 条 / 丢弃 %d 条）：本副本上具备判定依据，S 的每次消失都有落点可查",
		len(retired), len(rejected))}
}

// RuntimeOnly 返回六条**运行间性质**的固定 Unverifiable 结论（I4/I5/I5′/I7′/I8/I9）。
//
// 它们进不了机械断言的名单，理由各异，但共同点是：**证据不在这一份 INDEX.md 里**。
// 固定返回而不是"尽力判一下"——尽力判的结果就是把无法判定说成通过（G10）。
// 每条 Detail 都写"为什么判不了 + 要怎样才能断言"，这样输出本身就能指导下一步。
func RuntimeOnly() []Finding {
	return []Finding{
		{ID: "I4", Verdict: Unverifiable, Detail: "最小性要比较**两次生成**的条目字节" +
			"（上一次 vs 这一次），而一份 INDEX.md 里只有一份条目；只有连续两次 sync 的产物对比才能断言"},
		{ID: "I5", Verdict: Unverifiable, Detail: "「标记是断言」断言的是**写入那一刻** src_id 指向的状态有没有移动，" +
			"那是过去某次运行的事件；结果文件里只留下结果，没有过程证据"},
		{ID: "I5′", Verdict: Unverifiable, Detail: "全有或全无是**写入路径**的性质" +
			"（tmp → fsync → rename）；读一份已经写好的 INDEX.md 看不出它当初是不是原子落盘的——" +
			"半截写入不会留下可读的痕迹，这正是这条不变量要达到的效果"},
		{ID: "I7′", Verdict: Unverifiable, Detail: "指纹可重算要在**另一个副本**上重算 src_id 才能断言；" +
			"本副本上算得出来不等于另一台机器/另一次克隆也算得出来（§3.6 的 tree oid 就是在 --local 克隆下" +
			"看着「可以」）。本副本能不能读到那个对象是前置门的判据（UNVERIFIABLE src_id），不是 I7′"},
		{ID: "I8", Verdict: Unverifiable, Detail: "「门禁无死锁」断言的是**存在**一个仓库状态使覆盖谓词为空，" +
			"即可达性断言，需要在状态空间里构造；一次运行读不出这种存在性"},
		{ID: "I9", Verdict: Unverifiable, Detail: "只读要观测**运行前后**两侧的字节" +
			"（VCS 元数据 + 覆盖集合内的文件），INDEX.md 里没有这个证据；" +
			"命令自身承诺只读（并有用例守着），但那是工程约束，不是从索引里读得出的结论"},
	}
}

// rel 的展开在 CheckI2 内部；下面是两个纯工具函数。

// parseRelations 把 R 字段的文本拆回（正向, 反向）。
//
// 与 internal/cmd 的 parseRelations 是**同一套规则的第二份实现**：那份是
// package cmd 的未导出函数，而本包不能反向 import cmd（循环）。规则本身很短
// （`,` 分隔、`[[x]]` 是反向、其余是正向），且容错要求一致：
// INDEX.md 是人也能编辑的文件，空段与多余空格必须跳过。
func parseRelations(r string) (forward, reverse []string) {
	for _, part := range strings.Split(r, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "[[") && strings.HasSuffix(part, "]]") {
			if inner := strings.TrimSpace(part[2 : len(part)-2]); inner != "" {
				reverse = append(reverse, inner)
			}
			continue
		}
		forward = append(forward, part)
	}
	return forward, reverse
}

// containsPath 判断路径清单里有没有 p（清单很短，线性扫足够）。
func containsPath(paths []string, p string) bool {
	for _, x := range paths {
		if x == p {
			return true
		}
	}
	return false
}

// quote 把值压成一行、截到 60 个 rune，供 Detail 使用。
// 按 rune 截：切碎 UTF-8 会打印出乱码，读不出差异在哪。
func quote(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	const max = 60
	r := []rune(s)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}
