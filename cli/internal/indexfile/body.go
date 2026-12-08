package indexfile

import (
	"fmt"
	"regexp"
	"strings"
)

// 本文件是条目**正文**（F/R/A/S 四段）的写出与读回。
//
// 依据：ARCHITECTURE §4 的代码块（四段原文与顺序）、§4.2（`F!:` 与 `S?` 的语义）、
// §6 G2①（锚点 = 单一标识符）、§3.3/§4.1.1（摘要与条目头）；
// 签名冻结在 docs/plan/M2-接口冻结.md §3.4。

// Body 是条目正文的四个字段（§4.2）。零值 = 骨架条目。
//
// 零值即"没有正文"：`NewEntryWithBody(path, digest, Body{})` 与 `NewEntry(path, digest)`
// 逐字节相同（D21 的降级路径只有一种形状）。
type Body struct {
	F          string // 不含 "F: " / "F!: " 前缀
	FTruncated bool   // true → 写 "F!:"（超过硬上限 100 被按子句边界截断，§4.2）
	R          string // 不含 "R: "；如 "src/a.go, src/b.go, [[src/c.go]]"
	A          string // 不含 "A: "
	S          []SLine
}

// SLine 是 S 字段的一行。
//
// **规格注记（本条与冻结文档注释的唯一出入，已写进任务报告）**：冻结文档把
// `Uncertain` 注为"true → `S?:`（无锚点）"，但 ARCHITECTURE §4 的代码块里
// `S?: Redis key 前缀改动… @keyPrefix` 明确带锚点，且 §4.2 只说
// "`S?` 与 `F!` 可以同时出现"、并未要求 `S?` 无锚点。
// 本实现按 **ARCHITECTURE §4 的原文**：`Uncertain` 只决定行首写 `S?:` 还是 `S:`，
// 锚点有就照写。理由是往返契约（冻结文档 §3.4）要求"逐字段相等"，含
// `Uncertain + 有锚点` 的组合——若按注释丢掉锚点，那条契约自身就不成立。
type SLine struct {
	Text      string // 约束文本，不含锚点
	Anchor    string // 不含 "@"；空 = 无锚点
	Uncertain bool   // true → "S?:"，false → "S:"
}

// anchorRE 是锚点的形状（ARCHITECTURE §6 G2①）：单一标识符。
//
// 它与解析侧的"末段是不是锚点"共用同一条判据——两处各写一遍必然漂移，
// 而漂移的表现是"写出去的锚点自己读不回来"。
var anchorRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// 六种行首（§4 代码块 + §4.2）。顺序有讲究：`F!:` 必须先于 `F:`、`S?:` 必须先于 `S:` 匹配。
const (
	prefixF     = "F:"
	prefixFBang = "F!:"
	prefixR     = "R:"
	prefixA     = "A:"
	prefixS     = "S:"
	prefixSBang = "S?:"
)

// NewEntryWithBody 造一个带正文的条目：头行 + F/R/A/S 四段。
// 骨架条目仍由 NewEntry 造（D21 的降级路径）。digest 校验同 NewEntry。
// 顺序固定为 F → R → A → S（§4 代码块），R/A 为空则整行不写，S 为空则整段不写。
//
// 三条"拒绝写出读不回来的条目"的判据（与 FormatMarker 拒绝非法标记同一条理由）：
//   - digest 不是 12 位小写十六进制（判据与 NewEntry 共用 entryDigestRE）；
//   - 正文文本含换行——`F`/`R`/`A`/`SLine.Text` 里的 `\n` 会把一行劈成两行、破坏块结构，
//     写出去以后 ParseBody 读回来的就不是同一个 Body；
//   - 锚点非空但不是单一标识符（§6 G2①），写出去会被解析侧当成正文的一部分。
//
// `path` 按原样写进头行（与 NewEntry 一致，不校验）：它由枚举层给出。
func NewEntryWithBody(path, digest string, b Body) (Entry, error) {
	if !entryDigestRE.MatchString(digest) {
		return Entry{}, fmt.Errorf(
			"条目摘要 %q 不是 12 位小写十六进制（应该是 git blob sha1 或内容 sha256 的前 12 位）", digest)
	}
	if err := b.validate(); err != nil {
		return Entry{}, err
	}

	lines := []string{"## " + path + " " + digest}
	// F：文本为空且没截断过就整行不写（"空行不写"）；截断过则必须留下 `F!:`，
	// 否则"职责被截断"这个事实会消失（§4.2 要求 `status` 能计数它）。
	if b.F != "" || b.FTruncated {
		prefix := prefixF
		if b.FTruncated {
			prefix = prefixFBang
		}
		lines = append(lines, prefix+fieldSuffix(b.F))
	}
	if b.R != "" {
		lines = append(lines, prefixR+fieldSuffix(b.R))
	}
	if b.A != "" {
		lines = append(lines, prefixA+fieldSuffix(b.A))
	}
	for _, s := range b.S {
		prefix := prefixS
		if s.Uncertain {
			prefix = prefixSBang
		}
		line := prefix + fieldSuffix(s.Text)
		if s.Anchor != "" {
			line += " @" + s.Anchor
		}
		lines = append(lines, line)
	}

	return Entry{
		Path:     path,
		Digest:   digest,
		DigestOK: true,
		// Raw 是整块的**原样字节**（不含块尾换行）：read 的承诺是读出来的与写进去的
		// 逐字节相同（§1.1），所以正文不留给 FormatEntries 按字段重建。
		Raw: strings.Join(lines, "\n"),
	}, nil
}

// fieldSuffix 把字段值接在前缀后面：空值不写分隔空格，非空值只加**一个**空格。
//
// "只加一个"是承重的：解析侧对称地"只吃掉一个"，于是值里的首尾空格原样保留
// （冻结文档 §3.4："行内其余内容原样保留"）。
func fieldSuffix(v string) string {
	if v == "" {
		return ""
	}
	return " " + v
}

// validate 是"这段正文能不能写成一行一行的条目块"的判据（被 NewEntryWithBody 使用）。
func (b Body) validate() error {
	for _, f := range []struct{ name, val string }{
		{"F", b.F},
		{"R", b.R},
		{"A", b.A},
	} {
		if strings.ContainsAny(f.val, "\n\r") {
			return fmt.Errorf("条目 %s 文本含换行符，无法写进 INDEX.md 的单行条目块", f.name)
		}
	}
	for i, s := range b.S {
		if strings.ContainsAny(s.Text, "\n\r") {
			return fmt.Errorf("条目第 %d 条 S 的文本含换行符，无法写进 INDEX.md 的单行条目块", i+1)
		}
		if s.Anchor != "" && !anchorRE.MatchString(s.Anchor) {
			return fmt.Errorf(
				"条目第 %d 条 S 的锚点 %q 不是单一标识符（§6 G2①：只允许 [A-Za-z_][A-Za-z0-9_]*）", i+1, s.Anchor)
		}
	}
	return nil
}

// ParseBody 从已有条目里读回正文（解析侧）。骨架条目 → 零值 Body。
// 认 "F:" / "F!:" / "R:" / "A:" / "S:" / "S?:" 六种行首，行内其余内容原样保留。
//
// 四条口径（规格未逐条写明，取"不静默丢内容"的读法，已写进任务报告）：
//   - 不认的行**忽略**：条目块里可能有人写的解释性文字，报错会让一条注释毁掉整个索引；
//   - 标量字段（F/R/A）**取首个**：与本包 Find / Baselines 的既有口径一致，
//     两处必须给出同一个答案；
//   - 行尾的一个 `\r` 视为行尾噪声（CRLF 文件）；Raw 里的 `\r` 是 entries.go 的既有口径，
//     但字段值不该带着它到处走；
//   - 锚点只在**行末**且必须是标识符形状（§6 G2①），正文里出现的 `@` 不算锚点。
//
// S 为空时的规范形式是 nil（`NewEntryWithBody` 接受 nil 与零长度切片，两者都不写 S 段）。
func ParseBody(e Entry) Body {
	var (
		b        Body
		seenF    bool
		seenR    bool
		seenA    bool
		sawField = func(v string) string {
			// 前缀后只吃掉一个分隔空格，其余原样保留。
			if strings.HasPrefix(v, " ") {
				return v[1:]
			}
			return v
		}
	)

	for _, line := range strings.Split(e.Raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case strings.HasPrefix(line, prefixFBang):
			if !seenF {
				b.F, b.FTruncated, seenF = sawField(line[len(prefixFBang):]), true, true
			}
		case strings.HasPrefix(line, prefixF):
			if !seenF {
				b.F, seenF = sawField(line[len(prefixF):]), true
			}
		case strings.HasPrefix(line, prefixR):
			if !seenR {
				b.R, seenR = sawField(line[len(prefixR):]), true
			}
		case strings.HasPrefix(line, prefixA):
			if !seenA {
				b.A, seenA = sawField(line[len(prefixA):]), true
			}
		case strings.HasPrefix(line, prefixSBang):
			text, anchor := splitAnchor(sawField(line[len(prefixSBang):]))
			b.S = append(b.S, SLine{Text: text, Anchor: anchor, Uncertain: true})
		case strings.HasPrefix(line, prefixS):
			text, anchor := splitAnchor(sawField(line[len(prefixS):]))
			b.S = append(b.S, SLine{Text: text, Anchor: anchor})
		}
	}
	return b
}

// splitAnchor 把 S 行文本拆成"约束文本 + 行末锚点"。
//
// 规则（§6 G2① 的机械形式）：从尾部取最后一个空白分隔的 token，它必须以 `@` 开头
// 且其余部分匹配 anchorRE；否则整段都是文本（正文里出现的 `@` 不是锚点）。
//
// 切出锚点时**只吃掉紧邻它的那一个分隔空白**（写入端恒写一个空格，这里对称地只吃一个）：
// 值里的首尾空白属于内容（"行内其余内容原样保留"），用 TrimRight 会把
// `S: 约束  @x` 读成 `约束` 而丢掉尾空格，往返就不成立了。
// 尾部空白让末 token 为空 → 不切锚点，整段原样返回。
func splitAnchor(s string) (text, anchor string) {
	end := len(s)
	for end > 0 && !isASCIISpace(s[end-1]) {
		end--
	}
	tok := s[end:]
	if len(tok) < 2 || tok[0] != '@' || !anchorRE.MatchString(tok[1:]) {
		return s, ""
	}
	if end == 0 {
		return "", tok[1:]
	}
	return s[:end-1], tok[1:]
}
