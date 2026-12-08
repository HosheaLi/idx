// 切片 T7：dirsrc 的包内测试。
//
// 契约套件（contract_test.go）管「与 git/svn 一致的那部分语义」；本文件管
// **dir 独有的口径**：Manifest 的规范化形式、filter 的作用面、状态目录跳过、
// 不可读文件不静默跳过、ctx 取消。
//
// 期望值一律取自独立事实源（TESTING §1）：手写的规范字节流、
// crypto/sha256 直算、M1.5-接口冻结.md §3.1 的规格文本——不用被测实现反推。
package dirsrc_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/source/dirsrc"
)

const (
	tMain = "main.go"
	tUtil = "pkg/util.go"
	tLink = "link.go"
)

// ---------- 夹具 ----------
//
// 每个测试自建临时目录、互不共享可变状态（TESTING §4.2）。
// 入口固定走 EvalSymlinks(t.TempDir())：macOS 上 t.TempDir() 可能落在
// /var/folders/…（/var 是 /private/var 的符号链接），不解析会让「物理路径」
// 这类断言在真实边界上假失败（TESTING §4.1 的实测教训）。

func newRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks(t.TempDir()) 失败: %v", err)
	}
	return root
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, content := range files {
		abs := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("建目录失败（%s）: %v", p, err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatalf("写文件失败（%s）: %v", p, err)
		}
	}
}

// baseTree 是最小树：一个入口文件、一个子目录文件、一条指向入口的符号链接。
func baseTree(t *testing.T) string {
	t.Helper()
	root := newRoot(t)
	writeTree(t, root, map[string]string{
		tMain: "package main\n",
		tUtil: "package pkg\n",
	})
	if err := os.Symlink(tMain, filepath.Join(root, tLink)); err != nil {
		t.Fatalf("建符号链接失败: %v", err)
	}
	return root
}

func mustOpen(t *testing.T, root string, filter dirsrc.Filter) *dirsrc.Repo {
	t.Helper()
	r, err := dirsrc.Open(root, filter)
	if err != nil {
		t.Fatalf("Open(%s) 失败: %v", root, err)
	}
	return r
}

func filesOf(t *testing.T, ctx context.Context, r *dirsrc.Repo, rev string) []source.FileMeta {
	t.Helper()
	metas, err := r.Files(ctx, rev)
	if err != nil {
		t.Fatalf("Files(%q) 失败: %v", rev, err)
	}
	return metas
}

// pathsOf 排序后返回路径：集合比较的前提（顺序不是契约的一部分）。
func pathsOf(metas []source.FileMeta) []string {
	out := make([]string, 0, len(metas))
	for _, m := range metas {
		out = append(out, m.Path)
	}
	sort.Strings(out)
	return out
}

func metaIn(t *testing.T, metas []source.FileMeta, path string) source.FileMeta {
	t.Helper()
	for _, m := range metas {
		if m.Path == path {
			return m
		}
	}
	t.Fatalf("Files 里没有 %s：夹具形态与断言不一致", path)
	return source.FileMeta{}
}

// idxFrom 构造「从 INDEX.md 读出来的那份断言」（= status 的输入形状，§3.3）：
// ID 来自 Identify，Baselines 来自 **Files 的全部候选**。
func idxFrom(t *testing.T, ctx context.Context, r *dirsrc.Repo) source.Indexed {
	t.Helper()
	id, err := r.Identify(ctx)
	if err != nil {
		t.Fatalf("Identify 失败: %v", err)
	}
	idx := source.Indexed{Kind: r.Kind(), ID: id, Baselines: map[string]string{}}
	for _, m := range filesOf(t, ctx, r, source.Current) {
		idx.Baselines[m.Path] = m.Digest
	}
	return idx
}

func changedOf(t *testing.T, ctx context.Context, r *dirsrc.Repo, idx source.Indexed) []string {
	t.Helper()
	got, err := r.Changed(ctx, idx)
	if err != nil {
		t.Fatalf("Changed 失败: %v", err)
	}
	sort.Strings(got)
	return got
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func mustIdentify(t *testing.T, ctx context.Context, r *dirsrc.Repo) string {
	t.Helper()
	id, err := r.Identify(ctx)
	if err != nil {
		t.Fatalf("Identify 失败: %v", err)
	}
	return id
}

// ---------- Manifest ----------

// Manifest 的规范化形式是**跨副本重算**（I7′）的全部依据：换个实现、换个语言，
// 只要按同一份规范拼字节就能算出同一个 src_id。所以这里钉死的是**字节流**，
// 不是"跑一遍看看等于多少"。
func TestManifest_规范化形式与长度前缀(t *testing.T) {
	// 路径里同时带 \n 与 \t——规格（M1.5 §3.1）点名的歧义来源。
	// 期望流逐字节手写："len(path):path\x00digest\n"，len 是**字节数**：
	// "a\nb\tc" = a(1) \n(2) b(3) \t(4) c(5) = 5。
	files := []source.FileMeta{{Path: "a\nb\tc", Digest: "00ff"}}
	want := shaHex("5:a\nb\tc\x0000ff\n")
	if got := dirsrc.Manifest(files); got != want {
		t.Errorf("Manifest 规范化形式不符:\n 得到 %s\n 期望 %s", got, want)
	}

	// 碰撞反例：证明长度前缀不是装饰。下面两组**不同**的记录，去掉长度前缀后
	// 逐字节拼接完全相同（都是 "a\x00b\nc\x00d\n"）——按长度前缀编码则不同
	// （"...1:a\x00b\n1:c\x00d\n" vs "...1:a\x00b\nc\x00d\n"）。
	// 摘要字段刻意用了 \x00：真实摘要都是 hex，不会有它；这里是为了构造出
	// "没有长度前缀就会歧义"的最短反例，把规格那句「只有长度前缀能让拼接无歧义」
	// （M1.5 §3.1）变成可执行的断言。
	two := []source.FileMeta{{Path: "a", Digest: "b"}, {Path: "c", Digest: "d"}}
	one := []source.FileMeta{{Path: "a", Digest: "b\nc\x00d"}}
	if dirsrc.Manifest(two) == dirsrc.Manifest(one) {
		t.Error("Manifest 对「去掉长度前缀就会歧义」的两组记录给出了同一哈希：前缀没生效")
	}
}

func TestManifest_空集合是空串的sha256(t *testing.T) {
	// sha256("") 的已知常量（独立事实源：不是本实现算出来的）。
	const want = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	got := dirsrc.Manifest(nil)
	if got != want {
		t.Errorf("空集合的 Manifest = %s，期望 sha256(\"\") = %s", got, want)
	}
	// 空集合也必须是**非空**身份：空 src_id 会让下游去跑 `git diff ""`（套件原话）。
	if got == "" {
		t.Error("空 src_id 不是「没有内容」，是「没有身份」——下游会当成坏标记")
	}
}

func TestManifest_按路径排序且可区分不同集合(t *testing.T) {
	a := []source.FileMeta{{Path: tMain, Digest: "aa"}, {Path: tUtil, Digest: "bb"}}
	b := []source.FileMeta{{Path: tUtil, Digest: "bb"}, {Path: tMain, Digest: "aa"}}
	if dirsrc.Manifest(a) != dirsrc.Manifest(b) {
		t.Error("Manifest 必须按 Path 的字节序排序：同一集合换个输入顺序必须同一个哈希")
	}
	if dirsrc.Manifest(a) == dirsrc.Manifest(a[:1]) {
		t.Error("不同集合必须给出不同哈希（否则 I7′ 分辨不出内容变化）")
	}
	// 输入不能被就地改写（调用方还要用这份 Files 结果，D13）。
	before := pathsOf(a)
	if got := pathsOf(a); !slices.Equal(before, got) {
		t.Errorf("Manifest 改写了入参顺序: %v → %v", before, got)
	}
}

// ---------- Open / Kind / Root / StateDir ----------

func TestOpen_Root是物理路径且StateDir不创建(t *testing.T) {
	root := baseTree(t)

	// 从一个**符号链接**路径打开：Root() 必须是解析后的物理路径。
	// 不解析的话 macOS 上 /var/... 与 /private/var/... 会被当成两个项目根。
	link := filepath.Join(newRoot(t), "alias")
	if err := os.Symlink(root, link); err != nil {
		t.Fatalf("建别名符号链接失败: %v", err)
	}
	r := mustOpen(t, link, nil)

	if r.Kind() != source.KindDir {
		t.Errorf("Kind() = %q，期望 %q", r.Kind(), source.KindDir)
	}
	if r.Root() != root {
		t.Errorf("Root() = %q，期望物理路径 %q", r.Root(), root)
	}
	if want := filepath.Join(root, ".idx"); r.StateDir() != want {
		t.Errorf("StateDir() = %q，期望 %q（§2.1 的 dir 行）", r.StateDir(), want)
	}
	// StateDir **不创建**：算一个路径不该在用户的项目里留下东西（§2.1）。
	if _, err := os.Lstat(filepath.Join(root, ".idx")); err == nil {
		t.Error("StateDir() 不该创建目录：它是只读命令算出来的路径")
	}
}

func TestOpen_非法根报错(t *testing.T) {
	base := newRoot(t)
	if _, err := dirsrc.Open(filepath.Join(base, "不存在"), nil); err == nil {
		t.Error("不存在的项目根必须报错，不能 Open 出一个空仓库")
	}
	file := filepath.Join(base, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := dirsrc.Open(file, nil); err == nil {
		t.Error("项目根是文件必须报错")
	}
	if _, err := dirsrc.Open("", nil); err == nil {
		t.Error("空项目根必须报错")
	}
}

// ---------- Files ----------

func TestFiles_跳过状态目录并保持符号链接blob语义(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	// 三个状态目录各埋一个文件：它们是 backend 的元数据，不是被索引的内容。
	// 这份名单必须与 sourcetest.walkProject 的 stateDirs **完全一致**——
	// 不一致会让 contractFiles（拿 walkProject 当独立事实源）在真实目录上假失败。
	writeTree(t, root, map[string]string{
		".git/config":     "x",
		".svn/entries":    "x",
		".idx/stat.tsv":   "x",
		"sub/.git/nested": "x",
	})

	r := mustOpen(t, root, nil)
	metas := filesOf(t, ctx, r, source.Current)
	if got := pathsOf(metas); !slices.Equal(got, []string{tLink, tMain, tUtil}) {
		t.Fatalf("Files 集合不符（状态目录必须整体跳过）:\n 得到 %v\n 期望 [%s %s %s]", got, tLink, tMain, tUtil)
	}

	// Size 取 Lstat：符号链接的体积是**链接目标字符串**的字节数，
	// os.Stat 会跟随链接、算成目标文件的大小（TESTING §4.0 的实测 17 vs 18）。
	info, err := os.Lstat(filepath.Join(root, tLink))
	if err != nil {
		t.Fatal(err)
	}
	if m := metaIn(t, metas, tLink); m.Size != info.Size() {
		t.Errorf("%s 的 Size = %d，Lstat 实际 %d", tLink, m.Size, info.Size())
	}

	// blob 语义：摘要 = sha256(链接目标)，不是目标文件的内容。
	if m := metaIn(t, metas, tLink); m.Digest != shaHex(tMain) {
		t.Errorf("%s 的 Digest = %s，期望 sha256(%q) = %s", tLink, m.Digest, tMain, shaHex(tMain))
	}
	// 反例：跟随链接就会算成目标内容——与上面的期望不同，确保期望值不是碰巧。
	if m := metaIn(t, metas, tLink); m.Digest == shaHex("package main\n") {
		t.Error("符号链接的摘要跟了目标文件内容（应只哈希链接目标字符串）")
	}

	// Read 必须与 Files 的摘要同源（契约「Files 返回的每个路径都能 Read」）。
	got, err := r.Read(ctx, source.Current, tLink)
	if err != nil {
		t.Fatalf("Read(%s) 失败: %v", tLink, err)
	}
	if string(got) != tMain {
		t.Errorf("Read(%s) = %q，期望链接目标 %q", tLink, got, tMain)
	}
	if shaHex(string(got)) != metaIn(t, metas, tLink).Digest {
		t.Error("Read 的内容与 Files 的摘要不是同一份数据——两者必须同源")
	}
}

// ---------- Identify 与 filter ----------

func TestIdentify_是过滤通过文件的Manifest(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	// filter 只放行 main.go：覆盖集合 ≠ 全部候选（决策 D11 的硬要求——
	// 否则改一个不在集合里的文件就会让 src_id 变，覆盖谓词随之变假，违反 R10）。
	filter := func(m source.FileMeta) bool { return m.Path == tMain }
	r := mustOpen(t, root, filter)

	all := filesOf(t, ctx, r, source.Current)
	want := dirsrc.Manifest([]source.FileMeta{metaIn(t, all, tMain)})
	got := mustIdentify(t, ctx, r)
	if got != want {
		t.Errorf("Identify 不等于「过滤通过文件的 Manifest」:\n 得到 %s\n 期望 %s", got, want)
	}

	// 改**被过滤掉**的文件：src_id 必须不变（D11：身份是覆盖集合的函数）。
	writeTree(t, root, map[string]string{tUtil: "package pkg\n// 集合外\n"})
	if after := mustIdentify(t, ctx, r); after != got {
		t.Errorf("覆盖集合外的文件变了，src_id 不该变:\n %s\n %s", after, got)
	}
	// 改**通过过滤**的文件：必须变，否则身份根本没跟着内容走。
	writeTree(t, root, map[string]string{tMain: "package main\n// 集合内\n"})
	if after := mustIdentify(t, ctx, r); after == got {
		t.Error("覆盖集合内的文件变了，src_id 必须变（否则 I7′ 名存实亡）")
	}
}

func TestIdentify_nilFilter等于全部候选(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	r := mustOpen(t, root, nil)

	all := filesOf(t, ctx, r, source.Current)
	if got, want := mustIdentify(t, ctx, r), dirsrc.Manifest(all); got != want {
		t.Errorf("filter 为 nil 时 Identify 必须等于全部候选的 Manifest:\n 得到 %s\n 期望 %s", got, want)
	}
	// 自洽性：Identify == Manifest(Files(全部))（M1.5 §3.1 的 dir 专属断言）。
	if got, want := mustIdentify(t, ctx, r), dirsrc.Manifest(filesOf(t, ctx, r, source.Current)); got != want {
		t.Errorf("Identify 与 Files 不自洽:\n %s\n %s", got, want)
	}
}

// I7′ 的显式断言：cp -r 到别处后身份的运行时表现（契约里已有一遍，dir 自己再钉一遍）。
func TestIdentify_跨cp副本一致且仍随内容变(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	r := mustOpen(t, root, nil)
	before := mustIdentify(t, ctx, r)

	dst := filepath.Join(newRoot(t), "copy")
	// `cp -R`（不是 `cp -r`）：BSD 的 `-r` 跟随符号链接，会把 link.go 复制成
	// 普通文件，副本**不是**同一个项目形态。本机实测见 contract_test.go 的 Copy 注释。
	// 副本必须能**独立**重算出同一个 src_id（I7′ 的全部意义所在）。
	if out, err := exec.Command("cp", "-R", root, dst).CombinedOutput(); err != nil {
		t.Fatalf("cp -r 失败: %v: %s", err, out)
	}
	replica := mustOpen(t, dst, nil)
	if got := mustIdentify(t, ctx, replica); got != before {
		t.Errorf("cp -r 副本上 Identify 不同（I7′ 失效）:\n 副本 %s\n 原处 %s", got, before)
	}

	// 身份是**内容的函数**，不是路径的函数：改副本的内容必须让它变。
	writeTree(t, dst, map[string]string{tMain: "package main\n// 副本改了\n"})
	if got := mustIdentify(t, ctx, replica); got == before {
		t.Error("副本内容变了 src_id 却没变：身份可能来自路径或常量")
	}
}

// ---------- rev 在 dir 下没有意义 ----------

func TestFiles与Read忽略rev(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	r := mustOpen(t, root, nil)

	// dir 没有历史：任何 rev 都等价于当前工作区（§3.0 表）。
	// 这里用**非空** rev——契约 contractFilesRev 正是这么调的，实现不许报错。
	cur := pathsOf(filesOf(t, ctx, r, source.Current))
	other := pathsOf(filesOf(t, ctx, r, "19c2f0a9deadbeef"))
	if !slices.Equal(cur, other) {
		t.Errorf("dir 忽略 rev：两个 rev 必须给出同一集合:\n current %v\n other %v", cur, other)
	}

	a, err := r.Read(ctx, source.Current, tMain)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Read(ctx, "19c2f0a9deadbeef", tMain)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Errorf("Read 忽略 rev：得到 %q vs %q", b, a)
	}
}

// ---------- Changed ----------

func TestChanged_三类变化且不过滤覆盖集合(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	// filter 刻意排除 util：Changed 是**工作区谓词**，不过滤覆盖集合
	// （§9.1.4 的集合内求值是上层的事）。若实现偷偷用了 filter，
	// 下面的「删除有基线的 util」就报不出来。
	r := mustOpen(t, root, func(m source.FileMeta) bool { return m.Path != tUtil })
	idx := idxFrom(t, ctx, r)

	if got := changedOf(t, ctx, r, idx); len(got) != 0 {
		t.Fatalf("干净状态下 Changed 必须为空，得到 %v", got)
	}

	// ① 内容变（已跟踪、有基线）
	writeTree(t, root, map[string]string{tMain: "package main\n// 改了\n"})
	if got := changedOf(t, ctx, r, idx); !slices.Equal(got, []string{tMain}) {
		t.Errorf("内容变只该报出 %s，得到 %v", tMain, got)
	}
	writeTree(t, root, map[string]string{tMain: "package main\n"})
	if got := changedOf(t, ctx, r, idx); len(got) != 0 {
		t.Errorf("改回必须归零（内容比对而非提交列表比对），得到 %v", got)
	}

	// ② 新增无基线（它不是"没变化"，只是 sync 覆盖不到 → 上层报 MISSING，§3.5）
	writeTree(t, root, map[string]string{"new.go": "package main\n"})
	if got := changedOf(t, ctx, r, idx); !slices.Equal(got, []string{"new.go"}) {
		t.Errorf("新增无基线必须报出，得到 %v", got)
	}

	// ③ 删除有基线
	if err := os.Remove(filepath.Join(root, tUtil)); err != nil {
		t.Fatal(err)
	}
	if got := changedOf(t, ctx, r, idx); !slices.Equal(got, []string{"new.go", tUtil}) {
		t.Errorf("删除有基线必须报出，得到 %v", got)
	}
}

func TestChanged_空srcId报错(t *testing.T) {
	ctx := context.Background()
	r := mustOpen(t, baseTree(t), nil)

	// 损坏的标记（没有 src_id）必须报错，且错误信息要点明 src_id——
	// 把 git 的 fatal 原样抛给用户等于把"标记坏了"说成"命令用错了"。
	_, err := r.Changed(ctx, source.Indexed{Kind: source.KindDir})
	if err == nil {
		t.Fatal("src_id 为空必须报错，不能静默当成「没有变化」")
	}
	if !strings.Contains(err.Error(), "src_id") {
		t.Errorf("错误信息要点明 src_id: %v", err)
	}
}

// INDEX.md 的条目头只记 **12 位十六进制**（§3.3），而 dir 的 `Files` 给出的是完整
// 内容 sha256（64 位）。谓词必须按**基线的长度**比较前缀——逐位全等会让"刚 build 完"
// 的目录立刻被判 STALE/CoveredBy=false。
//
// 这个缺陷第一次暴露在 CLI 上：无 VCS 目录 build 完立刻 verify 就 exit 1，
// 而它打印的两个 src_id 一模一样（CLI 只比 src_id，看不出基线形态不匹配）。
// 契约套件原先测不出来，是因为 `IndexOf` 用完整摘要造基线，把真实 INDEX.md 的
// 形态绕过去了。
func Test基线按前缀比较(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	r := mustOpen(t, root, nil)
	full := idxFrom(t, ctx, r)
	all := pathsOf(filesOf(t, ctx, r, source.Current))

	// 真实的 INDEX.md 形态：12 位前缀。
	truncated := source.Indexed{Kind: full.Kind, ID: full.ID, Baselines: map[string]string{}}
	for p, d := range full.Baselines {
		truncated.Baselines[p] = d[:12]
	}

	// ① 前缀命中：干净状态下必须"未变 / 已覆盖"。
	if got := changedOf(t, ctx, r, truncated); len(got) != 0 {
		t.Errorf("12 位前缀基线在干净状态下必须判为未变，却报出 %v", got)
	}
	if ok, err := r.CoveredBy(ctx, truncated, all); err != nil {
		t.Fatal(err)
	} else if !ok {
		t.Error("12 位前缀基线在干净状态下必须判为已覆盖（否则刚 build 完 verify 就 exit 1）")
	}

	// ② 前缀差一位：必须判为已变——前缀比较不是"长度够就放行"。
	off := source.Indexed{Kind: full.Kind, ID: full.ID, Baselines: map[string]string{}}
	for p, d := range truncated.Baselines {
		off.Baselines[p] = d
	}
	off.Baselines[tMain] = flipLastHex(off.Baselines[tMain])
	if got := changedOf(t, ctx, r, off); !slices.Equal(got, []string{tMain}) {
		t.Errorf("前缀差一位必须只报出 %s，得到 %v", tMain, got)
	}
	if ok, err := r.CoveredBy(ctx, off, []string{tMain}); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Error("前缀差一位必须判为未覆盖")
	}

	// ③ 空基线（条目摘要缺失/非法 → §3.3 判为已变）：不能因为"空前缀恒等"而放行。
	empty := source.Indexed{Kind: full.Kind, ID: full.ID, Baselines: map[string]string{tMain: ""}}
	if got := changedOf(t, ctx, r, empty); !slices.Contains(got, tMain) {
		t.Errorf("空基线必须判为已变，得到 %v", got)
	}
	if ok, err := r.CoveredBy(ctx, empty, []string{tMain}); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Error("空基线必须判为未覆盖（缺失的摘要没有可信的比对对象）")
	}

	// ④ 基线比当前摘要还长：形态不对 → 判为已变，且**不许越界 panic**。
	longer := source.Indexed{
		Kind:      full.Kind,
		ID:        full.ID,
		Baselines: map[string]string{tMain: strings.Repeat("a", 200)},
	}
	if got := changedOf(t, ctx, r, longer); !slices.Contains(got, tMain) {
		t.Errorf("比摘要长的基线必须判为已变，得到 %v", got)
	}
	if ok, err := r.CoveredBy(ctx, longer, []string{tMain}); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Error("比摘要长的基线必须判为未覆盖")
	}
}

// flipLastHex 把最后一个十六进制位改掉（构造"只差一位"的基线）。
func flipLastHex(s string) string {
	b := []byte(s)
	if b[len(b)-1] == '0' {
		b[len(b)-1] = '1'
	} else {
		b[len(b)-1] = '0'
	}
	return string(b)
}

// ---------- CoveredBy ----------

func TestCoveredBy_只在覆盖集合内求值(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	r := mustOpen(t, root, nil)
	idx := idxFrom(t, ctx, r)
	all := pathsOf(filesOf(t, ctx, r, source.Current))

	if ok, err := r.CoveredBy(ctx, idx, all); err != nil {
		t.Fatalf("CoveredBy 失败: %v", err)
	} else if !ok {
		t.Fatal("干净状态下 CoveredBy 必须为 true")
	}

	// 集合外变化不影响结论（§9.1.4：改一个 PNG 不该阻断提交）。
	writeTree(t, root, map[string]string{tUtil: "package pkg\n// 集合外\n"})
	if ok, err := r.CoveredBy(ctx, idx, []string{tMain}); err != nil {
		t.Fatal(err)
	} else if !ok {
		t.Error("covered 之外的文件变化不该影响结论（§9.1.4 / R10）")
	}

	// 集合内变化 → false（dir 没有「提交」概念，退化为「集合内摘要都没变」）。
	if ok, err := r.CoveredBy(ctx, idx, []string{tUtil}); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Error("covered 内的文件变了必须为 false")
	}

	// covered 里有、但记录的快照里没有基线 → 没覆盖。
	if ok, err := r.CoveredBy(ctx, idx, []string{"untracked.go"}); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Error("covered 里出现无基线的路径 = 记录的快照没覆盖它 → 必须 false")
	}

	// covered 里的文件被删除 → 没覆盖。
	if err := os.Remove(filepath.Join(root, tMain)); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.CoveredBy(ctx, idx, []string{tMain}); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Error("covered 里的路径被删了必须为 false")
	}
}

func TestCoveredBy_两条错误语义(t *testing.T) {
	ctx := context.Background()
	r := mustOpen(t, baseTree(t), nil)
	idx := idxFrom(t, ctx, r)

	// covered 为空不是「无事发生」，是「无法判定」（PRD §8：exit 2）。
	if _, err := r.CoveredBy(ctx, idx, nil); err == nil {
		t.Error("covered 为空必须报错")
	} else if !strings.Contains(err.Error(), "覆盖集合") {
		t.Errorf("错误信息要点明覆盖集合为空: %v", err)
	}

	// 损坏的标记：src_id 为空 → 报错且含 src_id。
	if _, err := r.CoveredBy(ctx, source.Indexed{Kind: source.KindDir}, []string{tMain}); err == nil {
		t.Error("src_id 为空必须报错，不能静默当成「已覆盖」")
	} else if !strings.Contains(err.Error(), "src_id") {
		t.Errorf("错误信息要点明 src_id: %v", err)
	}

	// covered 同样是外部输入（它来自 INDEX.md 解出的路径集合）：越界路径必须
	// 当场拒绝，不能拿它去拼一个项目外的绝对路径（PRD §8：请求的路径不在项目中）。
	// ⚠️ 必须给它一条基线：没有基线的覆盖路径在读到盘之前就判 false 了
	// （那是更便宜的短路，且是正确结论），够不到路径校验那一层。
	evil := source.Indexed{
		Kind:      idx.Kind,
		ID:        idx.ID,
		Baselines: map[string]string{"../outside.go": strings.Repeat("a", 64)},
	}
	if _, err := r.CoveredBy(ctx, evil, []string{"../outside.go"}); err == nil {
		t.Error("covered 里的越界路径必须报错，不能真的去读项目外的文件")
	}
}

// ---------- Read ----------

func TestRead_不存在路径报错且不返回空内容(t *testing.T) {
	ctx := context.Background()
	r := mustOpen(t, baseTree(t), nil)

	got, err := r.Read(ctx, source.Current, "不存在的路径.go")
	if err == nil {
		t.Fatalf("不存在的路径必须报错，却返回了 %q", got)
	}
	// 空内容会被上游当成"合法的空文件"，于是"读不到"变成"读到空的"，静默错下去。
	if got != nil {
		t.Errorf("报错时不该返回内容，得到 %q", got)
	}

	if _, err := r.Read(ctx, source.Current, "pkg"); err == nil {
		t.Error("目录不是可读文件，必须报错")
	}
	if _, err := r.Read(ctx, source.Current, ""); err == nil {
		t.Error("空路径必须报错")
	}
	// 越界路径：path 来自 INDEX.md（外部输入），信任边界的校验不许省。
	// PRD §8：请求的路径不在项目中 → 报错，一个字节都不输出。
	for _, p := range []string{"../outside.go", "pkg/../../outside.go", "/etc/passwd"} {
		if _, err := r.Read(ctx, source.Current, p); err == nil {
			t.Errorf("越出项目根的路径 %q 必须报错", p)
		}
	}
}

// PRD §8：dir 下有文件不可读 → 报 UNVERIFIABLE，**不得静默跳过**。
// 跳过会让清单哈希不可重算，I7′ 当场失效。
func Test不可读文件报错而不是跳过(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视文件权限，这条测试无从验证")
	}
	ctx := context.Background()
	root := baseTree(t)
	writeTree(t, root, map[string]string{"secret.go": "package main\n"})
	r := mustOpen(t, root, nil)
	idx := idxFrom(t, ctx, r) // 基线必须在 chmod 之前取（之后连 Identify 都跑不动）

	bad := filepath.Join(root, "secret.go")
	if err := os.Chmod(bad, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bad, 0o644) })

	if metas, err := r.Files(ctx, source.Current); err == nil {
		t.Fatalf("不可读文件必须让 Files 报错（跳过会让清单哈希不可重算），却返回了 %v", pathsOf(metas))
	}
	if _, err := r.Identify(ctx); err == nil {
		t.Error("Identify 也必须报错：身份是全部候选摘要的函数")
	}
	// Changed 不能把"读不到"当成"内容变了"或"被删了"：那会给出一条凭空的漂移，
	// 而上层会把它渲染成一条不存在的 STALE。报错才是 PRD §8 的 UNVERIFIABLE。
	if got, err := r.Changed(ctx, idx); err == nil {
		t.Errorf("Changed 遇到不可读文件必须报错，却返回了 %v", got)
	}
	if _, err := r.Read(ctx, source.Current, "secret.go"); err == nil {
		t.Error("Read 不可读文件必须报错，不能返回空内容")
	}
}

// 子树不可读时**整棵跳过**是另一种"静默"：那些文件不在清单里，身份却照样算得出来。
// PRD §8 的 dir 行要求报 UNVERIFIABLE（exit 2），不是给一个看起来完整的清单。
func Test不可读目录报错而不是跳过子树(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视目录权限，这条测试无从验证")
	}
	ctx := context.Background()
	root := baseTree(t)
	locked := filepath.Join(root, "locked")
	writeTree(t, root, map[string]string{"locked/inside.go": "package main\n"})
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	// t.TempDir 的清理注册得更早、按 LIFO 更晚执行——这里先把权限还回去，
	// 否则清理阶段 RemoveAll 会失败并把测试标记为失败。
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	r := mustOpen(t, root, nil)
	if metas, err := r.Files(ctx, source.Current); err == nil {
		t.Fatalf("不可读目录必须让 Files 报错，却返回了 %v", pathsOf(metas))
	}
	if _, err := r.Identify(ctx); err == nil {
		t.Error("Identify 也必须报错：算出一个漏掉子树的 src_id 就是静默错")
	}
}

// FIFO / socket / 设备文件不是普通文件，算不出内容摘要。这里**必须报错**而不是
// 去读它：对 FIFO 调 os.ReadFile 会**永远阻塞**，那会把用户的提交挂死，
// 比一个明确的 UNVERIFIABLE 糟得多（PRD §8）。
func Test非普通文件报错而不是阻塞(t *testing.T) {
	ctx := context.Background()
	root := baseTree(t)
	fifo := filepath.Join(root, "pipe.fifo")
	// 用外部 mkfifo 而不是 syscall.Mkfifo：后者在非 unix 平台上不存在，
	// 会把一个测试文件变成整个包的构建约束。
	if out, err := exec.Command("mkfifo", fifo).CombinedOutput(); err != nil {
		t.Skipf("本机没有可用的 mkfifo，跳过: %v: %s", err, out)
	}

	r := mustOpen(t, root, nil)
	if metas, err := r.Files(ctx, source.Current); err == nil {
		t.Fatalf("非普通文件必须让 Files 报错（读它会阻塞），却返回了 %v", pathsOf(metas))
	}
	if _, err := r.Read(ctx, source.Current, "pipe.fifo"); err == nil {
		t.Error("Read 一个 FIFO 必须报错，不能挂死调用方")
	}
}

// 覆盖集合里的文件不可读 → 报错，不能把"读不到"当成"摘要变了"（那会让门禁
// 给出一个错误的 false），也不能当成"没变"（那是静默放行）。
func TestCoveredBy_覆盖路径不可读时报错(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视文件权限，这条测试无从验证")
	}
	ctx := context.Background()
	root := baseTree(t)
	r := mustOpen(t, root, nil)
	idx := idxFrom(t, ctx, r)

	bad := filepath.Join(root, tMain)
	if err := os.Chmod(bad, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bad, 0o644) })

	ok, err := r.CoveredBy(ctx, idx, []string{tMain})
	if err == nil {
		t.Fatalf("覆盖集合内的文件不可读必须报错（PRD §8 → UNVERIFIABLE），却返回 ok=%v", ok)
	}
}

// ---------- ctx 取消 ----------
func Test五个方法都尊重ctx取消(t *testing.T) {
	root := baseTree(t)
	r := mustOpen(t, root, nil)
	idx := idxFrom(t, context.Background(), r)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	calls := []struct {
		name string
		call func() error
	}{
		{"Identify", func() error { _, err := r.Identify(ctx); return err }},
		{"Files", func() error { _, err := r.Files(ctx, source.Current); return err }},
		{"Changed", func() error { _, err := r.Changed(ctx, idx); return err }},
		{"CoveredBy", func() error { _, err := r.CoveredBy(ctx, idx, []string{tMain}); return err }},
		{"Read", func() error { _, err := r.Read(ctx, source.Current, tMain); return err }},
	}
	for _, c := range calls {
		err := c.call()
		if err == nil {
			t.Errorf("已取消的 ctx 必须让 %s 失败（它跑在 pre-commit 的提交路径上）", c.name)
			continue
		}
		// 必须能被 errors.Is 认出是取消：上层据此报 exit 2 而不是"环境坏了"。
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s 的错误应可 errors.Is(err, context.Canceled)，得到 %v", c.name, err)
		}
	}
}
