package modelfile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Request / Response 是 §5.1 的抽象（核心逻辑不依赖任何厂商）。
type Request struct {
	Prompt    string
	MaxTokens int

	// Attempt 1 = 首次；2 = 带失败反馈的重写（§6 G3 第 1 步）。
	// 它**不进请求体**——它只决定缓存键（Generator 用），放在这里是为了让"这一次调用
	// 属于第几轮"在类型里有位置，而不是靠调用方另开一个参数。
	Attempt int
}

type Response struct {
	Text  string
	Usage Usage
}

type Usage struct{ Input, Output int }

// Client 是模型层的唯一接口（§5.1）。
type Client interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// 编译期断言：OpenAI 必须是 Client 的一个实现。
var _ Client = (*OpenAI)(nil)

// 写死参数（§5.2 的表，不提供开关）。
const (
	temperature     = 0
	reasoningEffort = "none"
)

const (
	// defaultBackoff 是指数退避的起点（§3.5："失败重试 cfg.Retries 次（指数退避 500ms 起）"）。
	defaultBackoff = 500 * time.Millisecond
	// maxBackoff 封顶：重试预算是秒级，不能让退避把一次 sync 挂住几分钟。
	maxBackoff = 30 * time.Second
	// maxResponseBytes 是响应体的读取上限。一个正常的两段式输出是几百字节，
	// 超过 1 MiB 只可能是错误页或被劫持的响应；不设上限等于把内存交给对端。
	maxResponseBytes = 1 << 20
	// errSnippetRunes 是错误信息里回显响应体的上限（按 rune 截，避免切碎 UTF-8）。
	errSnippetRunes = 200
)

// OpenAI 是唯一实现：OpenAI 兼容的 `/chat/completions`。
// 本地 llama-server 与云端走同一条代码路径（§5.1）——差别只有 BaseURL 与有没有 key。
type OpenAI struct {
	cfg Config
	hc  *http.Client

	// backoff 是退避起点。字段化是为了让测试把它缩到毫秒级，
	// 而不必真的等 1.5 秒（测试里没有共享的包级可变状态，见 TESTING §4.2）。
	backoff time.Duration
}

// NewOpenAI 构造客户端，并在这里就校验配置。
//
// 校验放在构造期（而不是第一次请求）：BaseURL 拼错、超时写成负数这类问题，
// 应该在 `idx sync` 一开始就报出来，而不是等第一个文件生成失败。
func NewOpenAI(cfg Config) (*OpenAI, error) {
	cfg = cfg.withDefaults()

	u, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("模型 BaseURL %q 非法: %w", cfg.BaseURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("模型 BaseURL %q 必须以 http:// 或 https:// 开头", cfg.BaseURL)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("模型 BaseURL %q 缺少主机名", cfg.BaseURL)
	}
	if cfg.TimeoutSeconds < 0 {
		return nil, fmt.Errorf("模型单次超时不能为负: %d", cfg.TimeoutSeconds)
	}
	if cfg.Retries < 0 {
		return nil, fmt.Errorf("模型重试次数不能为负: %d", cfg.Retries)
	}

	return &OpenAI{
		cfg: cfg,
		// 超时不用 http.Client.Timeout，而是每次尝试一个 context 超时：
		// 这样"单次超时"的语义与重试是正交的，也不会让整个重试序列共用一个预算。
		hc:      &http.Client{},
		backoff: defaultBackoff,
	}, nil
}

// chatMessage / chatRequest / chatResponse 是线上的形状。
//
// 字段顺序 = 序列化顺序：把 wire 形状集中在这里，测试才能逐字节断言请求体。
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model           string        `json:"model"`
	Messages        []chatMessage `json:"messages"`
	Temperature     float64       `json:"temperature"`
	MaxTokens       int           `json:"max_tokens"`
	Stream          bool          `json:"stream"`
	ReasoningEffort string        `json:"reasoning_effort"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Complete 按 §5.2 的写死参数发一次请求（超时单次、失败重试 cfg.Retries 次）。
//
// key 从 os.Getenv(cfg.APIKeyEnv) 取；**为空则不发 Authorization 头**——
// 本地 llama-server 不需要 key（§5.1：本地与云端走同一条代码路径），
// 而"该不该降级为骨架索引"由 cmd 决定（它同时看得见 localcfg 与环境变量），
// 不由这一层猜。所以这里**没有** ErrNoKey 这类错误，请求照发。
func (c *OpenAI) Complete(ctx context.Context, req Request) (Response, error) {
	var lastErr error
	for i := 0; i <= c.cfg.Retries; i++ {
		if i > 0 {
			if err := sleepCtx(ctx, c.backoffFor(i)); err != nil {
				return Response{}, fmt.Errorf("等待第 %d 次重试时被取消: %w", i, err)
			}
		}
		resp, err, retryable := c.do(ctx, req)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if !retryable {
			return Response{}, err
		}
	}
	return Response{}, fmt.Errorf("模型调用失败（首发 1 次 + 重试 %d 次）: %w", c.cfg.Retries, lastErr)
}

// do 是一次尝试。第三个返回值表示"值不值得再试一次"。
func (c *OpenAI) do(ctx context.Context, req Request) (resp Response, err error, retryable bool) {
	body, err := json.Marshal(chatRequest{
		Model:           c.cfg.Name,
		Messages:        []chatMessage{{Role: "user", Content: req.Prompt}},
		Temperature:     temperature,
		MaxTokens:       req.MaxTokens,
		Stream:          false,
		ReasoningEffort: reasoningEffort,
	})
	if err != nil {
		// ponytail: 结构体只有 string/int/bool，该分支不可达——覆盖率账单在这里；
		// 保留是为了不吞掉 error（字段类型一变，吞掉就会静默发出半截请求）。
		// 升级时机 = 请求体里出现自定义类型或 Marshaler。
		return Response{}, fmt.Errorf("序列化模型请求失败: %w", err), false
	}

	attemptCtx, cancel := context.WithTimeout(ctx, time.Duration(c.cfg.TimeoutSeconds)*time.Second)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost,
		c.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		// ponytail: BaseURL 已在 NewOpenAI 校验过（scheme + host），该分支不可达——
		// 覆盖率账单在这里。升级时机 = 支持自定义动词或注入请求头/查询参数。
		return Response{}, fmt.Errorf("构造模型请求失败: %w", err), false
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if key := os.Getenv(c.cfg.APIKeyEnv); key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	httpResp, err := c.hc.Do(httpReq)
	if err != nil {
		// 调用方主动取消（Ctrl-C / 上层超时）→ 不要再试：重试只会把同一个已死的
		// 上下文再跑一遍，而且调用方已经不想要结果了。
		if ctx.Err() != nil {
			return Response{}, fmt.Errorf("模型请求被取消: %w", ctx.Err()), false
		}
		return Response{}, fmt.Errorf("模型请求失败（%s，单次超时 %d 秒）: %w",
			c.cfg.BaseURL, c.cfg.TimeoutSeconds, err), true
	}
	defer httpResp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, maxResponseBytes))
	if err != nil {
		return Response{}, fmt.Errorf("读取模型响应失败: %w", err), true
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode > 299 {
		return Response{}, c.statusError(httpResp.StatusCode, raw), retryableStatus(httpResp.StatusCode)
	}

	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("解析模型响应失败: %w（响应开头 %s）", err, snippet(raw)), true
	}
	if len(parsed.Choices) == 0 {
		return Response{}, fmt.Errorf("模型响应里没有 choices（响应开头 %s）", snippet(raw)), true
	}

	msg := parsed.Choices[0].Message
	if strings.TrimSpace(msg.Content) == "" {
		// §5.2：不关思考链时 token 全烧在推理链上、正文为空（实测单文件 247s 仍无正文，
		// 成本 25×）。这是**确定性**的配置问题，不是网络抖动——重试等于把同一份空正文
		// 再买两次，所以明确标记为不可重试。
		return Response{}, fmt.Errorf(
			"模型返回空正文（reasoning_content %d 字节）：endpoint 可能忽略了 reasoning_effort=%q（§5.2）",
			len(msg.ReasoningContent), reasoningEffort), false
	}

	return Response{
		// 原文照搬（含首尾空白）：它是"模型原始输出"，过闸门与解析是 entry 的事。
		// 只有"是不是空"用了 TrimSpace 判断——那是失败检测，不是内容改写。
		Text: msg.Content,
		Usage: Usage{
			Input:  parsed.Usage.PromptTokens,
			Output: parsed.Usage.CompletionTokens,
		},
	}, nil, false
}

// statusError 把非 2xx 变成一条能指导行动的错误。
func (c *OpenAI) statusError(code int, raw []byte) error {
	var b strings.Builder
	fmt.Fprintf(&b, "模型请求失败：HTTP %d", code)
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		// PRD §8："模型：无 key / 认证失败 → 不写标记，打印配置指引"。
		// 只给**环境变量的名字**，永不回显它的值。
		fmt.Fprintf(&b, "（认证失败——检查环境变量 %s 与 [model] 配置）", c.cfg.APIKeyEnv)
	}
	if s := snippet(raw); s != "" {
		b.WriteString("：")
		b.WriteString(s)
	}
	return errors.New(b.String())
}

// retryableStatus 判断哪些 HTTP 状态值得重试：
// 429（限流）与 5xx（服务端问题）是临时性的；其余 4xx 是确定性拒绝，重试无意义。
func retryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

// backoffFor 返回第 n 次重试前的等待时间：500ms、1s、2s…（封顶 maxBackoff）。
func (c *OpenAI) backoffFor(attempt int) time.Duration {
	d := c.backoff
	for i := 1; i < attempt; i++ {
		if d >= maxBackoff/2 {
			return maxBackoff
		}
		d *= 2
	}
	return d
}

// sleepCtx 是可取消的等待：重试退避不能让 Ctrl-C 失效。
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// snippet 把响应体压成一行、截断到 errSnippetRunes 个 rune，用于错误信息。
// 按 rune 截断而不是按字节：切碎 UTF-8 会打印出乱码，反而看不出服务端说了什么。
func snippet(raw []byte) string {
	s := strings.Join(strings.Fields(string(raw)), " ")
	r := []rune(s)
	if len(r) > errSnippetRunes {
		return string(r[:errSnippetRunes]) + "…"
	}
	return s
}
