package modelfile

import "strings"

// Config 是模型层的全部配置（`~/.config/idx/config.toml` 的 `[model]` 段，§2.2）。
// 由 internal/cmd 从 internal/localcfg 映射而来（两个包不互相 import：一个是"文件形状"，
// 一个是"运行时形状"，映射只有五行）。
//
// **零值 = 缺省**：字段留空时由本包的构造函数补上下面这套默认值。这个口径写在字段注释里，
// 而 localcfg **刻意不做默认值**（"缺省"是运行时概念，冻结文档 §3.3），所以两份默认值
// 只会存在一处——就是这里。
//
// 已知规格缺口（已记入任务报告）：`Retries = 0` 与"没配"无法区分，所以**没法表达
// "不重试"**（0 会被补成 2）。冻结签名里没有指针/可选类型，改它要动接口，故不做取舍。
type Config struct {
	BaseURL        string // 默认 "https://api.deepseek.com/v1"
	Name           string // 模型名，默认 "deepseek-flash"
	APIKeyEnv      string // 只写环境变量的名字，默认 "DEEPSEEK_API_KEY"
	TimeoutSeconds int    // 单次请求超时，默认 30
	Retries        int    // 失败重试次数，默认 2
	CacheDir       string // 内容寻址缓存目录，默认 "~/.cache/idx"
}

// 默认值（§2.2 的 config.toml 示例 + §3.5 的字段注释）。
const (
	defaultBaseURL        = "https://api.deepseek.com/v1"
	defaultName           = "deepseek-flash"
	defaultAPIKeyEnv      = "DEEPSEEK_API_KEY"
	defaultTimeoutSeconds = 30
	defaultRetries        = 2
	defaultCacheDir       = "~/.cache/idx"
)

// withDefaults 补齐零值字段，并归一化 BaseURL 末尾的 `/`
// （不归一化会拼出 `https://host/v1//chat/completions`，有些网关会 404）。
func (c Config) withDefaults() Config {
	if c.BaseURL == "" {
		c.BaseURL = defaultBaseURL
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.Name == "" {
		c.Name = defaultName
	}
	if c.APIKeyEnv == "" {
		c.APIKeyEnv = defaultAPIKeyEnv
	}
	if c.TimeoutSeconds == 0 {
		c.TimeoutSeconds = defaultTimeoutSeconds
	}
	if c.Retries == 0 {
		c.Retries = defaultRetries
	}
	if c.CacheDir == "" {
		c.CacheDir = defaultCacheDir
	}
	return c
}
