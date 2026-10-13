package modelfile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 期望值来源（TESTING §1）：
//   - 缓存键：冻结文档 §3.5 的规范串 `"idx-cache-v1\n" + contentSHA256 + "\n" + promptVersion +
//     "\n" + modelName + "\n" + strconv.Itoa(attempt) + "\n"`。
//     期望的 sha256 **不是**用本包算出来的，而是在 shell 里独立算的：
//     `printf 'idx-cache-v1\n<content>\nv1\ndeepseek-flash\n1\n' | shasum -a 256`
//   - 缓存文件的值：§3.5 的 JSON（G12 收口，D33）。
//   - 权限：D33（目录 0700、文件 0600）。
//   - 损坏即未命中：§3.5 末 + §3.2 的同一判据（"缓存损坏只能变慢，不能改变结论"）。

// 与 shell 里那条 printf 逐字节相同的输入。
const (
	keyContentA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	keyContentB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	keyModel    = "deepseek-flash"
)

func TestKey_与冻结规范串的sha256一致(t *testing.T) {
	cases := []struct {
		name    string
		content string
		prompt  string
		model   string
		attempt int
		want    string
	}{
		{
			name: "规格示例 attempt=1", content: keyContentA, prompt: "v1", model: keyModel, attempt: 1,
			want: "e485521f5d8a583e79ed92cc096c4bda38acc073dbd3fd11a62bcb1d4a4801a4",
		},
		{
			// §6 G3 第 1 步：attempt=2 必须是**另一个**键，否则重写命中同一份失败产物。
			name: "attempt=2 是另一个键", content: keyContentA, prompt: "v1", model: keyModel, attempt: 2,
			want: "65e3ff303b9383eecca344de0c1bded640e04b14f661c468ee2f1a0531193c41",
		},
		{
			name: "换模型", content: keyContentA, prompt: "v1", model: "local-qwen3", attempt: 1,
			want: "b5edf646b9e0e4b6fca7a597d903a19afeaad3e157d632b1533b7fa1911bd005",
		},
		{
			name: "换内容", content: keyContentB, prompt: "v1", model: keyModel, attempt: 1,
			want: "c424eb49b361887e44e18dbadd398f4be127f9c968d6665494115b2702476674",
		},
		{
			name: "换 prompt 版本", content: keyContentA, prompt: "v2", model: keyModel, attempt: 1,
			want: "cbf509c44d8f48035dff9f79ab20c7c17590bd307f4438675243b8ff7b0ccd9c",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Key(c.content, c.prompt, c.model, c.attempt); got != c.want {
				t.Errorf("Key 与独立算出的 sha256 不一致:\n 得到 %s\n 期望 %s", got, c.want)
			}
		})
	}
}

// TestKey_形状是64位小写十六进制：文件名直接用它，形状错了会变成路径问题。
func TestKey_形状(t *testing.T) {
	k := Key(keyContentA, PromptVersion, keyModel, 1)
	if len(k) != 64 {
		t.Fatalf("键长度必须 64，得到 %d（%q）", len(k), k)
	}
	for _, r := range k {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			t.Fatalf("键必须是小写十六进制，出现 %q（%q）", r, k)
		}
	}
}

// TestKey_attempt1与2不同 单独再钉一次：这是本任务最重要的回归
// （§6 G3 第 1 步：attempt 不在键里，重写就是空操作）。
func TestKey_attempt1与2不同(t *testing.T) {
	if Key(keyContentA, "v1", keyModel, 1) == Key(keyContentA, "v1", keyModel, 2) {
		t.Fatal("attempt 必须参与缓存键：attempt=1 与 attempt=2 撞键会让重写变成空操作")
	}
}

func TestCache_PutGet往返(t *testing.T) {
	c, err := OpenCache(t.TempDir())
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	key := Key(keyContentA, "v1", keyModel, 1)

	if _, ok := c.Get(key); ok {
		t.Fatal("空缓存不该命中")
	}
	if err := c.Put(key, "F: 签发会话\nS: NONE"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, ok := c.Get(key)
	if !ok {
		t.Fatal("Put 之后必须命中")
	}
	if got != "F: 签发会话\nS: NONE" {
		t.Errorf("取回文本不符: %q", got)
	}

	// 覆盖写
	if err := c.Put(key, "F: 覆盖后的职责"); err != nil {
		t.Fatalf("覆盖 Put: %v", err)
	}
	if got, _ := c.Get(key); got != "F: 覆盖后的职责" {
		t.Errorf("覆盖写之后应取回新值，得到 %q", got)
	}
}

// TestCache_目录0700文件0600（D33）：缓存里会存**源码派生的产物**，
// 而 ~/.cache 在多用户机器上可读；目录不可被他人列举。
func TestCache_目录0700文件0600(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "idx")
	c, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	di, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat 缓存目录: %v", err)
	}
	if perm := di.Mode().Perm(); perm != 0o700 {
		t.Errorf("缓存目录权限必须是 0700，得到 %o", perm)
	}

	key := Key(keyContentA, "v1", keyModel, 1)
	if err := c.Put(key, "F: x"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	fi, err := os.Stat(filepath.Join(dir, key+".json"))
	if err != nil {
		t.Fatalf("stat 缓存文件: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("缓存文件权限必须是 0600，得到 %o", perm)
	}
}

// TestCache_文件名是键_且不残留临时文件（D33 的 tmp+rename 原子写）。
func TestCache_文件名与临时文件(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	key := Key(keyContentA, "v1", keyModel, 1)
	if err := c.Put(key, "F: x"); err != nil {
		t.Fatalf("Put: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != key+".json" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("缓存目录里应当只有 <key>.json，得到 %v", names)
	}
}

// TestCache_损坏即未命中：非法 JSON / 截断 / 版本不认识 / 键不符 / 空文本
// 全部当作未命中——缓存损坏只能变慢，不能改变结论，更不能返回半份文本。
func TestCache_损坏即未命中(t *testing.T) {
	key := Key(keyContentA, "v1", keyModel, 1)
	good := `{"v":1,"key":"` + key + `","content_sha256":"` + keyContentA + `","prompt":"v1","model":"` + keyModel + `","attempt":1,"text":"F: ok\nS: NONE"}`

	cases := []struct {
		name string
		body string
	}{
		{"非法 JSON", "not json at all"},
		{"截断的 JSON", good[:len(good)-10]},
		{"版本不认识", `{"v":2,"key":"` + key + `","text":"F: x"}`},
		{"版本缺失", `{"key":"` + key + `","text":"F: x"}`},
		{"键与文件名不符", `{"v":1,"key":"deadbeef","text":"F: x"}`},
		{"空文本", `{"v":1,"key":"` + key + `","text":""}`},
		{"空文件", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			cache, err := OpenCache(dir)
			if err != nil {
				t.Fatalf("OpenCache: %v", err)
			}
			if err := os.WriteFile(filepath.Join(dir, key+".json"), []byte(c.body), 0o600); err != nil {
				t.Fatalf("写坏缓存: %v", err)
			}
			if text, ok := cache.Get(key); ok {
				t.Fatalf("损坏的缓存必须当作未命中，却返回了 (%q, true)", text)
			}
		})
	}
}

// TestCache_正常值能读回（与上面那条互为对照：不是"一律不命中"）。
func TestCache_正常值能读回(t *testing.T) {
	key := Key(keyContentA, "v1", keyModel, 1)
	dir := t.TempDir()
	cache, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	body := `{"v":1,"key":"` + key + `","content_sha256":"` + keyContentA + `","prompt":"v1","model":"` + keyModel + `","attempt":1,"text":"F: ok"}`
	if err := os.WriteFile(filepath.Join(dir, key+".json"), []byte(body), 0o600); err != nil {
		t.Fatalf("写缓存: %v", err)
	}
	if text, ok := cache.Get(key); !ok || text != "F: ok" {
		t.Fatalf("正常缓存必须命中，得到 (%q, %v)", text, ok)
	}
}

// TestCache_非法键不越界：Get/Put 的 key 会被拼进文件路径，
// 一个带 `../` 的键就是路径穿越。**信任边界的输入校验不做取舍**：
// 非法形状一律当作未命中 / 拒绝写入，绝不出目录。
func TestCache_非法键(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "idx")
	c, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	bad := []string{
		"", "short", strings.Repeat("A", 64), // 大写
		strings.Repeat("g", 64), // 非十六进制
		"../../etc/passwd", strings.Repeat("a", 63), strings.Repeat("a", 65),
	}
	for _, k := range bad {
		if _, ok := c.Get(k); ok {
			t.Errorf("非法键 %q 不该命中", k)
		}
		if err := c.Put(k, "F: x"); err == nil {
			t.Errorf("非法键 %q 必须拒绝写入", k)
		}
	}
	// 目录里不该多出任何东西（尤其不该在 base 下出现文件）。
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 { // 只有 idx 目录
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("非法键不该写出任何文件，base 下却有 %v", names)
	}
}

// TestOpenCache_空目录报错：空字符串会退化成"当前目录"，是个静默的坑。
func TestOpenCache_空目录(t *testing.T) {
	if _, err := OpenCache(""); err == nil {
		t.Fatal("空缓存目录必须报错，不能静默退化成相对路径")
	}
}

// TestOpenCache_展开波浪号：冻结文档给的默认值是字面量 "~/.cache/idx"（§2.2 的
// config.toml 默认），不展开就会在当前目录下建一个名为 `~` 的目录。
func TestOpenCache_展开波浪号(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	c, err := OpenCache("~/.cache/idx")
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	key := Key(keyContentA, "v1", keyModel, 1)
	if err := c.Put(key, "F: x"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	want := filepath.Join(home, ".cache", "idx", key+".json")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("缓存没有落到 $HOME 下（展开 `~` 失败）: %v", err)
	}
}

// TestCache_Put写出的值形如§3.5的JSON：G12 收口要求文件名是哈希的同时，
// **值里必须能看出这份产物是为哪个输入算的**（D33），否则缓存没法调试、也没法清理。
func TestCache_Put写出的值形状(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenCache(dir)
	if err != nil {
		t.Fatalf("OpenCache: %v", err)
	}
	key := Key(keyContentA, "v1", keyModel, 2)
	entry := cacheEntry{
		V:             cacheVersion,
		Key:           key,
		ContentSHA256: keyContentA,
		Prompt:        "v1",
		Model:         keyModel,
		Attempt:       2,
		Text:          "F: 签发会话\nS: NONE",
	}
	if err := c.putEntry(entry); err != nil {
		t.Fatalf("putEntry: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, key+".json"))
	if err != nil {
		t.Fatalf("读缓存文件: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("缓存值必须是合法 JSON: %v\n%s", err, raw)
	}
	want := map[string]any{
		"v": float64(1), "key": key, "content_sha256": keyContentA,
		"prompt": "v1", "model": keyModel, "attempt": float64(2),
		"text": "F: 签发会话\nS: NONE",
	}
	if len(got) != len(want) {
		t.Fatalf("缓存值的字段集合不符（§3.5）：得到 %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("字段 %s：得到 %v，期望 %v", k, got[k], v)
		}
	}

	// Get 也要能读回 putEntry 写的东西（两条写入路径共用同一个格式）。
	if text, ok := c.Get(key); !ok || text != entry.Text {
		t.Errorf("putEntry 写的东西 Get 读不回来: (%q, %v)", text, ok)
	}
}
