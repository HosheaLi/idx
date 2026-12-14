package extract

import (
	"testing"

	"github.com/HosheaLi/idx/internal/coverage"
)

// Detect 的后缀表逐条都能查到独立来源（TESTING §1：期望值不得从实现反推）：
//
//   - Go 工具链：`.go`；
//   - Python：`.py`（源码）与 `.pyi`（PEP 484 类型存根，与本文件同语法）；
//   - TypeScript 编译器：`.ts` `.tsx` `.mts` `.cts`；
//   - Node/ECMAScript：`.js` `.jsx` `.mjs` `.cjs`；
//   - Java `.java`；Kotlin `.kt` `.kts`；Rust `.rs`；Ruby `.rb`；C# `.cs`；
//   - GCC 的"后缀决定语言"表（Options Controlling the Kind of Output）：
//     `.c`/`.h` 归 C；`.cc`/`.cpp`/`.cxx`/`.hpp`/`.hh`/`.hxx` 归 C++；
//   - 白名单里"无声明"的那批（`internal/coverage/rules.go` 的 defaultExtensions
//     扣掉上面的代码后缀）一律 LangOther —— §3.2 逐条点名了
//     md/json/yaml/toml/sql/css/html/xml/properties。
func TestDetect_后缀判定(t *testing.T) {
	cases := []struct {
		path string
		want Lang
	}{
		{"src/main.go", LangGo},
		{"a.py", LangPython},
		{"pkg/a.pyi", LangPython},
		{"app.swift", LangSwift},
		{"a.ts", LangTS},
		{"a.tsx", LangTS},
		{"a.mts", LangTS},
		{"a.cts", LangTS},
		{"a.js", LangJS},
		{"a.jsx", LangJS},
		{"a.mjs", LangJS},
		{"a.cjs", LangJS},
		{"A.java", LangJava},
		{"a.kt", LangKotlin},
		{"build.gradle.kts", LangKotlin},
		{"lib.rs", LangRust},
		{"a.rb", LangRuby},
		{"a.c", LangC},
		{"include/a.h", LangC},
		{"a.cc", LangCPP},
		{"a.cpp", LangCPP},
		{"a.cxx", LangCPP},
		{"a.hpp", LangCPP},
		{"a.hh", LangCPP},
		{"a.hxx", LangCPP},
		{"a.cs", LangCSharp},
		{"App.vue", LangVue},
		{"components/Card.svelte", LangSvelte},
	}

	for _, c := range cases {
		if got := Detect(c.path); got != c.want {
			t.Errorf("Detect(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// 无声明文件与未知后缀都必须是 LangOther（§3.2 第 3 条）。
func TestDetect_无声明与未知后缀(t *testing.T) {
	for _, path := range []string{
		"README.md", "package.json", "conf.yaml", "conf.yml", "go.mod",
		"Cargo.toml", "schema.sql", "style.css", "style.scss", "index.html",
		"pom.xml", "app.properties", "view.jsp", "page.ftl",
		"LICENSE", "Makefile", ".gitignore", "noext", "a.bin", "a.tar.gz",
		"a.go.bak", "a.txt", "",
	} {
		if got := Detect(path); got != LangOther {
			t.Errorf("Detect(%q) = %q, want %q", path, got, LangOther)
		}
	}
}

// 大小写不敏感：与 internal/coverage 的后缀判定同口径
// （rules.go 的 whitelistedExtension 用 strings.ToLower 比后缀）。
// 理由不是审美：macOS/Windows 的文件系统本身不区分大小写，同一个文件在别人的
// 机器上算 `A.PY` 在这里算 `a.py` 会得到两种 A/R，索引不可移植。
func TestDetect_大小写不敏感(t *testing.T) {
	cases := []struct {
		path string
		want Lang
	}{
		{"A.GO", LangGo},
		{"A.PY", LangPython},
		{"A.SWIFT", LangSwift},
		{"A.TSX", LangTS},
		{"A.CPP", LangCPP},
		{"A.VUE", LangVue},
	}
	for _, c := range cases {
		if got := Detect(c.path); got != c.want {
			t.Errorf("Detect(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// Lang 的取值是写进报告与调试输出的字符串，钉死字面量。
func TestLang_字面量(t *testing.T) {
	cases := []struct {
		lang Lang
		want string
	}{
		{LangGo, "go"}, {LangSwift, "swift"}, {LangPython, "python"},
		{LangTS, "typescript"}, {LangJS, "javascript"}, {LangJava, "java"},
		{LangKotlin, "kotlin"}, {LangRust, "rust"}, {LangRuby, "ruby"},
		{LangC, "c"}, {LangCPP, "cpp"}, {LangCSharp, "csharp"},
		{LangVue, "vue"}, {LangSvelte, "svelte"},
		{LangOther, "other"},
	}
	for _, c := range cases {
		if string(c.lang) != c.want {
			t.Errorf("Lang = %q, want %q", string(c.lang), c.want)
		}
	}
}

// 覆盖白名单（internal/coverage 的 defaultExtensions，27 项）与本包的语言表是
// **两张必须对齐的表**：白名单决定"哪些文件进覆盖集合"，Detect 决定"进来之后
// 按什么语法抽 A/R"。若白名单里出现一个 Detect 不认识的**代码**后缀，那个文件的
// A/R 会恒为空——索引会安静地少掉一整个语言的契约，而没有任何一处会报错。
//
// 这份测试就是那条不变量：白名单扣掉"无声明文件类型"之后，每个后缀都必须
// 映射到一个真实语言。白名单将来加后缀 → 这条测试会红，逼着这里做一次决定。
func TestDetect_与覆盖白名单对齐(t *testing.T) {
	noDecl := map[string]bool{
		"css": true, "ftl": true, "html": true, "jsp": true, "json": true,
		"md": true, "properties": true, "scss": true, "sql": true,
		"toml": true, "xml": true, "yaml": true, "yml": true,
	}

	checked := 0
	for _, ext := range coverage.DefaultRules().Extensions {
		lang := Detect("x." + ext)
		switch {
		case noDecl[ext] && lang != LangOther:
			t.Errorf("后缀 %q 是无声明文件类型，Detect 却给了 %q", ext, lang)
		case !noDecl[ext] && lang == LangOther:
			t.Errorf("后缀 %q 在白名单里是代码文件，Detect 却不认识（A/R 会恒为空）", ext)
		}
		checked++
	}
	if checked != 27 {
		t.Errorf("白名单有 %d 项，测试里按 27 项核对——表变了，这条注释与 noDecl 都要跟着改", checked)
	}
}
