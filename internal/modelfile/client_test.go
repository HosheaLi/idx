package modelfile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// 测试纪律（TESTING §4.3 / task-13 判据）：
//   - 全部用 httptest.Server 打桩，**绝不发真实网络**；
//   - 每个测试用**自己的**环境变量名（IDX_TEST_KEY_*），**绝不读真实的
//     DEEPSEEK_API_KEY**——跑测试不该接触用户凭据，也不该依赖它存不存在。
//     这也是"测试之间不共享可变状态"（§4.2）的一部分：没有包级共享夹具。
//   - 期望值来源：ARCHITECTURE §5.2（写死参数表）、§5.1（唯一接口）、
//     PRD §8（认证失败/超时的降级语义）、冻结文档 §3.5（Complete 的语义）。

type stubReq struct {
	Body   string
	Header http.Header
}

// stub 是一个记账的假模型服务端：记下每个请求的原始 body 与头，请求次数可直接断言。
type stub struct {
	srv     *httptest.Server
	handler func(w http.ResponseWriter, r *http.Request, n int)

	mu   sync.Mutex
	reqs []stubReq
}

func newStub(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, n int)) *stub {
	t.Helper()
	s := &stub{handler: handler}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.reqs = append(s.reqs, stubReq{Body: string(body), Header: r.Header.Clone()})
		n := len(s.reqs)
		s.mu.Unlock()
		s.handler(w, r, n)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *stub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.reqs)
}

func (s *stub) req(i int) stubReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reqs[i]
}

// jsonStub 是"永远回同一段 JSON"的服务端（大多数用例只需要这个）。
func jsonStub(t *testing.T, status int, body string) *stub {
	t.Helper()
	return newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	})
}

const (
	okBody  = `{"choices":[{"message":{"content":"F: 签发会话\nS: NONE"}}],"usage":{"prompt_tokens":123,"completion_tokens":45}}`
	envBody = "IDX_TEST_KEY_BODY"
)

// newTestClient 造一个指向打桩服务端的客户端；mutate 用来改某个维度。
// 默认 Retries=2、TimeoutSeconds=5，退避缩到 1ms（真实退避是 500ms 起，见 §3.5）。
func newTestClient(t *testing.T, s *stub, mutate func(*Config)) *OpenAI {
	t.Helper()
	cfg := Config{
		BaseURL:        s.srv.URL,
		Name:           "deepseek-flash",
		APIKeyEnv:      envBody,
		TimeoutSeconds: 5,
		Retries:        2,
		CacheDir:       t.TempDir(),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	o, err := NewOpenAI(cfg)
	if err != nil {
		t.Fatalf("NewOpenAI: %v", err)
	}
	o.backoff = time.Millisecond
	return o
}

// TestOpenAI_请求体含§5.2写死参数：断言**服务端收到的原始请求体**逐字节等于期望。
// 逐字节而不是"解析后看字段"：`temperature` 若被写成 "0"（字符串）或 reasoning_effort
// 被漏掉，解析式断言都可能漏过去，而实测不关思考链会让 token 全烧在推理链上、正文为空。
func TestOpenAI_请求体含写死参数(t *testing.T) {
	s := jsonStub(t, 200, okBody)
	o := newTestClient(t, s, nil)

	req := Request{Prompt: "为下面这个文件写索引条目。", MaxTokens: 700, Attempt: 1}
	if _, err := o.Complete(context.Background(), req); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	want := `{"model":"deepseek-flash","messages":[{"role":"user","content":"为下面这个文件写索引条目。"}],` +
		`"temperature":0,"max_tokens":700,"stream":false,"reasoning_effort":"none"}`
	if got := s.req(0).Body; got != want {
		t.Errorf("请求体逐字节不符:\n 得到 %s\n 期望 %s", got, want)
	}
}

// TestOpenAI_请求体是合法JSON且关键字段类型正确（对上面那条的补充：不怕字段顺序变，
// 但类型必须是数字 0 与字符串 none）。
func TestOpenAI_请求体关键字段(t *testing.T) {
	s := jsonStub(t, 200, okBody)
	o := newTestClient(t, s, nil)
	if _, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(s.req(0).Body), &got); err != nil {
		t.Fatalf("请求体必须是合法 JSON: %v", err)
	}
	if got["temperature"] != float64(0) {
		t.Errorf("temperature 必须是数字 0，得到 %#v", got["temperature"])
	}
	if got["reasoning_effort"] != "none" {
		t.Errorf(`reasoning_effort 必须是 "none"（§5.2），得到 %#v`, got["reasoning_effort"])
	}
	if got["stream"] != false {
		t.Errorf("stream 必须是 false，得到 %#v", got["stream"])
	}
	if got["model"] != "deepseek-flash" {
		t.Errorf("model 取自配置，得到 %#v", got["model"])
	}
}

// TestOpenAI_Authorization头：key 为空 → **不发** Authorization（本地 llama-server
// 路径，§5.1 本地与云端同一条代码路径）；key 非空 → `Bearer <key>`。
func TestOpenAI_Authorization头(t *testing.T) {
	t.Run("key 为空不发头", func(t *testing.T) {
		const env = "IDX_TEST_KEY_EMPTY"
		t.Setenv(env, "")
		s := jsonStub(t, 200, okBody)
		o := newTestClient(t, s, func(c *Config) { c.APIKeyEnv = env })
		if _, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1}); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if h := s.req(0).Header.Get("Authorization"); h != "" {
			t.Errorf("key 为空时不该发 Authorization 头，得到 %q", h)
		}
	})

	t.Run("key 非空发 Bearer", func(t *testing.T) {
		const env = "IDX_TEST_KEY_PRESENT"
		const secret = "sk-test-secret-value-do-not-leak"
		t.Setenv(env, secret)
		s := jsonStub(t, 200, okBody)
		o := newTestClient(t, s, func(c *Config) { c.APIKeyEnv = env })
		if _, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1}); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if h := s.req(0).Header.Get("Authorization"); h != "Bearer "+secret {
			t.Errorf("Authorization 头不符: %q", h)
		}
		if ct := s.req(0).Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type 必须是 application/json，得到 %q", ct)
		}
	})
}

// TestOpenAI_响应解析：文本与 token 用量都要取回来（用量是 §5 成本核算的依据）。
func TestOpenAI_响应解析(t *testing.T) {
	s := jsonStub(t, 200, okBody)
	o := newTestClient(t, s, nil)
	resp, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Text != "F: 签发会话\nS: NONE" {
		t.Errorf("Text 不符: %q", resp.Text)
	}
	if resp.Usage != (Usage{Input: 123, Output: 45}) {
		t.Errorf("Usage 不符: %+v", resp.Usage)
	}
}

// TestOpenAI_超时与重试次数：单次超时 = TimeoutSeconds（§3.5），失败重试 Retries 次。
// 用请求计数器断言——只断言"报错"会让"一次都不重试"也算通过。
func TestOpenAI_超时与重试次数(t *testing.T) {
	s := newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		// 等到客户端自己放弃（超时/取消）为止：不许在测试里挂着不退。
		select {
		case <-time.After(10 * time.Second):
		case <-r.Context().Done():
		}
	})
	o := newTestClient(t, s, func(c *Config) { c.TimeoutSeconds = 1; c.Retries = 2 })

	_, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1})
	if err == nil {
		t.Fatal("服务端睡超过 TimeoutSeconds，必须报错（PRD §8：超时 → exit 3，不写标记）")
	}
	if got, want := s.count(), 1+2; got != want {
		t.Errorf("请求次数必须是 1 次首发 + Retries 次重试 = %d，得到 %d", want, got)
	}
}

// TestOpenAI_认证失败不重试：401 是确定性失败，重试只会浪费时间与配额
// （PRD §8：认证失败 → 打印配置指引）。错误里必须给出**环境变量的名字**，不是它的值。
func TestOpenAI_认证失败不重试(t *testing.T) {
	const env = "IDX_TEST_KEY_AUTH"
	const secret = "sk-test-secret-value-do-not-leak"
	t.Setenv(env, secret)

	s := jsonStub(t, 401, `{"error":{"message":"invalid api key"}}`)
	o := newTestClient(t, s, func(c *Config) { c.APIKeyEnv = env })

	_, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1})
	if err == nil {
		t.Fatal("401 必须报错")
	}
	if s.count() != 1 {
		t.Errorf("认证失败是确定性失败，不该重试，请求次数得到 %d", s.count())
	}
	if !strings.Contains(err.Error(), env) {
		t.Errorf("错误里必须给出环境变量的名字（PRD §8 的配置指引），得到 %q", err.Error())
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("错误里绝不能出现密钥本身: %q", err.Error())
	}
}

// TestOpenAI_5xx与429重试：临时性失败重试后成功。
func TestOpenAI_重试后成功(t *testing.T) {
	s := newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if n < 3 {
			w.WriteHeader(500)
			io.WriteString(w, "boom")
			return
		}
		io.WriteString(w, okBody)
	})
	o := newTestClient(t, s, nil)

	resp, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1})
	if err != nil {
		t.Fatalf("第三次应当成功，得到 %v", err)
	}
	if resp.Text != "F: 签发会话\nS: NONE" {
		t.Errorf("Text 不符: %q", resp.Text)
	}
	if s.count() != 3 {
		t.Errorf("请求次数应为 3，得到 %d", s.count())
	}
}

// TestOpenAI_4xx不重试（400 之外的确定性失败）：只在 429/5xx 上重试。
func TestOpenAI_400不重试(t *testing.T) {
	s := jsonStub(t, 400, `{"error":"bad request"}`)
	o := newTestClient(t, s, nil)
	if _, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1}); err == nil {
		t.Fatal("400 必须报错")
	}
	if s.count() != 1 {
		t.Errorf("400 不该重试，请求次数得到 %d", s.count())
	}
}

// TestOpenAI_错误体截断：服务端可能回一整页 HTML 错误页，错误信息不能把上下文刷爆。
func TestOpenAI_错误体截断(t *testing.T) {
	s := jsonStub(t, 500, "BOOM"+strings.Repeat("x", 5000))
	o := newTestClient(t, s, func(c *Config) { c.Retries = 0 }) // 只看一次

	_, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1})
	if err == nil {
		t.Fatal("500 必须报错")
	}
	if !strings.Contains(err.Error(), "BOOM") {
		t.Errorf("错误里应包含响应体开头，得到 %q", err.Error())
	}
	if len(err.Error()) > 600 {
		t.Errorf("错误信息必须截断响应体，得到 %d 字节", len(err.Error()))
	}
}

// TestOpenAI_畸形响应：非法 JSON / 没有 choices → 当作可重试的传输故障；
// **空正文不可重试**——§5.2 的成因（endpoint 忽略 reasoning_effort）是确定性的，
// 重试只会把同一份空正文再买两次（实测单文件 247s）。
func TestOpenAI_畸形响应(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantReqs  int
		wantInErr string
	}{
		{"非法 JSON", `{not json`, 3, "解析"},
		{"没有 choices", `{"choices":[]}`, 3, "choices"},
		{"空正文", `{"choices":[{"message":{"content":"","reasoning_content":"想了很多"}}]}`, 1, "reasoning_effort"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := jsonStub(t, 200, c.body)
			o := newTestClient(t, s, nil)
			_, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1})
			if err == nil {
				t.Fatal("必须报错，不能把空/畸形正文当成成功")
			}
			if !strings.Contains(err.Error(), c.wantInErr) {
				t.Errorf("错误里应提到 %q，得到 %q", c.wantInErr, err.Error())
			}
			if s.count() != c.wantReqs {
				t.Errorf("请求次数应为 %d，得到 %d", c.wantReqs, s.count())
			}
		})
	}
}

// TestOpenAI_ctx取消：已取消的 ctx 必须立刻返回，**一个请求都不发**（也不重试）。
func TestOpenAI_ctx取消(t *testing.T) {
	s := jsonStub(t, 200, okBody)
	o := newTestClient(t, s, nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := o.Complete(ctx, Request{Prompt: "x", MaxTokens: 1, Attempt: 1}); err == nil {
		t.Fatal("已取消的 ctx 必须报错")
	}
	if s.count() != 0 {
		t.Errorf("已取消的 ctx 不该发出任何请求，得到 %d", s.count())
	}
}

// TestNewOpenAI_默认值与校验：
//   - 零值 Config → 冻结文档 §3.5 列的默认值（云端 deepseek-flash / 30s / 2 次 / ~/.cache/idx）；
//   - 非法 BaseURL / 负数超时 → 构造期就报错（不留到第一次请求才炸）。
func TestNewOpenAI_默认值与校验(t *testing.T) {
	o, err := NewOpenAI(Config{})
	if err != nil {
		t.Fatalf("零值 Config 应当用默认值构造成功: %v", err)
	}
	if o.cfg.BaseURL != "https://api.deepseek.com/v1" ||
		o.cfg.Name != "deepseek-flash" ||
		o.cfg.APIKeyEnv != "DEEPSEEK_API_KEY" ||
		o.cfg.TimeoutSeconds != 30 ||
		o.cfg.Retries != 2 ||
		o.cfg.CacheDir != "~/.cache/idx" {
		t.Errorf("默认值不符（§3.5 的字段注释）: %+v", o.cfg)
	}

	// BaseURL 末尾的 `/` 要归一化，否则拼出 `//chat/completions`。
	o2, err := NewOpenAI(Config{BaseURL: "https://example.com/v1/"})
	if err != nil {
		t.Fatalf("NewOpenAI: %v", err)
	}
	if o2.cfg.BaseURL != "https://example.com/v1" {
		t.Errorf("BaseURL 末尾斜杠应被归一化，得到 %q", o2.cfg.BaseURL)
	}

	bad := []struct {
		name string
		cfg  Config
	}{
		{"BaseURL 没有 scheme", Config{BaseURL: "example.com/v1"}},
		{"BaseURL 无法解析", Config{BaseURL: "://bad"}},
		{"BaseURL 缺少主机名", Config{BaseURL: "https:///v1"}},
		{"BaseURL scheme 不是 http(s)", Config{BaseURL: "ftp://example.com"}},
		{"负的超时", Config{TimeoutSeconds: -1}},
		{"负的重试次数", Config{Retries: -1}},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NewOpenAI(c.cfg); err == nil {
				t.Fatal("必须报错")
			}
		})
	}
}
