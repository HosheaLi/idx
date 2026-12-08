package coverage

import (
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// specDefaultBlock 是从 ARCHITECTURE §2.2「内置默认集必须逐行列全」的代码块
// **逐字抄下来**的规格文本（27 项，含 `ext:go`）。
//
// 它是本文件所有断言的**独立事实源**：期望值来自规格文本，而不是
// "用被测实现算一遍再拿结果当期望"——后者构造上永远通过（TESTING §1）。
//
// 该块 2026-10-13 由 Lead 修正过：原块漏列 `ext:go`，与 §2.2 的 .idx.toml 示例、
// §9.1 后缀白名单、PRD R10 的 `.go` 验收三处矛盾（按原块实现会把整个 Go 项目
// 判为"后缀非白名单"）。逐行比对这条测试就是为挡住下一次漏列而写的。
const specDefaultBlock = `
ext:c  ext:cpp  ext:css  ext:ftl  ext:go  ext:h  ext:html  ext:java  ext:js  ext:json
ext:jsp  ext:jsx  ext:kt  ext:md  ext:properties  ext:py  ext:rb  ext:rs
ext:scss  ext:sql  ext:swift  ext:toml  ext:ts  ext:tsx  ext:xml  ext:yaml  ext:yml
max:262144
rule:*.min.css   rule:*.min.js
rule:.claude/    rule:.cursor/   rule:.dart_tool/   rule:.git/    rule:.hg/
rule:.qoder/    rule:.svn/         rule:<state-dir>/
rule:DerivedData/
rule:bower_components/  rule:build/  rule:dist/  rule:node_modules/
rule:target/  rule:third_party/  rule:vendor/
root:.idx.toml  root:INDEX.md
`

// specFingerprint 是 specDefaultBlock 的 sha256 前 12 位。
//
// 独立算出（不是被测实现产出）：
//
//	awk '/^ext:c  ext:cpp/,/^root:/' ARCHITECTURE.md \
//	  | tr -s ' ' '\n' | sed '/^$/d' | sort -u \
//	  | shasum -a 256 | cut -c1-12
//	→ bb49fb7394d2（48 行）
//
// 2026-10-15（M5 的 G3）：`rule:INDEX.md` / `rule:.idx.toml` 改成根锚定的
// `root:INDEX.md` / `root:.idx.toml`——基名 glob 匹配任意深度，会误杀别的仓库的
// `docs/INDEX.md`。指纹随之变化（44f7… → bb49fb7394d2 是本轮唯一一次**有意**的变更）。
const specFingerprint = "bb49fb7394d2"

// specLines 把规格文本切成规范化行（空白分隔、字典序）。
func specLines() []string {
	lines := strings.Fields(specDefaultBlock)
	sort.Strings(lines)
	return lines
}

// TestDefaultRules_MatchesSpecLineByLine 钉住"内置默认集必须逐行列全"：
// 少一行或多一行都会让两个实现者算出不同的指纹（§2.2）。
func TestDefaultRules_MatchesSpecLineByLine(t *testing.T) {
	got := canonicalLines(DefaultRules())
	want := specLines()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("内置默认规则与 ARCHITECTURE §2.2 代码块不一致\n got %d 行: %q\nwant %d 行: %q",
			len(got), got, len(want), want)
	}
}

// TestFingerprint_MatchesSpecLiteral 是**端到端口径**断言：
// 内置默认集的指纹必须等于规格代码块独立算出的字面量。
//
// 这条测试是"内置默认集没被改动"的最终防线——上面那条比对逐个 token，
// 这条比对最终 12 位十六进制，任何规范化算法（排序/去重/结尾换行）的偏差
// 都会在这里现形。
func TestFingerprint_MatchesSpecLiteral(t *testing.T) {
	if got := DefaultRules().Fingerprint(); got != specFingerprint {
		t.Fatalf("DefaultRules().Fingerprint() = %q, want %q（规格代码块的独立算值）", got, specFingerprint)
	}
	if !isLowerHex12(DefaultRules().Fingerprint()) {
		t.Fatalf("指纹必须形如 12 位小写十六进制")
	}
}

// isLowerHex12 报告 s 是否是 12 位小写十六进制（cov 的形状，§2.2）。
func isLowerHex12(s string) bool {
	if len(s) != 12 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// TestFingerprint_OrderAndDuplicateInsensitive 钉住"字典序排序去重"：
// 同一套规则换顺序、带重复项，必须算出同一个指纹（否则两次 sync 会把
// 同一个项目判成 OVERDUE —— I7′ 要求任何副本上都能独立重算）。
func TestFingerprint_OrderAndDuplicateInsensitive(t *testing.T) {
	base := DefaultRules()

	shuffled := base
	shuffled.Extensions = reverseStrings(append(append([]string{}, base.Extensions...), base.Extensions[0]))
	shuffled.Exclude = reverseStrings(append(append([]string{}, base.Exclude...), base.Exclude[0]))
	shuffled.Presets = nil

	if got, want := shuffled.Fingerprint(), base.Fingerprint(); got != want {
		t.Fatalf("顺序/重复项改变了指纹：got %q, want %q", got, want)
	}

	// 规范化行本身必须已排序去重（否则指纹虽然相同，输出的规则行不可比对）。
	lines := canonicalLines(shuffled)
	if !sort.StringsAreSorted(lines) {
		t.Fatalf("规范化行未排序：%q", lines)
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == lines[i-1] {
			t.Fatalf("规范化行未去重：%q 出现两次", lines[i])
		}
	}
}

// TestFingerprint_ChangesWithEachDimension 钉住"改了规则就一定变"：
// cov 是 OVERDUE 的判据，漏掉任一维度都会让规则变更不可检出（§2.2）。
func TestFingerprint_ChangesWithEachDimension(t *testing.T) {
	base := DefaultRules()

	cases := []struct {
		name   string
		mutate func(r *Rules)
	}{
		{"改一条 exclude", func(r *Rules) { r.Exclude = append(r.Exclude, "gen/") }},
		{"删一条内置 exclude", func(r *Rules) { r.Exclude = r.Exclude[1:] }},
		{"改体积上限", func(r *Rules) { r.MaxFileBytes++ }},
		{"加一个后缀", func(r *Rules) { r.Extensions = append(r.Extensions, "lua") }},
		{"删一个后缀", func(r *Rules) { r.Extensions = r.Extensions[:len(r.Extensions)-1] }},
		{"开一个预设", func(r *Rules) { r.Presets = []string{"vendor-libs"} }},
		{"改 backend 名（不进指纹，但规则行不变即指纹不变）", func(r *Rules) { r.Backend = "svn" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := base
			r.Extensions = append([]string{}, base.Extensions...)
			r.Exclude = append([]string{}, base.Exclude...)
			r.Presets = append([]string{}, base.Presets...)
			c.mutate(&r)

			changed := r.Fingerprint() != base.Fingerprint()
			// backend 是"现场探测"的输入，不是覆盖规则的一部分：
			// 它既不进规范化行，也不该影响 cov（改 backend 不改集合语义）。
			wantChanged := c.name != "改 backend 名（不进指纹，但规则行不变即指纹不变）"
			if changed != wantChanged {
				t.Fatalf("指纹变化 = %v, want %v（%q vs %q）",
					changed, wantChanged, r.Fingerprint(), base.Fingerprint())
			}
		})
	}
}

// TestFingerprint_NeverPhysicalPath 钉住 I7′：规则行里绝不能出现物理路径/绝对路径。
//
// 状态目录那条用逻辑名 `rule:<state-dir>/`——git 下它是 `<git-dir>/idx/`，
// worktree 里还带 worktree 名，那个路径在别的副本上算不出来（§2.2）。
func TestFingerprint_NeverPhysicalPath(t *testing.T) {
	root := t.TempDir()
	loaded, err := LoadRules(root) // 目录里没有 .idx.toml → 内置默认
	if err != nil {
		t.Fatalf("LoadRules(%q) 出错: %v", root, err)
	}
	if got, want := loaded.Fingerprint(), specFingerprint; got != want {
		t.Fatalf("无配置文件时指纹 = %q, want %q（同一份代码在任何副本上必须算出同一个 cov）", got, want)
	}

	physRoot := slashPath(root)
	stateDirLines := 0
	for _, line := range canonicalLines(loaded) {
		if strings.HasPrefix(line, "/") {
			t.Errorf("规范化行以 / 开头（绝对路径）：%q", line)
		}
		if strings.Contains(line, physRoot) {
			t.Errorf("规范化行含物理路径 %q：%q", physRoot, line)
		}
		if strings.Contains(line, "/Users/") || strings.Contains(line, "/home/") {
			t.Errorf("规范化行含绝对路径：%q", line)
		}
		if line == "rule:"+StateDirRule {
			stateDirLines++
		}
	}
	if stateDirLines != 1 {
		t.Errorf("状态目录必须恰好有一行逻辑名 rule:%s，实际 %d 行", StateDirRule, stateDirLines)
	}

	// LoadRules 返回的规则里也不能混进物理路径（CLI 要用逻辑名，物理路径由 CLI 自己解析）。
	for _, rule := range loaded.Exclude {
		if strings.Contains(rule, physRoot) {
			t.Errorf("排除规则含物理路径：%q", rule)
		}
	}
}

// TestValidate 钉住"只有两种合法形态"（§2.2）：目录（以 / 结尾）+ 基名 glob（不含 /）。
func TestValidate(t *testing.T) {
	valid := []struct {
		name  string
		rules Rules
	}{
		{"内置默认", DefaultRules()},
		{"目录规则", Rules{MaxFileBytes: 1, Exclude: []string{"gen/", "node_modules/"}}},
		{"基名 glob", Rules{MaxFileBytes: 1, Exclude: []string{"*.pb.go", "*.min.js"}}},
		{"空排除表", Rules{MaxFileBytes: 1}},
		{"backend 合法值", Rules{Backend: "git", MaxFileBytes: 1}},
		{"backend 未指定", Rules{Backend: "", MaxFileBytes: 1}},
	}
	for _, c := range valid {
		t.Run("valid/"+c.name, func(t *testing.T) {
			if err := c.rules.Validate(); err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}

	invalid := []struct {
		name  string
		rules Rules
		want  string
	}{
		{"含 / 不以 / 结尾（文档点名的 src/*.go）", Rules{Exclude: []string{"src/*.go"}}, "src/*.go"},
		{"绝对路径目录规则", Rules{Exclude: []string{"/tmp/gen/"}}, "绝对路径"},
		{"空规则", Rules{Exclude: []string{""}}, "空"},
		{"负数体积上限", Rules{MaxFileBytes: -1}, "体积"},
		{"backend 不认识", Rules{Backend: "hg", MaxFileBytes: 1}, "backend"},
		{"后缀带点", Rules{MaxFileBytes: 1, Extensions: []string{".go"}}, ".go"},
		{"后缀大写", Rules{MaxFileBytes: 1, Extensions: []string{"Go"}}, "Go"},
		{"后缀为空", Rules{MaxFileBytes: 1, Extensions: []string{""}}, "后缀"},
		{"后缀含斜杠", Rules{MaxFileBytes: 1, Extensions: []string{"a/b"}}, "a/b"},
		{"预设不认识", Rules{MaxFileBytes: 1, Presets: []string{"mega-libs"}}, "mega-libs"},
	}
	for _, c := range invalid {
		t.Run("invalid/"+c.name, func(t *testing.T) {
			err := c.rules.Validate()
			if err == nil {
				t.Fatalf("Validate() = nil, want error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("错误信息 %q 未指出问题所在（want 含 %q）", err.Error(), c.want)
			}
		})
	}
}

// TestValidate_NamesLegalForms 钉住错误信息本身是"可执行的"：
// 用户写错时必须被告知两种合法形态（§2.2 表格第 3 行）。
func TestValidate_NamesLegalForms(t *testing.T) {
	err := Rules{Exclude: []string{"src/*.go"}}.Validate()
	if err == nil {
		t.Fatal("want error")
	}
	msg := err.Error()
	for _, want := range []string{"以 / 结尾", "不含 /"} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误信息 %q 未说明合法形态 %q", msg, want)
		}
	}
}

func reverseStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for i := len(in) - 1; i >= 0; i-- {
		out = append(out, in[i])
	}
	return out
}

// slashPath 把本机路径转成 `/` 分隔，供"指纹里不得出现物理路径"的断言使用。
func slashPath(p string) string { return filepath.ToSlash(p) }

// TestFingerprintStable 是重构防护测试（M2 切片 23）：把 cov 的**最终字面量**
// 与它的形状（48 行 / 27 个后缀 / 20 条排除规则）一起钉死。
//
// `internal/tomlx` 的抽取是纯重构，一旦它改动了规范化规则，这里立刻红——
// 那说明"规则集变了"，而不是"测试过时了"，必须停下来查（§2.2）。
func TestFingerprintStable(t *testing.T) {
	r := DefaultRules()
	if len(r.Extensions) != 27 {
		t.Errorf("后缀白名单 %d 项，want 27（ARCHITECTURE §2.2 / §9.1 的默认集）", len(r.Extensions))
	}
	// 18 条 rule: + 2 条 root:（根锚定，M5 的 G3）——指纹行合计 20 条排除，
	// 但只有 18 条走 Rules.Exclude（root: 不进用户可配置的那个切片）。
	if len(r.Exclude) != 18 {
		t.Errorf("内置排除规则 %d 条，want 18（§2.2 的 rule: 行；另有 2 条 root: 行）", len(r.Exclude))
	}
	lines := canonicalLines(r)
	if len(lines) != 48 { // 27 ext + 1 max + 18 rule + 2 root
		t.Errorf("规范化行 %d 行，want 48（27+1+18+2）", len(lines))
	}
	const want = "bb49fb7394d2"
	if got := r.Fingerprint(); got != want {
		t.Fatalf("cov 变了：got %q, want %q —— 规范化规则被改动，先停下查原因，不要改这个字面量", got, want)
	}
	t.Logf("cov=%s 行数=%d 后缀=%d 排除规则=%d", r.Fingerprint(), len(lines), len(r.Extensions), len(r.Exclude))
}
