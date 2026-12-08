package modelfile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 期望值来源（TESTING §1）：
//   - attempt 规则、缓存键的分量、缓存文件的 JSON：冻结文档 §3.5 + D33（G12 收口）；
//   - "重写必须换键"：ARCHITECTURE §6 G3 第 1 步的 ⚠️（attempt 不在键里 → 重写变空操作）；
//   - "命中即不重新推理"：§5.4（实测 temperature=0 跑 5 次，S 得 4 个版本）；
//   - 服务端收到的请求体：§5.2 的写死参数表 + §5.3/§3.5 的 prompt 规格。
//
// 所有网络都用 httptest 打桩；没有包级共享夹具（TESTING §4.2）。

const genEnv = "IDX_TEST_KEY_GEN"

func newTestGenerator(t *testing.T, s *stub, mutate func(*Config)) *Generator {
	t.Helper()
	t.Setenv(genEnv, "") // 绝不读真实凭据
	cfg := Config{
		BaseURL:        s.srv.URL,
		Name:           "deepseek-flash",
		APIKeyEnv:      genEnv,
		TimeoutSeconds: 5,
		Retries:        1,
		CacheDir:       t.TempDir(),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	g, err := NewGenerator(cfg)
	if err != nil {
		t.Fatalf("NewGenerator: %v", err)
	}
	g.client.backoff = time.Millisecond // 测试不该等真实退避（§3.5 是 500ms 起）
	return g
}

// TestGenerate_缓存命中服务器零请求 是 §5.4 唯一的可测形式：
// "把产物冻结在首次生成上"= 命中之后**服务器一个请求都收不到**。
//
// 三层证据：① 第二次调用不增加请求数；② 关掉服务器之后再调仍能拿到结果
// （若它偷偷发请求，就会失败）；③ 拿回的文本与首次逐字节相同。
func TestGenerate_缓存命中服务器零请求(t *testing.T) {
	s := newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		io.WriteString(w, `{"choices":[{"message":{"content":"F: 首次生成\nS: NONE"}}]}`)
	})
	g := newTestGenerator(t, s, nil)
	in := sampleGenInput()

	first, err := g.Generate(context.Background(), in)
	if err != nil {
		t.Fatalf("首次 Generate: %v", err)
	}
	if first.Text != "F: 首次生成\nS: NONE" {
		t.Fatalf("首次文本不符: %q", first.Text)
	}
	if s.count() != 1 {
		t.Fatalf("首次生成应当只发一个请求，得到 %d", s.count())
	}

	second, err := g.Generate(context.Background(), in)
	if err != nil {
		t.Fatalf("第二次 Generate（应命中缓存）: %v", err)
	}
	if s.count() != 1 {
		t.Errorf("缓存命中时不该再发请求（§5.4），服务器收到 %d 次", s.count())
	}
	if second.Text != first.Text {
		t.Errorf("命中必须返回与首次逐字节相同的文本:\n 首次 %q\n 二次 %q", first.Text, second.Text)
	}
	if second.Usage != (Usage{}) {
		t.Errorf("命中没有消耗 token，Usage 应当是零值，得到 %+v", second.Usage)
	}

	// 关掉服务器：再调一次仍必须成功 —— 证明这条路径**根本没碰网络**。
	s.srv.Close()
	third, err := g.Generate(context.Background(), in)
	if err != nil {
		t.Fatalf("服务器已关闭，缓存命中必须仍然成功（否则说明它发了请求）: %v", err)
	}
	if third.Text != first.Text {
		t.Errorf("关闭服务器后的命中文本不符: %q", third.Text)
	}
}

// TestGenerate_attempt必须在缓存键里 是本任务最重要的回归（§6 G3 第 1 步）：
// 同内容、同模型的首次生成与"带失败反馈的重写"如果共用一个键，重写就会命中那份
// **没通过闸门的产物**，整步升级变成空操作——而它看起来"成功了"。
func TestGenerate_attempt必须在缓存键里(t *testing.T) {
	s := newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		if n == 1 {
			io.WriteString(w, `{"choices":[{"message":{"content":"F: 首次（顿号、顿号）"}}]}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"F: 重写后的职责"}}]}`)
	})
	g := newTestGenerator(t, s, nil)

	firstIn := sampleGenInput() // Failures 为空 → attempt=1
	first, err := g.Generate(context.Background(), firstIn)
	if err != nil {
		t.Fatalf("首次 Generate: %v", err)
	}

	rewriteIn := sampleGenInput()
	rewriteIn.Failures = []string{"G3 未过：F 里顿号 ≥2"}
	second, err := g.Generate(context.Background(), rewriteIn)
	if err != nil {
		t.Fatalf("重写 Generate: %v", err)
	}

	if s.count() != 2 {
		t.Fatalf("重写必须换一个缓存键、真的再打一次模型（attempt 不在键里就是空操作），"+
			"服务器收到 %d 次请求", s.count())
	}
	if second.Text == first.Text {
		t.Fatalf("重写返回了首次的失败产物（%q）——attempt 没有进缓存键", first.Text)
	}

	// 键（= 缓存文件名）必须真的是两个。
	entries, err := os.ReadDir(g.cache.dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("attempt=1 与 attempt=2 应当是两个缓存文件，得到 %d 个", len(entries))
	}
	if Key(contentSHA256(rewriteIn.Content), PromptVersion, "deepseek-flash", 1) ==
		Key(contentSHA256(rewriteIn.Content), PromptVersion, "deepseek-flash", 2) {
		t.Fatal("attempt 必须参与缓存键")
	}

	// 第三条：attempt=2 的键一旦建好，再问一次也必须命中（不会重复花钱）。
	if _, err := g.Generate(context.Background(), rewriteIn); err != nil {
		t.Fatalf("attempt=2 的第二次调用: %v", err)
	}
	if s.count() != 2 {
		t.Errorf("attempt=2 的缓存也必须命中，服务器收到 %d 次", s.count())
	}
}

// TestGenerate_内容与模型都进键：换内容、换模型都必须重新问模型。
func TestGenerate_内容与模型都进键(t *testing.T) {
	t.Run("换内容", func(t *testing.T) {
		s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: x"}}]}`)
		g := newTestGenerator(t, s, nil)

		a := sampleGenInput()
		b := sampleGenInput()
		b.Content = []byte("package auth\n\nfunc Other() {}\n")
		for _, in := range []GenInput{a, b} {
			if _, err := g.Generate(context.Background(), in); err != nil {
				t.Fatalf("Generate: %v", err)
			}
		}
		if s.count() != 2 {
			t.Errorf("不同内容必须是两个键，服务器收到 %d 次", s.count())
		}
	})

	t.Run("换模型", func(t *testing.T) {
		s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: x"}}]}`)
		dir := t.TempDir()
		g1 := newTestGenerator(t, s, func(c *Config) { c.CacheDir = dir; c.Name = "deepseek-flash" })
		g2 := newTestGenerator(t, s, func(c *Config) { c.CacheDir = dir; c.Name = "local-qwen3" })

		in := sampleGenInput()
		if _, err := g1.Generate(context.Background(), in); err != nil {
			t.Fatalf("g1: %v", err)
		}
		if _, err := g2.Generate(context.Background(), in); err != nil {
			t.Fatalf("g2: %v", err)
		}
		if s.count() != 2 {
			t.Errorf("换模型必须换键（§5.4：键含模型 id），服务器收到 %d 次", s.count())
		}
	})
}

// TestGenerate_缓存损坏后重新请求：缓存损坏只能变慢，不能改变结论（§3.5 末）。
func TestGenerate_缓存损坏后重新请求(t *testing.T) {
	s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: 来自服务器"}}]}`)
	g := newTestGenerator(t, s, nil)
	in := sampleGenInput()

	if _, err := g.Generate(context.Background(), in); err != nil {
		t.Fatalf("首次 Generate: %v", err)
	}
	key := Key(contentSHA256(in.Content), PromptVersion, "deepseek-flash", 1)
	if err := os.WriteFile(filepath.Join(g.cache.dir, key+".json"), []byte(`{"v":1,"key":`), 0o600); err != nil {
		t.Fatalf("写坏缓存: %v", err)
	}

	resp, err := g.Generate(context.Background(), in)
	if err != nil {
		t.Fatalf("缓存损坏后应当重新请求，而不是报错: %v", err)
	}
	if s.count() != 2 {
		t.Errorf("缓存损坏 = 未命中，必须重新请求，服务器收到 %d 次", s.count())
	}
	if resp.Text != "F: 来自服务器" {
		t.Errorf("应当返回新请求的结果（不得返回半份文本）: %q", resp.Text)
	}
}

// TestGenerate_用Put预置的条目也能命中：缓存只由键决定，
// 手工/工具预置（`Put`）与生成路径（`putEntry`）写出的条目对读取方等价。
func TestGenerate_用Put预置的条目也能命中(t *testing.T) {
	s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: 服务器"}}]}`)
	g := newTestGenerator(t, s, nil)
	in := sampleGenInput()

	key := Key(contentSHA256(in.Content), PromptVersion, "deepseek-flash", 1)
	if err := g.cache.Put(key, "F: 预置的产物"); err != nil {
		t.Fatalf("Put: %v", err)
	}

	resp, err := g.Generate(context.Background(), in)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if s.count() != 0 {
		t.Errorf("预置条目必须命中，服务器收到 %d 次请求", s.count())
	}
	if resp.Text != "F: 预置的产物" {
		t.Errorf("应当返回预置文本: %q", resp.Text)
	}
}

// TestGenerate_发出去的请求体：prompt 必须是 prompt(in) 的逐字节结果，
// max_tokens 用固定值（与实测基准脚本的 700 一致）。
func TestGenerate_发出去的请求体(t *testing.T) {
	s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: x"}}]}`)
	g := newTestGenerator(t, s, nil)
	in := sampleGenInput()
	if _, err := g.Generate(context.Background(), in); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	var body struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		Messages  []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(s.req(0).Body), &body); err != nil {
		t.Fatalf("请求体不是合法 JSON: %v", err)
	}
	if len(body.Messages) != 1 || body.Messages[0].Role != "user" {
		t.Fatalf("请求体必须是一条 user 消息，得到 %+v", body.Messages)
	}
	if body.Messages[0].Content != prompt(in) {
		t.Errorf("发出去的 prompt 与 prompt(in) 不一致（§3.5 的段序必须原样上线）")
	}
	if !strings.Contains(body.Messages[0].Content, string(in.Content)) {
		t.Errorf("prompt 里必须包含文件内容本身")
	}
	if body.MaxTokens != maxOutputTokens {
		t.Errorf("max_tokens 应为 %d（与实测基准脚本一致），得到 %d", maxOutputTokens, body.MaxTokens)
	}
}

// TestGenerate_写入的缓存文件是§3.5的形状（G12 收口）：值里必须能看出
// 这份产物是为哪个输入算的（D33），否则缓存没法调试、也没法安全清理。
func TestGenerate_写入的缓存文件形状(t *testing.T) {
	s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: 签发会话\nS: NONE"}}]}`)
	g := newTestGenerator(t, s, nil)
	in := sampleGenInput()
	if _, err := g.Generate(context.Background(), in); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	key := Key(contentSHA256(in.Content), PromptVersion, "deepseek-flash", 1)
	raw, err := os.ReadFile(filepath.Join(g.cache.dir, key+".json"))
	if err != nil {
		t.Fatalf("读缓存文件: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("缓存值必须是合法 JSON: %v", err)
	}
	want := map[string]any{
		"v":              float64(1),
		"key":            key, // 与文件名同
		"content_sha256": contentSHA256(in.Content),
		"prompt":         PromptVersion,
		"model":          "deepseek-flash",
		"attempt":        float64(1),
		"text":           "F: 签发会话\nS: NONE",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("缓存值字段 %s：得到 %#v，期望 %#v", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("缓存值字段集合不符（§3.5）: %v", got)
	}
}

// TestGenerate_attempt2写进缓存值：第二次的产物必须显式标着 attempt=2，
// 否则缓存里那份"带失败反馈的重写"与首次产物在文件层面分不出来。
func TestGenerate_attempt2写进缓存值(t *testing.T) {
	s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: 重写"}}]}`)
	g := newTestGenerator(t, s, nil)
	in := sampleGenInput()
	in.Failures = []string{"G3 未过"}
	if _, err := g.Generate(context.Background(), in); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	key := Key(contentSHA256(in.Content), PromptVersion, "deepseek-flash", 2)
	raw, err := os.ReadFile(filepath.Join(g.cache.dir, key+".json"))
	if err != nil {
		t.Fatalf("attempt=2 的缓存文件不存在（文件名应是 attempt=2 的键）: %v", err)
	}
	var got struct {
		Attempt int    `json:"attempt"`
		Key     string `json:"key"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析缓存值: %v", err)
	}
	if got.Attempt != 2 || got.Key != key {
		t.Errorf("缓存值必须记下 attempt=2 与键，得到 %+v（键 %s）", got, key)
	}
}

// TestGenerate_模型失败不留半份产物（I5′）：失败时**不写缓存**，
// 否则一次网络抖动会被冻结成永久产物。
func TestGenerate_模型失败不留半份产物(t *testing.T) {
	s := jsonStub(t, 500, "boom")
	g := newTestGenerator(t, s, nil)
	if _, err := g.Generate(context.Background(), sampleGenInput()); err == nil {
		t.Fatal("模型一直失败时必须报错（PRD §8：exit 3，不写标记）")
	}
	entries, err := os.ReadDir(g.cache.dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("失败不该留下任何缓存条目，得到 %d 个", len(entries))
	}
}

// TestGenerate_缓存写失败必须上抛：§5.4 说缓存是正确性必需（没有它，同一提交重跑
// 会得到不同的 S），吞掉失败就等于承诺"下次重跑结果一样"而事实相反。
func TestGenerate_缓存写失败必须上抛(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受目录权限限制")
	}
	s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: x"}}]}`)
	dir := t.TempDir()
	g := newTestGenerator(t, s, func(c *Config) { c.CacheDir = dir })

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) }) // 让 t.TempDir 的清理能删掉它

	if _, err := g.Generate(context.Background(), sampleGenInput()); err == nil {
		t.Fatal("缓存写失败必须报错，不能静默地「这次算了、下次重来」")
	}
}

// TestGenerator_ModelName：写进标记的 model 字段（D35）。
func TestGenerator_ModelName(t *testing.T) {
	s := jsonStub(t, 200, `{"choices":[{"message":{"content":"F: x"}}]}`)

	t.Run("默认", func(t *testing.T) {
		g := newTestGenerator(t, s, func(c *Config) { c.Name = "" })
		if got := g.ModelName(); got != "deepseek-flash" {
			t.Errorf("默认模型名不符: %q", got)
		}
	})
	t.Run("配置值", func(t *testing.T) {
		g := newTestGenerator(t, s, func(c *Config) { c.Name = "local-qwen3" })
		if got := g.ModelName(); got != "local-qwen3" {
			t.Errorf("模型名应取自配置: %q", got)
		}
	})
}

// TestNewGenerator_构造期校验：BaseURL 坏 / 缓存目录不可建 → 立刻报错，
// 不留到第一个文件生成失败时才炸。
func TestNewGenerator_构造期校验(t *testing.T) {
	if _, err := NewGenerator(Config{BaseURL: "example.com"}); err == nil {
		t.Error("BaseURL 非法必须报错")
	}
}

// TestNewGenerator_用默认缓存目录：CacheDir 为空 → 冻结文档给的默认值 "~/.cache/idx"。
// 把 HOME 指到临时目录，避免测试在真实主目录里建缓存。
func TestNewGenerator_用默认缓存目录(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := NewGenerator(Config{BaseURL: "https://example.com/v1"}); err != nil {
		t.Fatalf("NewGenerator: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".cache", "idx")); err != nil {
		t.Fatalf("默认缓存目录应当落在 $HOME/.cache/idx: %v", err)
	}
}

// TestStats_失败也要计数且不收token 钉住 M5 P1/P7 的**语义边界**。
//
// 真机验收的教训：provider 按"发出去的请求"计费。如果只在成功返回后计数，
// 那么"配置写错导致全量失败"这种最该被看见的情形会报 0 次调用——用户以为没花钱。
// 反过来 token 只能来自成功响应（失败拿不到 usage），所以两条必须分开记。
func TestStats_失败也要计数且不收token(t *testing.T) {
	s := newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"boom"}}`))
	})
	g := newTestGenerator(t, s, func(c *Config) { c.Retries = 0 })

	if _, err := g.Generate(context.Background(), GenInput{Path: "a.go", Content: []byte("package a\n")}); err == nil {
		t.Fatal("500 应当上抛")
	}
	st := g.Stats()
	if st.Calls != 1 || st.Hits != 0 {
		t.Errorf("失败的请求也要计入 Calls：得到 calls=%d hits=%d", st.Calls, st.Hits)
	}
	if st.InputTokens != 0 || st.OutputTokens != 0 {
		t.Errorf("失败响应没有 usage，token 必须为 0：得到 in=%d out=%d", st.InputTokens, st.OutputTokens)
	}

	// 成功一次：1 次调用 + 服务端报的 usage；再同一份内容重算：命中 +1、调用不变。
	s2 := newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"F: 甲\nS: NONE\n"}}],"usage":{"prompt_tokens":120,"completion_tokens":8}}`))
	})
	g2 := newTestGenerator(t, s2, nil)
	in := GenInput{Path: "a.go", Content: []byte("package a\n")}
	if _, err := g2.Generate(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := g2.Generate(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	st2 := g2.Stats()
	if st2.Calls != 1 || st2.Hits != 1 {
		t.Errorf("第二次必须命中缓存：得到 calls=%d hits=%d", st2.Calls, st2.Hits)
	}
	if st2.InputTokens != 120 || st2.OutputTokens != 8 {
		t.Errorf("token 只记成功那一次：得到 in=%d out=%d", st2.InputTokens, st2.OutputTokens)
	}
}
