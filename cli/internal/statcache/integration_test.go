package statcache_test

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/statcache"
)

// 本文件是**集成**部分：真 git 仓库、`file://` 克隆、磁盘上的 stat.tsv。
// 夹具纪律照 TESTING §4.1（EvalSymlinks + file:// + 每个测试自建仓库）。

// ===== 集成：clone 态仓库的 racy 冷路径 =====

// 夹具纪律（TESTING §4.1）：临时路径必须 EvalSymlinks，克隆必须 `file://`
// ——`--local`（默认本地克隆）会硬链全部对象，含不可达对象，缺陷会隐形。
//
// 场景是 §3.2 的原始动机：`git clone` 之后工作区 mtime 与新写入的 index 同刻，
// git 自己判定为 racy（447ms）。这里验证自建缓存的两条路径结论一致：
//
//	冷（未命中）→ 必须重新哈希 → 与 INDEX.md 基线一致
//	热（命中）  → 跳过哈希   → 结论仍来自基线
//
// 同时钉住 racy 规则在**真 clone 态夹具**上的行为：记录的 mtime 落在窗口内时，
// 即使四项全等也必须重新哈希。
func TestRacy冷路径_clone态两条路径结论一致(t *testing.T) {
	src := newGitRepo(t, map[string]string{
		"a.go":     "package a\n",
		"dir/b.go": "package b\n",
		"dir/c.go": "package c\n\n// 多一点内容\n",
	})
	root := gitClone(t, src) // 真正的 clone：工作区 mtime == index mtime 的那一类

	baselines := lsTreeDigests(t, root)
	gran := mustGranularity(t, root)

	cachePath := filepath.Join(evalSymlinks(t, t.TempDir()), "stat.tsv")
	cache, err := statcache.Open(cachePath, indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}

	type entry struct {
		path  string
		size  int64
		mtime int64
	}
	var entries []entry
	now := time.Now()

	for path, full := range baselines {
		abs := filepath.Join(root, filepath.FromSlash(path))
		info, err := os.Lstat(abs)
		if err != nil {
			t.Fatal(err)
		}
		size, mtime := info.Size(), info.ModTime().UnixNano()
		base12 := full[:12]

		// 冷路径：空缓存 → 未命中 → 重新哈希。
		if cache.Unchanged(path, size, mtime, base12, now, gran) {
			t.Fatalf("空缓存上 %s 不该命中", path)
		}
		digest, err := statcache.Hash(abs, indexfile.KindGit)
		if err != nil {
			t.Fatal(err)
		}
		if digest != full {
			t.Fatalf("冷路径的结论必须与基线一致: Hash=%s 基线=%s", digest, full)
		}
		cache.Put(statcache.Record{Path: path, Digest: digest, Size: size, MTime: mtime})
		entries = append(entries, entry{path, size, mtime})
	}
	if err := cache.Save(); err != nil {
		t.Fatal(err)
	}

	// 从磁盘重开：热路径走的是真正落盘的那份缓存。
	reopened, err := statcache.Open(cachePath, indexfile.KindGit)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, ok := reopened.Lookup(e.path); !ok {
			t.Fatalf("落盘往返后 %s 丢了", e.path)
		}
	}

	for _, e := range entries {
		base12 := baselines[e.path][:12]

		// racy：把「缓存写入时刻」设成文件自己的 mtime（clone 后立即建缓存的形态）
		// → 四项全等但仍在窗口内，必须重新哈希。
		racyNow := time.Unix(0, e.mtime)
		if reopened.Unchanged(e.path, e.size, e.mtime, base12, racyNow, gran) {
			t.Errorf("%s：记录的 mtime 在 racy 窗口内，必须重新哈希", e.path)
		}
		if d, err := statcache.Hash(filepath.Join(root, filepath.FromSlash(e.path)), indexfile.KindGit); err != nil {
			t.Fatal(err)
		} else if d != baselines[e.path] {
			t.Errorf("%s：重新哈希的结论必须与基线一致", e.path)
		}

		// 生产中的 now 就在克隆后不久：可能命中（本机 1ns 粒度），也可能因 racy
		// 重新哈希（粗粒度文件系统）。**两种都必须与基线结论一致**。
		if reopened.Unchanged(e.path, e.size, e.mtime, base12, time.Now(), gran) {
			continue // 命中：跳过哈希，结论直接取基线
		}
		if d, err := statcache.Hash(filepath.Join(root, filepath.FromSlash(e.path)), indexfile.KindGit); err != nil {
			t.Fatal(err)
		} else if d != baselines[e.path] {
			t.Errorf("%s：racy 重哈希后结论仍必须是基线", e.path)
		}

		// 缓存写入之后时间又走过一个粒度（+1ns 走出边界）→ 必须命中 = 跳过哈希。
		later := time.Unix(0, e.mtime).Add(gran + 1)
		if !reopened.Unchanged(e.path, e.size, e.mtime, base12, later, gran) {
			t.Errorf("%s：出了 racy 窗口必须命中（缓存的价值就在这里）", e.path)
		}
	}
}

// ===== 集成：缓存被写坏只能变慢，不能改变结论 =====

// §3.2.1 的原型实测：把缓存摘要改成全 0，字面实现会报 `stale=6616`。
// 正确行为是：Unchanged 返回 false → 全部重新哈希 → 结论仍以 INDEX.md 基线为准。
func Test缓存损坏只能变慢不改变结论(t *testing.T) {
	root := newGitRepo(t, map[string]string{
		"a.go":     "package a\n",
		"dir/b.go": "package b\n",
	})
	baselines := lsTreeDigests(t, root)
	gran := mustGranularity(t, root)

	cachePath := filepath.Join(evalSymlinks(t, t.TempDir()), "stat.tsv")
	build := func() *statcache.Cache {
		c, err := statcache.Open(cachePath, indexfile.KindGit)
		if err != nil {
			t.Fatal(err)
		}
		for path, full := range baselines {
			info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
			if err != nil {
				t.Fatal(err)
			}
			c.Put(statcache.Record{Path: path, Digest: full, Size: info.Size(), MTime: info.ModTime().UnixNano()})
		}
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
		return c
	}
	healthy := build()

	// 「缓存写入之后又过了一个粒度」的时刻：四项全等在这里**必须命中**，
	// 这样才能证明下面的失败只来自被动过的摘要。
	outside := func(path string) time.Time {
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		return time.Unix(0, info.ModTime().UnixNano()).Add(gran + 1)
	}
	for path := range baselines {
		info, _ := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
		if !healthy.Unchanged(path, info.Size(), info.ModTime().UnixNano(), baselines[path][:12], outside(path), gran) {
			t.Fatalf("健康缓存上 %s 必须命中（否则下面的断言证明不了任何事）", path)
		}
	}

	// 篡改：把摘要改成全 0，其余字段一字不动。
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	for i, line := range lines {
		parts := strings.SplitN(line, "\t", 4)
		if len(parts) != 4 {
			t.Fatalf("cache 行不是 4 列: %q", line)
		}
		parts[0] = strings.Repeat("0", 40)
		lines[i] = strings.Join(parts, "\t")
	}
	if err := os.WriteFile(cachePath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	damaged, err := statcache.Open(cachePath, indexfile.KindGit)
	if err != nil {
		t.Fatalf("损坏的缓存不该让 Open 失败: %v", err)
	}
	for path := range baselines {
		info, _ := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
		size, mtime := info.Size(), info.ModTime().UnixNano()

		// ① 摘要对不上 → 必须重新哈希（不能拿缓存摘要去证明「未变」）。
		if damaged.Unchanged(path, size, mtime, baselines[path][:12], outside(path), gran) {
			t.Errorf("%s：缓存摘要是全 0，绝不允许命中——那就是拿损坏的缓存证明未变", path)
		}
		// ② 重新哈希后的结论仍以基线为准 → 与缓存健康时**完全一致**。
		digest, err := statcache.Hash(filepath.Join(root, filepath.FromSlash(path)), indexfile.KindGit)
		if err != nil {
			t.Fatal(err)
		}
		if digest != baselines[path] {
			t.Errorf("%s：重新哈希必须与基线一致，得到 %s != %s", path, digest, baselines[path])
		}
	}
}

// ===== 夹具 =====

// newGitRepo 建一个临时 git 仓库并提交给定语料，返回**物理路径**。
func newGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := evalSymlinks(t, t.TempDir())
	git(t, "", "init", "-q", "-b", "main", root)
	// 与实现所需的值**相反**：夹具有意暴露路径转义的坑（TESTING §4.1）。
	git(t, root, "config", "core.quotepath", "true")
	for rel, content := range files {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, root, "add", "-A")
	gitCommit(t, root, "语料")
	return root
}

// gitClone 用 `file://` 克隆出一个**独立副本**。
//
// ⚠️ 绝不用默认的本地路径克隆（= `--local`）：它硬链源仓库的全部对象，
// 于是「存了不可达 oid」这类缺陷在测试里完全看不见（TESTING §4.1 实测教训）。
func gitClone(t *testing.T, src string) string {
	t.Helper()
	dst := filepath.Join(evalSymlinks(t, t.TempDir()), "clone")
	git(t, "", "clone", "-q", (&url.URL{Scheme: "file", Path: src}).String(), dst)
	return dst
}

// lsTreeDigests 用 git 自己的输出做**独立事实源**：路径 → 完整 blob sha1。
// 带 `-l` 与实现侧 `Files()` 的调用形态一致（第 4 列是体积，摘要仍是第 3 列）。
func lsTreeDigests(t *testing.T, root string) map[string]string {
	t.Helper()
	out := git(t, root, "ls-tree", "-r", "-l", "-z", "HEAD")
	digests := map[string]string{}
	for _, line := range strings.Split(strings.TrimRight(out, "\x00"), "\x00") {
		if line == "" {
			continue
		}
		meta, path, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("ls-tree 输出缺少 TAB: %q", line)
		}
		fields := strings.Fields(meta)
		if len(fields) != 4 {
			t.Fatalf("ls-tree 字段数不是 4: %q", line)
		}
		digests[path] = fields[2]
	}
	return digests
}

func mustGranularity(t *testing.T, dir string) time.Duration {
	t.Helper()
	g, err := statcache.FileSystemMTimeGranularity(dir)
	if err != nil {
		t.Fatalf("探测 mtime 粒度失败: %v", err)
	}
	return g
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := args
	if dir != "" {
		full = append([]string{"-C", dir}, args...)
	}
	cmd := exec.Command("git", full...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 失败: %v\n%s", args, err, out)
	}
	return string(out)
}

// 身份信息全部走 -c：不改也不依赖跑测试那台机器的全局 git 配置。
func gitCommit(t *testing.T, root, msg string) {
	t.Helper()
	git(t, root,
		"-c", "user.name=idx-test",
		"-c", "user.email=idx-test@example.invalid",
		"-c", "commit.gpgsign=false",
		"commit", "-q", "--no-verify", "-m", msg)
}

func chtimes(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatalf("Chtimes(%s) 失败: %v", path, err)
	}
}

func mtimeOf(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func evalSymlinks(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("解析符号链接失败 %s: %v", path, err)
	}
	return resolved
}
