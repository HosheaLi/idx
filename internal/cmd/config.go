package cmd

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/localcfg"
	"github.com/HosheaLi/idx/internal/modelfile"
)

// 本机配置的缺省值（ARCHITECTURE §2.2：整段省略 = 内置默认）。
//
// 它们**刻意不放在 localcfg 里**："缺省"是运行时概念，配置文件层只回答
// "文件里写了什么"（含"这个段出现过没有"）。把默认值下沉到那里，
// 就无法区分「用户显式写了 timeout_seconds = 30」与「用户没写」——
// 而 D21 的降级判据恰好依赖这个区分。
const (
	defaultModelBaseURL = "https://api.deepseek.com/v1"
	defaultModelName    = "deepseek-flash"
	defaultAPIKeyEnv    = "DEEPSEEK_API_KEY"
	defaultTimeoutSec   = 30
	defaultRetries      = 2
	defaultCacheDir     = "~/.cache/idx"
)

// modelState 是本机模型层的一次装配结果。
//
// `degraded` 不是"模型坏了"，而是"**用户从未配置模型**"——两种状态的下场
// 完全不同（D21/D36）：前者 exit 3、不写标记；后者写骨架索引、exit 0。
type modelState struct {
	cfg    modelfile.Config
	gen    *modelfile.Generator // nil = 降级
	cache  *modelfile.Cache     // 降级时仍可读（D36：缓存是"冻结产物"，不需要网络）
	model  string               // 写进标记的 model；降级时为空
	prompt string               // 写进标记的 prompt；降级时为空

	degraded bool
	reason   string // 降级的可见理由，逐字打到 stderr
}

// newModelState 读本机配置并装配模型层。
//
// 配置错误（语法 / 未知键 / 形状非法）→ error，由调用方映射成 exit 2 并
// **指出出错的那一行**（§2.2："不静默取默认值"）。
func newModelState() (*modelState, error) {
	lc, err := localcfg.Load()
	if err != nil {
		return nil, err
	}

	cfg := modelfile.Config{
		BaseURL:        firstNonEmpty(lc.Model.BaseURL, defaultModelBaseURL),
		Name:           firstNonEmpty(lc.Model.Name, defaultModelName),
		APIKeyEnv:      firstNonEmpty(lc.Model.APIKeyEnv, defaultAPIKeyEnv),
		TimeoutSeconds: firstPositive(lc.Model.TimeoutSeconds, defaultTimeoutSec),
		Retries:        firstNonNegative(lc.Model.Retries, defaultRetries),
		CacheDir:       expandHome(firstNonEmpty(lc.CacheDir, defaultCacheDir)),
	}

	ms := &modelState{
		cfg:    cfg,
		model:  cfg.Name,
		prompt: modelfile.PromptVersion,
	}

	// 降级判据（D21 原文）：**模型段完全未配置**——既没有 `[model]` 段，
	// 又没有 `api_key_env` 指向的环境变量。
	//
	// 两个条件分开看都是有理由的：
	//   - 有 `[model]` 段但没 key：本地 llama-server 不需要 key，这是**显式配置**；
	//   - 没有段但有 key：用户靠环境变量开了云端，不该被当成"没配"。
	configured := lc.Model.Present || os.Getenv(cfg.APIKeyEnv) != ""
	if !configured {
		ms.degraded = true
		// 路径必须走 Path()：布局只在 localcfg 里定义一处，自己拼会指向不存在的文件。
		// （降级路径上 Path() 必非空——Dir() 为空时 Load 已经报错返回，走不到这里。）
		ms.reason = "未配置模型（" + localcfg.Path() + " 无 [model] 段，" +
			cfg.APIKeyEnv + " 也未设置）：只写骨架索引，`F`/`R`/`A`/`S` 留空"
		ms.model, ms.prompt = "", "" // §4.1：标记里没有 model/prompt = 这份索引不是模型生成的
		// 仍然打开缓存：`sync` 跑过一轮之后，断网时也应当能重建出同样的正文（D36）。
		if c, cerr := modelfile.OpenCache(cfg.CacheDir); cerr == nil {
			ms.cache = c
		}
		return ms, nil
	}

	gen, gerr := modelfile.NewGenerator(cfg)
	if gerr != nil {
		return nil, gerr
	}
	ms.gen = gen
	// 非降级路径也保留一个 Cache 句柄？不需要——Generator 自己管缓存（§3.5）。
	return ms, nil
}

func firstNonEmpty(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// firstPositive 只把 >0 当"写明了的"：0 与负数都退回默认值。
//
// 不能把 0 当有效值——`timeout_seconds = 0` 意味着"永不超时"，而 PRD §8
// 给模型的超时语义是明确的 30s/次。一个会让请求永久挂起的配置值，
// 不该由一次手滑写出来。
func firstPositive(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

// firstNonNegative 允许 0（= 不重试），负数退回默认值。
func firstNonNegative(v, def int) int {
	if v < 0 {
		return def
	}
	return v
}

// expandHome 展开开头的 `~`。配置文件里写 `~/.cache/idx` 是人类习惯，
// 而 `os.Open` 不认识 `~`——不展开的话缓存目录会变成项目根下的一个字面量目录
// `./~/`，那是个静默的、几乎不会被发现的错误。
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	return filepath.Join(home, p[2:])
}
