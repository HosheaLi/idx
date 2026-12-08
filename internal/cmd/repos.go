package cmd

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/localcfg"
	"github.com/HosheaLi/idx/internal/source"
)

// 每仓库一行的四种**判定**状态。取值是外部契约（G4 冻结了六种取值，
// 另外两种"未建立索引"与"错误"在下面单独定义）。
const (
	repoClean        = "CLEAN"
	repoDrift        = "DRIFT"
	repoOverdue      = "OVERDUE"
	repoUnverifiable = "UNVERIFIABLE"
	repoNotIndexed   = "未建立索引"
	repoError        = "错误"
)

// repoStatus 是一个仓库的求值结果——纯数据，打印与 exit code 都从它来。
type repoStatus struct {
	name   string
	path   string
	state  string
	detail string
}

// runRepos 实现 `idx repos`（ARCHITECTURE §10.5 的 G4、PRD R3）。
//
// 它是**确定性层的总览**：零模型、零网络，且**绝不跑工作区谓词**——
// 每个仓库只有"身份 → 覆盖集合 → 覆盖谓词"这一条链（git 下恰好 3 条子进程：
// `rev-parse HEAD` + `ls-tree -r -l HEAD` + `diff --quiet`）。理由就是 R4 给
// 门禁定的 9.4ms：那是它能在 pre-commit 里跑的原因，而 `repos` 要对
// N 个仓库跑同一套判断。
//
// 一个仓库失败**不中断**其余：那一行状态写 `错误` + 原因，后面的照跑。
// 一个路径不存在不该让另外九个仓库看不见——那正是总览要回答的问题。
func runRepos(args []string, stdout, stderr io.Writer) int {
	// `repos rm` 是同一份清单的写操作（见 repos_rm.go）：放在这里而不是新开一个
	// 顶层子命令，是因为"清单管理"与"清单总览"必须共用同一份配置语义与同一个名字解析。
	// 裸 `repos` 的行为与输出契约（G4）一个字都没变。
	if len(args) > 0 && args[0] == "rm" {
		return runReposRemove(args[1:], stdout, stderr)
	}
	fs := newFlagSet("repos", stderr)
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "repos 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return exitUnknown
	}

	cfg, err := localcfg.Load()
	if err != nil {
		// 配置错误指出出错的那一行（§2.2），调用方映射成 exit 2。
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if len(cfg.Repos) == 0 {
		fmt.Fprintf(stdout, "未配置仓库清单（%s 的 [[repo]]）\n", localcfg.Path())
		return exitOK
	}

	ctx := context.Background()
	results := make([]repoStatus, 0, len(cfg.Repos))
	for _, r := range cfg.Repos {
		results = append(results, evalRepo(ctx, r))
	}

	for _, res := range results {
		// TAB 分隔、固定四列：E2E 与 `cut -f` 都能逐行断言（不做列对齐——
		// 对齐会让断言依赖终端宽度，§1.1 为 read 定过同一条纪律）。
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", res.name, res.path, res.state, res.detail)
	}
	return reposExitCode(results)
}

// reposExitCode 是 G4 的 exit 契约：2（有错误/无法判定）> 1（有漂移）> 0。
//
// 取"最严重的那个结论"而不是"最后一个"：调用方拿它进 CI 时，一次跑要能回答
// "有没有任何东西需要我看"。
func reposExitCode(results []repoStatus) int {
	code := exitOK
	for _, res := range results {
		switch res.state {
		case repoError, repoOverdue, repoUnverifiable, repoNotIndexed:
			// 无法判定 → 2。`未建立索引` 也归这一档：它不是"干净"，
			// 而是"这份仓库还没被接入"（`idx build` 之前没有可比的东西）。
			return exitUnknown
		case repoDrift:
			code = exitDrift
		}
	}
	return code
}

// evalRepo 求一个仓库的状态。**任何失败都转成一行结论**，不上抛——
// 一个坏仓库不该让总览整体失败。
func evalRepo(ctx context.Context, r localcfg.Repo) repoStatus {
	path := expandHome(r.Path)
	name := r.Name
	if name == "" {
		name = filepath.Base(filepath.Clean(path))
	}
	res := repoStatus{name: name, path: path}

	p, err := openProject(ctx, path)
	if err != nil {
		res.state, res.detail = repoError, oneLine(err.Error())
		return res
	}

	// 前置门（§9.2）：标记自洽性。三种"无法判定"各有自己的词。
	// 这里**不重复报 DRIFT**：标记基础都变了，再说"漂移"是把读者指向错误的原因。
	if state, detail, done := breachRow(p); done {
		res.state, res.detail = state, detail
		return res
	}
	return coverageRow(ctx, p, res)
}

// breachRow 把前置门结论翻成一行。done=false 表示"门过了，继续求覆盖谓词"。
func breachRow(p *project) (state, detail string, done bool) {
	switch p.verdict.Breach {
	case drift.BreachNone:
		return "", "", false
	case drift.BreachNotIndexed:
		// 明细列**不能**重复状态词（那样第 3、4 列一模一样，等于没有明细）：
		// 给出"下一跳"——用户看到的是一份总览，需要知道这一行该做什么。
		return repoNotIndexed, fmt.Sprintf("没有 %s，运行 idx build 建立索引", indexFileName), true
	case drift.BreachOverdue, drift.BreachUnverifiable:
		return verdictWord(p.verdict.Breach), oneLine(p.verdict.Line), true
	default:
		return repoError, oneLine(p.verdict.Stderr), true
	}
}

// coverageRow 求覆盖集合与覆盖谓词，给出 CLEAN / DRIFT / 错误。
//
// **只这一条链**：不调 Changed（工作区谓词），也不做逐文件摘要比对——
// 那是 `status --worktree` 的成本（热 122ms / 冷 324ms），而 `repos` 要对
// N 个仓库跑同一套判断（G4 的成本纪律）。
func coverageRow(ctx context.Context, p *project, res repoStatus) repoStatus {
	s, err := p.snapshotCoverage(ctx)
	if err != nil {
		res.state, res.detail = repoError, oneLine(err.Error())
		return res
	}
	if len(s.covered) == 0 {
		// 空覆盖集合不是"没有漂移"，是"无法判定"（PRD §8）。
		res.state, res.detail = repoError, "覆盖集合为空"
		return res
	}
	_, baselines := p.resolveEntries(s.covered)
	idx := source.Indexed{Kind: p.kind, ID: p.marker.SrcID, Baselines: baselines}
	ok, err := p.src.CoveredBy(ctx, idx, s.covered)
	if err != nil {
		res.state, res.detail = repoError, oneLine(err.Error())
		return res
	}
	if ok {
		res.state = repoClean
		// 与 `status`/`read` 的裁决行同一套措辞（R-8）：`<src_id>` 是索引建点，不是 HEAD。
		// 这条链**不取现场标识**（G4 的成本纪律），所以 `s.head` 为空、括号里只有建点。
		res.detail = fmt.Sprintf("覆盖集合与 %s 一致%s，%d 个文件",
			p.stateWord(), coverPointClause(p, s), len(s.covered))
		return res
	}
	res.state = repoDrift
	res.detail = fmt.Sprintf("索引未覆盖 %s：%s → 运行 idx sync", p.stateWord(), p.marker.SrcID)
	return res
}

// verdictWord 把前置门结论翻成 G4 冻结的取值。
//
// 只处理两种"无法判定"：`BreachNotIndexed` 有自己的写法（它是正常状态，
// 不是故障），其余 breach 在调用方那边已经分流到 错误。
func verdictWord(b drift.Breach) string {
	switch b {
	case drift.BreachOverdue:
		return repoOverdue
	case drift.BreachUnverifiable:
		return repoUnverifiable
	}
	return repoError
}

// oneLine 把一段可能多行的错误压成一行：G4 的输出是"每仓库一行"，
// 一行的契约不能因为某个仓库的报错带换行就被打破（逐行断言的 E2E 会当场散架）。
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\t", " ")), " ")
}
