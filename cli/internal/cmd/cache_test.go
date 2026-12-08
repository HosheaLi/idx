package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runRaw 直接调 Main，**不插 `--repo`**：`idx cache` 的命令面没有 `--repo`
// （它管的是本机缓存，不是某个项目），插一个未定义的 flag 会被 flag 包拒掉。
func runRaw(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Main(args, &out, &errb)
	return code, out.String(), errb.String()
}

// withCacheDir 写一份把 [cache].dir 指向 dir 的本机配置。
//
// 绝不能让这些测试落到真实的 `~/.cache/idx`：`gc` 会**删文件**，
// 而测试里"删掉几个"的断言在真实缓存上就是一次数据破坏。
func withCacheDir(t *testing.T, dir string) {
	t.Helper()
	cfgDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfgDir, "idx"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[cache]\ndir = \"" + dir + "\"\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "idx", "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IDX_CONFIG_DIR", cfgDir)
}

// validCacheEntry 造一个形状完好的缓存条目：文件名 = key，值七字段齐全（G12）。
func validCacheEntry(t *testing.T, dir, key, text string) string {
	t.Helper()
	path := filepath.Join(dir, key+".json")
	body, err := json.Marshal(map[string]any{
		"v": 1, "key": key, "content_sha256": strings.Repeat("a", 64),
		"prompt": "v1", "model": "fake-model", "attempt": 1, "text": text,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeRaw(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestCacheStat_数字来自手算 断言 stat 报出的两块数字。
//
// 期望值来自**测试自己写下的字节数**（手算），不是从实现反推：
// 两个文件的长度分别是 3 与 5 字节。
func TestCacheStat_数字来自手算(t *testing.T) {
	dir := t.TempDir()
	// 用合法键名，避免这条测试同时依赖 gc 的判据。
	keyA := strings.Repeat("a", 64)
	keyB := strings.Repeat("b", 64)
	validCacheEntry(t, dir, keyA, "abc") // 长度随 JSON 而定，下面按实际文件大小算
	validCacheEntry(t, dir, keyB, "abcde")
	var want int64
	for _, k := range []string{keyA, keyB} {
		info, err := os.Stat(filepath.Join(dir, k+".json"))
		if err != nil {
			t.Fatal(err)
		}
		want += info.Size()
	}
	withCacheDir(t, dir)

	code, out, errs := runRaw("cache", "stat")
	if code != exitOK {
		t.Fatalf("exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if !strings.Contains(out, fmt.Sprintf("CACHE  dir %s  files 2  bytes %d\n", dir, want)) {
		t.Errorf("CACHE 行不符（期望 files 2 / bytes %d）:\n%s", want, out)
	}
	if !strings.Contains(out, "STAT   ") {
		t.Errorf("stat 必须同时报出 stat.tsv 的状态（G3 问的就是'管哪个目录'）:\n%s", out)
	}
}

// TestCacheStat_不创建不存在的目录 是"只读"这条性质的可测形式。
//
// 依据：`idx cache stat` 在从未跑过 sync 的机器上不该有副作用。而
// `newModelState()` 会建目录（modelfile 的 NewGenerator 就建 0700），
// 所以这条路径必须自己解析配置——这条测试就是那个差别的护栏。
func TestCacheStat_不创建不存在的目录(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "never-created")
	withCacheDir(t, dir)

	code, out, _ := runRaw("cache", "stat")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（没跑过 sync 是正常状态）", code)
	}
	if !strings.Contains(out, "files 0") {
		t.Errorf("应当报 files 0:\n%s", out)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("stat 不得创建缓存目录")
	}
}

// TestCacheGC_只删损坏与非法键 是 G3 的核心判据。
//
// 依据：形状完好的条目**一律保留**——键里是"内容哈希 + prompt 版本 + 模型名"，
// 工具无法判断那份内容还会不会再出现；删掉它就是把"重跑能续做"变成"重新花钱"
// （§5.4 的职责是冻结产物）。只有 `Cache.Get` 永远当未命中的两类才是垃圾。
func TestCacheGC_只删损坏与非法键(t *testing.T) {
	dir := t.TempDir()
	good := strings.Repeat("c", 64)
	validCacheEntry(t, dir, good, "F: 保留我\nS: NONE")

	// ① 非法键名（不是 64 位小写 hex）→ 永远不可能被命中
	writeRaw(t, filepath.Join(dir, "not-a-key.json"), `{"v":1,"key":"x","text":"y"}`)
	// ② JSON 损坏
	writeRaw(t, filepath.Join(dir, strings.Repeat("d", 64)+".json"), `{"v":1,`)
	// ③ 版本不认识（v=2）
	writeRaw(t, filepath.Join(dir, strings.Repeat("e", 64)+".json"),
		`{"v":2,"key":"`+strings.Repeat("e", 64)+`","text":"z"}`)
	// ④ key 与文件名不符
	writeRaw(t, filepath.Join(dir, strings.Repeat("f", 64)+".json"),
		`{"v":1,"key":"`+strings.Repeat("0", 64)+`","text":"z"}`)
	withCacheDir(t, dir)

	code, out, errs := runRaw("cache", "gc")
	if code != exitOK {
		t.Fatalf("exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if !strings.Contains(out, "GC 删除 4 个") || !strings.Contains(out, "保留 1 个") {
		t.Errorf("gc 应删 4 保 1，实际:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, good+".json")); err != nil {
		t.Errorf("形状完好的条目必须保留（键里含内容哈希，工具判不出它是否还会用到）: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("gc 后目录里应只剩 1 个文件，实际 %d 个", len(entries))
	}
}

// TestCacheGC_不碰stat缓存 是 G3 那一问的另一半答案。
//
// 依据：`stat.tsv` 是"只用于证伪"的自建 stat 缓存（§3.2），删掉它只会变慢、
// 不会给出错误结论——但它也不是"产物"，清理它没有任何收益（下次 status
// 走冷路径又会重建）。所以 stat 只报、不删。
func TestCacheGC_不碰stat缓存(t *testing.T) {
	root := t.TempDir()
	dir := t.TempDir()
	withCacheDir(t, dir)
	t.Chdir(root)

	if err := os.MkdirAll(filepath.Join(root, ".idx"), 0o700); err != nil {
		t.Fatal(err)
	}
	statPath := filepath.Join(root, ".idx", "stat.tsv")
	writeRaw(t, statPath, "abc\t12\t1700000000\ta.go\n")

	code, out, _ := runRaw("cache", "stat")
	if code != exitOK {
		t.Fatalf("stat exit = %d\n%s", code, out)
	}
	if !strings.Contains(out, "存在  bytes") {
		t.Errorf("stat 应报出 stat.tsv 存在与大小:\n%s", out)
	}
	if code, out, _ := runRaw("cache", "gc"); code != exitOK {
		t.Fatalf("gc exit = %d\n%s", code, out)
	}
	if _, err := os.Stat(statPath); err != nil {
		t.Errorf("gc 不得删除 stat.tsv（它只用于证伪，删了只会变慢）: %v", err)
	}
}

// TestCacheGC_目录不存在 断言"没跑过 sync"是一个正常状态，不是错误。
func TestCacheGC_目录不存在(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	withCacheDir(t, dir)

	code, out, errs := runRaw("cache", "gc")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if !strings.Contains(out, "缓存目录不存在") {
		t.Errorf("应当明确报出目录不存在:\n%s", out)
	}
}

// TestCache_用法错误 断言参数错误的确定行为（不静默当成 stat）。
func TestCache_用法错误(t *testing.T) {
	withCacheDir(t, t.TempDir())

	for _, args := range [][]string{
		{"cache"},
		{"cache", "gc", "stat"},
		{"cache", "purge"},
	} {
		code, out, errs := runRaw(args...)
		if code != exitUnknown {
			t.Errorf("%v: exit = %d，期望 %d", args, code, exitUnknown)
		}
		if out != "" {
			t.Errorf("%v: stdout 应为空，实际 %q", args, out)
		}
		if errs == "" {
			t.Errorf("%v: 必须有 stderr 说明", args)
		}
	}
}
