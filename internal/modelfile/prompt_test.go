package modelfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// 期望值来源（TESTING §1：必须来自**独立事实源**，不允许从实现反推）：
//
//   - 基准段：docs/research/proto/bench_cloud.py 的 `PROMPT` 常量——§6 的闸门通过率
//     （G1 2/16、G2 9/16、G3 顿号 0.0 vs 2.8）就是在这段文本上测的，换掉它那些数字
//     就不能引用。本文件的 TestPrompt_基准段与实测基准逐字节一致 **直接从那个 .py 文件里
//     读出来比对**，而不是再抄一遍。
//   - 三段追加与恒有的显示宽度段：docs/plan/M2-接口冻结.md §3.5 的表格（行序即拼接顺序），
//     各段文字出处见 prompt.go 的注释（07 §6.3 / §10.2、D22、D26、§7.3）。
//
// 测试用的输入都是手写的字面量，不含任何"由实现算出来的期望值"。

func sampleGenInput() GenInput {
	return GenInput{
		Path:    "src/auth/session.go",
		Content: []byte("package auth\n\n// Issue 签发会话。\nfunc Issue() {}\n"),
		Lang:    "go",
	}
}

// benchCloudPROMPT 从实测基准脚本里读出 `PROMPT = """…"""` 的字面量。
//
// 读不到就**直接失败**，不 skip：这条断言的唯一价值就是"本包的基准段与那份实测文本
// 逐字节相同"，文件被搬走时静默跳过等于把这条保证悄悄删掉。
func benchCloudPROMPT(t *testing.T) string {
	t.Helper()
	const rel = "docs/research/proto/bench_cloud.py"
	src, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("读不到实测基准脚本 %s（prompt v1 的基准段必须与它一致，不能静默跳过）: %v", rel, err)
	}
	const marker = `PROMPT = """`
	i := strings.Index(string(src), marker)
	if i < 0 {
		t.Fatalf("%s 里找不到 `PROMPT = \"\"\"`：基准段失去了参照物", rel)
	}
	rest := string(src)[i+len(marker):]
	j := strings.Index(rest, `"""`)
	if j < 0 {
		t.Fatalf("%s 里 PROMPT 的三引号没有闭合", rel)
	}
	return rest[:j]
}

// firstDiff 返回两个字符串第一个不同的字节下标（用于把"哪里不一样"说清楚）。
func firstDiff(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func TestPrompt_基准段与实测基准逐字节一致(t *testing.T) {
	want := benchCloudPROMPT(t)
	if promptBase != want {
		i := firstDiff(promptBase, want)
		t.Fatalf("promptBase 与 bench_cloud.py 的 PROMPT 不一致：\n"+
			"本包 %d 字符 / %d 字节，基准 %d 字符 / %d 字节，首个差异在字节 %d\n"+
			"本包 ...%s\n基准 ...%s",
			utf8.RuneCountInString(promptBase), len(promptBase),
			utf8.RuneCountInString(want), len(want), i,
			around(promptBase, i), around(want, i))
	}
}

func around(s string, i int) string {
	lo := i - 20
	if lo < 0 {
		lo = 0
	}
	hi := i + 20
	if hi > len(s) {
		hi = len(s)
	}
	return s[lo:hi]
}

// TestPrompt_占位符替换逐字节：渲染结果必须以"基准段换掉三个占位符"开头，
// 且不残留任何 `{...}` 占位符。
func TestPrompt_占位符替换逐字节(t *testing.T) {
	in := sampleGenInput()
	got := prompt(in)

	wantHead := strings.NewReplacer(
		"{path}", in.Path,
		"{lang}", in.Lang,
		"{content}", string(in.Content),
	).Replace(promptBase)

	if !strings.HasPrefix(got, wantHead) {
		t.Fatalf("prompt 开头不是「基准段替换占位符」的结果：\n得到 %q\n期望前缀 %q",
			around(got, firstDiff(got, wantHead)), around(wantHead, firstDiff(got, wantHead)))
	}
	for _, ph := range []string{"{path}", "{lang}", "{content}"} {
		if strings.Contains(got, ph) {
			t.Errorf("渲染后的 prompt 里残留了占位符 %s", ph)
		}
	}
	// 路径与内容必须**原样**进入基准段（含换行与围栏）。
	if !strings.Contains(got, "文件路径："+in.Path+"\n```"+in.Lang+"\n"+string(in.Content)+"\n```") {
		t.Errorf("文件路径 / 语言 / 内容没有按基准段的形态拼进去：\n%s", got)
	}
}

// TestPrompt_恒有的显示宽度段：§3.5 表格里"恒有"的两段（基准段 + 显示宽度定义）
// 在任何组合下都必须在，因为 §10.2 把"40 字"判为**可复现的 prompt 缺陷**
// （模型把"字"理解成"字符"，中英混排直接超限），修法就是显式定义显示宽度 + 反例。
func TestPrompt_恒有的显示宽度段(t *testing.T) {
	cases := map[string]GenInput{
		"最小输入":  sampleGenInput(),
		"带旧 F":  func() GenInput { in := sampleGenInput(); in.OldF = "签发会话"; return in }(),
		"带退役 S": func() GenInput { in := sampleGenInput(); in.RetiredText = []string{"TTL ≤ exp"}; return in }(),
		"带失败反馈": func() GenInput { in := sampleGenInput(); in.Failures = []string{"F 超长"}; return in }(),
		"三段全有":  withAllExtras(sampleGenInput()),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			got := prompt(in)
			for _, must := range []string{
				"显示宽度",                            // §10.2 的修法
				"TelemetryPipelineService.swift",  // §10.2 反例一（合成例子，形态取自实测）
				"TelemetrySnapshotTelemetrySnapshotProvider.swift", // §10.2 反例二(合成例子)
				"@<标识符>",                          // 基准段的严格格式
				"S: NONE",                         // §5.3 的"没有就写 NONE"
			} {
				if !strings.Contains(got, must) {
					t.Errorf("恒有内容 %q 缺失", must)
				}
			}
		})
	}
}

func withAllExtras(in GenInput) GenInput {
	in.OldF = "签发会话并管理 TTL"
	in.RetiredText = []string{"刷新令牌必须早于会话过期", "写日志前必须脱敏"}
	in.Failures = []string{"F 显示宽度 68 > 40", "S 锚点 issueTTL 在文件里出现 9 次"}
	return in
}

// TestPrompt_固定预算重写段只在有旧 F 时出现（§3.5 表格第二行，出处 07 §6.3）。
// 那一段是**有界性的机制**：6 次提交回放里判定式膨胀 4.38×，固定预算重写 0.75×。
func TestPrompt_固定预算重写段只在有旧F时出现(t *testing.T) {
	without := prompt(sampleGenInput())
	if strings.Contains(without, "把非核心内容挤掉，而不是越写越长") {
		t.Error("OldF 为空（新文件）时不该出现固定预算重写段")
	}

	in := sampleGenInput()
	in.OldF = "签发会话并管理 TTL"
	got := prompt(in)
	if !strings.Contains(got, "把非核心内容挤掉，而不是越写越长") {
		t.Error("OldF 非空时必须出现固定预算重写段（07 §6.3 的原文）")
	}
	if !strings.Contains(got, "整体重写") {
		t.Error("重写段必须明确要求「整体重写」（判定式失败模式是「追加式输出」）")
	}
	if !strings.Contains(got, in.OldF) {
		t.Errorf("重写段必须把旧职责喂回去，缺少 %q", in.OldF)
	}
}

// TestPrompt_不要重复段只在有退役 S 时出现（§3.5 表格第三行，出处 D26 / §7.3）。
// 墓碑的职责是"防止模型反复重新发明同一条错约束"。
func TestPrompt_不要重复段只在有退役S时出现(t *testing.T) {
	without := prompt(sampleGenInput())
	if strings.Contains(without, "不要再写同一条") {
		t.Error("没有退役 S 时不该出现「不要重复」段")
	}

	in := sampleGenInput()
	in.RetiredText = []string{"刷新令牌必须早于会话过期", "写日志前必须脱敏"}
	got := prompt(in)
	if !strings.Contains(got, "不要再写同一条") {
		t.Error("RetiredText 非空时必须出现「不要重复」段")
	}
	for _, s := range in.RetiredText {
		if !strings.Contains(got, s) {
			t.Errorf("退役清单里缺少 %q", s)
		}
	}
}

// TestPrompt_失败反馈段只在有失败时出现（§3.5 表格第四行，出处 §6 G3 第 1 步）。
// 这一段与 attempt=2 是同一件事的两面：有反馈才重写，而重写必须换一个缓存键。
func TestPrompt_失败反馈段只在有失败时出现(t *testing.T) {
	without := prompt(sampleGenInput())
	if strings.Contains(without, "上一次的输出没有通过机械闸门") {
		t.Error("Failures 为空时不该出现失败反馈段")
	}

	in := sampleGenInput()
	in.Failures = []string{"F 显示宽度 68 > 40（D22 的重写判据）", "S 锚点 issueTTL 在文件里出现 9 次"}
	got := prompt(in)
	if !strings.Contains(got, "上一次的输出没有通过机械闸门") {
		t.Error("Failures 非空时必须出现失败反馈段")
	}
	for _, f := range in.Failures {
		if !strings.Contains(got, f) {
			t.Errorf("失败反馈里缺少 %q", f)
		}
	}
}

// TestPrompt_段序与§3.5表格一致：基准段 → 重写 → 不要重复 → 失败反馈 → 显示宽度。
// 顺序不是排版：它同时是"模型先读什么"与"追加段是否漏拼"的判据。
func TestPrompt_段序与冻结表一致(t *testing.T) {
	got := prompt(withAllExtras(sampleGenInput()))

	order := []string{
		"为下面这个文件写索引条目。",    // 基准段
		"把非核心内容挤掉，而不是越写越长", // 固定预算重写
		"不要再写同一条",          // 不要重复
		"上一次的输出没有通过机械闸门",   // 失败反馈
		"显示宽度", // 恒有：显示宽度定义与两条反例
	}
	at := 0
	for _, marker := range order {
		i := strings.Index(got[at:], marker)
		if i < 0 {
			t.Fatalf("段 %q 缺失或次序不符（冻结文档 §3.5 的表格行序）", marker)
		}
		at += i
	}
}
