package entry

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// 两条格式约束的数字与两条闸门列的取值，全部**逐字来自规格**：
//
//   - maxFWidth=40 / maxFTolerated=55：ARCHITECTURE §6 末"`F` ≤40 字（显示宽度）…
//     但预算按 55 字算" + D22（40 是判据、55 是容忍上限，40×1.375）
//   - maxSLineWidth / maxSItems：§6 末"`S` ≤2 条、每条 ≤60 字" + D23
//
// 它们是**判据**不是偏好：改一个数字就是改规格，且会有测试立刻现形。
//
// M5 的 P2（2026-10-15）把 S 的长度改成**两级**（与 F 的 40/55 同一形状）：
//
//	prompt 里仍请模型按 **60** 写   ← 目标（质量压力），见 modelfile/prompt.go
//	闸门在 **100** 才丢弃该条        ← 容忍上限（本常量）
//
// 改之前 60 同时是"触发一次重写"的判据：真机实测模型自然产出**中位 72**，
// 于是 360/503 条 S 被打回，而**每次打回都是一次真实计费调用**——RepoA 上
// 392 个文件烧掉 787 次请求，其中约 393 次花在"把 72 宽的约束改短"上，
// 而重写几乎不改长度（实测 attempt=2 仍大量落在 61–124）。
// S 超长是"内容丰富"，不是"格式错了"，反馈修不好它。
const (
	maxFWidth     = 40  // F 的显示宽度判据：>40 触发一次带反馈重写（D22）
	maxFTolerated = 55  // F 的容忍上限：重写后仍 >55 才截断（D22）
	maxSLineWidth = 100 // 单条 S 行（含锚点）的显示宽度**闸门**上界（D23 + M5 的 P2）
	maxSItems     = 2   // S 的条数上界（§6 末 + D23）
)

// 顿号是 G3 唯一的机械判据：§6 判"`、` 出现 < 2 次"，而"是否可截"
// 取决于**有没有**顿号可截（§6 的三步升级第 2/3 步）。
const enumerationMark = "、" // U+3001，中文顿号

// Input 是一次升级的全部输入。
type Input struct {
	Source   []byte  // 新代码内容（G1/G2 的存在性与特异性的唯一依据）
	Path     string  // 相对路径（G2③ 的基名与扩展名从这里取）
	Draft    Draft   // 模型首次输出
	Retained []SItem // 锚点仍通过的旧 S：优先占位，零模型调用（D26）
}

// Rewriter 是"带失败反馈重写一次"的能力（§6 G3 第 1 步的 attempt=2）。
//
// 由调用方注入（modelfile.Generator）：entry 只做判定，不做网络——
// 于是三条闸门可以在没有任何模型的情况下被逐条单测。
//
// ⚠️ **被调用时 attempt 必须是 2**，且它要进 modelfile 的缓存键：否则内容寻址
// 缓存会命中同一份失败产物，那次重写就变成空操作（§6 G3 第 1 步的原文）。
// 这个值不由 entry 决定（entry 不持有重写状态），由适配层在调用点上给出。
type Rewriter interface {
	Rewrite(ctx context.Context, in Input, failures []string) (Draft, error)
}

// Upgrade 跑完 §6 的全部闸门与格式约束，产出可写入的 Item。
//
// 返回的 []Veto 由调用方写进 rejected.tsv（D28 的 S 类）；
// 返回的 error 表示**整文件生成失败**（F 最终不可用，Veto 里同时有 F 类记录），
// 调用方据此不写标记并 exit 3。
//
// 顺序**必须**是（冻结文档 §3.1）：`F` 格式（长度、CJK）→ `S` 条数与长度 →
// `Retained` 占位 → 模型新 `S` 逐条过 G1/G2 → 填剩余空位。
// 理由：先做零成本的格式检查，再花那次（唯一的一次）重写调用。
// 顺序的判据是外部的：F 已作废时，不该再为 S 花掉任何一次重写。
func Upgrade(ctx context.Context, rw Rewriter, in Input) (Item, []Veto, error) {
	vetos := []Veto{}

	// ① F 的格式约束与 G3：**唯一**一次重写预算（长度、顿号、CJK 三类失败共用它）。
	//    M5 的 P2 之后 S 不再参与这个预算——它只留给"给一次反馈就能修好"的 F 失败。
	f, truncated, fErr := resolveF(ctx, rw, in)
	if fErr != nil {
		// F 类失败：整文件生成失败，Veto 里同时留 F 类记录（D28）。
		vetos = append(vetos, Veto{Gate: "F3:非中文", Text: in.Draft.F})
		return Item{S: []SItem{}}, vetos, fErr
	}
	// 归一化空切片而不是 nil：调用方与 E2E 用 reflect / 序列化断言，
	// nil 与空切片是两种东西，而这里的差别对读取方毫无信息量。
	item := Item{F: f, FTruncated: truncated, S: []SItem{}}

	// ② S 的条数与长度（D23）——比闸门便宜，先做，且**不花模型调用**（M5 的 P2）。
	draftS, sVetos := trimDraftS(in)
	vetos = append(vetos, sVetos...)

	// ③ Retained 占位：它们是通过过的旧值，**不再过闸门**（§3.1）。
	item.S = append(item.S, filterRetained(in.Retained, &vetos)...)

	// ④ 模型新 S 逐条判定，只填剩余空位。
	item.S, vetos = placeDraftS(in, draftS, item.S, vetos)
	return item, vetos, nil
}

// placeDraftS 把模型新产出的 S 放进剩余空位，返回新的 S 列表与追加的 Veto。
//
// 三条分支（Lead 2026-10-13 更正，冻结文档 §3.1 已同步）：
//
//	带锚点且过 G1/G2 → S:（Uncertain=false）
//	带锚点但不过     → 丢弃 + Veto（§6 明确）
//	不带锚点         → 保留为 S?:（Uncertain=true），**不丢弃**
//
// 第三条是要点：`S?` 是"给不确定性一个语法位置"（§4.2）。G1/G2 约束的是
// **带锚点的条目**；对一条本来就没有锚点的约束，丢掉它等于把可能真实的约束
// 变成零信息，而 `S?:` 已经诚实地告诉读者"这条要你自己核实"。
//
// **同一条 S 去重**（集成实测缺陷的修复）：与"已见过的那一条"**渲染行**相同的
// 模型 S **跳过**（文本 `TrimSpace` 后比较，锚点也参与）。现场是 `sync --all`：
// `build` 产出的那条进 `Retained` 占第 1 格，模型又给出一模一样的一条，
// 于是填进第 2 格，`INDEX.md` 里同一行出现两次——而 `--all` 是整份重建，
// 每次重跑都产生 diff（§4.1 第 2 条：索引不能自己动）。
//
// ⚠️ **为什么比较的是渲染行（文本 + 锚点），而不是只比文本**（2026-10-13 实测反例）：
// 只比文本时，"同文本 + 不同锚点"会让**幂等性**失效——`Retained=[{文本,alpha}]`
// 时保留 `alpha`，而 `Retained=[]` 时放行 `beta`，同一次 `--all` 的产物因此不同：
//
//	基准（无 Retained）：S=[{Text:"约束文本" Anchor:"beta"}]
//	带 Retained        ：S=[{Text:"约束文本" Anchor:"alpha"}]
//
// 锚点是文本的一部分——模型完全可能对同一条约束换个锚点再报一次，那是**两条**
// 不同的 S（锚点是它绑定的证据）。只比文本还会顺手压掉"同文本、不同证据"的
// 合法条目。所以去重键取 `SItem` 的渲染行，而不是裸文本。
//
// 跳过**不记 Veto**：重复不是"闸门拒绝"，是"这一次没有新东西"，记进
// rejected.tsv 只会让状态文件堆垃圾。
//
// 空位不够时不静默丢：按 D23 的"其余记 rejected.tsv"记 S4:条数。
func placeDraftS(in Input, draftS []string, placed []SItem, vetos []Veto) ([]SItem, []Veto) {
	mainType := MainType(in.Source, in.Path)
	// seen 记**所有处理过的行**，包括：
	//   - 全部 Retained（含被长度约束丢弃的）——它们已经占过位或已被丢弃；
	//   - 本批 draft 里处理过的每一条（含被闸门/长度丢弃的）。
	//
	// 为什么必须含"被丢弃的"：否则 `Retained=[X]` 与 `Retained=[]` 两个方向会分岔
	// ——X 被 G2② 丢弃时，一边空、一边把同一行再放进来一次（2026-10-13 实测）。
	// 去重键与最终产物同构（渲染行），幂等才成立。
	seen := make([]string, 0, len(in.Retained)+len(placed)+len(draftS))
	for _, s := range in.Retained {
		seen = append(seen, renderSLine(s))
	}
	for _, s := range placed {
		seen = append(seen, renderSLine(s))
	}
	for _, line := range draftS {
		key := strings.TrimSpace(line)
		if containsLine(seen, key) {
			continue
		}
		seen = append(seen, key)
		if len(placed) >= maxSItems {
			vetos = append(vetos, Veto{Gate: "S4:条数", Text: line})
			continue
		}
		text, anchor := SplitSLine(line)
		if anchor == "" {
			placed = append(placed, SItem{Text: text, Uncertain: true})
			continue
		}
		v, ok := checkAnchor(in.Source, anchor, mainType)
		if !ok {
			// Veto 记**整行原文**：只记裸锚点会让 rejected.tsv 里看不出
			// 模型给的是哪一条约束，归因就断了（§6 的"原因可查"）。
			v.Text = line
			vetos = append(vetos, v)
			continue
		}
		placed = append(placed, SItem{Text: text, Anchor: anchor})
	}
	return placed, vetos
}

// containsLine 判定一个渲染行是否已在 seen 里（两侧都 TrimSpace）。
func containsLine(seen []string, line string) bool {
	for _, s := range seen {
		if strings.TrimSpace(s) == line {
			return true
		}
	}
	return false
}

// resolveF 处理 §6 G3 的三步升级与 D22 的两个长度数字，返回最终可用的 F。
//
// 三步的终点都明确（§6 原文）：
//  1. 带失败反馈重写一次（attempt=2）；
//  2. 再不过且原因是"顿号 ≥2" → 截断至首个 `、` 前，置 FTruncated；
//  3. 再不过且原因是"非中文" → 整个 F 作废（Veto{F3:非中文} + error）。
//
// D22 的两个数字与 G3 是**两条独立判据**，一次重写同时服务于它们：
// >40 或 顿号≥2 或 无 CJK 任一成立就触发 attempt=2；重写后 >55 才截断，
// 40–55 之间不截断（为那段英文技术名词剁掉标识符得不偿失）。
func resolveF(ctx context.Context, rw Rewriter, in Input) (string, bool, error) {
	f := strings.TrimSpace(in.Draft.F)
	f = rewriteForF(ctx, rw, in, f)

	// 终态判定：非中文且**没有顿号可截** → 丢弃整个 F（§6 第 3 步）。
	//
	// 重写失败（rw 报错）落在这里而不是上面：终态只由"截不掉"决定，
	// 不能由"重写没成功"决定——否则一条带顿号、可截断降级的 F 会因为
	// 一次网络抖动变成整文件失败，而那与 G3 的三步终点（截断在前、作废在后）矛盾。
	if !hasCJK(f) {
		return "", false, fmt.Errorf("%w（原文 %q）", errFNoCJK, f)
	}
	return truncateF(f)
}

// rewriteForF 在有需要时发起那次（唯一的）attempt=2 重写，返回重写后的 F。
//
// 重写失败时**原样返回旧值**：失败信息不吞（调用方需要它），但也不改变
// "F 还值不值得留"的判定——那是 truncateF 与 hasCJK 的事。三处调用方
// 各自取所需：
//   - 全英文 + 重写成功 → 拿到中文，通过；
//   - 全英文 + 重写失败（或 rw 为 nil）→ 旧值仍然全英文 → 终态作废；
//   - 顿号 ≥2 + 重写失败 → 旧值含顿号且含 CJK → 截断降级（§6 第 2 步的出口）。
//
// rw 为 nil（调用方没配模型）时跳过：没有重写能力不等于整文件失败，
// 能降级就降级（§4.2 的 F!）。
func rewriteForF(ctx context.Context, rw Rewriter, in Input, f string) string {
	failures := fingerprintFailures(f)
	terminal := terminalFReason(f)
	if (len(failures) == 0 && terminal == "") || rw == nil {
		return f
	}
	// 反馈段必须把两类问题都带上：模型只知道"太长"而不知道"没有中文"，
	// 就会把超长的那句删短了再交回来（§6 G3 第 1 步的"带失败反馈"）。
	if terminal != "" {
		failures = append(append([]string(nil), failures...), terminal)
	}
	next, err := rw.Rewrite(ctx, in, failures)
	if err != nil {
		return f
	}
	// 重写方给出空 F 时**不采纳**：空 F 的含义是"生成失败"（Item.F 的零值语义），
	// 把它当"新值"会让整文件凭空失败，而旧值可能本来还能降级（顿号 ≥2 可截）。
	// 这不是吞错误——失败照旧由 hasCJK / truncateF 判定。
	if rewritten := strings.TrimSpace(next.F); rewritten != "" {
		return rewritten
	}
	return f
}

// truncateF 走完 G3 第 2 步与 D22 第 2 步的截断，返回最终 F 与 FTruncated。
//
// 两步的顺序与理由：
//   - 顿号 ≥2 → 先截到首个 `、` 前（G3 第 2 步，此时长度自然回落）；
//   - 再判长度 >55（D22：40 是判据、55 是容忍上限）→ 截到 ≤40。
//
// 不判"截断后为空"：任何 rune 宽度 ≤2，不可能第一个字符就装不下 40，
// 所以那条防线不可达——不可达的分支不是深度防御，是没人会维护的谎话。
func truncateF(f string) (string, bool, error) {
	truncated := false
	if countMarks(f) >= 2 {
		if i := strings.Index(f, enumerationMark); i >= 0 {
			f = strings.TrimSpace(f[:i])
			truncated = true
		}
	}
	if Width(f) > maxFTolerated {
		f, _ = truncateWidth(f, maxFWidth)
		truncated = true
	}
	return f, truncated, nil
}

// errFNoCJK 是"F 最终不可用"的哨兵：非中文（§6 G3 第 3 步）。
//
// 用哨兵而不是裸 errors.New：D28 要求 cmd 层把 F 类失败与 S 类丢弃分流
// （前者阻塞写标记、exit 3），靠字符串匹配分流太脆。
var errFNoCJK = errors.New("F 不含 CJK 且无法截断（G3 第 3 步：非中文直接判违规）")

// fingerprintFailures 返回"可重写修复"的 F 问题清单（长度、顿号枚举）。
//
// 它就是传给 Rewriter 的**失败反馈**（§6 G3 第 1 步的"带失败反馈重写一次"）。
// 反馈必须具体到"哪条判据、超了多少"：模型要改的是那一处，
// 一句"格式不对"会让 attempt=2 退化成一次昂贵的重试。
func fingerprintFailures(f string) []string {
	var out []string
	if w := Width(f); w > maxFWidth {
		out = append(out, fmt.Sprintf("F 显示宽度 %d 超过上限 %d", w, maxFWidth))
	}
	if n := countMarks(f); n >= 2 {
		out = append(out, fmt.Sprintf(
			"F 含 %d 处顿号枚举（「%s」），禁止枚举，总量必须 <2", n, enumerationMark))
	}
	return out
}

// terminalFReason 返回"重写才能救、救不回来就整文件失败"的 F 问题。
//
// 当前只有一条：**没有 CJK**（§6 G3："F 必须含 CJK 字符，非中文直接判违规，
// 防止模型改用英文逗号绕过本闸门"）。
func terminalFReason(f string) string {
	if strings.TrimSpace(f) == "" {
		return "F 为空"
	}
	if !hasCJK(f) {
		return "F 不含 CJK 字符（非中文直接判违规，§6 G3）"
	}
	return ""
}

// trimDraftS 落地 D23 的 S 条数与长度约束，返回可参与占位的 S 行原文。
//
// 两步的顺序不可换：先按条数取前 2 条（零成本），再对留下的逐条查长度。
//
// **这里不调模型**（M5 的 P2）：S 超长就地丢弃并记 `S3:长度`，不触发重写。
// 唯一的重写预算留给 F 的格式失败（顿号/长度/CJK）——那才是"给一次反馈就能修好"的。
func trimDraftS(in Input) ([]string, []Veto) {
	var vetos []Veto
	keep := in.Draft.S
	if len(keep) > maxSItems {
		for _, over := range keep[maxSItems:] {
			// D23：>2 条 → 取前 2 条，其余记 rejected.tsv。
			vetos = append(vetos, Veto{Gate: "S4:条数", Text: over})
		}
		keep = keep[:maxSItems]
	}

	out := make([]string, 0, len(keep))
	for _, line := range keep {
		v, veto := enforceSWidth(line)
		if veto != nil {
			vetos = append(vetos, *veto)
			continue
		}
		out = append(out, v)
	}
	return out, vetos
}

// enforceSWidth 对**单条** S 行做长度约束（D23）：宽度 >100 → 丢弃该条并记 Veto。
//
// M5 的 P2：这里**不再重写**。旧实现在这里调 rw.Rewrite（一次真实计费调用），
// 而真机数据说明它基本无效——360 条被打回的 S 全落在 61–124 宽，重写后的中位
// 仍在上限之上。"丢掉一条长约束"的代价远小于"每个文件多烧一次请求"。
func enforceSWidth(line string) (string, *Veto) {
	if Width(line) <= maxSLineWidth {
		return line, nil
	}
	return "", &Veto{Gate: "S3:长度", Text: line}
}

// filterRetained 把旧 S 放进结果：它们**不再过 G1/G2**（§3.1：它们是通过过的旧值），
// 但要过长度约束——超长的旧 S 与超长的模型 S 是同一种毛病，都是不可读的条目正文。
//
// ⚠️ 规格此处自相矛盾（§3.1"Retained …要过长度约束（重写后的内容无关，长度不变，
// 所以实际上恒过）"）：若旧 S 真的超长，"丢弃"与"恒过"无法同时成立。
// 这里取"丢弃并记 S3:长度"，理由：D23 已把 S3:长度 定为单条丢弃的闸门名，
// 且"闸门丢弃个别 S 不算失败"这条语义对旧值与新值应当一致（已记入报告）。
func filterRetained(retained []SItem, vetos *[]Veto) []SItem {
	out := make([]SItem, 0, len(retained))
	for _, s := range retained {
		if len(out) >= maxSItems {
			// 旧 S 也不会超过 2 条（它们来自上一轮的产物），这里只是防御：
			// 多出来的不静默丢，记 S4:条数。
			*vetos = append(*vetos, Veto{Gate: "S4:条数", Text: renderSLine(s)})
			continue
		}
		if Width(renderSLine(s)) > maxSLineWidth {
			*vetos = append(*vetos, Veto{Gate: "S3:长度", Text: renderSLine(s)})
			continue
		}
		out = append(out, s)
	}
	return out
}

// renderSLine 把 SItem 还原成它的行内原文（含 `@锚点`），用来做长度判定与 Veto 记录。
//
// 长度判据必须按**含锚点的整行**算：D23 与 §6 说的都是"S 行"，
// 而锚点是这一行的一部分（§5.3 的格式 `S: <约束> @<标识符>`）。
func renderSLine(s SItem) string {
	if s.Anchor == "" {
		return s.Text
	}
	return s.Text + " @" + s.Anchor
}

// hasCJK 报告字符串里有没有 CJK 字符（§6 G3："F 必须含 CJK 字符"）。
//
// 直接复用 Width 的宽字符判据：凡被算成 2 的字符都属于"CJK 与全角标点"
// 这一族。不另写一套 isCJK —— 两套判据迟早会漂移，而这里的差别
// （"「」算不算 CJK"）对闸门没有意义。
func hasCJK(s string) bool {
	for _, r := range s {
		if isWide(r) {
			return true
		}
	}
	return false
}

// countMarks 数顿号出现的次数（G3："`、` 出现 < 2 次"）。
func countMarks(s string) int {
	return strings.Count(s, enumerationMark)
}
