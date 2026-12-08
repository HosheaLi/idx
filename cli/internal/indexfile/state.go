package indexfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 本文件是两个状态文件（都在 <状态目录> 下，ARCHITECTURE §2）：
//
//	rejected.tsv  闸门丢弃的记录：`<时间>\t<文件>\t<闸门>\t<原文>`（§6）
//	retired.tsv   退役（= 待裁决）的 S 约束：`<时间>\t<文件>\t<原因>\t<原文>`（D27）
//
// **转义规则（本包自己定义，读端对称反转义）**：四个字段里的
// `\` `TAB` `LF` `CR` 分别写成 `\\` `\t` `\n` `\r`，其余字节原样。
// 于是**一条记录恒占一行、恒四列**，`ReadRejected`/`ReadRetired` 的
// "列数不符 → error"这条判据就只会在文件真被改坏时触发，而不会被记录内容本身触发
// （原文里出现 TAB 或换行恰恰是最常见的：闸门记录的是模型产出的原文）。
// 写入端只产生这四种转义，读端遇到别的转义序列或孤立的反斜杠 → error。
//
// 时间只写在这里，**绝不进 INDEX.md**（§4.1 第 2 条：写运行时刻会让每次重跑都变字节，
// 实测导致无限提交循环）。

const (
	rejectedName = "rejected.tsv"
	retiredName  = "retired.tsv"
)

// Rejected 是闸门丢弃记录（`<时间>\t<文件>\t<闸门>\t<原文>`，§6）。
//
// 闸门列以 "F" 开头表示整文件失败（阻塞写标记，D28），以 "S"/"G" 开头表示单条丢弃：
// 取值是 `G1` `G2` `G3` `S3:长度` `S4:条数`（单条丢弃）与 `F3:非中文`、`F:格式`（整文件失败，D23/D28）。
// 本包只做存取，不解释闸门列——分流是调用方（cmd / drift）的事。
type Rejected struct {
	Time time.Time
	Path string
	Gate string
	Text string
}

// Retired 是退役（= 待裁决）的 S 约束（D27，`<时间>\t<文件>\t<原因>\t<原文>`）。
//
// 它与 §7.3 的"待裁决队列"是同一批记录，所以不做第二个文件（D27）。
type Retired struct {
	Time   time.Time
	Path   string
	Reason string // 当前只有 "锚点消失"
	Text   string
}

// AppendRejected 追加一条闸门丢弃记录（O_APPEND，父目录 0700，文件 0600，不改已有行）。
func AppendRejected(stateDir string, r Rejected) error {
	return appendStateLine(stateDir, rejectedName, [4]string{
		r.Time.Format(time.RFC3339), r.Path, r.Gate, r.Text,
	})
}

// AppendRetired 追加一条退役记录（O_APPEND，父目录 0700，文件 0600，不改已有行）。
func AppendRetired(stateDir string, r Retired) error {
	return appendStateLine(stateDir, retiredName, [4]string{
		r.Time.Format(time.RFC3339), r.Path, r.Reason, r.Text,
	})
}

// ReadRejected 读回全部记录（文件顺序）；文件不存在 → (nil, nil)（不是错误）。
// 列数不符 / 时间不是 RFC3339 / 未知转义 → error（让"文件被改坏"可见，而不是静默少几条）。
func ReadRejected(stateDir string) ([]Rejected, error) {
	lines, err := readStateLines(stateDir, rejectedName)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, nil
	}
	out := make([]Rejected, 0, len(lines))
	for _, l := range lines {
		ts, err := parseStateTime(stateDir, rejectedName, l)
		if err != nil {
			return nil, err
		}
		out = append(out, Rejected{Time: ts, Path: l.cols[1], Gate: l.cols[2], Text: l.cols[3]})
	}
	return out, nil
}

// ReadRetired 读回全部记录；语义与 ReadRejected 完全一致（同一套格式与判据）。
func ReadRetired(stateDir string) ([]Retired, error) {
	lines, err := readStateLines(stateDir, retiredName)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, nil
	}
	out := make([]Retired, 0, len(lines))
	for _, l := range lines {
		ts, err := parseStateTime(stateDir, retiredName, l)
		if err != nil {
			return nil, err
		}
		out = append(out, Retired{Time: ts, Path: l.cols[1], Reason: l.cols[2], Text: l.cols[3]})
	}
	return out, nil
}

// stateLine 是一条读出来的记录：原始行号（报错定位用）+ 四个已反转义的字段。
type stateLine struct {
	num  int
	cols [4]string
}

// appendWrite 是 `(*os.File).WriteString` 的**测试插入点**。
//
// 为什么需要它：普通文件上的写失败没法可移植地构造（Linux 有 /dev/full，macOS 没有；
// 用 mount 造只读文件系统更不行），而"记录没写进去"是绝不能吞的错误——
// 吞掉它等于把"这次丢弃没被记下来"变成静默数据丢失（I3：无静默丢失）。
// 测试把它换成必然失败的实现，用完了立刻恢复（见 state_test.go）。
var appendWrite = func(f *os.File, s string) (int, error) { return f.WriteString(s) }

// appendStateLine 是两种记录的公共追加路径：序列化成一行，O_APPEND 写下去。
func appendStateLine(stateDir, name string, fields [4]string) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("创建状态目录 %s 失败: %w", stateDir, err)
	}
	path := filepath.Join(stateDir, name)

	// O_APPEND 是"不改已有行"的唯一实现方式（无需读改写，也不会与并发追加互相覆盖）。
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("打开状态文件 %s 失败: %w", path, err)
	}
	// 忽略 Close 错误：这是一行日志式追加，Close 失败没有可执行的补救动作；
	// 真正的写入失败在下面单独上报（不吞掉"记录没写进去"这种情况）。
	defer func() { _ = f.Close() }()

	var b strings.Builder
	for i, s := range fields {
		if i > 0 {
			b.WriteByte('\t')
		}
		b.WriteString(escapeField(s))
	}
	b.WriteByte('\n')
	if _, err := appendWrite(f, b.String()); err != nil {
		return fmt.Errorf("追加状态文件 %s 失败: %w", path, err)
	}
	return nil
}

// readStateLines 读出一个状态文件的全部记录。
//
// 空行跳过（行尾换行与手工编辑留下的空行都不是记录）、行尾的一个 `\r` 视为行尾噪声；
// 其余任何形状异常都报错，绝不静默丢记录。
func readStateLines(stateDir, name string) ([]stateLine, error) {
	path := filepath.Join(stateDir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		// 文件不存在 = "从来没被丢弃过"，是正常状态而不是错误（与 localcfg 的
		// "没配过模型"同构：没记录与读不出来是两回事）。
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取状态文件 %s 失败: %w", path, err)
	}

	var out []stateLine
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 4 {
			return nil, fmt.Errorf(
				"状态文件 %s 第 %d 行有 %d 列，期望 4 列（文件被改坏？）", path, i+1, len(cols))
		}
		rec := stateLine{num: i + 1}
		for j, col := range cols {
			v, err := unescapeField(col)
			if err != nil {
				return nil, fmt.Errorf("状态文件 %s 第 %d 行第 %d 列: %w", path, i+1, j+1, err)
			}
			rec.cols[j] = v
		}
		out = append(out, rec)
	}
	return out, nil
}

// parseStateTime 解析第一条（时间）列，报错带文件与行号。
func parseStateTime(stateDir, name string, l stateLine) (time.Time, error) {
	ts, err := time.Parse(time.RFC3339, l.cols[0])
	if err != nil {
		return time.Time{}, fmt.Errorf(
			"状态文件 %s 第 %d 行的时间 %q 不是 RFC3339 格式: %w",
			filepath.Join(stateDir, name), l.num, l.cols[0], err)
	}
	return ts, nil
}

// fieldEscaper 是写入端的转义表。顺序（先 `\`）是承重的：
// Replacer 对输入一遍扫描，先把每个反斜杠变成两个，后续替换产生的反斜杠不再被重扫。
var fieldEscaper = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

// escapeField 把字段转义成"不含分隔符、不含换行"的形式（规则见本文件顶部注释）。
func escapeField(s string) string {
	return fieldEscaper.Replace(s)
}

// unescapeField 是 escapeField 的逆运算。
//
// 只认写入端会产生的四种转义；别的形态（`\q`、孤立的反斜杠结尾）一律报错——
// 静默把 `\q` 当字面量会掩盖"文件被人工改坏"，那正是列数判据要防的事。
func unescapeField(s string) (string, error) {
	if !strings.ContainsRune(s, '\\') {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return "", errors.New("字段以孤立的反斜杠结尾")
		}
		switch s[i] {
		case '\\':
			b.WriteByte('\\')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		default:
			return "", fmt.Errorf("未知的转义序列 \\%c", s[i])
		}
	}
	return b.String(), nil
}
