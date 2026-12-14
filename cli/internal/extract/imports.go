package extract

import (
	"regexp"
	"sort"
	"strings"
)

// 本文件实现 Imports：把一门语言的导入声明抽成**规范化的导入集合**
// （排序、去重、稳定）。它是 C3 判定的另一半，也是 `R` 正向（"本文件依赖谁"）的输入。
//
// 抽出来的是**写给源码的那个符号**（Go 的导入路径、Python 的模块名、TS 的模块说明符、
// C 的头文件名…），不是项目里的文件路径：`github.com/x/y` → `src/y/y.go` 这一步需要
// 覆盖集合，只有调用方（sync）有。本包不做这个映射，也不该做。
//
// 归一化的口径只有两条（都写进了测试）：
//   - **去掉语法装饰**：引号、`<>`、Java 的 `.*` 与静态导入的成员段、Kotlin 的 `as` 别名、
//     C# 的别名左值。留下的是"依赖的那个东西"。
//   - **排序 + 去重**：同一份内容任意次调用字节相同，且与书写顺序无关——集合不该有顺序。

// regexp 一律是**包级只读**的字面量：正则的编译只做一次，且没有可变状态。
var (
	// Go：单条导入 `import [别名] "路径"`（Go 规范允许反引号作字符串定界符）。
	goImportSingleRE = regexp.MustCompile("(?m)^\\s*import\\s+(?:[A-Za-z_.][A-Za-z0-9_.]*\\s+)?[\"`]([^\"`]+)[\"`]")
	// Go：导入块 `import ( … )`。
	goImportBlockRE = regexp.MustCompile(`(?ms)^\s*import\s*\(([^)]*)\)`)
	// Go：块内每一行的路径（块里一行只有一个字符串字面量：别名在前、路径在后）。
	goImportPathRE = regexp.MustCompile("(?m)[\"`]([^\"`]+)[\"`]")

	// Python：`import a.b as c, d.e`。
	pythonImportRE = regexp.MustCompile(`(?m)^\s*import\s+([^\n]+)`)
	// Python：`from a.b import …`（相对导入的 `.`/`..` 原样保留）。
	pythonFromRE = regexp.MustCompile(`(?m)^\s*from\s+([.\w]+)\s+import\s`)

	// TS/JS：`import|export … from "x"` 与副作用导入 `import "x"`（ECMA-262 Modules）。
	esFromRE = regexp.MustCompile(`(?m)^\s*(?:import|export)\s+(?:[^'"\n]*?\bfrom\s+)?['"]([^'"]+)['"]`)
	// CommonJS 的 require() 与动态 import()。
	esRequireRE = regexp.MustCompile(`(?m)\brequire\s*\(\s*['"]([^'"]+)['"]`)
	esDynamicRE = regexp.MustCompile(`(?m)\bimport\s*\(\s*['"]([^'"]+)['"]`)

	// Java：`import [static] a.b.C|a.b.*;`（JLS §7.5）。
	javaImportRE = regexp.MustCompile(`(?m)^\s*import\s+(static\s+)?([\w.]+(?:\.\*)?)\s*;`)

	// Kotlin：`import a.b.C`、`import a.b.*`、`import a.b.C as D`。
	// 段与段之间显式地以 `.` 相连：直接把 `.` 塞进字符类会让贪婪匹配把段末的
	// 点也吃掉（`kotlin.math.*` 变成 `kotlin.math.`），通配符就脱不掉了。
	kotlinImportRE = regexp.MustCompile(`(?m)^\s*import\s+([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_*][A-Za-z0-9_]*)*)`)

	// Rust：`use a::b::c;`、`use a::b::{c, d};`。
	rustUseRE = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?use\s+([A-Za-z_]\w*(?:::[A-Za-z_]\w*)*)`)
	// Rust：`mod x;`（本文件依赖 x.rs）与 `extern crate x;`。
	rustModRE    = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?mod\s+(\w+)\s*;`)
	rustExternRE = regexp.MustCompile(`(?m)^\s*extern\s+crate\s+(\w+)`)

	// Swift：`import [kind] Module[.Sub]`。
	swiftImportRE = regexp.MustCompile(`(?m)^\s*(?:@\w+\s+)?import\s+(?:(?:class|struct|enum|protocol|func|var|let|typealias)\s+)?([A-Za-z_][\w.]*)`)

	// Ruby：`require` / `require_relative` / `load`。
	rubyRequireRE = regexp.MustCompile(`(?m)^\s*(?:require|require_relative|load)\s*\(?\s*['"]([^'"]+)['"]`)

	// C/C++：`#include <x>` 与 `#include "x"`。
	includeRE = regexp.MustCompile(`(?m)^\s*#\s*include\s*[<"]([^>"]+)[>"]`)

	// C#：`using [static] X.Y;`、`global using X;`，以及别名 `using A = B.C;`。
	csharpUsingRE = regexp.MustCompile(`(?m)^\s*(?:global\s+)?using\s+(?:static\s+)?([A-Za-z_][\w.]*)\s*;`)
	csharpAliasRE = regexp.MustCompile(`(?m)^\s*(?:global\s+)?using\s+\w+\s*=\s*([A-Za-z_][\w.]*)\s*;`)
)

// Imports 返回导入集合（规范化、排序、去重）。C3 判定与 R 正向都靠它。
//
// LangOther 不做任何猜测，返回空集合（§3.2）。
// 空集合返回 nil（Go 惯例），所以比较集合是否相等要用 slices.Equal，
// 不能用 `==` 或 `reflect.DeepEqual` 之外的手写循环——本包内部统一走 sortedSet。
func Imports(src []byte, lang Lang) []string {
	return sortedSet(collectImports(codeScoped(src, lang), lang))
}

// collectImports 按语言分派。每个分支只做"取匹配 + 归一化"，排序去重由调用方统一做。
func collectImports(text string, lang Lang) []string {
	switch lang {
	case LangGo:
		return collectGoImports(text)
	case LangPython:
		return collectPythonImports(text)
	case LangTS, LangJS, LangVue, LangSvelte:
		return collectImportsBy(text, esFromRE, esRequireRE, esDynamicRE)
	case LangJava:
		return collectJavaImports(text)
	case LangKotlin:
		// 通配符 `.*` 要脱掉：依赖是那个包，不是"包里的所有名字"。
		return stripSuffix(collectImportsBy(text, kotlinImportRE), ".*")
	case LangRust:
		return collectImportsBy(text, rustUseRE, rustModRE, rustExternRE)
	case LangSwift:
		return collectImportsBy(text, swiftImportRE)
	case LangRuby:
		return collectImportsBy(text, rubyRequireRE)
	case LangC, LangCPP:
		return collectImportsBy(text, includeRE)
	case LangCSharp:
		return collectImportsBy(text, csharpUsingRE, csharpAliasRE)
	default:
		return nil
	}
}

// collectGoImports 处理单条导入与导入块。块里再用 goImportPathRE 逐行取路径——
// 块内的别名（`f "fmt"`、`_ "x"`、`. "strings"`）在这个形态下自然被忽略，
// 因为它们与路径的区别只在于引号前有没有东西，而我们要的就是引号里的东西。
func collectGoImports(text string) []string {
	var out []string
	for _, m := range goImportSingleRE.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	for _, block := range goImportBlockRE.FindAllStringSubmatch(text, -1) {
		for _, q := range goImportPathRE.FindAllStringSubmatch(block[1], -1) {
			out = append(out, q[1])
		}
	}
	return out
}

// collectPythonImports 处理 `import …` 与 `from … import …`。
//
// `import a.b as c, d.e` 一条语句可以引入多个模块，逐个拆开；
// `from a.b import c` 只依赖 `a.b`（导入的是模块，不是里面的名字）。
func collectPythonImports(text string) []string {
	var out []string
	for _, m := range pythonImportRE.FindAllStringSubmatch(text, -1) {
		for _, part := range strings.Split(m[1], ",") {
			part = strings.TrimSpace(part)
			if i := strings.Index(part, " as "); i >= 0 {
				part = strings.TrimSpace(part[:i])
			}
			if part != "" {
				out = append(out, part)
			}
		}
	}
	for _, m := range pythonFromRE.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// collectJavaImports 归一化 Java 的两种特殊形态（JLS §7.5）：
//
//   - 按需导入（`java.util.*`）脱掉通配符：依赖是那个包；
//   - **静态**导入（`import static java.lang.Math.max`）的依赖是那个类，
//     所以非通配形态要再去掉最后一个成员段。通配形态（`…Const.*`）天然就是类名。
func collectJavaImports(text string) []string {
	var out []string
	for _, m := range javaImportRE.FindAllStringSubmatch(text, -1) {
		isStatic, raw := m[1] != "", m[2]
		p := strings.TrimSuffix(raw, ".*")
		if isStatic && !strings.HasSuffix(raw, ".*") {
			p = dropLastSegment(p)
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// collectImportsBy 是"逐正则取第一捕获组"的公共实现。
func collectImportsBy(text string, res ...*regexp.Regexp) []string {
	var out []string
	for _, re := range res {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if m[1] != "" {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// stripSuffix 去掉每个元素的后缀（用于 Kotlin 的 `.*`）。
func stripSuffix(in []string, suffix string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, strings.TrimSuffix(s, suffix))
	}
	return out
}

// dropLastSegment 去掉点分路径的最后一段（无点可去时返回空串：那不是一条有效导入）。
func dropLastSegment(p string) string {
	if i := strings.LastIndex(p, "."); i > 0 {
		return p[:i]
	}
	return ""
}

// sortedSet 排序 + 去重，产出确定性集合。空输入返回 nil。
//
// 它会**原地排序输入**：调用方传的都是刚构造出来的切片（没有任何人还持有它）。
//
// 每个公开集合函数（Exported / Imports）都从这里出去，所以"map 迭代顺序泄漏到输出"
// 这类不确定性在构造上不可能发生——本包没有任何 map 参与输出顺序。
func sortedSet(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	sort.Strings(in)
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}
