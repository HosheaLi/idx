package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/HosheaLi/idx/internal/localcfg"
)

// cacheKeyRE 是缓存文件名的形状：`Key(...)` 的十六进制（64 位小写）。
var cacheKeyRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// runCache 实现 `idx cache gc|stat`（ARCHITECTURE §10.5 的 G3）。
//
// **G3 问的两件事，答案在这里定死：**
//
//	① 管哪个目录？—— 管**内容寻址缓存**（`~/.cache/idx`，§5.4），
//	   **不管** `<状态目录>/stat.tsv`。理由不是偏好：stat.tsv 是"只用于证伪"的
//	   自建 stat 缓存（§3.2），**删掉它只会变慢、不会给出错误结论**——但它也不是
//	   "产物"，而是一个热路径加速结构，清理它没有任何收益（下次 status 走冷路径
//	   又会重建）。所以 stat 只**报**、不删。
//	② 删什么？—— 只删**永远不可能再被命中**的东西：文件名不是 64 位小写十六进制
//	   （非法键），或 JSON 解析失败 / 版本不认识 / 值里的 key 与文件名不符（损坏）。
//	   `Cache.Get` 对这两类一律当未命中，所以它们是纯垃圾。
//	   **形状完好的条目一律保留**，哪怕它对应的文件早已不在任何项目里：
//	   键里是"内容哈希 + prompt 版本 + 模型名"，工具**无法判断**那份内容还会不会
//	   再出现；删掉它就是把"重跑能续做"变成"重新花钱"（§5.4 的职责是冻结产物）。
func runCache(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("cache", stderr)
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "用法：idx cache gc | idx cache stat")
		return exitUnknown
	}

	dir, err := cacheDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	switch fs.Arg(0) {
	case "stat":
		return cacheStat(stdout, stderr, dir)
	case "gc":
		return cacheGC(stdout, stderr, dir)
	default:
		fmt.Fprintf(stderr, "未知的 cache 子命令 %q（只有 gc 与 stat）\n", fs.Arg(0))
		return exitUnknown
	}
}

// cacheDir 求值内容寻址缓存目录。**只读**：不创建目录、不碰任何文件。
//
// `idx cache stat` 在一个从未跑过 sync 的机器上不该有副作用——而
// `newModelState()`（它会建目录）在这里不合适，所以这条路径自己解析配置。
func cacheDir() (string, error) {
	lc, err := localcfg.Load()
	if err != nil {
		return "", err
	}
	return expandHome(firstNonEmpty(lc.CacheDir, defaultCacheDir)), nil
}

// cacheStat 打出两块数字：内容寻址缓存（可 gc）与 stat.tsv（不可 gc）。
//
// 逐行固定格式，E2E 要逐行断言（与 status 的六行同一个口径：沉默的"我没找到"
// 与"一个都没有"必须分得开）。
func cacheStat(stdout, stderr io.Writer, dir string) int {
	files, bytes, err := scanCache(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	fmt.Fprintf(stdout, "CACHE  dir %s  files %d  bytes %d\n", dir, files, bytes)
	statPath, statBytes, statOK := statCacheInfo()
	if statOK {
		fmt.Fprintf(stdout, "STAT   %s  存在  bytes %d（不由 gc 清理：删掉只会变慢，不会给出错误结论）\n",
			statPath, statBytes)
	} else {
		fmt.Fprintf(stdout, "STAT   %s  不存在\n", statPath)
	}
	return exitOK
}

// cacheGC 删掉永远不可能再被命中的缓存文件。
func cacheGC(stdout, stderr io.Writer, dir string) int {
	removed, freed, kept, err := gcCache(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if !dirExists(dir) {
		fmt.Fprintf(stdout, "GC 缓存目录不存在：%s\n", dir)
		return exitOK
	}
	fmt.Fprintf(stdout, "GC 删除 %d 个 释放 %d 字节；保留 %d 个\n", removed, freed, kept)
	return exitOK
}

// scanCache 数缓存目录里的文件与总字节。没跑过 sync（目录不存在）→ (0, 0, nil)。
func scanCache(dir string) (int, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, 0, nil // 没跑过 sync 是正常状态，不是错误
		}
		return 0, 0, fmt.Errorf("读取缓存目录 %s 失败: %w", dir, err)
	}
	var files int
	var bytes int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return 0, 0, fmt.Errorf("读取 %s 失败: %w", filepath.Join(dir, e.Name()), err)
		}
		files++
		bytes += info.Size()
	}
	return files, bytes, nil
}

// gcCache 是 gc 的实现：返回（删除数, 释放字节, 保留数）。
func gcCache(dir string) (removed int, freed int64, kept int, err error) {
	entries, rerr := os.ReadDir(dir)
	if rerr != nil {
		if os.IsNotExist(rerr) {
			return 0, 0, 0, nil
		}
		return 0, 0, 0, fmt.Errorf("读取缓存目录 %s 失败: %w", dir, rerr)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if !junkCacheFile(path) {
			kept++
			continue
		}
		info, ierr := e.Info()
		if ierr == nil {
			freed += info.Size()
		}
		if rmerr := os.Remove(path); rmerr != nil {
			return removed, freed, kept, fmt.Errorf("删除 %s 失败: %w", path, rmerr)
		}
		removed++
	}
	return removed, freed, kept, nil
}

// junkCacheFile 判断一个缓存文件是不是"永远不可能再被命中"的垃圾。
//
// 判据与 `Cache.Get` 完全一致（两处不一致就会出现"gc 留下一个永远读不到的
// 文件"或"gc 删掉一个还能命中的文件"）：
//
//	文件名  必须是 64 位小写十六进制（`Key(...)` 的形状）
//	内容    JSON 能解析、`v == 1`、`key` 与文件名（去 .json）相同、`text` 非空
func junkCacheFile(path string) bool {
	name := strings.TrimSuffix(filepath.Base(path), ".json")
	if !cacheKeyRE.MatchString(name) {
		return true
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false // 读不出来是环境问题，不是"垃圾"——不删
	}
	var v struct {
		V    int    `json:"v"`
		Key  string `json:"key"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return true
	}
	return v.V != 1 || v.Key != name || v.Text == ""
}

// statCacheInfo 取**项目**的 stat 缓存信息（§3.2）。
//
// 它需要项目根，而 `idx cache stat` 可以在项目外跑——所以项目解析失败时
// 只报"不存在"，不把整条命令打成错误：清缓存的人可能正在另一个目录里。
func statCacheInfo() (path string, bytes int64, ok bool) {
	wd, err := os.Getwd()
	if err != nil {
		return "<未知>", 0, false
	}
	p, perr := openProjectLight(wd)
	if perr != nil {
		return filepath.Join(wd, ".idx", "stat.tsv"), 0, false
	}
	path = filepath.Join(p.stateDir(), "stat.tsv")
	info, serr := os.Stat(path)
	if serr != nil {
		return path, 0, false
	}
	return path, info.Size(), true
}

// openProjectLight 只做"求项目根与状态目录"这一件事，不做覆盖规则求值、
// 不解 INDEX.md——`cache stat` 不需要它们，而完整装配会跑子进程（git rev-parse）。
func openProjectLight(dir string) (*projectLight, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	return &projectLight{root: root}, nil
}

// projectLight 是 `cache stat` 需要的最小项目信息。
type projectLight struct{ root string }

// stateDir 与 project.stateDir 同口径：git 下是 `<git-dir>/idx`，其余是 `<root>/.idx`。
//
// 这里刻意**不**跑 `git rev-parse --absolute-git-dir`：`cache stat` 是零成本
// 只读命令，为了一行字节数去 fork 一个 git 不划算；路径不一致时最坏的情况是
// 报"不存在"，而 stat.tsv 的数字本来只是参考信息（它不参与任何判定）。
func (p *projectLight) stateDir() string {
	if _, err := os.Lstat(filepath.Join(p.root, ".git")); err == nil {
		return filepath.Join(p.root, ".git", "idx")
	}
	return filepath.Join(p.root, ".idx")
}

func dirExists(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}
