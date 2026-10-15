// Package drift 做两件事：
//
//   - Classify：把「集合内发生了什么」算成漂移报告（§9.2 六种状态里属于本包的四种）；
//   - Precheck：判断「这份索引还作不作数」（标记自洽性前置门，§9.2）。
//
// 它是**纯函数包**：零 IO、零模型、零网络。backend 的产出（覆盖集合、已变路径、
// 当前摘要、可达性）全部作为参数传进来，因此 STALE / MISSING / ORPHAN / UNVERIFIABLE
// 的全部边界情况都能用字符串切片测出来，不需要仓库夹具（TESTING §2 的 S2）。
//
// 前置门为什么**不在** Classify 里（§9.2 末 + TESTING §2）：Classify 问的是
// 「集合里发生了什么」，Precheck 问的是「集合本身还作不作数」。前置门不过时
// 集合的语义基础已经变了，继续算出来的 MISSING/ORPHAN 只会把读者指向错误的原因。
// 两个问题混进一个签名，就再也分不开了。
package drift

import (
	"sort"

	"github.com/HosheaLi/idx/internal/indexfile"
)

// Status 是新鲜度判定的四种结论（§1.1 的 STATUS 表）。字面量是外部契约：
// E2E 断言头行首词 `^(CLEAN|STALE|UNVERIFIABLE|OVERDUE)`。
type Status string

const (
	Clean        Status = "CLEAN"        // 覆盖谓词为真且请求路径未变
	Stale        Status = "STALE"        // 覆盖谓词为假，或集合内有漂移
	Unverifiable Status = "UNVERIFIABLE" // src_id 无法在本副本上重算
	Overdue      Status = "OVERDUE"      // 整份索引的断言基础（cov / model / prompt）变了
)

// Breach 是「标记自洽性」前置门（§9.2）的不过情形。零值 BreachNone = 门通过。
type Breach int

const (
	BreachNone            Breach = iota
	BreachNotIndexed             // INDEX.md 不存在 / 没有标记 → 「未建立索引」
	BreachCorrupt                // 标记损坏 / 版本不认识 → 「标记损坏」
	BreachBackendMismatch        // src_kind 与现场探测不符
	BreachOverdue                // cov 或 model/prompt 不符
	BreachUnverifiable           // src_id 无法在本副本上重算
)

// Verdict 是前置门的输出。文案集中在这里，保证 status 与 read 逐字节一致（§9.2 末）。
type Verdict struct {
	Breach Breach
	Status Status // BreachNone → Clean；Overdue / Unverifiable 时给出对应 Status
	Line   string // 打到 stdout 的一行（OVERDUE / UNVERIFIABLE 非空，含 §1.1 的头行模板）
	Stderr string // 打到 stderr 的一行（其余 breach 非空）
}

// PrecheckInput 是前置门的全部依据——纯数据，零 IO。
type PrecheckInput struct {
	MarkerOK   bool             // INDEX.md 存在且解析出标记
	Marker     indexfile.Marker // MarkerOK 时有效
	MarkerErr  error            // 非 nil = 标记损坏（ParseMarker 的错误原样传入）
	Detected   indexfile.Kind   // 现场探测的 backend
	Cov        string           // 当前覆盖规则指纹
	Model      string           // 当前配置的模型（M1 恒为空 → 该维度不参与判定）
	Prompt     string           // 当前配置的 prompt 版本（M1 恒为空）
	Verifiable bool             // src_id 能在本副本上重算
}

// 前置门的文案**逐字节冻结**在 docs/plan/archive/M1-phase1-接口冻结.md §3.2 的表里。
// 集中成常量而不是散在分支里：`status` 与 `read` 用的是同一道门，
// 两处文案必须逐字节一致（§9.2 末），散开写迟早会漂移。
const (
	msgNotIndexed = "未建立索引"
	msgCorrupt    = "标记损坏"
	msgRebuild    = " | 运行 idx build 重建索引"
)

// Precheck 执行 §9.2 的「标记自洽性」前置门。
//
// 不过就**不进入**集合运算：集合的语义基础已经变了，继续算出来的 MISSING/ORPHAN
// 只会把读者指向错误的原因（§9.2 末）。所以调用方必须先过这道门，再调 Classify。
func Precheck(in PrecheckInput) Verdict {
	// 分支顺序 = §9.2 前置门表的行序：先判「有没有可断言的东西」，
	// 再判「断言的对象是不是现在这个」，最后判「这条断言还找不找得回来」。
	switch {
	case !in.MarkerOK && in.MarkerErr == nil:
		// 从来没有建立过索引——这是正常状态，不是损坏
		// （indexfile.ParseMarker 的三种结果之一：ok=false, err=nil）。
		return Verdict{Breach: BreachNotIndexed, Stderr: msgNotIndexed}
	case in.MarkerErr != nil:
		// 有标记但不能用。**绝不静默当作"没有标记"**：那会让漂移检测退化成
		// 全量重建，而用户不知道索引已被改坏。解析器内部错误原文不上屏——
		// 用户要的是"这份索引不能用了"，原始 error 交给调用方按需记日志。
		return Verdict{Breach: BreachCorrupt, Stderr: msgCorrupt}
	case in.Marker.SrcKind != in.Detected:
		// src_kind 决定 src_id 与每条目摘要怎么解释（§4.1）：不符时标记里的一切
		// 都是另一套语义，连"摘要"都不是同一种算法。
		return Verdict{
			Breach: BreachBackendMismatch,
			Stderr: "backend 不符：索引为 " + string(in.Marker.SrcKind) +
				"，现场探测为 " + string(in.Detected),
		}
	}

	m := in.Marker

	// cov 与 model/prompt 是同一类判据——「整份索引的断言基础变了」（§1.1 / §2.2），
	// 所以不能报 STALE（那不是某个文件陈旧）。
	// cov 先报：规则一变，MISSING/ORPHAN/EXCLUDED 的判定基础整体改变，
	// 先修规则再谈模型。
	if m.Cov != in.Cov {
		return Verdict{
			Breach: BreachOverdue,
			Status: Overdue,
			Line: "OVERDUE 覆盖规则已变更（标记 " + m.Cov +
				"，当前 " + in.Cov + "）" + msgRebuild,
		}
	}
	if old, new, changed := changedModelField(m, in); changed {
		return Verdict{
			Breach: BreachOverdue,
			Status: Overdue,
			Line: "OVERDUE 模型已变更（标记 " + old +
				"，当前 " + new + "）" + msgRebuild,
		}
	}

	// src_id 无法在本副本上重算（浅克隆 / amend 后 gc）→ 结论是"判不了"，
	// 不是"没问题"。**这里绝不能回落到 CLEAN**，那正是 §5 场景 6 要挡的谎报。
	if !in.Verifiable {
		return Verdict{
			Breach: BreachUnverifiable,
			Status: Unverifiable,
			Line:   "UNVERIFIABLE src_id " + m.SrcID + " 无法在本副本上重算" + msgRebuild,
		}
	}

	return Verdict{Breach: BreachNone, Status: Clean}
}

// changedModelField 报告「模型」维度（model 与 prompt，§4.1）是否与当前配置不符，
// 并给出要打进头行的两个值。
//
// 两个字段**各自独立**参与判定，且要求两端都非空：空只表示"没有可比的值"——
// 标记里为空 = 这份索引不是模型生成的（M1 骨架阶段就是这样，§4.1），
// 当前配置为空 = 这台机器没配模型。把空当成"值变成了空"，就会让每台
// 没配模型的机器都看到 OVERDUE。**标记里非空而当前为空时同样不判定**，同一个理由。
//
// 返回的两个值取**真正变了的那个字段**：冻结文案里 model/prompt 合并成一个
// 「模型已变更」维度、只有一行模板（§1.1 的 `<什么变了>` 只有两种取值），
// 若一律填 model 值，prompt 单独变化时就会打出 `标记 m，当前 m` 这种
// 自相矛盾、对读者毫无信息量的一行。
func changedModelField(m indexfile.Marker, in PrecheckInput) (old, new string, changed bool) {
	if m.Model != "" && in.Model != "" && m.Model != in.Model {
		return m.Model, in.Model, true
	}
	if m.Prompt != "" && in.Prompt != "" && m.Prompt != in.Prompt {
		return m.Prompt, in.Prompt, true
	}
	return "", "", false
}

// Input 是 §9.2 六种状态里属于本包的四种（集合运算）的全部依据——纯数据，零 IO。
type Input struct {
	Indexed       map[string]string // 条目路径 → 记录的基线摘要（"" = 缺失/非法）
	Covered       []string          // 当前覆盖集合（结构层求值后）
	Digests       map[string]string // 路径 → 当前内容摘要前 12 位（L1: HEAD；L2: 工作区）
	Changed       []string          // 相对记录状态的已变路径（L1: 提交↔提交；L2: 追加工作区）
	NewCandidates []string          // Changed 中结构层允许、但不在覆盖集合内的路径（未跟踪新文件）→ MISSING
	Verifiable    bool
}

// Report 是集合运算的结果。
type Report struct {
	Stale         []string // 索引记录的摘要与当前不符（含基线缺失/非法者）
	Missing       []string // 覆盖集合内、索引无条目
	Orphan        []string // 索引有、覆盖集合无
	DigestMissing []string // 基线缺失/非法的条目路径（它们同时计入 Stale）
	Unverifiable  bool     // = !Input.Verifiable
}

// Classify 按冻结文档 §3.2 的 7 条规则求值。
//
// 全部判定只在 Indexed ∩ Covered 内做（规则 1/4，§9.1.4「漂移在集合内求值」）：
// 改一个 PNG、改 dist/ 里的构建产物不引起 STALE（R10 的验收）。
func Classify(in Input) Report {
	// 四种清单统一为非 nil 空切片：调用方与 E2E 用 reflect/序列化断言，
	// nil 与空切片是两种东西，而这里的差别对读取方毫无信息量。
	rep := Report{
		Stale:         []string{},
		Missing:       []string{},
		Orphan:        []string{},
		DigestMissing: []string{},
		Unverifiable:  !in.Verifiable,
	}

	// 输入是切片，先转成集合：重复路径必须收敛成一条（规则 5），
	// 否则同一路径会既进 Covered 分支又进 NewCandidates 分支、打印两遍。
	covered := make(map[string]struct{}, len(in.Covered))
	for _, p := range in.Covered {
		covered[p] = struct{}{}
	}
	changed := make(map[string]struct{}, len(in.Changed))
	for _, p := range in.Changed {
		changed[p] = struct{}{}
	}

	// 规则 3：Orphan = Indexed − Covered。
	// 覆盖集合外的条目没有可比的当前状态，"文件已删或已移出集合"就是它的全部结论。
	for p := range in.Indexed {
		if _, ok := covered[p]; !ok {
			rep.Orphan = append(rep.Orphan, p)
		}
	}

	// 规则 2：Missing = (Covered − Indexed) ∪ (NewCandidates − Indexed)。
	for p := range covered {
		if _, ok := in.Indexed[p]; !ok {
			rep.Missing = append(rep.Missing, p)
		}
	}
	// NewCandidates 是"结构层允许、但不在覆盖集合内"的路径（未跟踪新文件，§3.5）。
	// 它们进 MISSING 而**不进** STALE：sync 只读提交里的内容，永远覆盖不到未跟踪文件，
	// 算作漂移就是永久 STALE，且没有任何操作能消除。
	for _, p := range in.NewCandidates {
		if _, ok := in.Indexed[p]; !ok {
			rep.Missing = append(rep.Missing, p)
		}
	}

	// 规则 1 / 4：Stale 与 DigestMissing 的三条子规则。
	for p, baseline := range in.Indexed {
		if _, ok := covered[p]; !ok {
			continue // 集合外：只报 ORPHAN，不参与漂移
		}
		if baseline == "" {
			// 摘要缺失或格式非法（indexfile.Baselines 统一给 ""）→ 判为已变，
			// 并单独计入 DIGEST_MISSING（§3.3）。原型的静默漏报就出在这里：
			// 它把解析不出的摘要显式跳过，于是内容真改了仍报 stale=0。
			rep.Stale = append(rep.Stale, p)
			rep.DigestMissing = append(rep.DigestMissing, p)
			continue
		}
		if cur, ok := in.Digests[p]; ok {
			// 摘要存在即可直接比对；相等就是不漂移。
			// 规则 6：改了又改回（净变化为零）落在这一支——那是"内容比对"，
			// 而不是"提交列表比对"（TESTING §5 切片 5 场景 3）。
			if cur != baseline {
				rep.Stale = append(rep.Stale, p)
			}
			continue
		}
		// 摘要拿不到时**不凭空断言已变**（那会把"读不出来"谎报成"内容变了"），
		// 只有 backend 明确报了它在 Changed 里才算（规则 1 第三条）。
		if _, ok := changed[p]; ok {
			rep.Stale = append(rep.Stale, p)
		}
	}

	// 规则 5：全部输出去重 + 字典序排序，E2E 才能逐行断言。
	// map 的遍历顺序是随机的，不在这里排就永远不稳。
	rep.Stale = sortUnique(rep.Stale)
	rep.Missing = sortUnique(rep.Missing)
	rep.Orphan = sortUnique(rep.Orphan)
	rep.DigestMissing = sortUnique(rep.DigestMissing)
	return rep
}

// sortUnique 原地去重并排序，返回**非 nil** 的切片（规则 5）。
//
// 传入的切片都是 Classify 自己拼出来的，就地排序不会碰调用方的数据。
func sortUnique(paths []string) []string {
	out := make([]string, 0, len(paths))
	sort.Strings(paths)
	for i, p := range paths {
		if i > 0 && p == paths[i-1] {
			continue
		}
		out = append(out, p)
	}
	return out
}

// Drifted 是 status / verify 的 exit 1 判据（决策 D2）：**当且仅当 STALE 非空**。
//
// MISSING（未跟踪新文件造成的那个会永久存在）/ ORPHAN 都是正常状态，不是错误
// （§9.2：六种都是"正常状态"；判定错误与否看的是 STALE/MISSING 是否为空）。
// 把 MISSING 映射成 exit 1 就是永久红，且没有任何操作能消除。
// UNVERIFIABLE / OVERDUE 也不在这里——它们是 exit 2（决策 D3）。
func (r Report) Drifted() bool { return len(r.Stale) > 0 }
