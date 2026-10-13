package entry

import (
	"strings"
	"testing"
)

// 本文件钉住 ARCHITECTURE §6 的显示宽度判据：**CJK 与全角标点算 2，其余算 1**，
// 以及冻结文档 §3.1 记下的已知限制（组合字符与 emoji 不做特殊处理，ponytail 记账）。
//
// 期望值全部是**手算字面量**：每个用例的注释里写明"哪几个字符算 2、哪几个算 1"，
// 不由被测实现反推（TESTING §1）。

func TestWidth_HandComputed(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
		why  string
	}{
		{"空串", "", 0, "0 个字符 → 0"},
		{"纯 ASCII 标识符", "issueTTL", 8, "8 个 ASCII 字母 ×1 = 8"},
		{"ASCII 标点", "a.b:c_d-e", 9, "9 个 ASCII 字符 ×1 = 9"},
		{
			"中文职责句", "管理登录会话", 12,
			"6 个 CJK 汉字 ×2 = 12",
		},
		{
			"中英混排", "管理 Redis 会话", 15,
			"管理 = 2 字 → 4；'Redis' = 5 个 ASCII → 5；两个空格 → 2；会话 = 2 字 → 4；合计 15",
		},
		{"全角逗号", "甲，乙", 6, "甲(2) + ，(2) + 乙(2) = 6"},
		{"全角句号", "甲。", 4, "甲(2) + 。(2) = 4"},
		{"全角括号", "（甲）", 6, "全角括号 ×2 + 甲(2) = 2+2+2 = 6"},
		{"半角括号", "(甲)", 4, "半角括号 ×1 + 甲(2) = 1+2+1 = 4"},
		{"中文顿号", "甲、乙", 6, "顿号 U+3001 全角 → 2"},
		{"中文引号", "「甲」", 6, "「」是 CJK 标点 → 各 2"},
		{"全角空格", "甲　乙", 6, "U+3000 是 CJK 标点 → 2"},
		{"CJK 扩展 A", "\u3400", 2, "U+3400 属 CJK 统一表意文字扩展 A → 2"},
		{"CJK 兼容表意", "\uf900", 2, "U+F900 属 CJK 兼容表意文字 → 2"},
		{"日文平假名", "あ", 2, "平假名 U+3042 属 CJK 范围 → 2"},
		{"韩文谚文", "한", 2, "谚文 U+1112 属 CJK 范围 → 2"},
		{"半角片假名", "ｱ", 1, "半角片假名 U+FF71 在 FF61–FF9F，**明确是半角** → 1"},
		{"西里尔字母", "д", 1, "非 CJK → 1"},
		{"emoji", "🙂", 1, "已知限制：emoji 不做特殊处理 → 1（冻结文档 §3.1）"},
		{"组合字符", "e\u0301", 2, "已知限制：不折叠组合字符 → 基础字母 1 + 组合记号 1 = 2（冻结文档 §3.1）"},
		{"换行也计数", "甲\n乙", 5, "甲(2) + \\n(1) + 乙(2) = 5"},
		{
			"§5.3 的 F 示例句",
			"管理登录会话的签发与校验，是 auth 层唯一的会话入口",
			50,
			"全句 28 个字符：22 个 CJK（22×2 = 44）+" +
				"6 个 ASCII（' auth ' → 3 空格 + 'auth' 4 = 7）；44+7 = 51？" +
				"——逐字符重数：22×2 = 44，空格 2 个（auth 两侧）+ 'auth' 4 = 6；44+6 = **50**",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Width(tc.in); got != tc.want {
				t.Fatalf("Width(%q) = %d，want %d（%s）", tc.in, got, tc.want, tc.why)
			}
		})
	}
}

// TestWidth_HalfwidthPunctIsOne 单独钉住"半角标点算 1"这一族：
// §6 的判据是"CJK 与全角标点算 2、其余 1"，而全角标点恰恰**不是**一段连续码位——
// 半角片假名区（FF61–FF9F）夹在中间，整段按"≥U+FF00 就算 2"实现会让
// `ｱ` `｡` `､` 这些半角标点被算成 2。这条测试就是那个边界。
func TestWidth_HalfwidthPunctIsOne(t *testing.T) {
	halfwidth := []struct {
		r    rune
		name string
	}{
		{'｡', "半角句号 U+FF61"},
		{'､', "半角顿号 U+FF64"},
		{'･', "半角中点 U+FF65"},
		{'ｱ', "半角片假名 A U+FF71"},
		{'ﾟ', "半角半浊点 U+FF9F"},
	}
	for _, tc := range halfwidth {
		t.Run(tc.name, func(t *testing.T) {
			if got := Width(string(tc.r)); got != 1 {
				t.Fatalf("Width(%q) = %d，want 1（%s 是半角）", tc.r, got, tc.name)
			}
		})
	}
}

// TestWidth_LengthBudgetIsDisplayWidthNotRuneCount 是**规格要挡住的那个误读**：
// §10.2 判定"可复现的 prompt 缺陷"就是模型把"40 字"理解成 40 个字符。
// 这条把两者分开：同一句话按显示宽度算 46、按字符数算 24。
func TestWidth_LengthBudgetIsDisplayWidthNotRuneCount(t *testing.T) {
	s := "管理登录会话的签发与校验，是 auth 层唯一的会话入口"
	if got, want := Width(s), 50; got != want {
		t.Fatalf("Width(%q) = %d，want %d", s, got, want)
	}
	if got := len([]rune(s)); got >= Width(s) {
		t.Fatalf("字符数 %d 必须小于显示宽度 %d，否则这条测试没有区分力", got, Width(s))
	}
}

// TestWidth_Additive 是宽度的**定义**性质：逐字符相加等于整串值。
// 期望值来自定义本身（Width(s) = Σ Width(rune)），不是实现细节。
func TestWidth_Additive(t *testing.T) {
	parts := []string{"甲", "a", "，", " ", "🙂", "\n", "한", "ｱ"}
	total := 0
	for _, p := range parts {
		total += Width(p)
	}
	if got := Width(strings.Join(parts, "")); got != total {
		t.Fatalf("逐字符相加 %d ≠ 整串 %d", total, got)
	}
}
