package localcfg

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/tomlx"
)

// withConfig 把一段 config.toml 写进临时配置目录，并把 IDX_CONFIG_DIR 指过去。
//
// 约定（写在包文档里）：IDX_CONFIG_DIR 与 XDG_CONFIG_HOME 同级——它是**配置根**，
// 配置文件在 `<它>/idx/config.toml`。每个用例一个新目录（TESTING §4.2）。
func withConfig(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "idx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建夹具失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(body), 0o644); err != nil {
		t.Fatalf("写夹具失败: %v", err)
	}
	t.Setenv(envConfigDir, root)
	return root
}

// emptyConfigDir 造一个**没有** config.toml 的配置目录。
func emptyConfigDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv(envConfigDir, root)
	return root
}

// loadErr 断言 Load 返回 *tomlx.Error，且行号与信息片段符合预期。
func loadErr(t *testing.T, wantLine int, wantMsg string) *tomlx.Error {
	t.Helper()
	_, err := Load()
	if err == nil {
		t.Fatal("Load = nil error, want error")
	}
	var te *tomlx.Error
	if !errors.As(err, &te) {
		t.Fatalf("错误类型 = %T, want *tomlx.Error（调用方按类型判断 exit 2）", err)
	}
	if te.Line != wantLine {
		t.Errorf("错误行号 = %d, want %d（%s）", te.Line, wantLine, te.Msg)
	}
	if wantMsg != "" && !strings.Contains(te.Msg, wantMsg) {
		t.Errorf("错误信息 %q 未含 %q", te.Msg, wantMsg)
	}
	return te
}

// TestDir_Precedence 钉住配置目录的优先级：IDX_CONFIG_DIR → XDG_CONFIG_HOME → ~/.config。
func TestDir_Precedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// 1) ~/.config（两个覆盖变量都没设）
	t.Setenv(envConfigDir, "")
	t.Setenv(envXDG, "")
	if got, want := Dir(), filepath.Join(home, ".config"); got != want {
		t.Errorf("Dir() = %q, want %q（~/.config）", got, want)
	}

	// 2) XDG_CONFIG_HOME 覆盖 ~/.config
	xdg := t.TempDir()
	t.Setenv(envXDG, xdg)
	if got := Dir(); got != xdg {
		t.Errorf("Dir() = %q, want %q（XDG_CONFIG_HOME）", got, xdg)
	}

	// 3) IDX_CONFIG_DIR 覆盖一切（测试插入点）
	override := t.TempDir()
	t.Setenv(envConfigDir, override)
	if got := Dir(); got != override {
		t.Errorf("Dir() = %q, want %q（IDX_CONFIG_DIR 优先）", got, override)
	}

	// 4) 配置文件位置：<Dir()>/idx/config.toml（不是 <Dir()>/config.toml）
	if got, want := Path(), filepath.Join(override, "idx", "config.toml"); got != want {
		t.Errorf("Path() = %q, want %q", got, want)
	}
}

// TestDir_NoHomeAndLoad 钉住"三个来源都取不到"时的行为：Dir 返回空，Load 报错。
//
// 静默回落到相对路径会去读当前目录下的 idx/config.toml——那是"读了一个
// 不存在的配置"里最坏的一种，所以这里必须报错。
func TestDir_NoHomeAndLoad(t *testing.T) {
	t.Setenv(envConfigDir, "")
	t.Setenv(envXDG, "")
	t.Setenv("HOME", "")
	if got := Dir(); got != "" {
		t.Fatalf("Dir() = %q, want \"\"（HOME 也没了就无从确定）", got)
	}
	if got := Path(); got != "" {
		t.Fatalf("Path() = %q, want \"\"", got)
	}
	_, err := Load()
	if err == nil {
		t.Fatal("Load = nil, want error（配置目录无法确定）")
	}
	if !strings.Contains(err.Error(), "配置目录") {
		t.Fatalf("错误信息 %q 未说明是配置目录的问题", err.Error())
	}
}

// TestLoad_MissingFileIsNotAnError 钉住 D21 的降级前提：
// 文件不存在 → 零值 Config + nil（"从没配过模型"是合法状态）。
func TestLoad_MissingFileIsNotAnError(t *testing.T) {
	emptyConfigDir(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load = %v, want nil（文件不存在不是错误）", err)
	}
	if !reflect.DeepEqual(cfg, Config{}) {
		t.Fatalf("Config = %+v, want 零值", cfg)
	}
	if cfg.Model.Present {
		t.Error("没配过文件时 Present 必须为 false（D21 靠它判断要不要降级）")
	}
}

// TestLoad_EmptyAndCommentOnly 钉住空文件/只有注释：零值 + nil。
func TestLoad_EmptyAndCommentOnly(t *testing.T) {
	for _, body := range []string{"", "# 只有注释\n\n   \n"} {
		withConfig(t, body)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load(%q) = %v, want nil", body, err)
		}
		if !reflect.DeepEqual(cfg, Config{}) {
			t.Fatalf("Config = %+v, want 零值", cfg)
		}
	}
}

// TestLoad_ModelSection 钉住 [model] 段与 Present 的语义：
// **出现过段头就算 Present**，与段内有没有键无关（D21 的降级判据）。
func TestLoad_ModelSection(t *testing.T) {
	withConfig(t, "[model]\nname = \"deepseek-flash\"\n")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load = %v", err)
	}
	if !cfg.Model.Present {
		t.Fatal("出现过 [model] 段，Present 必须为 true")
	}
	if cfg.Model.Name != "deepseek-flash" {
		t.Errorf("Name = %q", cfg.Model.Name)
	}
	// **本层不做默认值**：没写的键保持零值，缺省由 cmd 填。
	if cfg.Model.TimeoutSeconds != 0 || cfg.Model.Retries != 0 || cfg.Model.BaseURL != "" {
		t.Errorf("未配置的键必须是零值（本层不填默认），got %+v", cfg.Model)
	}

	// 只有空段头：Present=true，其余全零。
	withConfig(t, "[model]\n# 还没填\n")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load = %v", err)
	}
	if !cfg.Model.Present || !reflect.DeepEqual(cfg.Model, Model{Present: true}) {
		t.Fatalf("Model = %+v, want 只有 Present=true", cfg.Model)
	}

	// 完全没有 [model]：Present=false（即使用户配了 cache/repo）。
	withConfig(t, "[cache]\ndir = \"/tmp/c\"\n")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load = %v", err)
	}
	if cfg.Model.Present {
		t.Error("没有 [model] 段时 Present 必须为 false")
	}
}

// TestLoad_SpecExample 用 ARCHITECTURE §2.2 的 config.toml 示例**逐字**驱动解析。
func TestLoad_SpecExample(t *testing.T) {
	const specTOML = `# 模型（R6）。整段省略 = 内置默认：云端 deepseek-flash。
[model]
base_url = "https://api.deepseek.com/v1"
name = "deepseek-flash"
# **只写环境变量的名字，永不写 key 本身**（密钥不入库、不进配置）
api_key_env = "DEEPSEEK_API_KEY"
timeout_seconds = 30     # 单次请求超时；实测单文件 1.1s
retries = 2

# 内容寻址缓存（§5.4）。M2 起生效。
[cache]
dir = "~/.cache/idx"

# 仓库清单（R3：` + "`idx repos`" + ` 读它）。可重复。
[[repo]]
path = "~/code/foo"
name = "foo"             # 省略 = 目录基名
`
	withConfig(t, specTOML)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load = %v", err)
	}

	wantModel := Model{
		BaseURL:        "https://api.deepseek.com/v1",
		Name:           "deepseek-flash",
		APIKeyEnv:      "DEEPSEEK_API_KEY",
		TimeoutSeconds: 30,
		Retries:        2,
		Present:        true,
	}
	if cfg.Model != wantModel {
		t.Errorf("Model = %+v\nwant %+v", cfg.Model, wantModel)
	}
	if cfg.CacheDir != "~/.cache/idx" {
		t.Errorf("CacheDir = %q（本层**不展开 ~**，那是 cmd 的事）", cfg.CacheDir)
	}
	if !reflect.DeepEqual(cfg.Repos, []Repo{{Path: "~/code/foo", Name: "foo"}}) {
		t.Errorf("Repos = %+v", cfg.Repos)
	}
}

// TestLoad_MultipleRepos 钉住 `[[repo]]` 多条：按出现顺序、各自独立。
func TestLoad_MultipleRepos(t *testing.T) {
	withConfig(t, "[[repo]]\npath = \"~/code/a\"\nname = \"a\"\n\n[[repo]]\npath = \"~/code/b\"\n")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load = %v", err)
	}
	want := []Repo{{Path: "~/code/a", Name: "a"}, {Path: "~/code/b"}}
	if !reflect.DeepEqual(cfg.Repos, want) {
		t.Fatalf("Repos = %+v\nwant %+v", cfg.Repos, want)
	}
	// name 省略时**本层只返回空串**，目录基名由调用方取（§2.2 的"省略 = 目录基名"）。
	if cfg.Repos[1].Name != "" {
		t.Errorf("省略的 name 应为空串，got %q", cfg.Repos[1].Name)
	}
}

// TestLoad_Errors 钉住"形状合法的未知键/未知段/类型不符"一律报错并带行号。
//
// 静默忽略未知键正是 §2.2 点名的困惑来源（拼错 `retrys` 而毫无察觉）。
func TestLoad_Errors(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantLine int
		wantMsg  string
	}{
		{"未知键（拼错 retrys）", "[model]\nretrys = 2\n", 2, "retrys"},
		{"未知键在 [cache]", "[cache]\npath = \"/tmp\"\n", 2, "path"},
		{"未知键在 [[repo]]", "[[repo]]\npath = \"a\"\nurl = \"x\"\n", 3, "url"},
		{"顶层不允许键", "name = \"x\"\n", 1, "name"},
		{"未知段", "[modell]\n", 1, "modell"},
		{"未知段（空段头也必须被抓到）", "[cach]\n", 1, "cach"},
		{"[repo] 应当是数组表", "[repo]\npath = \"a\"\n", 1, "[[repo]]"},
		{"[[model]] 应当是普通段", "[[model]]\nname = \"x\"\n", 1, "model"},
		{"[[repo]] 缺 path", "[[repo]]\nname = \"x\"\n", 1, "path"},
		{"timeout_seconds 给了字符串", "[model]\ntimeout_seconds = \"30\"\n", 2, "timeout_seconds"},
		{"retries 给了布尔", "[model]\nretries = true\n", 2, "retries"},
		{"base_url 给了整数", "[model]\nbase_url = 30\n", 2, "base_url"},
		{"retries 为负", "[model]\nretries = -1\n", 2, "retries"},
		{"timeout_seconds 为负", "[model]\ntimeout_seconds = -3\n", 2, "timeout_seconds"},
		{"语法错误（段头没闭合）", "[model\nname = \"x\"\n", 1, "]"},
		{"语法错误（未知值）", "[model]\nretries = 2x\n", 2, "无法识别"},
		{"重复的键", "[model]\nname = \"a\"\nname = \"b\"\n", 3, "重复"},
		{"重复的段", "[cache]\ndir = \"/a\"\n[cache]\ndir = \"/b\"\n", 3, "重复"},
		{"repo 的 name 类型不符", "[[repo]]\npath = \"a\"\nname = 7\n", 3, "name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withConfig(t, c.body)
			loadErr(t, c.wantLine, c.wantMsg)
		})
	}
}

// TestLoad_ReadError 钉住"存在但读不了"不静默当成"没配过"。
func TestLoad_ReadError(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "idx", fileName), 0o755); err != nil {
		t.Fatalf("建夹具失败: %v", err)
	}
	t.Setenv(envConfigDir, root)
	if _, err := Load(); err == nil {
		t.Fatal("Load = nil, want error（config.toml 是个目录，读不了）")
	} else if !strings.Contains(err.Error(), fileName) {
		t.Fatalf("错误信息 %q 未指出出错的文件", err.Error())
	}
}

// TestLoad_ErrorMentionsFilePath 钉住错误串的形状：`<文件>:<行号>: <说明>`。
func TestLoad_ErrorMentionsFilePath(t *testing.T) {
	root := withConfig(t, "[model]\nretrys = 2\n")
	_, err := Load()
	if err == nil {
		t.Fatal("want error")
	}
	want := filepath.Join(root, "idx", fileName) + ":2:"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("错误信息 %q 未含 %q（编辑器要能跳转到那一行）", err.Error(), want)
	}
}

// TestLoad_CommentsAndCRLF 钉住两种配置文件的共同子集：注释、行内注释、CRLF。
func TestLoad_CommentsAndCRLF(t *testing.T) {
	body := "# 头注释\n[model]   # 行内注释\nname = \"x\"  # 行内注释\n"
	withConfig(t, body)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load = %v", err)
	}
	if cfg.Model.Name != "x" {
		t.Fatalf("Name = %q", cfg.Model.Name)
	}

	withConfig(t, strings.ReplaceAll(body, "\n", "\r\n"))
	crlf, err := Load()
	if err != nil {
		t.Fatalf("Load(CRLF) = %v", err)
	}
	if !reflect.DeepEqual(crlf, cfg) {
		t.Fatalf("CRLF 与 LF 的解析结果不一致：%+v vs %+v", crlf, cfg)
	}
}

// TestLoad_ArrayWhereScalarExpected 钉住"给了数组而这里是标量"的错误信息
// 能说清当前类型（诊断力来自 kindName，不是冷冰冰的枚举值）。
func TestLoad_ArrayWhereScalarExpected(t *testing.T) {
	withConfig(t, "[model]\nname = [\"a\", \"b\"]\n")
	loadErr(t, 2, "字符串数组")
}

// TestAssign_RepoIndexOutOfRange 是白盒测试：tomlx 保证 `[[repo]]` 的 ArrayIndex
// 与段头顺序一致，这里显式验证"保证被打破"时是**报错**而不是越界 panic。
func TestAssign_RepoIndexOutOfRange(t *testing.T) {
	cfg := Config{}
	cases := []tomlx.Item{
		{Line: 4, Section: "repo", Array: true, ArrayIndex: 1, Key: "path", Kind: tomlx.KindString, Str: "a"},
		{Line: 9, Section: "repo", Array: true, ArrayIndex: 0, Key: "path", Kind: tomlx.KindString, Str: "a"},
	}
	for _, it := range cases {
		err := assign(&cfg, it)
		if err == nil {
			t.Fatalf("assign(%+v) = nil, want error", it)
		}
		var te *tomlx.Error
		if !errors.As(err, &te) || te.Line != it.Line {
			t.Fatalf("错误 = %v, want *tomlx.Error 且行号 %d", err, it.Line)
		}
	}
}
