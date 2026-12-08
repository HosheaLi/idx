package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/coverage"
	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/version"
)

// E2E 夹具（TESTING §5 切片 6 起要求）：
// 在临时 git 仓库里放一个带标记的 INDEX.md，跑 CLI，断言 stdout 与 exit code。
//
// 夹具纪律（TESTING §4.1，都是踩过的坑）：
//   - 临时目录必须 EvalSymlinks：macOS 的 /var/folders 与 /private/var 不一致，
//     git 报告的仓库根与传入路径不符会触发边界失配
//   - 仓库统一设 core.quotepath=true（与实现所需的相反）：设成 false 会把
//     「实现忘了处理路径转义」这件事遮住——删掉实现的防护，测试照样全绿
//   - 期望摘要一律取 git 自己的权威输出（ls-tree / hash-object），
//     绝不用被测实现反推期望值
type fixture struct {
	t    *testing.T
	root string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", root, err)
	}
	// 本机配置**默认指向一个空目录**：否则本包任何一条没显式配模型的测试都会去读
	// 用户真实的 `~/.config/idx/config.toml`——真配了模型就会真发网络请求（慢且不可控），
	// 而在"真配置存在"与"不存在"两种机器上表现不同。测试必须自洽（TESTING §4.2）。
	// 需要模型的用例用 `withModelConfig` 覆盖这个变量。
	t.Setenv("IDX_CONFIG_DIR", t.TempDir())
	t.Setenv("IDX_TEST_API_KEY", "")

	f := &fixture{t: t, root: root}
	f.git("init", "--quiet", "-b", "main")
	f.git("config", "user.email", "idx@example.com")
	f.git("config", "user.name", "idx test")
	f.git("config", "core.quotepath", "true")
	return f
}

// git 跑一条 git 命令，返回去掉首尾空白的 stdout。
func (f *fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", f.root}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		f.t.Fatalf("git %s 失败: %v\nstderr: %s", strings.Join(args, " "), err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

func (f *fixture) write(rel, content string) {
	f.t.Helper()
	abs := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(rel string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

// commit 把工作区全部内容提交，返回新的 HEAD sha。
func (f *fixture) commit(msg string) string {
	f.t.Helper()
	f.git("add", "-A")
	f.git("commit", "--quiet", "-m", msg)
	return f.git("rev-parse", "HEAD")
}

// blobDigest 取 HEAD 上某个文件的 blob sha1 前 12 位 —— 3 个独立事实源之一（git 自己）。
func (f *fixture) blobDigest(rel string) string {
	f.t.Helper()
	// ls-tree 的输出形如 "<mode> blob <sha>\t<path>"，按 TAB 切（路径含空格时按空白切会截断）。
	out := f.git("ls-tree", "HEAD", "--", rel)
	meta, _, ok := strings.Cut(out, "\t")
	if !ok {
		f.t.Fatalf("ls-tree 输出缺少 TAB: %q", out)
	}
	fields := strings.Fields(meta)
	if len(fields) != 3 {
		f.t.Fatalf("ls-tree 输出字段数不是 3: %q", out)
	}
	return fields[2][:12]
}

// worktreeDigest 取工作区文件内容按 git blob 语义算出的 sha1 前 12 位（hash-object）。
func (f *fixture) worktreeDigest(rel string) string {
	f.t.Helper()
	return f.git("hash-object", "--", filepath.FromSlash(rel))[:12]
}

// writeIndex 写一份带标记的 INDEX.md。entries 是条目区的原文（夹具自己拼，
// 不经过被测的序列化实现，避免用实现给实现造期望值）。
func (f *fixture) writeIndex(srcID, cov string, entries string) {
	f.t.Helper()
	m, err := indexfile.FormatMarker(indexfile.Marker{
		Version: indexfile.MarkerVersion,
		SrcKind: indexfile.KindGit,
		SrcID:   srcID,
		Cov:     cov,
	})
	if err != nil {
		f.t.Fatalf("FormatMarker: %v", err)
	}
	doc := "# 代码索引\n\n" + m + "\n\n> 本文件是索引快照，不包含新鲜度信息。\n\n" + entries
	if err := os.WriteFile(filepath.Join(f.root, indexFileName), []byte(doc), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// entry 拼一个条目块（含 12 位摘要）。
func entryBlock(path, digest string, fields ...string) string {
	b := "## " + path + " " + digest + "\n"
	for _, fl := range fields {
		b += fl + "\n"
	}
	return b
}

// run 在进程内跑 CLI，返回 exit code / stdout / stderr。
//
// `--repo` 必须插在子命令之后、位置参数之前：Go 的 flag 在**第一个非 flag 参数**
// 处停止解析，所以 `read a.go --repo P` 会把 `--repo` 当成一个路径（真实 CLI 用法
// 就是 `idx read --repo P <path>`，这一点与 flag 包的语义一致）。
func (f *fixture) run(args ...string) (int, string, string) {
	f.t.Helper()
	full := append([]string{args[0], "--repo", f.root}, args[1:]...)
	var out, errb bytes.Buffer
	code := Main(full, &out, &errb)
	return code, out.String(), errb.String()
}

func lines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func defaultCov() string { return coverage.DefaultRules().Fingerprint() }

// ── status：排除可见性（R10 验收）与 --why ──────────────────────

func TestStatusExcludedVisibility(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("logo.png", "\x89PNG\r\n\x1a\n")
	f.write("node_modules/x/y.js", "var y = 1\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, _ := f.run("status")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\n%s", code, out)
	}
	// 前三个桶仍是"可疑的排除"口径（§9.1.2 的示例），后两格是**结构性没进来**
	// （M5 的 G1/G2）：后缀非白名单与 submodule。它们必须出现在同一行里——
	// 真机验收的教训是"排除 1 个"会让 558 文件的工程看起来几乎全被索引了。
	if !strings.Contains(out, "EXCLUDED     排除 1 个      ├ 超过体积上限 0 个  ├ 压缩产物 0 个  ├ 路径排除 1 个  ├ 后缀非白名单 1 个  └ submodule 0 个") {
		t.Errorf("EXCLUDED 行口径不符:\n%s", out)
	}

	code, out, _ = f.run("status", "--excluded")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0", code)
	}
	if !strings.Contains(out, "EXCLUDED 明细：") {
		t.Errorf("--excluded 应出明细:\n%s", out)
	}
	if !strings.Contains(out, "路径排除  node_modules/x/y.js  ← node_modules/") {
		t.Errorf("--excluded 应报出命中的规则:\n%s", out)
	}
	if !strings.Contains(out, "后缀非白名单  1 个（不逐条列出）") {
		t.Errorf("--excluded 应单独计数后缀非白名单:\n%s", out)
	}
}

// TestStatusExcludedShowsWrongExtTop 钉住"后缀非白名单"的**分布**（2026-10-15 补）。
//
// 真机审查里的原话是"不知道这些边界，就会把'索引里没有'误当'项目里没有'"：
// 一个 iOS 工程只显示 `后缀非白名单 163 个（不逐条列出）`，读者无法判断这 163 个里
// 有没有自己的代码。分布是能回答这个问题的最小信息，而**文件名**不是（§9.1.2）。
func TestStatusExcludedShowsWrongExtTop(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	for _, p := range []string{"a.png", "b.png", "c.png", "Info.plist", "Ent.plist", "x.xcconfig", "y.entitlements"} {
		f.write(p, "x")
	}
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, _ := f.run("status", "--excluded")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\n%s", code, out)
	}
	// 手算：7 个后缀外文件 = 3 .png + 2 .plist + 1 .entitlements + 1 .xcconfig。
	// 条数降序、同数按后缀名升序 —— 排序键定死，输出才能逐行断言。
	want := "后缀非白名单  7 个（不逐条列出） | top 后缀：.png 3、.plist 2、.entitlements 1、.xcconfig 1"
	if !strings.Contains(out, want) {
		t.Errorf("--excluded 应报后缀分布:\n%s\nwant 含：%s", out, want)
	}
	// 反面断言：分布里**不许出现文件名**——它只报后缀标签（§9.1.2 拒绝的是噪声）。
	for _, bad := range []string{"a.png", "Info.plist", "x.xcconfig"} {
		if strings.Contains(out, bad) {
			t.Errorf("分布里出现了文件名 %q（§9.1.2：不列文件名）:\n%s", bad, out)
		}
	}
}

// 条目头摘要缺失/非法 → 判为已变 + DIGEST_MISSING 计数（§3.3 的静默漏报就在这里）。
func TestStatusWhyCountsDigestMissing(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	// 刻意写一个没有摘要的条目头：原型在这种输入上会静默跳过，报 stale=0。
	f.writeIndex(head, defaultCov(), "## a.go\nF: 入口\n")

	code, out, _ := f.run("status", "--why")
	if code != exitDrift {
		t.Fatalf("exit = %d，期望 1（摘要缺失必须判为已变）\n%s", code, out)
	}
	if !strings.Contains(out, "STALE        漂移 1 个       a.go") {
		t.Errorf("摘要缺失的条目应计入 STALE:\n%s", out)
	}
	if !strings.Contains(out, "DIGEST_MISSING 1 个  a.go") {
		t.Errorf("--why 应单独计数 DIGEST_MISSING:\n%s", out)
	}
}

// ── read：三条非 CLEAN 路径的读取视图 ───────────────────────────

// 覆盖集合内、索引里没有条目 → MISSING + 占位块（不是"漏印"）。
func TestReadMissingEntryGetsPlaceholder(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("new.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("read", "new.go")
	// M5 的 P8：MISSING 不是"已变"。§1.1 的裁决是「CLEAN = 覆盖谓词为真 ∧ 请求路径未变」，
	// 而"索引里没有这个文件的条目"说的是**索引的范围**，不是**索引脏了**——
	// 旧实现把任何非 CLEAN 明细都算成"已变"，于是这一行报 STALE 且 exit 1。
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（MISSING 不是漂移）\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.HasPrefix(out, "CLEAN 覆盖集合与 HEAD 一致（索引建于 ") {
		t.Errorf("MISSING 不该让整份索引被判 STALE（P8）：\n%s", out)
	}
	if !strings.Contains(out, "请求 1 个，已变 0 个") {
		t.Errorf("已变计数只数「已变」：\n%s", out)
	}
	if !strings.Contains(out, "  MISSING  new.go  在覆盖集合内、索引无条目") {
		t.Errorf("应报 MISSING 明细:\n%s", out)
	}
	if !strings.Contains(out, "## new.go\n（索引中没有这个文件的条目；它在覆盖集合内 —— 运行 idx sync 补上）") {
		t.Errorf("应给占位块:\n%s", out)
	}
}

// 索引里有条目、覆盖集合里没有（文件已删）→ ORPHAN，正文仍取自索引。
func TestReadOrphanEntry(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("old.go", "package old\n")
	head := f.commit("init")
	oldDigest := f.blobDigest("old.go")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口")+"\n"+
		entryBlock("old.go", oldDigest, "F: 已删"))

	f.git("rm", "--quiet", "old.go")
	f.commit("删 old.go")

	code, out, _ := f.run("read", "old.go")
	// M5 的 P8 + §9.2：ORPHAN **是正常状态**（"一个健康的索引也会偶发 EXCLUDED 与 ORPHAN
	// ——比如一个文件刚被删"）。覆盖谓词在覆盖集合内求值：old.go 已不在集合里，
	// 剩下的 a.go 一个字节没变 → 谓词为真 → 头行 CLEAN、exit 0，明细照报 ORPHAN。
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（§9.2：ORPHAN 不是错误）\n%s", code, out)
	}
	if !strings.HasPrefix(out, "CLEAN 覆盖集合与 HEAD 一致（索引建于 ") || !strings.Contains(out, "请求 1 个，已变 0 个") {
		t.Errorf("ORPHAN 不该让整份索引被判 STALE（P8）：\n%s", out)
	}
	if !strings.Contains(out, "  ORPHAN  old.go  索引有、覆盖集合无（文件已删或已移出集合）") {
		t.Errorf("应报 ORPHAN 明细:\n%s", out)
	}
	if !strings.Contains(out, entryBlock("old.go", oldDigest, "F: 已删")) {
		t.Errorf("ORPHAN 的正文仍应是索引里的原样字节:\n%s", out)
	}
}

// 被排除的文件被请求 → EXCLUDED 明细并说明命中的原因（R10：排除必须可见）。
func TestReadExcludedPathExplainsWhy(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("node_modules/x/y.js", "var y = 1\n")
	f.write("big.go", strings.Repeat("x", 300*1024))
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("read", "node_modules/x/y.js", "big.go")
	// M5 的 P8：请求的路径**不在覆盖集合里**，与"索引脏了"是两件事。
	// 真机安装时暴露：读一个被排除的 Info.plist 会得到（当时的措辞）
	// `STALE 覆盖 HEAD（…） | 请求 1 个，已变 1 个（未提交）`——索引明明是干净的。
	// 对 agent 来说这是纯噪音：MCP 的 idx_read 首行说"脏了"，它会开始怀疑后面每一条。
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（被排除的路径不是漂移）\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.HasPrefix(out, "CLEAN 覆盖集合与 HEAD 一致（索引建于 ") || !strings.Contains(out, "请求 2 个，已变 0 个") {
		t.Errorf("被排除的请求不该把索引判成 STALE（P8）：\n%s", out)
	}
	if !strings.Contains(out, "  EXCLUDED  node_modules/x/y.js  路径排除（命中 node_modules/）") {
		t.Errorf("应报路径排除并给出规则:\n%s", out)
	}
	if !strings.Contains(out, "  EXCLUDED  big.go  后缀在白名单内但 307200 B > 262144 B") {
		t.Errorf("超体积的排除必须单列（被静默排除的代码文件最危险）:\n%s", out)
	}
}

// TestReadExcludedExtNamesTheSuffix 钉住"后缀外"这一类的明细要报出**它自己的后缀**
// （2026-10-15 补）：只说"不在白名单内"时，读者得自己去查白名单才知道 `.xcconfig`
// 这种配置在不在里面——而"索引里没有 ≠ 项目里没有"正是这一行要挡住的误读。
func TestReadExcludedExtNamesTheSuffix(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("Config.xcconfig", "SETTING = 1\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("read", "Config.xcconfig")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（被排除的路径不是漂移）\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.Contains(out, "  EXCLUDED  Config.xcconfig  后缀 .xcconfig 不在白名单内（分布见 idx status --excluded）") {
		t.Errorf("明细应报出具体后缀与下钻入口:\n%s", out)
	}
}

// `--json` 的 schema 已于 M2.5 定义（ARCHITECTURE §10.5 G1 → M2 冻结文档 §8）。
//
// 这条**只钉两件文本模式与 JSON 模式的契约关系**，schema 的逐字段细节归
// `json_test.go`（那个文件是 JSON 实现者的写域）：
//
//	① exit code 两种模式逐条一致（PRD §8：机器可读不能改变语义）
//	② JSON 模式下 stdout **只有** JSON（J6：任何多余字节都会让 `| jq` 失败）
func TestStatusJSONExitCodeParity(t *testing.T) {
	f := newFixture(t)

	// 未建立索引：文本模式 exit 3（PRD §8）。
	codeText, _, _ := f.run("status")
	if codeText != exitNoIndex {
		t.Fatalf("文本模式 exit = %d，期望 %d", codeText, exitNoIndex)
	}
	codeJSON, out, _ := f.run("status", "--json")
	if codeJSON != codeText {
		t.Errorf("JSON 模式 exit = %d，文本模式 %d——两种模式必须逐条一致", codeJSON, codeText)
	}
	var env struct {
		Success bool `json:"success"`
		Data    any  `json:"data"`
		Error   any  `json:"error"`
		Meta    struct {
			Version int `json:"version"`
		} `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout 必须是合法 JSON（J6：一个字节多余文本都不行）: %v\n%s", err, out)
	}
	if env.Success {
		t.Error("未建立索引时 success 应当为 false（J5：失败路径也要出 JSON）")
	}
	if env.Error == nil {
		t.Error("失败时 error 必须有值")
	}
	if env.Meta.Version != 1 {
		t.Errorf("meta.version = %d，期望 1", env.Meta.Version)
	}
}

// L2（--worktree）的缓存只能影响速度，不能影响结论（§3.2.1）。
//
// 这一条在集成层再钉一遍，因为它是"缓存"与"正确性"之间唯一的那道墙：
// 冷路径（首次，缓存未命中）与热路径（再次，缓存命中）必须给出**完全相同**的输出，
// 把缓存摘要改坏之后也必须给出同一个结论——只是慢一点。
func TestStatusWorktreeCacheNeverChangesConclusion(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	// 只改工作区、不提交：这正是 L2 存在的理由（L1 看不见）。
	f.write("a.go", "package main\n\nfunc main() {}\n")

	code1, cold, errb1 := f.run("status", "--worktree")
	if code1 != exitDrift {
		t.Fatalf("冷路径 exit = %d，期望 1\n%s\n%s", code1, cold, errb1)
	}
	code2, hot, _ := f.run("status", "--worktree")
	if code2 != code1 || hot != cold {
		t.Fatalf("热路径的结论/输出必须与冷路径逐字节相同\n冷:\n%s\n热:\n%s", cold, hot)
	}

	// 缓存落盘了吗？没有落盘就说明上面那次"热路径"其实还是冷的。
	cachePath := filepath.Join(f.git("rev-parse", "--absolute-git-dir"), "idx", "stat.tsv")
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("--worktree 应把 stat 缓存写到 %s: %v", cachePath, err)
	}
	if !strings.Contains(string(raw), "a.go") {
		t.Fatalf("缓存里应有 a.go:\n%s", raw)
	}

	// 把缓存里的摘要全部改成 0：缓存被写坏只能导致重新哈希，结论必须不变。
	var corrupted strings.Builder
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) >= 1 && fields[0] != "" {
			fields[0] = strings.Repeat("0", len(fields[0]))
		}
		corrupted.WriteString(strings.Join(fields, "\t") + "\n")
	}
	if err := os.WriteFile(cachePath, []byte(corrupted.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	code3, corruptedOut, _ := f.run("status", "--worktree")
	if code3 != exitDrift {
		t.Fatalf("缓存被写坏后 exit = %d，期望仍是 1（结论以 INDEX.md 基线为准）", code3)
	}
	if corruptedOut != cold {
		t.Fatalf("缓存被写坏后结论变了——它只该变慢，不该改变任何判定\n冷:\n%s\n坏缓存:\n%s", cold, corruptedOut)
	}
}

// R8：src_id 变成孤儿（amend + gc）时 verify 必须**放行**（exit 2 不是 exit 1），
// 否则用户 amend 一次就再也提交不了。这与 §3.4 的死锁是同一类错误：
// 一个没有 in-band 出路的环境问题，不能拦住提交。
func TestVerifyPassesWarningWhenUnverifiable(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	old := f.commit("init")
	f.writeIndex(old, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	f.git("commit", "--quiet", "--amend", "-m", "改个提交信息")
	f.git("reflog", "expire", "--expire=now", "--all")
	f.git("gc", "--prune=now", "--quiet")

	code, out, errb := f.run("verify")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2（放行，不是 1）\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.Contains(errb, "UNVERIFIABLE") {
		t.Errorf("应把 UNVERIFIABLE 打在 stderr（钩子只警告）:\n%s", errb)
	}
}

func TestStatusClean(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("status")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, out, errb)
	}
	if errb != "" {
		t.Fatalf("stderr 应为空，实际:\n%s", errb)
	}
	ls := lines(out)
	if len(ls) != 8 {
		t.Fatalf("status 恒为 8 行（裁决行 + 七行），实际 %d 行:\n%s", len(ls), out)
	}
	want := []string{
		// 第 1 行是**裁决**（2026-10-15 补，M2 冻结 §8 修订 R-1）：词汇与
		// `idx read` 的头行一致。在它出现之前这条断言只能写 "STALE …"——
		// 而行标签恰好也叫 STALE，于是"干净索引首行是 CLEAN"从未被验证过。
		"CLEAN 覆盖集合与 HEAD 一致（索引建于 " + head + "） | 覆盖集合 1 个文件",
		"STALE        漂移 0 个       -",
		"MISSING      缺条目 0 个     -",
		"ORPHAN       幽灵条目 0 个   -",
		"UNVERIFIABLE 无法判定        -",
		// GATE / FAILED 是两族（M5 的 P6，冻结修订 R-2）：前者只丢一条约束，
		// 后者让整个文件从索引里消失并阻塞写标记。混在一行时报出来的数字
		// 会被后者污染（真机验收：2 文件的小仓库显示"GATE 丢弃 6 条"）。
		"GATE         丢弃 0 条       -",
		"FAILED       整文件失败 0 条  -",
		"EXCLUDED     排除 0 个      -",
	}
	for i, w := range want {
		if ls[i] != w {
			t.Errorf("第 %d 行:\n  实际 %q\n  期望 %q", i+1, ls[i], w)
		}
	}
}

// TestVerdictLineNamesTheBuildPoint 是冻结修订 R-8 的判据（2026-10-15 真机审查）。
//
// 病灶：`<src_id>` 是**索引的建点**，而写入 `INDEX.md` 的那次提交本身就会让 HEAD
// 前进一格。旧措辞 `CLEAN 覆盖 HEAD（75104703…）` 于是与 `git rev-parse HEAD`
// （509ae47f）对不上——一行**字面撒谎**的总结，读者得自己写一段解释。
//
// 两条断言：① 建点不再被叫作 HEAD；② 现场标识与建点不同时**两个哈希都要出现**
// （只删谎话、不补信息是半个修复）。
func TestVerdictLineNamesTheBuildPoint(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	// 索引自身入库：HEAD 前进一格，而覆盖集合里的文件一个都没变 → 干净索引。
	// 这正是真机上那一步（`chore(index): 接入 idx 代码索引`），也是旧措辞翻车的地方。
	f.write("logo.png", "\x89PNG\r\n\x1a\n")
	next := f.commit("chore(index): 接入索引")

	code, out, _ := f.run("status")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（索引自身的提交不是漂移）\n%s", code, out)
	}
	first := lines(out)[0]
	if strings.Contains(first, "覆盖 HEAD（") {
		t.Errorf("裁决行不许把索引建点叫作 HEAD（R-8）：%q", first)
	}
	want := "CLEAN 覆盖集合与 HEAD 一致（索引建于 " + head + "，当前 HEAD " + next + "） | 覆盖集合 1 个文件"
	if first != want {
		t.Errorf("裁决行:\n  实际 %q\n  期望 %q", first, want)
	}

	// read 的头行是同一个模板（agent 读索引的入口，MCP 的 idx_read 就用它），一起对。
	_, rout, _ := f.run("read", "a.go")
	if !strings.HasPrefix(rout, "CLEAN 覆盖集合与 HEAD 一致（索引建于 "+head+"，当前 HEAD "+next+"）") {
		t.Errorf("read 头行与 status 不同源（R-8）:\n%s", rout)
	}
}

// 钉住"首行是裁决、不是行标签"这条区分——它就是 N1 缺陷本身。
//
// 判据必须**同时**看两行：干净索引的第 1 行是 CLEAN，而第 2 行（STALE 行标签）
// 依旧以 STALE 开头。只断言"首行是 CLEAN"会让"把六行删掉"也通过；
// 只断言"存在 STALE 行"正是修复前那条恒真的断言。
func TestStatus首行是裁决不是行标签(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, _ := f.run("status")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\n%s", code, out)
	}
	ls := lines(out)
	if !strings.HasPrefix(ls[0], "CLEAN ") {
		t.Errorf("干净索引的第 1 行必须是 CLEAN 裁决，得到 %q\n全文:\n%s", ls[0], out)
	}
	if !strings.HasPrefix(ls[1], "STALE") {
		t.Errorf("第 2 行必须仍是 STALE 行标签（六行报告不许被裁决行顶掉），得到 %q\n全文:\n%s", ls[1], out)
	}

	// 反面：落后一次提交时，第 1 行必须变成 STALE 裁决，且**明说未覆盖**。
	f.write("a.go", "package main\n\nfunc main() {}\n")
	f.commit("改 a.go")
	code, out, _ = f.run("status")
	if code != exitDrift {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitDrift, out)
	}
	ls = lines(out)
	wantPrefix := "STALE 未覆盖 HEAD（" + head + " → "
	if !strings.HasPrefix(ls[0], wantPrefix) {
		t.Errorf("落后一次提交时第 1 行必须明说未覆盖（%q…），得到 %q", wantPrefix, ls[0])
	}
}

// L2（--worktree）的裁决行**不许声称"未覆盖 HEAD"**：它只跑工作区谓词，
// 提交级比对是它刻意省掉的那两条子进程。谎报比少说更坏（PRD §8）。
func TestStatusWorktree裁决不声称未覆盖(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	// 只改工作区、**不提交**：L1 看不见（覆盖谓词仍为真），L2 看得见。
	f.write("a.go", "package main\n\nfunc main() {}\n")

	code, out, _ := f.run("status")
	if code != exitOK || !strings.HasPrefix(lines(out)[0], "CLEAN ") {
		t.Fatalf("L1 只跑覆盖谓词：未提交的改动不该让它报 STALE，得到 exit=%d\n%s", code, out)
	}

	code, out, _ = f.run("status", "--worktree")
	if code != exitDrift {
		t.Fatalf("L2 应当看见未提交的改动，得到 exit=%d\n%s", code, out)
	}
	first := lines(out)[0]
	if !strings.HasPrefix(first, "STALE 工作区 ") {
		t.Errorf("L2 裁决行必须只说工作区，得到 %q", first)
	}
	if strings.Contains(first, "未覆盖") {
		t.Errorf("L2 没做提交级比对，不得声称未覆盖 HEAD：%q", first)
	}
}

func TestStatusStaleAfterCommit(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	// 提交一次改动：src_id 落后 HEAD，且内容摘要与基线不符。
	f.write("a.go", "package main\n\nfunc main() {}\n")
	f.commit("改 a.go")

	code, out, _ := f.run("status")
	if code != exitDrift {
		t.Fatalf("exit = %d，期望 %d（有漂移）\nstdout:\n%s", code, exitDrift, out)
	}
	if !strings.Contains(out, "STALE        漂移 1 个       a.go") {
		t.Errorf("STALE 行未精确报出 a.go:\n%s", out)
	}
}

// 覆盖集合外的改动不引起 STALE（R10 验收）。
func TestStatusIgnoresChangesOutsideCoverage(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("logo.png", "\x89PNG\r\n\x1a\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	f.write("logo.png", "\x89PNG\r\n\x1a\nchanged")
	f.commit("改 png")

	code, out, _ := f.run("status")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（PNG 不在覆盖集合内）\nstdout:\n%s", code, out)
	}
	if !strings.Contains(out, "STALE        漂移 0 个") {
		t.Errorf("不应报 STALE:\n%s", out)
	}
}

func TestStatusNotIndexed(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.commit("init")

	code, out, errb := f.run("status")
	if code != exitNoIndex {
		t.Fatalf("exit = %d，期望 %d（PRD §8：status 未建立索引 = 3）", code, exitNoIndex)
	}
	if out != "" {
		t.Errorf("stdout 应为空，实际 %q", out)
	}
	if !strings.Contains(errb, "未建立索引") {
		t.Errorf("stderr 首行应为「未建立索引」，实际 %q", errb)
	}
}

func TestStatusOverdueOnCovMismatch(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	// 形状合法但与当前规则不符的 cov：模拟"用户改了 .idx.toml 的排除规则"。
	f.writeIndex(head, "000000000000", entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("status")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 %d\nstdout:%s\nstderr:%s", code, exitUnknown, out, errb)
	}
	if !strings.HasPrefix(out, "OVERDUE 覆盖规则已变更（") {
		t.Errorf("stdout 首行应为 OVERDUE 头行模板，实际 %q", out)
	}
	if !strings.Contains(out, "运行 idx build 重建索引") {
		t.Errorf("OVERDUE 头行缺少重建提示: %q", out)
	}
}

// ── read ──────────────────────────────────────────────────────────

func TestReadCleanIsByteIdenticalToIndex(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("b.go", "package b\n")
	head := f.commit("init")
	entries := entryBlock("a.go", f.blobDigest("a.go"), "F: 入口") + "\n" +
		entryBlock("b.go", f.blobDigest("b.go"), "F: 另一个")
	f.writeIndex(head, defaultCov(), entries)

	code, out, errb := f.run("read", "a.go", "b.go")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\nstdout:\n%s\nstderr:\n%s", code, out, errb)
	}
	ls := lines(out)
	wantHead := fmt.Sprintf("CLEAN 覆盖集合与 HEAD 一致（索引建于 %s） | 覆盖集合 2 个文件 | 请求 2 个，已变 0 个", head)
	if ls[0] != wantHead {
		t.Errorf("头行:\n  实际 %q\n  期望 %q", ls[0], wantHead)
	}
	if ls[1] != "---" {
		t.Errorf("第 2 行应为分隔线，实际 %q", ls[1])
	}
	// 条目块必须是 INDEX.md 里的原样字节，不重排、不重新序列化。
	// （body 由 stdout 的行拼回，末尾没有换行，所以对照物也去掉尾部换行。）
	body := strings.Join(ls[2:], "\n")
	if !strings.Contains(body, strings.TrimRight(entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"), "\n")) {
		t.Errorf("a.go 条目块与 INDEX.md 不一致:\n%s", body)
	}
	if !strings.Contains(body, strings.TrimRight(entryBlock("b.go", f.blobDigest("b.go"), "F: 另一个"), "\n")) {
		t.Errorf("b.go 条目块与 INDEX.md 不一致:\n%s", body)
	}
	// 多路径按命令行顺序，不是索引里的顺序。
	if strings.Index(body, "## a.go") > strings.Index(body, "## b.go") {
		t.Errorf("条目块顺序应等于命令行顺序:\n%s", body)
	}
}

func TestReadReportsUncommittedChange(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("b.go", "package b\n")
	head := f.commit("init")
	aDigest := f.blobDigest("a.go")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", aDigest, "F: 入口")+"\n"+entryBlock("b.go", f.blobDigest("b.go"), "F: 另一个"))

	// 只改工作区、不提交：覆盖谓词仍为真，只有 L1′ 看得见。
	f.write("b.go", "package b\n\nfunc B() {}\n")
	wd := f.worktreeDigest("b.go")

	code, out, errb := f.run("read", "a.go", "b.go")
	if code != exitDrift {
		t.Fatalf("exit = %d，期望 1\nstdout:\n%s\nstderr:\n%s", code, out, errb)
	}
	ls := lines(out)
	wantHead := fmt.Sprintf("STALE 覆盖集合与 HEAD 一致（索引建于 %s） | 覆盖集合 2 个文件 | 请求 2 个，已变 1 个（未提交）", head)
	if ls[0] != wantHead {
		t.Errorf("头行:\n  实际 %q\n  期望 %q", ls[0], wantHead)
	}
	wantDetail := fmt.Sprintf("  已变  b.go  工作区 %s ≠ 基线 %s", wd, f.blobDigest("b.go"))
	if ls[1] != wantDetail {
		t.Errorf("明细行:\n  实际 %q\n  期望 %q", ls[1], wantDetail)
	}
}

// 请求的路径一个都不存在 → 一个字节都不输出（§1.1：输出要么完整、要么没有）。
func TestReadPreflightRejectsUnknownPathBeforeAnyOutput(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("read", "a.go", "nope/missing.go")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2", code)
	}
	if out != "" {
		t.Errorf("任一路径不合法时必须一个字节都不输出，实际 stdout:\n%s", out)
	}
	if !strings.Contains(errb, "路径不存在于项目中: nope/missing.go") {
		t.Errorf("stderr 未指出不存在的路径: %q", errb)
	}
}

func TestReadWithoutPathsIsUsageError(t *testing.T) {
	f := newFixture(t)
	code, out, _ := f.run("read")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2", code)
	}
	if out != "" {
		t.Errorf("stdout 应为空，实际 %q", out)
	}
}

// src_id 被 amend 改写 + gc 之后不可重算（PRD §8：UNVERIFIABLE，exit 2，不谎报 CLEAN）。
func TestReadUnverifiableAfterAmendAndGC(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	old := f.commit("init")
	f.writeIndex(old, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	// amend 是日常操作（不是浅克隆那种少数情况）：旧提交不再被任何 ref 引用。
	f.git("commit", "--quiet", "--amend", "-m", "改个提交信息")
	f.git("reflog", "expire", "--expire=now", "--all")
	f.git("gc", "--prune=now", "--quiet")

	code, out, errb := f.run("read", "a.go")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.HasPrefix(out, "UNVERIFIABLE src_id "+old+" 无法在本副本上重算") {
		t.Errorf("stdout 首行应为 UNVERIFIABLE 头行，实际 %q", out)
	}
}

// ── verify ────────────────────────────────────────────────────────

func TestVerifyClean(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("verify")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if out != "" || errb != "" {
		t.Errorf("干净时应静默，实际 stdout=%q stderr=%q", out, errb)
	}
}

func TestVerifyBlocksWhenIndexBehindHead(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	f.write("a.go", "package main\n\nfunc main() {}\n")
	f.commit("改 a.go")

	code, out, errb := f.run("verify")
	if code != exitDrift {
		t.Fatalf("exit = %d，期望 1（只有 exit 1 阻断提交）\nstdout:%s\nstderr:%s", code, out, errb)
	}
	if !strings.HasPrefix(out, "索引未覆盖到 HEAD（") {
		t.Errorf("stdout 应报未覆盖 HEAD，实际 %q", out)
	}
	if !strings.Contains(errb, "idx sync") {
		t.Errorf("stderr 应给修复命令，实际 %q", errb)
	}
}

// R8：INDEX.md 不存在时不阻断提交（否则没配 key / 离线的新用户永远无法提交）。
func TestVerifyPassesWhenNotIndexed(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.commit("init")

	code, out, _ := f.run("verify")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0", code)
	}
	if !strings.Contains(out, "未建立索引") {
		t.Errorf("应打印引导命令，实际 %q", out)
	}
}

// 切片 9 的死锁回归 —— 本轮最重要的一条端到端防线。
//
// 正面：改了文件并 git add 之后，覆盖谓词（提交↔提交）仍为真 → verify exit 0。
// 反面：同一时刻**工作区谓词非空** —— 若把它接到 verify 上，verify 就永远 exit 1，
// 用户唯一出路是 --no-verify。死锁的形态是"任何序列都出不去"，普通单元测试发现不了，
// 必须端到端断言"改代码 → 提交"这条最普通的路径能走通。
func TestVerifyNoDeadlockAfterStagingChanges(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	// 最普通的路径：改代码 → git add（pre-commit 触发时的真实状态）。
	f.write("a.go", "package main\n\nfunc main() {}\n")
	f.git("add", "a.go")

	code, out, errb := f.run("verify")
	if code != exitOK {
		t.Fatalf("死锁回归：改文件+add 后 verify 必须 exit 0，实际 %d\nstdout:%s\nstderr:%s", code, out, errb)
	}

	// 反面断言：此刻工作区谓词**确实非空**（证明上面不是因为"什么都没变"才放行的）。
	code, out, _ = f.run("status", "--worktree")
	if code != exitDrift {
		t.Fatalf("反面断言失败：此刻 status --worktree 应报漂移（工作区谓词非空），实际 exit=%d\n%s", code, out)
	}
	if !strings.Contains(out, "STALE        漂移 1 个       a.go") {
		t.Errorf("反面断言失败：--worktree 应精确报出 a.go，实际:\n%s", out)
	}
}

// worktree 谓词能发现未跟踪的新文件 → MISSING，而不是 STALE（§3.5：未跟踪文件
// 不属于任何提交，sync 永远覆盖不到，算作漂移就是永久 STALE）。
func TestStatusWorktreeReportsUntrackedAsMissing(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	f.write("new.go", "package main\n")

	code, out, _ := f.run("status", "--worktree")
	// MISSING 不是错误、也不是漂移 → exit 0（D2）。
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（MISSING 是正常状态，不是漂移）\n%s", code, out)
	}
	if !strings.Contains(out, "MISSING      缺条目 1 个     new.go") {
		t.Errorf("未跟踪的新文件应报 MISSING:\n%s", out)
	}
	if strings.Contains(out, "STALE        漂移 1") {
		t.Errorf("未跟踪的新文件不应报 STALE:\n%s", out)
	}
}

// TestVersionFlag 钉住 `idx --version`：它打印 internal/version 的唯一常量。
//
// 这条同时是"版本号只有一处"的判据：MCP 的 serverInfo 读的是同一个常量
// （见 internal/mcpserver 的黄金值），两处漂了就至少有一处红。
// `-v` 是同一个入口的短名，写两条是因为"短名漏接"是这类分支最常见的坏法。
func TestVersionFlag(t *testing.T) {
	f := newFixture(t)
	want := "idx " + version.Version + "\n"
	for _, arg := range []string{"--version", "-v"} {
		code, out, errb := f.run(arg)
		if code != exitOK {
			t.Fatalf("%s：exit = %d，期望 %d", arg, code, exitOK)
		}
		if out != want {
			t.Errorf("%s：stdout = %q，期望 %q", arg, out, want)
		}
		if errb != "" {
			t.Errorf("%s：stderr 应为空，实际 %q", arg, errb)
		}
	}
}
