package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/source"
)

// errEmptyCoverage 是"覆盖集合为空"这条**无法判定**（PRD §8：不写空索引）。
var errEmptyCoverage = errors.New("覆盖集合为空：不写空索引（PRD §8）")

// runBuild 实现 `idx build` —— **全量重建**索引。
//
// M1.5 的 build 只写骨架条目（决策 D10）；M2 起它写**完整条目**（D21），
// 与 `sync` 共用同一条生成流水线。降级路径的差别只有一处：
// **build 丢弃全部旧条目**——没有旧 `F` 输入、没有旧 `S` 保留（D37）。
//
// 因此 build 与 `sync --all` 不是同一条路径：
//
//	build        丢弃旧条目；不需要已有 INDEX.md；`F` 从头生成
//	sync --all   保留旧条目；必须已有 INDEX.md；`F` 是**固定预算重写**（§7.2）
func runBuild(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("build", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	rev := fs.String("rev", "", "要索引的提交（默认当前状态）")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "build 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	// `--rev` 的语义在 M2 定义（ARCHITECTURE §10.5 的 G2，见冻结文档 D30）：
	// 目标状态必须是**本副本上可读的提交**；dir 没有 revision 概念。
	if *rev != "" {
		if p.kind != indexfile.KindGit {
			fmt.Fprintf(stderr, "--rev 在 %s backend 下未实现：%s（ARCHITECTURE §3.0.1 / M3 的 P7）\n",
				p.kind, revUnsupportedReason(p.kind))
			return exitUnknown
		}
		if _, err := p.targetID(ctx, *rev); err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
	}

	ms, err := newModelState()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if ms.degraded {
		// D21：**"从未配置模型"与"模型失败"是两种状态**。前者写骨架索引
		// （标记里不带 model/prompt，§4.1 早有这个位置）、exit 0；
		// 后者（配置了但认证/网络/格式失败）exit 3、不写标记。
		fmt.Fprintln(stderr, "警告："+ms.reason)
	}

	opts := syncOpts{all: true, rev: *rev}
	res, err := p.buildOnce(ctx, ms, opts)
	if err != nil {
		fmt.Fprintln(stderr, err)
		if errors.Is(err, errEmptyCoverage) || errors.Is(err, errBadTarget) {
			return exitUnknown
		}
		return exitGenFail
	}
	if len(res.failures) > 0 {
		return writeFileGenFailed(p, stderr, res)
	}

	// I5：**写入前重新求值身份**（D34）。标记是断言不是日志——一次运行只允许
	// 写出一个自洽的快照，所以状态一动就整份重算；再动就放弃，保持旧文件不动。
	//
	// "重算一次后就放弃"是有意的：无限重试会把用户的命令挂死，而这条命令在
	// 一个持续变动的目录里本来就该由用户决定何时重跑。
	if code, ok := p.recheckBeforeWrite(ctx, stderr, res.srcID, func() (string, error) {
		next, nerr := p.buildOnce(ctx, ms, opts)
		if nerr != nil {
			return "", nerr
		}
		res = next
		return next.srcID, nil
	}); !ok {
		return code
	}

	target := filepath.Join(p.root, indexFileName)
	if err := writeFileAtomic(target, []byte(res.doc)); err != nil {
		fmt.Fprintf(stderr, "写入 %s 失败: %v\n", target, err)
		return exitGenFail
	}
	if err := p.appendStateFiles(res); err != nil {
		fmt.Fprintf(stderr, "写入状态文件失败: %v\n", err)
		return exitGenFail
	}

	mode := "完整条目"
	if ms.degraded {
		mode = "骨架条目（无模型）"
	}
	fmt.Fprintf(stdout,
		"已建立索引（%s）：%d 个条目 | src_id %s | cov %s | 覆盖集合 %d 个文件 | 排除 %d 个 | 丢弃 %d | 模型调用 %d（缓存命中 %d）\n",
		mode, res.stats.added, res.srcID, p.rules.Fingerprint(), res.covered, res.excluded,
		len(res.vetoes), res.calls, res.hits)
	return exitOK
}

// buildOnce 求值一次并组出完整文档。它**不写任何东西**——写入由调用方在
// I5 复核之后做，这样"求值"与"落盘"之间只有一个复核点。
//
// 与 syncOnce 的唯一结构差别：它把**每个**覆盖文件都当成新文件（旧条目一律丢弃）。
func (p *project) buildOnce(ctx context.Context, ms *modelState, opts syncOpts) (*indexResult, error) {
	target, err := p.targetID(ctx, opts.rev)
	if err != nil {
		return nil, err
	}
	s, err := p.snapshotCoverageAt(ctx, revOrCurrent(opts.rev))
	if err != nil {
		return nil, err
	}
	if len(s.covered) == 0 {
		return nil, errEmptyCoverage
	}

	// 全部丢弃：`oldEntries` 传 nil、`deleted` 传 nil（build 不保留任何旧条目，
	// 也就没有"删掉了哪一条"这回事）。
	jobs := make([]syncJob, 0, len(s.covered))
	for _, path := range s.covered {
		jobs = append(jobs, syncJob{path: path, status: 'A', force: true})
	}

	b := &bodyBuilder{ms: ms, now: time.Now()}
	entries, stats, failures := p.assembleSync(ctx, b, s, target, opts, jobs, nil, nil)

	res := &indexResult{
		srcID:    target,
		covered:  len(s.covered),
		excluded: excludedTotal(s.excluded),
		stats:    stats,
		vetoes:   b.vet,
		retired:  b.tomb,
		calls:    b.calls,
		hits:     b.hits,
	}
	if len(failures) > 0 {
		res.failures = failures
		return res, nil
	}
	for _, e := range entries {
		if bodyHasText(indexfile.ParseBody(e)) {
			res.hasText = true
			break
		}
	}
	res.doc, err = p.formatIndex(res, entries, ms)
	if err != nil {
		return nil, err
	}
	return res, nil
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
