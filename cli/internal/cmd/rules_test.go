package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/coverage"
)

// runRulesIn 在进程内跑 `idx rules`，返回 exit code / stdout / stderr。
func runRulesIn(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	full := append([]string{"rules", "--repo", root}, args...)
	var out, errb strings.Builder
	code := Main(full, &out, &errb)
	return code, out.String(), errb.String()
}

// decodeRules 解析 --json 信封。
func decodeRules(t *testing.T, stdout string) rulesEnvelope {
	t.Helper()
	var env rulesEnvelope
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("解析 rules --json 失败: %v\n原文:\n%s", err, stdout)
	}
	return env
}

// 没有 .idx.toml 时报告内置默认，且 builtin_extensions 恒为完整默认表。
func TestRules_ShowDefaults(t *testing.T) {
	root := t.TempDir()
	code, stdout, stderr := runRulesIn(t, root, "--json")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	env := decodeRules(t, stdout)
	if !env.Success || env.Data == nil {
		t.Fatalf("信封不对: %+v", env)
	}
	if env.Data.Source != "default" || env.Data.Path != "" {
		t.Errorf("source/path = %q/%q, want default/空", env.Data.Source, env.Data.Path)
	}
	if !reflect.DeepEqual(env.Data.Extensions, coverage.DefaultRules().Extensions) {
		t.Errorf("extensions = %v, want 内置默认", env.Data.Extensions)
	}
	if len(env.Data.BuiltinExtensions) != len(coverage.DefaultRules().Extensions) {
		t.Errorf("builtin_extensions 有 %d 项，want %d", len(env.Data.BuiltinExtensions), len(coverage.DefaultRules().Extensions))
	}
	if env.Data.Cov != coverage.DefaultRules().Fingerprint() {
		t.Errorf("cov = %q, want %q", env.Data.Cov, coverage.DefaultRules().Fingerprint())
	}
}

// 项目自定义过白名单时：source=file、path 指向 .idx.toml，builtin 仍是完整默认表
// （面板要靠它把默认项加回来）。
func TestRules_ShowProjectFile(t *testing.T) {
	// openProject 对 dir backend 会 EvalSymlinks（macOS 的 /var → /private/var），
	// 期望值也必须用解析后的路径。
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	body := "backend = \"dir\"\n\n[coverage]\nextensions = [\"go\", \"vue\"]\n"
	if err := os.WriteFile(filepath.Join(root, ".idx.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runRulesIn(t, root, "--json")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	env := decodeRules(t, stdout)
	if env.Data.Source != "file" {
		t.Errorf("source = %q, want file", env.Data.Source)
	}
	if env.Data.Path != filepath.Join(root, ".idx.toml") {
		t.Errorf("path = %q, want %q", env.Data.Path, filepath.Join(root, ".idx.toml"))
	}
	if !reflect.DeepEqual(env.Data.Extensions, []string{"go", "vue"}) {
		t.Errorf("extensions = %v", env.Data.Extensions)
	}
	if env.Data.Backend != "dir" {
		t.Errorf("backend = %q, want dir", env.Data.Backend)
	}
}

// 文本模式：给人看的六行，含来源、cov、后缀与提示。
func TestRules_TextOutput(t *testing.T) {
	root := t.TempDir()
	code, stdout, stderr := runRulesIn(t, root)
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	for _, want := range []string{"规则来源", "cov", "backend", "后缀", "体积上限", "排除", "预设"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("文本输出缺 %q：\n%s", want, stdout)
		}
	}
}

// set-extensions：写进 .idx.toml，其他键保留，JSON 报增删与 cov 变化。
func TestRules_SetExtensions(t *testing.T) {
	root := t.TempDir()
	body := "# 注释要保留\nbackend = \"dir\"\n\n[coverage]\nmax_file_bytes = 4096\nexclude = [\"gen/\"]\n"
	if err := os.WriteFile(filepath.Join(root, ".idx.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runRulesIn(t, root, "--json", "set-extensions", "Go", "vue", "svelte")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	env := decodeRules(t, stdout)
	if env.Data.Change == nil {
		t.Fatal("set-extensions 的 JSON 里没有 change")
	}
	if !reflect.DeepEqual(env.Data.Extensions, []string{"go", "svelte", "vue"}) {
		t.Errorf("extensions = %v, want [go svelte vue]", env.Data.Extensions)
	}
	if !reflect.DeepEqual(env.Data.Change.Added, []string{"svelte", "vue"}) {
		t.Errorf("added = %v, want [svelte vue]", env.Data.Change.Added)
	}
	// 默认白名单里没有 svelte/vue，但 27 项默认里会删掉 24 项——这里只断言"有移除"。
	if len(env.Data.Change.Removed) == 0 {
		t.Errorf("removed 应为空吗？整体替换语义下默认项都会被移除")
	}
	if env.Data.Change.BeforeCov == env.Data.Change.AfterCov {
		t.Errorf("cov 没变")
	}

	raw, err := os.ReadFile(filepath.Join(root, ".idx.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"# 注释要保留", `backend = "dir"`, "max_file_bytes = 4096", `exclude = ["gen/"]`} {
		if !strings.Contains(text, want) {
			t.Errorf("写入后丢了 %q：\n%s", want, text)
		}
	}
	rules, err := coverage.LoadRules(root)
	if err != nil {
		t.Fatalf("写入后的文件解析失败：%v", err)
	}
	if !reflect.DeepEqual(rules.Extensions, []string{"go", "svelte", "vue"}) {
		t.Errorf("磁盘上的 extensions = %v", rules.Extensions)
	}
}

// 文本模式要明确说"索引已过期，去重建"——改规则不会自动重算索引。
func TestRules_SetExtensionsTextMentionsRebuild(t *testing.T) {
	root := t.TempDir()
	code, stdout, stderr := runRulesIn(t, root, "set-extensions", "go", "vue")
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(stdout, "idx build") {
		t.Errorf("没提示重建：\n%s", stdout)
	}
	if !strings.Contains(stdout, "新增：vue") {
		t.Errorf("没列出新增后缀：\n%s", stdout)
	}
}

// 非法输入：exit 2，且不创建配置文件。
func TestRules_SetExtensionsInvalid(t *testing.T) {
	cases := [][]string{
		{"set-extensions"},
		{"set-extensions", "a/b"},
		{"set-extensions", "a.go"},
		{"set-extensions", ""},
	}
	for _, args := range cases {
		root := t.TempDir()
		code, _, stderr := runRulesIn(t, root, args...)
		if code != exitUnknown {
			t.Errorf("%v: exit = %d, want %d（stderr=%s）", args, code, exitUnknown, stderr)
		}
		if _, err := os.Stat(filepath.Join(root, ".idx.toml")); !os.IsNotExist(err) {
			t.Errorf("%v: 非法输入不该创建配置文件", args)
		}
	}
}

// 未知子命令与坏配置都走 exit 2。
func TestRules_UnknownSubcommandAndBrokenConfig(t *testing.T) {
	root := t.TempDir()
	if code, _, _ := runRulesIn(t, root, "nope"); code != exitUnknown {
		t.Errorf("未知子命令 exit = %d, want %d", code, exitUnknown)
	}

	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, ".idx.toml"), []byte("[coverage]\nextensions = \"go\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runRulesIn(t, bad, "--json"); code != exitUnknown {
		t.Errorf("坏配置 exit = %d, want %d", code, exitUnknown)
	}
}
