package entry

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// 两条格式约束的数字与两条闸门列的取值，全部**逐字来自规格**：
//
//   - MaxFWidth=100：M5 的 P9（2026-11-14）取代了 D22 的 40/55。prompt 里仍请模型
//     按 **40 显示宽度**写（**目标**，质量压力，见 modelfile/prompt.go），代码只设
//     **硬上限 100**：>100 才触发一次带反馈重写，仍 >100 才按**子句边界**截断。
//     旧口径把 40 当判据、55 当容忍上限，却在超 55 时截到 40——两刀都切在句子
//     中间，实测 14–34% 的 F 被切成半句，同时 73–83% 的文件为一个宽度超 40
//     各多烧一次计费请求（重写又改不短）。这与 S 的 60/100 是同一形状。
//   - maxSLineWidth / maxSItems：§6 末"`S` ≤2 条、每条 ≤60 字" + D23 + M5 的 P2。
//
// 它们是**判据**不是偏好：改一个数字就是改规格，且会有测试立刻现形。
const (
	// MaxFWidth 导出给 `status --json` 的 meta.capabilities：插件据此判断手里的
	// idx 二进制是不是 P9 之前的旧口径（那会把 F 截成 40 宽残句）。
	// 数字只能有一份——插件侧断言的是"≥100"，不是这里的字面量。
	MaxFWidth     = 100 // F 的显示宽度硬上限：>100 触发唯一一次重写，仍 >100 才按子句截断
	fTargetWidth  = 40  // prompt 里的目标值，只用于失败反馈文案（与 modelfile/promptBase 的 40 同步）
	maxSLineWidth = 100 // 单条 S 行（含锚点）的显示宽度**闸门**上界（D23 + M5 的 P2）
	maxSItems     = 2   // S 的条数上界（§6 末 + D23）
)

// 顿号是 G3 唯一的机械判据：§6 判"`、` 出现 < 2 次"。
//
// M5 的 P9 之后它**只触发重写、不再触发截断**：截在第一个顿号上等于把
// `甲、乙、丙` 变成 `甲`，与"F 只有一半"是同一类信息损失（见 truncateF）。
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

// resolveF 处理 §6 G3 的三步升级与 M5 的 P9（硬上限 100），返回最终可用的 F。
//
// 三步的终点都明确（§6 原文 + P9 修订）：
//  1. 带失败反馈重写一次（attempt=2）；
//  2. 再不过且原因是"顿号 ≥2" → **接受原文**（P9：不再截断，截在顿号上是信息损失）；
//  3. 再不过且原因是"非中文" → 整个 F 作废（Veto{F3:非中文} + error）。
//
// 长度与 G3 是**两条独立判据**，一次重写同时服务于它们：
// >100 或 顿号≥2 或 无 CJK 任一成立就触发 attempt=2；重写后 >100 才按子句边界截断，
// ≤100 一律原样保留（41–100 是模型自然产出的常态：非 F! 的中位宽度 47 / 44）。
func resolveF(ctx context.Context, rw Rewriter, in Input) (string, bool, error) {
	f := strings.TrimSpace(in.Draft.F)
	f = rewriteForF(ctx, rw, in, f)

	// 终态判定：非中文 → 丢弃整个 F（§6 第 3 步）。P9 之后顿号不再是任何截断出口。
	//
	// 重写失败（rw 报错）落在这里而不是上面：终态只由"还有没有 CJK"决定，
	// 不能由"重写没成功"决定——否则一条内容本身可用的 F 会因为一次网络抖动
	// 变成整文件失败。P9 之后长度与顿号都不再有"作废"这条出口。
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
//   - 顿号 ≥2 + 重写失败 → 旧值含顿号且含 CJK → **原样接受**（P9：不再截断）。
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
	// 把它当"新值"会让整文件凭空失败，而旧值本身可能仍然可用（宽度 ≤100 就照收）。
	// 这不是吞错误——失败照旧由 hasCJK / truncateF 判定。
	if rewritten := strings.TrimSpace(next.F); rewritten != "" {
		return rewritten
	}
	return f
}

// truncateF 落地 M5 的 P9：**只有超过硬上限才削减，且削减落在子句边界上**。
//
// 旧实现（D22）先把顿号枚举截到第一个 `、` 前、再把宽度 >55 的截到 ≤40。
// 两刀都切在句子中间，实测把 14–34% 的 F 变成"只有一半"的残句——而 F 是条目里
// 唯一由模型给出的语义字段，残句等于把它的价值清零。
//
// 现在的口径：
//   - 顿号枚举**不再截断**（只触发重写，见 fingerprintFailures）：截在顿号上
//     等于把 `甲、乙、丙` 变成 `甲`，是同一类信息损失；
//   - 宽度 >100 才截，落点取**前缀里最后一个子句边界**（见 truncateAtClause），
//     截完仍在硬上限内，并置 FTruncated（条目里写 `F!:`）。
//
// 不判"截断后为空"：truncateAtClause 自己就有下限（落点裁完仍须 ≥ limit/2，
// 否则退回按宽度截断），所以它返回的永远是一个非空、宽度 ≤limit 的前缀。
func truncateF(f string) (string, bool, error) {
	if Width(f) <= MaxFWidth {
		return f, false, nil
	}
	f, _ = truncateAtClause(f, MaxFWidth)
	return f, true, nil
}

// errFNoCJK 是"F 最终不可用"的哨兵：非中文（§6 G3 第 3 步）。
//
// 用哨兵而不是裸 errors.New：D28 要求 cmd 层把 F 类失败与 S 类丢弃分流
// （前者阻塞写标记、exit 3），靠字符串匹配分流太脆。
var errFNoCJK = errors.New("F 不含 CJK（G3 第 3 步：非中文直接判违规）")

// fingerprintFailures 返回"可重写修复"的 F 问题清单（长度、顿号枚举）。
//
// 它就是传给 Rewriter 的**失败反馈**（§6 G3 第 1 步的"带失败反馈重写一次"）。
// 反馈必须具体到"哪条判据、超了多少"：模型要改的是那一处，
// 一句"格式不对"会让 attempt=2 退化成一次昂贵的重试。
//
// 长度这一条只在**超过硬上限 100** 时才出现（M5 的 P9）。40 是 prompt 里的目标，
// 不是判据：41–100 是模型自然产出的常态（本仓库非 F! 的中位宽度 47，P01 44），旧口径为这一档
// 每文件烧一次重写，而重写几乎不改长度——与 S 的 P2 是同一个发现。
func fingerprintFailures(f string) []string {
	var out []string
	if w := Width(f); w > MaxFWidth {
		out = append(out, fmt.Sprintf(
			"F 显示宽度 %d 超过硬上限 %d，请压到 %d 附近", w, MaxFWidth, fTargetWidth))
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
