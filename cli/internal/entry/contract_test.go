package entry

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// 本文件把冻结文档 §3.1 的**签名**钉在编译期。
//
// 为什么值得单独一个文件：`internal/cmd`（Lead）按这些签名装配生成流水线，
// 签名一漂，漂移在远端的编译错误里才现形（而且那时已经很难归因）。
// 这里的赋值表达式不需要断言任何行为——**函数形状**就是契约本身。
var (
	_ func(string) int                                             = Width
	_ func(string) (Draft, error)                                  = Parse
	_ func([]byte, string) string                                  = MainType
	_ func([]byte, string) bool                                    = SourceHas
	_ func([]byte, string, string) (Veto, bool)                    = CheckAnchor
	_ func([]byte, string, string) bool                            = Keep
	_ func(string) (string, string)                                = SplitSLine
	_ func(context.Context, Rewriter, Input) (Item, []Veto, error) = Upgrade
)

// TestFrozenStructFields 钉住冻结签名里的字段名与类型：`cmd` 用结构体字面量
// 构造 Input / 读 Item 的字段，字段名一改就是编译错误（在远端）。
//
// 这里用 reflect 而不是靠"上面那些函数签名"：结构体字段不在函数类型里，
// 而 Table 的 `S []SItem` 恰恰是 cmd 与 indexfile 之间的接缝。
func TestFrozenStructFields(t *testing.T) {
	d := Draft{F: "甲", S: []string{"乙 @a"}}
	if d.F != "甲" || len(d.S) != 1 {
		t.Fatalf("Draft 字段变了：%+v", d)
	}
	i := Input{Source: []byte("x"), Path: "a.go", Draft: d, Retained: []SItem{{Text: "旧", Anchor: "a"}}}
	if string(i.Source) != "x" || i.Path != "a.go" || i.Draft.F != "甲" || i.Retained[0].Anchor != "a" {
		t.Fatalf("Input 字段变了：%+v", i)
	}
	s := SItem{Text: "约束", Anchor: "a", Uncertain: true}
	if s.Text != "约束" || s.Anchor != "a" || !s.Uncertain {
		t.Fatalf("SItem 字段变了：%+v", s)
	}
	it := Item{F: "职责", FTruncated: true, S: []SItem{s}}
	if it.F != "职责" || !it.FTruncated || len(it.S) != 1 {
		t.Fatalf("Item 字段变了：%+v", it)
	}
	v := Veto{Gate: "G1", Text: "原文"}
	if v.Gate != "G1" || v.Text != "原文" {
		t.Fatalf("Veto 字段变了：%+v", v)
	}
}

// TestErrFNoCJKIsSentinel 钉住"F 最终不可用"是**可识别**的错误（D28）：
// cmd 层靠它把"整文件失败、不写标记、exit 3"与"S 类丢弃、照写标记"分流。
//
// 判据是 errors.Is，而不是文案比对——文案是给人看的，按它分流太脆。
func TestErrFNoCJKIsSentinel(t *testing.T) {
	if !errors.Is(errFNoCJK, errFNoCJK) {
		t.Fatal("errFNoCJK 应当是可用 errors.Is 识别的哨兵值")
	}
	_, _, err := Upgrade(t.Context(), nil, Input{Path: "a.go", Draft: Draft{F: "pure english text"}})
	if !errors.Is(err, errFNoCJK) {
		t.Fatalf("Upgrade 的 F 类失败应当可被 errors.Is(err, errFNoCJK) 识别，实际 %v", err)
	}
}

// TestFrozenGateNames 钉住 D23 的闸门列取值表：`status --why` 与 rejected.tsv
// 的归因全靠这几个字面量，且 indexfile.Rejected.Gate 的语义
// （"F" 开头 = 整文件失败、阻塞写标记）依赖 `F3:非中文` 的确切写法。
func TestFrozenGateNames(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		want string
	}{
		{
			"G1", Input{
				Source: []byte(srcGates), Path: "a.go",
				Draft: Draft{F: cjkASCII(10), S: []string{"约束 @nope"}},
			}, "G1",
		},
		{
			"G2", Input{
				// 源里真实出现了 `(of:)`，于是存在性过了、形状不过 → G2。
				Source: []byte("var (of:) = 1\n"), Path: "a.go",
				Draft: Draft{F: cjkASCII(10), S: []string{"约束 @(of:)"}},
			}, "G2",
		},
		{
			"S4:条数", Input{
				Source: []byte(srcGates), Path: "a.go",
				Draft: Draft{F: cjkASCII(10), S: []string{
					"约束一 @alpha", "约束二 @beta", "约束三 @gamma",
				}},
			}, "S4:条数",
		},
		{
			"S3:长度", Input{
				Source: []byte(srcGates), Path: "a.go",
				// 120 + 7 = 宽度 127 > 100（M5 的 P2 之后闸门在 100）
				Draft: Draft{F: cjkASCII(10), S: []string{strings.Repeat("a", 120) + " @alpha"}},
			}, "S3:长度",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, vetos, err := Upgrade(t.Context(), nil, tc.in)
			if err != nil {
				t.Fatalf("Upgrade 报错：%v", err)
			}
			if len(vetos) != 1 || vetos[0].Gate != tc.want {
				t.Fatalf("Veto = %+v，want 一条 Gate=%q（D23 的固定取值表）", vetos, tc.want)
			}
		})
	}

	// F 类闸门名以 "F" 开头（indexfile 靠这个前缀区分"阻塞写标记"）。
	_, vetos, err := Upgrade(t.Context(), nil, Input{Path: "a.go", Draft: Draft{F: "pure english text"}})
	if err == nil {
		t.Fatal("全英文 F 应返回 error（整文件失败）")
	}
	if len(vetos) != 1 || vetos[0].Gate != "F3:非中文" {
		t.Fatalf("Veto = %+v，want Gate=F3:非中文", vetos)
	}
}
