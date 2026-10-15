package coverage

import (
	"path"
	"sort"
	"strings"

	"github.com/HosheaLi/idx/internal/source"
)

// Reason 是结构层排除原因（互斥，决策 D5）。
//
// 互斥不是审美要求：§9.1.2 的 `idx status` 要把"排除 27 个"拆成三个分项
// （体积 2 / 压缩产物 19 / 路径 6），**分项之和必须等于总数**，否则用户看到的
// 数字自相矛盾。所以每个被排除的文件只能归因到一个原因，优先级由 D5 固定：
// 路径排除 > 压缩产物 > 后缀非白名单 > 超过体积上限。
type Reason string

const (
	// ReasonPath 是路径排除：命中了目录规则（`node_modules/`）或基名 glob（`*.pb.go`）。
	ReasonPath Reason = "路径排除"

	// ReasonMinified 是压缩产物：命中 `*.min.js` / `*.min.css`（大小写不敏感）。
	//
	// 单独一桶的理由：它们是**合法的 .js/.css**，后缀白名单挡不住；
	// 而 §9.1.2 的分项统计要能把它们与"本来就不该进索引"的噪声分开。
	ReasonMinified Reason = "压缩产物"

	// ReasonExt 是后缀不在白名单：`.png` 之类"本来就不该进索引"的噪声。
	//
	// 它不列**文件名**：那只是噪声，会淹掉真正需要被看见的那一类
	// （后缀在白名单里、只因体积被挡掉的代码文件，§9.1.2）。
	// 但**分布**要报（`Excluded.WrongExtTop`，2026-10-15 补）：读者靠它判断
	// "被挡掉的这 163 个里有没有我的代码"，而这一点文件名给不出增量信息。
	ReasonExt Reason = "后缀非白名单"

	// ReasonSize 是超过体积上限（默认 256 KB）。
	ReasonSize Reason = "超过体积上限"
)

// minifiedPatterns 是"压缩产物"的内置规则原文（§9.1 结构层表 / §2.2 代码块）。
//
// 它们是**内置排除表里的两条规则**（`*.min.js` / `*.min.css`），不是另起一套判定：
// 单一事实源是 Rules.Exclude，这里只负责**归因**——命中这两条规则的算「压缩产物」，
// 命中其它规则的算「路径排除」（D5）。这样"压缩产物一律排除"由内置表保证，
// 而"归到哪一桶"由 D5 保证。
var minifiedPatterns = []string{"*.min.js", "*.min.css"}

// Exclusion 是一条排除记录：哪个文件、为什么、命中哪条规则。
//
// 三者缺一不可：§9.1.1 的结论是"不要追求排得准，要保证排了什么看得见"，
// 用户是唯一能判断"这条规则是否误杀"的人——他需要知道**哪条规则**干的。
type Exclusion struct {
	Path   string
	Reason Reason
	// Rule 是命中的那条规则（如 node_modules/、*.min.js）。
	// ReasonSize/ReasonExt 时为空：体积上限与后缀白名单不是"某一条排除规则"。
	Rule string
}

// ExtCount 是"后缀非白名单"桶里一个后缀的计数。
//
// Ext 已规范化（`ExtOf`）：小写、不含点；无后缀（`LICENSE`）是空串，
// 渲染时显示成 `（无后缀）`。
type ExtCount struct {
	Ext string
	N   int
}

// wrongExtTopN 是分布头部的长度上限：只报最多的前 N 个后缀，其余聚合成一个数。
//
// 有上限是 §9.1.2 的延续——分布解决"有没有我的代码"，不需要穷举；
// 头部加上限、尾部给种数与条数，既不噪声也不丢总量。
const wrongExtTopN = 5

// Excluded 是结构层排除的**分类**结果（§9.1.2 的三个分项 + 一个只计数的桶）。
type Excluded struct {
	// OverSize 是超过体积上限的文件。
	//
	// 这一桶要单独强调（§9.1.2）：它们的后缀可能**在白名单里**，
	// 被排除的是一份代码，而 agent 对它完全没有认知、也不知道自己没有。
	OverSize []Exclusion

	// Minified 是压缩产物（*.min.js / *.min.css）。
	Minified []Exclusion

	// PathExcluded 是命中路径排除规则的文件。
	PathExcluded []Exclusion

	// WrongExt 是后缀不在白名单的文件数量。
	//
	// 不列**文件明细**：`.png`、`.zip` 这类本来就不该进索引，逐条报出来只会
	// 把真正需要被看见的那类（白名单内被体积挡掉的代码）淹掉（§9.1.2）。
	WrongExt int

	// WrongExtTop 是同一桶里条数最多的前 wrongExtTopN 个后缀（条数降序、
	// 同数按后缀升序），WrongExtKinds 是桶里**不同后缀的种数**（不受头部上限影响，
	// 渲染"其余 N 种"要用它）。
	//
	// 2026-10-15 真机审查补：一次 iOS 工程的审查里，`EXCLUDED` 只给
	// "后缀非白名单 163 个（不逐条列出）"，读者无法判断这 163 个里有没有自己的代码
	// ——于是"索引里没有"被读成"项目里没有"。分布是能回答该问题的最小信息。
	WrongExtTop   []ExtCount
	WrongExtKinds int
}

// Total 是被排除的总数（= 四桶之和）。
//
// 它等于 `len(files) - len(covered)`——这是 D5 互斥性的直接推论，
// 也是把分项数字印给用户时唯一的自洽性检查。
func (e Excluded) Total() int {
	return len(e.OverSize) + len(e.Minified) + len(e.PathExcluded) + e.WrongExt
}

// Classify 对候选文件求值（结构层，§9.1）。size < 0 表示未知（不参与体积判定）。
//
// 判定顺序 = D5 的优先级，**第一个命中的原因即结论**：
//
//	1 路径排除（目录规则 / 基名 glob / 预设）  2 压缩产物  3 后缀非白名单  4 体积上限
//
// 顺序的具体后果（都写了测试）：`node_modules/app.min.js` 报「路径排除」；
// `big.png` 报「后缀非白名单」而不是「体积超限」；`big.min.js` 报「压缩产物」。
//
// 目录规则（以 `/` 结尾）按**完整目录段序列在任意深度连续出现**命中，
// 不要求从根开始——语义与依据见 MatchDir 的注释（§9.1.1 的实测数据）。
func (r Rules) Classify(f source.FileMeta) (covered bool, ex *Exclusion) {
	rel := normalizePath(f.Path)

	// 根锚定的结构排除先判（M5 的 G3）：只命中根下的那个确切路径。
	if rule := matchRootExclude(rel); rule != "" {
		return false, &Exclusion{Path: f.Path, Reason: ReasonPath, Rule: rule}
	}

	if rule, minified := r.matchPath(rel); rule != "" {
		reason := ReasonPath
		if minified {
			reason = ReasonMinified
		}
		return false, &Exclusion{Path: f.Path, Reason: reason, Rule: rule}
	}

	if !r.whitelistedExtension(rel) {
		return false, &Exclusion{Path: f.Path, Reason: ReasonExt}
	}

	// size < 0 = 未知：**不参与**体积判定。宁可收录一个超大文件（浪费一次调用），
	// 也不误杀一份代码（agent 永久失明且不自知，§9.1.1）。
	if f.Size > r.MaxFileBytes {
		return false, &Exclusion{Path: f.Path, Reason: ReasonSize}
	}

	return true, nil
}

// Evaluate 批量求值：返回覆盖集合（排序）与排除分类。
//
// 输入按路径去重：覆盖集合直接参与集合运算（MISSING/ORPHAN/EXCLUDED 的基数），
// 重复项会让"排除 N 个"对不上分项之和。输出全部排序，保证可逐行断言。
func (r Rules) Evaluate(files []source.FileMeta) (covered []string, excluded Excluded) {
	seen := make(map[string]bool, len(files))
	// extCount 只在 ReasonExt 分支里加。键是**不同后缀**的种数（与文件类型同阶，
	// 不是与文件数同阶），所以不为它设上限——截断它会让"其余 N 种"这个数字失真。
	extCount := make(map[string]int)

	for _, f := range files {
		if seen[f.Path] {
			continue
		}
		seen[f.Path] = true

		ok, ex := r.Classify(f)
		if ok {
			covered = append(covered, f.Path)
			continue
		}
		switch ex.Reason {
		case ReasonPath:
			excluded.PathExcluded = append(excluded.PathExcluded, *ex)
		case ReasonMinified:
			excluded.Minified = append(excluded.Minified, *ex)
		case ReasonSize:
			excluded.OverSize = append(excluded.OverSize, *ex)
		case ReasonExt:
			excluded.WrongExt++
			extCount[ExtOf(f.Path)]++
		default:
			// Classify 只会产出上面四种原因。走到这里说明有人加了第五种原因却没
			// 更新这里 —— 那会静默破坏 D5 的"四桶之和 == 排除总数"，所以直接炸掉。
			panic("coverage: 未知的排除原因 " + string(ex.Reason))
		}
	}

	sort.Strings(covered)
	sortExclusions(excluded.PathExcluded)
	sortExclusions(excluded.Minified)
	sortExclusions(excluded.OverSize)
	excluded.WrongExtTop, excluded.WrongExtKinds = topExts(extCount)
	return covered, excluded
}

// topExts 把后缀计数表折成"头部 + 种数"：头部条数降序、同数按后缀升序
// （两处排序键都定死，输出才能逐行断言），最多 wrongExtTopN 条。
//
// 返回的种数是**表里的全部**，不是头部长度：渲染"其余 N 种"要用它，
// 而上限只影响头部——种数被头部上限截掉，读到的尾部规模就是假的。
func topExts(counts map[string]int) ([]ExtCount, int) {
	if len(counts) == 0 {
		return nil, 0
	}
	list := make([]ExtCount, 0, len(counts))
	for ext, n := range counts {
		list = append(list, ExtCount{Ext: ext, N: n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].N != list[j].N {
			return list[i].N > list[j].N
		}
		return list[i].Ext < list[j].Ext
	})
	if len(list) > wrongExtTopN {
		list = list[:wrongExtTopN]
	}
	return list, len(counts)
}

// matchRootExclude 只匹配**根下的确切路径**（`INDEX.md`，不匹配 `docs/INDEX.md`）。
//
// 与目录规则/基名 glob 的"任意深度"语义刻意不同：见 rootExclude 的理由。
func matchRootExclude(rel string) string {
	for _, p := range rootExclude {
		if rel == p {
			return p
		}
	}
	return ""
}

// MatchDir 判断一个目录（相对项目根、`/` 分隔、不带尾部斜杠）是否被目录规则命中。
// 命中时返回命中的规则文本（如 "node_modules/"）；未命中返回 ""。
//
// 语义（Lead 裁决定案）：规则的目录段序列在路径的目录段序列中
// **任意位置连续出现**即命中，**不要求从根开始**。
// `gen/` 命中 `gen`、`gen/sub`、`a/gen`、`a/b/gen/deep`；
// 段边界必须对齐——`genx`、`mygen`、`agent`、`gen2` 都不命中。
// 基名 glob（不含 `/`）不参与目录剪枝——它们只作用于文件基名。
//
// 为什么不要求从根开始（三条依据）：
//
//  1. §9.1.1 的实测数据只能在这个语义下成立：877 个自有前端文件在
//     `src/main/webapp/WEB-INF/static/` **之下**，197 个 `.java` 在
//     `com/example/app/echarts/` **之下**。文档原话是"路径**含**已知库名目录"；
//     从根前缀两条规则都命中 0 个，与它自己记录的数字矛盾。
//  2. 前缀语义会让内置排除表在真实工程上**静默失效**：monorepo 的
//     `packages/a/node_modules/`、Maven 的 `WEB-INF/static/` 全都排不掉，
//     大目录被静默索引（§9.1 最怕的失败模式），`status --worktree` 的剪枝
//     也会跟着失效，直接走进十万级目录。
//  3. 用户写 `exclude = ["gen/"]` 的直觉就是"别管它在哪一层"。
//
// 它供 `idx status --worktree`（L2）遍历工作区时**剪枝**用：没它就会走进
// `node_modules/` 这类十万级目录。规则匹配语义只在本包有一份，CLI 不复制。
//
// ⚠️ 状态目录那条逻辑名 `<state-dir>/` 也能被它识别（返回 `<state-dir>/`），
// 但它是**逻辑名**：真实路径（`<git-dir>/idx/`，worktree 下还带 worktree 名）
// 由 CLI 自己解析后单独剪掉，不进 cov（§2.2 / I7′）。
func (r Rules) MatchDir(relDir string) string {
	dir := strings.Trim(relDir, "/")
	if dir == "" {
		return "" // 项目根不是任何目录规则的子树
	}

	// 规则表（内置 + 用户）在前，预设在后：内置的归因优先。
	for _, rule := range r.Exclude {
		if isDirRule(rule) && matchDirSegments(rule, dir) {
			return rule
		}
	}
	for _, name := range r.Presets {
		for _, rule := range knownPresets[name] {
			if isDirRule(rule) && matchDirSegments(rule, dir) {
				return rule
			}
		}
	}
	return ""
}

// matchPath 在排除表里找第一条命中的规则，返回规则原文与"是否压缩产物"。
//
// 两趟语义写在一次循环里：非压缩产物的命中**立即返回**，压缩产物的命中先记下来
// ——这样无论规则表的顺序如何，路径排除都优先于压缩产物（D5）。
func (r Rules) matchPath(rel string) (rule string, minified bool) {
	base := path.Base(rel)
	var minifiedRule string

	for _, rule := range r.Exclude {
		if isDirRule(rule) {
			// 目录规则不可能是压缩产物（`*.min.js` 不以 / 结尾），所以这里直接归因路径排除。
			if matchDirSegments(rule, fileDir(rel)) {
				return rule, false
			}
			continue
		}
		if globMatch(rule, base) {
			if isMinifiedRule(rule) {
				if minifiedRule == "" {
					minifiedRule = rule
				}
				continue
			}
			return rule, false
		}
	}

	// 预设在**求值时**参与匹配，不并进 Rules.Exclude：否则指纹里会同时出现
	// `rule:jquery/` 与 `preset:vendor-libs`，而 §2.2 的代码块明确不给预设列 rule 行。
	for _, name := range r.Presets {
		for _, rule := range knownPresets[name] {
			if isDirRule(rule) && matchDirSegments(rule, fileDir(rel)) {
				return rule, false
			}
		}
	}

	return minifiedRule, minifiedRule != ""
}

// ExtOf 返回路径在覆盖规则眼里的**后缀标签**：小写、不含点；无后缀（`LICENSE`）返回空串。
//
// 它是后缀推导的唯一实现：`whitelistedExtension`（判白名单）与
// `Excluded.WrongExtTop`（报分布）都走这里——两处各写一遍，迟早出现
// "白名单说它是 .go、分布把它算成别的"这种对不上的账。
func ExtOf(rel string) string {
	return strings.ToLower(strings.TrimPrefix(path.Ext(path.Base(rel)), "."))
}

// whitelistedExtension 报告文件后缀是否在生效白名单里。
//
// 后缀判定**大小写不敏感**：macOS/Windows 的文件系统本身不区分大小写，
// 同一个文件在别人的机器上算「白名单内、在我这里被排除」是纯粹的混乱。
func (r Rules) whitelistedExtension(rel string) bool {
	ext := ExtOf(rel)
	if ext == "" {
		return false // 无后缀（LICENSE）不在白名单
	}
	for _, want := range r.Extensions {
		if strings.EqualFold(strings.TrimPrefix(want, "."), ext) {
			return true
		}
	}
	return false
}

// normalizePath 只做一件防御：去掉开头的 "./"。
//
// 契约上 source.FileMeta.Path 已经是 `/` 分隔的相对路径，所以这里**不**把
// `\` 换成 `/`：反斜杠在 Unix 上是合法文件名字符，改写它会把一个真实文件
// 变成另一个名字——那正是"静默改变语义"。
func normalizePath(p string) string { return strings.TrimPrefix(p, "./") }

// fileDir 返回文件路径的目录部分（不含文件名，无目录时为 ""）。
func fileDir(rel string) string {
	i := strings.LastIndex(rel, "/")
	if i < 0 {
		return ""
	}
	return rel[:i]
}

// isDirRule 报告规则是否是"目录"形态（以 / 结尾，§2.2 表格第 1 行）。
func isDirRule(rule string) bool { return strings.HasSuffix(rule, "/") }

// isMinifiedRule 报告规则是否是内置的压缩产物规则（大小写不敏感）。
func isMinifiedRule(rule string) bool {
	for _, p := range minifiedPatterns {
		if strings.EqualFold(rule, p) {
			return true
		}
	}
	return false
}

// matchDirSegments 判定目录规则 rule 的目录段序列是否在 dir（相对路径、`/` 分隔）
// 的目录段序列里**任意位置连续出现**（大小写不敏感：`.GIT` 在大小写不敏感文件
// 系统上就是 `.git`）。
//
// 「连续出现」而不是「从根开始的前缀」：依据见 MatchDir 的注释（§9.1.1 的实测
// 数据只在前者下成立）。段边界必须对齐——比较的是完整的目录段，
// 所以 `gen/` 不会命中 `mygen`/`agent`/`genx`。
func matchDirSegments(rule, dir string) bool {
	if dir == "" {
		return false // 根目录不是任何目录规则的子树
	}
	segs := strings.Split(strings.TrimSuffix(rule, "/"), "/")
	dirs := strings.Split(dir, "/")
	if len(segs) == 0 || len(dirs) < len(segs) {
		return false
	}
	for start := 0; start+len(segs) <= len(dirs); start++ {
		matched := true
		for i, seg := range segs {
			if !strings.EqualFold(seg, dirs[start+i]) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// globMatch 是基名 glob 的匹配（§2.2：path.Match 语义、匹配任意深度的文件基名、
// 大小写不敏感）。
//
// 大小写不敏感的实现是"两边都转小写"：它同时折叠了字符类（`[A-Z]` 变成 `[a-z]`），
// 对 `.min.js` / `.pb.go` 这类实际规则没有影响，但值得知道这个边界。
func globMatch(pattern, base string) bool {
	ok, err := path.Match(strings.ToLower(pattern), strings.ToLower(base))
	// 畸形 pattern（如 `[`）由 Validate 拦下；走到这里的 err 只可能是 ErrBadPattern，
	// 返回不匹配而不是"吞掉"——匹配不上比匹配错好。
	return err == nil && ok
}

// sortExclusions 按路径排序，保证输出确定性（E2E 可逐行断言）。
func sortExclusions(list []Exclusion) {
	sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
}
