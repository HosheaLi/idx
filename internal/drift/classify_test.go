package drift

import (
	"reflect"
	"testing"
)

// 期望值全部来自**规格文本**，不从实现反推（TESTING §1 的两条判据）：
//   - ARCHITECTURE §9.2 的六种状态表、§9.1.4「漂移在集合内求值」、§3.3「摘要缺失/非法
//     同样判为已变并计数 DIGEST_MISSING」、§3.5「未跟踪文件算 MISSING，不算漂移」；
//   - docs/plan/archive/M1-phase1-接口冻结.md §3.2 的 7 条判定规则与 D2（exit 1 当且仅当 STALE 非空）。
//
// 这些字面量（摘要、路径）都是手写的，不是算出来的。

const (
	baseA = "111111111111" // 条目头里记录的基线摘要
	baseB = "333333333333"
	curA  = "222222222222" // 当前内容摘要（与 baseA 不同）
)

// wantReport 把期望写成"非 nil 空切片"：
// Classify 的输出要能被 E2E 逐行断言，nil 与空切片对读取方是两种东西
// （json.Marshal 会分别给出 null 与 []）。这条口径写在 TestClassify_空输入输出必须非nil 里。
func wantReport(stale, missing, orphan, digestMissing []string, unverifiable bool) Report {
	return Report{
		Stale:         orEmpty(stale),
		Missing:       orEmpty(missing),
		Orphan:        orEmpty(orphan),
		DigestMissing: orEmpty(digestMissing),
		Unverifiable:  unverifiable,
	}
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// TestClassify_七条判定规则 把冻结文档 §3.2 的 7 条规则逐条钉死。
func TestClassify_七条判定规则(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		want Report
	}{
		{
			name: "干净：当前摘要与基线一致",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{"src/a.go": baseA},
				Verifiable: true,
			},
			want: wantReport(nil, nil, nil, nil, false),
		},
		{
			// §3.3 点名的静默漏报：原型把解析不出的摘要当成"没有可比的东西"显式跳过，
			// 于是文件内容真改了仍报 stale=0。基线为空必须判为已变。
			name: "规则1a 基线缺失/非法（空串）→ Stale，且计入 DigestMissing",
			in: Input{
				Indexed:    map[string]string{"src/a.go": ""},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{"src/a.go": curA},
				Verifiable: true,
			},
			want: wantReport([]string{"src/a.go"}, nil, nil, []string{"src/a.go"}, false),
		},
		{
			name: "规则1b 当前摘要存在且 ≠ 基线 → Stale",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{"src/a.go": curA},
				Verifiable: true,
			},
			want: wantReport([]string{"src/a.go"}, nil, nil, nil, false),
		},
		{
			name: "规则1c 当前摘要未知、但 backend 报它在 Changed 里 → Stale",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{},
				Changed:    []string{"src/a.go"},
				Verifiable: true,
			},
			want: wantReport([]string{"src/a.go"}, nil, nil, nil, false),
		},
		{
			// 摘要拿不到不等于"已变"——那会把"读不出来"谎报成"内容变了"。
			// 规格只承认 backend 明确报出的 Changed。
			name: "规则1c 当前摘要未知且不在 Changed 里 → 不判已变",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{},
				Verifiable: true,
			},
			want: wantReport(nil, nil, nil, nil, false),
		},
		{
			// TESTING §5 切片 5 场景 3：这条区分"内容比对"与"提交列表比对"。
			name: "规则6 改了又改回（净变化为零）→ 不在 Stale",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{"src/a.go": baseA},
				Changed:    []string{"src/a.go"},
				Verifiable: true,
			},
			want: wantReport(nil, nil, nil, nil, false),
		},
		{
			name: "规则2a Missing = Covered − Indexed",
			in: Input{
				Indexed:    map[string]string{},
				Covered:    []string{"src/b.go", "src/a.go"},
				Digests:    map[string]string{},
				Verifiable: true,
			},
			want: wantReport(nil, []string{"src/a.go", "src/b.go"}, nil, nil, false),
		},
		{
			// TESTING §5 切片 5 场景 5 + §3.5：未跟踪文件 sync 永远覆盖不到，
			// 算作漂移就是永久 STALE，且没有任何操作能消除。
			name: "规则2b 未跟踪新文件（NewCandidates）→ Missing，不进 Stale",
			in: Input{
				Indexed:       map[string]string{"src/a.go": baseA},
				Covered:       []string{"src/a.go"},
				Digests:       map[string]string{"src/a.go": baseA},
				Changed:       []string{"src/new.go"},
				NewCandidates: []string{"src/new.go"},
				Verifiable:    true,
			},
			want: wantReport(nil, []string{"src/new.go"}, nil, nil, false),
		},
		{
			// NewCandidates 的定义是"结构层允许但不在覆盖集合内"；它已经在索引里时
			// 就不是缺条目，Missing 的差集必须把它减掉。
			name: "规则2b NewCandidates 已在索引里 → 不进 Missing",
			in: Input{
				Indexed:       map[string]string{"src/new.go": baseA},
				Covered:       []string{"src/new.go"},
				Digests:       map[string]string{"src/new.go": baseA},
				Changed:       []string{"src/new.go"},
				NewCandidates: []string{"src/new.go"},
				Verifiable:    true,
			},
			want: wantReport(nil, nil, nil, nil, false),
		},
		{
			name: "规则3 Orphan = Indexed − Covered",
			in: Input{
				Indexed:    map[string]string{"src/old.go": baseA},
				Covered:    []string{},
				Digests:    map[string]string{},
				Verifiable: true,
			},
			want: wantReport(nil, nil, []string{"src/old.go"}, nil, false),
		},
		{
			// DigestMissing 只统计"集合内"的条目：覆盖集合外的条目已经报了 ORPHAN，
			// 再算一次摘要缺失没有意义（§9.1.4 漂移在集合内求值）。
			name: "规则4 DigestMissing 只统计 Indexed ∩ Covered 且基线为空的条目",
			in: Input{
				Indexed:    map[string]string{"in.go": "", "out.go": ""},
				Covered:    []string{"in.go"},
				Digests:    map[string]string{"in.go": curA},
				Verifiable: true,
			},
			want: wantReport([]string{"in.go"}, nil, []string{"out.go"}, []string{"in.go"}, false),
		},
		{
			// R10 的验收：改一个 PNG、改 dist/ 里的产物不引起 STALE。
			name: "规则7 覆盖集合外的变化不影响结论（R10）",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{"src/a.go": baseA, "assets/logo.png": curA},
				Changed:    []string{"dist/app.min.js", "assets/logo.png"},
				Verifiable: true,
			},
			want: wantReport(nil, nil, nil, nil, false),
		},
		{
			// 同一路径可能同时来自 Covered 与 NewCandidates（覆盖集合重算的窗口期），
			// 不去重就会打印两遍，E2E 没法逐行断言。
			name: "规则5 重复输入 → Missing 去重且字典序",
			in: Input{
				Indexed:       map[string]string{},
				Covered:       []string{"src/b.go", "src/a.go", "src/b.go"},
				Digests:       map[string]string{},
				Changed:       []string{"src/a.go", "src/a.go"},
				NewCandidates: []string{"src/b.go"},
				Verifiable:    true,
			},
			want: wantReport(nil, []string{"src/a.go", "src/b.go"}, nil, nil, false),
		},
		{
			// map 的遍历顺序是随机的，排序不做在这里就永远不稳。
			name: "规则5 Stale / Orphan / DigestMissing 也去重且字典序",
			in: Input{
				Indexed:    map[string]string{"z.go": "", "a.go": baseA, "m.go": baseB},
				Covered:    []string{"z.go", "a.go", "a.go"},
				Digests:    map[string]string{"a.go": curA, "z.go": baseA},
				Verifiable: true,
			},
			want: wantReport(
				[]string{"a.go", "z.go"}, nil, []string{"m.go"}, []string{"z.go"}, false),
		},
		{
			// 零值 Input 的 Verifiable 是 false → Unverifiable 为 true。
			// 冻结文档 §3.2 的口径是 `Report.Unverifiable = !Input.Verifiable`：
			// "没说可达"不等于"可达"——宁可判不可判定，也不谎报 CLEAN。
			name: "空输入（nil map / nil slice）不 panic：路径为空、Unverifiable 置位",
			in:   Input{},
			want: wantReport(nil, nil, nil, nil, true),
		},
		{
			// TESTING §5 切片 5 场景 6：src_id 不可重算时不能崩溃、也不能谎报 CLEAN。
			// Classify 只负责把这个事实**带出来**（Report.Unverifiable），
			// 压住 CLEAN 是 Precheck/调用方的事（§9.2：前置门不过就不进入集合运算）。
			name: "Verifiable=false → Unverifiable 置位，其余判定照算",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{"src/a.go": baseA},
				Verifiable: false,
			},
			want: wantReport(nil, nil, nil, nil, true),
		},
		{
			name: "Verifiable=false 且确有漂移 → 漂移与 Unverifiable 同时给出",
			in: Input{
				Indexed:    map[string]string{"src/a.go": baseA},
				Covered:    []string{"src/a.go"},
				Digests:    map[string]string{"src/a.go": curA},
				Verifiable: false,
			},
			want: wantReport([]string{"src/a.go"}, nil, nil, nil, true),
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Classify(c.in)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("Classify 结果不符:\n 得到 %+v\n 期望 %+v", got, c.want)
			}
		})
	}
}

// TestClassify_空输入输出必须非nil 把"空"的统一表示钉住：
// 四种路径清单都返回非 nil 空切片，不许出现 nil。
// 理由：调用方（CLI）与 E2E 会用 reflect.DeepEqual / 序列化来断言，
// nil 与空切片是两种不同的东西，而这里的差别对本包毫无信息量。
func TestClassify_空输入输出必须非nil(t *testing.T) {
	var in Input // 全部字段为 nil
	got := Classify(in)

	if got.Stale == nil || got.Missing == nil || got.Orphan == nil || got.DigestMissing == nil {
		t.Fatalf("空输入必须得到非 nil 空切片，得到 %+v", got)
	}
	if len(got.Stale)+len(got.Missing)+len(got.Orphan)+len(got.DigestMissing) != 0 {
		t.Fatalf("空输入不该产生任何路径，得到 %+v", got)
	}
	// §3.2：Report.Unverifiable = !Input.Verifiable。零值 Input 没有说"src_id 可重算"，
	// 所以这里必须是 true——"没说过可达"不等于"可达"。
	if !got.Unverifiable {
		t.Fatalf("Input.Verifiable 为 false 时 Report.Unverifiable 必须为 true，得到 %+v", got)
	}
	if got.Drifted() {
		t.Fatalf("空报告不该判为漂移，得到 %+v", got)
	}
}

// TestClassify_签名里没有前置门字段 是 TESTING §2 的回归栅栏：
// 「标记自洽性前置门不在这个签名里」（同样的意思写在 ARCHITECTURE §9.2 末）。
//
// 为什么值得一条测试：前置门一旦混进 Input，「前置门不过就不进入集合运算」
// 这条规则就只能靠调用方自觉；而类型一旦表达不了它，迟早有人图省事在这里
// 顺手判一下 cov，于是 status 与 read 两道门的语义开始漂移。
func TestClassify_签名里没有前置门字段(t *testing.T) {
	forbidden := map[string]bool{
		"Cov": true, "Model": true, "Prompt": true,
		"Marker": true, "MarkerOK": true, "MarkerErr": true,
	}
	typ := reflect.TypeOf(Input{})
	for i := 0; i < typ.NumField(); i++ {
		if name := typ.Field(i).Name; forbidden[name] {
			t.Errorf("Input 不该带前置门字段 %s（TESTING §2：前置门在 Classify 之外）", name)
		}
	}
}

// TestClassify_DigestMissing必是Stale子集 是 §3.3 的承重不变量：
// 摘要缺失/非法的条目**同时**计入 Stale 与 DigestMissing。
// 若某次重构只填了 DigestMissing，这一条会立刻红——那正是原型静默漏报的形态。
func TestClassify_DigestMissing必是Stale子集(t *testing.T) {
	inputs := []Input{
		{
			Indexed: map[string]string{"a.go": "", "b.go": baseA, "out.go": ""},
			Covered: []string{"a.go", "b.go"},
			Digests: map[string]string{"a.go": curA, "b.go": curA},
		},
		{Indexed: map[string]string{"a.go": "", "b.go": ""}, Covered: []string{"b.go", "a.go"}},
		{},
	}
	for i, in := range inputs {
		rep := Classify(in)
		stale := make(map[string]bool, len(rep.Stale))
		for _, p := range rep.Stale {
			stale[p] = true
		}
		for _, p := range rep.DigestMissing {
			if !stale[p] {
				t.Errorf("第 %d 个输入的 DigestMissing 里 %q 不在 Stale 里（§3.3：两者必须同时成立）：%+v",
					i, p, rep)
			}
		}
	}
}

// TestReport_Drifted只由Stale决定 钉住决策 D2：
// exit 1 当且仅当 STALE 非空。MISSING / ORPHAN 都是"正常状态"，
// 未跟踪文件造成的 MISSING 会永久存在，映射成 exit 1 就是永久红。
func TestReport_Drifted只由Stale决定(t *testing.T) {
	cases := []struct {
		name string
		rep  Report
		want bool
	}{
		{"空报告", Report{}, false},
		{"只有 Missing（未跟踪新文件）", Report{Missing: []string{"n.go"}}, false},
		{"只有 Orphan", Report{Orphan: []string{"o.go"}}, false},
		{"只有 DigestMissing", Report{DigestMissing: []string{"d.go"}}, false},
		{"Unverifiable 不是 exit 1 的依据（它是 exit 2）", Report{Unverifiable: true}, false},
		{"Stale 非空", Report{Stale: []string{"s.go"}}, true},
		{"Stale 非空时其余为空", Report{Stale: []string{"s.go"}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.rep.Drifted(); got != c.want {
				t.Errorf("Drifted() = %v，期望 %v（D2：仅 STALE 非空时 exit 1）", got, c.want)
			}
		})
	}
}

// TestStatus常量取值 钉住四个 STATUS 的字面量：
// E2E 断言的是头行首词 `^(CLEAN|STALE|UNVERIFIABLE|OVERDUE)`（§1.1），
// 所以这四个字符串是外部契约，不是内部命名。
func TestStatus常量取值(t *testing.T) {
	want := map[Status]string{
		Clean:        "CLEAN",
		Stale:        "STALE",
		Unverifiable: "UNVERIFIABLE",
		Overdue:      "OVERDUE",
	}
	for s, text := range want {
		if string(s) != text {
			t.Errorf("Status 字面量不符：得到 %q，期望 %q", string(s), text)
		}
	}
}
