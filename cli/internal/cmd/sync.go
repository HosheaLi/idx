package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/extract"
	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/modelfile"
	"github.com/HosheaLi/idx/internal/source"
)

// runSync 实现 `idx sync` —— **增量**索引（ARCHITECTURE §1）。
//
// 三件与 M1.5 的 build 有本质差别的事：
//
//   - 它**必须有** INDEX.md 作为基线（D31）：增量路径没有基线就无从求"增量"，
//     而静默退化成全量会让一次误敲的 sync 花掉一整轮的模型费用；
//   - 它索引的是**已存在的状态**（提交 / 当前清单），不是工作区（D29）：
//     标记断言的 src_id 必须与条目内容对应，否则 read 会交出"那个提交里不存在的摘要"；
//   - 它写出的条目**带正文**（F/R/A/S），而 M1.5 的 build 只写骨架。
func runSync(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("sync", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	all := fs.Bool("all", false, "忽略变化集：对覆盖集合内每个文件全量重做正文")
	rev := fs.String("rev", "", "要索引的提交（增量仍以标记里的 src_id 为基线）")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "sync 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	if code, ok := p.syncPrecheck(stderr, *all, *rev); !ok {
		return code
	}

	ms, err := newModelState()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if ms.degraded {
		// D36：降级只对**整份都是骨架条目**的索引生效。已有正文的索引在无模型时
		// 只能 exit 3 不写标记——一条"内容变了而正文没变"的条目就是把
		// "诚实陈旧"换成了"静默错误"（PRD §8 的同一口径）。
		if p.hasTextEntries() {
			fmt.Fprintf(stderr, "这份索引已有正文（F/R/A/S），但模型不可用：不写标记。\n%s\n", ms.reason)
			return exitGenFail
		}
		fmt.Fprintln(stderr, "警告："+ms.reason)
	}

	opts := syncOpts{all: *all, rev: *rev}
	res, err := p.syncOnce(ctx, ms, opts)
	if err != nil {
		fmt.Fprintln(stderr, err)
		if errors.Is(err, errEmptyCoverage) || errors.Is(err, errBadTarget) {
			return exitUnknown
		}
		return exitGenFail
	}
	if len(res.failures) > 0 {
		return writeFileGenFailed(p, ms, stderr, res)
	}

	// I5：**写入前重新求值身份**（D34，与 build 同构）。标记是断言不是日志——
	// 一次运行只允许写出一个自洽的快照；状态一动就整份重算，再动就放弃。
	if code, ok := p.recheckBeforeWrite(ctx, stderr, res.srcID, func() (string, error) {
		next, nerr := p.syncOnce(ctx, ms, opts)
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
	// 状态文件在 INDEX.md 落盘**之后**追加：先写它们再失败，会留下"记录了丢弃、
	// 但标记没写"的不一致，而下一次 sync 会把同样的记录再追加一遍（这两个文件只增不减）。
	if err := p.appendStateFiles(res); err != nil {
		fmt.Fprintf(stderr, "写入状态文件失败: %v\n", err)
		return exitGenFail
	}

	writeIndexReport(stdout, ms, res)
	return exitOK
}

// syncOpts 是一次 sync 的两个开关（G2 收口，D30）。
type syncOpts struct {
	all bool
	rev string
}

// errBadTarget 是"目标状态不可用"（`--rev` 指向不存在的东西、dir 下用了 `--rev`）。
var errBadTarget = errors.New("目标状态不可用")

// recheckBeforeWrite 是 I5 的写入前复核（D34）：状态没动就继续，动了就重算一次，
// 再动就放弃并**保持旧文件不动**。
//
// 两个写路径共用它：各写一遍就会出现"build 复核了、sync 没复核"这类漏点，
// 而这类漏点的后果是写出一个 src_id 与内容不对应的标记——静默错误。
// rebuild 返回"重算后的 src_id"（调用方在内部替换自己的结果）。
func (p *project) recheckBeforeWrite(
	ctx context.Context, stderr io.Writer, want string, rebuild func() (string, error),
) (int, bool) {
	id, err := p.src.Identify(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown, false
	}
	if id == want {
		return exitUnknown, true
	}

	// 状态动了：丢弃本次结果，整份重算一次（缓存命中让这一步很便宜）。
	got, err := rebuild()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitGenFail, false
	}
	id2, err := p.src.Identify(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown, false
	}
	if id2 != got {
		fmt.Fprintln(stderr, "写入前状态又变了：本次不写索引（诚实陈旧好过静默错误）。请重跑")
		return exitGenFail, false
	}
	return exitUnknown, true
}

// syncPrecheck 是 sync 专属的前置门。它**比只读命令更严**：只读命令在
// OVERDUE / UNVERIFIABLE 下还能给出一份"我知道自己不可信"的报告，
// 而写路径没有这个选项——它要么写出一个可断言的快照，要么什么都不写。
func (p *project) syncPrecheck(stderr io.Writer, all bool, rev string) (int, bool) {
	switch {
	case p.markerErr != nil:
		fmt.Fprintln(stderr, "标记损坏："+p.markerErr.Error())
		return exitUnknown, false
	case !p.hasMarker:
		fmt.Fprintln(stderr, "未建立索引：sync 是增量路径，请先运行 idx build")
		return exitUnknown, false
	}

	switch p.verdict.Breach {
	case drift.BreachBackendMismatch, drift.BreachCorrupt:
		// 现场 backend 与标记不符 / 标记损坏：两种都只能重建，**不能**按现场重读
		// （§3.0.1 的"不静默按现场 backend 重读"）。
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitUnknown, false
	case drift.BreachUnverifiable:
		// src_id 在本副本上算不出来 → 增量路径用不上，只能全量重建（PRD §8）。
		fmt.Fprintln(stderr, p.verdict.Line+"；请运行 idx build 重建")
		return exitUnknown, false
	case drift.BreachOverdue:
		// cov / model / prompt 变了：**只有 --all 能修**（D37），因为它是
		// "整份重建正文"的入口。无 --all 时明确拒绝并给两条出路。
		if !all {
			fmt.Fprintln(stderr, p.verdict.Line+"；请运行 idx build，或 idx sync --all 整份重做")
			return exitUnknown, false
		}
	}

	if p.kind != indexfile.KindGit && rev != "" {
		// dir 没有 revision 概念；svn **有**，但它的历史枚举走 `svn export`
		// （未在大树上实测），而且 `--rev` 的增量基线是工作区摘要——两者不同源，
		// 硬上会给出错误结论。显式拒绝好过静默给一个错的（PRD §8 的同一口径）。
		fmt.Fprintf(stderr, "--rev 在 %s backend 下未实现：%s（ARCHITECTURE §3.0.1 / M3 的 P7）\n",
			p.kind, revUnsupportedReason(p.kind))
		return exitUnknown, false
	}
	return 0, true
}

// hasTextEntries 报告 INDEX.md 里是否存在**带正文**的条目（D36 的降级判据）。
//
// 判据是"条目里有没有 F/R/A/S 四段里的任意一段"，而不是标记里有没有 model：
// 标记可能被人手工删掉，而条目正文才是"这份索引对内容做了断言"的证据。
func (p *project) hasTextEntries() bool {
	for _, e := range p.doc.Entries {
		if bodyHasText(indexfile.ParseBody(e)) {
			return true
		}
	}
	return false
}

func bodyHasText(b indexfile.Body) bool {
	return b.F != "" || b.A != "" || b.R != "" || len(b.S) > 0
}

// indexResult 是一次 sync 求值的全部结果。
type indexResult struct {
	doc      string
	srcID    string
	hasText  bool
	covered  int
	excluded int
	stats    syncStats
	vetoes   []indexfile.Rejected
	retired  []indexfile.Retired
	// mstats 是模型消耗账（M5 的 P1/P7）：调用数 / 缓存命中 / 输入输出 token。
	// 字段名不叫 stats——上面那个 syncStats 已经占了那个名字（条目计数）。
	mstats modelfile.Stats

	// failures 是整文件生成失败的文件（D28 的 F 类）。非空 ⇒ 一个字节都不写。
	failures []string
}

// syncStats 是摘要里的那几组计数（恒打印，与 status 同一个口径：
// 沉默的成功与"什么都没做"分不开）。
type syncStats struct {
	updated int // 有旧条目、正文被重新求值
	added   int // 覆盖集合里原本没有条目
	removed int // 条目被删掉（文件在目标状态里不存在，或被排除规则移出集合）
	kept    int // 正文一个字节都没动
	cascade int // 因反向引用级联而只改了 R
}

// syncOnce 求值一次并组出完整文档。**它不写任何东西**——写入由调用方在 I5 复核之后做。
func (p *project) syncOnce(ctx context.Context, ms *modelState, opts syncOpts) (*indexResult, error) {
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

	oldEntries, baselines := p.resolveEntries(s.covered)
	jobs, deleted := p.syncJobs(ctx, s, target, baselines, opts)

	builder := &bodyBuilder{ms: ms, now: time.Now()}
	entries, stats, failures := p.assembleSync(ctx, builder, s, target, opts, jobs, deleted, oldEntries)
	res := &indexResult{
		srcID:    target,
		covered:  len(s.covered),
		excluded: excludedTotal(s.excluded),
		stats:    stats,
		vetoes:   builder.vet,
		retired:  builder.tomb,
		mstats:   builder.modelStats(),
	}
	if len(failures) > 0 {
		// 有文件生成失败 → 部分成功的索引不可断言（§4.1 规则 3 的反面），**一个字节都不写**。
		// 但 `rejected.tsv` 的 **F 类记录必须落盘**：§6 的原文就是"该文件记失败进
		// rejected.tsv，**不写标记**"——记录本身就是用户唯一能看见"上次为什么没成功"
		// 的东西，把它和标记一起丢掉，等于让失败无声无息。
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

// syncJobs 决定"这次要动哪些文件"（§7.1 的输入）。
//
// 三类源，缺一不可：
//
//	① 状态迁移里的变化（git 用 diff --name-status，拿得到 A/D/R 状态位）
//	② **条目缺失或摘要坏掉**的文件——它们不在状态迁移里（提交之间没变），
//	   但索引对它们的断言是坏的。只处理①会让一个被手工改坏的摘要永远修不好
//	③ `--all`：覆盖集合内的全部文件（D37）
//
// 返回的 deleted 是"从旧状态消失的路径"：目标状态里没有条目、
// 或已经有条目的路径不在覆盖集合里。
func (p *project) syncJobs(
	ctx context.Context, s *snapshot, target string, baselines map[string]string, opts syncOpts,
) ([]syncJob, map[string]bool) {
	deleted := map[string]bool{}
	inCovered := make(map[string]struct{}, len(s.covered))
	for _, c := range s.covered {
		inCovered[c] = struct{}{}
	}
	for _, e := range p.doc.Entries {
		if _, ok := inCovered[e.Path]; !ok {
			deleted[e.Path] = true
		}
	}

	if opts.all {
		jobs := make([]syncJob, 0, len(s.covered))
		for _, path := range s.covered {
			jobs = append(jobs, syncJob{path: path, status: statusFromBaseline(baselines, path), force: true})
		}
		return jobs, deleted
	}

	if p.kind == indexfile.KindGit {
		changes, err := p.git.StatusBetween(ctx, p.marker.SrcID, target)
		if err != nil {
			// 拿不到状态位就**保守降级**：当作每个覆盖文件都要重做（§7.1 末）。
			// 这比"静默只处理零个文件"安全得多——后者会假装同步成功了。
			jobs := make([]syncJob, 0, len(s.covered))
			for _, path := range s.covered {
				jobs = append(jobs, syncJob{path: path, status: statusFromBaseline(baselines, path), force: true})
			}
			return jobs, deleted
		}
		byPath := make(map[string]source.FileChange, len(changes))
		for _, c := range changes {
			byPath[c.Path] = c
		}
		var jobs []syncJob
		for _, path := range s.covered {
			old, hasOld := p.entryFor(path)
			switch {
			case !hasOld:
				jobs = append(jobs, syncJob{path: path, status: 'A'})
			case !old.DigestOK:
				// ② 摘要缺失/非法 → 判为已变（§3.3），并且这次要把它修回来。
				jobs = append(jobs, syncJob{path: path, status: 'M'})
			default:
				if c, ok := byPath[path]; ok && c.Status != 'D' {
					jobs = append(jobs, syncJob{path: path, status: c.Status, oldPath: c.OldPath})
				}
			}
		}
		return jobs, deleted
	}

	// dir：没有历史可比，用"基线 vs 当前摘要"求变化（§9.1.3.1）。
	var jobs []syncJob
	for _, path := range s.covered {
		b, ok := baselines[path]
		switch {
		case !ok:
			jobs = append(jobs, syncJob{path: path, status: 'A'})
		case b != s.digests[path]:
			jobs = append(jobs, syncJob{path: path, status: 'M'})
		}
	}
	return jobs, deleted
}

// entryFor 按 §4.1.1 的兜底规则找某个路径的旧条目（与 resolveEntries 同口径）。
func (p *project) entryFor(path string) (indexfile.Entry, bool) {
	for _, e := range p.doc.Entries {
		if e.Path == path || e.HeaderPath() == path {
			return e, true
		}
	}
	return indexfile.Entry{}, false
}

// syncJob 是一个待处理文件。
type syncJob struct {
	path    string
	status  byte   // 'A' 'M' 'R'
	oldPath string // 仅 'R'：改名前的路径（旧内容要从那里读）
	force   bool   // `--all`：跳过分类，整份重做（D37）
}

// assembleSync 求值全部条目：变化文件重做、未变化文件原样、级联文件只改 R。
func (p *project) assembleSync(
	ctx context.Context, b *bodyBuilder, s *snapshot, target string, opts syncOpts,
	jobs []syncJob, deleted map[string]bool, oldEntries map[string]indexfile.Entry,
) ([]indexfile.Entry, syncStats, []string) {
	resolver := newRelationResolver(s.covered, p.goModule(ctx, revOrCurrent(opts.rev)))
	var stats syncStats
	var failures []string

	// ① 每个 job：读目标状态内容 +（git 下）旧状态内容 → 分类 → 正向引用。
	prepared := make([]preparedFile, 0, len(jobs))
	for _, job := range jobs {
		pf := preparedFile{job: job, lang: extract.Detect(job.path)}
		pf.body = indexfile.ParseBody(oldEntries[job.path])
		_, pf.hadEntry = oldEntries[job.path]

		src, err := p.src.Read(ctx, revOrCurrent(opts.rev), job.path)
		if err != nil {
			pf.readErr = err
			prepared = append(prepared, pf)
			continue
		}
		pf.newSrc = src
		pf.oldSrc = p.readOldSource(ctx, job)
		pf.plan = planFor(pf.oldSrc, pf.newSrc, pf.lang, job.force, job.status)
		if pf.plan.r {
			pf.forward = resolver.forward(job.path, pf.lang, pf.newSrc)
		}
		pf.oldForward = resolver.forward(oldPathOr(job), pf.lang, pf.oldSrc)
		prepared = append(prepared, pf)
	}

	// ② 反向引用（`[[…]]`）的增量：新增 + 移除。
	revAdd, revDel := reverseDelta(prepared)
	touched := make(map[string]bool, len(prepared))
	for _, pf := range prepared {
		touched[pf.job.path] = true
	}

	entries := make([]indexfile.Entry, 0, len(s.covered))
	for _, pf := range prepared {
		if pf.readErr != nil {
			// PRD §8："无权限读文件 → 跳过该文件并计入 rejected.tsv，其余继续 | exit 0"。
			b.veto(pf.job.path, "READ", pf.readErr.Error())
			if old, ok := oldEntries[pf.job.path]; ok {
				entries = append(entries, old) // 保留旧条目：删掉它反而制造一次 MISSING
			}
			continue
		}
		in := buildInput{
			path:    pf.job.path,
			digest:  s.digests[pf.job.path],
			lang:    pf.lang,
			plan:    pf.plan,
			oldBody: pf.body,
			oldSrc:  pf.oldSrc,
			newSrc:  pf.newSrc,
			forward: pf.forward,
		}
		in.reverse = mergeReverse(oldEntries[pf.job.path], pf.job.path, revAdd, revDel, deleted)
		e, err := b.build(ctx, in)
		if err != nil {
			// 整文件失败：记一条 F 类记录（它**阻塞**写标记，D28），
			// 并让整个运行以 exit 3 收场——部分成功的索引不可断言。
			b.veto(pf.job.path, "F:格式", err.Error())
			failures = append(failures, pf.job.path)
			continue
		}
		entries = append(entries, e)
		if pf.hadEntry {
			stats.updated++
		} else {
			stats.added++
		}
	}

	// ③ 未变化的文件：原样保留（I4 最小性——"一个字节都不应变"）。
	//    唯一例外是反向引用级联：邻居新增了 `[[我]]`，我必须跟着改 R。
	for _, path := range s.covered {
		if touched[path] {
			continue
		}
		old, ok := oldEntries[path]
		if !ok {
			continue // 既没有旧条目、也没进 job：留给下一次 sync
		}
		rev := mergeReverse(old, path, revAdd, revDel, deleted)
		if sameReverse(indexfile.ParseBody(old).R, rev) {
			entries = append(entries, old)
			stats.kept++
			continue
		}
		body := indexfile.ParseBody(old)
		body.R = mergeRelations(forwardOf(body.R), rev)
		e, err := indexfile.NewEntryWithBody(path, s.digests[path], body)
		if err != nil {
			failures = append(failures, path)
			continue
		}
		entries = append(entries, e)
		stats.cascade++
	}

	stats.removed = len(deleted)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, stats, failures
}

// readOldSource 读旧状态下的内容。只有 git 拿得到：dir 的 Read 忽略 rev，
// 返回的就是当前工作区——把它当"旧内容"会让 C0 判定永远成立（静默的假 CLEAN）。
func (p *project) readOldSource(ctx context.Context, job syncJob) []byte {
	if p.kind != indexfile.KindGit || !p.verifiable || job.status == 'A' {
		return nil
	}
	old, err := p.src.Read(ctx, p.marker.SrcID, oldPathOr(job))
	if err != nil {
		// 旧状态里读不到（改名后旧路径已不存在、或摘要与内容不同步）→
		// 当作"没有旧内容"，分类会保守降级为全量重做。
		return nil
	}
	return old
}

func oldPathOr(job syncJob) string {
	if job.oldPath != "" {
		return job.oldPath
	}
	return job.path
}

// preparedFile 是一个已读入内容的待处理文件。
type preparedFile struct {
	job        syncJob
	body       indexfile.Body
	hadEntry   bool
	lang       extract.Lang
	plan       filePlan
	newSrc     []byte
	oldSrc     []byte
	forward    []string
	oldForward []string
	readErr    error
}

// reverseDelta 求反向引用的增量：谁新增了对我的引用、谁撤掉了。
//
// ⚠️ **移除方向依赖旧内容**，而 dir 读不到旧内容（冻结文档 §2 末的说明）。
// 所以 dir 下只能"加"不能"减"——这是已知的残留，靠 `sync --all` 收敛
// （全量重做时整个反向表都从新内容重算）。git 下两个方向都成立。
func reverseDelta(prepared []preparedFile) (add, del map[string]map[string]bool) {
	add = map[string]map[string]bool{}
	del = map[string]map[string]bool{}
	mark := func(m map[string]map[string]bool, target, src string) {
		if m[target] == nil {
			m[target] = map[string]bool{}
		}
		m[target][src] = true
	}
	for _, pf := range prepared {
		for _, t := range pf.forward {
			mark(add, t, pf.job.path)
		}
		for _, t := range pf.oldForward {
			if !containsStr(pf.forward, t) {
				mark(del, t, pf.job.path)
			}
		}
	}
	return add, del
}

// mergeReverse 组出某个文件最终的反向引用列表：
// 旧值 −（撤销的 + 已删除的）+ 新增，排序去重。
//
// 「已删除的」靠 deleted 过滤——一个被删掉的文件不能继续挂在别人的 R 里
// （那是"引用了一个不存在的路径"，比缺一条关系更糟：它让读取方去找一个没有的文件）。
func mergeReverse(
	old indexfile.Entry, path string, add, del map[string]map[string]bool, deleted map[string]bool,
) []string {
	_, oldReverse := parseRelations(indexfile.ParseBody(old).R)
	set := map[string]bool{}
	for _, s := range oldReverse {
		if deleted[s] {
			continue
		}
		if d := del[path]; d != nil && d[s] {
			continue
		}
		set[s] = true
	}
	for s := range add[path] {
		if s != path && !deleted[s] {
			set[s] = true
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// sameReverse 报告"新的反向列表"与条目里已有的反向引用是否完全一致。
func sameReverse(oldR string, next []string) bool {
	_, old := parseRelations(oldR)
	return equalStrings(old, next)
}

// forwardOf 取出 R 文本里的正向部分（反向部分由 mergeReverse 重新给）。
func forwardOf(r string) []string {
	forward, _ := parseRelations(r)
	return forward
}

// formatIndex 组装完整文档。标记里的 model/prompt **只在真有正文时写**——
// 没有正文 = 这份索引不是模型生成的（§4.1），写上去反而是一句假话。
func (p *project) formatIndex(res *indexResult, entries []indexfile.Entry, ms *modelState) (string, error) {
	m := indexfile.Marker{
		Version: indexfile.MarkerVersion,
		SrcKind: p.kind,
		SrcID:   res.srcID,
		Cov:     p.rules.Fingerprint(),
	}
	if res.hasText {
		// 降级模式下 ms.model 是配置里的默认模型名；这里用 cfg.Name 而不是
		// ms.model，因为"标记写什么"取决于**当前配置**，而"是否降级"只影响这次跑不跑模型。
		m.Model, m.Prompt = ms.cfg.Name, modelfile.PromptVersion
	}
	return indexfile.FormatDoc(m, entries)
}

// appendStateFiles 追加 rejected.tsv 与 retired.tsv（§2 布局，纯追加）。
func (p *project) appendStateFiles(res *indexResult) error {
	dir := p.stateDir()
	for _, v := range res.vetoes {
		if err := indexfile.AppendRejected(dir, v); err != nil {
			return err
		}
	}
	for _, t := range res.retired {
		if err := indexfile.AppendRetired(dir, t); err != nil {
			return err
		}
	}
	return nil
}

// modelStatsText 渲染模型消耗账（build 与 sync 共用一份文案）。
//
// 两个命令各写一遍必然漂移——与 J2「数字与文本模式来自同一套计数函数」是同一条理由。
// **语义**（M5 的 P1/P7）：`模型调用` 是发出去的请求数（含失败），provider 按它计费；
// `token` 只在成功响应里有值。引用成本时先说清按请求还是按文件——真机实测两者差 2 倍。
func modelStatsText(s modelfile.Stats) string {
	return fmt.Sprintf("模型调用 %d（缓存命中 %d）| tokens 输入 %d / 输出 %d",
		s.Calls, s.Hits, s.InputTokens, s.OutputTokens)
}

// writeIndexReport 打出一行摘要。
func writeIndexReport(w io.Writer, ms *modelState, res *indexResult) {
	mode := "增量"
	if ms.degraded {
		mode = "降级（无模型）"
	}
	fmt.Fprintf(w,
		"已更新索引（%s）：覆盖 %d 个文件 | src_id %s | 更新 %d 新增 %d 删除 %d 未变 %d 级联 %d | 丢弃 %d 退役 %d | %s | 排除 %d\n",
		mode, res.covered, res.srcID, res.stats.updated, res.stats.added, res.stats.removed,
		res.stats.kept, res.stats.cascade, len(res.vetoes), len(res.retired),
		modelStatsText(res.mstats), res.excluded)
}

// targetID 求值"这次要索引到哪个状态"（D30）。
func (p *project) targetID(ctx context.Context, rev string) (string, error) {
	if rev == "" {
		id, err := p.src.Identify(ctx)
		if err != nil {
			return "", err
		}
		return id, nil
	}
	if p.kind != indexfile.KindGit {
		return "", fmt.Errorf("%w：%s backend %s", errBadTarget, p.kind, revUnsupportedReason(p.kind))
	}
	// 解析成**完整的提交 sha**：把短 sha 或 tag 写进标记会让 src_id 的语义
	// 依赖"那个名字此刻指向什么"——而 tag 会移动，标记是断言。
	full, err := p.git.ResolveCommit(ctx, rev)
	if err != nil {
		return "", err
	}
	if full == "" {
		return "", fmt.Errorf("%w：%s 不是本副本上的提交", errBadTarget, rev)
	}
	return full, nil
}

// revOrCurrent 把"空 rev"翻译成 source.Current（git 下是 HEAD）。
func revOrCurrent(rev string) string {
	if rev == "" {
		return source.Current
	}
	return rev
}

// goModule 读目标状态下的 go.mod 里的 module 路径（关系解析要用它剥前缀）。
//
// 从**目标状态**读而不是从工作区读：`sync --rev R` 时工作区可能与 R 不同，
// 而 R 才是条目描述的那个状态。读不到不是错误——不是 Go 项目，或 go.mod
// 不在覆盖集合里，两种情况下 goModule 为空，Go 的绝对导入一律解析不出来。
func (p *project) goModule(ctx context.Context, rev string) string {
	raw, err := p.src.Read(ctx, rev, "go.mod")
	if err != nil {
		return ""
	}
	return readGoModule(string(raw))
}

// statusFromBaseline 在缺少状态位时给出一个保守的状态（dir 与降级路径用）。
func statusFromBaseline(baselines map[string]string, path string) byte {
	if _, ok := baselines[path]; !ok {
		return 'A'
	}
	return 'M'
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// writeFileGenFailed 处理"有文件整份生成失败"（D28 的 F 类）：
// **先把 F 类记录追进 rejected.tsv，再 exit 3 且不写 INDEX.md**。
//
// 顺序是有讲究的：记录先落盘，用户下次 `idx status --why` 能看到
// "上次是哪几个文件没生成出来"；而 INDEX.md 一个字节都不动
// （部分成功的索引不可断言，§4.1 规则 3 的反面 + I5′）。
// 已算出的模型产物留在内容寻址缓存里，重跑续做——这就是"可重试"的落地。
// writeFileGenFailed 报告整文件失败（D28 的 F 类）：**不写索引**，exit 3。
//
// M5 的 P5：真机验收里第一次把模型名写错，用户看到的只有一行
// `整文件生成失败 2 个（不写索引，产物已进缓存，可重跑续做）`——真因
// （`HTTP 400: The supported API model names are deepseek-flash, …`）埋在
// `.git/idx/rejected.tsv` 里，而"可重跑续做"对**配置类错误是误导**：
// 改配置之前重跑永远不会成功。所以这里分两类讲。
func writeFileGenFailed(p *project, ms *modelState, stderr io.Writer, res *indexResult) int {
	if err := p.appendStateFiles(res); err != nil {
		fmt.Fprintf(stderr, "写入状态文件失败: %v\n", err)
	}

	snippets := failureSnippets(res, maxFailureSnippets)

	if isConfigClassFailure(res) {
		fmt.Fprintf(stderr, "整文件生成失败 %d 个（不写索引）: %s\n",
			len(res.failures), strings.Join(res.failures, "; "))
		printSnippets(stderr, snippets)
		fmt.Fprintf(stderr,
			"这不是内容问题：检查本机配置 [model] 的 base_url / name（当前 name=%q）。"+
				"修好后重跑即可——已成功的文件走了内容寻址缓存，不必重算。\n", ms.cfg.Name)
		return exitGenFail
	}

	fmt.Fprintf(stderr, "整文件生成失败 %d 个（不写索引，产物已进缓存，可重跑续做）: %s\n",
		len(res.failures), strings.Join(res.failures, "; "))
	printSnippets(stderr, snippets)
	fmt.Fprintf(stderr, "明细见 %s（或 `idx status --why`）\n", filepath.Join(p.stateDir(), "rejected.tsv"))
	return exitGenFail
}

// maxFailureSnippets 是打到屏幕上的原始错误条数上限。
//
// 2 条够定位（同一个配置错误会在每个文件上复制一遍），再多只会把真正有用的那一行淹掉；
// 完整明细永远在 rejected.tsv 里。
const maxFailureSnippets = 2

// failureSnippets 取最多 n 条**整文件失败**的原始摘要（去重：同一个配置错误
// 会在 N 个文件上原样重复，打 N 遍没有意义）。
//
// vetoes 里同时躺着闸门丢弃（G1/G2/S3）与整文件失败（Gate 形如 `F:格式`），
// 这里只要后者——前者不阻塞写标记（R7），报错了反而误导。
func failureSnippets(res *indexResult, n int) []string {
	failed := map[string]bool{}
	for _, f := range res.failures {
		failed[f] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, v := range res.vetoes {
		if !failed[v.Path] || seen[v.Text] {
			continue
		}
		seen[v.Text] = true
		out = append(out, v.Text)
		if len(out) == n {
			break
		}
	}
	return out
}

// isConfigClassFailure 判断这次失败是不是**配置类**（而不是内容类）。
//
// 判据是 client 层固定会写进错误文本的东西：`HTTP 4xx`（认证失败 / 模型名不对 /
// base_url 写错都会落在这里）。字符匹配看起来脆，但它匹配的是**我们自己**
// 在 client.go 里拼的固定前缀（`模型请求失败：HTTP %d：`），且只用于
// "多打一句配置指引"这个附加动作——判错的代价是多一句提示，不是漏报失败。
func isConfigClassFailure(res *indexResult) bool {
	for _, v := range res.vetoes {
		if strings.Contains(v.Text, "模型请求失败：HTTP 4") {
			return true
		}
	}
	return false
}

// printSnippets 把原始错误摘要逐条打到 stderr（缩进两格，与 status 的明细同风格）。
func printSnippets(w io.Writer, snippets []string) {
	for _, s := range snippets {
		fmt.Fprintf(w, "  %s\n", s)
	}
}

// revUnsupportedReason 说明为什么这个 backend 不接受 `--rev`。
//
// 两个 backend 的理由**不同**，所以不能合并成一句"不支持"——用户看到的不同措辞
// 决定他下一步做什么：dir 下他应当接受"没有历史"这件事；svn 下他应当知道
// 这是**尚未实现**，而不是原理上做不到。
func revUnsupportedReason(kind indexfile.Kind) string {
	if kind == indexfile.KindDir {
		return "没有 revision 概念"
	}
	return "按修订枚举尚未实现（历史枚举走 svn export，未在大树上实测；见 docs/plan/M3-svn.md 的 P7）"
}
