// Package statcache 是**只用于证伪**的自建 stat 缓存（ARCHITECTURE §3.2 / §3.2.1）。
//
// 它存在的理由是一个实测出来的缺陷：`git clone` / `git checkout` 之后工作区 mtime
// 与 `.git/index` mtime 同刻，git 判定为 **racy**，于是每次 `git diff` 都要重算内容
// 哈希，且不写 `.git/index` 就永不自愈（6,616 文件 17.9ms → 64.7ms；16,566 文件
// 34.0ms → 447.3ms）。`idx` 不改 `.git/index`（只读），而是自己维护
// `<状态目录>/stat.tsv`：热 122ms / 冷 324ms（§3.2 的端到端实测）。
//
// **两条不能违反的性质**：
//
//  1. 缓存只用于**证伪**（跳过哈希），不用于证明。比对的依据永远是 `INDEX.md` 的
//     基线摘要（`Unchanged` 的 `baseline` 参数）；缓存丢了、坏了，结论不变，只是变慢。
//  2. 「命中」是四项全等 **加上** racy 窗口之外，缺一项都返回 false（= 重新哈希）。
//     少一项的后果不是"快一点"，而是一次静默的错误 CLEAN。
//
// 摘要算法随 src_kind 变（§3.2 末）：git 存 **blob sha1**（与 `ls-tree` 同源），
// svn/dir 存内容 sha256。两者不能混着比，所以 `Open` 会拒绝不认识的 kind。
package statcache

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HosheaLi/idx/internal/indexfile"
)

// Record 是 stat.tsv 的一行。
type Record struct {
	// Path 相对项目根，`/` 分隔。它是缓存的键。
	Path string

	// Digest 内容摘要，算法随 src_kind：git = 完整 40 位 blob sha1（与 ls-tree 同源），
	// dir/svn = sha256。**不截断**——截断是比对方（INDEX.md 的 12 位基线）的事，
	// 存在这里的值保持"与 git 输出逐字符可比"。
	Digest string

	// Size 字节数。
	Size int64

	// MTime 修改时间，**纳秒**（`os.FileInfo.ModTime().UnixNano()`）。
	MTime int64
}

// Cache 是一份 stat 缓存。
//
// 零值是合法的（空缓存、没有路径，`Save` 会报错）——调用方应当用 Open 构造它。
type Cache struct {
	// path 是这个缓存落盘的位置（`<状态目录>/stat.tsv`）。
	path string

	// records 以路径为键。
	records map[string]Record
}

// Open 读 path 处的缓存。**文件不存在 = 空缓存，不是错误**（§3.2 末：
// 缓存丢失只损失速度，不损失正确性）。
//
// 不认识的 src_kind 必须报错：摘要算法随 kind 变，用错了 kind 的缓存去比对，
// 得到的是"永远不命中"（还算安全）还是"两种算法互比"（不安全）取决于运气。
func Open(path string, kind indexfile.Kind) (*Cache, error) {
	if path == "" {
		return nil, errors.New("stat 缓存的路径为空：没有路径就没有归属，也落不了盘")
	}
	switch kind {
	case indexfile.KindGit, indexfile.KindSVN, indexfile.KindDir:
	default:
		return nil, fmt.Errorf("stat 缓存的 src_kind %q 无法识别", kind)
	}

	c := &Cache{path: path, records: map[string]Record{}}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return c, nil
		}
		// 权限 / 磁盘 / 把目录当文件读：这是环境问题，必须上抛。
		// 静默当成空缓存会把用户的故障伪装成"只是慢一点"。
		return nil, fmt.Errorf("读 stat 缓存 %s 失败: %w", path, err)
	}
	c.load(string(raw))
	return c, nil
}

// load 解析 TSV 内容。**畸形的行一律跳过、不报错**：缓存损坏只能变慢，
// 不能改变结论，更不能让命令失败（§3.2.1）。跳过的那条路径下次走哈希，结论不变。
func (c *Cache) load(text string) {
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		// 格式是 `<摘要>\t<字节数>\t<mtime>\t<路径>`，路径在**最后一列**，
		// 所以只切前 3 个 TAB——路径里允许出现 TAB（只切 4 段就把它保住了）。
		// 路径里若含换行符，这一行会被拆成两段垃圾行而跳过：代价是那条路径
		// 永远走哈希（只变慢），这正是这条"跳过"规则要的兜底。
		parts := strings.SplitN(line, "\t", 4)
		if len(parts) != 4 {
			continue
		}
		size, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			continue
		}
		mtime, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			continue
		}
		if parts[0] == "" || parts[3] == "" {
			continue
		}
		c.records[parts[3]] = Record{
			Path:   parts[3],
			Digest: parts[0],
			Size:   size,
			MTime:  mtime,
		}
	}
}

// Lookup 取一条记录。
func (c *Cache) Lookup(path string) (Record, bool) {
	r, ok := c.records[path]
	return r, ok
}

// Put 写入/覆盖一条记录（内存中；落盘要再调 Save）。
func (c *Cache) Put(r Record) {
	if c.records == nil {
		c.records = map[string]Record{}
	}
	c.records[r.Path] = r
}

// Save **原子**写回（tmp + rename）：任何时刻读 stat.tsv 都不会读到半截内容，
// 而半截缓存最坏会让一整批文件重新哈希（只变慢）。
//
// 它自己 MkdirAll 父目录：首次跑 `idx status --worktree` 时 `<git-dir>/idx/`
// 还不存在（M1 没有任何写入路径），不建目录会直接 `no such file or directory`。
//
// 返回的 error 由调用方决定怎么处理：**缓存写失败不该让命令失败**（它只影响速度），
// 但绝不能在这里吞掉——吞掉就等于承诺"缓存是新的"而事实相反。
func (c *Cache) Save() error {
	if c.path == "" {
		return errors.New("stat 缓存没有路径（零值缓存？），无法落盘")
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建 stat 缓存目录 %s 失败: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, filepath.Base(c.path)+".tmp*")
	if err != nil {
		return fmt.Errorf("创建 stat 缓存临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	// rename 成功后 tmpName 已不存在（Remove 得到 ENOENT，被忽略）；
	// 中途任何失败都靠它清理，不在状态目录里留半截文件。
	defer os.Remove(tmpName)

	if err := writeSync(tmp, c.serialize()); err != nil {
		tmp.Close()
		return fmt.Errorf("写 stat 缓存失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭 stat 缓存临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, c.path); err != nil {
		return fmt.Errorf("替换 stat 缓存 %s 失败: %w", c.path, err)
	}
	return nil
}

// Unchanged 是「只用于证伪」的完整判定（§3.2.1）：
//
//	路径键相同 ∧ size 相同 ∧ mtime 相同 ∧ 缓存摘要 == 基线 ∧ 记录的 mtime 不在 racy 窗口内
//
// 任何一项不满足 → false（= 必须重新哈希）。**绝不用缓存摘要去证明"未变"**：
// 实测把缓存摘要改成全 0，按字面实现会报 `stale=6616`；按这条规则则是全部重新哈希、
// 结论不变、只是从 122ms 变 328ms。
//
// now 是**缓存写入时刻**，granularity 是本机文件系统 mtime 粒度
// （`FileSystemMTimeGranularity`）。racy 窗口为 `[now−granularity, ∞)`：
// 落在窗口内的 mtime 可能是"同尺寸 + 同 mtime 内改两次"，必须重新哈希。
func (c *Cache) Unchanged(path string, size, mtime int64, baseline string, now time.Time, granularity time.Duration) bool {
	// 基线缺失/非法（D8：摘要读不到或不是 12 位十六进制）时没有可信的比对对象，
	// 缓存摘要本身不能顶替它——那正是"用缓存证明未变"。
	if baseline == "" {
		return false
	}

	rec, ok := c.records[path]
	if !ok {
		return false
	}
	if rec.Size != size || rec.MTime != mtime {
		return false
	}
	if !digestMatches(rec.Digest, baseline) {
		return false
	}

	// 粒度为 0/负 = 探测失败或调用方没给：窗口无从定义，**失败关闭**。
	// 保守地全部重新哈希只损失速度；漏掉一个 racy 窗口就是错误的 CLEAN。
	if granularity <= 0 {
		return false
	}
	return rec.MTime < now.Add(-granularity).UnixNano()
}

// digestMatches 按**基线的长度**比较前缀。
//
// 两侧的形态不同是设计如此（§3.2 末 vs D8）：缓存存 `Hash` 的原样输出
// （git 下是完整 40 位 blob sha1），而 INDEX.md 的条目头只有前 12 位。
// 逐位全等会让缓存永远不命中；prefix 比对才是"同一个摘要"的正确含义。
func digestMatches(cached, baseline string) bool {
	if len(baseline) > len(cached) {
		return false // 形态不对，不猜
	}
	return cached[:len(baseline)] == baseline
}

// serialize 输出冻结格式：每行 `<摘要>\t<字节数>\t<mtime 纳秒>\t<路径>`，
// **按路径排序**——同一份缓存重复 Save 的字节必须相同（否则每次运行都产生 diff）。
func (c *Cache) serialize() string {
	paths := make([]string, 0, len(c.records))
	for p := range c.records {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var b strings.Builder
	for _, p := range paths {
		r := c.records[p]
		b.WriteString(r.Digest)
		b.WriteByte('\t')
		b.WriteString(strconv.FormatInt(r.Size, 10))
		b.WriteByte('\t')
		b.WriteString(strconv.FormatInt(r.MTime, 10))
		b.WriteByte('\t')
		b.WriteString(r.Path)
		b.WriteByte('\n')
	}
	return b.String()
}

// FileSystemMTimeGranularity 探测本机文件系统的 mtime 粒度（启动时探一次）。
//
// 方法：在 dir 里建一个临时文件，用 `Chtimes` 写入相差 d 的两个时刻并读回；
// 能让读回的 mtime 变化的**最小 d** 就是粒度。基准时刻取整秒（对齐所有常见粒度），
// 候选覆盖 1ns → 2s（HFS+/NFS 1s、FAT 2s 都在内）。
//
// 候选集里最大的都推不动时间戳时**失败关闭**：返回一个极大的窗口，
// 让缓存全部重新哈希（只慢），而不是用一个偏小的窗口漏报"同 mtime 内改两次"。
func FileSystemMTimeGranularity(dir string) (time.Duration, error) {
	f, err := os.CreateTemp(dir, "idx-mtime-granularity-*")
	if err != nil {
		return 0, fmt.Errorf("在 %s 探测 mtime 粒度失败（建临时文件）: %w", dir, err)
	}
	name := f.Name()
	f.Close()
	defer os.Remove(name)

	base := time.Unix(1_600_000_000, 0)
	for _, d := range []time.Duration{
		time.Nanosecond, 10, 100,
		time.Microsecond, 10 * time.Microsecond, 100 * time.Microsecond,
		time.Millisecond, 10 * time.Millisecond, 100 * time.Millisecond,
		time.Second, 2 * time.Second,
	} {
		before, err := setAndStat(name, base)
		if err != nil {
			return 0, err
		}
		after, err := setAndStat(name, base.Add(d))
		if err != nil {
			return 0, err
		}
		if after.After(before) {
			return d, nil
		}
	}
	return 24 * time.Hour, nil
}

// setAndStat 把 mtime 设为 at 并读回实际值。
func setAndStat(name string, at time.Time) (time.Time, error) {
	if err := os.Chtimes(name, at, at); err != nil {
		return time.Time{}, fmt.Errorf("探测 mtime 粒度失败（Chtimes）: %w", err)
	}
	info, err := os.Stat(name)
	if err != nil {
		return time.Time{}, fmt.Errorf("探测 mtime 粒度失败（Stat）: %w", err)
	}
	return info.ModTime(), nil
}

// Hash 按 kind 算 path 的内容摘要。
//
//	git    → `sha1("blob <len>\x00" + 内容)`，**与 `ls-tree -l` 同源的 blob sha1**
//	svn/dir → 内容 sha256
//
// git 形态必须同源，因为 `Unchanged` 要拿缓存摘要与 INDEX.md 的基线比对，
// 而基线来自 `Files()` 的 `ls-tree`：差一个字节（多一个头部、少一个 NUL）
// 缓存就永远不命中，或更糟——拿两种算法互比。
//
// **符号链接按 blob 语义处理，不跟随链接**：git 的 blob 存的是 `readlink` 的结果
// 字符串（`Read` 也返回它，见 TESTING §4.0 的符号链接契约）。跟着链接去读目标
// 文件会算出一个永远对不上基线的摘要，而它看起来完全正常。
//
// 目录与不可读路径返回 error，**绝不返回空摘要**：调用方据此报"该文件无法判定"，
// 而空摘要会被下游当成一个合法值静默错下去。
func Hash(path string, kind indexfile.Kind) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("取 %s 的文件信息失败: %w", path, err)
	}

	var body io.Reader
	var size int64
	// 符号链接**所有 backend 都按 blob 语义**（与 dirsrc/svnsrc 的 digestOf 同源）：
	// 被索引的内容是 Readlink 的结果字符串，不是目标文件的内容。这里曾经只对 git
	// 这么做，dir/svn 走 os.Open 跟随了链接——于是 dir 项目里只要有符号链接，
	// cachedWalk 的摘要就与 dirsrc 的摘要永远对不上：`idx build` 刚写完，
	// `idx status` 的 CLEAN 行却显示「索引建于 A，当前 当前清单 B」，`idx verify` 恒 exit 1。
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return "", fmt.Errorf("读符号链接 %s 失败: %w", path, err)
		}
		body = strings.NewReader(target)
		size = int64(len(target))
	} else {
		f, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("打开 %s 失败: %w", path, err)
		}
		defer f.Close()
		body = f
		size = info.Size()
	}

	switch kind {
	case indexfile.KindGit:
		h := sha1.New()
		// git 的 blob 头：`blob <len>\x00`。占位符只有一个整数，写错的可能性为零。
		fmt.Fprintf(h, "blob %d\x00", size)
		if _, err := io.Copy(h, body); err != nil {
			return "", fmt.Errorf("读 %s 的内容失败（目录或不可读？）: %w", path, err)
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	case indexfile.KindSVN, indexfile.KindDir:
		h := sha256.New()
		if _, err := io.Copy(h, body); err != nil {
			return "", fmt.Errorf("读 %s 的内容失败（目录或不可读？）: %w", path, err)
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	default:
		return "", fmt.Errorf("未知的 src_kind %q，无法确定摘要算法", kind)
	}
}

// writeSync 写内容并 fsync：rename 是原子的，但"rename 之后内容还在不在"
// 取决于数据是否已经落到磁盘。
func writeSync(f *os.File, text string) error {
	if _, err := f.WriteString(text); err != nil {
		return err
	}
	return f.Sync()
}
