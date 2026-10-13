package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/source"
)

// errEmptyCoverage 是"覆盖集合为空"这条**无法判定**（PRD §8：不写空索引）。
var errEmptyCoverage = errors.New("覆盖集合为空：不写空索引（PRD §8）")

// runBuild 实现 `idx build` —— 全量重建索引的**最小写入路径**（TESTING §5.1 的 M1.5）。
//
// 它写的是**骨架条目**：`## <path> <12hex>`，没有 F/R/A/S（决策 D10）。
// §4.2 把 F/R/A/S 归给 M2，但没有条目就没有基线：`status` 会把每个文件都报成
// MISSING、`read` 只能给占位块，"全链路可用"就落空了。骨架恰好是"写 INDEX.md
// 的最小路径"，也正是 `dir` 的 src_id 存在的前提。
func runBuild(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("build", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	rev := fs.String("rev", "", "要索引的提交（M1.5 未实现）")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "build 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return exitUnknown
	}
	// `build --rev` 的语义**还没有定义**（ARCHITECTURE §10.5 G2）——显式拒绝，
	// 与 `--json` 同一个口径：静默忽略会让调用方以为自己索引了那个提交。
	if *rev != "" {
		fmt.Fprintln(stderr, "--rev 在 M1.5 未实现：语义尚未定义（ARCHITECTURE §10.5 G2）")
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	res, err := p.buildOnce(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		if errors.Is(err, errEmptyCoverage) {
			return exitUnknown
		}
		return exitGenFail
	}

	// I5：**写入前重新求值身份**。标记是断言不是日志（§4.1）——一次运行只允许
	// 写出一个自洽的快照，所以状态一动就整份重算；再动就放弃，保持旧文件不动。
	//
	// "重算一次后就放弃"是有意的：无限重试会把用户的命令挂死，而这条命令在
	// 一个持续变动的目录里本来就该由用户决定何时重跑。
	if id, err := p.src.Identify(ctx); err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	} else if id != res.srcID {
		res, err = p.buildOnce(ctx)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitGenFail
		}
		id2, err := p.src.Identify(ctx)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
		if id2 != res.srcID {
			fmt.Fprintln(stderr, "写入前状态又变了：本次不写索引（诚实陈旧好过静默错误）。请重跑 idx build")
			return exitGenFail
		}
	}

	target := filepath.Join(p.root, indexFileName)
	if err := writeFileAtomic(target, []byte(res.doc)); err != nil {
		fmt.Fprintf(stderr, "写入 %s 失败: %v\n", target, err)
		return exitGenFail
	}

	fmt.Fprintf(stdout, "已建立索引 %d 个条目 | src_id %s | cov %s | 覆盖集合 %d 个文件 | 排除 %d 个\n",
		res.entries, res.srcID, p.rules.Fingerprint(), res.covered, res.excluded)
	return exitOK
}

// buildResult 是一次 build 求值的结果。
type buildResult struct {
	doc      string // 完整的 INDEX.md 文本
	srcID    string // 要写进标记的 src_id
	entries  int
	covered  int
	excluded int
}

// buildOnce 求值一次并组出完整文档。它**不写任何东西**——写入由调用方在
// I5 复核之后做，这样"求值"与"落盘"之间只有一个复核点。
func (p *project) buildOnce(ctx context.Context) (*buildResult, error) {
	s, err := p.snapshotCoverage(ctx)
	if err != nil {
		return nil, err
	}
	if len(s.covered) == 0 {
		return nil, errEmptyCoverage
	}

	// 身份：git 是 commit sha（源的函数）；dir 是覆盖集合的清单 sha256（I7′）。
	id, err := p.src.Identify(ctx)
	if err != nil {
		return nil, err
	}

	entries := make([]indexfile.Entry, 0, len(s.covered))
	for _, path := range s.covered {
		// s.digests 已经是 12 位；条目头里记的就是这个（§3.3）。
		d := s.digests[path]
		if d == "" {
			return nil, fmt.Errorf("%s 没有内容摘要，无法建立基线", path)
		}
		e, err := indexfile.NewEntry(path, d)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}

	// 标记里**不含 model/prompt**：这份索引不是模型生成的（§4.1，M1.5 没有模型层）。
	m := indexfile.Marker{
		Version: indexfile.MarkerVersion,
		SrcKind: p.kind,
		SrcID:   id,
		Cov:     p.rules.Fingerprint(),
	}
	doc, err := indexfile.FormatDoc(m, entries)
	if err != nil {
		return nil, err
	}
	return &buildResult{
		doc:      doc,
		srcID:    id,
		entries:  len(entries),
		covered:  len(s.covered),
		excluded: excludedTotal(s.excluded),
	}, nil
}

// writeFileAtomic 原子替换一个文件：同目录 tmp → fsync → rename。
//
// 为什么必须原子：标记是**断言**（§4.1）。进程中断留下半份 INDEX.md，就等于
// 把"索引被改坏"伪装成"一切正常"——下一次读取会读到半截条目区而不知道。
// 同目录是必需的：跨文件系统 rename 会退化成 copy（不是原子操作）。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // rename 成功后 Remove 失败无妨；失败路径上它负责清理

	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	// fsync 再 rename：否则断电后可能留下一个"名字已换、内容还没落盘"的空文件。
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// CreateTemp 给的是 0600；索引要跟代码一起进版本控制，权限得是常规的 0644。
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// stateDirPrefix 返回**物理状态目录**相对项目根的路径（`/` 分隔，无尾部斜杠）。
//
// git 的状态目录是 `<git-dir>/idx`，它落在 `.git/` 之下——已经被内置规则
// `rule:.git/` 排除，而且 git 本来就不跟踪它，所以这里返回空。
// dir 的是 `<root>/.idx`（§2.1），它**必须显式排除**：§9.1 警告过
// "状态目录现在只靠 `.tsv`/`lock` 恰好不在后缀白名单，一旦里面出现 `.json` 就会出事"——
// 换成 `.go` 就会真的被收录，于是"写状态 → 清单变"的自漂移回来了。
func (p *project) stateDirPrefix() string {
	if p.kind == indexfile.KindDir {
		return ".idx"
	}
	return ""
}

// underStateDir 报告某个相对路径是否落在状态目录里。
func underStateDir(rel, prefix string) bool {
	if prefix == "" {
		return false
	}
	return rel == prefix || strings.HasPrefix(rel, prefix+"/")
}

// dirFilter 是交给 dirsrc 的覆盖判定：**状态目录 + 覆盖规则**。
//
// 它与 cachedWalk 的剪枝必须完全一致（同一个集合判两次，两处不一致就会让
// 清单与条目描述的**不是同一批文件**——那正是"标记是断言"最怕的事）。
func (p *project) dirFilter() func(source.FileMeta) bool {
	prefix := p.stateDirPrefix()
	return func(f source.FileMeta) bool {
		if underStateDir(f.Path, prefix) {
			return false
		}
		ok, _ := p.rules.Classify(f)
		return ok
	}
}
