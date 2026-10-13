package cmd

import (
	"sort"
	"strings"

	"github.com/HosheaLi/idx/internal/extract"
)

// maxForwardRelations 是 R 字段里正向引用的上限（`ponytail: 上限 12 条、按路径字节序取前 12；
// 升级时机 = TESTING §7 的体积实测显示 R 是 I6 的主因，那时改成按"最常一起改"排序））。
//
// 为什么要上限：一个 Go 包的目录下可能有上百个文件，而 R 的用途是"改这里要一起看什么"——
// 一份列了 200 个路径的 R 与不写 R 是等价的（读取方等于没收到信息），
// 却要付出 I6 的体积预算。
const maxForwardRelations = 12

// relationResolver 把"导入集合"解析成 `R` 字段（§4.2：机械的导入图 + `[[反向引用]]`）。
//
// 它是**纯函数**：只依赖覆盖集合（一次求值的结果）与 go.mod 的 module 路径，
// 不碰文件系统、不碰 git。同一份输入连算多次字节相同——R 要进 INDEX.md，
// 一旦不稳定，每次 sync 都会产生 diff（那正是 §4.1 第 2 条要防的循环）。
type relationResolver struct {
	covered []string // 覆盖集合（已排序，`/` 分隔）
	inSet   map[string]struct{}
	byDir   map[string][]string // 目录 → 该目录下的直属文件（排序）
	goMod   string              // go.mod 的 module 路径；空 = 找不到 go.mod
}

func newRelationResolver(covered []string, goMod string) *relationResolver {
	r := &relationResolver{
		covered: append([]string(nil), covered...),
		inSet:   make(map[string]struct{}, len(covered)),
		byDir:   make(map[string][]string),
		goMod:   goMod,
	}
	sort.Strings(r.covered)
	for _, p := range r.covered {
		r.inSet[p] = struct{}{}
		dir := pathDir(p)
		r.byDir[dir] = append(r.byDir[dir], p)
	}
	for dir := range r.byDir {
		sort.Strings(r.byDir[dir])
	}
	return r
}

// forward 把 path 这个文件的导入集合解析成项目内**相对路径**（排序、去重、截断到上限）。
//
// 解析不出来的导入**静默丢弃**——它们指向标准库、第三方包、或项目外的东西，
// 而 R 的语义是"要一起读哪些文件"，项目外的文件读不到。
// 丢弃是安全的：R 不是覆盖集合（§9.1），漏一条关系不会让任何文件变成 MISSING。
func (r *relationResolver) forward(path string, lang extract.Lang, src []byte) []string {
	imports := extract.Imports(src, lang)
	if len(imports) == 0 {
		return nil
	}
	found := make(map[string]struct{})
	for _, imp := range imports {
		for _, target := range r.resolve(path, lang, imp) {
			if target == path {
				continue // 自引用不是"要一起读的**别的**文件"
			}
			found[target] = struct{}{}
		}
	}
	out := make([]string, 0, len(found))
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	if len(out) > maxForwardRelations {
		out = out[:maxForwardRelations]
	}
	return out
}

// resolve 是单条导入的解析。四种形态各有一条路径：
//
//  1. Go 的模块内绝对导入 —— 剥掉 go.mod 的 module 前缀，剩下的当**包目录**
//  2. 相对导入（`./x`、`../y/z`）—— TS/JS/Python/C 的头文件
//  3. 点号命名空间（Java/Kotlin/Python/C#）—— 点转斜杠后按**路径后缀**匹配
//  4. 其余（标准库、第三方、Swift 的框架导入）—— 空
func (r *relationResolver) resolve(from string, lang extract.Lang, imp string) []string {
	imp = strings.TrimSpace(imp)
	if imp == "" {
		return nil
	}

	// ① Go：只认模块内的导入。`strings` / `fmt` 这类没有前缀，直接落空。
	//
	// Go 模块模式**没有相对导入**，所以这一支必须在相对导入之前返回——
	// 否则源码里偶然出现的 `"./x"` 会被按文件路径解析出一个不存在的关系。
	if lang == extract.LangGo {
		if r.goMod == "" || (imp != r.goMod && !strings.HasPrefix(imp, r.goMod+"/")) {
			return nil
		}
		dir := strings.TrimPrefix(strings.TrimPrefix(imp, r.goMod), "/")
		return r.filesInDir(dir)
	}

	// ② 相对导入：相对**当前文件所在目录**解析。
	if strings.HasPrefix(imp, "./") || strings.HasPrefix(imp, "../") || strings.HasPrefix(imp, "/") {
		return r.resolvePath(normalizeRel(pathDir(from), imp))
	}

	// ③ 点号命名空间：`com.foo.Bar` → `com/foo/Bar`，再按路径后缀找同名文件。
	// 只有当整串都是一段段标识符时才这么解——否则 `Foundation`（Swift 的框架导入）
	// 会被当成一个顶层目录去扫，虽然扫不到东西，但语义是错的。
	if isDottedPath(imp) {
		return r.resolveDotted(strings.ReplaceAll(imp, ".", "/"))
	}

	// ④ C/C++ 的 `#include "foo.h"`：按相对路径解。
	if lang == extract.LangC || lang == extract.LangCPP {
		return r.resolvePath(normalizeRel(pathDir(from), imp))
	}
	return nil
}

// relExtensions 是"相对导入省略后缀"时依次尝试的补全表。
//
// 顺序固定（不是 map 遍历）：同一份输入必须给出同一个结果，否则 INDEX.md
// 每次重跑都可能不同（§4.1 第 2 条）。
var relExtensions = []string{
	".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rb",
	".java", ".kt", ".swift", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp", ".cs",
}

// relIndexes 是"导入的是一个目录"时依次尝试的索引文件。
var relIndexes = []string{
	"/index.ts", "/index.tsx", "/index.js", "/__init__.py", "/mod.rs",
}

// resolvePath 把一个候选相对路径解析成覆盖集合里的文件。
//
// 命中顺序：字面 → 补后缀 → 目录索引文件 → 都未命中则当作**目录**取直属文件。
// 最后那一步是 Go/Java 的包语义（导入指向目录），也是 TS 里 `./util` 指向一个目录的写法。
func (r *relationResolver) resolvePath(base string) []string {
	base = strings.Trim(base, "/")
	if base == "" {
		return nil
	}
	if _, ok := r.inSet[base]; ok {
		return []string{base}
	}
	for _, ext := range relExtensions {
		if _, ok := r.inSet[base+ext]; ok {
			return []string{base + ext}
		}
	}
	for _, idx := range relIndexes {
		if _, ok := r.inSet[base+idx]; ok {
			return []string{base + idx}
		}
	}
	return r.filesInDir(base)
}

// resolveDotted 解析点号命名空间。
//
// 用**路径后缀**而不是前缀：真实工程里 Java 的包路径前面永远挂着一串源根
// （`src/main/java/com/x/OrderService.java`），而导入写的是 `com.x.OrderService`。
// 按前缀匹配会一条都命中不了——这正是它第一次实现时的缺陷。
//
// 后缀匹配要求**段边界对齐**（`hasPathSuffix` 比的是 `"/" + 后缀`）：
// 否则 `com/x/R` 会命中 `foo/com/x/R2.java` 这类无关文件。
func (r *relationResolver) resolveDotted(rel string) []string {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return nil
	}
	var out []string
	for _, p := range r.covered {
		if p == rel || hasPathSuffix(p, rel) {
			out = append(out, p)
			continue
		}
		for _, ext := range relExtensions {
			if p == rel+ext || hasPathSuffix(p, rel+ext) {
				out = append(out, p)
				break
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	// 一个文件都没命中 → 当作包目录（Java 的 `import com.x.*` / 包名导入）。
	return r.filesInDir(rel)
}

// hasPathSuffix 判断 p 是否以 `/<suffix>` 结尾（段边界对齐）。
func hasPathSuffix(p, suffix string) bool {
	return strings.HasSuffix(p, "/"+suffix)
}

// filesInDir 返回目录 dir 下的**直属**覆盖文件（排序）。
//
// 只取直属：Go 的包导入指向一个包（一个目录），而不递归到子目录——
// 子目录是另一个包。"递归包含一切"会让 R 迅速变成整棵子树。
func (r *relationResolver) filesInDir(dir string) []string {
	dir = strings.Trim(dir, "/")
	if dir == "" {
		return nil
	}
	return r.byDir[dir]
}

// pathDir 返回 `/` 分隔路径的目录部分（无目录时返回 ""）。
func pathDir(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

// normalizeRel 把 `../x` 这类相对路径按 `dir` 归一化。
//
// 手写而不是 path.Clean：`path.Clean` 会接受绝对路径并保留前导 `/`，
// 而这里的输入来自源码里的字符串，`/etc/passwd` 这种绝对包含一旦
// 原样传下去，就会去覆盖集合里找一个绝对路径——找不到（所以无害），
// 但语义上它不该走这条路。手工归一化顺带把"越过根"的 `../..` 吃掉。
func normalizeRel(dir, rel string) string {
	parts := []string{}
	if dir != "" {
		parts = append(parts, strings.Split(dir, "/")...)
	}
	for _, seg := range strings.Split(rel, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, seg)
		}
	}
	return strings.Join(parts, "/")
}

// isDottedPath 判断整串是否是"点号分隔的标识符序列"（每个段都由标识符字符组成）。
//
// 承重的是"每一段都合法"：`java.util.List` 是，而 `./x`、`a/b`、`Foundation`、
// `std::vector` 都不该走这条路（`Foundation` 会被当成一个顶层目录 `Foundation/`）。
// 单段（没有点）也返回 true——Python 的 `import foo` 就是这种形态。
func isDottedPath(s string) bool {
	if strings.ContainsAny(s, "/\\:<>\"'") {
		return false
	}
	for _, seg := range strings.Split(s, ".") {
		if !isIdent(seg) {
			return false
		}
	}
	return s != ""
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// readGoModule 从 go.mod 的文本里取 module 路径（找不到 → ""）。
//
// 只认 `module <path>` 这一种形态；`//` 注释与空行跳过。
// 不引第三方 TOML 库的理由与 internal/tomlx 相同：这里只需要一行。
func readGoModule(goMod string) string {
	for _, line := range strings.Split(goMod, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "module") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "module"))
		if i := strings.Index(rest, "//"); i >= 0 {
			rest = strings.TrimSpace(rest[:i])
		}
		return strings.Trim(rest, `"`)
	}
	return ""
}

// mergeRelations 把正向引用与反向引用拼成 R 字段的文本（§4 的形状）：
//
//	R: src/a.go, src/b.go, [[src/c.go]]
//
// 正向在左、`[[反向]]` 在右，两组各自按路径字节序——顺序稳定是硬要求
// （§4.1 第 2 条：不稳定就会每次重跑都产生 diff）。
func mergeRelations(forward, reverse []string) string {
	parts := make([]string, 0, len(forward)+len(reverse))
	parts = append(parts, forward...)
	for _, r := range reverse {
		parts = append(parts, "[["+r+"]]")
	}
	return strings.Join(parts, ", ")
}

// parseRelations 把 R 字段的文本拆回（正向, 反向）。
//
// 解析必须容忍任意历史文本（INDEX.md 是人也能编辑的文件）：
// 空段跳过、`[[x]]` 识别为反向、其余按原样当正向路径。
func parseRelations(r string) (forward, reverse []string) {
	for _, part := range strings.Split(r, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "[[") && strings.HasSuffix(part, "]]") {
			inner := strings.TrimSpace(part[2 : len(part)-2])
			if inner != "" {
				reverse = append(reverse, inner)
			}
			continue
		}
		forward = append(forward, part)
	}
	return forward, reverse
}
