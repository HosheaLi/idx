package statcache_test

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/statcache"
)

// ===== 单元：Open / Lookup / Put / Save =====

// 缓存丢了只能变慢，不能变成错误：`Open` 对不存在的文件必须返回**空缓存**。
// （这是 §3.2 末「缓存丢失只会变慢，不会给出错误结论」在 IO 层的落点。）
func TestOpen_不存在的文件返回空缓存(t *testing.T) {
	path := filepath.Join(evalSymlinks(t, t.TempDir()), "stat.tsv")

	c, err := statcache.Open(path, indexfile.KindGit)
	if err != nil {
		t.Fatalf("文件不存在不是错误，得到: %v", err)
	}
	if _, ok := c.Lookup("a.go"); ok {
		t.Error("空缓存里不该有任何记录")
	}
	if c.Unchanged("a.go", 1, 1, "000000000000", time.Now(), time.Nanosecond) {
		t.Error("空缓存必须未命中——否则就是拿一个不存在的记录证明「未变」")
	}
}

// 空路径与未知 kind 是**调用方的错**，必须报错而不是静默用一个没有归属的缓存。
func TestOpen_路径为空或kind未知时报错(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())

	if _, err := statcache.Open("", indexfile.KindGit); err == nil {
		t.Error("空路径必须报错：它会让 Save 写到一个说不清的地方")
	}
	if _, err := statcache.Open(filepath.Join(dir, "stat.tsv"), indexfile.Kind("hg")); err == nil {
		t.Error("未知 src_kind 必须报错：摘要算法随 kind 变，猜错了比对就没有意义")
	}
}

// 读取失败（不是「文件不存在」）必须上抛：那是权限/磁盘问题，
// 静默当成空缓存会把用户的环境故障伪装成「只是慢一点」。
func TestOpen_读取错误必须上抛(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir()) // 目录：ReadFile 必然失败，且不是 ErrNotExist
	if _, err := statcache.Open(dir, indexfile.KindGit); err == nil {
		t.Error("把目录当缓存文件读必须报错")
	}
}

// 畸形的行（列数不对 / 数字解析失败）→ **跳过该行、不报错**（§3.2.1）：
// 缓存损坏只能变慢，不能改变结论；为一行垃圾让整个命令失败是反过来的。
func TestOpen_畸形行跳过(t *testing.T) {
	path := filepath.Join(evalSymlinks(t, t.TempDir()), "stat.tsv")
	content := strings.Join([]string{
		"", // 空行
		"只有一段",
		"摘要\t不是数字\t1\tb.go",
		"摘要\t1\t不是数字\tc.go",
		"\t1\t2\td.go",     // 摘要为空
		"摘要\t1\t2\t",       // 路径为空
		"好的\t12\t34\te.go", // 唯一合法行
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := statcache.Open(path, indexfile.KindGit)
	if err != nil {
		t.Fatalf("畸形行不该让 Open 失败: %v", err)
	}
	got, ok := c.Lookup("e.go")
	if !ok {
		t.Fatal("合法行必须被读进来")
	}
	if got != (statcache.Record{Path: "e.go", Digest: "好的", Size: 12, MTime: 34}) {
		t.Errorf("解析结果不对: %+v", got)
	}
	// 畸形行对应的路径必须**不存在**于缓存里（= 下次走哈希），而不是带着垃圾值进来。
	for _, absent := range []string{"b.go", "c.go", "d.go"} {
		if r, ok := c.Lookup(absent); ok {
			t.Errorf("畸形行 %s 不该被读进来，却得到 %+v", absent, r)
		}
	}
}

// Save 必须**自己建父目录**：首次跑 `idx status --worktree` 时
// `<git-dir>/idx/` 还不存在（M1 没有任何写入路径），不建目录就会
// `no such file or directory`——而缓存写失败只是变慢，不该变成命令失败。
func TestSave_父目录不存在时自建(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())
	path := filepath.Join(dir, "deep", "nested", "stat.tsv")

	c, err := statcache.Open(path, indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}
	c.Put(statcache.Record{Path: "a.go", Digest: "aa", Size: 1, MTime: 1})
	if err := c.Save(); err != nil {
		t.Fatalf("父目录不存在时 Save 必须自己建目录: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Save 之后文件必须存在: %v", err)
	}
	if want := "aa\t1\t1\ta.go\n"; string(raw) != want {
		t.Errorf("落盘内容不对: 得到 %q 期望 %q", raw, want)
	}
}

// 零值是合法的空缓存：内存上的 Put/Lookup 必须能用（`Save` 会因为没路径而报错）。
func TestCache零值可用(t *testing.T) {
	var c statcache.Cache
	if _, ok := c.Lookup("a.go"); ok {
		t.Error("空缓存不该命中任何路径")
	}
	c.Put(statcache.Record{Path: "a.go", Digest: "aa", Size: 1, MTime: 1})
	if got, ok := c.Lookup("a.go"); !ok || got.Size != 1 {
		t.Errorf("零值缓存上的 Put/Lookup 必须可用: %+v ok=%v", got, ok)
	}
}

// 目录不可写 → Save 返回 error。**不能吞掉**：调用方可以容忍（缓存只影响速度），
// 但"写失败了"与"缓存已是最新"必须能分辨。
func TestSave_目录不可写时报错(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 会绕过目录权限，这条用例只在普通用户下有意义")
	}
	dir := evalSymlinks(t, t.TempDir())
	c, err := statcache.Open(filepath.Join(dir, "stat.tsv"), indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}
	c.Put(statcache.Record{Path: "a.go", Digest: "aa", Size: 1, MTime: 1})
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if err := c.Save(); err == nil {
		t.Error("目录不可写时 Save 必须返回 error")
	}
}

// 落盘格式是冻结的：`<摘要>\t<字节数>\t<mtime 纳秒>\t<路径>`，每行一条、按路径排序。
// 逐字节断言——E2E 与人工排查都依赖这个形状。
func TestSave_格式冻结且按路径排序(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())
	path := filepath.Join(dir, "stat.tsv")
	c, err := statcache.Open(path, indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}

	// 路径里刻意放空格、中文与 **TAB**：格式规定路径是最后一列，
	// 解析必须按「前 3 个 TAB」切分，剩下的原样交给路径。
	c.Put(statcache.Record{Path: "z.go", Digest: "aa", Size: 2, MTime: 30})
	c.Put(statcache.Record{Path: "src/my file.go", Digest: "bb", Size: 3, MTime: 20})
	c.Put(statcache.Record{Path: "src/中\t文.go", Digest: "cc", Size: 4, MTime: 10})
	if err := c.Save(); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 排序是**字节序**（Go 的字符串比较），不是人类语言的字典序：
	// 'm'(0x6D) < 中(0xE4)，所以 `src/my file.go` 排在 `src/中…` 前面。
	want := "bb\t3\t20\tsrc/my file.go\n" +
		"cc\t4\t10\tsrc/中\t文.go\n" +
		"aa\t2\t30\tz.go\n"
	if string(raw) != want {
		t.Errorf("stat.tsv 字节不对:\n得到 %q\n期望 %q", raw, want)
	}

	// 磁盘往返：路径含 TAB 与中文也要能读回来。
	reopened, err := statcache.Open(path, indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []statcache.Record{
		{Path: "z.go", Digest: "aa", Size: 2, MTime: 30},
		{Path: "src/my file.go", Digest: "bb", Size: 3, MTime: 20},
		{Path: "src/中\t文.go", Digest: "cc", Size: 4, MTime: 10},
	} {
		if got, ok := reopened.Lookup(want.Path); !ok || got != want {
			t.Errorf("往返后记录不一致: 得到 %+v ok=%v，期望 %+v", got, ok, want)
		}
	}
}

// Save 必须**原子替换**（tmp + rename）：任何时刻读 stat.tsv 都不该读到半截内容。
// 这里能直接断言的是没有残留 tmp 文件、且重复 Save 覆盖旧内容。
func TestSave_原子替换不留tmp(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())
	path := filepath.Join(dir, "stat.tsv")
	c, err := statcache.Open(path, indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}
	c.Put(statcache.Record{Path: "a.go", Digest: "aa", Size: 1, MTime: 1})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	c.Put(statcache.Record{Path: "b.go", Digest: "bb", Size: 2, MTime: 2})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"stat.tsv"}) {
		t.Errorf("Save 之后目录里只该有 stat.tsv（tmp 必须被 rename 掉），得到 %v", names)
	}

	raw, _ := os.ReadFile(path)
	if want := "aa\t1\t1\ta.go\nbb\t2\t2\tb.go\n"; string(raw) != want {
		t.Errorf("第二次 Save 必须整体替换:\n得到 %q\n期望 %q", raw, want)
	}
}

// Save 的失败路径也要有断言：吞掉 error 会让「缓存没落盘」永远隐性，
// 而它恰好是「只变慢」这个承诺能否兑现的地方。
func TestSave_失败路径(t *testing.T) {
	// ① 零值 Cache 没有路径：写不出任何东西，必须报错。
	var zero statcache.Cache
	if err := zero.Save(); err == nil {
		t.Error("零值缓存没有路径，Save 必须报错")
	}

	// ② 父目录的位置是一个**文件**：MkdirAll 失败 → 报错。
	// 顺序是承重的：Open 时父目录还不存在（空缓存），之后才把它变成文件。
	dir := evalSymlinks(t, t.TempDir())
	parent := filepath.Join(dir, "sub")
	c, err := statcache.Open(filepath.Join(parent, "stat.tsv"), indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}
	c.Put(statcache.Record{Path: "a.go", Digest: "aa", Size: 1, MTime: 1})
	if err := os.WriteFile(parent, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err == nil {
		t.Error("父路径不是目录，Save 必须报错")
	}

	// ③ rename 的目标位置是一个**目录**：tmp 写成功、rename 失败 → 报错。
	// 顺序是承重的：Open 时路径还不存在（空缓存），之后才把它变成目录。
	target := filepath.Join(dir, "as-dir")
	c2, err := statcache.Open(target, indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	c2.Put(statcache.Record{Path: "a.go", Digest: "aa", Size: 1, MTime: 1})
	if err := c2.Save(); err == nil {
		t.Error("目标是一个目录时 rename 必须失败并上抛")
	}
}

// ===== 单元：Unchanged 的四项全等 + racy 规则 =====

// 「命中」的完整定义（§3.2.1）：路径键相同 ∧ size 相同 ∧ mtime 相同
// ∧ 缓存摘要 == 基线 ∧ 记录的 mtime 不在 racy 窗口内。缺一项都必须返回 false。
func TestUnchanged_四项全等逐项证伪(t *testing.T) {
	baseline := "8f4b2c1d9e0a"
	cached := "8f4b2c1d9e0a1234567890abcdef1234567890ab" // git 下缓存存**完整 40 位**
	old := int64(1_000_000_000)                          // 远早于 now，不在 racy 窗口内
	now := time.Unix(1_700_000_000, 0)
	gran := time.Second

	newCache := func(r statcache.Record) *statcache.Cache {
		c, err := statcache.Open(filepath.Join(evalSymlinks(t, t.TempDir()), "stat.tsv"), indexfile.KindGit)
		if err != nil {
			t.Fatal(err)
		}
		c.Put(r)
		return c
	}
	full := statcache.Record{Path: "a.go", Digest: cached, Size: 42, MTime: old}

	if !newCache(full).Unchanged("a.go", 42, old, baseline, now, gran) {
		t.Fatal("四项全等且不在 racy 窗口内必须命中")
	}

	for _, tc := range []struct {
		name     string
		cache    statcache.Record
		path     string
		size     int64
		mtime    int64
		baseline string
	}{
		{"路径键不同", full, "b.go", 42, old, baseline},
		{"size 不同", full, "a.go", 43, old, baseline},
		{"mtime 不同", full, "a.go", 42, old + 1, baseline},
		{"摘要不同", statcache.Record{Path: "a.go", Digest: "ffffffffffff0000000000000000000000000000", Size: 42, MTime: old}, "a.go", 42, old, baseline},
		{"基线缺失（摘要非法）", full, "a.go", 42, old, ""},
	} {
		if newCache(tc.cache).Unchanged(tc.path, tc.size, tc.mtime, tc.baseline, now, gran) {
			t.Errorf("%s：必须返回 false（= 重新哈希）", tc.name)
		}
	}
}

// 摘要比对的口径（Lead 钉住的边界）：缓存在 git 下存**完整 40 位 blob sha1**
// （与 ls-tree 同源，§3.2 末），而 INDEX.md 的基线是**前 12 位**（D8）。
// 所以比对是「缓存摘要的前 len(baseline) 位 == baseline」。
func TestUnchanged_摘要按基线长度前缀比对(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())
	open := func(digest string) *statcache.Cache {
		c, err := statcache.Open(filepath.Join(dir, "stat.tsv"), indexfile.KindGit)
		if err != nil {
			t.Fatal(err)
		}
		c.Put(statcache.Record{Path: "a.go", Digest: digest, Size: 7, MTime: 5})
		return c
	}
	now, gran := time.Unix(1_700_000_000, 0), time.Second

	// 全 40 位 vs 12 位基线 → 命中。
	if !open("8f4b2c1d9e0a00112233445566778899aabbccdd").Unchanged("a.go", 7, 5, "8f4b2c1d9e0a", now, gran) {
		t.Error("缓存存 40 位、基线 12 位时必须命中——否则缓存永远失效")
	}
	// 前 12 位里改一个字符 → 未命中（这就是「缓存被写坏」的最小形态）。
	if open("8f4b2c1d9e0b00112233445566778899aabbccdd").Unchanged("a.go", 7, 5, "8f4b2c1d9e0a", now, gran) {
		t.Error("缓存摘要前 12 位不符必须未命中")
	}
	// 基线比缓存长（形态不对）→ 不猜，未命中。
	if open("8f4b").Unchanged("a.go", 7, 5, "8f4b2c1d9e0a", now, gran) {
		t.Error("基线比缓存摘要长时必须未命中")
	}
	// 全 40 位基线（调用方给了全量）→ 逐位相等也算命中。
	if !open("8f4b2c1d9e0a00112233445566778899aabbccdd").Unchanged("a.go", 7, 5,
		"8f4b2c1d9e0a00112233445566778899aabbccdd", now, gran) {
		t.Error("基线给全量摘要时也必须命中")
	}
}

// racy 规则（§3.2.1）：**记录的 mtime ≥（缓存写入时刻 − 粒度）→ 可疑，重新哈希**。
// 不加这一条，同尺寸 + 同 mtime 内改两次会走「四项全等」分支报 CLEAN，而文件是脏的。
func TestUnchanged_racy窗口内必须重新哈希(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())
	open := func(mtime int64) *statcache.Cache {
		c, err := statcache.Open(filepath.Join(dir, "stat.tsv"), indexfile.KindGit)
		if err != nil {
			t.Fatal(err)
		}
		c.Put(statcache.Record{Path: "a.go", Digest: "8f4b2c1d9e0a00112233445566778899aabbccdd", Size: 7, MTime: mtime})
		return c
	}
	const baseline = "8f4b2c1d9e0a"
	now := time.Unix(1_700_000_000, 0)
	gran := time.Second

	// 记录的 mtime 正好是写入时刻 → 在窗口内（这正是 `git clone` 之后的状态：
	// 工作区 mtime == .git/index mtime，git 因此判定 racy）。
	if open(now.UnixNano()).Unchanged("a.go", 7, now.UnixNano(), baseline, now, gran) {
		t.Error("mtime == 写入时刻必须在 racy 窗口内 → 返回 false")
	}
	// 窗口边界：now − 粒度 本身也算可疑（`>=`）。
	edge := now.Add(-gran).UnixNano()
	if open(edge).Unchanged("a.go", 7, edge, baseline, now, gran) {
		t.Error("mtime == now − 粒度 是窗口边界，必须视为可疑")
	}
	// 比窗口早 1ns → 可信，命中。
	outside := now.Add(-gran).UnixNano() - 1
	if !open(outside).Unchanged("a.go", 7, outside, baseline, now, gran) {
		t.Error("mtime 在窗口之外必须命中")
	}
	// 粒度为 0 或负 = 探测失败/调用方没给 → **失败关闭**（宁可多哈希，不可漏报）。
	if open(outside).Unchanged("a.go", 7, outside, baseline, now, 0) {
		t.Error("粒度为 0 无法定义 racy 窗口，必须保守地重新哈希")
	}
}

// ===== 单元：FileSystemMTimeGranularity =====

// 粒度探测的正确性用**它自己的可观测后果**验证：差一个粒度能推动 mtime，
// 差十分之一个粒度（若还能表示）推不动。
func TestFileSystemMTimeGranularity(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())
	g, err := statcache.FileSystemMTimeGranularity(dir)
	if err != nil {
		t.Fatalf("探测失败: %v", err)
	}
	if g <= 0 || g > 4*time.Second {
		t.Fatalf("粒度 %v 不在合理范围（0, 4s]", g)
	}

	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Unix(1_600_000_000, 0)
	chtimes(t, a, base)
	chtimes(t, b, base.Add(g))
	if !mtimeOf(t, b).After(mtimeOf(t, a)) {
		t.Errorf("差一个粒度（%v）必须推动 mtime", g)
	}
	if g > 1 {
		chtimes(t, a, base)
		chtimes(t, b, base.Add(g/10))
		if mtimeOf(t, b).After(mtimeOf(t, a)) {
			t.Errorf("差十分之一个粒度（%v）不该推动 mtime", g/10)
		}
	}

	if _, err := statcache.FileSystemMTimeGranularity(filepath.Join(dir, "不存在")); err == nil {
		t.Error("目录不存在必须报错")
	}
	file := filepath.Join(dir, "a")
	if _, err := statcache.FileSystemMTimeGranularity(file); err == nil {
		t.Error("传入的路径是文件时必须报错（建不了临时文件）")
	}
}

// ===== 单元：Hash =====

// **git 形态必须与 ls-tree 同源**：`sha1("blob <len>\x00" + 内容)`。
// 这条是与 §3.2.1 那句「缓存摘要 == 基线只有缓存也存 blob sha1 时才成立」
// 直接绑定的——差一个字节，缓存就永远不命中（或更糟：拿两种算法互比）。
//
// 对照物是 git 自己的输出，**逐字符比较，截断前**。
func TestHash_git与lsTree同源(t *testing.T) {
	root := newGitRepo(t, map[string]string{
		"a.go":     "package a\n",
		"dir/b.go": "package b\n\n// 中文内容\n",
		"empty.go": "",
	})
	// 符号链接：git 的 blob 存的是**链接目标本身**，Hash 必须同源。
	if err := os.Symlink("a.go", filepath.Join(root, "link.go")); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "-A")
	gitCommit(t, root, "语料")

	want := lsTreeDigests(t, root)
	// 语料：a.go / dir/b.go / empty.go（空文件）+ link.go（符号链接），共 4 条。
	if len(want) != 4 {
		t.Fatalf("语料应有 4 个条目（含符号链接与空文件），得到 %d: %v", len(want), want)
	}
	if _, ok := want["link.go"]; !ok {
		t.Fatal("符号链接没进语料：这条测试就测不到 blob 语义")
	}
	for path, digest := range want {
		got, err := statcache.Hash(filepath.Join(root, filepath.FromSlash(path)), indexfile.KindGit)
		if err != nil {
			t.Errorf("Hash(%s) 失败: %v", path, err)
			continue
		}
		if got != digest {
			t.Errorf("Hash(%s) = %s，ls-tree 说 %s（必须逐字符相同；截断是比对方的事）", path, got, digest)
		}
	}
}

// dir / svn 用内容 sha256（§3.0）。对照物是测试里独立算出的 sha256。
func TestHash_dir与svn用sha256(t *testing.T) {
	path := filepath.Join(evalSymlinks(t, t.TempDir()), "f.txt")
	content := "内容 with ASCII and 中文\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(content))
	want := hex.EncodeToString(sum[:])

	for _, kind := range []indexfile.Kind{indexfile.KindDir, indexfile.KindSVN} {
		got, err := statcache.Hash(path, kind)
		if err != nil {
			t.Fatalf("Hash(%s) 失败: %v", kind, err)
		}
		if got != want {
			t.Errorf("Hash(%s) = %s，期望 sha256 %s", kind, got, want)
		}
	}
	if _, err := statcache.Hash(path, indexfile.Kind("hg")); err == nil {
		t.Error("未知 kind 必须报错")
	}
}

// Hash 读不到内容必须报错，**不能返回一个「像摘要」的东西**。
func TestHash_读不到时报错(t *testing.T) {
	dir := evalSymlinks(t, t.TempDir())
	if _, err := statcache.Hash(filepath.Join(dir, "不存在.go"), indexfile.KindGit); err == nil {
		t.Error("文件不存在必须报错")
	}
	if _, err := statcache.Hash(dir, indexfile.KindGit); err == nil {
		t.Error("传入目录必须报错（读不出内容）")
	}
	if _, err := statcache.Hash(dir, indexfile.KindDir); err == nil {
		t.Error("dir 语义下传入目录同样必须报错")
	}

	// 符号链接在**所有 backend** 下都是 blob 语义（与 dirsrc/svnsrc 的 digestOf 同源）：
	// 摘要的是链接目标字符串，不是目标文件内容；悬挂链接也能算出摘要（Readlink 成功）。
	link := filepath.Join(dir, "link.go")
	if err := os.Symlink("不存在.go", link); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []indexfile.Kind{indexfile.KindDir, indexfile.KindSVN, indexfile.KindGit} {
		got, err := statcache.Hash(link, kind)
		if err != nil {
			t.Errorf("Hash(%s, 悬挂符号链接) 失败: %v", kind, err)
			continue
		}
		target, _ := os.Readlink(link)
		var want string
		if kind == indexfile.KindGit {
			// git：blob sha1 与 ls-tree 同源，头部同样要算进摘要。
			h := sha1.New()
			fmt.Fprintf(h, "blob %d\x00", len(target))
			h.Write([]byte(target))
			want = hex.EncodeToString(h.Sum(nil))
		} else {
			sum := sha256.Sum256([]byte(target))
			want = hex.EncodeToString(sum[:])
		}
		if got != want {
			t.Errorf("Hash(%s, 悬挂符号链接) = %s，期望链接目标 %q 的摘要 %s", kind, got, target, want)
		}
	}
}
