package modelfile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// GenInput 是一次生成请求（冻结文档 §3.5）。
//
// 它同时是「生成什么」与「怎么问」的载体：prompt 的三段追加全部由这里的字段决定，
// 所以调用方（internal/cmd 的 entry.Rewriter 适配）不需要理解 prompt 的内部结构。
type GenInput struct {
	// Path 是相对项目根路径；Content 是这个文件在**目标状态**下的完整内容。
	Path    string
	Content []byte

	// Lang 是代码块围栏的语言标记（如 "go"），只影响 prompt 里 ```lang 那一行。
	Lang string

	// OldF 是条目里已有的职责（固定预算重写的输入，§7.2）；空 = 新文件。
	OldF string

	// RetiredText 是该文件已退役的 S 原文（"不要重复"清单，D26）。
	RetiredText []string

	// Failures 非空 ⇒ 这是"带失败反馈的重写"（§6 G3 第 1 步）。
	// **它也决定了 attempt=2**，而 attempt 必须进缓存键——否则重写会命中
	// 同一份失败产物，整步变成空操作（§6 G3 第 1 步的 ⚠️）。
	Failures []string
}

// maxOutputTokens 是 max_tokens 的固定值。取实测基准脚本
// （docs/research/proto/bench_cloud.py）的 700：F 目标 40 显示宽度（硬上限 100）+
// S ≤2×60，正常输出只有两三百字节，700 是"够用且能拦住失控输出"的量级。
// 硬上限从 40 抬到 100（M5 的 P9）不改这个量级——最长的合法产物仍远小于 700。
// 不给它做配置项——它没有按项目变化的理由（§5.2 的"必须写死的参数"是同一判据）。
const maxOutputTokens = 700

// Generator 是 sync 需要的全部模型能力：给一段文件内容，拿回 F/S 文本。
// 「缓存 → 模型 → 落缓存」这条链收在这一个地方，调用方不需要知道缓存存在（§3.5）。
//
// 串行（D32）：Generate 自身不并发，也不持有可变状态，所以同一个 Generator
// 可以被串行复用；并发调用会把"缓存命中"的观察顺序打乱（M2 的判据里没有任何
// 一条依赖吞吐）。留账：ponytail: 串行上限 = 覆盖集合 × 单文件实测 1.1s；
// 升级时机 = 出现 >200 文件的仓库且用户抱怨耗时，那时加 --jobs。
type Generator struct {
	client *OpenAI
	cache  *Cache
	model  string

	// stats 是**本次运行**的消耗账（M5 的 P1/P7）。
	//
	// 它放在这里而不是调用方，是因为 Generate 是"每一次真实模型调用"的**唯一出口**：
	// 2026-10-15 的真机验收里，重写走的是另一条路径（genRewriter 直接调本函数），
	// 而计数器长在调用方的一个方法里 → provider 计费 787 次、idx 自报 392 次。
	// 计数一旦有第二个出口就会漏，所以它必须与 HTTP 请求同生共死。
	//
	// 串行假设见上面的 D32（无锁：并发调用本来就不被支持）。
	stats Stats
}

// Stats 是一次运行的模型消耗账。
//
// **语义边界**（对账用，别望文生义）：
//   - `Calls` 是**发出去的请求数**，含失败的那些——provider 按请求计费，
//     失败的重试/错误响应同样占额度，少算它们就会重演 P1 那种"账单两倍"。
//   - `Hits` 是内容寻址缓存命中数：**零请求、零 token**，所以不计入 Calls 也不计 token。
//   - token 只在成功响应里有值；失败请求记 0（拿不到 usage）。
type Stats struct {
	Calls        int `json:"calls"`
	Hits         int `json:"hits"`
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// Stats 返回当前累计（值拷贝，调用方改不动内部状态）。
func (g *Generator) Stats() Stats { return g.stats }

// NewGenerator 构造生成器：一个模型客户端 + 一份内容寻址缓存。
//
// 缓存是**构造期就打开**的（目录不存在则创建，0700）：§5.4 说它不是优化而是
// 正确性必需，所以"缓存目录不可用"要在 `idx sync` 一开始就说清楚，
// 而不是等第一个文件生成成功之后才发现落不了盘。
func NewGenerator(cfg Config) (*Generator, error) {
	client, err := NewOpenAI(cfg)
	if err != nil {
		return nil, err
	}
	// 用补齐默认值之后的配置去开缓存：这样 CacheDir 留空也能落到 ~/.cache/idx。
	cache, err := OpenCache(client.cfg.CacheDir)
	if err != nil {
		return nil, err
	}
	return &Generator{client: client, cache: cache, model: client.cfg.Name}, nil
}

// ModelName 返回配置里的模型名（写进标记的 `model` 字段，D35）。
func (g *Generator) ModelName() string { return g.model }

// Generate 生成一次：attempt = 2 当且仅当 len(Failures) > 0，且 **attempt 必须在缓存键里**。
//
// 流程就是 §5.4 那句"把产物冻结在首次生成上"：
//
//	算键 → 命中即返回（零请求、零 token）→ 否则问模型 → 成功后落缓存
//
// 两条与"省事写法"不同、但都是规格要求的分支：
//   - **失败不落缓存**：否则一次网络抖动会被冻结成永久产物，重跑永远拿到它（I5′ 的反面）；
//   - **落缓存失败要上抛**：§5.4 的缓存是正确性必需，静默跳过等于承诺"下次重跑一样"
//     而事实相反。代价清楚：这个文件白算一次，修好目录重跑会再算一次（PRD §8 → exit 3）。
func (g *Generator) Generate(ctx context.Context, in GenInput) (Response, error) {
	// attempt 由 Failures 决定，不由调用方另传一个参数：这两个信号一旦能不一致，
	// 就会出现"带了失败反馈但 attempt=1"——那正好命中失败产物的缓存（§6 G3 第 1 步）。
	attempt := 1
	if len(in.Failures) > 0 {
		attempt = 2
	}

	sum := contentSHA256(in.Content)
	key := Key(sum, PromptVersion, g.model, attempt)

	if text, ok := g.cache.Get(key); ok {
		// 命中即复用，不重新推理（§5.4）。Usage 是零值：这一次真的没花 token，
		// 报成有用量会把成本核算搞错（§6 的成本数字就是这么来的）。
		g.stats.Hits++
		return Response{Text: text}, nil
	}

	// 计数**在发请求之前**：provider 按请求计费，失败的那次同样占额度。
	// 放在成功后计数会让"配置写错导致全量失败"这种最该被看见的情形报 0 次调用。
	g.stats.Calls++
	resp, err := g.client.Complete(ctx, Request{
		Prompt:    prompt(in),
		MaxTokens: maxOutputTokens,
		Attempt:   attempt,
	})
	if err != nil {
		return Response{}, err
	}
	g.stats.InputTokens += resp.Usage.Input
	g.stats.OutputTokens += resp.Usage.Output

	// 值里带齐全部分量（G12 收口，D33）：文件名是哈希，只有这些字段能让这条缓存
	// 在被翻出来时自证"我是为哪个文件、哪套 prompt、哪个模型、第几轮算的"。
	if err := g.cache.putEntry(cacheEntry{
		V:             cacheVersion,
		Key:           key,
		ContentSHA256: sum,
		Prompt:        PromptVersion,
		Model:         g.model,
		Attempt:       attempt,
		Text:          resp.Text,
	}); err != nil {
		return Response{}, fmt.Errorf("生成成功但缓存写入失败（§5.4 的缓存是正确性必需，不能静默跳过）: %w", err)
	}
	return resp, nil
}

// contentSHA256 是文件内容的 sha256 十六进制（§5.4 缓存键的第一个分量）。
func contentSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
