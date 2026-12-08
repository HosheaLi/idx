package svnsrc_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/source/sourcetest"
	"github.com/HosheaLi/idx/internal/source/svnsrc"
)

// 独立的摘要字面量：用 `shasum -a 256` 对同样的字节算出来，**不是**用被测实现算的
// （TESTING §1：期望值必须来自独立事实源）。三个语料的 sha256 分别是：
//
//	package main\n\nfunc main() { println("hi") }\n   → b74e3f05…
//	main.go（符号链接的目标字符串）                  → 2873f79a…
//	package src\n\n// 路径里有引号。\n               → 67da39cf…
const (
	wantDigestMain  = "b74e3f054d9eab06b700b4649a6af57cacf184cb1acac0809e64fec380c9f33e"
	wantDigestLink  = "2873f79a86c0d8b3335cd7731b0ecf7dd4301eb19a82ef7a1cba7589b5252261"
	wantDigestQuote = "67da39cfd8b2fd4873b79663904e8d1e059879217e6a656ebab7496d597d1212"
)

// openFixture 建一个带契约语料的 svn 工作副本并打开它。
func openFixture(t *testing.T) (*svnsrc.Repo, string) {
	t.Helper()
	svnAvailable(t)
	root := newWorkingCopy(t, nil)
	src, err := svnsrc.Open(context.Background(), root)
	if err != nil {
		t.Fatalf("Open(%s) 失败: %v", root, err)
	}
	return src, src.Root()
}

func metaOf(t *testing.T, metas []source.FileMeta, path string) source.FileMeta {
	t.Helper()
	for _, m := range metas {
		if m.Path == path {
			return m
		}
	}
	t.Fatalf("Files 里没有 %s：%v", path, pathsOf(metas))
	return source.FileMeta{}
}

func pathsOf(metas []source.FileMeta) []string {
	paths := make([]string, 0, len(metas))
	for _, m := range metas {
		paths = append(paths, m.Path)
	}
	return paths
}

func files(t *testing.T, src *svnsrc.Repo, rev string) []source.FileMeta {
	t.Helper()
	metas, err := src.Files(context.Background(), rev)
	if err != nil {
		t.Fatalf("Files(%q) 失败: %v", rev, err)
	}
	return metas
}

func identify(t *testing.T, src *svnsrc.Repo) string {
	t.Helper()
	id, err := src.Identify(context.Background())
	if err != nil {
		t.Fatalf("Identify 失败: %v", err)
	}
	return id
}

// indexed 造一份"从 INDEX.md 读出来的断言"（ID=当前 Identify，基线=当前 Files 摘要）。
func indexed(t *testing.T, src *svnsrc.Repo) source.Indexed {
	t.Helper()
	idx := source.Indexed{Kind: src.Kind(), ID: identify(t, src), Baselines: map[string]string{}}
	for _, m := range files(t, src, source.Current) {
		idx.Baselines[m.Path] = m.Digest
	}
	return idx
}

// TestKindAndStateDir 钉住 Kind 与状态目录（§2.1：svn 1.7+ 工作副本根只有一个 .svn）。
func TestKindAndStateDir(t *testing.T) {
	src, root := openFixture(t)

	if got := src.Kind(); got != source.KindSVN {
		t.Errorf("Kind() = %q, want %q", got, source.KindSVN)
	}
	if got, want := src.StateDir(), filepath.Join(root, ".svn", "idx"); got != want {
		t.Errorf("StateDir() = %q, want %q", got, want)
	}
	// 只读命令算一个路径不该在用户项目里留东西（与 gitrepo/dirsrc 同一条纪律）。
	if _, err := os.Lstat(src.StateDir()); !os.IsNotExist(err) {
		t.Errorf("StateDir() 不该创建目录：%v", err)
	}
	if !strings.HasPrefix(src.Root(), "/") {
		t.Errorf("Root() = %q，应当是物理绝对路径", src.Root())
	}
}

// TestOpen_NotAWorkingCopy 钉住"不是 svn 工作副本"必须报错。
//
// 依据：实测 `svnversion` 在普通目录上**exit 0** 且输出本地化文本
// （`目录 未版本控制`）——只看退出码会把普通目录当成工作副本。
func TestOpen_NotAWorkingCopy(t *testing.T) {
	svnAvailable(t)
	plain := t.TempDir()
	if err := os.WriteFile(filepath.Join(plain, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svnsrc.Open(context.Background(), plain); err == nil {
		t.Fatal("Open(普通目录) = nil error, want error")
	}
	if _, err := svnsrc.Open(context.Background(), ""); err == nil {
		t.Fatal("Open(\"\") = nil error, want error")
	}
}

// TestOpen_NonASCIIPath 钉住一条**承重的实现细节**：svn 子进程必须带 UTF-8 locale。
//
// 依据（实测 svn 1.14.5）：在 C/POSIX locale 下（CI、cron、ssh 非交互会话的默认），
//
//	svn info --show-item wc-root "/tmp/测试目录/wc"   →   exit 1：「不是工作副本」
//
// ——svn 用 locale 决定 argv 的字节编码，C locale 下非 ASCII 路径直接被它拒掉。
// git 不需要这层（它按字节处理路径）；svn 需要。含中文路径的项目很常见，
// 这条一旦丢掉，"全中文路径的工程在 CI 上永远打不开"。
func TestOpen_NonASCIIPath(t *testing.T) {
	svnAvailable(t)
	if os.Getenv("LC_ALL") != "" || os.Getenv("LANG") != "" {
		t.Skipf("本进程已有 locale 设置（LC_ALL=%q LANG=%q）：这条测的是「没有 locale 时」的行为",
			os.Getenv("LC_ALL"), os.Getenv("LANG"))
	}
	root := newWorkingCopyIn(t, filepath.Join(t.TempDir(), "中文 目录"), nil)

	src, err := svnsrc.Open(context.Background(), root)
	if err != nil {
		t.Fatalf("含非 ASCII 路径的工作副本打不开（子进程没带 UTF-8 locale？）: %v", err)
	}
	if id := identify(t, src); id == "" {
		t.Fatal("Identify 返回空值")
	}
	if got := pathsOf(files(t, src, source.Current)); !slices.Contains(got, sourcetest.FileCJK) {
		t.Errorf("中文文件名必须在 Files 里：%v", got)
	}
}

// TestOpen_NormalizesToWorkingCopyRoot 钉住 Root() 是 **wc-root**（可从子目录打开）。
func TestOpen_NormalizesToWorkingCopyRoot(t *testing.T) {
	src, root := openFixture(t)

	fromSub, err := svnsrc.Open(context.Background(), filepath.Join(root, "pkg"))
	if err != nil {
		t.Fatalf("从子目录 Open 失败: %v", err)
	}
	if fromSub.Root() != root {
		t.Errorf("从子目录 Open 的 Root() = %q, want 工作副本根 %q（路径必须相对根，否则同一仓库有两种结论）",
			fromSub.Root(), root)
	}
	// 物理路径：EvalSymlinks 后应与自己相等（macOS 的 /var 与 /private/var 是同一处）。
	if resolved, err := filepath.EvalSymlinks(src.Root()); err != nil || resolved != src.Root() {
		t.Errorf("Root() = %q 不是解析过符号链接的物理路径（resolved=%q, err=%v）", src.Root(), resolved, err)
	}
}

// TestIdentify_AdvancesOnCommitAndIgnoresWorktree 是 I7′ 在 svn 上的核心断言。
//
// 依据：§3.1「身份必须是源的函数，且任何副本上都能重算」+ §3.4（覆盖谓词不看工作区）。
func TestIdentify_AdvancesOnCommitAndIgnoresWorktree(t *testing.T) {
	src, root := openFixture(t)
	first := identify(t, src)
	if first == "" {
		t.Fatal("Identify 返回空值")
	}

	// 本地改动**不能**改变身份：改了没提交时覆盖谓词必须仍为真（否则门禁死锁 §3.4）。
	edit(t, root, sourcetest.FileMain, "package main\n\n// 未提交。\n")
	if got := identify(t, src); got != first {
		t.Errorf("本地改动改变了 src_id：%q != %q（就把工作区接进了覆盖谓词）", got, first)
	}

	// 提交必须改变身份。
	commit(t, root, "改 main.go")
	after := identify(t, src)
	if after == first {
		t.Errorf("提交后 src_id 未变（仍是 %q）：覆盖谓词会恒真，门禁形同虚设", first)
	}

	// 稳定：同一状态连算多次相同。
	for i := 0; i < 5; i++ {
		if got := identify(t, src); got != after {
			t.Fatalf("第 %d 次 Identify 不稳定：%q != %q", i, got, after)
		}
	}
}

// TestIdentify_IsNotRootNodeRevision 钉住**规格缺陷的现场**，防止有人"照着文档改回去"。
//
// 依据：`svn info --show-item revision <工作副本根>`（ARCHITECTURE §3.0 表里写的命令）
// 给出的是**根目录节点自身的修订**：仓库根目录在 r0 建成后，提交子文件不会改它的
// 节点修订 —— 实测提交两次后它仍恒为 "0"。用它当 src_id，`CoveredBy` 会恒真，
// 契约 "最后一次提交前移后必须为 false" 会当场失败。
func TestIdentify_IsNotRootNodeRevision(t *testing.T) {
	src, root := openFixture(t)

	before := identify(t, src)
	commitNewFile(t, root, "later.go")

	// svn 自己的权威输出：根节点修订不前进。
	nodeRev := strings.TrimSpace(runSVN(t, root, "info", "--show-item", "revision", root))
	if nodeRev != "0" {
		t.Fatalf("夹具前提变了：根节点修订 = %q，实测本应为 0（svn 1.14.5）", nodeRev)
	}
	if nodeRev == before {
		t.Fatalf("夹具前提不成立：Identify 也返回了根节点修订 %q", before)
	}
	if got := identify(t, src); got == nodeRev {
		t.Errorf("Identify 退回了根节点修订 %q：它不随提交前进", nodeRev)
	} else if got == before {
		t.Errorf("提交后 Identify 未变：%q", got)
	}
}

// TestFiles_ExcludesUnversionedAndScheduledAdds 钉住 §3.5 的一半：
// 未版本控制的文件**不进 Files**（它永远 sync 不到，上层报 MISSING 而非 STALE）；
// 本地 `svn add` 但还没提交的文件同样不是 base revision 的内容。
func TestFiles_ExcludesUnversionedAndScheduledAdds(t *testing.T) {
	src, root := openFixture(t)

	edit(t, root, "unversioned.go", "package main\n")
	if got := pathsOf(files(t, src, source.Current)); slices.Contains(got, "unversioned.go") {
		t.Errorf("未版本控制的文件不该进 Files：%v", got)
	}

	edit(t, root, "scheduled.go", "package main\n")
	runSVN(t, root, "add", "-q", "scheduled.go")
	if got := pathsOf(files(t, src, source.Current)); slices.Contains(got, "scheduled.go") {
		t.Errorf("本地 add 未提交的文件不该进 Files（base revision 里没有它）：%v", got)
	}

	commit(t, root, "add scheduled.go")
	if got := pathsOf(files(t, src, source.Current)); !slices.Contains(got, "scheduled.go") {
		t.Errorf("提交后必须进 Files：%v", got)
	}
}

// TestFiles_MatchesFixtureExactly 钉住集合口径：Files 恰好是语料（含符号链接）。
func TestFiles_MatchesFixtureExactly(t *testing.T) {
	src, _ := openFixture(t)

	got, want := pathsOf(files(t, src, source.Current)), sourcetest.FixturePaths()
	if !slices.Equal(got, want) {
		t.Fatalf("Files = %v\nwant %v", got, want)
	}
	if !sort.StringsAreSorted(got) {
		t.Errorf("Files 必须按路径排序：%v", got)
	}
}

// TestFiles_DigestIsContentSHA256 钉住摘要算法：内容 sha256（与 dir 同族）。
//
// 期望值是独立算出的字面量（见文件头注释），不是用被测实现算的。
func TestFiles_DigestIsContentSHA256(t *testing.T) {
	src, _ := openFixture(t)
	metas := files(t, src, source.Current)

	if got := metaOf(t, metas, sourcetest.FileMain).Digest; got != wantDigestMain {
		t.Errorf("FileMain 摘要 = %q, want %q", got, wantDigestMain)
	}
	if got := metaOf(t, metas, sourcetest.FileQuote).Digest; got != wantDigestQuote {
		t.Errorf("含引号路径的摘要 = %q, want %q", got, wantDigestQuote)
	}
	// 符号链接：摘要 = 链接目标字符串的 sha256（git blob 语义，§4.0 契约）。
	link := metaOf(t, metas, sourcetest.FileLink)
	if link.Digest != wantDigestLink {
		t.Errorf("符号链接摘要 = %q, want %q（链接目标的 sha256）", link.Digest, wantDigestLink)
	}
	info, err := os.Lstat(filepath.Join(src.Root(), sourcetest.FileLink))
	if err != nil {
		t.Fatal(err)
	}
	if link.Size != info.Size() {
		t.Errorf("符号链接 Size = %d, want %d（Lstat 的链接目标字节数）", link.Size, info.Size())
	}
}

// TestFiles_SnapshotNotWorktree 钉住契约套件写明的语义：
// **Files 读的是快照而不是工作区**（sourcetest.contract.go 的 setContent 注释）。
func TestFiles_SnapshotNotWorktree(t *testing.T) {
	src, root := openFixture(t)
	clean := metaOf(t, files(t, src, source.Current), sourcetest.FileMain).Digest

	edit(t, root, sourcetest.FileMain, "package main\n\n// 未提交，摘要不该变。\n")

	got := metaOf(t, files(t, src, source.Current), sourcetest.FileMain).Digest
	if got != clean {
		t.Errorf("Files 给出了工作区内容摘要 %q，want base revision 的 %q（Files 是快照）", got, clean)
	}

	// 工作区那一份由 Changed 负责（工作区谓词）。
	changed := changedOf(t, src, indexed(t, src))
	if !slices.Contains(changed, sourcetest.FileMain) {
		t.Errorf("未提交的改动必须由 Changed 报出：%v", changed)
	}
}

// TestFiles_HistoricalRev 钉住"给定 rev 时按那个 revision 枚举"（§9.1）。
func TestFiles_HistoricalRev(t *testing.T) {
	src, root := openFixture(t)
	old := identify(t, src)
	oldMetas := files(t, src, old)

	commitNewFile(t, root, "later.go")

	now := pathsOf(files(t, src, source.Current))
	if !slices.Contains(now, "later.go") {
		t.Fatalf("当前状态枚举必须含新增文件：%v", now)
	}
	past := pathsOf(files(t, src, old))
	if slices.Contains(past, "later.go") {
		t.Errorf("Files(旧 rev) 不该含新增文件：%v", past)
	}
	// 历史状态的摘要必须与当时一致（内容没变）。
	for _, m := range oldMetas {
		if m.Path == sourcetest.FileMain {
			if got := metaOf(t, files(t, src, old), sourcetest.FileMain).Digest; got != m.Digest {
				t.Errorf("历史 rev 上 FileMain 摘要 = %q, want %q", got, m.Digest)
			}
		}
	}
}

// TestChanged_DetectsSameSizeSameMtimeEdit 是**摘要比对存在的理由**。
//
// 依据（实测）：把内容改成同样长度、再把 mtime 恢复，`svn status` **完全无输出**
// ——它按 size+mtime 判断。只靠 status 的 Changed 会永久漏掉这类改动；
// 摘要比对是唯一的兜底。
func TestChanged_DetectsSameSizeSameMtimeEdit(t *testing.T) {
	src, root := openFixture(t)
	idx := indexed(t, src)

	abs := filepath.Join(root, sourcetest.FileMain)
	st, err := os.Stat(abs)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	// 同长度、不同内容。
	sameLen := strings.Repeat("X", len(original)-1) + "\n"
	if err := os.WriteFile(abs, []byte(sameLen), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(abs, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}

	// 先确认 svn 自己看不见它（独立事实源：svn 的权威输出）。
	if out := runSVN(t, root, "status", "--xml", root); strings.Contains(out, "FileMain") || strings.Contains(out, sourcetest.FileMain) {
		t.Fatalf("夹具前提变了：svn status 现在能看见这次改动，本测试不再证明摘要比对的必要性：\n%s", out)
	}

	if got := changedOf(t, src, idx); !slices.Equal(got, []string{sourcetest.FileMain}) {
		t.Errorf("Changed = %v, want [%s]（靠摘要比对，svn status 看不见这次改动）", got, sourcetest.FileMain)
	}
}

// TestChanged_ReportsLocalStates 钉住工作区谓词的四类输入（§3.5 / §9.1.4）。
func TestChanged_ReportsLocalStates(t *testing.T) {
	src, root := openFixture(t)
	idx := indexed(t, src)

	if got := changedOf(t, src, idx); len(got) != 0 {
		t.Fatalf("干净状态下 Changed 必须为空：%v", got)
	}

	edit(t, root, sourcetest.FileUtil, "package pkg\n\n// 改了。\n")
	edit(t, root, "brand_new.go", "package main\n") // 未版本控制 → §3.5 的新候选
	if err := os.Remove(filepath.Join(root, sourcetest.FileNote)); err != nil {
		t.Fatal(err)
	}
	got := changedOf(t, src, idx)
	for _, want := range []string{sourcetest.FileUtil, "brand_new.go", sourcetest.FileNote} {
		if !slices.Contains(got, want) {
			t.Errorf("Changed 漏了 %s：%v", want, got)
		}
	}
	if !sort.StringsAreSorted(got) {
		t.Errorf("Changed 必须排序：%v", got)
	}
	if slices.Contains(got, sourcetest.FileMain) {
		t.Errorf("没动过的文件不该出现：%v", got)
	}
}

// TestChanged_IgnoresIgnoredFiles 钉住"被 svn:ignore 的文件不报"：
// 它被用户显式排除，报出来会让 MISSING 永久存在（§3.5 说的是"未跟踪的新文件"，
// 而非"用户明确不要的文件"）。
func TestChanged_IgnoresIgnoredFiles(t *testing.T) {
	src, root := openFixture(t)
	// svn:ignore 是**工作副本属性**，prop 一设立即生效，不需要提交
	// （而在工作副本根上提交属性变更会被 svn 判为 out of date：根节点停在 r0，实测）。
	runSVN(t, root, "propset", "-q", "svn:ignore", "*.log", root)
	idx := indexed(t, src)

	edit(t, root, "noise.log", "log\n")
	if got := changedOf(t, src, idx); slices.Contains(got, "noise.log") {
		t.Errorf("被 ignore 的文件不该出现在 Changed：%v", got)
	}
}

// TestChanged_TruncatedBaselines 钉住基线是 12 位前缀时结论不变（契约的同名条目）。
//
// 依据：INDEX.md 的条目头只有 12 位十六进制，而 Files 给出 64 位 sha256；
// 逐位全等会让"刚 build 完"的索引立刻判为漂移（§3.3）。
func TestChanged_TruncatedBaselines(t *testing.T) {
	src, _ := openFixture(t)
	idx := indexed(t, src)
	for p, d := range idx.Baselines {
		idx.Baselines[p] = d[:12]
	}
	if got := changedOf(t, src, idx); len(got) != 0 {
		t.Errorf("12 位前缀基线在干净工作副本上必须归零：%v", got)
	}
}

// TestChanged_ErrorsOnMissingSrcID 钉住错误语义：坏标记不能静默当成"没变化"。
func TestChanged_ErrorsOnMissingSrcID(t *testing.T) {
	src, _ := openFixture(t)
	_, err := src.Changed(context.Background(), source.Indexed{Kind: source.KindSVN})
	if err == nil {
		t.Fatal("src_id 为空必须报错")
	}
	if !strings.Contains(err.Error(), "src_id") {
		t.Errorf("错误信息要点明 src_id：%v", err)
	}
}

// TestCoveredBy_RevisionEquality 钉住覆盖谓词：**只看修订，绝不看工作区**（§3.4）。
func TestCoveredBy_RevisionEquality(t *testing.T) {
	src, root := openFixture(t)
	idx := indexed(t, src)
	covered := pathsOf(files(t, src, source.Current))

	ok, err := src.CoveredBy(context.Background(), idx, covered)
	if err != nil || !ok {
		t.Fatalf("干净状态下 CoveredBy = %v, %v, want true", ok, err)
	}

	// 改了没提交 → 仍为 true（门禁不能因为工作区领先而失败，否则用户只剩 --no-verify）。
	edit(t, root, sourcetest.FileMain, "package main\n\n// 未提交。\n")
	if ok, _ = src.CoveredBy(context.Background(), idx, covered); !ok {
		t.Error("改了文件但没提交时必须仍为 true（§3.4 的死锁）")
	}

	// 提交 → false。
	commit(t, root, "提交")
	if ok, _ = src.CoveredBy(context.Background(), idx, covered); ok {
		t.Error("最后提交前移后必须为 false")
	}

	// §9.1.4：**只在 covered 内求值**。同一份 idx、同一个修订差，
	// 只因为 covered 不同，结论必须相反：
	//   - covered 只有 FileNote → FileMain 的变化不算数 → true
	//   - covered 是全体文件   → FileMain 变了       → false
	edit(t, root, sourcetest.FileMain, "package main\n\n// 集合外。\n")
	commit(t, root, "集合外的改动")
	if identify(t, src) == idx.ID {
		t.Fatal("夹具前提：提交后修订应当前进（否则走的是快路径，测不到 diff 分支）")
	}
	if ok, _ = src.CoveredBy(context.Background(), idx, []string{sourcetest.FileNote}); !ok {
		t.Error("covered 之外的变化不该影响结论（§9.1.4）——否则改一张 PNG 就会阻断提交")
	}
	if ok, _ = src.CoveredBy(context.Background(), idx, covered); ok {
		t.Error("covered 里的 FileMain 变了，必须为 false")
	}
}

// TestCoveredBy_Errors 钉住两条 exit 2 的依据。
func TestCoveredBy_Errors(t *testing.T) {
	src, _ := openFixture(t)
	idx := indexed(t, src)

	if _, err := src.CoveredBy(context.Background(), idx, nil); err == nil {
		t.Error("covered 为空必须报错（那是「无法判定」，不是「没有漂移」）")
	} else if !strings.Contains(err.Error(), "覆盖集合") {
		t.Errorf("错误信息要点明覆盖集合为空：%v", err)
	}
	if _, err := src.CoveredBy(context.Background(), source.Indexed{Kind: source.KindSVN}, []string{sourcetest.FileMain}); err == nil {
		t.Error("src_id 为空必须报错")
	} else if !strings.Contains(err.Error(), "src_id") {
		t.Errorf("错误信息要点明 src_id：%v", err)
	}
}

// TestRead_WorktreeAndSnapshot 钉住 Read 的两种 rev 语义。
func TestRead_WorktreeAndSnapshot(t *testing.T) {
	src, root := openFixture(t)
	ident := identify(t, src)

	// rev = "" → 工作区（改了就应读到改后的内容）。
	edit(t, root, sourcetest.FileMain, "package main\n\n// 工作区版本。\n")
	if got, err := src.Read(context.Background(), source.Current, sourcetest.FileMain); err != nil {
		t.Fatalf("Read(工作区) 失败: %v", err)
	} else if string(got) != "package main\n\n// 工作区版本。\n" {
		t.Errorf("Read(rev=\"\") = %q，应当读工作区", got)
	}

	// rev = src_id → 快照（快照语义：工作区改了也读 base revision 的内容）。
	got, err := src.Read(context.Background(), ident, sourcetest.FileMain)
	if err != nil {
		t.Fatalf("Read(快照) 失败: %v", err)
	}
	if string(got) != sourcetest.Fixture()[sourcetest.FileMain] {
		t.Errorf("Read(rev=%s) = %q，应当是 base revision 的内容", ident, got)
	}

	// 符号链接：返回**链接目标本身**（blob 语义），不是目标文件的内容。
	if got, err := src.Read(context.Background(), ident, sourcetest.FileLink); err != nil {
		t.Errorf("符号链接必须能 Read: %v", err)
	} else if string(got) != sourcetest.FileMain {
		t.Errorf("Read(符号链接) = %q, want %q（链接目标）", got, sourcetest.FileMain)
	}
}

// TestRead_Errors 钉住"读不到必须报错，不能返回空内容"（TESTING §4.0）。
func TestRead_Errors(t *testing.T) {
	src, root := openFixture(t)
	ctx := context.Background()

	if got, err := src.Read(ctx, source.Current, "不存在的路径.go"); err == nil {
		t.Errorf("读取不存在的路径必须报错，却返回了 %q", got)
	}
	if _, err := src.Read(ctx, source.Current, sourcetest.FileNote+"/子路径"); err == nil {
		t.Error("把文件当目录的路径必须报错")
	}
	if _, err := src.Read(ctx, source.Current, "../逃逸.go"); err == nil {
		t.Error("越界路径必须报错（INDEX.md 是外部输入，可能被手改坏）")
	}
	if _, err := src.Read(ctx, source.Current, ""); err == nil {
		t.Error("空路径必须报错")
	}
	// 目录：Files 不会列它，Read 也不该把它当空内容返回。
	if _, err := src.Read(ctx, source.Current, "pkg"); err == nil {
		t.Error("目录必须报错")
	}
	// 不存在的 rev：svn 自己的错误必须上抛，不能静默给空内容。
	if got, err := src.Read(ctx, "99999", sourcetest.FileMain); err == nil {
		t.Errorf("不存在的 rev 必须报错，却返回了 %q", got)
	}
	_ = root
}

// TestContextCancellation 钉住五个方法都尊重取消：它们跑在 pre-commit 的提交路径上。
func TestContextCancellation(t *testing.T) {
	src, _ := openFixture(t)
	idx := indexed(t, src)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	calls := []struct {
		name string
		call func() error
	}{
		{"Identify", func() error { _, err := src.Identify(cancelled); return err }},
		{"Files", func() error { _, err := src.Files(cancelled, source.Current); return err }},
		{"Changed", func() error { _, err := src.Changed(cancelled, idx); return err }},
		{"CoveredBy", func() error { _, err := src.CoveredBy(cancelled, idx, []string{sourcetest.FileMain}); return err }},
		{"Read", func() error { _, err := src.Read(cancelled, source.Current, sourcetest.FileMain); return err }},
	}
	for _, c := range calls {
		if err := c.call(); err == nil {
			t.Errorf("已取消的 ctx 必须让 %s 失败", c.name)
		}
	}
}

// ——— 夹具小工具 ———

func edit(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, root, msg string) {
	t.Helper()
	runSVN(t, root, "add", "-q", "--force", ".")
	runSVN(t, root, "commit", "-q", "-m", msg, "--non-interactive", root)
}

func commitNewFile(t *testing.T, root, rel string) {
	t.Helper()
	edit(t, root, rel, "package main\n\n// 新增。\n")
	commit(t, root, "add "+rel)
}

func changedOf(t *testing.T, src *svnsrc.Repo, idx source.Indexed) []string {
	t.Helper()
	got, err := src.Changed(context.Background(), idx)
	if err != nil {
		t.Fatalf("Changed 失败: %v", err)
	}
	sort.Strings(got)
	return got
}

// TestURL 钉住 URL() 是工作副本根的仓库 URL（历史修订读取用它）。
func TestURL(t *testing.T) {
	src, _ := openFixture(t)
	if !strings.HasPrefix(src.URL(), "file://") {
		t.Errorf("URL() = %q, want 以 file:// 开头的仓库根 URL", src.URL())
	}
}

// TestFiles_UnknownRevErrors 钉住"枚举不存在的修订必须报错"：
// 静默返回空集合会让覆盖集合凭空变空，而 PRD §8 明确"覆盖集合为空"是 exit 2。
func TestFiles_UnknownRevErrors(t *testing.T) {
	src, _ := openFixture(t)
	if _, err := src.Files(context.Background(), "999999"); err == nil {
		t.Error("Files(不存在的修订) = nil error, want error")
	}
	if _, err := src.Files(context.Background(), "不是修订"); err == nil {
		t.Error("Files(非法修订) = nil error, want error")
	}
}

// TestIdentify_NotAWorkingCopyAnymore 钉住 Identify 的第二道防线：
// .svn 没了之后 svnversion 仍然 exit 0（实测），只能靠输出形态识别。
func TestIdentify_NotAWorkingCopyAnymore(t *testing.T) {
	src, root := openFixture(t)
	if err := os.RemoveAll(filepath.Join(root, ".svn")); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Identify(context.Background()); err == nil {
		t.Error("工作副本元数据没了之后 Identify 必须报错，不能返回本地化文本当 src_id")
	}
}

// TestRead_FIFO 钉住"非普通文件必须报错"：对 FIFO 调 ReadFile 会**永远阻塞**，
// 而 Read 跑在 CLI 的读取路径上（PRD §8 的"不可读 → UNVERIFIABLE"）。
func TestRead_FIFO(t *testing.T) {
	src, root := openFixture(t)
	pipe := filepath.Join(root, "pipe")
	if err := exec.Command("mkfifo", pipe).Run(); err != nil {
		t.Skipf("本机没有 mkfifo：%v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := src.Read(context.Background(), source.Current, "pipe")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("FIFO 必须报错（读它会永久阻塞）")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Read(FIFO) 挂住了——这正是它必须报错而不能去 ReadFile 的原因")
	}
}

// TestChanged_UnreadableFileErrors 钉住"摘要算不出来就报错，不得静默跳过"：
// 静默跳过等于把"读不到"变成"没变化"，用户会以为索引是新的。
func TestChanged_UnreadableFileErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("以 root 运行时权限位无效")
	}
	src, root := openFixture(t)
	idx := indexed(t, src)

	abs := filepath.Join(root, sourcetest.FileMain)
	if err := os.Chmod(abs, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(abs, 0o644)
	if _, err := os.ReadFile(abs); err == nil {
		t.Skip("权限位在这个文件系统上无效")
	}

	if _, err := src.Changed(context.Background(), idx); err == nil {
		t.Error("不可读文件必须让 Changed 报错（不得当成「没变化」）")
	}
}

// TestRead_WorktreeSymlink 钉住工作区（rev=""）读符号链接也走 blob 语义：
// 返回链接目标本身，不是目标文件的内容。
func TestRead_WorktreeSymlink(t *testing.T) {
	src, _ := openFixture(t)
	got, err := src.Read(context.Background(), source.Current, sourcetest.FileLink)
	if err != nil {
		t.Fatalf("Read(工作区, 符号链接) 失败: %v", err)
	}
	if string(got) != sourcetest.FileMain {
		t.Errorf("Read = %q, want %q（链接目标）", got, sourcetest.FileMain)
	}
}

// TestCoveredBy_BogusRecordedRevision 钉住"标记里的修订在工作副本的仓库里不存在"：
// 必须报错而不是静默判为"未覆盖"——那是 OVERDUE/UNVERIFIABLE 与"真漂移"的区分依据。
func TestCoveredBy_BogusRecordedRevision(t *testing.T) {
	src, _ := openFixture(t)
	covered := pathsOf(files(t, src, source.Current))

	// 先让当前修订前进（否则走的是"修订相等"的快路径，测不到 diff）。
	commitNewFile(t, src.Root(), "later.go")

	bogus := source.Indexed{Kind: source.KindSVN, ID: "999999", Baselines: map[string]string{}}
	if _, err := src.CoveredBy(context.Background(), bogus, covered); err == nil {
		t.Error("记录了一个仓库里不存在的修订时，CoveredBy 必须报错（svn diff 会失败）")
	}
}

// TestIdentify_WithoutPATH 钉住"svn 不在 PATH 里"报的是环境问题，
// 而不是伪装成"这不是 svn 工作副本"。
func TestIdentify_WithoutPATH(t *testing.T) {
	src, _ := openFixture(t)
	t.Setenv("PATH", "")
	_, err := src.Identify(context.Background())
	if err == nil {
		t.Fatal("PATH 里没有 svnversion 时必须报错")
	}
	if !strings.Contains(err.Error(), "svnversion") {
		t.Errorf("错误信息应当点明是哪个工具的问题：%v", err)
	}
}

// TestFiles_SkipsLocallyDeletedPaths 钉住 Files 的边界：工作区里已经被删掉的路径
// **不进** Files——它没有内容可哈希，而 Files 描述的是"能读到的那份快照"。
// 这次删除由 Changed（工作区谓词）报出，见 TestChanged_ReportsLocalStates。
func TestFiles_SkipsLocallyDeletedPaths(t *testing.T) {
	src, root := openFixture(t)
	if err := os.Remove(filepath.Join(root, sourcetest.FileNote)); err != nil {
		t.Fatal(err)
	}
	if got := pathsOf(files(t, src, source.Current)); slices.Contains(got, sourcetest.FileNote) {
		t.Errorf("工作区里已删除的路径不该进 Files：%v", got)
	}
}

// TestChanged_DetectsNewlyCommittedFile 钉住"新提交的文件必须报出来"：
// 它不在 idx.Baselines 里，上层据此报 MISSING 并把它补进索引（§9.1 的防盲区）。
func TestChanged_DetectsNewlyCommittedFile(t *testing.T) {
	src, root := openFixture(t)
	idx := indexed(t, src)

	commitNewFile(t, root, "later.go")

	got := changedOf(t, src, idx)
	if !slices.Contains(got, "later.go") {
		t.Errorf("新提交的文件必须在 Changed 里（否则它永远不会被索引）：%v", got)
	}
}
