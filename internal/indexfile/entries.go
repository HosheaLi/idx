package indexfile

import (
	"regexp"
	"strings"
)

// Entry 是 INDEX.md 里的一个条目块。
type Entry struct {
	Path     string // 条目头第一段：相对项目根，可含空格
	Digest   string // 条目头末段的 12 位小写十六进制；缺失或非法时为空
	DigestOK bool   // Digest 是否合法（供 status --why 的 DIGEST_MISSING 计数）
	Raw      string // 条目块原样字节：含 "## path digest" 头行，不含块尾空行
}

// entryDigestRE 是每条目摘要的形状：12 个小写十六进制字符（§3.3）。
//
// 与 marker.go 的 covRE 同形但**不是同一个概念**（一个是"这个东西变了"，一个是
// "判断基础变了"），所以各自独立定义：改其中一个的形状不该连带改另一个。
var entryDigestRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

// asciiSpace 是条目头里的空白集合。
//
// 刻意只用 ASCII 空白，不用 unicode.IsSpace：路径里出现 U+00A0 之类的
// "看起来像空格"的字符是合法的，把它当分隔符会把路径劈成两半。
// `strings.Fields` 用的是 unicode.IsSpace，所以这里不能直接用它。
const asciiSpace = " \t\r\n\v\f"

// firstLine 返回文本的首行（不含换行符）。
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// isBlankLine 判断一行是否为空行（含只由空白构成的行，如 CRLF 剩下的 "\r"）。
func isBlankLine(line string) bool {
	return strings.Trim(line, asciiSpace) == ""
}

// isASCIISpace 判断一个字节是不是 asciiSpace 里的空白。
// 按字节判断（不做 rune 转换）是刻意的：多字节字符的任一片字节都不落在
// 这六个 ASCII 值上，所以中文路径不会被误切。
func isASCIISpace(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '\v', '\f':
		return true
	}
	return false
}

// splitHeader 按 §4.1.1 拆分条目头文本（已去掉 "## " 前缀）。
//
//	摘要 = 最后一个空白分隔的 token，须匹配 ^[0-9a-f]{12}$
//
// 三种输入对应三种处理：
//
//   - 有分隔符且末段合法 → Path = 前段，Digest = 末段，DigestOK = true；
//   - 有分隔符但末段非法 → 末段是"摘要槽"，非法即 Digest 为空、DigestOK = false，
//     **Path 仍取前段**。这样 `## src/a.go 8F4B2C1D9E0A` 落在覆盖集合内时
//     能被识别为"摘要被改坏"，从而计入 §3.3 的 DIGEST_MISSING 与 STALE——
//     若把整段并进路径，它只会变成一个 ORPHAN，与 §3.3 "人工改坏摘要 → 判为已变"
//     的承诺不符（原型把非法摘要解析成 None 后显式跳过，正是那一支的漏报来源）；
//   - 没有分隔符 → **整段视为路径**（§4.1.1 "无空格的路径"）。承重：整行只有
//     一个 12hex token 时（`## 8f4b2c1d9e0a`），若硬拆会得到空路径 + 一个摘要，
//     把"路径恰好叫 8f4b2c1d9e0a 的文件"变成"路径为空的条目"。
//
// digestOK 与 digest 的非空性保持一致：非法时 digest 必为空。
func splitHeader(header string) (path, digest string, digestOK bool) {
	header = strings.Trim(header, asciiSpace)

	// 从尾部找最后一个 token 的起点。
	start := len(header)
	for start > 0 && !isASCIISpace(header[start-1]) {
		start--
	}
	// start == 0 表示整段就是一个 token（没有分隔符）→ 整段是路径。
	if start > 0 {
		last := header[start:]
		if entryDigestRE.MatchString(last) {
			// header 已被 Trim 过，首字符非空白，所以前段去掉尾部空白后必非空。
			return strings.TrimRight(header[:start], asciiSpace), last, true
		}
		return strings.TrimRight(header[:start], asciiSpace), "", false
	}
	return header, "", false
}

// ParseEntries 只取条目。宽容解析：不产生解析错误（畸形头按 §4.1.1 兜底处理）。
//
// 条目的边界是"下一个以 `## ` 开头的行"（ARCHITECTURE §1.1）：
// 之前的标题、标记、引用块都不属于任何条目；块尾的空行不进 Raw。
//
// 保留 error 返回是冻结签名的一部分，但本实现**恒返回 nil**：
// 格式上没有任何"不能解析"的输入——畸形头按 §4.1.1 兜底（整段视为路径），
// 非法 UTF-8 也只是按字节切行。让调用方为不存在的失败写分支，只会制造死代码。
func ParseEntries(text []byte) ([]Entry, error) {
	var (
		entries []Entry
		block   []string
		inBlock bool
	)
	// flush 把当前块收成一个条目：先去尾部空行，再整块作为 Raw。
	flush := func() {
		if !inBlock {
			return
		}
		inBlock = false
		for len(block) > 0 && isBlankLine(block[len(block)-1]) {
			block = block[:len(block)-1]
		}
		// block 至少含头行，而头行以 "## " 开头、不可能被判为空行，
		// 所以这里不需要"空块"分支。
		raw := strings.Join(block, "\n")
		body, _ := strings.CutPrefix(firstLine(raw), "## ")
		path, digest, ok := splitHeader(body)
		entries = append(entries, Entry{Path: path, Digest: digest, DigestOK: ok, Raw: raw})
		block = nil
	}

	for _, line := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(line, "## ") {
			flush()
			inBlock = true
			block = []string{line}
			continue
		}
		if inBlock {
			block = append(block, line)
		}
	}
	flush()
	return entries, nil
}

// HeaderPath 返回条目头的原始路径文本（"## " 之后、去掉摘要之前）。
//
// 供 §4.1.1 的兜底规则使用：解析出的 Path 若不在覆盖集合里，整段视为路径并报 ORPHAN。
// 因此它**必须包含那个被当作摘要吃掉的末段**——否则含空格路径（`## src/my file.go`
// 被拆成 `src/my`）的兜底就找不回原文。
//
// Raw 不可用时（人工构造的条目）退回按字段重建：这是唯一无歧义的近似值。
func (e Entry) HeaderPath() string {
	if body, ok := strings.CutPrefix(firstLine(e.Raw), "## "); ok {
		return strings.Trim(body, asciiSpace)
	}
	if e.DigestOK && e.Digest != "" {
		return e.Path + " " + e.Digest
	}
	return e.Path
}

// FormatEntries 序列化条目区：块间一个空行，末尾一个换行。
//
// 块内容优先用 Raw（原样字节）：read 的承诺是"读出来的东西必须与写进去的逐字节相同"
// （§1.1），重新序列化会重排字段行、吞掉块内空行，那是格式漂移而不是格式化。
// Raw 为空的条目（人工构造 / 由别处组装）没有原样字节，按字段重建头行。
//
// 两个刻意的口径：
//   - 空条目区返回空串，不返回孤立的 "\n"——否则 read 会多输出一个空行；
//   - 块分隔与末尾换行恒为 LF。CRLF 只可能出现在 Raw 里（见 ParseEntries 的口径），
//     序列化端不跟着走：§1.1 把 stdout 的行尾钉死为 `\n`。
func FormatEntries(entries []Entry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	for i := range entries {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(entries[i].block())
	}
	b.WriteString("\n")
	return b.String()
}

// block 返回一个条目的块字节。Raw 非空即原样返回；否则重建头行。
//
// DigestOK 为假时不写 Digest：Digest 的契约是"缺失或非法时为空"，
// 一个 DigestOK 为假的非空 Digest 是自相矛盾的状态。写出去等于断言一个
// 读不回来的摘要（与 FormatMarker 拒绝非法标记同一条理由），所以宁可省略。
func (e Entry) block() string {
	if e.Raw != "" {
		return e.Raw
	}
	if e.DigestOK && e.Digest != "" {
		return "## " + e.Path + " " + e.Digest
	}
	return "## " + e.Path
}

// Doc 是一次解析的完整结果。
type Doc struct {
	Marker    Marker
	HasMarker bool
	Entries   []Entry
}

// ParseDoc 解析整份文档。标记损坏时返回 error（语义与 ParseMarker 一致：不静默当"无标记"）。
//
// 标记损坏时**不产出半份结果**（Doc 为零值）：下游会拿 Marker 去做漂移判定，
// 给它一个空的 Entries 配上 error，比给一份"看起来正常"的条目列表安全——
// 忽略 err 的调用方至少拿不到自相矛盾的结论。
func ParseDoc(text []byte) (Doc, error) {
	m, ok, err := ParseMarker(text)
	if err != nil {
		return Doc{}, err
	}
	// ParseEntries 按契约恒返回 nil error（宽容解析）。这里显式忽略而不是
	// 检查一个不可达分支：写 `if err != nil` 只会制造永不执行的代码路径。
	entries, _ := ParseEntries(text)
	return Doc{Marker: m, HasMarker: ok, Entries: entries}, nil
}

// Find 按路径取条目（read 用）。
//
// 重复条目返回**第一个**：与 Baselines 一样取首个胜出，两个 API 必须给出同一个答案——
// 否则 Find 报告 A 条目、而漂移比对用的是 B 条目的基线。
func (d Doc) Find(path string) (Entry, bool) {
	for _, e := range d.Entries {
		if e.Path == path {
			return e, true
		}
	}
	return Entry{}, false
}

// Baselines 把条目整理成「路径 → 记录摘要」。摘要缺失/非法时值为 ""。
//
// 键取解析出的 Path（不是 HeaderPath）：§4.1.1 的兜底需要覆盖集合，
// 那不在本包的输入里，由调用方在拿到 Report 前完成。
//
// "" 的含义是"这条的基线不可断言"，不是"没有这个条目"——drift 见到它必须
// 同时计入 Stale 与 DigestMissing（§3.3：原型把非法摘要解析成 None 后跳过，
// 于是内容真改了仍报 stale=0）。
//
// 三条口径：重复路径取第一个；恒返回非 nil map（调用方可直接赋值）；
// 即使 Path 为空串也照常建键，让畸形条目在 ORPHAN 里可见，而不是被静默吞掉。
func (d Doc) Baselines() map[string]string {
	out := make(map[string]string, len(d.Entries))
	for _, e := range d.Entries {
		if _, dup := out[e.Path]; dup {
			continue
		}
		out[e.Path] = e.Digest
	}
	return out
}
