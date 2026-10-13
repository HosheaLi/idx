package coverage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/HosheaLi/idx/internal/indexfile"
)

// ConfigFileName 是项目配置文件的名字：`<root>/.idx.toml`（§2.2）。
//
// 它必须随项目进版本控制：规则决定覆盖集合，而 dir backend 的 src_id 就是
// 覆盖集合的清单 sha256——规则只活在本机全局配置里，`cp -r` 到另一台机器
// 就会算出不同的哈希，I7′ 当场失效（§2.2）。
const ConfigFileName = ".idx.toml"

// LoadRules 读 <root>/.idx.toml。文件不存在 = 内置默认；存在但非法 = error（exit 2）。
//
// 三态是刻意的（§2.2「优先级与错误」）：
//
//	不存在      → 内置默认（绝大多数项目不开这个文件）
//	存在且合法  → 解析结果
//	存在但读不了/语法错/未知键/值非法 → error，且错误信息里带 `<文件>:<行号>`
//
// 绝不"静默取默认"：那会把「我明明排除了 gen/ 却没生效」变成一次长时间的困惑，
// 而拼错 `max_file_byte` 正是这类困惑的典型来源。
func LoadRules(root string) (Rules, error) {
	path := filepath.Join(root, ConfigFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return DefaultRules(), nil
		}
		// 存在但读不了（权限/是目录/IO 错）：报错，不回落默认。
		return Rules{}, fmt.Errorf("读取 %s 失败：%w", path, err)
	}

	rules, err := parseRules(string(data))
	if err != nil {
		// 错误串拼成 `<路径>:<行号>: <说明>` —— 编辑器与 grep 都能直接跳转。
		return Rules{}, fmt.Errorf("%s:%w", path, err)
	}
	return rules, nil
}

// configError 是一个带行号的解析/校验错误。
//
// 行号是**必需**信息而不是锦上添花：TOML 配置错误的可操作性完全取决于
// "哪一行"，而没有行号的报错等于让用户自己数行（决策 D6）。
type configError struct {
	line int
	msg  string
}

func (e *configError) Error() string { return fmt.Sprintf("%d: %s", e.line, e.msg) }

// errAt 构造一个带行号的错误。
func errAt(line int, format string, args ...any) error {
	return &configError{line: line, msg: fmt.Sprintf(format, args...)}
}

// 手写 TOML 子集（决策 D6）：只支持 `key = "value"`、`key = 12`、
// `[section]`、字符串数组（含跨行与尾逗号）、`#` 注释。
//
// 为什么手写而不引第三方：本包一共只需要这四种形态，而"零第三方依赖"是本轮的
// 硬约束。为什么不写成宽容模式：宽容模式会把"键拼错了"变成"规则没生效"，
// 那正是 §2.2 点名要消灭的困惑来源。解析器失控时再引依赖（D6 的退出条件）。

// configValues 是解析出的**显式**配置。每个 hasX 区分"省略"（回落内置默认）
// 与"显式给值"——两者的语义不同，用一个零值无法区分。
type configValues struct {
	backend    string
	hasBackend bool

	maxBytes int64
	hasMax   bool

	extensions []string
	hasExt     bool

	exclude    []string
	hasExclude bool

	presets   []string
	hasPreset bool
}

// rules 把显式配置叠加到内置默认上。合并语义（§2.2）：
// 白名单**整体替换**，排除表**追加**，其余逐键回落。
func (cfg configValues) rules() (Rules, error) {
	r := DefaultRules()
	if cfg.hasBackend {
		r.Backend = indexfile.Kind(cfg.backend)
	}
	if cfg.hasMax {
		r.MaxFileBytes = cfg.maxBytes
	}
	if cfg.hasExt {
		r.Extensions = cfg.extensions
	}
	if cfg.hasExclude {
		// 追加：没有任何键能删掉内置排除表的条目（它们是防自漂移的结构要求）。
		r.Exclude = append(r.Exclude, cfg.exclude...)
	}
	if cfg.hasPreset {
		r.Presets = cfg.presets
	}
	// 兜底复核：上面的逐键校验都带行号，这里只防"将来加了键却忘了校验"。
	if err := r.Validate(); err != nil {
		return Rules{}, err
	}
	return r, nil
}

// sectionCoverage 是 .idx.toml 里唯一支持的段（§2.2）。
const sectionCoverage = "coverage"

// coverageKeys 是 [coverage] 段认识的键；不在表里的一律报错（决策 D6）。
var coverageKeys = map[string]bool{
	"max_file_bytes": true,
	"extensions":     true,
	"exclude":        true,
	"preset":         true,
}

// parseRules 解析 .idx.toml 文本。所有错误都带行号。
func parseRules(text string) (Rules, error) {
	c := newCursor(text)
	var (
		cfg         configValues
		section     string
		seenKey     = map[string]int{}
		seenSection = map[string]int{}
	)

	for {
		c.skipTrivia()
		if c.eof() {
			break
		}

		// 段头
		if c.peek() == '[' {
			line := c.lineNo()
			name, err := c.parseSection()
			if err != nil {
				return Rules{}, err
			}
			if name != sectionCoverage {
				return Rules{}, errAt(line,
					"未知段 [%s]（.idx.toml 只支持 [coverage]；模型与仓库清单在 ~/.config/idx/config.toml，§2.2）", name)
			}
			if prev, dup := seenSection[name]; dup {
				return Rules{}, errAt(line, "重复的段 [%s]（第一次在第 %d 行）", name, prev)
			}
			seenSection[name] = line
			section = name
			if err := c.endOfLine("段头"); err != nil {
				return Rules{}, err
			}
			continue
		}

		// key = value
		line := c.lineNo()
		key, err := c.parseKey()
		if err != nil {
			return Rules{}, err
		}
		c.skipSpaces()
		if c.atLineEnd() || c.peek() != '=' {
			return Rules{}, errAt(line, "%s 后面缺少 =（子集只支持 key = value、[section]、字符串数组与 # 注释）", key)
		}
		c.col++ // 跳过 =
		val, err := c.parseValue(key, line)
		if err != nil {
			return Rules{}, err
		}
		if err := c.endOfLine(key + " 的值"); err != nil {
			return Rules{}, err
		}

		id := section + "\x00" + key
		if prev, dup := seenKey[id]; dup {
			return Rules{}, errAt(line, "重复的键 %s（第一次在第 %d 行）", key, prev)
		}
		seenKey[id] = line

		if err := assign(&cfg, section, key, val, line); err != nil {
			return Rules{}, err
		}
	}

	return cfg.rules()
}

// assign 把一个解析出的值落到 configValues 上，并做**语义**校验（带行号）。
func assign(cfg *configValues, section, key string, v tomlValue, line int) error {
	// `backend` 是顶层键；写在 [coverage] 里是常见错误，单独给一句可操作的提示。
	if key == "backend" && section != "" {
		return errAt(line, "backend 是顶层键，不能写在 [%s] 段里（§2.2 的示例把它放在文件开头）", section)
	}
	// 顶层只认识 backend；把 [coverage] 的键写到顶层时也要说清楚它该去哪。
	if section == "" {
		if coverageKeys[key] {
			return errAt(line, "%s 属于 [coverage] 段（顶层只支持 backend，§2.2）", key)
		}
		if key != "backend" {
			return errAt(line, "未知键 %s：.idx.toml 顶层只支持 backend（§2.2）", key)
		}
		if v.kind != kindString {
			return errAt(line, "backend 的值必须是字符串（git / svn / dir）")
		}
		switch indexfile.Kind(v.str) {
		case indexfile.KindGit, indexfile.KindSVN, indexfile.KindDir:
		default:
			return errAt(line, "backend %q 不认识（只支持 git / svn / dir；省略则由现场探测决定，§3.0.1）", v.str)
		}
		cfg.backend, cfg.hasBackend = v.str, true
		return nil
	}

	// section == "coverage"
	if !coverageKeys[key] {
		return errAt(line, "未知键 %s：[coverage] 段只支持 max_file_bytes / extensions / exclude / preset"+
			"（拼错一个字母就会静默失效，所以这里报错而不是忽略，§2.2）", key)
	}

	switch key {
	case "max_file_bytes":
		if v.kind != kindInt {
			return errAt(line, "max_file_bytes 的值必须是整数（字节数，如 262144）")
		}
		if v.num <= 0 {
			return errAt(line, "体积上限必须是正整数（%d）：0 不是「不限」，它会让每个非空文件都被排除", v.num)
		}
		cfg.maxBytes, cfg.hasMax = v.num, true
		return nil

	case "extensions":
		if v.kind != kindArray {
			return errAt(line, `extensions 的值必须是字符串数组（如 ["go", "py"]）`)
		}
		if len(v.list) == 0 {
			return errAt(line, "extensions（后缀白名单）不能是空数组：空白名单会排除所有文件（要「只要默认」就省略这个键）")
		}
		norm := make([]string, 0, len(v.list))
		for _, item := range v.list {
			// 规范化的是**写法**：`Go` / `.go` / `go` 是同一个后缀。
			// 语义(哪些后缀进白名单)完全按用户写的来，不做任何猜测。
			ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item.text)), ".")
			if ext == "" {
				return errAt(item.line, "后缀白名单里有空项：空后缀会匹配到没有后缀的文件（如 LICENSE）")
			}
			if strings.Contains(ext, "/") {
				return errAt(item.line, "后缀 %q 含 /：后缀是文件扩展名，路径匹配请用 exclude 规则（§2.2）", item.text)
			}
			norm = append(norm, ext)
		}
		cfg.extensions, cfg.hasExt = norm, true
		return nil

	case "exclude":
		if v.kind != kindArray {
			return errAt(line, `exclude 的值必须是字符串数组（如 ["gen/", "*.pb.go"]）`)
		}
		for _, item := range v.list {
			if err := validateExcludeRule(item.text); err != nil {
				return errAt(item.line, "%v", err)
			}
		}
		values := make([]string, 0, len(v.list))
		for _, item := range v.list {
			values = append(values, item.text)
		}
		cfg.exclude, cfg.hasExclude = values, true
		return nil

	case "preset":
		names, err := presetNames(v, line)
		if err != nil {
			return err
		}
		cfg.presets, cfg.hasPreset = names, true
		return nil
	}
	return nil // 不可达：coverageKeys 已穷尽上面的 case
}

// presetNames 接受 `preset = "vendor-libs"` 与 `preset = ["vendor-libs"]` 两种写法。
//
// 两种写法语义相同（都是"启用这些预设"），接受它们不是宽容模式：
// 名字不认识照样在下一行报错。
func presetNames(v tomlValue, line int) ([]string, error) {
	var names []string
	switch v.kind {
	case kindString:
		names = []string{v.str}
	case kindArray:
		if len(v.list) == 0 {
			return nil, errAt(line, "preset 不能是空数组（不启用预设请省略这个键）")
		}
		for _, item := range v.list {
			names = append(names, item.text)
		}
	default:
		return nil, errAt(line, "preset 的值必须是字符串或字符串数组（目前只有 vendor-libs）")
	}
	for _, name := range names {
		if _, ok := knownPresets[name]; !ok {
			return nil, errAt(line, "预设 %q 不认识（目前只有 vendor-libs，且默认不开；§9.1.1）", name)
		}
	}
	return names, nil
}

// ——— 极简 TOML 词法器 ———
//
// 它按"行 + 列"游标工作，因为**行号是错误信息的一部分**：每个报错点都必须
// 知道自己物理上在第几行。字符串与数组可以跨行（§2.2 的示例就是跨行数组）。

type tomlCursor struct {
	lines []string
	i     int // 当前行下标（0-based）
	col   int // 当前行内的字节位置
}

func newCursor(text string) *tomlCursor {
	text = strings.ReplaceAll(text, "\r\n", "\n") // CRLF 不该让行号错位
	return &tomlCursor{lines: strings.Split(text, "\n")}
}

func (c *tomlCursor) lineNo() int { return c.i + 1 }

func (c *tomlCursor) eof() bool { return c.i >= len(c.lines) }

func (c *tomlCursor) atLineEnd() bool {
	return c.i >= len(c.lines) || c.col >= len(c.lines[c.i])
}

func (c *tomlCursor) rest() string {
	if c.i >= len(c.lines) {
		return ""
	}
	return c.lines[c.i][c.col:]
}

func (c *tomlCursor) peek() byte { return c.lines[c.i][c.col] }

func (c *tomlCursor) skipSpaces() {
	for !c.atLineEnd() {
		if ch := c.peek(); ch == ' ' || ch == '\t' {
			c.col++
			continue
		}
		return
	}
}

func (c *tomlCursor) nextLine() {
	c.i++
	c.col = 0
}

// skipTrivia 跳过空行、只有空白的行、以及**行首**的整行注释。
func (c *tomlCursor) skipTrivia() {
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
func (c *tomlCursor) endOfLine(what string) error {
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
func (c *tomlCursor) parseKey() (string, error) {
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

// parseSection 读 `[name]`。
func (c *tomlCursor) parseSection() (string, error) {
	line := c.lineNo()
	c.col++ // 跳过 [
	c.skipSpaces()
	name, err := c.parseKey()
	if err != nil {
		return "", errAt(line, "段头缺少名字（形态是 [coverage]）")
	}
	c.skipSpaces()
	if c.atLineEnd() || c.peek() != ']' {
		return "", errAt(c.lineNo(), "段头 [%s 缺少 ]", name)
	}
	c.col++ // 跳过 ]
	return name, nil
}

// parseValue 读一个值：双引号字符串、整数、或字符串数组（可跨行）。
func (c *tomlCursor) parseValue(key string, line int) (tomlValue, error) {
	c.skipSpaces()
	if c.atLineEnd() {
		return tomlValue{}, errAt(line, "%s 缺少值（子集只支持双引号字符串、整数、字符串数组）", key)
	}
	switch c.peek() {
	case '"':
		s, err := c.parseString(key, c.lineNo())
		if err != nil {
			return tomlValue{}, err
		}
		return tomlValue{kind: kindString, str: s}, nil
	case '[':
		items, err := c.parseStringArray(key)
		if err != nil {
			return tomlValue{}, err
		}
		return tomlValue{kind: kindArray, list: items}, nil
	default:
		n, err := c.parseInteger(key, line)
		if err != nil {
			return tomlValue{}, err
		}
		return tomlValue{kind: kindInt, num: n}, nil
	}
}

// parseString 读一个双引号基本字符串（不跨行）。
//
// 只认 `\\` 与 `\"` 两个转义：别的转义（`\n`、`\t`、`\uXXXX`）在本配置里
// 没有任何用途，静默当成字面量会写出用户没打算写的规则，所以直接报错。
// 字符串里的 `#` 是普通字符（注释只在字符串外生效）。
func (c *tomlCursor) parseString(key string, line int) (string, error) {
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

// parseInteger 读一个十进制整数。
func (c *tomlCursor) parseInteger(key string, line int) (int64, error) {
	start := c.col
	for !c.atLineEnd() {
		ch := c.peek()
		if (ch >= '0' && ch <= '9') || ch == '+' || ch == '-' {
			c.col++
			continue
		}
		break
	}
	raw := c.lines[c.i][start:c.col]
	if raw == "" {
		return 0, errAt(line, "%s 的值无法识别：%q（子集只支持双引号字符串、整数、字符串数组）", key, c.rest())
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, errAt(line, "%s 的值 %q 不是合法整数", key, raw)
	}
	return n, nil
}

// parseStringArray 读字符串数组，允许跨行、允许尾逗号、允许行内注释。
//
// 每一项都记住自己的**物理行号**：跨行数组里 `"src/*.go"` 写在第 5 行时，
// 报错必须指向第 5 行，否则用户还是得自己数。
func (c *tomlCursor) parseStringArray(key string) ([]arrayItem, error) {
	openLine := c.lineNo()
	c.col++ // 跳过 [
	var items []arrayItem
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
		items = append(items, arrayItem{text: s, line: itemLine})

		c.skipSpaces()
		if c.atLineEnd() {
			continue // 逗号或 ] 可以在下一行
		}
		switch c.peek() {
		case ',':
			c.col++
		case ']':
			c.col++
			return items, nil
		default:
			return nil, errAt(c.lineNo(), "%s 的数组项之间缺少逗号", key)
		}
	}
}

// valueKind 是子集里的三种值类型。
type valueKind int

const (
	kindString valueKind = iota
	kindInt
	kindArray
)

// arrayItem 是数组里的一个字符串，附带它的物理行号（错误定位用）。
type arrayItem struct {
	text string
	line int
}

// tomlValue 是三种子集值之一。
type tomlValue struct {
	kind valueKind
	str  string
	num  int64
	list []arrayItem
}
