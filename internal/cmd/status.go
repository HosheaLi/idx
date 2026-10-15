package cmd

import (
	"context"
	"fmt"
	"io"
	"sort"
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
	asJSON := fs.Bool("json", false, "以 JSON 输出（schema 见 docs/plan/M2-接口冻结.md §8）")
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

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		// 装配失败（读不了 INDEX.md、规则解析失败…）：机器也要能处理，不能只留一行中文。
		if *asJSON {
			return emitStatusFailure(stdout, stderr, p, "", err.Error(), exitUnknown)
		}
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	// ── 前置门（§9.2）──────────────────────────────────────────────
	// 四种"无法判定"里，cov 变更与 model 变更这两种有头行模板（§1.1）要走 stdout；
	// 其余走 stderr（D3：stdout 非空 ⟹ 第一行必然匹配 ^(CLEAN|STALE|UNVERIFIABLE|OVERDUE)）。
	// 这条性质 2026-10-15 之前只是**碰巧**成立（六行里第一行的行标签恰好叫 STALE），
	// 现在由 printStatus 的第一行——statusVerdictLine——真正兑现。
	// --json 下这五种都不走文本通道：stdout 只有 JSON、原因进 error 字段（J5/J6）。
	switch p.verdict.Breach {
	case drift.BreachNone:
	case drift.BreachNotIndexed:
		if *asJSON {
			return emitStatusFailure(stdout, stderr, p, "未建立索引", p.verdict.Stderr, exitNoIndex)
		}
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitNoIndex // PRD §8：status 在未建立索引时是 exit 3，不是 2
	case drift.BreachOverdue, drift.BreachUnverifiable:
		if *asJSON {
			return emitStatusFailure(stdout, stderr, p, string(p.verdict.Status), p.verdict.Line, exitUnknown)
		}
		fmt.Fprintln(stdout, p.verdict.Line)
		return exitUnknown
	default:
		name := "标记损坏"
		if p.verdict.Breach == drift.BreachBackendMismatch {
			name = "backend 不符"
		}
		if *asJSON {
			return emitStatusFailure(stdout, stderr, p, name, p.verdict.Stderr, exitUnknown)
		}
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitUnknown
	}

	// L2（--worktree）对 git 与 svn 都有意义，**只对 dir 没有**：dir 没有"提交"概念，
	// 它的 L1 本来就是摘要全量比对（PRD R4 的表格：dir 的 L2 与 L1 等价，D15）。
	//
	// ⚠️ svn 的 L1 是**快照**语义：`Files(Current)` 对本地改动过的文件读的是仓库里的
	// **pristine（base revision）内容**，与被改过的文件从仓库读 pristine 是同一个理由
	// ——`Files` 描述的是那个修订的快照，不是工作区。所以未提交的改动**只有 L2 看得见**，
	// 而"两个谓词不能混用"这条纪律在 svn 上与 git 完全同构。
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

	// 状态文件一次读入，供尾部计数、--why 与 --json 共用（读失败不是"0 条"，
	// 见 readIndexState；J2：两次读取各算一遍必然漂移）。
	st := p.readIndexState()

	if *asJSON {
		// 状态文件存在但读不出来：计数不可信。schema 里没有"计数未知"的表示法
		// （§8.2 的 gate 是整数），所以整份响应用失败信封 + data:null。
		// PRD §8：绝不把"无法判定"当成"没问题"。
		if err := stateReadError(st); err != nil {
			return emitStatusFailure(stdout, stderr, p, "", err.Error(), statusExit(rep))
		}
		data := statusDataFor(statusName(rep), p.marker, p.kind, rep, s.excluded, st)
		if werr := writeStatusJSON(stdout, &data, nil); werr != nil {
			fmt.Fprintln(stderr, werr)
			return exitUnknown
		}
	} else {
		// 状态文件读不出来时 GATE 那一格写 `?` 而不是 0（PRD §8 点名的失败模式：
		// 把"无法判定"当成"没问题"），并在 stderr 说明原因。
		printStatus(stdout, statusVerdictLine(l2, p, s, rep), rep, s, st)
		if st.rejectedErr != nil {
			fmt.Fprintf(stderr, "状态文件读取失败，GATE 计数不可信: %v\n", st.rejectedErr)
		}
		if st.retiredErr != nil {
			// retired 坏了不影响 GATE 那一格：它的计数来自另一个文件。
			fmt.Fprintf(stderr, "状态文件读取失败: %v\n", st.retiredErr)
		}
		// J3：--json 与 --why/--excluded 同时给时忽略后两者（JSON 里本来就含全部明细）。
		if *why {
			printWhy(stdout, rep, st)
		}
		if *showExcluded {
			printExcluded(stdout, s.excluded)
		}
	}

	return statusExit(rep)
}

// statusExit 把漂移结果映射成 exit code（两种输出模式共用同一条判据）。
//
// 六种状态里只有 STALE 是"索引过期"。MISSING/ORPHAN/EXCLUDED 是正常状态（§9.2），
// 把它们映射成 exit 1 会让"未跟踪新文件"这种永久 MISSING 永久变红（D2）。
func statusExit(rep drift.Report) int {
	if rep.Drifted() {
		return exitDrift
	}
	return exitOK
}

// statusName 是 §8.2 里 status 字段的取值（BreachNone 的两种）。
func statusName(rep drift.Report) string {
	if rep.Drifted() {
		return string(drift.Stale)
	}
	return string(drift.Clean)
}

// stateReadError 把两个状态文件的读取失败合成一个错误（nil = 都能读）。
//
// 错误原文里已经含文件路径与坏在哪一列/哪一行（indexfile 的错误语义），
// 这里只负责"哪个文件先报"：rejected 在前（它的计数出现在六行报告里）。
func stateReadError(st indexState) error {
	switch {
	case st.rejectedErr != nil && st.retiredErr != nil:
		return fmt.Errorf("%v；另有 %v", st.rejectedErr, st.retiredErr)
	case st.rejectedErr != nil:
		return st.rejectedErr
	case st.retiredErr != nil:
		return st.retiredErr
	}
	return nil
}

// emitStatusFailure 是 J5：前置门不过（或命令级失败）时也必须产出 JSON。
//
// stdout 只有 JSON（J6）；JSON 模式下 **stderr 也保持干净**——原因在 error 字段里，
// 机器与人都能读同一份。status 为空串 = 连状态名都定不出来（装配失败）。
func emitStatusFailure(stdout, stderr io.Writer, p *project, status, human string, code int) int {
	var data *statusData
	if status != "" {
		// §8.2 的 status 枚举列了这些失败状态名，所以此时 data 必须存在：
		// 集合类字段全空（前置门不过就不进入集合运算，与文本模式一致），
		// 标记原值有就给（机器据此知道"哪份索引过期/损坏了"）。
		var m indexfile.Marker
		var kind indexfile.Kind
		if p != nil {
			m, kind = p.marker, p.kind
		}
		d := statusDataFor(status, m, kind, drift.Report{}, coverage.Excluded{}, indexState{})
		data = &d
	}
	msg := human
	if err := writeStatusJSON(stdout, data, &msg); err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	return code
}

// statusVerdictLine 渲染判决行——`idx status` 的**第 1 行**（§9.2）。
//
// 它存在的理由是一个真实缺陷：六行报告打的是**集合运算的行标签**，其中第一行
// 恒为 `STALE`，于是**干净的索引在文本模式下的第一行也写着 STALE**，而同一份
// 数据在 `--json` 里的 `status` 字段是 `CLEAN`。文本与 JSON 对同一件事给出相反
// 的词，人、脚本与 MCP 的 `idx_status`（它返回的正是这段文本）都会把干净索引
// 读成陈旧。判决行把 JSON 的裁决挪到文本第 1 行，词汇与 `idx read` 的头行
// （§1.1 的五种模板）完全一致——同一条消息在三条命令上是同一个词。
//
// **L2 的措辞刻意不说"覆盖 / 未覆盖"**：`--worktree` 只跑工作区谓词，
// 提交级比对是它刻意省掉的那两条子进程（§3.4）。在 L2 上说"未覆盖 HEAD"
// 会是谎报，而"无法判定就别说成没问题"是这个项目的硬纪律（PRD §8）。
func statusVerdictLine(l2 bool, p *project, s *snapshot, rep drift.Report) string {
	switch {
	case l2 && rep.Drifted():
		return fmt.Sprintf("STALE 工作区 %d 个文件与基线不符（含未提交；本次未做提交级比对） | 覆盖集合 %d 个文件\n",
			len(rep.Stale), len(s.covered))
	case l2:
		return fmt.Sprintf("CLEAN 工作区与基线一致（%s；本次未做提交级比对） | 覆盖集合 %d 个文件\n",
			p.marker.SrcID, len(s.covered))
	case rep.Drifted():
		return fmt.Sprintf("STALE 未覆盖 %s（%s → %s） | 覆盖集合内 %d 个文件已变\n",
			p.stateWord(), p.marker.SrcID, s.head, len(rep.Stale))
	default:
		return fmt.Sprintf("CLEAN 覆盖集合与 %s 一致%s | 覆盖集合 %d 个文件\n",
			p.stateWord(), coverPointClause(p, s), len(s.covered))
	}
}

// printStatus 打判决行 + 七行报告。**八行恒打印**（判决行在前），空状态的路径段写 `-`：
// E2E 要逐行断言，行数随状态变化会让断言依赖上下文（接口冻结 §4.2）。
//
// 判决行是 2026-10-15 补的（M2 冻结 §8 的修订 R-1）：在那之前"第一行是裁决"
// 这条性质在 `status` 上只是**碰巧成立**——行标签的第一个词恰好是 STALE。
//
// M5 的 P6 把 GATE 拆成两行（冻结修订 R-2）：
//
//	GATE   闸门/规则判定没让它进索引（单条约束或字段级）——**不阻塞写标记**
//	FAILED 整文件失败（F 类）——**阻塞写标记**，索引里那个文件没有条目
//
// 拆之前的单一计数把两族混在一起：真机验收里一个 2 文件的小仓库显示
// `GATE 丢弃 6 条 └ 其他 6`，而那 6 条全是先前失败运行的**整文件失败**记录，
// 闸门一条都没丢。两族的后果完全不同（一个只是少条约束，一个是文件消失），
// 混在一起报等于把后者藏进前者的噪音里。
func printStatus(w io.Writer, verdict string, rep drift.Report, s *snapshot, st indexState) {
	rb := bucketRejects(st)
	fmt.Fprint(w, verdict)
	fmt.Fprintf(w, "STALE        漂移 %d 个       %s\n", len(rep.Stale), pathList(rep.Stale))
	fmt.Fprintf(w, "MISSING      缺条目 %d 个     %s\n", len(rep.Missing), pathList(rep.Missing))
	fmt.Fprintf(w, "ORPHAN       幽灵条目 %d 个   %s\n", len(rep.Orphan), orphanList(rep.Orphan))
	// UNVERIFIABLE 走前置门短路（上面已返回），能走到这里就一定是可重算的。
	fmt.Fprintf(w, "UNVERIFIABLE 无法判定        %s\n", dash())
	fmt.Fprintf(w, "GATE         丢弃 %s 条       %s\n", rb.gateText(), rb.gateBreakdown(rejectBucketMax))
	fmt.Fprintf(w, "FAILED       整文件失败 %s 条  %s\n", rb.failedText(), rb.failedNote())
	fmt.Fprintf(w, "EXCLUDED     排除 %d 个      %s\n", excludedTotal(s.excluded), excludedSummary(s.excluded, len(s.submodules)))
}

// rejectBuckets 是 rejected.tsv 记录的两族划分（M5 的 P6）。
//
// **恒打印**：计数为 0 也要占一行（`-`），否则读者要靠"行在不在"判断有没有问题。
type rejectBuckets struct {
	byGate map[string]int // 非 F 类：原因名 → 条数（原因名来自 upgrade 的 Gate 字段）
	gateN  int
	failed int   // F 类（`F:格式` / `F3:非中文`）：整文件失败
	err    error // 状态文件读不出来：计数不可信，写 `?`（PRD §8）
}

// bucketRejects 按 Gate 前缀分流：`F` 开头是整文件失败（D28 的 F 类），其余是闸门/规则级。
//
// 判据取"前缀 F"而不是枚举：upgrade 与 cmd 里的 F 类 Gate 只有 `F:格式` 与
// `F3:非中文` 两种，而它们与 S 类（`S3:长度`/`S4:条数`）的后果**相反**——
// 前者让文件从索引里消失、阻塞写标记，后者只丢一条约束。
func bucketRejects(st indexState) rejectBuckets {
	rb := rejectBuckets{byGate: map[string]int{}, err: st.rejectedErr}
	if st.rejectedErr != nil {
		return rb
	}
	for _, r := range st.rejected {
		if strings.HasPrefix(r.Gate, "F") {
			rb.failed++
			continue
		}
		rb.byGate[r.Gate]++
		rb.gateN++
	}
	return rb
}

// rejectBucketMax 是 **status 行**里最多列几个原因，其余并成"其他"。
// `--why` 是明细视图，列全部（不设上限）。
const rejectBucketMax = 3

func (rb rejectBuckets) gateText() string {
	if rb.err != nil {
		return "?"
	}
	return fmt.Sprintf("%d", rb.gateN)
}

// gateBreakdown 按**条数降序**列出原因名；limit > 0 时只列前 limit 个，
// 其余并成"其他 N 条（M 种原因）"。
//
// 用真实原因名而不是 `G1/G2/G3/其他` 的固定四桶：真机验收里 `其他 360` 才是
// 大头（S 长度超限），而固定桶把它藏在最后一位——名字一露出来，用户当场就知道
// 该改什么（改上限，还是改 prompt）。
//
// limit 的两个用法：status 行取 rejectBucketMax（一行读得完）；
// `--why` 取 0 = 全部列出（那本来就是明细视图）。
//
// ⚠️ **计数是历史累计**，与 FAILED 行同源：rejected.tsv 只增不减（它是 I3
// 「无静默丢失」的证据），所以一次成功重建之后旧记录仍在。真机验收里这一点
// 很刺眼：同一份索引在三次运行后显示 `GATE 丢弃 1268 条`，而**当前**这份索引
// 里 S 有 374 条、只丢了 310 条。标注比一个漂亮的假数字诚实。
// （更深的正解是给记录加上 src_id 归属，那是格式变更，不在 M5。）
func (rb rejectBuckets) gateBreakdown(limit int) string {
	if rb.err != nil {
		return "状态文件读不出来，计数不可信"
	}
	if rb.gateN == 0 {
		return dash()
	}
	type kv struct {
		name string
		n    int
	}
	list := make([]kv, 0, len(rb.byGate))
	for name, n := range rb.byGate {
		list = append(list, kv{name, n})
	}
	// 条数降序；同数按名字升序，保证输出稳定（E2E 逐行断言要求确定性）。
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].name < list[j].name
	})
	if limit > 0 && len(list) > limit {
		rest, kinds := 0, 0
		for _, x := range list[limit:] {
			rest += x.n
			kinds++
		}
		list = append(list[:limit], kv{fmt.Sprintf("其他 %d 条（%d 种原因）", rest, kinds), 0})
		// 名字里已经带了条数，所以下面拼 `%s %d` 时不再重复报数。
		parts := make([]string, 0, len(list))
		for i, x := range list {
			mark := "├"
			if i == len(list)-1 {
				mark = "└"
			}
			if x.n == 0 {
				parts = append(parts, fmt.Sprintf("%s %s", mark, x.name))
				continue
			}
			parts = append(parts, fmt.Sprintf("%s %s %d", mark, x.name, x.n))
		}
		return strings.Join(parts, "  ") + "（历史累计）"
	}
	parts := make([]string, 0, len(list))
	for i, x := range list {
		mark := "├"
		if i == len(list)-1 {
			mark = "└"
		}
		parts = append(parts, fmt.Sprintf("%s %s %d", mark, x.name, x.n))
	}
	return strings.Join(parts, "  ") + "（历史累计）"
}

func (rb rejectBuckets) failedText() string {
	if rb.err != nil {
		return "?"
	}
	return fmt.Sprintf("%d", rb.failed)
}

// failedNote 说明这一行的**后果**（这是它与 GATE 行分开的全部理由）。
//
// 措辞刻意写"历史累计"：rejected.tsv 只增不减（它是 I3 的证据），所以一次
// 成功重建之后旧记录仍在——不写清楚，用户会以为**当前**这份索引缺了那些文件。
func (rb rejectBuckets) failedNote() string {
	if rb.err != nil {
		return "状态文件读不出来，计数不可信"
	}
	if rb.failed == 0 {
		return dash()
	}
	return "历史累计；整文件失败会阻塞写标记，那些文件在索引里没有条目（`idx status --why` 出明细）"
}

// indexState 是 `--why` 需要的一次性读入结果：两个状态文件 + 索引条目。
//
// 状态文件读失败时保留 error，而不是当成空：`len(nil) == 0` 是"读不出来"，
// 与"确实 0 条"不是一回事——§6 的丢弃记录是 I3（无静默丢失）的证据，
// 少一条都不能静默（旧实现在这里按行数，遇到被改坏的文件会静默少数）。
type indexState struct {
	rejected    []indexfile.Rejected
	rejectedErr error
	retired     []indexfile.Retired
	retiredErr  error
	entries     []indexfile.Entry
}

// readIndexState 读两个状态文件（状态目录见 §2.1：git 是 `<git-dir>/idx`，dir 是 `<root>/.idx`）。
func (p *project) readIndexState() indexState {
	rejected, rerr := indexfile.ReadRejected(p.stateDir())
	retired, terr := indexfile.ReadRetired(p.stateDir())
	return indexState{
		rejected:    rejected,
		rejectedErr: rerr,
		retired:     retired,
		retiredErr:  terr,
		entries:     p.doc.Entries,
	}
}

// printWhy 是 `--why` 的明细（**顺序固定**，E2E 逐行断言）：
//
//	1 DIGEST_MISSING …        基线缺失/非法的条目（§3.3，"内容真改了却报 stale=0"就在这里）
//	2 GATE 丢弃 N 条  ├ <原因名> …  rejected.tsv 里非 F 类的记录，按原因列名（§6 + D23）
//	3 RETIRED 待裁决 N 条 …   §7.3 的待裁决队列 = retired.tsv（D27）
//	4 F! 截断 N 条 …          §4.2 的降级职责，`status` 计数它
//	5 S? 推断 N 条 …          §4.2 的"模型推断、必须自己核实"，`status` 计数它
//	6 INTEGRITY …             F 类记录 = 上一次有文件整体生成失败（D28），**仅 N>0 时**打
//
// 状态文件读不出来时，第 2/3 行换成一行错误提示：计数不可信这件事必须可见。
func printWhy(w io.Writer, rep drift.Report, st indexState) {
	fmt.Fprintf(w, "DIGEST_MISSING %d 个  %s\n", len(rep.DigestMissing), pathList(rep.DigestMissing))

	if st.rejectedErr != nil {
		fmt.Fprintf(w, "GATE 读取 rejected.tsv 失败: %v\n", st.rejectedErr)
	} else {
		// 与 status 的 GATE 行**共用同一个渲染器**（M5 的 P6）：两处各写一遍分桶，
		// 迟早出现"上面说 S3:长度 360、下面说 其他 360"。整文件失败不在这里
		// ——它是另一族，见下面的 INTEGRITY 行（那才是它的正确出口）。
		rb := bucketRejects(st)
		fmt.Fprintf(w, "GATE 丢弃 %d 条  %s\n", rb.gateN, rb.gateBreakdown(0))
	}

	if st.retiredErr != nil {
		fmt.Fprintf(w, "RETIRED 读取 retired.tsv 失败: %v\n", st.retiredErr)
	} else {
		fmt.Fprintf(w, "RETIRED 待裁决 %d 条  %s\n", len(st.retired), pathList(retiredPaths(st.retired)))
	}

	truncated, uncertain, uncertainPaths := bodyCounts(st.entries)
	fmt.Fprintf(w, "F! 截断 %d 条  %s\n", len(truncated), pathList(truncated))
	fmt.Fprintf(w, "S? 推断 %d 条  %s\n", uncertain, pathList(uncertainPaths))

	// F 类记录意味着那次运行"有文件整体生成失败 → 不写标记"（D28）：索引看起来完好，
	// 但覆盖集合里少了文件。它出现就说明上一次运行失败过，必须单独警告。
	// 读不出来时条数未知——宁可不打这一行，也不打一个假数字。
	if st.rejectedErr == nil {
		if n := countFileFailures(st.rejected); n > 0 {
			fmt.Fprintf(w, "INTEGRITY 有整文件生成失败记录 %d 条（这些文件没有条目，索引不完整）\n", n)
		}
	}
}

// classifyGates 把 rejected.tsv 的闸门列按前缀分成四桶（§6 + D23/D28）：
// `G1`/`G2`/`G3` 各自一桶，其余（`S3:长度` `S4:条数` `BINARY` `NONUTF8` `READ` `CACHE`
// `F3:非中文` `F:格式`）全部并入"其他"——原文与明细留在文件里，这一行只给归因。
func classifyGates(rs []indexfile.Rejected) (g1, g2, g3, other int) {
	for _, r := range rs {
		switch {
		case strings.HasPrefix(r.Gate, "G1"):
			g1++
		case strings.HasPrefix(r.Gate, "G2"):
			g2++
		case strings.HasPrefix(r.Gate, "G3"):
			g3++
		default:
			other++
		}
	}
	return g1, g2, g3, other
}

// countFileFailures 数 F 类记录（D28：整文件生成失败、阻塞写标记）。
// 判据是闸门列以 "F" 开头：D28 点名的两类正是 `F3:非中文` 与 `F:格式`。
func countFileFailures(rs []indexfile.Rejected) int {
	n := 0
	for _, r := range rs {
		if strings.HasPrefix(r.Gate, "F") {
			n++
		}
	}
	return n
}

// retiredPaths 取退役记录的路径（按文件顺序**去重**）：N 是"待裁决的记录数"，
// 路径段回答"涉及哪些文件"——同一个文件退役多条只该列一次。
func retiredPaths(rs []indexfile.Retired) []string {
	seen := make(map[string]bool, len(rs))
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		if seen[r.Path] {
			continue
		}
		seen[r.Path] = true
		out = append(out, r.Path)
	}
	return out
}

// bodyCounts 统计 INDEX.md 里 §4.2 的两个降级标记：
//
//   - `F!` 截断：按**条目**计（F 是每文件一个），路径按 INDEX.md 顺序去重；
//   - `S?` 推断：按**条**计（`Body.S` 里 `Uncertain` 为真的行数）。
//     口径选择：S 的最小单位是"一条约束"，`rejected.tsv` 也是按条记；
//     若按条目计，"一个文件有两条推断约束"只算 1，会低估用户必须自己核实的工作量。
//     路径段列的是这些条**出现在哪些条目里**（按条目去重），因此 N 与路径数可以不等。
//
// 统计的是 INDEX.md 的**全部**条目（含 ORPHAN）：`status` 描述的是索引现在的样子，
// 幽灵条目里的截断/推断标记同样需要用户看见。
func bodyCounts(entries []indexfile.Entry) (truncated []string, uncertain int, uncertainPaths []string) {
	seenTrunc := make(map[string]bool, len(entries))
	seenPath := make(map[string]bool, len(entries))
	for _, e := range entries {
		body := indexfile.ParseBody(e)
		if body.FTruncated && !seenTrunc[e.Path] {
			seenTrunc[e.Path] = true
			truncated = append(truncated, e.Path)
		}
		n := 0
		for _, s := range body.S {
			if s.Uncertain {
				n++
			}
		}
		if n == 0 {
			continue
		}
		uncertain += n
		if !seenPath[e.Path] {
			seenPath[e.Path] = true
			uncertainPaths = append(uncertainPaths, e.Path)
		}
	}
	return truncated, uncertain, uncertainPaths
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
	// 不列文件名。分布照报（2026-10-15 补）：只给总数时，读者无法判断"这 163 个里
	// 有没有我的代码"，于是"索引里没有"被读成"项目里没有"。
	fmt.Fprintf(w, "  %s  %d 个（不逐条列出）%s\n", coverage.ReasonExt, e.WrongExt, wrongExtTop(e))
}

// wrongExtTop 渲染"后缀非白名单"桶的分布：` | top 后缀：.plist 61、.png 42（其余 32 种 43 个）`。
//
// 空桶返回空串——那一行在没有任何后缀外文件时必须逐字节保持旧样，
// **不许多出一个分隔符**（`--excluded` 的输出被 E2E 逐行断言）。
//
// 尾部只说"其余 N 种 M 个"：头部是"有没有我的代码"这个问题的最小答案，
// 穷举尾部会把它变成第二份噪声（§9.1.2 的初衷）。
func wrongExtTop(e coverage.Excluded) string {
	if len(e.WrongExtTop) == 0 {
		return ""
	}
	parts := make([]string, 0, len(e.WrongExtTop))
	head := 0
	for _, x := range e.WrongExtTop {
		ext := x.Ext
		if ext == "" {
			ext = "（无后缀）"
		} else {
			ext = "." + ext
		}
		parts = append(parts, fmt.Sprintf("%s %d", ext, x.N))
		head += x.N
	}
	s := " | top 后缀：" + strings.Join(parts, "、")
	if rest, kinds := e.WrongExt-head, e.WrongExtKinds-len(e.WrongExtTop); rest > 0 {
		s += fmt.Sprintf("（其余 %d 种 %d 个）", kinds, rest)
	}
	return s
}

// excludedTotal 是三个「值得强调」的桶之和。**不含**后缀非白名单：
// §9.1.2 的示例口径就是 27 = 2（体积）+ 19（压缩产物）+ 6（路径排除）。
func excludedTotal(e coverage.Excluded) int {
	return len(e.OverSize) + len(e.Minified) + len(e.PathExcluded)
}

// excludedSummary 打五个桶的计数（M5 的 G1/G2 把后两格补上）。
//
// 补之前只有前三个"违规桶"（体积 / 压缩产物 / 路径排除），而 `后缀非白名单`
// 只在 `--excluded` 里出现、`submodule` 哪儿都不出现。真机验收的后果：
// 一个 558 跟踪文件的 iOS 工程显示 `排除 1 个`，实际有 163 个文件被后缀规则挡掉、
// 2 个 submodule 隐形——**读者以为几乎全被索引了**。
//
// 前三个桶的口径不变（那是"可疑的排除"，值得强调）；后两格是"结构性没进来"，
// 名字自带解释。
func excludedSummary(e coverage.Excluded, submodules int) string {
	if excludedTotal(e)+e.WrongExt+submodules == 0 {
		return dash()
	}
	return fmt.Sprintf("├ 超过体积上限 %d 个  ├ 压缩产物 %d 个  ├ 路径排除 %d 个  ├ 后缀非白名单 %d 个  └ submodule %d 个",
		len(e.OverSize), len(e.Minified), len(e.PathExcluded), e.WrongExt, submodules)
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
