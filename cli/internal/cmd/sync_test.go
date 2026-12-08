package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/HosheaLi/idx/internal/localcfg"
)

// ── M2 的 E2E 夹具：一个 OpenAI 兼容的假模型服务 ──────────────────────
//
// 纪律（TESTING §4.2）：测试之间不共享可变状态；**绝不发真实网络**；
// 每个用例自带 config.toml 与缓存目录。
type fakeModel struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	calls   int
	prompts []string
	reply   func(path, prompt string, call int) string
}

// newFakeModel 起一个假模型服务。reply 为 nil 时用 defaultReply。
func newFakeModel(t *testing.T, reply func(path, prompt string, call int) string) *fakeModel {
	t.Helper()
	f := &fakeModel{t: t, reply: reply}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		prompt := ""
		if len(body.Messages) > 0 {
			prompt = body.Messages[0].Content
		}
		path := pathInPrompt(prompt)

		f.mu.Lock()
		f.calls++
		call := f.calls
		f.prompts = append(f.prompts, prompt)
		replyFn := f.reply
		f.mu.Unlock()

		text := defaultReply(path)
		if replyFn != nil {
			text = replyFn(path, prompt, call)
		}
		resp := map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": text}}},
			"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeModel) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeModel) lastPrompt() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.prompts) == 0 {
		return ""
	}
	return f.prompts[len(f.prompts)-1]
}

// pathInPrompt 从 prompt 里取出"文件路径："那一行。
//
// 它必须与 prompt 的构造解耦：这里用的是**实测 prompt 的既有措辞**，
// 而测试只需要一个稳定的定位方式，不需要知道 prompt 的完整形状。
func pathInPrompt(prompt string) string {
	const marker = "文件路径："
	i := strings.Index(prompt, marker)
	if i < 0 {
		return ""
	}
	rest := prompt[i+len(marker):]
	if j := strings.IndexAny(rest, "\r\n"); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest)
}

// defaultReply 造一条必然过闸门的产物：锚点取文件里真实存在的标识符。
//
// `aVar` / `bVar` / `cVar` 是夹具约定：文件名首字母 + "Var"。
// 这不是"从实现反推期望值"——期望值来自 fixture 自己的文本（TESTING §1 的判据②）。
func defaultReply(path string) string {
	base := filepath.Base(path)
	letter := "a"
	if base != "" {
		letter = strings.ToLower(base[:1])
	}
	return fmt.Sprintf("F: 负责 %s 的入口逻辑\nS: 改 %sVar 之前先看 %sMain @%sMain",
		base, letter, letter, strings.ToUpper(letter))
}

// withModelConfig 写一份把模型指向假服务、缓存指向临时目录的本机配置。
func withModelConfig(t *testing.T, srvURL, cacheDir string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "idx"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[model]\nbase_url = \"" + srvURL + "\"\nname = \"fake-model\"\n" +
		"api_key_env = \"IDX_TEST_API_KEY\"\ntimeout_seconds = 10\nretries = 0\n\n" +
		"[cache]\ndir = \"" + cacheDir + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, "idx", "config.toml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IDX_CONFIG_DIR", dir)
	t.Setenv("IDX_TEST_API_KEY", "test-key")
}

// withoutModelConfig 让本机配置**不存在**（D21 的降级路径）。
func withoutModelConfig(t *testing.T) {
	t.Helper()
	t.Setenv("IDX_CONFIG_DIR", t.TempDir())
	t.Setenv("IDX_TEST_API_KEY", "")
}

// blockOf 从 INDEX.md 的原文里取出某个路径的条目块（含头行，到下一个 `## ` 之前）。
func blockOf(t *testing.T, doc, path string) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "## "+path+" ") {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("INDEX.md 里没有 %s 的条目块:\n%s", path, doc)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

// 夹具刻意是**真实形态**的 Go 工作区（TESTING §5 的纪律："真实形态目录树"）：
// 有 go.mod、有子包、有跨包导入——否则 R 永远解析不出东西，而"条目含 R"这条
// 判据就成了摆设（合成的平面小文件测不出解析器的问题）。
const (
	goMod = "module example.com/m\n\ngo 1.26\n"

	goA = "package main\n\nimport \"example.com/m/b\"\n\nconst AVar = 1\n\nfunc AMain() int { return b.BVar }\n"
	goB = "package main\n\nconst BVar = 2\n\nfunc BMain() int { return BVar }\n"

	// goBSub 是 a.go 导入的**子包**：R 的解析目标就是它。
	goBSub = "package b\n\nconst BVar = 2\n\nfunc BMain() int { return BVar }\n"
)

// writeGoWorkspace 落一套真实形态的 Go 工作区：go.mod + 根包两个文件 + 一个子包。
//
// 注意 go.mod **不在覆盖集合里**：后缀白名单没有 `mod`。它仍然能被
// `p.goModule()` 读到（那是按路径读，不走覆盖集合），这正是"关系解析需要
// 项目元信息，而元信息不一定在索引里"的常见形态。
func writeGoWorkspace(f *fixture) {
	f.write("go.mod", goMod)
	f.write("a.go", goA)
	f.write("b.go", goB)
	f.write("b/b.go", goBSub)
}

// TestSyncBuild产完整条目且增量只动漂移文件 是 M2 判据②的主线。
//
// 断言三件事，缺一不可：
//  1. `build` 后条目里有 F/R/A/S（不是骨架）
//  2. 改一个文件再 `sync`，只有那个文件的条目块变了 —— 未变化文件的条目
//     **一个字节都不变**（I4 最小性，§8）
//  3. 再跑一次 `sync`（无变化）→ 零次模型调用（增量不是"每次全量"）
func TestSync_Build产完整条目且增量只动漂移文件(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, nil)
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	f.commit("init")

	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	// 覆盖集合 = a.go + b.go + b/b.go（go.mod 的后缀不在白名单里，不进集合）。
	if got := fake.callCount(); got != 3 {
		t.Fatalf("build 应当对 3 个文件各调用一次模型，实际 %d 次", got)
	}
	doc1 := f.read(indexFileName)
	for _, want := range []string{
		"F: 负责 a.go 的入口逻辑",
		"A: ", // 契约是机械提取的（§4.2），具体形状由 extract 定
		"AVar",
		"R: b/b.go", // 跨包导入被解析成项目内的相对路径
		"S: 改 aVar 之前先看 aMain @AMain",
	} {
		if !strings.Contains(doc1, want) {
			t.Errorf("INDEX.md 缺少 %q:\n%s", want, doc1)
		}
	}
	blockB1 := blockOf(t, doc1, "b.go")

	// 只改 a.go 并提交 → sync 只应重做 a.go。
	f.write("a.go", "package main\n\nimport \"example.com/m/b\"\n\nconst AVar = 11\n\nfunc AMain() int { return b.BVar }\n")
	f.commit("改 AVar")
	before := fake.callCount()
	code, out, errs := f.run("sync")
	if code != exitOK {
		t.Fatalf("sync exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if got := fake.callCount() - before; got != 1 {
		t.Errorf("sync 应当只调用一次模型（只有 a.go 漂移），实际 %d 次\n%s", got, out)
	}
	doc2 := f.read(indexFileName)
	if got := blockOf(t, doc2, "b.go"); got != blockB1 {
		t.Errorf("未变化文件的条目块被改动了（违反 I4 最小性）:\n前:\n%s\n后:\n%s", blockB1, got)
	}
	if blockOf(t, doc2, "a.go") == blockOf(t, doc1, "a.go") {
		// 摘要一定变了（内容变了），所以整个块必然不同；这条是防止"什么都没写"
		t.Errorf("a.go 的条目块应当变化（摘要至少变了）")
	}

	// 无变化再跑一次：零模型调用。
	before = fake.callCount()
	code, out, errs = f.run("sync")
	if code != exitOK {
		t.Fatalf("第二次 sync exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if got := fake.callCount() - before; got != 0 {
		t.Errorf("无变化的 sync 不该调用模型，实际 %d 次\n%s", got, out)
	}
	if got := f.read(indexFileName); got != doc2 {
		t.Errorf("无变化的 sync 必须逐字节相同（否则每次跑都产生 diff，§4.1 第 2 条）")
	}
}

// TestSync_缓存命中不发请求 是 §5.4 的唯一可测形式。
//
// 把假服务关掉再跑 `sync --all`：缓存里有全部产物（键 = 内容+prompt+模型+attempt），
// 所以应当**一个请求都发不出去**却仍然写出同样的 INDEX.md。
//
// 依据：§5.4「命中即复用，不重新推理——把产物冻结在首次生成上」。
func TestSync_缓存命中不发请求(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, nil)
	cacheDir := t.TempDir()
	withModelConfig(t, fake.srv.URL, cacheDir)

	writeGoWorkspace(f)
	f.commit("init")
	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\n%s\n%s", code, out, errs)
	}
	doc1 := f.read(indexFileName)

	fake.srv.Close() // 网络没了
	code, out, errs := f.run("sync", "--all")
	if code != exitOK {
		t.Fatalf("sync --all exit = %d（缓存应当让它不需要网络）\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if got := f.read(indexFileName); got != doc1 {
		t.Errorf("缓存命中时重算的文档必须逐字节相同:\n前:\n%s\n后:\n%s", doc1, got)
	}
}

// TestSync_闸门丢弃单条S不影响标记 是 §4.1 规则 3 的回归。
//
// 依据：实测丢弃率（G1 2/16、G2 仅 9/16 特异）——把"丢一条 S"当成整体失败，
// 标记几乎永远写不进去。丢弃明细进 rejected.tsv，标记照写。
func TestSync_闸门丢弃单条S不影响标记(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, func(path, prompt string, call int) string {
		// 锚点在这个文件里不存在 → G1 必须丢弃它；F 是合法的（含 CJK、无顿号）。
		return "F: 负责入口逻辑\nS: 这条约束的锚点根本不存在 @nonexistentAnchor"
	})
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	f.commit("init")
	code, out, errs := f.run("build")
	if code != exitOK {
		t.Fatalf("build exit = %d（丢一条 S 不是整文件失败）\nstdout=%s\nstderr=%s", code, out, errs)
	}
	doc := f.read(indexFileName)
	if !strings.Contains(doc, "F: 负责入口逻辑") {
		t.Errorf("F 应当写进条目:\n%s", doc)
	}
	if strings.Contains(doc, "nonexistentAnchor") {
		t.Errorf("被闸门丢弃的 S 不该出现在 INDEX.md 里:\n%s", doc)
	}
	rejected := f.read(filepath.Join(".git", "idx", "rejected.tsv"))
	if !strings.Contains(rejected, "G1") {
		t.Errorf("丢弃明细应当记进 rejected.tsv（含闸门名），实际:\n%s", rejected)
	}
}

// TestSync_整文件失败时一个字节都不写 是 I5′ 与 D28 的联合回归。
//
// 依据：§4.1 规则 3 的反面（"有文件生成失败但其余成功 → 保持旧值"）+
// I5′（"部分成功一个字节都不写"）。模型返回一份没有 F 的输出 ⇒ 整文件失败。
func TestSync_整文件失败时一个字节都不写(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, func(path, prompt string, call int) string {
		return "我不知道该写什么" // 没有 F: 行
	})
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	f.commit("init")
	before := ""
	if _, err := os.Stat(filepath.Join(f.root, indexFileName)); err == nil {
		before = f.read(indexFileName)
	}
	code, _, errs := f.run("build")
	if code != exitGenFail {
		t.Fatalf("exit = %d，期望 %d（整文件生成失败）\nstderr=%s", code, exitGenFail, errs)
	}
	after := ""
	if _, err := os.Stat(filepath.Join(f.root, indexFileName)); err == nil {
		after = f.read(indexFileName)
	}
	if after != before {
		t.Errorf("生成失败时 INDEX.md 必须保持原样:\n前:\n%s\n后:\n%s", before, after)
	}
}

// TestBuild_未配置模型时写骨架条目 是 D21 的降级路径（也是 M1.5 判据不回退的保证）。
//
// 依据：§4.1 早就为"非模型生成的索引"留了位置——`model`/`prompt` 可省略。
// "从未配置模型"是用户的选择，不是故障：骨架索引仍然可校验、可维护、可进门禁。
func TestBuild_未配置模型时写骨架条目(t *testing.T) {
	f := newFixture(t)
	withoutModelConfig(t)
	writeGoWorkspace(f)
	f.commit("init")

	code, out, errs := f.run("build")
	if code != exitOK {
		t.Fatalf("build exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if !strings.Contains(errs, "未配置模型") {
		t.Errorf("降级必须可见（stderr 要有理由），实际:\n%s", errs)
	}
	// 理由里的路径必须是**实际读取的那个文件**：<配置目录>/idx/config.toml。
	// 曾经用 `localcfg.Dir() + "/config.toml"` 拼，少了一层 `idx/`，
	// 把排障的人指向一个不存在的文件（Path() 的包文档专门警告过这件事）。
	if want := localcfg.Path(); !strings.Contains(errs, want) {
		t.Errorf("降级理由应指出实际读取的配置文件 %s，实际:\n%s", want, errs)
	}
	doc := f.read(indexFileName)
	if strings.Contains(doc, "F:") {
		t.Errorf("降级路径不该有 F 段:\n%s", doc)
	}
	if !strings.Contains(doc, "## a.go "+f.blobDigest("a.go")) {
		t.Errorf("骨架条目应有头行与摘要:\n%s", doc)
	}
	if strings.Contains(doc, "\"model\"") || strings.Contains(doc, "\"prompt\"") {
		t.Errorf("非模型生成的索引不该带 model/prompt（§4.1）:\n%s", doc)
	}

	// 骨架索引在无模型时仍然可维护：新增一个文件 → sync 只更新摘要与标记。
	f.write("c.go", "package main\n\nconst CVar = 3\n\nfunc CMain() int { return CVar }\n")
	f.commit("加 c")
	if code, out, errs := f.run("sync"); code != exitOK {
		t.Fatalf("降级 sync exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	doc = f.read(indexFileName)
	if !strings.Contains(doc, "## c.go "+f.blobDigest("c.go")) {
		t.Errorf("降级 sync 应当补上新文件的骨架条目:\n%s", doc)
	}
	if strings.Contains(doc, "F:") {
		t.Errorf("降级路径不该凭空产出 F:\n%s", doc)
	}

	// 已有正文的索引 + 模型不可用 → exit 3 且不写标记（D36）。
	fake := newFakeModel(t, nil)
	withModelConfig(t, fake.srv.URL, t.TempDir())
	if code, _, _ := f.run("build"); code != exitOK {
		t.Fatalf("build（有模型）失败")
	}
	withoutModelConfig(t)
	before := f.read(indexFileName)
	code, _, errs = f.run("sync", "--all")
	if code != exitGenFail {
		t.Fatalf("已有正文 + 无模型时 sync exit = %d，期望 %d\nstderr=%s", code, exitGenFail, errs)
	}
	if f.read(indexFileName) != before {
		t.Errorf("exit 3 时不得改动 INDEX.md")
	}
}

// TestSync_All在OVERDUE下可用 是 D37 的回归。
//
// 改一行 `.idx.toml` 的 exclude → cov 指纹变 → 整份索引判 OVERDUE（§1.1）。
// 无 `--all` 的 sync 必须拒绝（它只处理变化集，修不了断言基础）；
// `sync --all` 必须能整份重做。
func TestSync_All在OVERDUE下可用(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, nil)
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	f.write("gen/x.go", "package gen\n\nvar xVar = 1\n")
	f.commit("init")
	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\n%s\n%s", code, out, errs)
	}

	// 改覆盖规则 → cov 变。
	f.write(".idx.toml", "[coverage]\nexclude = [\"gen/\"]\n")
	f.commit("排除 gen")

	code, _, errs := f.run("sync")
	if code != exitUnknown {
		t.Errorf("OVERDUE 下无 --all 的 sync 应当 exit %d，实际 %d\nstderr=%s", exitUnknown, code, errs)
	}
	code, out, errs := f.run("sync", "--all")
	if code != exitOK {
		t.Fatalf("sync --all 在 OVERDUE 下应当可用，实际 exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	doc := f.read(indexFileName)
	if strings.Contains(doc, "## gen/x.go") {
		t.Errorf("新规则排除了 gen/，它的条目应当被删掉:\n%s", doc)
	}
	if code, out, _ := f.run("status"); code != exitOK {
		t.Errorf("重建后 status 应当 CLEAN，实际 exit=%d\n%s", code, out)
	}
}

// TestSync_Rev把标记指向指定提交 是 G2 收口（D30）的回归。
//
// 依据：`--rev` 的语义是"这次要索引到哪个状态"，且必须解析成**完整提交 sha**
// ——把短 sha 或 tag 写进标记会让断言依赖"那个名字此刻指向什么"。
func TestSync_Rev把标记指向指定提交(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, nil)
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	first := f.commit("第一次")
	if code, out, errs := f.run("build", "--rev", first); code != exitOK {
		t.Fatalf("build --rev exit = %d\n%s\n%s", code, out, errs)
	}
	marker := f.read(indexFileName)
	if !strings.Contains(marker, "\"src_id\":\""+first+"\"") {
		t.Errorf("标记的 src_id 应当是完整提交 sha %s:\n%s", first, marker)
	}

	f.write("c.go", "package main\n\nconst CVar = 3\n\nfunc CMain() int { return CVar }\n")
	f.commit("第二次")
	if code, out, errs := f.run("sync"); code != exitOK {
		t.Fatalf("sync exit = %d\n%s\n%s", code, out, errs)
	}

	// 不存在的 rev → exit 2，且**不写**标记。
	before := f.read(indexFileName)
	code, _, errs := f.run("sync", "--rev", "0000000000000000000000000000000000000000")
	if code != exitUnknown {
		t.Errorf("不存在的 rev 应当 exit %d，实际 %d\nstderr=%s", exitUnknown, code, errs)
	}
	if f.read(indexFileName) != before {
		t.Errorf("失败时不得改动 INDEX.md")
	}
}

// TestSync_删除文件会移除条目 是 ORPHAN 清理的回归。
func TestSync_删除文件会移除条目(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, nil)
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	f.commit("init")
	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\n%s\n%s", code, out, errs)
	}
	if err := os.Remove(filepath.Join(f.root, "b.go")); err != nil {
		t.Fatal(err)
	}
	f.commit("删 b")
	if code, out, errs := f.run("sync"); code != exitOK {
		t.Fatalf("sync exit = %d\n%s\n%s", code, out, errs)
	}
	if doc := f.read(indexFileName); strings.Contains(doc, "## b.go") {
		t.Errorf("被删文件的条目应当移除:\n%s", doc)
	}
}

// TestSync_二进制文件只写摘要不生成正文 是 D39 的回归。
//
// 依据：§9.1.2 让二进制"跳过"（不送模型），但把它从覆盖集合里摘掉会让每次
// 增删一个 png 都在 MISSING/ORPHAN 之间来回——而 R10 的验收正是
// "覆盖集合外的变化不算漂移"。
func TestSync_二进制文件只写摘要不生成正文(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, nil)
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	// 后缀在白名单里（.json），内容含 NUL → 内容层判为二进制。
	f.write("data.json", "{\"a\":\x00}\n")
	f.commit("init")

	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\n%s\n%s", code, out, errs)
	}
	// 三个覆盖文件送给模型（a.go / b.go / b/b.go），data.json 是二进制 → 不送。
	if got := fake.callCount(); got != 3 {
		t.Errorf("二进制文件不该送给模型：应当只有 3 次调用，实际 %d 次", got)
	}
	doc := f.read(indexFileName)
	if !strings.Contains(doc, "## data.json "+f.blobDigest("data.json")) {
		t.Errorf("二进制文件仍应有骨架条目（头行 + 摘要）:\n%s", doc)
	}
	if strings.Contains(blockOf(t, doc, "data.json"), "F:") {
		t.Errorf("二进制文件不该有正文（不送模型）:\n%s", doc)
	}
	if code, out, _ := f.run("status"); code != exitOK {
		t.Errorf("status 应当 CLEAN（二进制仍是覆盖集合成员），实际 exit=%d\n%s", code, out)
	}
}

// TestSync_固定预算重写的输入含旧F 断言 §7.2 的机制（不是模型的判断力）。
//
// KEEP/REPLACE 被判据推翻后，正确写法是"在固定预算内重新表述"——所以重写请求
// 必须**带着旧 F**，且 prompt 必须包含那条指令。模型是否会照做属于
// TESTING §7 的"测不了的部分"，这里只钉住输入。
func TestSync_固定预算重写的输入含旧F(t *testing.T) {
	f := newFixture(t)
	fake := newFakeModel(t, nil)
	withModelConfig(t, fake.srv.URL, t.TempDir())

	writeGoWorkspace(f)
	f.commit("init")
	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("build exit = %d\n%s\n%s", code, out, errs)
	}

	// 只改实现体：导出声明集合不变 ⇒ C1 ⇒ 这次是"固定预算重写"而不是重做（§7.1）。
	f.write("a.go", "package main\n\nimport \"example.com/m/b\"\n\nconst AVar = 1\n\nfunc AMain() int { return b.BVar + 1 }\n")
	f.commit("改实现")
	if code, out, errs := f.run("sync"); code != exitOK {
		t.Fatalf("sync exit = %d\n%s\n%s", code, out, errs)
	}
	p := fake.lastPrompt()
	if !strings.Contains(p, "负责 a.go 的入口逻辑") {
		t.Errorf("重写请求必须带上旧 F（§7.2 固定预算重写的输入）:\n%s", p)
	}
	if !strings.Contains(p, "重新表述") {
		t.Errorf("重写请求必须包含「在预算内重新表述、不要追加」的指令:\n%s", p)
	}
}

// TestSync_DirBackend全链路 是 dir 侧的最小回归（M1.5 的路径在 M2 之后仍要能用）。
//
// dir 读不到旧内容 → 每个变化文件都按 C4 保守处理；无模型时降级为骨架。
func TestSync_DirBackend全链路(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	withoutModelConfig(t)
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(goA), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, root: root}

	if code, out, errs := f.run("build"); code != exitOK {
		t.Fatalf("dir build exit = %d\n%s\n%s", code, out, errs)
	}
	if code, out, errs := f.run("status"); code != exitOK {
		t.Fatalf("dir status exit = %d\n%s\n%s", code, out, errs)
	}
	if code, out, errs := f.run("sync"); code != exitOK {
		t.Fatalf("dir sync exit = %d\n%s\n%s", code, out, errs)
	}
	// `--rev` 在 dir 下必须拒绝。
	if code, _, errs := f.run("sync", "--rev", "42"); code != exitUnknown {
		t.Errorf("dir 下 --rev 应 exit %d，实际 %d\nstderr=%s", exitUnknown, code, errs)
	}
}

// TestSync_无INDEX时提示先build 是 D31 的回归。
//
// 依据：sync 是增量路径，没有基线就无从求"增量"；**不静默退化成全量**
// ——那会让一次误敲的 sync 花掉一整轮的模型费用。
func TestSync_无INDEX时提示先build(t *testing.T) {
	f := newFixture(t)
	withoutModelConfig(t)
	writeGoWorkspace(f)
	f.commit("init")

	code, _, errs := f.run("sync")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 %d", code, exitUnknown)
	}
	if !strings.Contains(errs, "idx build") {
		t.Errorf("错误信息应当提示 idx build，实际:\n%s", errs)
	}
}

// ── M5 · P1/P7：模型消耗账必须与"发出去的请求"同生共死 ──────────────

// TestModelStats_重写也要计数 是 P1 的判据（真机验收发现：provider 计费 787 次请求，
// idx 自报 392 次——重写走 genRewriter→Generator，而计数器长在 bodyBuilder.draft 里）。
//
// 断言四件事：
//  1. 夹具自身收到 6 次请求（3 文件 × 首轮 + 重写轮）——先证明重写真的发生了；
//  2. 汇总里的"模型调用"必须是 6，不是 3；
//  3. token 账目按请求累加（假服务每次回 1+1）；
//  4. 重跑全量：0 次调用、**命中 6 次**（旧实现在这条路上报 0 命中）。
func TestModelStats_重写也要计数(t *testing.T) {
	f := newFixture(t)
	// 首轮回一个违反 G3（顿号 ≥2）的 F → 触发带失败反馈的重写；重写轮守规矩。
	fake := newFakeModel(t, func(path, prompt string, call int) string {
		if call%2 == 1 {
			return "F: 甲、乙、丙三件事\nS: NONE\n"
		}
		return "F: 负责 " + path + " 的入口逻辑\nS: NONE\n"
	})
	withModelConfig(t, fake.srv.URL, t.TempDir())
	writeGoWorkspace(f)
	f.commit("init")

	code, out, errs := f.run("build")
	if code != exitOK {
		t.Fatalf("build exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if got := fake.callCount(); got != 6 {
		t.Fatalf("夹具前提不成立：3 个文件各被重写一次应当是 6 次请求，实际 %d 次", got)
	}
	if !strings.Contains(out, "模型调用 6（缓存命中 0）") {
		t.Errorf("P1：重写也是真调用，必须计入汇总。实际输出：\n%s", out)
	}
	if !strings.Contains(out, "tokens 输入 6 / 输出 6") {
		t.Errorf("P7：token 用量必须按请求累加（假服务每次 1+1）。实际输出：\n%s", out)
	}

	// 重跑全量：两次尝试都该命中缓存 → 0 调用、6 命中（旧实现在真模型路径上从不计命中）。
	code, out, errs = f.run("sync", "--all")
	if code != exitOK {
		t.Fatalf("sync --all exit = %d\nstdout=%s\nstderr=%s", code, out, errs)
	}
	if !strings.Contains(out, "模型调用 0（缓存命中 6）") {
		t.Errorf("P1/P7：全命中时应当报 0 调用 / 6 命中，实际：\n%s", out)
	}
	if !strings.Contains(out, "tokens 输入 0 / 输出 0") {
		t.Errorf("P7：缓存命中不花 token，账目必须是 0：\n%s", out)
	}
}

// newHTTPErrorModel 起一个**总是返回指定 HTTP 状态**的假服务（P5 用）。
func newHTTPErrorModel(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestBuild_配置类失败要给可操作指引 是 P5 的判据。
//
// 真机验收里第一次把模型名写错（`ds-v4.1-flash`），用户只看到一行
// "整文件生成失败 2 个（不写索引，产物已进缓存，可重跑续做）"——真因
// （HTTP 400 + 可用的模型名清单）只躺在 .git/idx/rejected.tsv 里，
// 而"可重跑续做"对配置错误是**误导**：改配置前重跑永远不会成功。
//
// 四件事必须同时成立：① 原始报文片段上屏 ② 给出配置指引
// ③ **不出现**"可重跑续做" ④ 一个字节都不写（D28）。
func TestBuild_配置类失败要给可操作指引(t *testing.T) {
	f := newFixture(t)
	srv := newHTTPErrorModel(t, http.StatusBadRequest,
		`{"error":{"message":"The supported API model names are deepseek-flash, but you passed ds-v4.1-flash."}}`)
	withModelConfig(t, srv.URL, t.TempDir())
	writeGoWorkspace(f)
	f.commit("init")

	code, out, errs := f.run("build")
	if code != exitGenFail {
		t.Fatalf("配置类失败应当 exit %d，实际 %d\nstdout=%s\nstderr=%s", exitGenFail, code, out, errs)
	}
	if !strings.Contains(errs, "HTTP 400") {
		t.Errorf("P5①：原始报文片段必须上屏（否则用户只能去翻状态文件）:\n%s", errs)
	}
	if !strings.Contains(errs, "检查本机配置 [model]") {
		t.Errorf("P5②：必须给出配置指引:\n%s", errs)
	}
	if strings.Contains(errs, "可重跑续做") {
		t.Errorf("P5③：配置类错误不得出现\"可重跑续做\"（改配置前重跑必失败）:\n%s", errs)
	}
	if _, err := os.Stat(filepath.Join(f.root, indexFileName)); err == nil {
		t.Error("P5④：整文件失败时一个字节都不该写（D28）")
	}
}
