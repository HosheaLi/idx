package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/extract"
	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/invariant"
	"github.com/HosheaLi/idx/internal/source"
)

// runVerify 实现 `idx verify` —— pre-commit 门禁（ARCHITECTURE §1、PRD R8）。
//
// 它与 status 是**两个谓词**：verify 只用覆盖谓词（提交↔提交，不碰工作区）。
// 用工作区谓词会死锁：pre-commit 时工作区必然领先 src_id，而 sync 只能索引
// 已存在的提交 → 谓词永远非空 → 用户唯一出路是 `--no-verify`（§3.4）。
//
// **只有 exit 1 阻断提交。** exit 2（无法判定）与 exit 3（生成失败）只警告：
// 一个没有 in-band 出路的环境问题不能拦住提交——`git commit --amend` 之后
// src_id 变孤儿就是这种情形，用户不该因此再也提交不了（R8）。
func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("verify", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	quiet := fs.Bool("quiet", false, "不输出正文（exit code 不变）")
	deep := fs.Bool("deep", false, "逐条检查正确性不变量（I1…I9）")
	release := fs.Bool("release", false, "发布检查：追加断言 F! 截断为 0（不进 pre-commit）")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "verify 不接受位置参数\n")
		return exitUnknown
	}
	// 两条轴问的是不同的问题（深不变量 vs 发布产物质量），同时给只会让 exit code
	// 分不清是哪条判的——明确拒绝，而不是悄悄忽略一个。
	if *deep && *release {
		fmt.Fprintln(stderr, "verify --deep 与 --release 不能同时使用")
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		// 装配失败是环境问题 → exit 2，钩子放行。
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	say := func(format string, a ...any) {
		if !*quiet {
			fmt.Fprintf(stdout, format, a...)
		}
	}

	switch p.verdict.Breach {
	case drift.BreachNone:
	case drift.BreachNotIndexed:
		// PRD §8：INDEX.md 不存在 → 放行。否则"没配 key / 离线"的新用户永远无法提交。
		say("未建立索引：跳过门禁校验（运行 idx build 建立索引）\n")
		// 但发布检查不能对"没有索引"放行：那样这条检查在真正的发布场景里
		// 等于不存在（本次事故正是发布时才发现索引被旧口径写坏）。
		if *release {
			fmt.Fprintln(stderr, "发布检查需要已建立的索引：INDEX.md 不存在或标记损坏")
			return exitNoIndex
		}
		return exitOK
	case drift.BreachOverdue, drift.BreachUnverifiable:
		fmt.Fprintln(stderr, p.verdict.Line)
		return exitUnknown
	default:
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitUnknown
	}

	// `--deep` 走的是**不变量**这条轴，不是漂移那条轴：
	//   - 漂移（索引覆盖到 HEAD 了没有）由常规 verify 报（exit 1），它是提交↔提交的谓词；
	//   - `--deep` 问的是"条目与它记录的那份源状态自不自洽"。
	// 两条轴的结论对象不同，混进同一个 exit code 就分不出"索引过期"与"条目坏了"；
	// 而 `--deep` 的 stdout 是固定的逐行清单，塞进漂移提示就没法逐行断言。
	// 所以 `--deep` **不跑覆盖谓词**；前置门（标记自洽性）照旧先过（上面那个 switch）。
	if *deep {
		return runVerifyDeep(ctx, p, stdout, *quiet)
	}

	// covered 是覆盖集合**在当前状态**上的求值结果，它是谓词本身的一部分：
	// 缺了它就变成"提交里任何一个字节变了都算陈旧"，改一个 PNG 也会阻断提交（R10）。
	//
	// 用 snapshotCoverage 而不是 snapshot：门禁只要覆盖集合，提交级的 Identify/diff
	// 是白花钱——verify 的单项成本（9.4ms）是它能进 pre-commit 的全部理由。
	s, err := p.snapshotCoverage(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if len(s.covered) == 0 {
		fmt.Fprintln(stderr, "覆盖集合为空，无法判定")
		return exitUnknown
	}

	// Baselines 对 git 的 CoveredBy 用不上（它是提交↔提交比对），但传进去是免费的，
	// 且对 dir 是必需的——那里没有提交，谓词退化为"集合内摘要是否都没变"。
	_, baselines := p.resolveEntries(s.covered)
	idx := source.Indexed{Kind: p.kind, ID: p.marker.SrcID, Baselines: baselines}
	ok, err := p.src.CoveredBy(ctx, idx, s.covered)
	if err != nil {
		// 环境问题（src_id 缺失、git 挂了）→ exit 2，放行。
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if ok {
		if *release {
			return checkRelease(p, stdout, stderr, *quiet)
		}
		return exitOK
	}

	head, err := p.src.Identify(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	say("索引未覆盖到 %s（%s → %s）\n", p.stateWord(), p.marker.SrcID, head)
	fmt.Fprintln(stderr, "运行 idx sync 更新索引，或 idx build 全量重建")
	return exitDrift
}

// checkRelease 是 `idx verify --release` 的追加轴：发布产物里不许有被截断的 F。
//
// 为什么单列一条轴而不是塞进覆盖谓词：`F!` 是**条目质量**问题，不是"索引旧了"。
// 覆盖谓词为真（索引覆盖到 HEAD）时它照样可能存在——2026-12-10 的事故就是
// 索引 CLEAN、提交门禁全绿，但 16 条 F 已被旧二进制（D22 的 40/55 口径）截成残句。
// 而 F! 会被 C0 路径原样复用，不重建就永远不会自愈。
//
// 不阻断的项只有 S?（模型推断、可人工核实）——它按条数打印出来给发布者看。
// GATE 的历史累计（rejected.tsv）**也不在这里阻断**：它是历史事实，不代表本次产物
// 有问题；把它当阻断条件会让任何老仓库永远发不出去。
func checkRelease(p *project, stdout, stderr io.Writer, quiet bool) int {
	truncated, uncertain, _ := bodyCounts(p.doc.Entries)
	if len(truncated) > 0 {
		fmt.Fprintf(stderr, "发布检查失败：F! 截断 %d 条：%s\n", len(truncated), strings.Join(truncated, ", "))
		fmt.Fprintln(stderr, "这些 F 是旧口径截断留下的残句；先 `idx sync --all` 重建，再发布")
		return exitDrift
	}
	if !quiet {
		fmt.Fprintf(stdout, "发布检查通过：F! 截断 0 条（S? 推断 %d 条，不阻断）\n", uncertain)
	}
	return exitOK
}

// runVerifyDeep 执行 `idx verify --deep`（G10）：逐条检查 ARCHITECTURE §8 的不变量。
//
// # 为什么只有三条能机械断言
//
// §8 的表头写着"可机械断言，`idx verify --deep` 逐条检查"，但这句话对
// I4/I5/I5′/I7′/I8/I9 六条**不成立**：它们描述的是**运行之间**的性质，
// 证据不在这一份 INDEX.md 里。它们固定报 UNVERIFIABLE（invariant.RuntimeOnly），
// **绝不报 PASS**——把"无法判定"伪装成"通过"正是 PRD §8 最后一句点名的失败模式。
//
// 输出顺序固定 I1→I2→I3→I4→I5→I5′→I7′→I8→I9，末行汇总。
// `--quiet` 只抑制 stdout，不改 exit code（沿用既有 verify --quiet 语义）。
//
// # exit code（G10 的裁决 + 一处必须写明的规格矛盾）
//
// G10 写的是"任一 FAIL → 1；否则任一 UNVERIFIABLE → 2；否则 0"。但六条运行间性质
// 是**恒** UNVERIFIABLE 的，按字面执行的话 `--deep` 在任何仓库上都会 exit 2，
// "干净仓库 exit 0"这条判据永远不可达（任务的三种情形要求分别得到 0/1/2）。
// 所以这里把 exit 算术限定在**可机械断言的三条 I1/I2/I3** 上：它们才是"这次到底
// 判没判得了"的承载者。六条运行间性质照常打印 UNVERIFIABLE（不谎报通过），
// 但不参与 exit 算术。这条口径已回报 Lead。
//
// **`--deep` 不进钩子**：exit 2 在 pre-commit 里是放行，而 --deep 的用途是给 CI
// 与人看的（G10 说它不在命令面/里程碑里，是 I3 的兑现）。
func runVerifyDeep(ctx context.Context, p *project, stdout io.Writer, quiet bool) int {
	// 条目路径 → 正文。重复路径（人手改出来的）取第一个，与 resolveEntries 同口径。
	entries := make(map[string]indexfile.Body, len(p.doc.Entries))
	for _, e := range p.doc.Entries {
		if _, dup := entries[e.Path]; dup {
			continue
		}
		entries[e.Path] = indexfile.ParseBody(e)
	}

	// 前三条：可机械断言。后六条：运行间性质，固定 UNVERIFIABLE。
	checked := []invariant.Finding{
		checkI1(ctx, p, entries),
		checkI2(entries),
		checkI3(p),
	}
	findings := append(append([]invariant.Finding{}, checked...), invariant.RuntimeOnly()...)

	if !quiet {
		var pass, fail, unverifiable int
		for _, f := range findings {
			fmt.Fprintf(stdout, "%s %s %s\n", f.ID, f.Verdict, f.Detail)
			switch f.Verdict {
			case invariant.Pass:
				pass++
			case invariant.Fail:
				fail++
			default:
				unverifiable++
			}
		}
		fmt.Fprintf(stdout, "DEEP PASS %d / FAIL %d / UNVERIFIABLE %d\n", pass, fail, unverifiable)
	}

	return deepExit(checked)
}

// deepExit 是 `--deep` 的 exit 规则，**只按可机械断言的三条**算（见 runVerifyDeep 的注释）：
// 任一 FAIL → 1；否则任一 UNVERIFIABLE → 2；否则 0。
//
// FAIL 优先于 UNVERIFIABLE：一条"已经错了"比一条"判不了"更具体、更该先报。
func deepExit(checked []invariant.Finding) int {
	unverifiable := false
	for _, f := range checked {
		switch f.Verdict {
		case invariant.Fail:
			return exitDrift
		case invariant.Unverifiable:
			unverifiable = true
		}
	}
	if unverifiable {
		return exitUnknown
	}
	return exitOK
}

// checkI1 逐条目比对 `A` 与从零重算的契约（I1），把多条子结论收成一条。
//
// **读的是条目所描述的那个状态（marker.SrcID），不是 HEAD**：
// I1 问的是"A 是不是那段内容的纯函数"，而"索引落后 HEAD"是 STALE 的职责
// （常规 verify 报 exit 1）。若按 HEAD 读，任何落后一次提交的仓库都会被误报 I1 FAIL，
// 而那是完全正常的状态（sync 是显式命令，索引本就允许暂时落后）。
//
// 只查**当前覆盖集合内的条目**：集合外的条目是 ORPHAN（§9.2 的正常状态），
// 它描述的那个文件可能已经不在记录的状态里；把它们算成"判不了"会让 --deep
// 在健康仓库上恒报 exit 2。跳过的条数写进 Detail——可见，而不是静默跳过。
func checkI1(ctx context.Context, p *project, entries map[string]indexfile.Body) invariant.Finding {
	const id = "I1"

	// 覆盖集合用 `Files` + `Evaluate` 现算，**刻意不用 snapshotCoverage**：
	// 后者在 dir backend 下走 cachedWalk，而 cachedWalk 结尾必然 `statcache.Save()`
	// 写 `<状态目录>/stat.tsv`。I9 允许写 stat.tsv，但 `--deep` 的口径是
	// **一个字节都不写**（它是诊断命令，不该有任何副作用）；dir 的 `src.Files`
	// 本来就是只读的全量遍历——诊断路径上拿一次冷遍历换只读是划算的。
	files, err := p.src.Files(ctx, source.Current)
	if err != nil {
		return invariant.Finding{ID: id, Verdict: invariant.Unverifiable,
			Detail: fmt.Sprintf("求当前覆盖集合失败，没有可比的条目集合：%v", err)}
	}
	coveredList, _ := p.rules.Evaluate(files)
	covered := make(map[string]struct{}, len(coveredList))
	for _, c := range coveredList {
		covered[c] = struct{}{}
	}

	paths := make([]string, 0, len(entries))
	for path := range entries {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	var fails, unverifiable []string
	pass, skipped := 0, 0
	for _, path := range paths {
		if _, ok := covered[path]; !ok {
			skipped++
			continue
		}
		src, rerr := p.src.Read(ctx, p.marker.SrcID, path)
		if rerr != nil {
			// 内容拿不到 ≠ 契约不对：报"判不了"，不报 FAIL。
			unverifiable = append(unverifiable, fmt.Sprintf("%s（读不出内容：%v）", path, rerr))
			continue
		}
		f := invariant.CheckA(entries[path].A, src, extract.Detect(path))
		switch f.Verdict {
		case invariant.Fail:
			fails = append(fails, path+"："+f.Detail)
		case invariant.Unverifiable:
			unverifiable = append(unverifiable, path+"："+f.Detail)
		default:
			pass++
		}
	}

	switch {
	case len(fails) > 0:
		return invariant.Finding{ID: id, Verdict: invariant.Fail, Detail: fmt.Sprintf(
			"%d 个条目的 A 与重算结果不同：%s", len(fails), joinCapped(fails, 3))}
	case len(unverifiable) > 0:
		return invariant.Finding{ID: id, Verdict: invariant.Unverifiable, Detail: fmt.Sprintf(
			"%d 个条目的 A 判不了：%s", len(unverifiable), joinCapped(unverifiable, 3))}
	case pass == 0:
		// 一个条目都没比过 → 没有资格报 PASS（那就是"把无法判定伪装成通过"）。
		return invariant.Finding{ID: id, Verdict: invariant.Unverifiable, Detail: fmt.Sprintf(
			"没有任何条目可比：索引里 %d 条条目%s", len(entries), skipNote(skipped))}
	default:
		return invariant.Finding{ID: id, Verdict: invariant.Pass, Detail: fmt.Sprintf(
			"%d 个条目的 A 与从内容重算的契约逐字相同%s", pass, skipNote(skipped))}
	}
}

// skipNote 拼"跳过 N 条"的说明（N 为 0 时为空串）。
func skipNote(skipped int) string {
	if skipped == 0 {
		return ""
	}
	return fmt.Sprintf("；%d 条条目不参与（不在当前覆盖集合内，ORPHAN 是 §9.2 的正常状态）", skipped)
}

// checkI2 把 invariant.CheckI2 的逐条违反收成一条结论（I2）。
func checkI2(entries map[string]indexfile.Body) invariant.Finding {
	const id = "I2"
	if len(entries) == 0 {
		// 没有条目就没有可比对的双射；报"判不了"而不是"成立"。
		return invariant.Finding{ID: id, Verdict: invariant.Unverifiable,
			Detail: "没有任何条目可比对（索引里没有条目）"}
	}
	subs := invariant.CheckI2(entries)
	if len(subs) == 0 {
		return invariant.Finding{ID: id, Verdict: invariant.Pass,
			Detail: fmt.Sprintf("%d 个条目的 R 内部双射成立（正向有则反向有，反向有则正向有）", len(entries))}
	}
	details := make([]string, 0, len(subs))
	for _, s := range subs {
		details = append(details, s.Detail)
	}
	return invariant.Finding{ID: id, Verdict: invariant.Fail, Detail: fmt.Sprintf(
		"%d 处双射不成立：%s", len(subs), joinCapped(details, 3))}
}

// checkI3 读两份状态文件并给出 I3 的结论（§8 的 I3 行 + §2）。
//
// 状态文件住在 `<git-dir>/idx/` 里，**不随克隆传播**（§2）——所以"文件不在"
// 与"文件在但内容为空"必须分开：前者报 UNVERIFIABLE（新克隆上无从判定某个 S
// 有没有被静默丢弃），后者才有资格给结论。读坏了（列数不符等）同样不给结论：
// 那时记录不可信，比"没有记录"更危险。
func checkI3(p *project) invariant.Finding {
	dir := p.stateDir()
	present := true
	for _, name := range []string{"retired.tsv", "rejected.tsv"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			present = false
			break
		}
	}
	if !present {
		return invariant.CheckI3(nil, nil, false)
	}

	retired, rerr := indexfile.ReadRetired(dir)
	rejected, jerr := indexfile.ReadRejected(dir)
	if rerr != nil || jerr != nil {
		return invariant.Finding{ID: "I3", Verdict: invariant.Unverifiable, Detail: fmt.Sprintf(
			"状态文件读不出来（%v / %v）：记录不可信，无从判定有没有 S 被静默丢失", rerr, jerr)}
	}
	return invariant.CheckI3(retired, rejected, true)
}

// joinCapped 用"；"连接若干条说明，最多 n 条。
// 逐行输出不能无限长：一个坏掉的索引可能有上百条违反，全打出来就把终端刷爆了。
func joinCapped(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, "；")
	}
	return strings.Join(items[:n], "；") + fmt.Sprintf("，…（共 %d 条）", len(items))
}
