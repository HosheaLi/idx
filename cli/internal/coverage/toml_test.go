package coverage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/tomlx"
)

// writeConfig 把一段 .idx.toml 内容写进一个临时项目根，返回根目录。
// 每个用例一个新目录 —— 测试之间不共享可变状态（TESTING §4.2）。
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".idx.toml"), []byte(body), 0o644); err != nil {
		t.Fatalf("写夹具失败: %v", err)
	}
	return root
}

// loadErr 断言 LoadRules 返回错误，并且错误里带上文件路径与指定行号。
func loadErr(t *testing.T, root string, wantLine int) error {
	t.Helper()
	_, err := LoadRules(root)
	if err == nil {
		t.Fatalf("LoadRules(%q) = nil error, want error", root)
	}
	want := ":" + itoa(wantLine) + ":"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("错误信息 %q 未指出行号（want 含 %q）", err.Error(), want)
	}
	if !strings.Contains(err.Error(), ".idx.toml") {
		t.Fatalf("错误信息 %q 未指出是哪个文件", err.Error())
	}
	return err
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// TestLoadRules_NoFileUsesBuiltinDefaults 钉住"文件不存在 = 内置默认"（§2.2 / 冻结 §3.3）。
func TestLoadRules_NoFileUsesBuiltinDefaults(t *testing.T) {
	root := t.TempDir() // 没有 .idx.toml
	r, err := LoadRules(root)
	if err != nil {
		t.Fatalf("LoadRules = %v, want nil（文件不存在不是错误）", err)
	}
	if !reflect.DeepEqual(r, DefaultRules()) {
		t.Fatalf("LoadRules = %+v, want %+v", r, DefaultRules())
	}
	if got := r.Fingerprint(); got != specFingerprint {
		t.Fatalf("Fingerprint = %q, want %q", got, specFingerprint)
	}

	// 默认值必须是副本：就地改一个调用方的切片，不能污染进程内其他调用者。
	r.Extensions[0] = "zzz"
	r.Exclude[0] = "zzz"
	if DefaultRules().Extensions[0] == "zzz" || DefaultRules().Exclude[0] == "zzz" {
		t.Fatal("DefaultRules 返回了共享切片：调用方就地修改污染了全局默认")
	}
}

// TestLoadRules_SpecExample 用 ARCHITECTURE §2.2 的 .idx.toml 示例**逐字**驱动解析器。
func TestLoadRules_SpecExample(t *testing.T) {
	// 下面这段与 §2.2 的示例逐字一致（含注释、跨行数组）。
	const specToml = `# 数据源。省略 = 现场探测（.git/ → git，.svn/ → svn，都没有 → dir）
backend = "git"

[coverage]
# 单文件体积上限（字节）。省略 = 262144（256 KB）
max_file_bytes = 262144

# 后缀白名单。省略 = 内置默认（§9.1）。
# **给出即整体替换**——不做"追加"：白名单是个可枚举集合，
# 两种合并语义叠在一起，就没人算得出"到底包含哪些后缀"。
extensions = ["go", "py", "ts", "tsx", "js", "jsx", "java", "kt",
              "rs", "rb", "c", "h", "cpp", "swift", "md", "toml",
              "yaml", "yml", "json", "xml", "properties", "html",
              "css", "scss", "sql", "jsp", "ftl"]

# 额外排除规则。**追加到内置排除表**（语义见下）。
exclude = ["gen/", "*.pb.go"]

# 可选预设。省略 = 不开。目前只有一个取值。
preset = "vendor-libs"
`
	r, err := LoadRules(writeConfig(t, specToml))
	if err != nil {
		t.Fatalf("LoadRules = %v, want nil", err)
	}

	if r.Backend != "git" {
		t.Errorf("Backend = %q, want git", r.Backend)
	}
	if r.MaxFileBytes != 262144 {
		t.Errorf("MaxFileBytes = %d, want 262144", r.MaxFileBytes)
	}

	// 示例里的 27 个后缀必须与 §2.2/§9.1 的默认集**同一个集合**——
	// 这条断言是跨文档核对：默认集若漏列，这里也会红。
	gotExt, wantExt := append([]string{}, r.Extensions...), append([]string{}, defaultExtensions...)
	sort.Strings(gotExt)
	sort.Strings(wantExt)
	if !reflect.DeepEqual(gotExt, wantExt) {
		t.Errorf("示例白名单与默认集不是同一集合\n got %q\nwant %q", gotExt, wantExt)
	}

	// exclude 是**追加**：内置默认在前，用户项在后。
	wantExclude := append(append([]string{}, defaultExclude...), "gen/", "*.pb.go")
	if !reflect.DeepEqual(r.Exclude, wantExclude) {
		t.Errorf("Exclude = %q\n want %q", r.Exclude, wantExclude)
	}
	if !reflect.DeepEqual(r.Presets, []string{"vendor-libs"}) {
		t.Errorf("Presets = %q, want [vendor-libs]", r.Presets)
	}
	if err := r.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

// TestLoadRules_WhitelistReplacesNotAppends 钉住白名单的**整体替换**语义（§2.2）。
func TestLoadRules_WhitelistReplacesNotAppends(t *testing.T) {
	r, err := LoadRules(writeConfig(t, "[coverage]\nextensions = [\"lua\"]\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	if !reflect.DeepEqual(r.Extensions, []string{"lua"}) {
		t.Fatalf("Extensions = %q, want [lua]（给出即整体替换，不追加 go/py/…）", r.Extensions)
	}
}

// TestLoadRules_ExcludeAppendsToBuiltin 钉住 exclude 的**追加**语义（§2.2）。
func TestLoadRules_ExcludeAppends(t *testing.T) {
	r, err := LoadRules(writeConfig(t, "[coverage]\nexclude = [\"gen/\", \"*.pb.go\"]\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	if len(r.Exclude) <= len(defaultExclude) {
		t.Fatalf("Exclude = %q：用户规则必须追加到内置表之后", r.Exclude)
	}
	for _, builtin := range defaultExclude {
		found := false
		for _, got := range r.Exclude {
			if got == builtin {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("内置排除 %q 被用户配置挤掉了（没有任何键能减内置表，§2.2）", builtin)
		}
	}
	// 指纹必须因为追加而变 —— 否则规则变更不可检出。
	if r.Fingerprint() == specFingerprint {
		t.Error("追加 exclude 后指纹没变")
	}
}

// TestLoadRules_OmittedKeysKeepDefaults 钉住"省略 = 内置默认"逐键成立。
func TestLoadRules_OmittedKeysKeepDefaults(t *testing.T) {
	r, err := LoadRules(writeConfig(t, "backend = \"svn\"\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	if r.Backend != "svn" {
		t.Errorf("Backend = %q, want svn", r.Backend)
	}
	d := DefaultRules()
	if r.MaxFileBytes != d.MaxFileBytes || !reflect.DeepEqual(r.Extensions, d.Extensions) ||
		!reflect.DeepEqual(r.Exclude, d.Exclude) || len(r.Presets) != 0 {
		t.Errorf("省略的键没有回落到内置默认：%+v", r)
	}
	// backend 不进覆盖规则：改它不该改 cov（否则换种枚举方式就报 OVERDUE）。
	if r.Fingerprint() != d.Fingerprint() {
		t.Errorf("backend 影响了 cov：%q vs %q", r.Fingerprint(), d.Fingerprint())
	}
}

// TestLoadRules_NormalizesExtensions 钉住后缀的规范化：小写、不带点（§2.2）。
// 归一化的是**写法**（Go/.go/go 是同一个后缀），不是语义——未知后缀照样进白名单。
func TestLoadRules_NormalizesExtensions(t *testing.T) {
	r, err := LoadRules(writeConfig(t, "[coverage]\nextensions = [\"Go\", \".PY\", \"ts\"]\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	if !reflect.DeepEqual(r.Extensions, []string{"go", "py", "ts"}) {
		t.Fatalf("Extensions = %q, want [go py ts]", r.Extensions)
	}
	// 「Go」与「go」必须给出同一个 cov。
	other, err := LoadRules(writeConfig(t, "[coverage]\nextensions = [\"go\", \"py\", \"ts\"]\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	if r.Fingerprint() != other.Fingerprint() {
		t.Errorf("同一套后缀的两种写法算出不同 cov：%q vs %q", r.Fingerprint(), other.Fingerprint())
	}
}

// TestLoadRules_PresetForms 钉住 preset 的两种合法写法（单串 / 数组）。
func TestLoadRules_PresetForms(t *testing.T) {
	single, err := LoadRules(writeConfig(t, "[coverage]\npreset = \"vendor-libs\"\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	list, err := LoadRules(writeConfig(t, "[coverage]\npreset = [\"vendor-libs\"]\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	if !reflect.DeepEqual(single.Presets, []string{"vendor-libs"}) ||
		!reflect.DeepEqual(list.Presets, []string{"vendor-libs"}) {
		t.Fatalf("Presets = %q / %q, want 都是 [vendor-libs]", single.Presets, list.Presets)
	}
	if single.Fingerprint() != list.Fingerprint() {
		t.Errorf("两种写法应给出同一个 cov：%q vs %q", single.Fingerprint(), list.Fingerprint())
	}
	if single.Fingerprint() == specFingerprint {
		t.Error("开启预设后 cov 必须变（preset: 行进指纹，§2.2）")
	}
}

// TestLoadRules_CommentsAndEmptyFile 钉住注释/空行/行内注释，# 在字符串里是字面量。
func TestLoadRules_CommentsAndEmptyFile(t *testing.T) {
	empty, err := LoadRules(writeConfig(t, "# 只有注释\n\n   \n"))
	if err != nil {
		t.Fatalf("LoadRules = %v, want nil", err)
	}
	if !reflect.DeepEqual(empty, DefaultRules()) {
		t.Fatalf("只有注释的配置 = %+v, want 内置默认", empty)
	}

	r, err := LoadRules(writeConfig(t, "[coverage]\nexclude = [\"a#b\"] # 行内注释\n"))
	if err != nil {
		t.Fatalf("LoadRules = %v", err)
	}
	if got := r.Exclude[len(r.Exclude)-1]; got != "a#b" {
		t.Fatalf("字符串里的 # 被当成注释吃掉了：最后一条规则 = %q, want a#b", got)
	}
}

// TestLoadRules_UnreadableFileIsError 钉住"存在但读不了"**不能**静默取默认。
// 静默取默认会把"我明明排除了 gen/ 却没生效"变成一次长时间的困惑（§2.2）。
func TestLoadRules_UnreadableFileIsError(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".idx.toml"), 0o755); err != nil {
		t.Fatalf("建夹具失败: %v", err)
	}
	_, err := LoadRules(root)
	if err == nil {
		t.Fatal("LoadRules = nil, want error（.idx.toml 读不了时必须报错）")
	}
	if !strings.Contains(err.Error(), ".idx.toml") {
		t.Fatalf("错误信息 %q 未指出出错的文件", err.Error())
	}
}

// TestLoadRules_SyntaxErrors 钉住"未知键 / 未知语法一律报错并指出行号"（决策 D6）。
func TestLoadRules_SyntaxErrors(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantLine int
		wantMsg  string
	}{
		{"未知键（拼错 max_file_bytes）", "# c\n# c\nmax_file_byte = 1\n", 3, "max_file_byte"},
		{"未知段", "backend = \"git\"\n[modell]\n", 2, "modell"},
		{"未知键在 coverage 段", "backend = \"git\"\n[coverage]\nfoo = 1\n", 3, "foo"},
		{"顶层不认识 coverage 的键之外的东西", "nope = \"x\"\n", 1, "nope"},
		{"字符串缺引号", "backend = git\n", 1, "backend"},
		{"字符串只开不闭", "backend = \"git\n", 1, "backend"},
		{"缺值", "backend =\n", 1, "backend"},
		{"缺键", "= \"git\"\n", 1, ""},
		{"没有等号", "backend \"git\"\n", 1, ""},
		{"行尾多余内容", "backend = \"git\" extra\n", 1, ""},
		{"整数字段给了字符串", "max_file_bytes = \"262144\"\n", 1, "max_file_bytes"},
		{"整数字段给了标识符", "max_file_bytes = 256k\n", 1, "max_file_bytes"},
		{"数组字段给了字符串", "exclude = \"gen/\"\n", 1, "exclude"},
		{"数组未闭合", "backend = \"git\"\nextensions = [\"go\",\n", 2, "数组"},
		{"数组项不是字符串", "exclude = [1]\n", 1, "exclude"},
		{"数组项语法错误", "exclude = [\"a\" \"b\"]\n", 1, ""},
		{"重复的键", "backend = \"git\"\nbackend = \"svn\"\n", 2, "重复"},
		{"重复的段", "[coverage]\n[coverage]\n", 2, "重复"},
		{"段头有多余内容", "[coverage] x\n", 1, ""},
		{"空段名", "[]\n", 1, "段头"},
		{"段头缺右括号", "[coverage\n", 1, "]"},
		{"数组空项", "exclude = [,\"gen/\"]\n", 1, "空项"},
		{"数组项之间没有逗号", "exclude = [\"a\",,\"b\"]\n", 1, "空项"},
		{"数组没闭合就到文件尾", "backend = \"git\"\nexclude = [\"a\",", 2, "数组"},
		{"不支持的转义", "exclude = [\"a\\qb\"]\n", 1, ""},
		{"孤立的反斜杠结尾", "exclude = [\"a\\\"]\n", 1, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := loadErr(t, writeConfig(t, c.body), c.wantLine)
			if c.wantMsg != "" && !strings.Contains(err.Error(), c.wantMsg) {
				t.Fatalf("错误信息 %q 未含 %q", err.Error(), c.wantMsg)
			}
		})
	}
}

// TestLoadRules_ValueErrors 钉住"形状合法但值非法"也报错并指出行号——
// 静默取默认或静默忽略正是 §2.2 点名的困惑来源。
func TestLoadRules_ValueErrors(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantLine int
		wantMsg  string
	}{
		{"backend 不认识", "[coverage]\nbackend = \"hg\"\n", 2, "backend"},
		{"体积上限为 0", "[coverage]\nmax_file_bytes = 0\n", 2, "体积"},
		{"体积上限为负", "[coverage]\nmax_file_bytes = -5\n", 2, "体积"},
		{"预设不认识", "[coverage]\npreset = \"mega-libs\"\n", 2, "mega-libs"},
		{"预设空数组", "[coverage]\npreset = []\n", 2, "preset"},
		{"预设类型不对", "[coverage]\npreset = 1\n", 2, "preset"},
		{"非法排除形态（文档点名的 src/*.go）", "[coverage]\nexclude = [\"src/*.go\"]\n", 2, "src/*.go"},
		{"绝对路径排除规则", "[coverage]\nexclude = [\"/tmp/gen/\"]\n", 2, "绝对路径"},
		{"空排除规则", "[coverage]\nexclude = [\"\"]\n", 2, "空"},
		{"空后缀", "[coverage]\nextensions = [\"\"]\n", 2, "后缀"},
		{"空数组", "[coverage]\nextensions = []\n", 2, "后缀"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := loadErr(t, writeConfig(t, c.body), c.wantLine)
			if !strings.Contains(err.Error(), c.wantMsg) {
				t.Fatalf("错误信息 %q 未含 %q", err.Error(), c.wantMsg)
			}
		})
	}
}

// TestLoadRules_MultiLineArrayLineNumbers 钉住跨行数组里的错误报在**真正出错的那一行**。
func TestLoadRules_MultiLineArrayLineNumbers(t *testing.T) {
	body := `backend = "git"
[coverage]
extensions = ["go",
              "py",
              "src/*.go"]
`
	err := loadErr(t, writeConfig(t, body), 5)
	if !strings.Contains(err.Error(), "src/*.go") {
		t.Fatalf("错误信息 %q 未指出出错的数组项", err.Error())
	}
}

// TestLoadRules_TypeMismatchAndArraySection 补齐"类型不符 / 数组表"这几条错误分支。
//
// 它们都是"静默失效"的反面：配置写错了，必须报错并指出行号（§2.2）。
func TestLoadRules_TypeMismatchAndArraySection(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantLine int
		wantMsg  string
	}{
		{"backend 给了整数", "backend = 42\n", 1, "字符串"},
		{"backend 值不认识（顶层）", "backend = \"hg\"\n", 1, "backend"},
		{"max_file_bytes 给了字符串", "[coverage]\nmax_file_bytes = \"262144\"\n", 2, "整数"},
		{"extensions 给了字符串而不是数组", "[coverage]\nextensions = \"go\"\n", 2, "数组"},
		{"exclude 给了字符串而不是数组", "[coverage]\nexclude = \"gen/\"\n", 2, "数组"},
		{"preset 给了整数", "[coverage]\npreset = 1\n", 2, "preset"},
		{"[[coverage]] 数组表不是 .idx.toml 的形态", "[[coverage]]\nmax_file_bytes = 1\n", 1, "合法形态"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := loadErr(t, writeConfig(t, c.body), c.wantLine)
			if !strings.Contains(err.Error(), c.wantMsg) {
				t.Fatalf("错误信息 %q 未含 %q", err.Error(), c.wantMsg)
			}
		})
	}
}

// TestAssign_ArrayEntriesFallback 是白盒测试：tomlx 同时给 `Array_`（冻结的文本视图）
// 与 `ArrayItems`（带行号视图）。万一将来两者脱节（只填了文本视图），
// 领域校验必须退化成"用键所在行"而不是 panic 或静默漏检。
func TestAssign_ArrayEntriesFallback(t *testing.T) {
	var cfg configValues
	ok := tomlx.Item{
		Line: 7, Section: "coverage", Key: "exclude",
		Kind: tomlx.KindStringArray, Array_: []string{"gen/", "*.pb.go"},
	}
	if err := assign(&cfg, ok); err != nil {
		t.Fatalf("assign = %v, want nil", err)
	}
	if !reflect.DeepEqual(cfg.exclude, []string{"gen/", "*.pb.go"}) {
		t.Fatalf("exclude = %q", cfg.exclude)
	}

	bad := tomlx.Item{
		Line: 9, Section: "coverage", Key: "exclude",
		Kind: tomlx.KindStringArray, Array_: []string{"src/*.go"},
	}
	var cfg2 configValues
	err := assign(&cfg2, bad)
	if err == nil {
		t.Fatal("非法排除规则应当报错")
	}
	var te *tomlx.Error
	if !errors.As(err, &te) {
		t.Fatalf("错误类型 = %T, want *tomlx.Error（错误形状必须统一）", err)
	}
	if te.Line != 9 {
		t.Fatalf("退化路径的错误行号 = %d, want 9（键所在行）", te.Line)
	}
}
