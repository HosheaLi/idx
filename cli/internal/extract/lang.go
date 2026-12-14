// Package extract 从源代码文本里机械地抽取 `A`（契约）与 `R`（关系）所需的两个
// 集合——导出声明与导入——并据此判定 §7.1 的变更分类（C1/C2/C3/C4）。
//
// 它是**纯函数包**：零 IO、零模型、零第三方依赖，输入是 []byte，输出是字符串。
// 唯一的外部输入是调用方给出的 Lang 与状态位。
//
// # 为什么是正则
//
// ARCHITECTURE §11 明确：tree-sitter 多语言解析 M2 不做，"用正则起步，判错保守降级 C4"。
// 于是本包的写法是**先选保守方向，再谈准不准**：
//
//   - 判得出 → 给出集合；
//   - **判不准 → 不猜**：Classify 直接返回 C4（当作要重做），并把触发条件写在
//     对应实现处与下方清单里（§7.1 末的"保守降级"）。
//
// 误判的代价不对称，这是全包所有取舍的判据：漏报一次接口变更 → `A` 静默陈旧
// （agent 读到过期契约而不自知，ARCH §7.1 的默认失败模式）；误报一次 → 多算一次
// `A`/`R`（纯函数、零模型），或降级成 C4 多写一次 `F`（本来 C1/C2 也要重写）。
// 所以宁可靠向"多算"。
//
// # 判不准的触发条件（→ Classify 返回 C4）
//
//  1. 输入不是合法 UTF-8：正则按字节跑，声明边界无法保证；
//  2. 声明跨界且续行超过 maxJoinLines：签名边界无法确定（正常的多行签名与多行
//     `import (...)` 由"括号平衡续行"兜住，不落这一支）；
//  3. JavaScript 的 `module.exports = {` 多行对象字面量：正则枚举不出导出名。
//
// 这三条都在实现处逐条注释，`Classify` 的测试里逐条钉死。
//
// # 已知误判（不降级，如实记账）
//
//   - Go 的 `type X struct{...}` / `interface{...}` **整块**进 `A`（成员就是契约），
//     其余语言的类体成员各自作为独立声明抽取；
//   - Java/Kotlin/Swift/TS/C# 的**字段**（非方法成员）不进 `A`，字段增删会判成 C1；
//   - C/C++ 的宏（`#define`）、函数指针声明、Ruby 的 `=begin` 块注释与 heredoc、
//     Rust 的 `r#"..."#`、C++ 的 `R"(...)"`、C# 的 `@"..."` 不做特判；
//   - 正则不认识的语法一律"看不见"，而不是猜测。
package extract

import (
	"path"
	"strings"
)

// Lang 由扩展名判定；未知后缀 → LangOther。
type Lang string

const (
	LangGo     Lang = "go"
	LangSwift  Lang = "swift"
	LangPython Lang = "python"
	LangTS     Lang = "typescript"
	LangJS     Lang = "javascript"
	LangJava   Lang = "java"
	LangKotlin Lang = "kotlin"
	LangRust   Lang = "rust"
	LangRuby   Lang = "ruby"
	LangC      Lang = "c"
	LangCPP    Lang = "cpp"
	LangCSharp Lang = "csharp"
	// LangVue / LangSvelte 是 SFC（单文件组件）：模板与样式之外还有一段
	// `<script>`，A/R 只从那段里抽（见 sfc.go）。
	//
	// 它们**不在内置后缀白名单里**：`.vue` / `.svelte` 是否进覆盖集合由项目用
	// `.idx.toml` 的 `extensions` 显式决定（默认为 27 项代码/配置/文档后缀）。
	// 这张表只回答"进来之后按什么语法抽"，白名单回答"进不进来"，两者刻意解耦。
	LangVue    Lang = "vue"
	LangSvelte Lang = "svelte"
	LangOther  Lang = "other"
)

// langByExt 是后缀 → 语言的唯一映射。
//
// 后缀取**小写、不带点**，与 internal/coverage 的 Rules.Extensions 同口径：
// 那个白名单决定"哪些文件进覆盖集合"，这里决定"进来之后按什么语法抽"。
// 两张表必须一致——白名单里出现的每一个后缀要么在这里有语言，要么落到 LangOther
// 的"无声明"一侧（`.md`/`.json`/…），不能出现"白名单认识、这里不认识"的代码后缀，
// 那会让一个代码文件的 A/R 恒为空。
//
// 反向不成立：这里有、白名单里没有的后缀是**可选类型**——用户通过 `.idx.toml`
// 把它加进白名单后才进集合（`.vue` / `.svelte` 就是这一类）。
//
// 只读表，不迭代（迭代顺序不会泄漏到输出）。
var langByExt = map[string]Lang{
	"go":     LangGo,
	"swift":  LangSwift,
	"py":     LangPython,
	"pyi":    LangPython,
	"ts":     LangTS,
	"tsx":    LangTS,
	"mts":    LangTS,
	"cts":    LangTS,
	"js":     LangJS,
	"jsx":    LangJS,
	"mjs":    LangJS,
	"cjs":    LangJS,
	"java":   LangJava,
	"kt":     LangKotlin,
	"kts":    LangKotlin,
	"rs":     LangRust,
	"rb":     LangRuby,
	"c":      LangC,
	"h":      LangC,
	"cc":     LangCPP,
	"cpp":    LangCPP,
	"cxx":    LangCPP,
	"hpp":    LangCPP,
	"hh":     LangCPP,
	"hxx":    LangCPP,
	"cs":     LangCSharp,
	"vue":    LangVue,
	"svelte": LangSvelte,
}

// Detect 由文件路径判定语言；未知后缀（含无后缀）→ LangOther。
//
// 后缀判定**大小写不敏感**：`A.PY` 与 `a.py` 是同一个文件（macOS/Windows 的文件
// 系统就是这样），同一个文件在两台机器上给出不同的 A/R 会让索引不可移植。
// 口径与 internal/coverage 的 whitelistedExtension 一致。
//
// `path.Ext` 对 `.gitignore` 这类点文件返回整个 `.gitignore`，但映射表里没有它，
// 于是自然落到 LangOther——不需要为点文件另写分支。
func Detect(filePath string) Lang {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(path.Base(filePath)), "."))
	if lang, ok := langByExt[ext]; ok {
		return lang
	}
	return LangOther
}
