package entry

import (
	"reflect"
	"strings"
	"testing"
)

// 本文件钉住冻结文档 §3.1 的 Parse 语义：
//   - 只认行首（可带 `-`/`*`/空格前缀）的 `F:` / `S:`
//   - `S: NONE` 不分大小写 → 空列表
//   - `F:` 行缺失或为空 → error（整文件失败的那一类）
//   - 忽略代码块围栏与解释性文字
//
// 期望值全部来自规格文本的**字面读法**（ARCHITECTURE §5.3 的输出格式 +
// 冻结文档 §3.1 的语义清单），不是从实现反推。

// TestParse_SpecFormat 用 §5.3 的规范输出（原型 prompt 要求的严格格式）作为输入。
func TestParse_SpecFormat(t *testing.T) {
	text := "F: 管理登录会话的签发与校验\n" +
		"S: 会话 TTL 必须 ≤ token 自身 exp @issueTTL\n" +
		"S: key 前缀改动会影响登出逻辑 @keyPrefix\n"

	d, err := Parse(text)
	if err != nil {
		t.Fatalf("Parse 报错：%v", err)
	}
	if d.F != "管理登录会话的签发与校验" {
		t.Fatalf("F = %q，want %q（不含 \"F:\" 前缀，§3.1）",
			d.F, "管理登录会话的签发与校验")
	}
	want := []string{
		"会话 TTL 必须 ≤ token 自身 exp @issueTTL",
		"key 前缀改动会影响登出逻辑 @keyPrefix",
	}
	if !reflect.DeepEqual(d.S, want) {
		t.Fatalf("S = %q，want %q（不含 \"S:\" 前缀，含锚点部分）", d.S, want)
	}
}

// TestParse_SNoneCaseInsensitive 钉住 `S: NONE` 的大小写不敏感（§3.1 语义）。
// 取值来自 §5.3 的 prompt 原文"没有就写 S: NONE"。
func TestParse_SNoneCaseInsensitive(t *testing.T) {
	for _, variant := range []string{
		"S: NONE", "S: none", "S: None", "s: NONE", "S:  none ", "S: NONE\r",
	} {
		t.Run(variant, func(t *testing.T) {
			d, err := Parse("F: 一句话职责\n" + variant + "\n")
			if err != nil {
				t.Fatalf("Parse 报错：%v", err)
			}
			if len(d.S) != 0 {
				t.Fatalf("S: NONE（%q）应给空列表，实际 %q", variant, d.S)
			}
		})
	}
}

// TestParse_IgnoresFencesAndProse 钉住"忽略代码块围栏与解释性文字"（§3.1）。
//
// 输入形状照抄模型最常见的越界输出：先解释、再包一层 ```、再复述格式要求。
// 只有行首的 F:/S: 能被认出来——`- S:` 也是行首（可带 `-`/`*`/空格前缀）。
func TestParse_IgnoresFencesAndProse(t *testing.T) {
	text := "下面是这个文件的索引条目：\n" +
		"```\n" +
		"F: 封装 Redis 连接池与键前缀约定\n" +
		"- S: 前缀必须带环境名 @keyPrefix\n" +
		"```\n" +
		"解释：我把 S 写成了一条，因为只找到一条有增量的约束。\n" +
		"格式要求是 F: <职责> / S: <约束> @<标识符>。\n"

	d, err := Parse(text)
	if err != nil {
		t.Fatalf("Parse 报错：%v", err)
	}
	if d.F != "封装 Redis 连接池与键前缀约定" {
		t.Fatalf("F = %q", d.F)
	}
	want := []string{"前缀必须带环境名 @keyPrefix"}
	if !reflect.DeepEqual(d.S, want) {
		t.Fatalf("S = %q，want %q", d.S, want)
	}
}

// TestParse_ListPrefixes 钉住冻结文档 §3.1 那句"只认行首（可带 `-`/`*`/空格前缀）"。
func TestParse_ListPrefixes(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{"无前缀", "F: 甲"},
		{"双减号", "- F: 甲"},
		{"双减号加空格", "  -  F: 甲"},
		{"星号", "* F: 甲"},
		{"制表符", "\tF: 甲"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := Parse(tc.line + "\n")
			if err != nil {
				t.Fatalf("Parse(%q) 报错：%v", tc.line, err)
			}
			if d.F != "甲" {
				t.Fatalf("F = %q，want %q", d.F, "甲")
			}
		})
	}
}

// TestParse_MissingF 钉住"F 缺失或为空 → error"（§3.1）。
// 这是"整文件失败"那一类，不是"丢弃一条 S"。
func TestParse_MissingF(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"完全空", ""},
		{"只有解释文字", "这个文件是一个 Redis 封装。\n"},
		{"只有 S", "S: 前缀必须带环境名 @keyPrefix\n"},
		{"S: NONE 但无 F", "S: NONE\n"},
		{"F 行存在但为空", "F:\nS: NONE\n"},
		{"F 行只有空格", "F:    \nS: NONE\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.text)
			if err == nil {
				t.Fatalf("Parse(%q) 应报错（F 缺失/为空 → 整文件失败）", tc.text)
			}
		})
	}
}

// TestParse_FWithoutS 钉住"S 段可缺省"：§5.3 说"没有就写 S: NONE"，
// 但输出缺 S 段本身不该让整文件失败——缺失 S 与 `S: NONE` 的结论相同（空列表）。
// ⚠️ 这是一处**规格未明说**的读法，已记入报告的歧义项。
func TestParse_FWithoutS(t *testing.T) {
	d, err := Parse("F: 封装 Redis 连接池\n")
	if err != nil {
		t.Fatalf("Parse 报错：%v", err)
	}
	if d.F != "封装 Redis 连接池" || len(d.S) != 0 {
		t.Fatalf("Draft = %+v，want F=封装 Redis 连接池 且 S 为空", d)
	}
}

// TestParse_OnlyLeadingColon 钉住"只认行首"：行内出现的 `F:` / `S:` 不算。
// 反例取自模型最常见的越界形态——把格式要求原文抄进输出。
func TestParse_OnlyLeadingColon(t *testing.T) {
	text := "格式要求是 F: <职责> 且 S: <约束> @<标识符>。\n" +
		"F: 真正的职责\n"
	d, err := Parse(text)
	if err != nil {
		t.Fatalf("Parse 报错：%v", err)
	}
	if d.F != "真正的职责" {
		t.Fatalf("F = %q，want %q（行内的 \"F:\" 不得被认成字段）", d.F, "真正的职责")
	}
	if len(d.S) != 0 {
		t.Fatalf("行内的 \"S:...\" 不得被认成 S 行，实际 %q", d.S)
	}
}

// TestParse_CRLF 钉住 Windows 行尾不给字段带尾随 \r。
func TestParse_CRLF(t *testing.T) {
	d, err := Parse("F: 封装 Redis 连接池\r\nS: 前缀必须带环境名 @keyPrefix\r\n")
	if err != nil {
		t.Fatalf("Parse 报错：%v", err)
	}
	if d.F != "封装 Redis 连接池" {
		t.Fatalf("F = %q 带上了 \\r", d.F)
	}
	if len(d.S) != 1 || d.S[0] != "前缀必须带环境名 @keyPrefix" {
		t.Fatalf("S = %q 带上了 \\r", d.S)
	}
}

// TestParse_DuplicateFLines 钉住**规格未定义**的那一支的读法：多行 F 拼接而不是丢弃。
// 依据："不许静默丢内容"——把第二行悄悄扔掉会让 `F` 变成一句话的随机前缀
// （取决于模型把哪句放前），而拼接至少是确定的、可解释的。已记入报告的歧义项。
func TestParse_DuplicateFLines(t *testing.T) {
	d, err := Parse("F: 前半句\nF: 后半句\n")
	if err != nil {
		t.Fatalf("Parse 报错：%v", err)
	}
	if want := "前半句 后半句"; d.F != want {
		t.Fatalf("F = %q，want %q（多行 F 拼接，不静默丢内容）", d.F, want)
	}
}

// TestParse_ErrorsAreNonNilAndDescriptive 钉住错误**不吞**且能看出是 F 缺失。
func TestParse_ErrorsAreNonNilAndDescriptive(t *testing.T) {
	_, err := Parse("S: NONE\n")
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), "F") {
		t.Fatalf("错误信息应提到 F（便于归因）：%v", err)
	}
	// 冻结签名只说"→ error"，不定义哨兵值；这里不断言具体文本，
	// 只断言"非 nil 且提到 F"——避免把文案焊进测试。
}
