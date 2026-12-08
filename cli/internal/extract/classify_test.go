package extract

import (
	"strings"
	"testing"
)

// Classify 的期望值来自两处规格文本（TESTING §1：不得从实现反推）：
//
//   - ARCHITECTURE §7.1 的五分类表：C0 去注释后相同 / C1 导出声明集合未变 /
//     C2 其余 / C3 导入集合变而其余接口未变 / C4 git 状态位 A/D/R；
//   - docs/plan/M2-接口冻结.md 的 **D25**：顺序是 C4 > C0(调用方判) > C1(含 C3) > C2，
//     且 **C3 是 C1 的子情形**（"导入变、其余接口未变"完全包含在 "导出集合未变" 里）。
//
// 字面量都是手写的 Go/TS/Python 片段，不来自任何实现。

const goOld = `package a

import "fmt"

func Add(a, b int) int {
	return a + b
}

func main() {
	fmt.Println(Add(1, 2))
}
`

// 只改实现体：导出集合与导入集合都没动。
const goBodyOnly = `package a

import "fmt"

func Add(a, b int) int {
	sum := a + b
	fmt.Println("sum =", sum)
	return sum
}

func main() {
	fmt.Println(Add(3, 4))
}
`

// 只改导入：多引一个包（同时改了函数体，这不影响结论——C3 的判据是"导入变、导出没变"）。
const goImportChanged = `package a

import (
	"fmt"
	"strings"
)

func Add(a, b int) int {
	sum := a + b
	fmt.Println(strings.Repeat("=", sum))
	return sum
}

func main() {
	fmt.Println(Add(3, 4))
}
`

// 签名变了：导出集合随之改变。
const goSignatureChanged = `package a

import "fmt"

func Add(a, b int64) int64 {
	return a + b
}

func main() {
	fmt.Println(Add(1, 2))
}
`

// 新增导出符号。
const goAddedExport = `package a

import "fmt"

func Add(a, b int) int {
	return a + b
}

func Sub(a, b int) int {
	return a - b
}

func main() {
	fmt.Println(Add(1, 2))
}
`

func TestClassify_D25顺序(t *testing.T) {
	cases := []struct {
		name    string
		oldSrc  string
		newSrc  string
		lang    Lang
		status  byte
		want    Class
		comment string
	}{
		{
			name: "状态位 A（新增）→ C4", oldSrc: "", newSrc: goBodyOnly, lang: LangGo, status: 'A', want: C4,
			comment: "§7.1 C4：git 状态位 A/D/R",
		},
		{
			name: "状态位 D（删除）→ C4", oldSrc: goOld, newSrc: "", lang: LangGo, status: 'D', want: C4,
			comment: "§7.1 C4：git 状态位 A/D/R",
		},
		{
			name: "状态位 R（改名）→ C4", oldSrc: goOld, newSrc: goOld, lang: LangGo, status: 'R', want: C4,
			comment: "§7.1 C4：git 状态位 A/D/R（内容一字未动也是改名）",
		},
		{
			name: "旧内容为空 → C4", oldSrc: "", newSrc: goOld, lang: LangGo, status: 'M', want: C4,
			comment: "§3.2：oldSrc 为空表示新增",
		},
		{
			name: "只改实现体 → C1", oldSrc: goOld, newSrc: goBodyOnly, lang: LangGo, status: 'M', want: C1,
			comment: "§7.1 C1：导出声明集合未变",
		},
		{
			name: "只改导入（导出未变）→ C3", oldSrc: goOld, newSrc: goImportChanged, lang: LangGo, status: 'M', want: C3,
			comment: "§7.1 C3 + D25：C3 = C1 且导入集合变了",
		},
		{
			name: "签名变 → C2", oldSrc: goOld, newSrc: goSignatureChanged, lang: LangGo, status: 'M', want: C2,
			comment: "§7.1 C2：导出声明集合变了",
		},
		{
			name: "新增导出符号 → C2", oldSrc: goOld, newSrc: goAddedExport, lang: LangGo, status: 'M', want: C2,
			comment: "§7.1 C2",
		},
		{
			name: "删除导出符号 → C2", oldSrc: goAddedExport, newSrc: goOld, lang: LangGo, status: 'M', want: C2,
			comment: "§7.1 C2",
		},
		{
			name: "导出与导入同时变 → C2（C2 优先于 C3）", oldSrc: goOld, newSrc: goSignatureChanged + "\nimport \"os\"\n", lang: LangGo, status: 'M', want: C2,
			comment: "D25 的顺序：C1(含 C3) 之后才是 C2，而 C3 以 C1 为条件",
		},
		{
			// 调用方的 C0 判定在 Classify 之前（D25）。Classify 只看集合，
			// 注释变化不动任何集合 → C1。这条测试是"顺序"的另一半：
			// 如果谁把 C0 判据塞进 Classify，它会返回 C1 之外的答案。
			name: "只改注释（调用方判 C0 之后才会走到这里）→ C1", oldSrc: goOld,
			newSrc:  "package a\n\n// 新注释\nimport \"fmt\"\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n\nfunc main() {\n\tfmt.Println(Add(1, 2))\n}\n",
			lang:    LangGo,
			status:  'M',
			want:    C1,
			comment: "D25：C0 不在 Classify 里返回",
		},
		{
			// Imports 是**模块集合**：同一个模块里多引一个具名符号不改变集合
			// （依赖的文件没变），所以这里必须换一个模块说明符才是 C3。
			name: "TS 只改导入 → C3",
			oldSrc: `import { A } from "./a";
export function use(): A { return new A(); }
`,
			newSrc: `import { A } from "./a";
import { Logger } from "./logger";
export function use(): A { return new A(); }
`,
			lang: LangTS, status: 'M', want: C3,
			comment: "§7.1 C3",
		},
		{
			name: "Python 只改导入 → C3",
			oldSrc: `import os

def read(p):
    return open(p)
`,
			newSrc: `import os
import sys

def read(p):
    return open(p)
`,
			lang: LangPython, status: 'M', want: C3,
			comment: "§7.1 C3",
		},
		{
			name: "Python 签名变 → C2",
			oldSrc: `def read(p):
    return open(p)
`,
			newSrc: `def read(p, mode="r"):
    return open(p, mode)
`,
			lang: LangPython, status: 'M', want: C2,
			comment: "§7.1 C2",
		},
		{
			// §3.2 点名期望的行为：无声明文件类型的导出集合两边都空 → 落 C1，
			// 于是正文改了照样重写 F，而 A/R 本就该是空的。
			name: "无声明文件类型（.md）内容改了 → C1", oldSrc: "# 标题\n\n正文一\n", newSrc: "# 标题\n\n正文二\n",
			lang: LangOther, status: 'M', want: C1,
			comment: "§3.2：LangOther 下导出集合恒为空",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Logf("依据：%s", c.comment)
			if got := Classify([]byte(c.oldSrc), []byte(c.newSrc), c.lang, c.status); got != c.want {
				t.Errorf("Classify = %s, want %s", got, c.want)
			}
		})
	}
}

// 保守降级（§7.1 末）：判不准就返回 C4，不猜。三条触发条件逐条有反例。
func TestClassify_判不准一律C4(t *testing.T) {
	t.Run("触发条件1：非 UTF-8 字节", func(t *testing.T) {
		// 非法 UTF-8 的声明边界不可信 → C4，而不是猜 C1/C2。
		oldSrc := []byte("package a\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n")
		newSrc := []byte{0xff, 0xfe, '\n', 'f', 'u', 'n', 'c', ' ', 0x80, '\n'}
		if got := Classify(oldSrc, newSrc, LangGo, 'M'); got != C4 {
			t.Errorf("Classify = %s, want C4", got)
		}
	})

	t.Run("触发条件2：声明续行超过上限", func(t *testing.T) {
		// 一个括号永远不闭合的签名：接满 maxJoinLines 行仍不配平 → 判不准 → C4。
		var b strings.Builder
		b.WriteString("package a\n\nfunc Wide(\n")
		for i := 0; i < maxJoinLines+5; i++ {
			b.WriteString("\ta int,\n")
		}
		newSrc := b.String() + ")\n"
		oldSrc := "package a\n\nfunc Narrow(\n\ta int,\n)\n"
		if got := Classify([]byte(oldSrc), []byte(newSrc), LangGo, 'M'); got != C4 {
			t.Errorf("Classify = %s, want C4", got)
		}
	})

	t.Run("触发条件3：JS 多行 module.exports 对象字面量", func(t *testing.T) {
		oldSrc := "module.exports = {\n  a: 1,\n};\n"
		newSrc := "module.exports = {\n  a: 2,\n};\n"
		if got := Classify([]byte(oldSrc), []byte(newSrc), LangJS, 'M'); got != C4 {
			t.Errorf("Classify = %s, want C4", got)
		}
	})

	t.Run("单行 module.exports 不降级", func(t *testing.T) {
		oldSrc := "module.exports = { a: 1 };\n"
		newSrc := "module.exports = { a: 2 };\n"
		if got := Classify([]byte(oldSrc), []byte(newSrc), LangJS, 'M'); got != C2 {
			t.Errorf("Classify = %s, want C2", got)
		}
	})
}

// 纯函数且稳定：同一输入连算多次结论相同。
func TestClassify_稳定(t *testing.T) {
	for i := 0; i < 5; i++ {
		if got := Classify([]byte(goOld), []byte(goImportChanged), LangGo, 'M'); got != C3 {
			t.Fatalf("第 %d 次 = %s, want C3", i, got)
		}
	}
}

// Class 的字符串形态是报告与调试输出里出现的东西，钉死。
func TestClass_String(t *testing.T) {
	cases := []struct {
		c    Class
		want string
	}{
		{C1, "C1"}, {C2, "C2"}, {C3, "C3"}, {C4, "C4"},
	}
	for _, c := range cases {
		if got := c.c.String(); got != c.want {
			t.Errorf("Class(%d).String() = %q, want %q", int(c.c), got, c.want)
		}
	}
	// C0 不是 Class 的成员（它由调用方用 Normalize 判定，§3.2）：越界值不能
	// 被印成一个看起来合法的分类。
	if got := Class(-1).String(); got == "C0" || got == "C1" {
		t.Errorf("越界 Class 印成了 %q——分类号被静默伪造", got)
	}
}
