package invariant

import (
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/extract"
	"github.com/HosheaLi/idx/internal/indexfile"
)

// 期望值来源（TESTING §1：独立事实源，不从实现反推）：
//   - ARCHITECTURE §8 的不变量表（I1 的"逐字比对"、I2 的"仅对已生成条目的文件 + 不对
//     索引完备性作断言"、I3 的"状态文件不随克隆传播 → 必须 UNVERIFIABLE"）；
//   - G10 的裁决（§10.5）：六条运行间性质**固定报 UNVERIFIABLE**；
//   - PRD §8 最后一句：绝不把"无法判定"当成"没问题"。
//
// 夹具都是手写的字面量；只有"正向用例"用 extract.Contract 造期望值——
// 那是本包与 extract 之间的契约（I1 断言的就是"A == extract 的重算结果"），
// 不是用被测实现反推。

// goSrc 造一份有导出声明的 Go 源码。
func goSrc() []byte { return []byte("package main\n\n// Foo 做点事。\nfunc Foo() {}\n") }

// ── Verdict / Finding 的形状 ──────────────────────────────────────

// TestVerdict_字面量与零值 钉住打印形态：cmd 的逐行输出是
// `<ID> PASS|FAIL|UNVERIFIABLE <说明>`，所以这三个字符串是外部契约。
//
// 零值是 Pass —— 这是**按冻结签名给的常量顺序**（Pass / Fail / Unverifiable）落地的。
// 本包四个构造函数都显式给出 Verdict，没有任何"忘了设"的路径；这条注释是提醒：
// 加新构造路径时必须显式赋值，不能让零值冒充 PASS。
func TestVerdict_字面量与零值(t *testing.T) {
	want := map[Verdict]string{
		Pass:         "PASS",
		Fail:         "FAIL",
		Unverifiable: "UNVERIFIABLE",
	}
	for v, s := range want {
		if got := v.String(); got != s {
			t.Errorf("Verdict(%d).String() = %q，期望 %q", int(v), got, s)
		}
	}
	if Pass != 0 {
		t.Errorf("冻结签名的常量顺序是 Pass / Fail / Unverifiable，Pass 应是零值，得到 %d", Pass)
	}
	if Pass == Fail || Fail == Unverifiable || Pass == Unverifiable {
		t.Error("三个结论必须互不相同")
	}
	// 未知取值不许打印成 PASS（那正是"把无法判定伪装成通过"）。
	if got := Verdict(99).String(); got == "PASS" {
		t.Errorf("未知 Verdict 绝不能打印成 PASS，得到 %q", got)
	}
}

// ── I1：A 是文件内容的纯函数 ─────────────────────────────────────

func TestCheckA_正例逐字相同即PASS(t *testing.T) {
	src := goSrc()
	contract := extract.Contract(src, extract.LangGo)
	if contract == "" {
		t.Fatal("夹具坏了：这段 Go 源码必须有导出声明，否则这条用例什么也没测")
	}
	f := CheckA(contract, src, extract.LangGo)
	if f.ID != "I1" || f.Verdict != Pass {
		t.Fatalf("A 与重算结果相同时应 PASS，得到 %+v", f)
	}
	if f.Detail == "" {
		t.Error("Detail 必须具体，不许空")
	}
}

func TestCheckA_反例逐字不同即FAIL(t *testing.T) {
	src := goSrc()
	broken := "func Bar()" // 手写的、与重算结果不同
	f := CheckA(broken, src, extract.LangGo)
	if f.Verdict != Fail {
		t.Fatalf("A 与重算结果不同应 FAIL，得到 %+v", f)
	}
	// Detail 要具体：至少能看出"哪边是什么"。
	if !strings.Contains(f.Detail, broken) {
		t.Errorf("Detail 应给出条目里的 A 原文，得到 %q", f.Detail)
	}
}

// 条目没有 A 段（骨架条目 / D21 降级路径）而内容有导出声明 → **没有可比的旧值**，
// 报 Unverifiable，不许报 PASS。报 PASS 就是给一份从来没生成过 A 的索引盖章。
func TestCheckA_条目无A而内容有声明即UNVERIFIABLE(t *testing.T) {
	f := CheckA("", goSrc(), extract.LangGo)
	if f.Verdict != Unverifiable {
		t.Fatalf("条目无 A、内容有导出声明时应 UNVERIFIABLE，得到 %+v", f)
	}
	if f.Verdict == Pass {
		t.Fatal("绝不能报 PASS")
	}
}

// 两边都为空 → 逐字比对成立（那个文件确实没有导出声明），PASS。
func TestCheckA_两边都为空即PASS(t *testing.T) {
	cases := []struct {
		name string
		src  []byte
		lang extract.Lang
	}{
		{"空内容", nil, extract.LangGo},
		{"只有包声明没有导出", []byte("package main\n\nfunc foo() {}\n"), extract.LangGo},
		{"未知语言（无声明）", []byte("# 标题\n"), extract.LangOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := extract.Contract(c.src, c.lang); got != "" {
				t.Fatalf("夹具坏了：这份内容不该抽出契约，得到 %q", got)
			}
			f := CheckA("", c.src, c.lang)
			if f.Verdict != Pass {
				t.Errorf("两边都为空应 PASS（逐字比对成立），得到 %+v", f)
			}
		})
	}
}

// 内容读不出来（nil）而条目声称有 A → 逐字比对必然不同 → FAIL。
// 注意"读不出来"是 cmd 层的事（src.Read 报错 → 它自己产出 UNVERIFIABLE）；
// 这里测的是"内容是空的但条目写着契约"这种不一致。
func TestCheckA_内容为空但条目有A即FAIL(t *testing.T) {
	f := CheckA("func Foo()", nil, extract.LangGo)
	if f.Verdict != Fail {
		t.Fatalf("内容为空、条目却有 A 时应 FAIL，得到 %+v", f)
	}
}

// Detail 里回显的 A 必须截断：它要进**一行**输出，不能把整段契约打出来。
func TestCheckA_超长值在Detail里截断(t *testing.T) {
	long := "func " + strings.Repeat("VeryLongIdentifier", 20) + "()"
	f := CheckA(long, goSrc(), extract.LangGo)
	if f.Verdict != Fail {
		t.Fatalf("不同的契约应 FAIL，得到 %+v", f)
	}
	if got := len([]rune(f.Detail)); got > 300 {
		t.Errorf("Detail 应截断到一行，得到 %d 个 rune", got)
	}
	if !strings.Contains(f.Detail, "…") {
		t.Errorf("截断必须有省略号，让人知道原文更长：%q", f.Detail)
	}
}

// checkA 是纯函数：同一输入连算多次结论与说明都相同。
func TestCheckA_确定性(t *testing.T) {
	src := goSrc()
	a := CheckA("func Bar()", src, extract.LangGo)
	b := CheckA("func Bar()", src, extract.LangGo)
	if a != b {
		t.Errorf("同一输入两次结论必须相同: %+v vs %+v", a, b)
	}
}

// ── I2：R 内部双射 ───────────────────────────────────────────────

func body(r string) indexfile.Body { return indexfile.Body{R: r} }

// 正例：A→B 且 B 的反向表含 A，两个方向都成立 → 无违反。
func TestCheckI2_双射成立无违反(t *testing.T) {
	entries := map[string]indexfile.Body{
		"src/a.go": body("src/b.go"),
		"src/b.go": body("[[src/a.go]]"),
	}
	if got := CheckI2(entries); len(got) != 0 {
		t.Fatalf("双射成立时不该有违反，得到 %+v", got)
	}
}

// 反例一：正向引用在，对方的反向引用缺失。
func TestCheckI2_正向有而反向缺即FAIL(t *testing.T) {
	entries := map[string]indexfile.Body{
		"src/a.go": body("src/b.go"),
		"src/b.go": body("[[src/z.go]]"),
	}
	got := CheckI2(entries)
	if len(got) != 1 {
		t.Fatalf("应恰好报 1 条违反，得到 %+v", got)
	}
	f := got[0]
	if f.ID != "I2" || f.Verdict != Fail {
		t.Errorf("I2 违反必须是 FAIL，得到 %+v", f)
	}
	for _, want := range []string{"src/a.go", "src/b.go", "[[src/a.go]]"} {
		if !strings.Contains(f.Detail, want) {
			t.Errorf("Detail 应具体到路径与缺的那条反向引用，缺少 %q：%q", want, f.Detail)
		}
	}
}

// 反例二：反向引用在，对方没有对应的正向引用（双射的另一半）。
func TestCheckI2_反向有而正向缺即FAIL(t *testing.T) {
	entries := map[string]indexfile.Body{
		"src/a.go": body("[[src/b.go]]"),
		"src/b.go": body("src/c.go"),
		"src/c.go": body("[[src/b.go]]"),
	}
	got := CheckI2(entries)
	// a 说 b 引用了它，但 b 的正向里没有 a（b 只引用 c）。
	var found bool
	for _, f := range got {
		if strings.Contains(f.Detail, "src/a.go") && strings.Contains(f.Detail, "src/b.go") {
			found = true
		}
	}
	if !found {
		t.Fatalf("应报出 a 的反向引用缺对应的正向引用，得到 %+v", got)
	}
}

// **不完备不是 I2 违反**（§8 原文）：对端不在条目集合里（MISSING / ORPHAN）时
// 无从比对，跳过——那是 §9.2 由 status 报的正常状态。
func TestCheckI2_对端不在索引里不报(t *testing.T) {
	entries := map[string]indexfile.Body{
		"src/a.go": body("src/new.go, [[src/gone.go]]"),
	}
	if got := CheckI2(entries); len(got) != 0 {
		t.Fatalf("对端不在索引里不该报 I2 违反（那是不完备，不是双射），得到 %+v", got)
	}
}

// 自引用：两边都有才成立。
func TestCheckI2_自引用(t *testing.T) {
	t.Run("两边都有", func(t *testing.T) {
		entries := map[string]indexfile.Body{"src/a.go": body("src/a.go, [[src/a.go]]")}
		if got := CheckI2(entries); len(got) != 0 {
			t.Errorf("自引用两边都写了，不该报违反，得到 %+v", got)
		}
	})
	t.Run("只写正向", func(t *testing.T) {
		entries := map[string]indexfile.Body{"src/a.go": body("src/a.go")}
		if got := CheckI2(entries); len(got) != 1 {
			t.Errorf("自引用只写一边必须报 1 条违反，得到 %+v", got)
		}
	})
	t.Run("只写反向", func(t *testing.T) {
		entries := map[string]indexfile.Body{"src/a.go": body("[[src/a.go]]")}
		if got := CheckI2(entries); len(got) != 1 {
			t.Errorf("自引用只写反向必须报 1 条违反，得到 %+v", got)
		}
	})
}

// `[[...]]` 与正向同指同一个文件：两边都写 → 成立；只写一边 → 违反。
func TestCheckI2_方括号与正向同指(t *testing.T) {
	ok := map[string]indexfile.Body{
		"src/a.go": body("src/b.go, [[src/b.go]]"),
		"src/b.go": body("src/a.go, [[src/a.go]]"),
	}
	if got := CheckI2(ok); len(got) != 0 {
		t.Errorf("互为正向 + 互为反向应当成立，得到 %+v", got)
	}
	bad := map[string]indexfile.Body{
		"src/a.go": body("src/b.go"),
		"src/b.go": body("src/a.go"), // 缺 [[src/a.go]]
	}
	if got := CheckI2(bad); len(got) != 2 {
		// 两个方向各缺一条反向引用，是两条独立的违反。
		t.Errorf("两条缺失应各报一条，得到 %d 条：%+v", len(got), got)
	}
}

// 空条目集合 → 没有可违反的东西；返回**非 nil** 空切片（与 drift 的口径一致：
// 调用方用 len() 判断，nil 与空切片对读取方是两种东西）。
func TestCheckI2_空集合(t *testing.T) {
	got := CheckI2(nil)
	if got == nil {
		t.Fatal("空条目集合应返回非 nil 空切片")
	}
	if len(got) != 0 {
		t.Fatalf("空集合不该有违反，得到 %+v", got)
	}
	// R 为空的条目（骨架条目）也不该产生违反。
	got = CheckI2(map[string]indexfile.Body{"src/a.go": {}})
	if len(got) != 0 {
		t.Fatalf("R 为空的条目不该产生违反，得到 %+v", got)
	}
}

// 解析要宽容（INDEX.md 是人也能编辑的文件）：空段、多余空格、无方括号的正向。
func TestCheckI2_解析宽容(t *testing.T) {
	entries := map[string]indexfile.Body{
		"src/a.go": body(" , src/b.go ,  , [[src/c.go]] ,"),
		"src/b.go": body("[[src/a.go]]"),
		"src/c.go": body("src/a.go"),
	}
	if got := CheckI2(entries); len(got) != 0 {
		t.Fatalf("宽容解析后应当无违反，得到 %+v", got)
	}
}

// map 遍历顺序是随机的 → 违反清单的顺序必须稳定（cmd 的逐行输出要可断言）。
func TestCheckI2_确定性(t *testing.T) {
	entries := map[string]indexfile.Body{
		"src/a.go": body("src/b.go, src/c.go"),
		"src/b.go": body(""),
		"src/c.go": body(""),
	}
	first := CheckI2(entries)
	for i := 0; i < 20; i++ {
		got := CheckI2(entries)
		if len(got) != len(first) {
			t.Fatalf("第 %d 次条数不同: %d vs %d", i, len(got), len(first))
		}
		for j := range got {
			if got[j] != first[j] {
				t.Fatalf("第 %d 次第 %d 条不同: %+v vs %+v", i, j, got[j], first[j])
			}
		}
	}
}

// ── I3：无静默丢失 ───────────────────────────────────────────────

// 状态文件不在本副本上 → **必须 UNVERIFIABLE**。这是 G10 的核心：
// retired.tsv / rejected.tsv 不随克隆传播（§2），新克隆上"某条 S 有没有被静默丢弃"
// 无从判定；报 PASS 等于给一个可能已经丢过约束的索引盖章（PRD §8 最后一句）。
func TestCheckI3_状态文件不在必须UNVERIFIABLE(t *testing.T) {
	f := CheckI3(nil, nil, false)
	if f.ID != "I3" {
		t.Errorf("ID 应为 I3，得到 %q", f.ID)
	}
	if f.Verdict != Unverifiable {
		t.Fatalf("状态文件不在时必须 UNVERIFIABLE，得到 %+v", f)
	}
	if f.Verdict == Pass {
		t.Fatal("绝不能把无法判定报成通过")
	}
	if !strings.Contains(f.Detail, "不随克隆传播") {
		t.Errorf("Detail 应说明判不了的原因（§2：不随克隆传播），得到 %q", f.Detail)
	}
}

// 状态文件在 → 具备判定依据；Detail 要带上记录条数（具体，不写"检查通过"）。
func TestCheckI3_状态文件在即PASS(t *testing.T) {
	f := CheckI3(nil, nil, true)
	if f.Verdict != Pass {
		t.Fatalf("状态文件在时应 PASS，得到 %+v", f)
	}
	if !strings.Contains(f.Detail, "0") {
		t.Errorf("Detail 应给出记录条数，得到 %q", f.Detail)
	}
}

func TestCheckI3_有记录时Detail带条数(t *testing.T) {
	retired := []indexfile.Retired{{Path: "src/a.go", Reason: "锚点消失", Text: "旧约束 @x"}}
	rejected := []indexfile.Rejected{{Path: "src/b.go", Gate: "G1", Text: "约束 @y"}}
	f := CheckI3(retired, rejected, true)
	if f.Verdict != Pass {
		t.Fatalf("应 PASS，得到 %+v", f)
	}
	if !strings.Contains(f.Detail, "1") {
		t.Errorf("Detail 应带退役/丢弃条数，得到 %q", f.Detail)
	}
}

func TestCheckI3_确定性(t *testing.T) {
	a := CheckI3(nil, nil, false)
	b := CheckI3(nil, nil, false)
	if a != b {
		t.Errorf("同一输入两次结论必须相同: %+v vs %+v", a, b)
	}
}

// ── 六条运行间性质 ───────────────────────────────────────────────

// RuntimeOnly 是本包存在的理由（G10）：六条运行间性质**固定报 UNVERIFIABLE**，
// 一条都不许报 PASS。它们的证据不在这一份 INDEX.md 里。
func TestRuntimeOnly_六条全部UNVERIFIABLE(t *testing.T) {
	got := RuntimeOnly()
	wantIDs := []string{"I4", "I5", "I5′", "I7′", "I8", "I9"}
	if len(got) != len(wantIDs) {
		t.Fatalf("应恰好 %d 条，得到 %d 条：%+v", len(wantIDs), len(got), got)
	}
	for i, id := range wantIDs {
		if got[i].ID != id {
			t.Errorf("第 %d 条 ID = %q，期望 %q（顺序固定，cmd 逐行断言）", i, got[i].ID, id)
		}
		if got[i].Verdict != Unverifiable {
			t.Errorf("%s 必须 UNVERIFIABLE，得到 %v", id, got[i].Verdict)
		}
		if got[i].Verdict == Pass {
			t.Errorf("%s 绝不能报 PASS（G10：把无法判定伪装成通过）", id)
		}
		if got[i].Detail == "" {
			t.Errorf("%s 的 Detail 不许为空——要说明为什么判不了", id)
		}
	}
	// I1/I2/I3 是机械断言的三条，不该混进来；I6（体积上界）不在 G10 的名单里。
	for _, f := range got {
		switch f.ID {
		case "I1", "I2", "I3", "I6":
			t.Errorf("%s 不属于运行间性质这一组", f.ID)
		}
	}
}

// 六条的说明必须互不相同（同一条话说明不了六件不同的事）。
func TestRuntimeOnly_说明互不相同(t *testing.T) {
	seen := map[string]string{}
	for _, f := range RuntimeOnly() {
		if prev, ok := seen[f.Detail]; ok {
			t.Errorf("%s 与 %s 的 Detail 相同", prev, f.ID)
		}
		seen[f.Detail] = f.ID
	}
}

// 固定返回：连算两次逐字段相同（cmd 的输出要能逐行断言）。
func TestRuntimeOnly_确定性(t *testing.T) {
	a, b := RuntimeOnly(), RuntimeOnly()
	if len(a) != len(b) {
		t.Fatalf("两次长度不同: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("第 %d 条不同: %+v vs %+v", i, a[i], b[i])
		}
	}
}
