package cmd

import (
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/extract"
)

// TestRelation_Go模块内导入解析到目录下全部文件 是 R 正向的判据。
//
// 依据：Go 规范里一条 import 指向一个**包**，而包是一个目录（同目录下的
// 所有 .go 文件；子目录是另一个包）。所以 R 应当列出该目录下的全部文件，
// 而不是递归到子目录——递归会让 R 迅速长成整棵子树。
func TestRelation_Go模块内导入解析到目录下全部文件(t *testing.T) {
	covered := []string{"a.go", "b/b.go", "b/b_test.go", "b/sub/c.go", "c.go"}
	r := newRelationResolver(covered, "example.com/m")

	src := []byte("package main\n\nimport (\n\t\"example.com/m/b\"\n\t\"fmt\"\n)\n\nfunc A() {}\n")
	got := r.forward("a.go", extract.LangGo, src)
	want := []string{"b/b.go", "b/b_test.go"}
	if !equalStrings(got, want) {
		t.Errorf("forward = %v，期望 %v（`fmt` 是标准库、`b/sub` 是另一个包）", got, want)
	}
}

// TestRelation_Go标准库与外部包落空 断言"解析不出来就静默丢弃"。
//
// 依据：R 的语义是"要一起读哪些文件"，项目外的文件读不到。漏一条关系**不会**
// 让任何文件变成 MISSING/ORPHAN（R 不是覆盖集合，§9.1），所以丢弃是安全的。
func TestRelation_Go标准库与外部包落空(t *testing.T) {
	r := newRelationResolver([]string{"a.go"}, "example.com/m")
	src := []byte("package main\n\nimport (\n\t\"fmt\"\n\t\"github.com/other/pkg\"\n)\n")
	if got := r.forward("a.go", extract.LangGo, src); len(got) != 0 {
		t.Errorf("标准库与外部包都该落空，实际 %v", got)
	}
}

// TestRelation_无goMod时Go导入一律落空 断言"缺项目元信息"的降级方向。
//
// 依据：没有 module 路径就无法把 import 映射成项目内路径。**不猜**——
// 猜测的产物是错的 R，而错的 R 会让 agent 去读不相关的文件。
func TestRelation_无goMod时Go导入一律落空(t *testing.T) {
	r := newRelationResolver([]string{"a.go", "b/b.go"}, "")
	src := []byte("package main\n\nimport \"example.com/m/b\"\n")
	if got := r.forward("a.go", extract.LangGo, src); len(got) != 0 {
		t.Errorf("没有 go.mod 时应当落空，实际 %v", got)
	}
}

// TestRelation_TS相对导入按字面路径命中 断言相对导入的解析。
func TestRelation_TS相对导入按字面路径命中(t *testing.T) {
	covered := []string{"web/a.ts", "web/b.ts", "web/util/c.ts"}
	r := newRelationResolver(covered, "")
	src := []byte("import { b } from \"./b\";\nimport { c } from \"./util/c\";\n")
	got := r.forward("web/a.ts", extract.LangTS, src)
	want := []string{"web/b.ts", "web/util/c.ts"}
	if !equalStrings(got, want) {
		t.Errorf("forward = %v，期望 %v", got, want)
	}
}

// TestRelation_Java点号命名空间映射到同名文件 断言"点转斜杠 + 同名文件"这条路径。
func TestRelation_Java点号命名空间映射到同名文件(t *testing.T) {
	covered := []string{"src/main/java/com/x/OrderService.java", "src/main/java/com/x/Other.java"}
	r := newRelationResolver(covered, "")
	src := []byte("package com.x;\n\nimport com.x.OrderService;\n")
	got := r.forward("src/main/java/com/x/Other.java", extract.LangJava, src)
	want := []string{"src/main/java/com/x/OrderService.java"}
	if !equalStrings(got, want) {
		t.Errorf("forward = %v，期望 %v", got, want)
	}
}

// TestRelation_自引用被排除 断言 `./a.ts` 导入自己不会出现在 R 里。
//
// 依据：R 的语义是"要**一起**读哪些文件"——把自己列进去没有信息量。
func TestRelation_自引用被排除(t *testing.T) {
	r := newRelationResolver([]string{"web/a.ts"}, "")
	src := []byte("import { a } from \"./a\";\n")
	if got := r.forward("web/a.ts", extract.LangTS, src); len(got) != 0 {
		t.Errorf("自引用不该进 R，实际 %v", got)
	}
}

// TestRelation_截断到上限且稳定 断言上限是确定性的（不是 map 顺序的副产物）。
//
// 依据：§4.1 第 2 条——INDEX.md 必须逐字节可复现，任何"每次重跑都可能不同"
// 的顺序都会产生 diff，实测曾导致无限提交循环。
func TestRelation_截断到上限且稳定(t *testing.T) {
	covered := []string{"web/a.ts"}
	for i := 0; i < maxForwardRelations+6; i++ {
		covered = append(covered, "web/d"+string(rune('a'+i))+".ts")
	}
	r := newRelationResolver(covered, "")
	var imports strings.Builder
	for i := 0; i < maxForwardRelations+6; i++ {
		imports.WriteString("import \"./d" + string(rune('a'+i)) + "\";\n")
	}
	src := []byte(imports.String())

	first := r.forward("web/a.ts", extract.LangTS, src)
	if len(first) != maxForwardRelations {
		t.Fatalf("应当截断到 %d 条，实际 %d 条", maxForwardRelations, len(first))
	}
	if !sortedAscending(first) {
		t.Errorf("截断结果必须有序（确定性）: %v", first)
	}
	for i := 0; i < 5; i++ {
		if got := r.forward("web/a.ts", extract.LangTS, src); !equalStrings(got, first) {
			t.Fatalf("第 %d 次调用结果不同：%v vs %v", i, got, first)
		}
	}
}

// TestRelation_merge与parse往返 断言 R 文本的读写同构。
//
// 依据：§4 的形状是"正向引用, 正向引用, [[反向引用]]"；
// 解析必须容忍任意历史文本（INDEX.md 是人也编辑的文件）。
func TestRelation_merge与parse往返(t *testing.T) {
	for _, tc := range []struct {
		forward, reverse []string
		want             string
	}{
		{nil, nil, ""},
		{[]string{"a.go"}, nil, "a.go"},
		{nil, []string{"c.go"}, "[[c.go]]"},
		{[]string{"a.go", "b.go"}, []string{"c.go"}, "a.go, b.go, [[c.go]]"},
	} {
		got := mergeRelations(tc.forward, tc.reverse)
		if got != tc.want {
			t.Errorf("mergeRelations(%v, %v) = %q，期望 %q", tc.forward, tc.reverse, got, tc.want)
		}
		f, rv := parseRelations(got)
		if !equalStrings(f, tc.forward) || !equalStrings(rv, tc.reverse) {
			t.Errorf("往返不一致：%q → forward=%v reverse=%v", got, f, rv)
		}
	}
	// 容错：多余的空白与空段不该产生幽灵路径。
	f, rv := parseRelations("  a.go ,  , [[ c.go ]] ")
	if !equalStrings(f, []string{"a.go"}) || !equalStrings(rv, []string{"c.go"}) {
		t.Errorf("容错解析失败：forward=%v reverse=%v", f, rv)
	}
}

// TestRelation_readGoModule 断言只认 `module <path>` 一行。
//
// 依据：ARCHITECTURE §2.2 用的是最小 TOML 子集；这里只需要一行，
// 引第三方 TOML 库没有收益（梯子：标准库/一行能写就不引依赖）。
func TestRelation_readGoModule(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"module example.com/m\n\ngo 1.26\n", "example.com/m"},
		{"// 注释\nmodule example.com/m // trailing\n", "example.com/m"},
		{"module \"example.com/quoted\"\n", "example.com/quoted"},
		{"go 1.26\n", ""},
		{"", ""},
	} {
		if got := readGoModule(tc.in); got != tc.want {
			t.Errorf("readGoModule(%q) = %q，期望 %q", tc.in, got, tc.want)
		}
	}
}

// TestPlanFor_C0到C4的动作表 是 §7.1 + D25 的逐行落地。
//
// 期望值来自冻结文档 D25 的动作表（不是从实现反推）：
//
//	C4(状态位) → 全量；C0(去注释相同) → 全保留；C1 → F+S；C3 → F+R+S；C2 → 全量
func TestPlanFor_C0到C4的动作表(t *testing.T) {
	oldGo := []byte("package a\n\nimport \"x\"\n\nfunc F() int { return 1 }\n")
	cases := []struct {
		name     string
		old, new []byte
		status   byte
		force    bool
		want     filePlan
	}{
		{
			name: "C0 只改注释", status: 'M',
			old:  oldGo,
			new:  []byte("package a\n\nimport \"x\"\n\n// 新注释\nfunc F() int { return 1 }\n"),
			want: filePlan{keepAll: true},
		},
		{
			name: "C1 只改实现体", status: 'M',
			old:  oldGo,
			new:  []byte("package a\n\nimport \"x\"\n\nfunc F() int { return 2 }\n"),
			want: filePlan{class: extract.C1, f: true, s: true},
		},
		{
			name: "C3 导入变了而接口没变", status: 'M',
			old:  oldGo,
			new:  []byte("package a\n\nimport \"y\"\n\nfunc F() int { return 1 }\n"),
			want: filePlan{class: extract.C3, f: true, r: true, s: true},
		},
		{
			name: "C2 导出声明变了", status: 'M',
			old:  oldGo,
			new:  []byte("package a\n\nimport \"x\"\n\nfunc F() int { return 1 }\n\nfunc G() int { return 2 }\n"),
			want: filePlan{class: extract.C2, f: true, a: true, r: true, s: true},
		},
		{
			name: "C4 新增（状态位 A 优先于内容比对）", status: 'A',
			old:  oldGo,
			new:  oldGo, // 内容一模一样也要走 C4：状态位说明它是新文件
			want: filePlan{class: extract.C4, f: true, a: true, r: true, s: true},
		},
		{
			name: "force 跳过分类（--all / build）", status: 'M', force: true,
			old:  oldGo,
			new:  oldGo,
			want: filePlan{class: extract.C4, f: true, a: true, r: true, s: true},
		},
		{
			name: "没有旧内容（dir / 新文件）→ 全量", status: 'M',
			old:  nil,
			new:  oldGo,
			want: filePlan{class: extract.C4, f: true, a: true, r: true, s: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := planFor(tc.old, tc.new, extract.LangGo, tc.force, tc.status)
			if got.class != tc.want.class && !tc.want.keepAll {
				t.Errorf("class = %v，期望 %v", got.class, tc.want.class)
			}
			if got.keepAll != tc.want.keepAll || got.f != tc.want.f || got.a != tc.want.a ||
				got.r != tc.want.r || got.s != tc.want.s {
				t.Errorf("plan = %+v，期望 %+v", got, tc.want)
			}
		})
	}
}

// TestIsBinary_只看头8KB 断言二进制检测的窗口与判据。
//
// 依据：§9.1.2"前 8 KB 含 NUL 字节 → 跳过"。整个文件扫一遍的收益不成比例，
// 而这个窗口决定了"一个中间才有 NUL 的大文件会不会被送进模型"。
func TestIsBinary_只看头8KB(t *testing.T) {
	text := make([]byte, binarySniffBytes+100)
	for i := range text {
		text[i] = 'a'
	}
	if isBinary(text) {
		t.Error("纯文本不该判为二进制")
	}
	text[binarySniffBytes+50] = 0 // 窗口之外
	if isBinary(text) {
		t.Error("NUL 在窗口之外时不该判为二进制（只看头 8 KB）")
	}
	text[binarySniffBytes-1] = 0 // 窗口之内
	if !isBinary(text) {
		t.Error("窗口内有 NUL 就该判为二进制")
	}
}

func sortedAscending(s []string) bool {
	for i := 1; i < len(s); i++ {
		if s[i-1] > s[i] {
			return false
		}
	}
	return true
}
