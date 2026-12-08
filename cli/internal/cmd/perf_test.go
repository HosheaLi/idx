package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestDirStatusPerformance 是 M1.5 判据 ④：**无 VCS 目录**上
// `status` 热 ≤300ms / 冷 ≤500ms（PRD R4 的 dir 行）。
//
// dir 没有 git，所以它的 L1 就是"遍历工作区 + 摘要全量比对"（§9.1.3.1），
// 而自建 stat 缓存是唯一能把它做成"热路径"的东西（§3.2）。
// 默认跳过；跑法：IDX_PERF=1 go test ./internal/cmd/ -run TestDirStatus -v
func TestDirStatusPerformance(t *testing.T) {
	if os.Getenv("IDX_PERF") == "" {
		t.Skip("设 IDX_PERF=1 才跑（生成约 6.8k 文件的无 VCS 目录）")
	}
	// **必须钉住本机配置目录**（同 cli_test.go 的 newFixture / M5 的 T1）：
	// 不钉就会读开发者真实的 `~/.config/idx/config.toml`——配了模型的人跑 `make perf`
	// 会对 6,804 个文件**真发几千次请求**（又慢又花钱）。性能夹具要的是骨架路径。
	t.Setenv("IDX_CONFIG_DIR", t.TempDir())

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	n := writePerfTree(t, root)
	t.Logf("夹具：%d 个文件（真实形态，**无版本控制**）+ png/min.js/300KB 各 1", n)

	// 用 CLI 自己建索引：这同时是"无 VCS 目录上 build 可用"的一次实战。
	var o, e bytes.Buffer
	if code := Main([]string{"build", "--repo", root}, &o, &e); code != exitOK {
		t.Fatalf("build exit = %d\nstdout:%s\nstderr:%s", code, o.String(), e.String())
	}
	t.Logf("build：%s", strings.TrimSpace(o.String()))

	run := func() time.Duration {
		var so, se bytes.Buffer
		start := time.Now()
		code := Main([]string{"status", "--repo", root}, &so, &se)
		d := time.Since(start)
		if code != exitOK {
			t.Fatalf("status exit = %d\nstdout:%s\nstderr:%s", code, so.String(), se.String())
		}
		if !strings.Contains(so.String(), "STALE        漂移 0 个") {
			t.Fatalf("刚 build 完应无漂移:\n%s", so.String())
		}
		return d
	}

	// 预热 OS 页缓存（首次运行受页缓存影响，PRD 提到可到 ~725ms）——
	// 预热跑完之后**删掉 stat 缓存**，这样"冷"量的是"没有 idx 缓存"，
	// 而不是"文件还没进页缓存"。两件事混在一起就说不清 500ms 花在哪。
	run()
	if err := os.RemoveAll(filepath.Join(root, ".idx")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".idx")); err == nil {
		t.Fatal("预热的缓存应已被删掉，否则测不出冷路径")
	}

	cold := run()
	samples := make([]time.Duration, 0, 5)
	for i := 0; i < 5; i++ {
		samples = append(samples, run())
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	hot := samples[len(samples)/2]

	t.Logf("dir 的 status：冷路径 %v（无 stat 缓存，全量 sha256）；热路径中位数 %v（缓存命中跳过哈希）", cold, hot)
	t.Logf("样本：%v", samples)
	t.Logf("门槛（PRD R4）：冷 ≤500ms / 热 ≤300ms")

	if cold > 500*time.Millisecond {
		t.Errorf("dir 冷路径 %v 超过 500ms", cold)
	}
	if hot > 300*time.Millisecond {
		t.Errorf("dir 热路径 %v 超过 300ms", hot)
	}
}

// writePerfTree 造一棵真实形态的目录树：5 层深、3 叉（3^5 = 243 个叶目录）、
// 每叶 7×4=28 个文件 ≈ 6.8k，外加三个"应当被排除"的文件
// （后缀非白名单 / 压缩产物 / 超体积）。git 与 dir 两个夹具共用它，
// 这样两种 backend 的量级可比。
func writePerfTree(t *testing.T, root string) int {
	t.Helper()
	const (
		depth  = 5
		fanout = 3
		perDir = 7
	)
	exts := []string{"go", "md", "json", "ts"}
	dirs := []string{"."}
	for d := 0; d < depth; d++ {
		var next []string
		for _, base := range dirs {
			for i := 0; i < fanout; i++ {
				next = append(next, filepath.Join(base, fmt.Sprintf("pkg%02d", i)))
			}
		}
		dirs = next
	}

	n := 0
	for _, dir := range dirs {
		abs := filepath.Join(root, dir)
		if err := os.MkdirAll(abs, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < perDir; i++ {
			for _, ext := range exts {
				name := fmt.Sprintf("file%03d_%d.%s", i, len(exts)*len(dir), ext)
				body := fmt.Sprintf("// %s\npackage pkg\n\nvar V%d = %d\n", filepath.Join(dir, name), i, i)
				if err := os.WriteFile(filepath.Join(abs, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
				n++
			}
		}
	}
	if err := os.WriteFile(filepath.Join(root, "logo.png"), []byte("\x89PNG\r\n\x1a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "static.min.js"), []byte("var a=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 300*1024)
	for i := range big {
		big[i] = 'x'
	}
	if err := os.WriteFile(filepath.Join(root, "big.go"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestStatusPerformanceOnClonedRepo 是 PRD R4 / TESTING §5.1 的性能验收：
// 真实形态目录树上，**file:// clone 出来的**仓库里完整 `status` ≤150ms。
//
// 夹具纪律（TESTING §5「性能断言的夹具纪律」，三条缺一条数字就不可信）：
//
//	(a) 真实形态的目录树——多级子目录、混合文件名，不是合成平面小文件
//	    （同一份 1.7 万文件，真实形态比平面慢 70%）
//	(b) git clone **file://** 出来的仓库，不是 git init + 复制
//	    （racy git 只在 clone 态出现：工作区 mtime == .git/index mtime）
//	(c) 跑的是哪几个子进程要逐条打印出来，否则数字无法被复核
//
// 默认跳过（会生成约 6.6k 文件并提交/克隆，十几秒）。跑法：IDX_PERF=1 go test ./internal/cmd/ -run TestStatusPerformance -v
func TestStatusPerformanceOnClonedRepo(t *testing.T) {
	if os.Getenv("IDX_PERF") == "" {
		t.Skip("设 IDX_PERF=1 才跑（生成约 6.6k 文件的临时仓库并 file:// 克隆）")
	}

	src := perfSourceRepo(t)
	clone := perfClone(t, src)

	// 先确认结论正确——性能数字只有在结论正确时才有意义。
	var out, errb bytes.Buffer
	if code := Main([]string{"status", "--repo", clone}, &out, &errb); code != exitOK {
		t.Fatalf("status exit = %d，期望 0\nstdout:\n%s\nstderr:\n%s", code, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "STALE        漂移 0 个") {
		t.Fatalf("clone 后应为 CLEAN，实际:\n%s", out.String())
	}
	t.Logf("status 输出:\n%s", out.String())

	// 5 次预热 + 7 次测量取中位数：首次运行受 OS 页缓存影响（实测可到 ~725ms），
	// 样本数取大一点是为了让**中位数**不受同机其他负载造成的离群点影响——
	// 门槛本身不因抖动放宽（放宽门槛等于把不达标藏起来）。
	for i := 0; i < 5; i++ {
		Main([]string{"status", "--repo", clone}, &bytes.Buffer{}, &bytes.Buffer{})
	}
	samples := make([]time.Duration, 0, 7)
	for i := 0; i < 7; i++ {
		var o, e bytes.Buffer
		start := time.Now()
		code := Main([]string{"status", "--repo", clone}, &o, &e)
		d := time.Since(start)
		if code != exitOK {
			t.Fatalf("第 %d 次测量 exit = %d\nstdout:%s\nstderr:%s", i+1, code, o.String(), e.String())
		}
		samples = append(samples, d)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	median := samples[len(samples)/2]

	t.Logf("完整 status 的子进程清单（§9.1.3.1 的 L1 三子进程）：")
	t.Logf("  1. git ls-tree -r -l -z HEAD          （覆盖集合候选 + 体积 + blob sha1）")
	t.Logf("  2. git rev-parse HEAD                 （Identify）")
	t.Logf("  3. git diff --name-only -z <src_id> HEAD （覆盖谓词的变化清单）")
	t.Logf("样本：%v", samples)
	t.Logf("中位数：%v（门槛 150ms，PRD R4）", median)

	if median > 150*time.Millisecond {
		t.Fatalf("完整 status 中位数 %v 超过门槛 150ms", median)
	}

	// L2（--worktree）：这是切片 6 的"racy 冷路径"验收。PRD R4 给 git 的门槛是
	// 「热 ≤150ms；**clone 后放宽到 1s**」——这里量的正是 clone 态的冷路径
	// （本地没有 stat 缓存，且 racy git 会让 git 自己每次都重算内容哈希）。
	// 它也是自建 stat 缓存存在的理由（§3.2：324ms vs git 的 447ms）。
	measure := func(label string) time.Duration {
		var o, e bytes.Buffer
		start := time.Now()
		code := Main([]string{"status", "--worktree", "--repo", clone}, &o, &e)
		d := time.Since(start)
		if code != exitOK {
			t.Fatalf("%s：status --worktree exit = %d\nstdout:%s\nstderr:%s", label, code, o.String(), e.String())
		}
		if !strings.Contains(o.String(), "STALE        漂移 0 个") {
			t.Fatalf("%s：--worktree 在干净 clone 上应报 CLEAN:\n%s", label, o.String())
		}
		return d
	}
	coldL2 := measure("冷路径")
	hotL2 := measure("热路径（缓存已建）")
	t.Logf("status --worktree：冷路径 %v（首次，无 stat 缓存）；热路径 %v（缓存命中，跳过哈希）", coldL2, hotL2)
	t.Logf("自建缓存位置：%s", filepath.Join(clone, ".git", "idx", "stat.tsv"))
	if coldL2 > time.Second {
		t.Fatalf("clone 态下 status --worktree 冷路径 %v 超过 PRD R4 的 1s 门槛", coldL2)
	}
}

// perfSourceRepo 造一个真实形态的仓库：多层子目录、混合文件名、含被排除的文件，
// 提交源码，再提交一份 INDEX.md（这样 clone 之后索引跟着项目走）。
//
// INDEX.md 的标记指向**第一个提交**，INDEX.md 自己是第二个提交且被覆盖规则排除，
// 所以覆盖谓词（提交↔提交）在覆盖集合内为空——这同时是 §9.1.4 的一次实战：
// 「覆盖集合外的改动不引起 STALE」。
func perfSourceRepo(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, errb.String())
		}
		return strings.TrimSpace(out.String())
	}
	git("init", "--quiet", "-b", "main")
	git("config", "user.email", "idx@example.com")
	git("config", "user.name", "idx perf")
	git("config", "core.quotepath", "true")

	// 真实形态：5 层深、每层 3 个子目录（3^5 = 243 个叶目录）、每叶 7×4=28 个文件
	// → 约 6.8k 文件，与 §3.7 的 6,616 文件基准同量级。
	// 平面仓库会低估遍历成本，所以形态本身就是夹具的一部分。
	n := writePerfTree(t, root)
	t.Logf("夹具：%d 个文件（真实形态）+ png/min.js/300KB 各 1", n)

	git("add", "-A")
	git("commit", "--quiet", "-m", "perf fixture")
	c1 := git("rev-parse", "HEAD")
	t.Logf("首个提交 %s", c1)

	// 用 git 自己的权威输出造基线（ls-tree -l 给出体积与 blob sha1），
	// 不经过被测实现。
	entries := perfIndexEntries(t, root, c1)
	writePerfIndex(t, root, c1, entries)

	git("add", "INDEX.md")
	git("commit", "--quiet", "-m", "索引（被覆盖规则排除，不影响覆盖谓词）")
	return root
}

// perfIndexEntries 用 `ls-tree -r -l -z` 的权威输出拼出条目区：
// 只收录后缀白名单内、体积 ≤256KB 的文件（与内置规则一致）。
func perfIndexEntries(t *testing.T, root, rev string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", root, "-c", "core.quotepath=false", "ls-tree", "-r", "-l", "-z", rev)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("ls-tree: %v\n%s", err, errb.String())
	}

	type item struct{ path, digest string }
	var items []item
	for _, line := range strings.Split(strings.TrimRight(out.String(), "\x00"), "\x00") {
		if line == "" {
			continue
		}
		meta, path, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("ls-tree 输出缺少 TAB: %q", line)
		}
		f := strings.Fields(meta)
		if len(f) != 4 || f[0] == "160000" {
			continue
		}
		// 体积上限与后缀白名单：这里独立按规格文本写一遍（默认 256KB、26+1 项后缀）。
		var size int64
		if _, err := fmt.Sscanf(f[3], "%d", &size); err != nil {
			t.Fatalf("解析体积失败: %q", f[3])
		}
		ext := strings.TrimPrefix(filepath.Ext(path), ".")
		if size > 256*1024 || !perfWhitelisted(ext) || strings.HasSuffix(path, ".min.js") {
			continue
		}
		items = append(items, item{path: path, digest: f[2][:12]})
	}
	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("## " + it.path + " " + it.digest + "\nF: " + filepath.Base(it.path) + " 的职责\n")
	}
	return b.String()
}

// perfCovFromSpec 从 ARCHITECTURE §2.2 的规范化规则行**独立**算出 cov
// （48 行：27 个 ext + max + 2 条压缩产物 + 18 条内置排除）。
//
// 它同时是一道跨包集成检查：只要这份独立算值与 coverage.Fingerprint() 不一致，
// 标记就会被判 OVERDUE，下面的性能测试当场失败——比"两边各自绿"强。
func perfCovFromSpec() string {
	lines := []string{
		"ext:c", "ext:cpp", "ext:css", "ext:ftl", "ext:go", "ext:h", "ext:html",
		"ext:java", "ext:js", "ext:json", "ext:jsp", "ext:jsx", "ext:kt", "ext:md",
		"ext:properties", "ext:py", "ext:rb", "ext:rs", "ext:scss", "ext:sql",
		"ext:swift", "ext:toml", "ext:ts", "ext:tsx", "ext:xml", "ext:yaml", "ext:yml",
		"max:262144",
		"rule:*.min.css", "rule:*.min.js",
		"rule:.claude/", "rule:.cursor/", "rule:.dart_tool/", "rule:.git/", "rule:.hg/",
		"rule:.qoder/", "rule:.svn/", "rule:<state-dir>/",
		"rule:DerivedData/",
		"root:.idx.toml", "root:INDEX.md", // 根锚定（M5 的 G3），不是任意深度的基名 glob
		"rule:bower_components/", "rule:build/", "rule:dist/", "rule:node_modules/",
		"rule:target/", "rule:third_party/", "rule:vendor/",
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n") + "\n"))
	return hex.EncodeToString(sum[:])[:12]
}

// perfWhitelisted 是 ARCHITECTURE §9.1 的后缀白名单（27 项，含 2026-10-13 补回的 go）。
func perfWhitelisted(ext string) bool {
	switch strings.ToLower(ext) {
	case "go", "py", "ts", "tsx", "js", "jsx", "java", "kt", "rs", "rb", "c", "h", "cpp",
		"swift", "md", "toml", "yaml", "yml", "json", "xml", "properties", "html", "css",
		"scss", "sql", "jsp", "ftl":
		return true
	}
	return false
}

// writePerfIndex 写 INDEX.md，标记的 src_id 指向第一个提交。
// cov 用内置默认规则的指纹——从**文档化的规范化行**算出，独立于实现。
func writePerfIndex(t *testing.T, root, srcID, entries string) {
	t.Helper()
	cov := perfCovFromSpec()
	m := fmt.Sprintf(`<!-- idx-state: {"v":4,"src_kind":"git","src_id":"%s","cov":"%s"} -->`, srcID, cov)
	doc := "# 代码索引\n\n" + m + "\n\n> 本文件是索引快照，不包含新鲜度信息。\n\n" + entries
	if err := os.WriteFile(filepath.Join(root, "INDEX.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func perfClone(t *testing.T, src string) string {
	t.Helper()
	dst, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dst = filepath.Join(dst, "clone")
	// 必须 file://：`--local` 硬链全部对象（含不可达对象），会掩盖"标记里存了
	// 不被任何 commit 引用的 oid"这类缺陷，而且 racy git 的形态也不一样。
	cmd := exec.Command("git", "clone", "--quiet", "file://"+src, dst)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git clone file://: %v\n%s", err, errb.String())
	}
	return dst
}
