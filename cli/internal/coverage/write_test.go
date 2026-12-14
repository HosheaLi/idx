package coverage

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// readConfig 读夹具里的 .idx.toml 原文。
func readConfig(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ConfigFileName))
	if err != nil {
		t.Fatalf("读 .idx.toml: %v", err)
	}
	return string(b)
}

// TestWriteExtensions_NoFileCreatesIt 钉住"没有配置文件时写入会创建它"。
func TestWriteExtensions_NoFileCreatesIt(t *testing.T) {
	root := t.TempDir()
	before, after, err := WriteExtensions(root, []string{"Go", ".py", "vue"})
	if err != nil {
		t.Fatalf("WriteExtensions = %v", err)
	}
	// 规范化：小写、去点、排序。
	want := []string{"go", "py", "vue"}
	if !reflect.DeepEqual(after.Extensions, want) {
		t.Errorf("after.Extensions = %v, want %v", after.Extensions, want)
	}
	// before 是内置默认（27 项）。
	if len(before.Extensions) != len(defaultExtensions) {
		t.Errorf("before.Extensions 有 %d 项，want %d（写前是内置默认）", len(before.Extensions), len(defaultExtensions))
	}
	if before.Fingerprint() == after.Fingerprint() {
		t.Errorf("白名单变了 cov 却没变（I7′：cov 是规则的函数）")
	}
	if text := readConfig(t, root); !strings.Contains(text, "[coverage]") {
		t.Errorf("新文件里没有 [coverage] 段：\n%s", text)
	}
}

// TestWriteExtensions_PreservesOtherBytes 是本文件最重要的不变量：
// 只改 extensions 的值，其余字节（注释、其他键、行距）逐字保留。
func TestWriteExtensions_PreservesOtherBytes(t *testing.T) {
	body := `# 项目规则：为什么这么写，解释给人看
backend = "git"

[coverage]
# 体积上限按仓库里最大的那个文件定
max_file_bytes = 1048576
exclude = ["gen/", "*.pb.go"]
preset = "vendor-libs"
`
	root := writeConfig(t, body)
	if _, _, err := WriteExtensions(root, []string{"go", "ts", "vue"}); err != nil {
		t.Fatalf("WriteExtensions = %v", err)
	}
	text := readConfig(t, root)
	for _, want := range []string{
		"# 项目规则：为什么这么写，解释给人看",
		`backend = "git"`,
		"# 体积上限按仓库里最大的那个文件定",
		"max_file_bytes = 1048576",
		`exclude = ["gen/", "*.pb.go"]`,
		`preset = "vendor-libs"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("写入后丢了 %q：\n%s", want, text)
		}
	}
	rules, err := LoadRules(root)
	if err != nil {
		t.Fatalf("写入后的文件解析失败：%v", err)
	}
	if !reflect.DeepEqual(rules.Extensions, []string{"go", "ts", "vue"}) {
		t.Errorf("extensions = %v, want [go ts vue]", rules.Extensions)
	}
	if rules.MaxFileBytes != 1048576 {
		t.Errorf("max_file_bytes = %d, want 1048576（不该被写丢）", rules.MaxFileBytes)
	}
	if !reflect.DeepEqual(rules.Presets, []string{"vendor-libs"}) {
		t.Errorf("preset = %v, want [vendor-libs]", rules.Presets)
	}
}

// 多行数组只替换值区间：值后的行内注释与后续键都要留住。
func TestWriteExtensions_ReplacesMultiLineArray(t *testing.T) {
	body := `[coverage]
extensions = [
  "go",
  "py",  # 旧的白名单
]
max_file_bytes = 1024
`
	root := writeConfig(t, body)
	if _, _, err := WriteExtensions(root, []string{"go", "rs"}); err != nil {
		t.Fatalf("WriteExtensions = %v", err)
	}
	text := readConfig(t, root)
	if strings.Contains(text, `"py"`) {
		t.Errorf("旧后缀 py 没被替换掉：\n%s", text)
	}
	if !strings.Contains(text, "max_file_bytes = 1024") {
		t.Errorf("替换数组时吃掉了后面的键：\n%s", text)
	}
	rules, err := LoadRules(root)
	if err != nil {
		t.Fatalf("写入后的文件解析失败：%v", err)
	}
	if !reflect.DeepEqual(rules.Extensions, []string{"go", "rs"}) {
		t.Errorf("extensions = %v, want [go rs]", rules.Extensions)
	}
	if rules.MaxFileBytes != 1024 {
		t.Errorf("max_file_bytes = %d, want 1024", rules.MaxFileBytes)
	}
}

// 已有 [coverage] 段但没有 extensions 键：插进段内，不另起一段。
func TestWriteExtensions_InsertsIntoCoverageSection(t *testing.T) {
	root := writeConfig(t, "[coverage]\nmax_file_bytes = 2048\n")
	if _, _, err := WriteExtensions(root, []string{"go", "vue"}); err != nil {
		t.Fatalf("WriteExtensions = %v", err)
	}
	text := readConfig(t, root)
	if strings.Count(text, "[coverage]") != 1 {
		t.Errorf("写出了重复的 [coverage] 段：\n%s", text)
	}
	if !strings.Contains(text, "max_file_bytes = 2048") {
		t.Errorf("插入时吃掉了原有的键：\n%s", text)
	}
	rules, err := LoadRules(root)
	if err != nil {
		t.Fatalf("写入后的文件解析失败：%v", err)
	}
	if !reflect.DeepEqual(rules.Extensions, []string{"go", "vue"}) {
		t.Errorf("extensions = %v, want [go vue]", rules.Extensions)
	}
}

// 只有顶层键时追加一个 [coverage] 段。
func TestWriteExtensions_AppendsCoverageSection(t *testing.T) {
	root := writeConfig(t, `backend = "dir"`)
	if _, _, err := WriteExtensions(root, []string{"go"}); err != nil {
		t.Fatalf("WriteExtensions = %v", err)
	}
	rules, err := LoadRules(root)
	if err != nil {
		t.Fatalf("写入后的文件解析失败：%v", err)
	}
	if rules.Backend != "dir" {
		t.Errorf("backend = %q, want dir（不该被写丢）", rules.Backend)
	}
	if !reflect.DeepEqual(rules.Extensions, []string{"go"}) {
		t.Errorf("extensions = %v, want [go]", rules.Extensions)
	}
}

// 非法输入必须在写盘前就拒绝，且不创建/不修改文件。
func TestWriteExtensions_RejectsInvalidBeforeWriting(t *testing.T) {
	cases := []struct {
		name string
		exts []string
	}{
		{"空列表", nil},
		{"空后缀", []string{""}},
		{"含斜杠", []string{"src/go"}},
		{"含点", []string{"a.go"}},
		{"含空白", []string{"g o"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if _, _, err := WriteExtensions(root, c.exts); err == nil {
				t.Fatal("WriteExtensions = nil error, want error")
			}
			if _, err := os.Stat(filepath.Join(root, ConfigFileName)); !os.IsNotExist(err) {
				t.Errorf("非法输入不该创建配置文件（stat err = %v）", err)
			}
		})
	}
}

// 现有配置本身坏了：拒绝写入，且原文一个字节都不改。
func TestWriteExtensions_BrokenConfigIsNotTouched(t *testing.T) {
	body := "[coverage]\nextensions = \"go\"\n" // 类型错误：写成字符串
	root := writeConfig(t, body)
	if _, _, err := WriteExtensions(root, []string{"go"}); err == nil {
		t.Fatal("WriteExtensions = nil error, want error（配置本来就不合法）")
	}
	if got := readConfig(t, root); got != body {
		t.Errorf("失败时不该改文件：\n%s", got)
	}
}

// CRLF 文件：写入不混入 LF，解析照旧。
func TestWriteExtensions_CRLFPreserved(t *testing.T) {
	body := "[coverage]\r\nmax_file_bytes = 1024\r\n"
	root := writeConfig(t, body)
	if _, _, err := WriteExtensions(root, []string{"go", "vue"}); err != nil {
		t.Fatalf("WriteExtensions = %v", err)
	}
	text := readConfig(t, root)
	if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") {
		t.Errorf("CRLF 文件里混进了裸 LF：%q", text)
	}
	rules, err := LoadRules(root)
	if err != nil {
		t.Fatalf("写入后的文件解析失败：%v", err)
	}
	if !reflect.DeepEqual(rules.Extensions, []string{"go", "vue"}) {
		t.Errorf("extensions = %v", rules.Extensions)
	}
}

// 写入必须原子：目录里不留下临时文件。
func TestWriteExtensions_NoTempFileLeft(t *testing.T) {
	root := t.TempDir()
	if _, _, err := WriteExtensions(root, []string{"go", "py"}); err != nil {
		t.Fatalf("WriteExtensions = %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("读目录: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != ConfigFileName {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("目录里有残留：%v", names)
	}
}

// 长列表用多行形态（一项一行），短列表保持单行。
func TestFormatValue(t *testing.T) {
	short := formatValue([]string{"go", "py"})
	if short != `["go", "py"]` {
		t.Errorf("短列表形态 = %q", short)
	}
	long := formatValue(defaultExtensions)
	if strings.Count(long, "\n") < 2 {
		t.Errorf("27 项应该写成多行：%q", long)
	}
	if !strings.HasSuffix(long, "\n]") {
		t.Errorf("多行形态应该以 ] 收尾：%q", long)
	}
}
