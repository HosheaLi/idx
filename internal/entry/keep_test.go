package entry

import (
	"testing"
)

// 本文件钉住冻结签名里 `Keep` 的语义（D26 的保留判据）：
// 锚点非空、且同时满足 G1 与 G2。
//
// 它导出是因为 `internal/cmd` 要用它把旧条目里的 S 分成"保留"与"退役"两堆——
// 若让 cmd 自己实现，G1/G2 就有了第二份实现，两份闸门必然漂移。

// srcKeep 里 three 整词出现 **3 次**（放行，边界是 >3）、four 出现 **4 次**（拒）、
// TypeName 是主类型名（拒）、gone 不存在（拒）。次数是**手数**的：
// three 只出现在三行注释里（声明行不能再出现一次，否则就是 4 次、《=3 的边界用例失效）；
// four 出现在四行注释里。
const srcKeep = `package p

// three 说明
// three 再次
// three 收尾

// four 一
// four 二
// four 三
// four 四

type TypeName struct{}

var a, b = 1, 2
`

// TestKeep_Matrix 是 Keep 的判据矩阵，逐条对应 Keep 的文档注释。
func TestKeep_Matrix(t *testing.T) {
	src := []byte(srcKeep)
	cases := []struct {
		name   string
		path   string
		anchor string
		want   bool
		why    string
	}{
		{"存在且特异（恰好 3 次）", "keep.go", "three", true, "G1 过、整词 3 次 ≤3（边界）、非主类型名"},
		{"空锚点", "keep.go", "", false, "锚点非空是 Keep 的前置条件"},
		{"不存在", "keep.go", "gone", false, "G1：源文件里没有这个标识符"},
		{"出现 4 次", "keep.go", "four", false, "G2②：整词 4 次 > 3"},
		{"等于主类型名", "TypeName.go", "TypeName", false, "G2③：与文件基名同名的类型声明"},
		{"主类型名但路径不同", "other.go", "TypeName", true,
			"G2③ 的'主类型名'是**本文件**的概念（D24）——other.go 的基名不是 TypeName，不该排除它"},
		{"带语法后缀", "keep.go", "redacted-anchor(of:)", false, "G2①：不是单一标识符"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Keep(src, tc.path, tc.anchor); got != tc.want {
				t.Fatalf("Keep(%q, %q) = %v，want %v（%s）", tc.path, tc.anchor, got, tc.want, tc.why)
			}
		})
	}
}

// TestKeep_SharesCheckAnchorWithUpgrade 钉住"Upgrade 内部对锚点的判定与 Keep
// **共用同一段代码**"——这是 Lead 加这个冻结符号的理由：两份闸门必然漂移。
//
// 判据是**行为等价**，且只对有锚点的 S 断言：无锚点的 S 走的是
// "保留为 S?（Uncertain）"那条分支（2026-10-13 的更正），它**不经过闸门**，
// 与 Keep 不是同一个问题——把它算进来会把"两条分支各司其职"误报成漂移。
func TestKeep_SharesCheckAnchorWithUpgrade(t *testing.T) {
	src := []byte(srcKeep)
	anchors := []string{"three", "four", "TypeName", "gone", "redacted-anchor(of:)", "Type"}
	for _, path := range []string{"keep.go", "TypeName.go"} {
		for _, anchor := range anchors {
			line := "约束文本 @" + anchor
			in := Input{Source: src, Path: path, Draft: Draft{F: "英文职责描述", S: []string{line}}}
			it, _, _ := Upgrade(t.Context(), nil, in)
			kept := len(it.S) == 1
			if want := Keep(src, path, anchor); kept != want {
				t.Fatalf("path=%q anchor=%q：Upgrade 保留=%v 而 Keep=%v（两份实现漂移了）",
					path, anchor, kept, want)
			}
		}
	}
}

// TestKeep_AnchorEmptyIsNotAKeepQuestion 钉住"空锚点不是 Keep 的问题"：
// Keep 对空锚点恒 false，而 Upgrade 会把无锚点的 S 保留为 S?——
// 两者不矛盾：Keep 的调用方（cmd）只拿它判**带锚点**的旧 S 该不该留。
func TestKeep_AnchorEmptyIsNotAKeepQuestion(t *testing.T) {
	if Keep([]byte(srcKeep), "keep.go", "") {
		t.Fatal("Keep 对空锚点必须恒为 false")
	}
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcKeep), Path: "keep.go",
		Draft: Draft{F: cjkASCII(10), S: []string{"没有锚点的约束"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 || !it.S[0].Uncertain || len(vetos) != 0 {
		t.Fatalf("无锚点 S 应保留为 S? 且零 Veto，实际 S=%+v vetos=%+v", it.S, vetos)
	}
}

// TestKeep_DoesNotMutateSource 钉住 Keep 是只读判据：cmd 会对同一份 src
// 反复调用它（逐条 S 判定），任何就地修改都会污染后续判定。
func TestKeep_DoesNotMutateSource(t *testing.T) {
	src := []byte(srcKeep)
	before := string(src)
	_ = Keep(src, "keep.go", "three")
	_ = Keep(src, "keep.go", "gone")
	if string(src) != before {
		t.Fatal("Keep 修改了传入的 src")
	}
}
