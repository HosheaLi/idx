package extract

import (
	"reflect"
	"strings"
	"testing"
)

// SFC 的 A/R 只来自 `<script>`：模板里的 `import …`、`function …` 字样是文本，
// 不是代码。这两条测试同时钉住"抽得到"与"不误抽"。
func TestExported_SFC只从脚本块抽取(t *testing.T) {
	vue := []byte(`<template>
  <div>
    <span>{{ import("./fake") }}</span>
    <button @click="doThing">function fakeTemplate() {}</button>
  </div>
</template>

<script setup lang="ts">
import { ref } from "vue";
import type { Todo } from "./types";

export const count = ref(0);

export function addTodo(title: string): Todo {
  return { title };
}
</script>

<style scoped>
.x { color: red; }
</style>
`)
	got := Exported(vue, LangVue)
	want := []string{
		"export const count = ref(0)",
		"export function addTodo(title: string): Todo",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Exported(vue) = %q, want %q", got, want)
	}

	imports := Imports(vue, LangVue)
	wantImports := []string{"./types", "vue"}
	if !reflect.DeepEqual(imports, wantImports) {
		t.Errorf("Imports(vue) = %q, want %q", imports, wantImports)
	}
}

// Svelte 的脚本块形状相同，含 `<script context="module">` 与模板里的表达式。
func TestExported_Svelte(t *testing.T) {
	src := []byte(`<script context="module">
  export const prerender = true;
</script>

<script>
  import { onMount } from "svelte";
  export let title = "";
</script>

<h1>{title}</h1>
`)
	got := Exported(src, LangSvelte)
	want := []string{"export const prerender = true", `export let title = ""`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Exported(svelte) = %q, want %q", got, want)
	}
	if imports := Imports(src, LangSvelte); !reflect.DeepEqual(imports, []string{"svelte"}) {
		t.Errorf("Imports(svelte) = %q, want [svelte]", imports)
	}
}

// 没有脚本块的纯模板组件：A/R 为空，且**不能**把模板当代码抽。
func TestExported_SFC无脚本块(t *testing.T) {
	src := []byte("<template><div>import x from \"y\"</div></template>\n")
	if got := Exported(src, LangVue); len(got) != 0 {
		t.Errorf("无脚本块 Exported = %q, want 空", got)
	}
	if got := Imports(src, LangVue); len(got) != 0 {
		t.Errorf("无脚本块 Imports = %q, want 空", got)
	}
}

// 裁剪必须保留行数：脚本块的声明出现在原文件的哪一行，抽取器看到的就是哪一行。
// 行号不进 A 文本，但多行签名 / 多行 import 的边界判断依赖行结构（maxJoinLines）。
func TestSFC_行数不变(t *testing.T) {
	src := []byte("<template>\n  <div/>\n</template>\n\n<script>\nconst a = 1;\n</script>\n")
	scoped := string(sfcScript(src))
	if got, want := strings.Count(scoped, "\n"), strings.Count(string(src), "\n"); got != want {
		t.Errorf("裁剪后换行数 = %d, want %d（行结构必须保留）", got, want)
	}
	if !strings.Contains(scoped, "const a = 1;") {
		t.Errorf("裁剪后丢了脚本内容：%q", scoped)
	}
	if strings.Contains(scoped, "<div/>") {
		t.Errorf("裁剪后还留着模板：%q", scoped)
	}
}

// Classify 对 SFC 同样可用：模板变化不影响 A/R（C1），脚本导出变化是 C2。
func TestClassify_SFC(t *testing.T) {
	oldSrc := []byte("<template><div/></template>\n<script>\nexport function a() {}\n</script>\n")
	// 只改模板：导出与导入都没变 → C1（F 重写）。同时 Normalize 不相等，
	// 所以 C0 判据不会把这次模板改动静默吞掉（codeOnly 不裁模板）。
	templateOnly := []byte("<template><span/></template>\n<script>\nexport function a() {}\n</script>\n")
	if got := Normalize(oldSrc, LangVue); got == Normalize(templateOnly, LangVue) {
		t.Errorf("只改模板被判成 C0：F 会静默保留旧摘要")
	}
	if got := Classify(oldSrc, templateOnly, LangVue, 'M'); got != C1 {
		t.Errorf("只改模板 = %v, want C1", got)
	}
	// 导出集合变化：C2。
	exportChanged := []byte("<template><div/></template>\n<script>\nexport function b() {}\n</script>\n")
	if got := Classify(oldSrc, exportChanged, LangVue, 'M'); got != C2 {
		t.Errorf("导出变化 = %v, want C2", got)
	}
}
