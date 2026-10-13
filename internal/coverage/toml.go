package coverage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/tomlx"
)

// ConfigFileName 是项目配置文件的名字：`<root>/.idx.toml`（§2.2）。
//
// 它必须随项目进版本控制：规则决定覆盖集合，而 dir backend 的 src_id 就是
// 覆盖集合的清单 sha256——规则只活在本机全局配置里，`cp -r` 到另一台机器
// 就会算出不同的哈希，I7′ 当场失效（§2.2）。
const ConfigFileName = ".idx.toml"

// LoadRules 读 <root>/.idx.toml。文件不存在 = 内置默认；存在但非法 = error（exit 2）。
//
// 三态是刻意的（§2.2「优先级与错误」）：
//
//	不存在      → 内置默认（绝大多数项目不开这个文件）
//	存在且合法  → 解析结果
//	存在但读不了/语法错/未知键/值非法 → error，且错误信息里带 `<文件>:<行号>`
//
// 绝不"静默取默认"：那会把「我明明排除了 gen/ 却没生效」变成一次长时间的困惑，
// 而拼错 `max_file_byte` 正是这类困惑的典型来源。
//
// 语法与结构（引号、数组、段头、行号）由 internal/tomlx 扫描；本文件只做
// **领域**校验（.idx.toml 认识哪些键、值该是哪种类型）。两个配置文件的扫描器
// 只有一份——两份实现必然漂移（M2 §3.3）。
func LoadRules(root string) (Rules, error) {
	path := filepath.Join(root, ConfigFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return DefaultRules(), nil
		}
		// 存在但读不了（权限/是目录/IO 错）：报错，不回落默认。
		return Rules{}, fmt.Errorf("读取 %s 失败：%w", path, err)
	}

	rules, err := parseRules(string(data))
	if err != nil {
		// 错误串拼成 `<路径>:<行号>: <说明>` —— 编辑器与 grep 都能直接跳转。
		// tomlx.Error 与本地领域错误的 Error() 都是 `<行号>: <说明>`，
		// 所以两种来源的错误在这里得到同一种形状。
		return Rules{}, fmt.Errorf("%s:%w", path, err)
	}
	return rules, nil
}

// errAt 构造一个带行号的配置错误。
//
// 行号是**必需**信息而不是锦上添花：TOML 配置错误的可操作性完全取决于
// "哪一行"，而没有行号的报错等于让用户自己数行（决策 D6）。
// 类型用 tomlx.Error，让语法错误与领域错误在调用方眼里是同一种东西。
func errAt(line int, format string, args ...any) error {
	return &tomlx.Error{Line: line, Msg: fmt.Sprintf(format, args...)}
}

// configValues 是解析出的**显式**配置。每个 hasX 区分"省略"（回落内置默认）
// 与"显式给值"——两者的语义不同，用一个零值无法区分。
type configValues struct {
	backend    string
	hasBackend bool

	maxBytes int64
	hasMax   bool

	extensions []string
	hasExt     bool

	exclude    []string
	hasExclude bool

	presets   []string
	hasPreset bool
}

// rules 把显式配置叠加到内置默认上。合并语义（§2.2）：
// 白名单**整体替换**，排除表**追加**，其余逐键回落。
func (cfg configValues) rules() (Rules, error) {
	r := DefaultRules()
	if cfg.hasBackend {
		r.Backend = indexfile.Kind(cfg.backend)
	}
	if cfg.hasMax {
		r.MaxFileBytes = cfg.maxBytes
	}
	if cfg.hasExt {
		r.Extensions = cfg.extensions
	}
	if cfg.hasExclude {
		// 追加：没有任何键能删掉内置排除表的条目（它们是防自漂移的结构要求）。
		r.Exclude = append(r.Exclude, cfg.exclude...)
	}
	if cfg.hasPreset {
		r.Presets = cfg.presets
	}
	// 兜底复核：上面的逐键校验都带行号，这里只防"将来加了键却忘了校验"。
	if err := r.Validate(); err != nil {
		return Rules{}, err
	}
	return r, nil
}

// sectionCoverage 是 .idx.toml 里唯一支持的段（§2.2）。
const sectionCoverage = "coverage"

// coverageKeys 是 [coverage] 段认识的键；不在表里的一律报错（决策 D6）。
var coverageKeys = map[string]bool{
	"max_file_bytes": true,
	"extensions":     true,
	"exclude":        true,
	"preset":         true,
}

// parseRules 扫描 .idx.toml 并做领域校验。所有错误都带行号。
func parseRules(text string) (Rules, error) {
	doc, err := tomlx.Parse(text)
	if err != nil {
		return Rules{}, err
	}

	// 段头必须先验：键值对会带出它所属的段，但**空段头**（写了 `[modell]` 之后
	// 什么都没写）不会产生任何 Item——只有段头清单看得见它。
	// 漏掉这一条，"段名拼错 + 段内还没来得及写键"就会静默通过（§2.2 最反对的那种）。
	for _, sec := range doc.Sections {
		if sec.Array {
			return Rules{}, errAt(sec.Line,
				"段 [[%s]] 不是 .idx.toml 的合法形态（只支持 [coverage]；数组表是 config.toml 的 [[repo]]）", sec.Name)
		}
		if sec.Name != sectionCoverage {
			return Rules{}, errAt(sec.Line,
				"未知段 [%s]（.idx.toml 只支持 [coverage]；模型与仓库清单在 ~/.config/idx/config.toml，§2.2）", sec.Name)
		}
	}

	var cfg configValues
	for _, it := range doc.Items {
		if err := assign(&cfg, it); err != nil {
			return Rules{}, err
		}
	}
	return cfg.rules()
}

// arrayEntries 返回字符串数组的（文本，行号）对。
//
// tomlx 同时产出 Array_（冻结签名的文本视图）与 ArrayItems（带行号视图）；
// 万一将来只填了前者，退化成"用键所在行"——错误定位变粗，但不会 panic。
func arrayEntries(it tomlx.Item) []tomlx.ArrayItem {
	if len(it.ArrayItems) == len(it.Array_) {
		return it.ArrayItems
	}
	entries := make([]tomlx.ArrayItem, 0, len(it.Array_))
	for _, s := range it.Array_ {
		entries = append(entries, tomlx.ArrayItem{Text: s, Line: it.Line})
	}
	return entries
}

// assign 把一个扫描出的 Item 落到 configValues 上，并做**语义**校验（带行号）。
func assign(cfg *configValues, it tomlx.Item) error {
	section, key, line := it.Section, it.Key, it.Line

	// `backend` 是顶层键；写在 [coverage] 里是常见错误，单独给一句可操作的提示。
	if key == "backend" && section != "" {
		return errAt(line, "backend 是顶层键，不能写在 [%s] 段里（§2.2 的示例把它放在文件开头）", section)
	}
	// 顶层只认识 backend；把 [coverage] 的键写到顶层时也要说清楚它该去哪。
	if section == "" {
		if coverageKeys[key] {
			return errAt(line, "%s 属于 [coverage] 段（顶层只支持 backend，§2.2）", key)
		}
		if key != "backend" {
			return errAt(line, "未知键 %s：.idx.toml 顶层只支持 backend（§2.2）", key)
		}
		if it.Kind != tomlx.KindString {
			return errAt(line, "backend 的值必须是字符串（git / svn / dir）")
		}
		switch indexfile.Kind(it.Str) {
		case indexfile.KindGit, indexfile.KindSVN, indexfile.KindDir:
		default:
			return errAt(line, "backend %q 不认识（只支持 git / svn / dir；省略则由现场探测决定，§3.0.1）", it.Str)
		}
		cfg.backend, cfg.hasBackend = it.Str, true
		return nil
	}

	// section == sectionCoverage
	if !coverageKeys[key] {
		return errAt(line, "未知键 %s：[coverage] 段只支持 max_file_bytes / extensions / exclude / preset"+
			"（拼错一个字母就会静默失效，所以这里报错而不是忽略，§2.2）", key)
	}

	switch key {
	case "max_file_bytes":
		if it.Kind != tomlx.KindInt {
			return errAt(line, "max_file_bytes 的值必须是整数（字节数，如 262144）")
		}
		if it.Int <= 0 {
			return errAt(line, "体积上限必须是正整数（%d）：0 不是「不限」，它会让每个非空文件都被排除", it.Int)
		}
		cfg.maxBytes, cfg.hasMax = it.Int, true
		return nil

	case "extensions":
		if it.Kind != tomlx.KindStringArray {
			return errAt(line, `extensions 的值必须是字符串数组（如 ["go", "py"]）`)
		}
		entries := arrayEntries(it)
		if len(entries) == 0 {
			return errAt(line, "extensions（后缀白名单）不能是空数组：空白名单会排除所有文件（要「只要默认」就省略这个键）")
		}
		norm := make([]string, 0, len(entries))
		for _, item := range entries {
			// 规范化的是**写法**：`Go` / `.go` / `go` 是同一个后缀。
			// 语义(哪些后缀进白名单)完全按用户写的来，不做任何猜测。
			ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item.Text)), ".")
			if ext == "" {
				return errAt(item.Line, "后缀白名单里有空项：空后缀会匹配到没有后缀的文件（如 LICENSE）")
			}
			if strings.Contains(ext, "/") {
				return errAt(item.Line, "后缀 %q 含 /：后缀是文件扩展名，路径匹配请用 exclude 规则（§2.2）", item.Text)
			}
			norm = append(norm, ext)
		}
		cfg.extensions, cfg.hasExt = norm, true
		return nil

	case "exclude":
		if it.Kind != tomlx.KindStringArray {
			return errAt(line, `exclude 的值必须是字符串数组（如 ["gen/", "*.pb.go"]）`)
		}
		values := make([]string, 0, len(it.Array_))
		for _, item := range arrayEntries(it) {
			if err := validateExcludeRule(item.Text); err != nil {
				return errAt(item.Line, "%v", err)
			}
			values = append(values, item.Text)
		}
		cfg.exclude, cfg.hasExclude = values, true
		return nil

	case "preset":
		names, err := presetNames(it)
		if err != nil {
			return err
		}
		cfg.presets, cfg.hasPreset = names, true
		return nil
	}
	return nil // 不可达：coverageKeys 已穷尽上面的 case
}

// presetNames 接受 `preset = "vendor-libs"` 与 `preset = ["vendor-libs"]` 两种写法。
//
// 两种写法语义相同（都是"启用这些预设"），接受它们不是宽容模式：
// 名字不认识照样报错。
func presetNames(it tomlx.Item) ([]string, error) {
	type named struct {
		name string
		line int
	}
	var list []named
	switch it.Kind {
	case tomlx.KindString:
		list = []named{{it.Str, it.Line}}
	case tomlx.KindStringArray:
		entries := arrayEntries(it)
		if len(entries) == 0 {
			return nil, errAt(it.Line, "preset 不能是空数组（不启用预设请省略这个键）")
		}
		for _, e := range entries {
			list = append(list, named{e.Text, e.Line})
		}
	default:
		return nil, errAt(it.Line, "preset 的值必须是字符串或字符串数组（目前只有 vendor-libs）")
	}

	names := make([]string, 0, len(list))
	for _, n := range list {
		if _, ok := knownPresets[n.name]; !ok {
			return nil, errAt(n.line, "预设 %q 不认识（目前只有 vendor-libs，且默认不开；§9.1.1）", n.name)
		}
		names = append(names, n.name)
	}
	return names, nil
}
