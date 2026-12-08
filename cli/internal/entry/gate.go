package entry

import (
	"regexp"
	"strings"
)

// SItem 是过了闸门、可以写进 INDEX.md 的一条约束。
type SItem struct {
	Text   string // 约束文本，不含锚点
	Anchor string // 锚点标识符，不含 "@"；空 = 无锚点（写 S?:）
	// Uncertain 只决定**行首**：true → 写 "S?:"，false → 写 "S:"。
	// **锚点有就照写**——ARCHITECTURE §4 的样例
	// `S?: Redis key 前缀改动会同时影响 api/middleware.go 的登出逻辑 @keyPrefix`
	// 就是带锚点的 S?（§4 是 INDEX.md 格式的权威）。
	// CONTEXT 里"模型推断，无锚点"那句与 §4 冲突，按 §4 走
	//（Lead 2026-10-13 裁定，§3.1 已同步）。
	Uncertain bool
}

// Item 是可以写进 INDEX.md 的一条条目正文。
type Item struct {
	F          string  // 空 = 生成失败（调用方必须据此不写标记）
	FTruncated bool    // true → 写 "F!:"（超过硬上限被按子句边界截断，见 truncateF）
	S          []SItem // 已过闸门的约束（Retained 在前、模型新产出在后）
}

// Veto 是一次闸门丢弃的记录（进 rejected.tsv，§6）。
type Veto struct {
	Gate string // "G1" "G2" "G3" "S3:长度" "S4:条数" "F3:非中文"
	Text string // 被丢弃的原文
}

// IdentifierRe 是 §6 G2① 的锚点形状：**单一标识符**。
//
// 逐字来自表格："锚点匹配 `^[A-Za-z_][A-Za-z0-9_]*$`（单一标识符；含 `(` `)` `:`
// `.` 空格者直接拒，`@redacted-anchor(of:)` 在此被拒）"。也就是说锚点必须是源代码里
// 一个可以精确查找的名字，而不是一个表达式或路径。
const IdentifierRe = `^[A-Za-z_][A-Za-z0-9_]*$`

// identifierRE 是 IdentifierRe 编译后的形式。包级编译一次：G2 会在每个文件的
// 每条 S 上跑，recompiling 一条正则的成本不该出现在热路径里。
var identifierRE = regexp.MustCompile(IdentifierRe)

// maxAnchorUses 是 G2② 的上界：整词出现 **>3** 次即拒（§6 表格）。
//
// 边界是"严格大于"：恰好 3 次放行。实测依据是 §6 点名的 `@redacted-anchor`（出现 4 次）。
const maxAnchorUses = 3

// SourceHas 报告锚点是否在源文件文本里真实出现（G1）。
//
// 判据就是 §6 表格那句"在源文件文本中真实出现"——用字面子串比对，
// 不做整词边界：锚点已经过 G2① 的标识符约束，而 `\b` 对以下划线开头的
// 锚点（`_tmp`）判不出词边界（`_` 是词字符），按整词判会把合法锚点误杀。
//
// 大小写**敏感**：`issueTTL` 与 `issuettl` 是两个不同的标识符，
// 而 G2② 的词频统计本身也是大小写敏感的（`\b` 不改大小写）。
func SourceHas(src []byte, anchor string) bool {
	if anchor == "" {
		return false
	}
	return strings.Contains(string(src), anchor)
}

// CheckAnchor 依次跑 G1 与 G2 的三条子判据，返回 (Veto, 是否放行)。
//
// 顺序**不可换**：G1 先判存在性。一个不存在的锚点同时"形状合法、出现 0 次"，
// 若先报 G2 就会把"模型编了一个标识符"说成"锚点不够特异"——D23 的闸门列
// 是 `status --why` 的归因依据，归错因比不报还糟。
//
// mainType 由调用方传入 MainType(src, path) 的结果（"" = 无同名声明 → 不排除任何锚点，D24）。
func CheckAnchor(src []byte, anchor, mainType string) (Veto, bool) {
	if v, ok := checkAnchor(src, anchor, mainType); !ok {
		// 裸锚点只是"形状/出现次数"的判据，而 Veto 要记**被丢弃的原文整行**。
		// 单独的 anchor 没有整行可记，如实记锚点本身；整行由调用方替换
		//（Upgrade 与 cmd 都手上有那一行）。
		return v, false
	}
	return Veto{}, true
}

// Keep 报告一条**旧** S 在**新内容**上是否仍然合格（D26 的保留判据）：
// 锚点非空、且同时满足 G1（在 src 里出现）与 G2（单一标识符 / 整词 ≤3 次 / 不是主类型名）。
//
// 它导出是因为 `internal/cmd` 要用它把旧条目里的 S 分成"保留"与"退役"两堆：
// 保留的进 `Input.Retained`，退役的进 `retired.tsv`。若让 cmd 自己实现，
// G1/G2 就有了第二份实现，而两份闸门必然漂移——这正是本项目反复出现的缺陷形态。
//
// 与 Upgrade 内部**共用 checkAnchor**，不是各写一遍：保留判据与闸门判据
// 一旦分岔，就会出现"生成时被闸门拒、保留时被放行"的同一条约束。
func Keep(src []byte, path, anchor string) bool {
	// MainType 只认同一路径的基名：G2③ 的"主类型名"是**本文件**的概念，
	// 跨文件拿别处的类型名来排除锚点是错的（宁可放过，不可错杀，D24）。
	_, ok := checkAnchor(src, anchor, MainType(src, path))
	return ok
}

// checkAnchor 是 G1 + G2 的**唯一**实现：Keep 与 CheckAnchor 都走它。
//
// 顺序**不可换**：G1 先判存在性。一个不存在的锚点同时"形状合法、出现 0 次"，
// 若先报 G2 就会把"模型编了一个标识符"说成"锚点不够特异"——D23 的闸门列
// 是 `status --why` 的归因依据，归错因比不报还糟。
func checkAnchor(src []byte, anchor, mainType string) (Veto, bool) {
	if anchor == "" {
		return Veto{Gate: "G1", Text: anchor}, false
	}
	if !SourceHas(src, anchor) {
		return Veto{Gate: "G1", Text: anchor}, false
	}
	if !identifierRE.MatchString(anchor) {
		return Veto{Gate: "G2", Text: anchor}, false
	}
	if countWord(src, anchor) > maxAnchorUses {
		return Veto{Gate: "G2", Text: anchor}, false
	}
	if mainType != "" && anchor == mainType {
		return Veto{Gate: "G2", Text: anchor}, false
	}
	return Veto{}, true
}

// countWord 数锚点在 src 里作为**整词**出现的次数（G2②）。
//
// 用 `\b` 边界：`series` 不匹配 `seriesOf`（边界两侧都是词字符）。
// 相邻的**两次出现**（如 `a a`）也能正确数成 2——Go 的 regexp 不会消费掉
// 上一次匹配的边界字符（用 `\b` 而非 `\b\w+\b` 正是为此）。
//
// 锚点已经过 G2①，只含 `[A-Za-z0-9_]`，因此不需要转义。
func countWord(src []byte, anchor string) int {
	re := regexp.MustCompile(`\b` + anchor + `\b`)
	return len(re.FindAllIndex(src, -1))
}

// SplitSLine 把 S 行原文拆成（约束文本，锚点标识符）。
//
// 锚点是**最后一个** `@` 之后的那段（§4 的条目示例 `… exp @issueTTL`）。
// `@` 后紧接空白或行尾 → 锚点为空。带语法后缀的锚点（`@redacted-anchor(of:)`）
// 在这里**不做语法判定**——原样交给 G2① 拒，闸门名才归得对。
//
// 反例留在 G2①：若这里"顺手剥掉括号"，`@redacted-anchor(of:)` 会被拆成一个
// 看似合法的 `semantics`，那条 §6 点名的反例就再也拦不住了。
func SplitSLine(line string) (text, anchor string) {
	line = strings.TrimSpace(line)
	i := strings.LastIndex(line, "@")
	if i < 0 {
		return line, ""
	}
	after := line[i+1:]
	// 锚点必须紧贴 `@`（`@ id` 里的空白说明这不是锚点，而是正文里的一个 @）。
	end := strings.IndexFunc(after, func(r rune) bool { return r == ' ' || r == '\t' })
	if end == 0 {
		// `@ 后面是空白`：这个 @ 不是锚点前缀，原文整行都是约束文本。
		return line, ""
	}
	if end < 0 {
		// `@` 在行尾或锚点一直延伸到行尾：剥掉锚点，但 `@` 若后面什么都没有
		// （`甲 @`）则不是锚点形态，原文**整行保留**——丢弃 `@` 会让约束文本
		// 悄悄少一个字符，而那一字符可能是上文的一部分。
		if after == "" {
			return line, ""
		}
		return strings.TrimSpace(strings.TrimSuffix(line[:i], " ")), after
	}
	// `@a 后面还有话`：后面的文字回到约束文本里，不静默丢掉。
	// 锚点两侧的空格各自剥离后再用一个空格拼，避免 `甲 @a 乙` 变成三个空格。
	return strings.TrimSpace(strings.TrimSpace(line[:i]) + " " + strings.TrimSpace(after[end:])), after[:end]
}

// MainType 返回"本文件的主类型名"（G2③）：与文件基名同名的**类型型声明**。
// 找不到同名声明 → 返回 ""（此时不排除任何锚点，D24）。
//
// 它落地的四处缺口（ARCHITECTURE §6 的更正当处 + D24）：
//
//  1. **"类型型声明"按扩展名分组**——Go `type`；Java/Kotlin/Swift/TS/JS/C#
//     `class|interface|enum|record|struct|protocol|trait|object|type`；
//     Python/Ruby `class|module`；Rust `struct|enum|trait|type`；
//     C/C++ `struct|class|union|enum`。
//     **不含 `func`/`def`/`fn`**：方法名不是类型名，算进来会把 `@handler`
//     这类好锚点误杀（D24）。
//  2. **"顶层"的机械代理 = 行首无缩进**（D24）。这一条同时排除 Go 的方法声明
//     （带 receiver）、Python 的嵌套 class、Java 的内部类——正是最难定义的那处。
//  3. **只剥最后一个扩展名**（`user.service.ts` → `user.service`），
//     剥错了 TS 的 `UserService` 就永远匹配不上（§6 更正块的点名）。
//  4. **关闭"第一个顶层声明"兜底支**（D24 依据 ARCHITECTURE 的授权）：
//     同名匹配不到 → 返回 ""，不排除任何锚点。宁可放过，不可错杀。
//
// 归一化比较包含**三个**分隔符：`_` `-` `.`，且小写。`_` 来自 §6 表格，
// `.` 来自 TS 那行，`-` 来自提示词任务书（§6 的表格只给了前两个，
// 这是本包按提示词取定的一处读法，已记入报告）。
func MainType(src []byte, path string) string {
	ext := extOf(path)
	kinds, ok := typeDeclarationWords[ext]
	if !ok {
		return ""
	}
	want := normalizeName(baseNameWithoutExt(path))
	if want == "" {
		return ""
	}
	for _, decl := range topLevelTypeDeclarations(string(src), kinds) {
		if normalizeName(decl.Name) == want {
			return decl.Name
		}
	}
	return ""
}

// typeDecl 是一条顶层类型型声明。
//
// 只留名字：G2③ 要问的是"锚点是不是**本文件的主类型名**"，
// 是哪种声明（class / type / struct）不参与判定，留着就是一个永远没人读的字段。
type typeDecl struct {
	Name string // 声明出的名字（原样，不归一化）
}

// typeDeclarationWords 按扩展名分组给出"哪些关键字引出类型型声明"（D24）。
//
// 同一组被多个扩展名共用：glue 写在外层，避免六份几乎相同的表漂移。
var typeDeclarationWords = buildTypeDeclarationWords()

func buildTypeDeclarationWords() map[string][]string {
	javaFamily := []string{"class", "interface", "enum", "record", "struct", "protocol", "trait", "object", "type"}
	cFamily := []string{"struct", "class", "union", "enum"}
	pyFamily := []string{"class", "module"}

	out := map[string][]string{}
	for _, e := range []string{"go"} {
		out[e] = []string{"type"}
	}
	for _, e := range []string{"java", "kt", "kts", "swift", "cs", "ts", "tsx", "js", "jsx", "mjs", "cjs"} {
		out[e] = javaFamily
	}
	for _, e := range []string{"c", "h", "cc", "cpp", "cxx", "hpp", "hh"} {
		out[e] = cFamily
	}
	for _, e := range []string{"py", "pyi", "rb"} {
		out[e] = pyFamily
	}
	for _, e := range []string{"rs"} {
		out[e] = []string{"struct", "enum", "trait", "type"}
	}
	return out
}

// topLevelTypeDeclarations 抽出所有"行首无缩进"的类型型声明（D24 的机械代理）。
//
// 逐行扫而不是跑一条跨行正则：跨行正则要用 `(?m)` 且容易一步跨过换行把
// 上一行的词当成下一行的声明名（`package p\ntype Session` 里 `p` 会被误当名字）。
// 逐行扫的另一个好处是"顶层"直接映射成"行首无缩进"，与 D24 的措辞逐字对应。
func topLevelTypeDeclarations(src string, kinds []string) []typeDecl {
	var out []typeDecl
	for _, line := range strings.Split(src, "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue // 有缩进 → 不是顶层（Go 方法、Python 嵌套 class、Java 内部类）
		}
		if name, ok := matchTypeDeclaration(strings.TrimSpace(line), kinds); ok {
			out = append(out, typeDecl{Name: name})
		}
	}
	return out
}

// matchTypeDeclaration 从一行里找出类型型声明的关键字与紧随其后的名字。
//
// 关键字可以出现在行中间（Java/Kotlin/TS 的 `public class X`、
// `export class X`、`pub struct X`、`public record X`），所以是**扫描 token**
// 而不是匹配行首。`?` 前缀（TS 的 `export default class`）同样覆盖。
func matchTypeDeclaration(line string, kinds []string) (name string, ok bool) {
	tokens := strings.Fields(line)
	for i, tok := range tokens {
		if !isTypeKeyword(tok, kinds) {
			continue
		}
		if i+1 >= len(tokens) {
			return "", false
		}
		// 声明名后可能紧跟开括号或冒号：Go/Java/TS 的 `struct{}` / `class X{`，
		// Python/Ruby 的 `class Foo:`。只削掉这些**分隔标点**，不碰名字本身。
		n := strings.TrimRight(tokens[i+1], "{(<[:;,")
		// 泛型参数（`class Foo<T>`）只取参数前的名字：与基名比的是 Foo 而不是 Foo<T>。
		if j := strings.IndexAny(n, "<[("); j > 0 {
			n = n[:j]
		}
		if !identifierShaped(n) {
			return "", false
		}
		return n, true
	}
	return "", false
}

// isTypeKeyword 判定一个 token 是不是本扩展名下的类型声明关键字
// （允许被标点包围：`(type`、`type`、`type`）。
func isTypeKeyword(tok string, kinds []string) bool {
	tok = strings.Trim(tok, "(){},;")
	for _, k := range kinds {
		if tok == k {
			return true
		}
	}
	return false
}

// identifierShaped 判定 token 是否像一个类型名（`[A-Za-z_][A-Za-z0-9_]*`）。
// 不满足就不认这条声明——宁可漏认（返回 ""，不排除任何锚点），不可错认。
func identifierShaped(s string) bool {
	return identifierRE.MatchString(s)
}

// normalizeName 是 §6 更正块的归一化：剥离 `_` `-` `.` 后小写。
//
// `.` 必须在集合里：TS 的 `user.service` 就靠剥掉点号才等于 `UserService`。
func normalizeName(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("_", "", "-", "", ".", "").Replace(s)
	return s
}

// baseNameWithoutExt 取最后一个路径分隔符之后的文件名，并剥掉**最后一个**扩展名。
//
// 只剥最后一个（§6 更正块第 3 处缺口）：`user.service.ts` → `user.service`，
// 剥成 `user` 就与 `UserService` 的归一化结果对不上了。
func baseNameWithoutExt(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}
	if i := strings.LastIndex(path, "."); i > 0 {
		return path[:i]
	}
	return path
}

// extOf 返回小写、不带点的扩展名；没有扩展名 → ""（→ 不排除任何锚点，D24）。
//
// 与 baseNameWithoutExt 共用"最后一个分隔符之后"这个前提，避免两处各判一次
// 路径分隔符而漂移：基名 = `<name>.<ext>`，所以基名比 name 长出来的那一段就是扩展名。
func extOf(path string) string {
	base := path
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	name := baseNameWithoutExt(base)
	if len(base) <= len(name) || base[len(name)] != '.' {
		return ""
	}
	return strings.ToLower(base[len(name)+1:])
}
