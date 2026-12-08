// Package localcfg 读写**本机**配置 `<配置目录>/idx/config.toml`（ARCHITECTURE §2.2）。
//
// 唯一的写操作是 RemoveRepos（`idx repos rm` 用）：它按行原位删除 `[[repo]]` 段，
// 不重新序列化整份配置——注释与段顺序属于用户（见 remove.go 的边界规则）。
//
// 责任边界（§2.2「两个文件，两种责任」）：
//
//   - 这里是本机配置：模型地址 / 密钥的环境变量名 / 缓存目录 / 仓库清单。**不进版本控制**。
//   - 覆盖规则（后缀白名单、排除表）属于**项目**配置 `<root>/.idx.toml`，在 coverage 包。
//
// 判据不是偏好：覆盖规则决定覆盖集合，而 `dir` backend 的 `src_id` 就是覆盖集合的
// 清单 sha256——规则若只活在本机，`cp -r` 到另一台机器就会算出不同的哈希，I7′ 失效。
// 反过来，模型与仓库清单只对本机有意义，所以留在本机。
//
// # 本层不做默认值
//
// `timeout_seconds` / `retries` 的缺省是**运行时**概念（模型层怎么打电话），由 cmd 填。
// 放在这里会让"没配"和"配了等于默认值"变成同一件事，而 D21 的骨架降级恰恰要区分
// 这两者——这就是 Model.Present 存在的理由。
//
// 本层也不展开 `~`、不校验仓库路径是否存在：那是调用方的事。
//
// # 测试插入点
//
// `Dir()` 优先返回环境变量 `IDX_CONFIG_DIR`。它是**测试专用**插入点：否则测 Load
// 就得去动真实用户的 `~/.config`。约定与 `XDG_CONFIG_HOME` 同级——它替换的是
// **配置根**，配置文件仍然在 `<它>/idx/config.toml`。
//
// 扫描器用的是 internal/tomlx：本机配置与项目配置是同一门最小 TOML 子集，
// 两份扫描器必然漂移（M2 §3.3）。
package localcfg

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/HosheaLi/idx/internal/tomlx"
)

const (
	// subdir / fileName 拼出 `<配置目录>/idx/config.toml`（§2.2）。
	subdir   = "idx"
	fileName = "config.toml"

	// envConfigDir 是测试专用插入点（见包文档）；envXDG 是标准的环境变量。
	envConfigDir = "IDX_CONFIG_DIR"
	envXDG       = "XDG_CONFIG_HOME"

	sectionModel = "model"
	sectionCache = "cache"
	sectionRepo  = "repo"
)

// Model 是 `[model]` 段（§2.2）。**刻意与 modelfile.Config 分成两个结构**：
// 一个是"文件里长什么样"（含"这个段出现过没有"），一个是"运行时怎么用"；
// 合成一个会让 modelfile 被动依赖配置文件的存在。映射在 cmd，五行。
type Model struct {
	BaseURL        string
	Name           string
	APIKeyEnv      string
	TimeoutSeconds int
	Retries        int
	Present        bool // 文件里出现过 [model] 段（D21 的降级判据用它）
}

// Repo 是 `[[repo]]` 的一条（R3：`idx repos` 读它）。
type Repo struct {
	Path string
	Name string // 省略 → 目录基名（本层只返回空串，基名由调用方取）
}

// Config 是本机配置的全部内容。零值 = "没配过"。
type Config struct {
	Model    Model
	CacheDir string
	Repos    []Repo
}

// Dir 返回配置目录：$IDX_CONFIG_DIR → $XDG_CONFIG_HOME → ~/.config。
//
// 三者都取不到（HOME 也没了）时返回 ""，由 Load 报错。**不**静默回落到相对路径：
// 那会去读当前工作目录下的 `idx/config.toml`，是"读了一个不存在的配置"里最坏的一种
// （用户以为自己配了，其实读的是别人机器上的相对位置）。
func Dir() string {
	if d := os.Getenv(envConfigDir); d != "" {
		return d
	}
	if d := os.Getenv(envXDG); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config")
}

// Path 返回配置文件的完整路径（`<Dir()>/idx/config.toml`）。
// Dir() 为空时返回 ""。
//
// 布局只有这一处定义：CLI 想打印"我读的是哪个文件"时不必自己拼一遍路径
// （拼错了就是另一种"读了一个不存在的配置"）。
func Path() string {
	dir := Dir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, subdir, fileName)
}

// Load 读 <配置目录>/idx/config.toml。文件不存在 → 零值 Config（**不是错误**：
// 没配过模型是合法状态，D21 的骨架降级路径就靠它）。
// 语法错误 / 形状合法的未知键 → *tomlx.Error（指出行号），exit 2 由调用方决定。
func Load() (Config, error) {
	path := Path()
	if path == "" {
		return Config{}, fmt.Errorf(
			"无法确定配置目录：$%s / $%s / $HOME 都没有设置", envConfigDir, envXDG)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Config{}, nil
		}
		// 存在但读不了（权限 / 是目录 / IO 错）：报错，不静默当成"没配过"。
		return Config{}, fmt.Errorf("读取 %s 失败：%w", path, err)
	}

	cfg, err := parse(string(data))
	if err != nil {
		// `<文件>:<行号>: <说明>` —— 编辑器与 grep 都能直接跳转。
		return Config{}, fmt.Errorf("%s:%w", path, err)
	}
	return cfg, nil
}

// errAt 构造带行号的配置错误；类型与语法错误统一成 *tomlx.Error，
// 让调用方用 errors.As 一处判断（§2.2「配置错误一律指出出错的那一行」）。
func errAt(line int, format string, args ...any) error {
	return &tomlx.Error{Line: line, Msg: fmt.Sprintf(format, args...)}
}

// knownSections 是 config.toml 认识的段；不在表里的一律报错（决策 D6 的精神：
// 静默忽略未知段会让用户以为模型配置生效了）。
var knownSections = map[string]bool{
	sectionModel: true,
	sectionCache: true,
	sectionRepo:  true,
}

// parse 扫描并校验 config.toml。所有错误都带行号。
func parse(text string) (Config, error) {
	doc, err := tomlx.Parse(text)
	if err != nil {
		return Config{}, err
	}

	repoLines := make([]int, 0, 2)
	hasModel := false
	for _, sec := range doc.Sections {
		if !knownSections[sec.Name] {
			return Config{}, errAt(sec.Line,
				"未知段 [%s]（config.toml 只支持 [model] / [cache] / [[repo]]，§2.2）", sec.Name)
		}
		switch {
		case sec.Name == sectionRepo && !sec.Array:
			return Config{}, errAt(sec.Line, "段 [repo] 应当是数组表 [[repo]]（可以有多个仓库，§2.2）")
		case sec.Name != sectionRepo && sec.Array:
			return Config{}, errAt(sec.Line, "段 [[%s]] 应当是普通段 [%s]（%s 只能有一个，§2.2）",
				sec.Name, sec.Name, sec.Name)
		case sec.Name == sectionRepo:
			repoLines = append(repoLines, sec.Line)
		case sec.Name == sectionModel:
			hasModel = true
		}
	}

	var cfg Config
	if n := len(repoLines); n > 0 {
		// 先按段头数量开好位置：`[[repo]]` 里一个键都没写时它不产生 Item，
		// 但它仍然是一条（不完整的）仓库声明，必须能被"缺 path"这条检查看见。
		cfg.Repos = make([]Repo, n)
	}
	for _, it := range doc.Items {
		if err := assign(&cfg, it); err != nil {
			return Config{}, err
		}
	}
	for i, line := range repoLines {
		if cfg.Repos[i].Path == "" {
			return Config{}, errAt(line, "[[repo]] 缺少 path（仓库清单里一条没有路径的声明没有意义）")
		}
	}

	// Present 看**段头**而不是键：写了 `[model]` 却还没填任何键，也说明用户
	// 打算配模型（D21 据此决定走真实模型还是骨架降级）。
	cfg.Model.Present = hasModel
	return cfg, nil
}

// assign 把一个 Item 落到 Config 上，并做类型与键名校验（带行号）。
func assign(cfg *Config, it tomlx.Item) error {
	switch it.Section {
	case sectionRepo:
		// tomlx 的 ArrayIndex 从 1 开始，且与段头出现顺序一致（见 tomlx.Doc.Sections）。
		idx := it.ArrayIndex - 1
		if idx < 0 || idx >= len(cfg.Repos) {
			// 只可能在同一文本先出现键、后出现段头的非法顺序下发生；
			// tomlx 保证不会，这里显式失败而不是越界 panic。
			return errAt(it.Line, "[[repo]] 段的状态与解析结果不一致（内部错误）")
		}
		switch it.Key {
		case "path":
			return setString(&cfg.Repos[idx].Path, it)
		case "name":
			return setString(&cfg.Repos[idx].Name, it)
		default:
			return errAt(it.Line, "未知键 %s：[[repo]] 段只支持 path / name（§2.2）", it.Key)
		}

	case sectionModel:
		switch it.Key {
		case "base_url":
			return setString(&cfg.Model.BaseURL, it)
		case "name":
			return setString(&cfg.Model.Name, it)
		case "api_key_env":
			return setString(&cfg.Model.APIKeyEnv, it)
		case "timeout_seconds":
			return setNonNegativeInt(&cfg.Model.TimeoutSeconds, it)
		case "retries":
			return setNonNegativeInt(&cfg.Model.Retries, it)
		default:
			return errAt(it.Line, "未知键 %s：[model] 段只支持 base_url / name / api_key_env / "+
				"timeout_seconds / retries（§2.2）", it.Key)
		}

	case sectionCache:
		if it.Key != "dir" {
			return errAt(it.Line, "未知键 %s：[cache] 段只支持 dir（§2.2）", it.Key)
		}
		return setString(&cfg.CacheDir, it)

	default: // 顶层（tomlx 的 Section == ""）
		return errAt(it.Line, "未知键 %s：config.toml 顶层不放键，请写进 [model] / [cache] / [[repo]]（§2.2）", it.Key)
	}
}

// setString 要求值是字符串，并写入目标字段。
func setString(dst *string, it tomlx.Item) error {
	if it.Kind != tomlx.KindString {
		return errAt(it.Line, "%s 的值必须是字符串（当前是 %s）", it.Key, kindName(it.Kind))
	}
	*dst = it.Str
	return nil
}

// setNonNegativeInt 要求值是非负整数。
//
// 负数不是"另一种写法"，是写错了：超时 -3 秒、重试 -1 次都没有意义，
// 静默当成 0 会让"我明明配了"变成一次困惑。
func setNonNegativeInt(dst *int, it tomlx.Item) error {
	if it.Kind != tomlx.KindInt {
		return errAt(it.Line, "%s 的值必须是整数（当前是 %s）", it.Key, kindName(it.Kind))
	}
	if it.Int < 0 {
		return errAt(it.Line, "%s 不能为负（%d）", it.Key, it.Int)
	}
	*dst = int(it.Int)
	return nil
}

// kindName 把值类型翻成给用户看的词（错误信息里"当前是布尔"比"kind=2"有用）。
func kindName(k tomlx.Kind) string {
	switch k {
	case tomlx.KindString:
		return "字符串"
	case tomlx.KindInt:
		return "整数"
	case tomlx.KindBool:
		return "布尔"
	case tomlx.KindStringArray:
		return "字符串数组"
	default:
		return "未知类型"
	}
}
