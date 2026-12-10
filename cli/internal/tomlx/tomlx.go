// Package tomlx 是最小 TOML 子集扫描器。
//
// **它不是通用 TOML 库。** 它只认 ARCHITECTURE §2.2 里 `config.toml` 与 `.idx.toml`
// 真正用到的形状：
//
//	[section] / [[array-of-tables]] / key = "str" | 42 | true | ["a", "b"] / # 注释
//
// 支持：字符串数组跨行、尾逗号、数组内注释、行内注释、CRLF、字符串的 `\\` 与 `\"`
// 转义、负整数。
// 不支持（一律报错，不猜）：带引号的键、内联表、嵌套数组、`\n`/`\uXXXX` 等其它转义、
// 跨行基本字符串、多行字符串、浮点数、日期时间。
//
// 为什么只该有一份扫描器：`config.toml` 与 `.idx.toml` 是**同一门子集**，
// 两份实现必然漂移，而漂移的表现是"同一个文件在两个命令下解析结果不同"
// （docs/plan/M2-接口冻结.md §3.3）。本包由 `internal/coverage` 的手写游标抽取而来，
// 抽取是纯重构——coverage 的 `cov` 指纹当时是 `34f7682fd3bc`，抽取后必须逐字不变
// （2026-10-15 因 M5 的 G3 把两条规则改成根锚定，指纹整体变为 `bb49fb7394d2`）。
//
// # 错误约定
//
// `Error.Error()` 是 `<行号>: <说明>`；调用方用 `fmt.Errorf("%s:%w", path, err)`
// 拼成 `<文件>:<行号>: <说明>`。形状是承重的：§2.2 要求"配置错误一律 exit 2 并指出
// 出错的那一行"，行号丢了这条要求就落空。
//
// # 为什么有 Parse 而不止 Scan
//
// 冻结签名 `Scan(text) ([]Item, error)` 只产出**键值对**，段头本身不产生 Item。
// 于是"未知段 / 段头写错"在调用方看不见（`[modell]` 这种空段头更是完全不出现），
// 而 §2.2 把"未知段"也算配置错误。`Parse` 因此额外返回段头清单 `Sections`；
// `Scan` 是它的薄包装，冻结签名与语义不变。
package tomlx

import (
	"fmt"
	"strconv"
	"strings"
)

// Kind 是子集里的四种值类型。
type Kind int

const (
	KindString Kind = iota
	KindInt
	KindBool
	KindStringArray
)

// ArrayItem 是字符串数组里的一个元素，带它自己的物理行号。
//
// 跨行数组里第 8 行的那一项写错了，错误必须指向第 8 行——只报键所在的第 3 行
// 等于让用户自己数行（§2.2 的"指出出错的那一行"）。
type ArrayItem struct {
	Text string
	Line int
}

// Item 是一个已解析的键值对（数组表用多个 Item 表达，按 Section+ArrayIndex 分组）。
// 字符串数组的值放在 Array_ 里，其余三种用 Str/Int/Bool。
type Item struct {
	Line    int    // 1-based，错误信息与"指出哪一行"靠它
	Section string // "model" / "coverage" / "repo"；"" = 顶层
	Array   bool   // 来自 [[section]] 而非 [section]
	Key     string
	Kind    Kind
	Str     string
	Int     int64
	Bool    bool
	Array_  []string

	// ArrayIndex 是 [[section]] 的实例序号（1-based，按段名各自计数）；
	// 普通段与顶层为 0。`[[repo]]` 出现两次时，靠它把键分回各自的实例。
	ArrayIndex int

	// ArrayItems 与 Array_ 一一对应，额外携带每一项的行号。
	// Array_ 是冻结签名的文本视图，ArrayItems 是它的带行号视图。
	ArrayItems []ArrayItem
}

// Section 是一个段头。Item 只装键值对，段头不进 Items——但"未知段/重复段/空段头"
// 都是调用方必须能看见的语法结构，所以段头单独成一个视图，且保持出现顺序。
type Section struct {
	Line  int
	Name  string
	Array bool // [[name]] 而非 [name]
}

// Doc 是一次解析的完整结果。
type Doc struct {
	Sections []Section
	Items    []Item
}

// Error 是带行号的配置错误（"不静默取默认值"的载体，§2.2）。
type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("%d: %s", e.Line, e.Msg) }

// Scan 按出现顺序产出全部 Item。语法错误 → *Error（含 Line 与原文）。
//
// 它是冻结签名；需要段头清单时用 Parse。
func Scan(text string) ([]Item, error) {
	doc, err := Parse(text)
	if err != nil {
		return nil, err
	}
	return doc.Items, nil
}

// Parse 解析文本，返回段头清单与全部 Item（都按出现顺序）。
func Parse(text string) (Doc, error) {
	c := newCursor(text)
	var (
		doc         Doc
		section     string
		isArraySec  bool
		instance    int
		arrayCounts = map[string]int{}
		seenPlain   = map[string]int{}
		seenKey     = map[string]int{}
	)

	for {
		c.skipTrivia()
		if c.eof() {
			break
		}

		// 段头
		if c.peek() == '[' {
			line := c.lineNo()
			sec, err := c.parseSectionHeader()
			if err != nil {
				return Doc{}, err
			}
			doc.Sections = append(doc.Sections, sec)

			if sec.Array {
				// 数组表可以重复出现：`[[repo]]` 多条是合法配置。
				arrayCounts[sec.Name]++
				instance = arrayCounts[sec.Name]
				section, isArraySec = sec.Name, true
			} else {
				if prev, dup := seenPlain[sec.Name]; dup {
					return Doc{}, errAt(line, "重复的段 [%s]（第一次在第 %d 行）", sec.Name, prev)
				}
				seenPlain[sec.Name] = line
				section, isArraySec, instance = sec.Name, false, 0
			}

			if err := c.endOfLine("段头"); err != nil {
				return Doc{}, err
			}
			continue
		}

		// key = value
		line := c.lineNo()
		key, err := c.parseKey()
		if err != nil {
			return Doc{}, err
		}
		c.skipSpaces()
		if c.atLineEnd() || c.peek() != '=' {
			return Doc{}, errAt(line,
				"%s 后面缺少 =（子集只支持 key = value、[section]、[[array-of-tables]] 与 # 注释）", key)
		}
		c.col++ // 跳过 =
		val, err := c.parseValue(key, line)
		if err != nil {
			return Doc{}, err
		}
		if err := c.endOfLine(key + " 的值"); err != nil {
			return Doc{}, err
		}

		// 重复键按"段 + 实例"判定：两个 `[[repo]]` 各有自己的 path 是合法的。
		id := fmt.Sprintf("%s\x00%d\x00%s", section, instance, key)
		if prev, dup := seenKey[id]; dup {
			return Doc{}, errAt(line, "重复的键 %s（第一次在第 %d 行）", key, prev)
		}
		seenKey[id] = line

		doc.Items = append(doc.Items, Item{
			Line:       line,
			Section:    section,
			Array:      isArraySec,
			ArrayIndex: instance,
			Key:        key,
			Kind:       val.kind,
			Str:        val.str,
			Int:        val.num,
			Bool:       val.boolean,
			Array_:     val.list,
			ArrayItems: val.items,
		})
	}

	return doc, nil
}

// ——— 极简 TOML 词法器 ———
//
// 它按"行 + 列"游标工作，因为**行号是错误信息的一部分**：每个报错点都必须
// 知道自己物理上在第几行。字符串与数组可以跨行。

type cursor struct {
	lines []string
	i     int // 当前行下标（0-based）
	col   int // 当前行内的字节位置
}

func newCursor(text string) *cursor {
	text = strings.ReplaceAll(text, "\r\n", "\n") // CRLF 不该让行号错位
	return &cursor{lines: strings.Split(text, "\n")}
}

func (c *cursor) lineNo() int { return c.i + 1 }

func (c *cursor) eof() bool { return c.i >= len(c.lines) }

func (c *cursor) atLineEnd() bool {
	return c.i >= len(c.lines) || c.col >= len(c.lines[c.i])
}

func (c *cursor) rest() string {
	if c.i >= len(c.lines) {
		return ""
	}
	return c.lines[c.i][c.col:]
}

func (c *cursor) peek() byte { return c.lines[c.i][c.col] }

func (c *cursor) skipSpaces() {
	for !c.atLineEnd() {
		if ch := c.peek(); ch == ' ' || ch == '\t' {
			c.col++
			continue
		}
		return
	}
}

func (c *cursor) nextLine() {
	c.i++
	c.col = 0
}

// skipTrivia 跳过空行、只有空白的行、以及**行首**的整行注释。
func (c *cursor) skipTrivia() {
	for !c.eof() {
		c.skipSpaces()
		if c.atLineEnd() {
			c.nextLine()
			continue
		}
		if c.peek() == '#' {
			c.nextLine()
			continue
		}
		return
	}
}

// endOfLine 要求当前语句在该行结束（允许后面跟 `# 注释`）。
// what 是出错时的上下文（键名/段头），让错误能指出是**哪个**语句出的问题。
func (c *cursor) endOfLine(what string) error {
	c.skipSpaces()
	if c.atLineEnd() {
		c.nextLine()
		return nil
	}
	if c.peek() == '#' {
		c.nextLine()
		return nil
	}
	return errAt(c.lineNo(), "%s 后面有多余内容 %q", what, c.rest())
}

// parseKey 读一个裸键（[A-Za-z_][A-Za-z0-9_-]*）。带引号的键不在子集里。
func (c *cursor) parseKey() (string, error) {
	line := c.lineNo()
	if c.atLineEnd() {
		return "", errAt(line, "这里需要一个键名")
	}
	if ch := c.peek(); !isKeyStart(ch) {
		return "", errAt(line, "键名不能以 %q 开头（子集只支持裸键，如 max_file_bytes）", string(ch))
	}
	start := c.col
	for !c.atLineEnd() && isKeyChar(c.peek()) {
		c.col++
	}
	return c.lines[c.i][start:c.col], nil
}

func isKeyStart(ch byte) bool {
	return ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isKeyChar(ch byte) bool {
	return isKeyStart(ch) || (ch >= '0' && ch <= '9') || ch == '-'
}

// parseSectionHeader 读 `[name]` 或 `[[name]]`。
func (c *cursor) parseSectionHeader() (Section, error) {
	line := c.lineNo()
	c.col++ // 跳过 [
	array := false
	if !c.atLineEnd() && c.peek() == '[' {
		array = true
		c.col++
	}
	c.skipSpaces()

	name, err := c.parseKey()
	if err != nil {
		if array {
			return Section{}, errAt(line, "段头缺少名字（形态是 [[repo]]）")
		}
		return Section{}, errAt(line, "段头缺少名字（形态是 [coverage]）")
	}
	c.skipSpaces()

	want := "]"
	if array {
		want = "]]"
	}
	for i := 0; i < len(want); i++ {
		if c.atLineEnd() || c.peek() != ']' {
			return Section{}, errAt(c.lineNo(), "段头 %s%s 缺少 %s", bracket(array), name, want)
		}
		c.col++
	}
	return Section{Line: line, Name: name, Array: array}, nil
}

func bracket(array bool) string {
	if array {
		return "[["
	}
	return "["
}

// parseValue 读一个值：双引号字符串、整数、布尔、或字符串数组（可跨行）。
func (c *cursor) parseValue(key string, line int) (value, error) {
	c.skipSpaces()
	if c.atLineEnd() {
		return value{}, errAt(line, "%s 缺少值（子集只支持双引号字符串、整数、布尔、字符串数组）", key)
	}
	switch c.peek() {
	case '"':
		s, err := c.parseString(key, c.lineNo())
		if err != nil {
			return value{}, err
		}
		return value{kind: KindString, str: s}, nil
	case '[':
		items, err := c.parseStringArray(key)
		if err != nil {
			return value{}, err
		}
		list := make([]string, 0, len(items))
		for _, it := range items {
			list = append(list, it.Text)
		}
		return value{kind: KindStringArray, list: list, items: items}, nil
	default:
		return c.parseBareWord(key, line)
	}
}

// parseBareWord 读一个裸词：只有 `true`/`false`（TOML 的布尔是小写字面量）与十进制整数。
//
// 别的裸词（`256k`、`yes`、`TRUE`）是**写错了**，一律报错而不是"尽量理解"——
// 猜出来的值会把"配置没生效"变成一次长时间的困惑（§2.2）。
// 注意：`256k` 整体是一个词，所以不会被误读成"整数 256 + 垃圾 k"。
func (c *cursor) parseBareWord(key string, line int) (value, error) {
	start := c.col
	for !c.atLineEnd() {
		switch ch := c.peek(); ch {
		case ' ', '\t', '#', ',', ']', '[':
			goto done
		default:
			c.col++
		}
	}
done:
	raw := c.lines[c.i][start:c.col]
	switch raw {
	case "true":
		return value{kind: KindBool, boolean: true}, nil
	case "false":
		return value{kind: KindBool, boolean: false}, nil
	}
	if raw == "" {
		return value{}, errAt(line, "%s 缺少值（子集只支持双引号字符串、整数、布尔、字符串数组）", key)
	}
	if isIntegerLiteral(raw) {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return value{}, errAt(line, "%s 的值 %q 不是合法整数", key, raw)
		}
		return value{kind: KindInt, num: n}, nil
	}
	return value{}, errAt(line,
		"%s 的值无法识别：%q（子集只支持双引号字符串、整数、布尔、字符串数组）", key, raw)
}

// isIntegerLiteral 报告 raw 是否长得像一个十进制整数（含可选正负号）。
func isIntegerLiteral(raw string) bool {
	if raw == "" {
		return false
	}
	for i, ch := range raw {
		if ch == '+' || ch == '-' {
			if i == 0 {
				continue
			}
			return false
		}
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

// parseString 读一个双引号基本字符串（不跨行）。
//
// 只认 `\\` 与 `\"` 两个转义：别的转义（`\n`、`\t`、`\uXXXX`）在本配置里
// 没有任何用途，静默当成字面量会写出用户没打算写的值，所以直接报错。
// 字符串里的 `#` 是普通字符（注释只在字符串外生效）。
func (c *cursor) parseString(key string, line int) (string, error) {
	c.col++ // 跳过开引号
	var b strings.Builder
	for {
		if c.atLineEnd() {
			return "", errAt(line, "%s 的字符串没有闭合（子集不支持跨行字符串）", key)
		}
		switch ch := c.peek(); ch {
		case '"':
			c.col++
			return b.String(), nil
		case '\\':
			c.col++
			if c.atLineEnd() {
				return "", errAt(c.lineNo(), "%s 的字符串以孤立的反斜杠结尾", key)
			}
			switch esc := c.peek(); esc {
			case '\\', '"':
				b.WriteByte(esc)
				c.col++
			default:
				return "", errAt(c.lineNo(), `%s 的字符串里有不支持的转义 \%s（子集只支持 \\ 与 \"）`, key, string(esc))
			}
		default:
			b.WriteByte(ch)
			c.col++
		}
	}
}

// parseStringArray 读字符串数组，允许跨行、允许尾逗号、允许行内注释。
//
// 每一项都记住自己的**物理行号**：跨行数组里第 8 行的项写错时，报错必须指向第 8 行。
func (c *cursor) parseStringArray(key string) ([]ArrayItem, error) {
	openLine := c.lineNo()
	c.col++ // 跳过 [
	var items []ArrayItem
	// needComma 记录"上一个值之后还没见到逗号"：TOML 里逗号可以在下一行，
	// 但**不能不写**。少了它，`["a"\n"b"]` 会被静默解析成两个元素。
	needComma := false
	for {
		c.skipSpaces()
		if c.atLineEnd() {
			if c.i >= len(c.lines)-1 {
				return nil, errAt(openLine, "%s 的数组没有闭合的 ]", key)
			}
			c.nextLine()
			continue
		}
		if c.peek() == '#' { // 数组内部的整行注释
			c.nextLine()
			continue
		}
		if c.peek() == ']' {
			c.col++
			return items, nil
		}
		if needComma {
			if c.peek() != ',' {
				return nil, errAt(c.lineNo(), "%s 的数组项之间缺少逗号", key)
			}
			c.col++
			needComma = false
			continue
		}
		itemLine := c.lineNo()
		if c.peek() == ',' {
			return nil, errAt(itemLine, "%s 的数组里有空项（多余的逗号？）", key)
		}
		if c.peek() != '"' {
			return nil, errAt(itemLine, "%s 的数组项必须是双引号字符串（子集不支持其他类型）", key)
		}
		s, err := c.parseString(key, itemLine)
		if err != nil {
			return nil, err
		}
		items = append(items, ArrayItem{Text: s, Line: itemLine})
		needComma = true

		c.skipSpaces()
		if c.atLineEnd() {
			continue // 逗号或 ] 可以在下一行（但必须出现，由 needComma 把关）
		}
		switch c.peek() {
		case ',':
			c.col++
			needComma = false
		case ']':
			c.col++
			return items, nil
		case '#':
			// 值之后、逗号之前的行内注释是合法 TOML：把本行剩余部分当注释吃掉，
			// needComma 保持 true，逗号可以在下一行出现。
			for !c.atLineEnd() {
				c.col++
			}
		default:
			return nil, errAt(c.lineNo(), "%s 的数组项之间缺少逗号", key)
		}
	}
}

// value 是解析出的四种值之一的载体。
type value struct {
	kind    Kind
	str     string
	num     int64
	boolean bool
	list    []string
	items   []ArrayItem
}

func errAt(line int, format string, args ...any) error {
	return &Error{Line: line, Msg: fmt.Sprintf(format, args...)}
}
