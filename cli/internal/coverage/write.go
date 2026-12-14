package coverage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/HosheaLi/idx/internal/tomlx"
)

// 本文件是 `.idx.toml` 的**写入侧**：只改 `[coverage]` 的 `extensions` 一项，
// 其余字节逐字保留（注释、行距、其他键都不动）。
//
// 为什么不是"整份重写"：`.idx.toml` 随项目入库，用户会在里面写注释解释为什么
// 排除某个目录；把整份文件序列化一遍会把那些注释吃光。面板的"文件类型"选择器
// 只需要改一个键，就只动一个键。
//
// 为什么不在插件（JS）里拼 TOML：规则解析与规范化只能有一份（M2 §3.3 的理由），
// 且写入前后都必须过 coverage.LoadRules 的同一套校验——两处实现必然漂移。
//
// 已知边界（如实记账）：
//   - 值内部的注释（多行数组里夹的 `# …`）会被替换掉——被替换的正是这个键，
//     不存在"保留数组内注释"的位置；
//   - 文件是符号链接时写入链接目标，不替换链接本身；
//   - 并发写不设文件锁：调用方（CLI / 插件）自己保证同一个项目只写一次。

// WriteExtensions 把后缀白名单**整体**写进 `<root>/.idx.toml`，返回写入前后的
// 生效规则（before 来自写前读取，after 来自写后复核）。
//
// 语义与 §2.2 一致：`extensions` 是整体替换——传进来的切片就是最终白名单，
// 不是"追加"。文件不存在时创建；已存在时原地替换 `extensions` 的值，
// 其他键与注释逐字保留。
//
// 错误都是**用户可操作**的：非法后缀、配置文件语法错、写盘失败。调用方据此
// exit 2，并把原文打给用户。
func WriteExtensions(root string, exts []string) (before, after Rules, err error) {
	norm, err := normalizeExtensions(exts)
	if err != nil {
		return Rules{}, Rules{}, err
	}

	before, err = LoadRules(root)
	if err != nil {
		return Rules{}, Rules{}, err
	}
	// 先在内存里构造候选规则并过同一套校验，避免把一个 `Validate` 不通过的
	// 值写进文件（写盘前失败比写出一个下次命令才报错的文件好）。
	candidate := before
	candidate.Extensions = norm
	if err := candidate.Validate(); err != nil {
		return Rules{}, Rules{}, err
	}

	path := filepath.Join(root, ConfigFileName)
	raw, readErr := os.ReadFile(path)
	text := ""
	switch {
	case readErr == nil:
		text = string(raw)
	case errors.Is(readErr, fs.ErrNotExist):
		text = ""
	default:
		return Rules{}, Rules{}, fmt.Errorf("读取 %s 失败：%w", path, readErr)
	}

	next, err := spliceExtensions(text, norm)
	if err != nil {
		return Rules{}, Rules{}, fmt.Errorf("%s:%w", path, err)
	}
	if err := writeFileAtomic(path, []byte(next)); err != nil {
		return Rules{}, Rules{}, fmt.Errorf("写入 %s 失败：%w", path, err)
	}

	after, err = LoadRules(root)
	if err != nil {
		// 写出去的东西自己解析不了：这是实现错误，不该让用户按普通配置错误处理。
		return Rules{}, Rules{}, fmt.Errorf("写入 %s 后复核失败（这次写入可能有误，请检查该文件）：%w", path, err)
	}
	return before, after, nil
}

// normalizeExtensions 规范化并校验用户给的后缀列表：小写、不带点、去重、排序。
//
// 排序是为**稳定**：同一组后缀无论用户以什么顺序勾选，写出来的文件逐字节相同
// （cov 会自行排序，但文件 diff 不该随勾选顺序抖动）。
//
// 校验规则与 `.idx.toml` 的领域校验同源（§2.2）：空后缀、含 `/`、含 `.` 一律拒绝。
func normalizeExtensions(exts []string) ([]string, error) {
	seen := make(map[string]struct{}, len(exts))
	out := make([]string, 0, len(exts))
	for _, raw := range exts {
		ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), ".")
		switch {
		case ext == "":
			return nil, fmt.Errorf("后缀不能为空：空后缀会匹配到没有后缀的文件（如 LICENSE）")
		case strings.ContainsAny(ext, " \t\r\n"):
			return nil, fmt.Errorf("后缀 %q 含空白字符", raw)
		case strings.Contains(ext, "/"):
			return nil, fmt.Errorf("后缀 %q 含 /：后缀是文件扩展名，路径匹配请用 exclude 规则", raw)
		case strings.Contains(ext, "."):
			return nil, fmt.Errorf("后缀 %q 里还有多余的点：后缀是扩展名，例如 vue 而不是 a.b（§2.2）", raw)
		}
		if _, ok := seen[ext]; ok {
			continue
		}
		seen[ext] = struct{}{}
		out = append(out, ext)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("后缀白名单不能为空：空白名单会排除所有文件（要「只要默认」就删掉这个键）")
	}
	sort.Strings(out)
	return out, nil
}

// spliceExtensions 在原文里替换（或插入）`extensions` 的值，其余字节不动。
//
// 三种形态：
//
//	已有 extensions 键   → 只替换它的数组字面量（值后的行内注释照旧）
//	有 [coverage] 段头    → 紧跟段头插入一行（多行时跟在后面）
//	两者都没有            → 追加一段 [coverage]
func spliceExtensions(text string, exts []string) (string, error) {
	value := formatValue(exts)
	// CRLF 文件里插入的内容也用 CRLF，别在同一个文件里混两种行尾。
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
		value = strings.ReplaceAll(value, "\n", eol)
	}
	if strings.TrimSpace(text) == "" {
		return "[coverage]" + eol + "extensions = " + value + eol, nil
	}

	doc, err := tomlx.Parse(text)
	if err != nil {
		return "", err
	}

	// 已有键：定位值区间并替换。
	for _, it := range doc.Items {
		if it.Section != sectionCoverage || it.Key != "extensions" {
			continue
		}
		start, end, err := valueSpan(text, it)
		if err != nil {
			return "", err
		}
		return text[:start] + value + text[end:], nil
	}

	// 没有键：插到 [coverage] 段头之后。
	lineStarts := lineOffsets(text)
	for _, sec := range doc.Sections {
		if sec.Array || sec.Name != sectionCoverage {
			continue
		}
		at := lineEnd(text, lineStarts, sec.Line)
		// 段头行若没有换行（文件末尾），先补一个，保证新键独占一行。
		prefix := text[:at]
		if !strings.HasSuffix(prefix, "\n") {
			prefix += eol
		}
		return prefix + "extensions = " + value + eol + text[at:], nil
	}

	// 连段都没有：追加。
	if !strings.HasSuffix(text, "\n") {
		text += eol
	}
	return text + eol + "[" + sectionCoverage + "]" + eol + "extensions = " + value + eol, nil
}

// valueSpan 返回 `extensions = [ … ]` 里数组字面量的 [start, end) 字节区间。
//
// 不能用 Item.Line 直接切：数组可以跨行、字符串里可以有 `]`、`#`。
// 这里从键所在行的 `=` 之后开始，按 TOML 子集的词法扫到配对的 `]`。
// tomlx 已经保证这个键的值是字符串数组，所以起点必然是 `[`。
func valueSpan(text string, it tomlx.Item) (int, int, error) {
	starts := lineOffsets(text)
	if it.Line < 1 || it.Line > len(starts) {
		return 0, 0, fmt.Errorf("内部错误：键 %s 的行号 %d 越界", it.Key, it.Line)
	}
	lineStart := starts[it.Line-1]
	lineEndAt := lineEnd(text, starts, it.Line)
	line := text[lineStart:lineEndAt]

	eq := strings.IndexByte(line, '=')
	if eq < 0 {
		return 0, 0, fmt.Errorf("%d: 内部错误：键 %s 所在行没有 =", it.Line, it.Key)
	}
	start := lineStart + eq + 1
	for start < len(text) && (text[start] == ' ' || text[start] == '\t') {
		start++
	}
	if start >= len(text) || text[start] != '[' {
		return 0, 0, fmt.Errorf("%d: 内部错误：%s 的值不是字符串数组", it.Line, it.Key)
	}

	depth := 0
	inString := false
	escaped := false
	inComment := false
	for i := start; i < len(text); i++ {
		c := text[i]
		if inComment {
			if c == '\n' {
				inComment = false
			}
			continue
		}
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '#':
			inComment = true
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return start, i + 1, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("%d: %s 的数组没有闭合的 ]", it.Line, it.Key)
}

// lineOffsets 返回每行首字节的下标（第 n 行 → offsets[n-1]）。
//
// 与 tomlx 同口径：按 `\n` 切行；CR 留在行尾，不影响行号。
func lineOffsets(text string) []int {
	offsets := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			offsets = append(offsets, i+1)
		}
	}
	return offsets
}

// lineEnd 返回第 line 行（1-based）结束处的下标（含换行符，若存在）。
func lineEnd(text string, starts []int, line int) int {
	if line < 1 || line > len(starts) {
		return len(text)
	}
	if line < len(starts) {
		return starts[line] // 下一行行首 = 本行换行符之后
	}
	return len(text)
}

// formatValue 把后缀列表渲染成数组字面量 `[...]`（短则单行，长则一项一行）。
//
// 多行形态是刻意的：一项一行让 git diff 只显示真正增删的那几项。
// 写法用尾逗号（TOML 子集允许），与手写配置的习惯一致。
func formatValue(exts []string) string {
	one := "[" + strings.Join(quoteAll(exts), ", ") + "]"
	if len(one) <= 80 {
		return one
	}
	var b strings.Builder
	b.WriteString("[\n")
	for _, ext := range exts {
		b.WriteString("  ")
		b.WriteString(strconv.Quote(ext))
		b.WriteString(",\n")
	}
	b.WriteString("]")
	return b.String()
}

// quoteAll 对每个后缀做双引号转义（后缀只允许常规字符，这里仍走标准转义，
// 避免将来放宽字符集时写出非法 TOML）。
func quoteAll(exts []string) []string {
	out := make([]string, len(exts))
	for i, ext := range exts {
		out[i] = strconv.Quote(ext)
	}
	return out
}

// writeFileAtomic 先写同目录临时文件再 rename：中途失败不会留下半份配置
// （半份 `.idx.toml` 会让之后每次 `idx status` 都 exit 2）。
//
// 保留原文件的权限位；文件是符号链接时写链接目标（见文件头注释）。
func writeFileAtomic(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if target, terr := filepath.EvalSymlinks(path); terr == nil {
			path = target
		}
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}
