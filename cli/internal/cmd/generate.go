package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HosheaLi/idx/internal/entry"
	"github.com/HosheaLi/idx/internal/extract"
	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/modelfile"
)

// errFileGenFailed 表示**整文件生成失败**（D28 的 F 类）：调用方据此不写标记并 exit 3。
//
// 它与"闸门丢弃单条 S"是两件事：后者只进 rejected.tsv，**不影响标记**
// （§4.1 规则 3——按实测丢弃率 G1 2/16、G2 仅 9/16 特异，把丢一条当整体失败，
// 标记几乎永远写不进去）。
var errFileGenFailed = errors.New("整文件生成失败")

// binarySniffBytes 是二进制检测的窗口（§9.1.2：前 8 KB 含 NUL 字节 → 跳过）。
const binarySniffBytes = 8 << 10

// filePlan 是"这个文件这次动哪些字段"（§7.1 的落地版，见冻结文档 D25）。
//
// ⚠️ **C3 是 C1 的子情形，不是兄弟**：按 §7.1 的表逐行枚举，C3 的判据
// （"导入集合变、其余接口未变"）完全包含在 C1 里，C3 永远不可达；
// 而照表读会在"改了导入又改了函数体"时不重写 F——那就是一条陈旧职责。
// 这里把 F 的动作统一（任何非 C0 都重写），R 的动作由"导入是否变"决定。
type filePlan struct {
	class   extract.Class
	keepAll bool // C0：正文一个字节都不动（只更新摘要）
	f       bool // F 重写
	a       bool // A 重算
	r       bool // R 重算（并触发邻居级联）
	s       bool // S 逐条验锚点
}

// planFor 求值一次字段计划。纯函数，零 IO、零模型。
//
// force（`--all` / `build`）跳过分类，直接全量重做——D37 把 `--all` 定义成
// "整份重建正文"，它必须能修好一份 prompt 版本已经变化的索引。
func planFor(oldSrc, newSrc []byte, lang extract.Lang, force bool, status byte) filePlan {
	if force || oldSrc == nil {
		return filePlan{class: extract.C4, f: true, a: true, r: true, s: true}
	}
	// C4 优先于一切：新增/删除/改名是"全部重做 + [[引用]] 重定向"（§7.1）。
	if status == 'A' || status == 'D' || status == 'R' || status == 'C' {
		return filePlan{class: extract.C4, f: true, a: true, r: true, s: true}
	}
	// C0：去注释归一化后相同 → 正文全保留，只更新标记与摘要（§7.1）。
	if extract.Normalize(oldSrc, lang) == extract.Normalize(newSrc, lang) {
		return filePlan{class: extract.C2, keepAll: true} // class 仅用于统计，keepAll 才是动作
	}
	class := extract.Classify(oldSrc, newSrc, lang, status)
	plan := filePlan{class: class, f: true, s: true}
	switch class {
	case extract.C1:
		// 只改实现体：A/R 保留，F 重写，S 验锚点。
	case extract.C3:
		plan.r = true
	default: // C2 / C4
		plan.a, plan.r = true, true
	}
	return plan
}

// buildInput 是"造一条条目"的全部输入。
//
// oldSrc 为 nil 有两种来源，动作相同（全量重做）：目录 backend 读不到历史，
// 以及文件在旧状态里并不存在。
type buildInput struct {
	path    string
	digest  string
	lang    extract.Lang
	plan    filePlan
	oldBody indexfile.Body
	oldSrc  []byte
	newSrc  []byte
	forward []string // R 的正向引用（由调用方用 relationResolver 解析）
	reverse []string // R 的反向引用（[[…]]，由调用方做级联）
}

// bodyBuilder 把一个文件变成一条条目：内容层 → 分类 → 模型/缓存 → 闸门 → 组装。
//
// **sync 与 build 共用这一条流水线**：两条写路径各写一遍生成逻辑，就会长出
// "build 过了闸门而 sync 没过"这类只在某一个命令上复现的缺陷。
type bodyBuilder struct {
	ms   *modelState
	now  time.Time
	vet  []indexfile.Rejected
	tomb []indexfile.Retired

	// hitsDegraded 只在**降级路径**（无模型，D36）里计数：那条路直接用缓存、
	// 不经过 modelfile.Generator（ms.gen == nil），所以账不能只记在 Generator 里。
	//
	// 真模型路径的账在 Generator 内部（它是"每一次真实请求"的唯一出口）——
	// M5 的 P1：计数长在调用方的方法里，重写那条路就绕开了它，provider 计费 787
	// 而 idx 自报 392。**账目必须与 HTTP 请求同生共死。**
	hitsDegraded int
}

// modelStats 汇总本次运行的模型消耗账（M5 的 P1/P7）。
//
// 两个来源相加：真模型路径在 Generator（每次请求的唯一出口），降级路径的命中
// 只能在这里数。**没有第三个来源**——这就是 P1 的修法要点。
func (b *bodyBuilder) modelStats() modelfile.Stats {
	var s modelfile.Stats
	if b.ms.gen != nil {
		s = b.ms.gen.Stats()
	}
	s.Hits += b.hitsDegraded
	return s
}

// build 造一条条目。返回 errFileGenFailed 表示**整文件失败**（调用方不写标记）。
func (b *bodyBuilder) build(ctx context.Context, in buildInput) (indexfile.Entry, error) {
	// ① C0：正文一个字节都不动（§7.1 的"全保留，只更新标记"）。
	//    摘要仍要按目标状态更新——它是可移植的漂移基线（§3.3），
	//    而不是"上次写入时的值"。
	//
	//    唯一的例外是反向引用：C0 只说明"我的内容没变"，而 `[[谁引用了我]]`
	//    是**邻居的函数**（§7.1 的 R 反向）。邻居变了我也得跟着改，否则
	//    一个新增的 import 永远不会出现在被引用方的 R 里。
	if in.plan.keepAll {
		body := in.oldBody
		if !sameReverse(body.R, in.reverse) {
			body.R = mergeRelations(forwardOf(body.R), in.reverse)
		}
		return indexfile.NewEntryWithBody(in.path, in.digest, body)
	}

	// ② 内容层（§9.1.2 + D39）。二进制**照建条目但不生成正文**：
	//    把它从覆盖集合里摘掉会让每次增删一个 png 都在 MISSING/ORPHAN 之间来回，
	//    而 R10 的验收正是"覆盖集合外的东西变化不算漂移"。
	if isBinary(in.newSrc) {
		b.veto(in.path, "BINARY", "前 8 KB 含 NUL 字节")
		return indexfile.NewEntry(in.path, in.digest)
	}
	src := in.newSrc
	if !utf8.Valid(src) {
		// §9.1.2：非法序列替换为 U+FFFD 并记入 rejected.tsv，**不中断**。
		b.veto(in.path, "NONUTF8", "正文含非法 UTF-8 序列，已替换为 U+FFFD")
		src = []byte(strings.ToValidUTF8(string(src), "\uFFFD"))
	}

	// ③ 降级（模型不可用，D36）：只查缓存，不生成。
	if b.ms.degraded {
		return b.fromCacheOnly(ctx, in, src)
	}

	// ④ S：旧条目里**锚点仍通过**的原样保留并优先占位（D26）。
	retained, retiredText := b.splitOldS(src, in)
	item, err := b.generate(ctx, in, src, retained, retiredText)
	if err != nil {
		return indexfile.Entry{}, err
	}

	body := indexfile.Body{F: item.F, FTruncated: item.FTruncated}
	body.S = toSLines(item.S)
	body.A = in.oldBody.A
	if in.plan.a {
		body.A = extract.Contract(src, in.lang)
	}
	// R：正向引用在 C1 下保留（§7.1"`A`/`R` 保留"），但反向引用**始终**跟着级联走——
	// 它是邻居的函数，与"我的内容变没变"无关。
	if in.plan.r {
		body.R = mergeRelations(in.forward, in.reverse)
	} else {
		body.R = mergeRelations(forwardOf(in.oldBody.R), in.reverse)
	}
	return indexfile.NewEntryWithBody(in.path, in.digest, body)
}

// splitOldS 把旧条目的 S 分成"保留"与"退役"两堆（D26/D27）。
//
// 判据（顺序承重）：
//   - **无锚点的 S?**：一律保留。它没有可失效的锚点，丢掉它等于每次 sync 都重掷骰子，
//     而 §5.4 要求"把产物冻结在首次生成上"。
//   - 有锚点且 `entry.Keep` 通过 → 保留（**不再过闸门**：它本来就是过了闸门的旧值）。
//   - 有锚点且不通过 → 退役：进 retired.tsv（它同时就是 §7.3 的待裁决队列），
//     并把原文放进 prompt 的"不要重复"清单（§7.3 的墓碑用途）。
//
// `plan.s` 为假（C0）时不会走到这里——C0 在 build 的①就返回了。
func (b *bodyBuilder) splitOldS(src []byte, in buildInput) (retained []entry.SItem, retiredText []string) {
	for _, s := range in.oldBody.S {
		if s.Anchor == "" || entry.Keep(src, in.path, s.Anchor) {
			retained = append(retained, entry.SItem{
				Text:      s.Text,
				Anchor:    s.Anchor,
				Uncertain: s.Uncertain,
			})
			continue
		}
		retiredText = append(retiredText, s.Text+" @"+s.Anchor)
		b.tomb = append(b.tomb, indexfile.Retired{
			Time:   b.now,
			Path:   in.path,
			Reason: "锚点消失",
			Text:   s.Text + " @" + s.Anchor,
		})
	}
	return retained, retiredText
}

// generate 走一次"模型 → 闸门"的升级流水线。
func (b *bodyBuilder) generate(
	ctx context.Context, in buildInput, src []byte, retained []entry.SItem, retiredText []string,
) (entry.Item, error) {
	draft, err := b.draft(ctx, in, src, nil, retiredText)
	if err != nil {
		return entry.Item{}, fmt.Errorf("%s: %w", in.path, err)
	}

	rw := genRewriter{ms: b.ms, oldF: b.rewriteSource(in), retired: retiredText}
	out, vetoes, err := entry.Upgrade(ctx, rw, entry.Input{
		Source:   src,
		Path:     in.path,
		Draft:    draft,
		Retained: retained,
	})
	b.recordVetoes(in.path, vetoes)
	if err != nil {
		// 闸门三步都过不了 → 整文件失败（D28 的 F 类）。
		// ⚠️ **不写标记**：一份"某些文件没有条目"的索引不可断言（§4.1 规则 3 的反面）。
		return entry.Item{}, fmt.Errorf("%s: %w: %w", in.path, errFileGenFailed, err)
	}
	return out, nil
}

// rewriteSource 是固定预算重写的输入 F（§7.2）。
//
// 只有**已有正文**的条目才给旧 F：给它，模型才会"在预算内重新表述、不追加"。
// 骨架条目（M1.5 建的、或二进制那条）没有 F，从头生成。
func (b *bodyBuilder) rewriteSource(in buildInput) string {
	if in.plan.class == extract.C4 {
		// C4（增/删/改名）与 `build` 是"重做"，不是"重写"——不给旧 F，
		// 否则模型会尽量沿用一份描述**另一个文件**的职责。
		return ""
	}
	return in.oldBody.F
}

// draft 取一次模型产出（attempt=1；failures 非空时是 attempt=2 的重写）。
func (b *bodyBuilder) draft(
	ctx context.Context, in buildInput, src []byte, failures []string, retiredText []string,
) (entry.Draft, error) {
	resp, err := b.ms.gen.Generate(ctx, modelfile.GenInput{
		Path:        in.path,
		Content:     src,
		Lang:        string(in.lang),
		OldF:        b.rewriteSource(in),
		RetiredText: retiredText,
		Failures:    failures,
	})
	if err != nil {
		return entry.Draft{}, err
	}
	return entry.Parse(resp.Text)
}

// fromCacheOnly 是降级路径（D36）：只查内容寻址缓存，命中就用，否则骨架。
//
// 它**永远不返回整文件失败**——降级模式下没有"生成失败"这回事，
// 因为压根没有生成。标记里不带 model/prompt（§4.1），所以骨架是诚实的。
func (b *bodyBuilder) fromCacheOnly(ctx context.Context, in buildInput, src []byte) (indexfile.Entry, error) {
	if b.ms.cache == nil {
		return indexfile.NewEntry(in.path, in.digest)
	}
	text, ok := b.cacheText(in, src)
	if !ok {
		return indexfile.NewEntry(in.path, in.digest)
	}
	draft, err := entry.Parse(text)
	if err != nil {
		b.veto(in.path, "CACHE", "缓存里的产物解析失败："+err.Error())
		return indexfile.NewEntry(in.path, in.digest)
	}
	if b.ms.gen == nil {
		// 降级时无法重写；闸门不过就保留骨架 + 记录（不阻塞标记，见 D36）。
		item, vetoes, uerr := entry.Upgrade(ctx, noRewrite{}, entry.Input{Source: src, Path: in.path, Draft: draft})
		b.recordVetoes(in.path, vetoes)
		if uerr != nil {
			return indexfile.NewEntry(in.path, in.digest)
		}
		return indexfile.NewEntryWithBody(in.path, in.digest, b.assemble(in, item))
	}
	return indexfile.NewEntry(in.path, in.digest)
}

// cacheText 按 §5.4 的键查缓存（内容 + prompt 版本 + 模型名 + attempt）。
func (b *bodyBuilder) cacheText(in buildInput, src []byte) (string, bool) {
	sum := sha256.Sum256(src)
	key := modelfile.Key(hex.EncodeToString(sum[:]), modelfile.PromptVersion, b.ms.cfg.Name, 1)
	if text, ok := b.ms.cache.Get(key); ok {
		b.hitsDegraded++
		return text, true
	}
	return "", false
}

// assemble 把 entry.Item 拼成可写入的 Body（A/R 沿用旧值）。
func (b *bodyBuilder) assemble(in buildInput, item entry.Item) indexfile.Body {
	body := indexfile.Body{F: item.F, FTruncated: item.FTruncated, A: in.oldBody.A, R: in.oldBody.R}
	body.S = toSLines(item.S)
	if in.plan.a {
		body.A = extract.Contract(in.newSrc, in.lang)
	}
	if in.plan.r {
		body.R = mergeRelations(in.forward, in.reverse)
	}
	return body
}

func (b *bodyBuilder) veto(path, gate, text string) {
	b.vet = append(b.vet, indexfile.Rejected{Time: b.now, Path: path, Gate: gate, Text: text})
}

func (b *bodyBuilder) recordVetoes(path string, vs []entry.Veto) {
	for _, v := range vs {
		b.veto(path, v.Gate, v.Text)
	}
}

// noRewrite 是降级路径的 Rewriter：它**只能失败**。
//
// 这不是占位符而是断言：降级模式下没有模型，"带失败反馈重写一次"在物理上不可行。
// 让它返回明确错误，比让它返回空串（那会静默产出一个没有 F 的条目）安全得多。
type noRewrite struct{}

func (noRewrite) Rewrite(context.Context, entry.Input, []string) (entry.Draft, error) {
	return entry.Draft{}, errors.New("模型未配置：无法重写（D36）")
}

// genRewriter 把 modelfile.Generator 适配成 entry.Rewriter。
//
// 为什么适配器在 cmd 而不是让 modelfile import entry（冻结文档 §3.5）：
// entry 是纯函数包、modelfile 是 IO 包，依赖方向应当指向纯函数。
// 而 cmd 本来就同时 import 两者，适配器放这里等于零额外耦合。
type genRewriter struct {
	ms      *modelState
	oldF    string
	retired []string
}

func (r genRewriter) Rewrite(ctx context.Context, in entry.Input, failures []string) (entry.Draft, error) {
	resp, err := r.ms.gen.Generate(ctx, modelfile.GenInput{
		Path:        in.Path,
		Content:     in.Source,
		Lang:        string(extract.Detect(in.Path)),
		OldF:        r.oldF,
		RetiredText: r.retired,
		Failures:    failures,
	})
	if err != nil {
		return entry.Draft{}, err
	}
	return entry.Parse(resp.Text)
}

func toSLines(items []entry.SItem) []indexfile.SLine {
	if len(items) == 0 {
		return nil
	}
	out := make([]indexfile.SLine, 0, len(items))
	for _, s := range items {
		out = append(out, indexfile.SLine{Text: s.Text, Anchor: s.Anchor, Uncertain: s.Uncertain})
	}
	return out
}

// isBinary 报告内容是否应当在内容层被跳过（§9.1.2：前 8 KB 含 NUL 字节）。
//
// 只看头 8 KB：一个文本文件里出现 NUL 几乎必然是编码错误，
// 而"整个文件里有没有 NUL"要读完整份内容，代价与收益不成比例。
func isBinary(src []byte) bool {
	head := src
	if len(head) > binarySniffBytes {
		head = head[:binarySniffBytes]
	}
	for _, b := range head {
		if b == 0 {
			return true
		}
	}
	return false
}
