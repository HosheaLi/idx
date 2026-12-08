package entry

import (
	"errors"
	"strings"
)

// Draft 是模型一次输出的解析结果（§5.3 的两段式）。
type Draft struct {
	F string   // 职责文本，不含 "F:" 前缀
	S []string // 约束原文，不含 "S:" 前缀；含锚点部分（如 "会话 TTL 必须 ≤ exp @issueTTL"）
}

// errNoF 是"F 段缺失或为空"（冻结文档 §3.1：整文件失败的那一类）。
//
// 用哨兵值而不是裸 errors.New：调用方（cmd 层）要按 D28 把"F 类失败"与
// "S 类丢弃"分流——一类阻塞写标记、一类不阻塞，靠字符串匹配分流太脆。
var errNoF = errors.New("模型输出里没有可用的 F 段（F: 行缺失或为空）")

// Parse 解析 §5.3 的输出。F 缺失或为空 → error（整文件失败的那一类）。
// `S: NONE`（大小写不敏感）→ 空 S 列表。忽略行内前缀、代码块围栏与解释性文字。
//
// 认行首（可带 `-`/`*`/空格前缀）的 `F:` / `S:`——模型常把条目包在
// 项目符号列表或 ``` 代码块里，围栏本身照原样忽略即可，不需要状态机：
// 只要不认 `F:`/`S:` 行首的行一律丢弃，围栏与解释性文字自然被滤掉。
//
// 两处**规格未定义、此处按"不静默丢内容"取定**的读法（已记入任务报告）：
//   - 多行 `F:` → 按出现顺序以单个空格拼接，而不是取最后一行或报错；
//   - 完全缺 `S` 段 → 与 `S: NONE` 同结论（空列表），而不是判失败。
//
// 空 `S` 列表是**正常结果**，不产生 Veto（§3.1 语义）。
func Parse(text string) (Draft, error) {
	var d Draft
	var fParts []string

	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		// 列表前缀：`-` / `*` 后跟空白。只剥一层——`-- F:` 不是规格里的形态，
		// 与其猜不如不认（宁可漏认一行，也不要把解释性文字里的 `F:` 认成字段）。
		if len(line) > 1 && (line[0] == '-' || line[0] == '*') && isSpaceByte(line[1]) {
			line = strings.TrimSpace(line[1:])
		}

		switch {
		case hasFieldPrefix(line, "F:"):
			if v := strings.TrimSpace(line[len("F:"):]); v != "" {
				fParts = append(fParts, v)
			}
		case hasFieldPrefix(line, "S:"):
			v := strings.TrimSpace(line[len("S:"):])
			// `S: NONE` 不分大小写 = 没有约束（§5.3 的 prompt 原文 + §3.1 语义）。
			if strings.EqualFold(v, "NONE") {
				continue
			}
			if v != "" {
				d.S = append(d.S, v)
			}
		}
	}

	if len(fParts) == 0 {
		return Draft{}, errNoF
	}
	d.F = strings.Join(fParts, " ")
	return d, nil
}

// hasFieldPrefix 判定行是否以某个字段前缀开头（大小写敏感：规格里是 `F:` / `S:`，
// `s:` 只在 `S: NONE` 的"大小写不敏感"语义里被接受——见 Parse 的 S 分支）。
func hasFieldPrefix(line, prefix string) bool {
	return strings.HasPrefix(line, prefix)
}

// isSpaceByte 只用于判断列表前缀后是不是空白。
func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t'
}
