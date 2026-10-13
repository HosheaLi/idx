package modelfile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 这一组测的是"出错的那一半"：磁盘/权限/配置坏了的时候，行为必须是**说清楚**，
// 而不是静默降级（本项目反复用的判据：可见的异常 > 静默挂错）。
// 期望值来源：仲裁文档 §3.5 + D33（G12 收口）+ PRD §8（错误与降级语义）。

const edgeKeyContent = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

// TestCache_拒绝写入空文本：空正文是 §5.2 的已知失败模式（思考链吃光 token），
// 把它缓存下来等于**把失败冻结在首次生成上**——正好是 §5.4 想避免的反面。
func TestCache_拒绝写入空文本(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	key := Key(edgeKeyContent, "v1", keyModel, 1)
	if err := c.Put(key, ""); err == nil {
		t.Fatal("空文本必须拒绝写入")
	}
	if _, ok := c.Get(key); ok {
		t.Error("被拒绝的条目不该出现在缓存里")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("拒绝写入后不该留下文件，得到 %d 个", len(entries))
	}
}

// TestCache_零值缓存不 panic：Get 当作未命中、Put 报错（而不是 nil 解引用）。
func TestCache_零值缓存(t *testing.T) {
	var c *Cache
	key := Key(edgeKeyContent, "v1", keyModel, 1)

	if _, ok := c.Get(key); ok {
		t.Error("零值缓存必须当作未命中")
	}
	if err := c.Put(key, "F: x"); err == nil {
		t.Error("零值缓存写入必须报错")
	}
}

// TestCache_零值版本号补成当前版本：缓存值是给人看的（D33），
// 缺 v 的条目若照原样写出去，下次读回来就是"版本缺失"→ 白写一次。
func TestCache_零值版本号补成当前版本(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	key := Key(edgeKeyContent, "v1", keyModel, 1)
	if err := c.putEntry(cacheEntry{Key: key, Text: "F: x"}); err != nil { // V 留零值
		t.Fatalf("putEntry: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, key+".json"))
	if err != nil {
		t.Fatalf("读缓存: %v", err)
	}
	var got struct {
		V int `json:"v"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析缓存: %v", err)
	}
	if got.V != cacheVersion {
		t.Errorf("零值版本号应补成 %d，得到 %d", cacheVersion, got.V)
	}
	if _, ok := c.Get(key); !ok {
		t.Error("补过版本号的条目必须能读回来")
	}
}

// TestCache_目标位置被目录占住：rename 会失败，必须报错**且不留临时文件**。
// （缓存目录可能被别的工具污染成同名目录；静默失败会让缓存永远写不进去。）
func TestCache_目标位置被目录占住(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	key := Key(edgeKeyContent, "v1", keyModel, 1)
	if err := os.Mkdir(filepath.Join(dir, key+".json"), 0o700); err != nil {
		t.Fatalf("造占位目录: %v", err)
	}

	if err := c.Put(key, "F: x"); err == nil {
		t.Fatal("目标位置是目录时 rename 必须失败并报错")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("失败路径不该在缓存目录里留下临时文件，得到 %v", names)
	}
}

// TestOpenCache_裸波浪号：`~` 单独出现时展开成主目录。
func TestOpenCache_展开裸波浪号(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	c, err := OpenCache("~")
	if err != nil {
		t.Fatalf("OpenCache(~): %v", err)
	}
	if c.dir != home {
		t.Errorf("`~` 应展开成主目录 %q，得到 %q", home, c.dir)
	}
}

// TestOpenCache_主目录不可知时明确报错：取不到 HOME 时**不能**退回字面量 `~`——
// 那会在当前目录下建一个叫 `~` 的目录，用户下次才发现。
func TestOpenCache_主目录不可知(t *testing.T) {
	t.Setenv("HOME", "")
	for _, dir := range []string{"~", "~/.cache/idx"} {
		if _, err := OpenCache(dir); err == nil {
			t.Errorf("HOME 不可知时 %q 必须报错，不能静默创建字面量 `~` 目录", dir)
		}
	}
}

// TestOpenCache_父路径是文件：MkdirAll 失败必须报错（"缓存目录不可用"要在
// sync 一开始就说清楚，而不是等第一个文件生成成功之后才发现落不了盘）。
func TestOpenCache_父路径是文件(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("造占位文件: %v", err)
	}
	if _, err := OpenCache(filepath.Join(blocker, "idx")); err == nil {
		t.Fatal("父路径是文件时必须报错")
	}
}

// TestNewGenerator_缓存目录不可用时构造失败：同上，错在构造期爆出来。
func TestNewGenerator_缓存目录不可用(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("造占位文件: %v", err)
	}
	if _, err := NewGenerator(Config{
		BaseURL:  "https://example.com/v1",
		CacheDir: filepath.Join(blocker, "idx"),
	}); err == nil {
		t.Fatal("缓存目录建不出来时 NewGenerator 必须报错")
	}
}

// TestOpenAI_退避期间被取消：Ctrl-C 不该被 500ms 起的退避挡住（§3.5 的退避是可取消的）。
func TestOpenAI_退避期间被取消(t *testing.T) {
	s := jsonStub(t, 500, "boom") // 一直失败 → 一定会进重试
	o := newTestClient(t, s, func(c *Config) { c.Retries = 3 })
	o.backoff = 30 * time.Second // 长到足以证明"是被取消打断的，不是等完了"

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, err := o.Complete(ctx, Request{Prompt: "x", MaxTokens: 1, Attempt: 1})
	if err == nil {
		t.Fatal("取消后必须报错")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("取消之后不该继续等退避，耗时 %v", elapsed)
	}
	if s.count() != 1 {
		t.Errorf("取消之后不该再发请求，服务器收到 %d 次", s.count())
	}
}

// TestOpenAI_响应体读到一半断了：Content-Length 与实际字节数不符（连接被截断）
// → 必须报错，不能把半截 JSON 当成"没有 choices"或成功。
func TestOpenAI_响应体截断(t *testing.T) {
	s := newStub(t, func(w http.ResponseWriter, r *http.Request, n int) {
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(200)
		io.WriteString(w, `{"choices":[`)
	})
	o := newTestClient(t, s, func(c *Config) { c.Retries = 0 })

	if _, err := o.Complete(context.Background(), Request{Prompt: "x", MaxTokens: 1, Attempt: 1}); err == nil {
		t.Fatal("响应体截断时必须报错")
	}
}

// TestBackoffFor_指数退避与封顶（§3.5："指数退避 500ms 起"）。
// 退避是重试预算的唯一来源，封顶决定"最坏等多久"，值得逐档钉住。
func TestBackoffFor(t *testing.T) {
	o := &OpenAI{backoff: defaultBackoff}
	want := []time.Duration{
		500 * time.Millisecond, // 第 1 次重试
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
	}
	for i, w := range want {
		if got := o.backoffFor(i + 1); got != w {
			t.Errorf("第 %d 次重试应等 %v，得到 %v", i+1, w, got)
		}
	}

	capped := &OpenAI{backoff: maxBackoff}
	if got := capped.backoffFor(9); got != maxBackoff {
		t.Errorf("退避必须封顶在 %v，得到 %v", maxBackoff, got)
	}
}

// TestSleepCtx_非正时长直接返回：不建定时器（负数时长会让 NewTimer 立刻触发，
// 语义上等价，但少一次分配与一个只活 0 秒的 goroutine）。
func TestSleepCtx_非正时长(t *testing.T) {
	if err := sleepCtx(context.Background(), 0); err != nil {
		t.Errorf("0 时长应当直接返回 nil，得到 %v", err)
	}
	if err := sleepCtx(context.Background(), -time.Second); err != nil {
		t.Errorf("负时长应当直接返回 nil，得到 %v", err)
	}
}
