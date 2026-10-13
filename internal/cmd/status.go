package cmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/coverage"
	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/indexfile"
)

// runStatus 实现 `idx status`（ARCHITECTURE §9.2）。
//
// 它是**零模型、零网络**的确定性层命令：前置门（标记自洽性）先过，
// 不过就不进入集合运算——集合的语义基础已经变了，继续算出来的
// MISSING/ORPHAN 只会把读者指向错误的原因。
func runStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("status", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	asJSON := fs.Bool("json", false, "以 JSON 输出（M1 未实现）")
	why := fs.Bool("why", false, "输出闸门丢弃明细与 DIGEST_MISSING 计数")
	showExcluded := fs.Bool("excluded", false, "输出排除明细（每条规则报出自己的命中清单）")
	worktree := fs.Bool("worktree", false, "额外比对工作区（L2，可能慢）")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "status 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return exitUnknown
	}
	// --json 的 schema 还没定义（ARCHITECTURE §10.5 G1）。显式拒绝好过静默忽略：
	// 静默忽略会让调用方以为自己在解析 JSON。
	if *asJSON {
		fmt.Fprintln(stderr, "--json 在 M1 未实现：schema 尚未定义（ARCHITECTURE §10.5 G1）")
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	// ── 前置门（§9.2）──────────────────────────────────────────────
	// 四种"无法判定"里，cov 变更与 model 变更这两种有头行模板（§1.1）要走 stdout；
	// 其余走 stderr（D3：stdout 非空 ⟹ 第一行必然匹配 ^(CLEAN|STALE|UNVERIFIABLE|OVERDUE)）。
	switch p.verdict.Breach {
	case drift.BreachNone:
	case drift.BreachNotIndexed:
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitNoIndex // PRD §8：status 在未建立索引时是 exit 3，不是 2
	case drift.BreachOverdue, drift.BreachUnverifiable:
		fmt.Fprintln(stdout, p.verdict.Line)
		return exitUnknown
	default:
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitUnknown
	}

	// L2（--worktree）只对 git 有意义：dir 没有"提交"概念，它的 L1 本来就是
	// 摘要全量比对（PRD R4 的表格：dir 的 L2 与 L1 等价，决策 D15）。
	l2 := *worktree && p.kind != indexfile.KindDir

	// --worktree（L2）只求覆盖集合，**不做**提交级的 Identify/diff：
	// L2 的结论全部来自工作区遍历，而那两条子进程是白花的钱（PRD R4 的 L2 门槛是 150ms）。
	var s *snapshot
	if l2 {
		s, err = p.snapshotCoverage(ctx)
	} else {
		s, err = p.snapshot(ctx)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if len(s.covered) == 0 {
		// 覆盖集合为空不是"没有漂移"而是"无法判定"（PRD §8）。
		fmt.Fprintln(stderr, "覆盖集合为空")
		return exitUnknown
	}

	var rep drift.Report
	if l2 {
		// L2：走自建 stat 缓存比对工作区，**不调 git diff**（§3.2：clone 后 git 的
		// racy 路径 447ms，自建缓存冷路径 324ms）。覆盖集合与排除口径仍用 L1 的。
		win, err := p.worktreeInput()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
		rep = drift.Classify(win)
	} else {
		rep = drift.Classify(p.baseInput(s))
	}

	printStatus(stdout, rep, s.excluded, p.gateRejected())
	if *why {
		printWhy(stdout, rep, p.gateRejected())
	}
	if *showExcluded {
		printExcluded(stdout, s.excluded)
	}

	// 六种状态里只有 STALE 是"索引过期"。MISSING/ORPHAN/EXCLUDED 是正常状态（§9.2），
	// 把它们映射成 exit 1 会让"未跟踪新文件"这种永久 MISSING 永久变红（D2）。
	if rep.Drifted() {
		return exitDrift
	}
	return exitOK
}

// printStatus 打六行报告。六行**恒打印**，空状态的路径段写 `-`：
// E2E 要逐行断言，行数随状态变化会让断言依赖上下文（接口冻结 §4.2）。
func printStatus(w io.Writer, rep drift.Report, excluded coverage.Excluded, rejected int) {
	fmt.Fprintf(w, "STALE        漂移 %d 个       %s\n", len(rep.Stale), pathList(rep.Stale))
	fmt.Fprintf(w, "MISSING      缺条目 %d 个     %s\n", len(rep.Missing), pathList(rep.Missing))
	fmt.Fprintf(w, "ORPHAN       幽灵条目 %d 个   %s\n", len(rep.Orphan), orphanList(rep.Orphan))
	// UNVERIFIABLE 走前置门短路（上面已返回），能走到这里就一定是可重算的。
	fmt.Fprintf(w, "UNVERIFIABLE 无法判定        %s\n", dash())
	fmt.Fprintf(w, "GATE         丢弃 %d 条       %s\n", rejected, "闸门丢弃明细，`idx status --why`")
	fmt.Fprintf(w, "EXCLUDED     排除 %d 个      %s\n", excludedTotal(excluded), excludedSummary(excluded))
}

// printWhy 是 `--why` 的明细：基线缺失/非法的条目必须单独计数，
// 否则"文件内容真改了却报 stale=0"这种静默漏报无法被发现（§3.3）。
func printWhy(w io.Writer, rep drift.Report, rejected int) {
	fmt.Fprintf(w, "DIGEST_MISSING %d 个  %s\n", len(rep.DigestMissing), pathList(rep.DigestMissing))
	if rejected == 0 {
		fmt.Fprintln(w, "GATE 丢弃 0 条（M1 无闸门；M2 起记录到 <状态目录>/rejected.tsv）")
		return
	}
	fmt.Fprintf(w, "GATE 丢弃 %d 条（明细见 <状态目录>/rejected.tsv）\n", rejected)
}

// printExcluded 是 `--excluded` 的明细（§9.1.2）：用户是唯一能判断
// "这条规则是否误杀了我自己的代码"的人，所以每条排除都要能追溯到命中的规则。
func printExcluded(w io.Writer, e coverage.Excluded) {
	fmt.Fprintln(w, "EXCLUDED 明细：")
	for _, x := range e.OverSize {
		fmt.Fprintf(w, "  %s  %s\n", x.Reason, x.Path)
	}
	for _, x := range e.Minified {
		fmt.Fprintf(w, "  %s  %s  ← %s\n", x.Reason, x.Path, x.Rule)
	}
	for _, x := range e.PathExcluded {
		fmt.Fprintf(w, "  %s  %s  ← %s\n", x.Reason, x.Path, x.Rule)
	}
	// 后缀非白名单是最大的一桶，但它"本来就不该进索引"，逐条列出只是噪声（§9.1.2）——
	// 只计数，不逐条打印。
	fmt.Fprintf(w, "  %s  %d 个（不逐条列出）\n", coverage.ReasonExt, e.WrongExt)
}

// excludedTotal 是三个「值得强调」的桶之和。**不含**后缀非白名单：
// §9.1.2 的示例口径就是 27 = 2（体积）+ 19（压缩产物）+ 6（路径排除）。
func excludedTotal(e coverage.Excluded) int {
	return len(e.OverSize) + len(e.Minified) + len(e.PathExcluded)
}

// excludedSummary 打三个桶的计数。
func excludedSummary(e coverage.Excluded) string {
	if excludedTotal(e) == 0 {
		return dash()
	}
	return fmt.Sprintf("├ 超过体积上限 %d 个  ├ 压缩产物 %d 个  └ 路径排除 %d 个",
		len(e.OverSize), len(e.Minified), len(e.PathExcluded))
}

// gateRejected 数 rejected.tsv 的行数。M1 没有闸门，所以它恒为 0 或不存在；
// 保留读取是为了让 M2 的写入立刻可见，而不是等到那时才发现"没人读它"。
func (p *project) gateRejected() int {
	f, err := os.Open(filepath.Join(p.stateDir(), "rejected.tsv"))
	if err != nil {
		return 0
	}
	defer f.Close()

	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	return n
}

// maxListedPaths 是每行最多列出的路径数：超出的用 `, ...` 收尾，
// 否则一次全量重建会把 status 变成一份文件清单。
const maxListedPaths = 5

// pathList 渲染路径列表：最多 5 个，超出追加 `, ...`；空列表写 `-`。
func pathList(paths []string) string {
	if len(paths) == 0 {
		return dash()
	}
	shown := paths
	suffix := ""
	if len(shown) > maxListedPaths {
		shown = shown[:maxListedPaths]
		suffix = ", ..."
	}
	return strings.Join(shown, ", ") + suffix
}

// orphanList 在路径列表后附上原因，读者不必查文档就知道"幽灵条目"是什么意思。
func orphanList(paths []string) string {
	if len(paths) == 0 {
		return dash()
	}
	return pathList(paths) + "（文件已不在覆盖集合内）"
}

// dash 是"这一类没有内容"的占位符。
func dash() string { return "-" }
