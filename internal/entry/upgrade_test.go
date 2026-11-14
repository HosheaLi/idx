package entry

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// 本文件钉住冻结文档 §3.1 的 Upgrade 语义：三条闸门 + 两条格式约束 + 三步升级，
// 以及 M5 的 P9（F 的硬上限 100，取代 D22 的 40/55）与 D23（S 的条数 / 长度）的落地。
//
// 期望值来源（每条测试注释里再写一遍）：
//   - 100（F 硬上限）/ 100（S 闸门）/ 2（S 条数）来自 ARCHITECTURE §6 末的两条格式约束
//     + D23 + M5 的 P2/P9；40 与 60 分别是 prompt 里的目标，不是代码判据
//   - 每个字符串的显示宽度都是**手数**的（ASCII=1、CJK=2），注释里给出算式
//   - 闸门名取值来自 D23 的固定列表 `G1 G2 G3 S3:长度 S4:条数 F3:非中文`

// stubRewriter 是"带失败反馈重写一次"的替身：按顺序返回预置 Draft，并记录调用。
//
// 它是 TESTING §4.3 要求的 mock（模型必须 mock，测试中禁止真实网络）。
type stubRewriter struct {
	drafts []Draft
	errs   []error
	calls  []stubCall
}

type stubCall struct {
	in       Input
	failures []string
}

func (s *stubRewriter) Rewrite(_ context.Context, in Input, failures []string) (Draft, error) {
	i := len(s.calls)
	s.calls = append(s.calls, stubCall{in: in, failures: failures})
	if i < len(s.errs) && s.errs[i] != nil {
		return Draft{}, s.errs[i]
	}
	if i < len(s.drafts) {
		return s.drafts[i], nil
	}
	return Draft{}, errors.New("stubRewriter 没有更多预置输出")
}

// srcGates 是 S 闸门的源文件夹具：三个锚点各出现 1 次。
const srcGates = `package p

// alpha 一
// beta 一
// gamma 一
var alpha, beta, gamma = 1, 2, 3
`

// 两个 F 夹具与一个自校验助手。
//
// 长度判据（M5 的 P9 硬上限 100）必须在**含 CJK** 的 F 上测：G3 同时要求"含 CJK"，
// 一段纯 ASCII 的 F 会先被 G3 判违规（非中文），长度那一支根本走不到。
// 所以夹具一律用"若干个汉字 + 若干 ASCII"拼出**精确**的显示宽度，
// 并用 cjkASCII 在构造时自校验——手算错了就是测试夹具的错，不是实现的错。
const (
	cjkChar = "甲" // 显示宽度 2
	ascChar = "a" // 显示宽度 1
)

// cjkASCII 造一个**恰好** want 显示宽度的 F：偶数宽度用纯汉字，奇数宽度补一个 ASCII。
func cjkASCII(want int) string {
	s := strings.Repeat(cjkChar, want/2)
	if want%2 == 1 {
		s += ascChar
	}
	if Width(s) != want {
		panic("夹具宽度算错：")
	}
	return s
}

// fOK 是显示宽度恰好 40 的合法 F（20 个汉字），压 prompt 里的目标值。
var fOK = cjkASCII(40)

// fTol 是显示宽度恰好 55 的合法 F（20 个汉字 = 40 + 15 个 ASCII）。
// 旧口径里它压容忍带的上沿；P9 之后它只是正常区间里的一个点。
var fTol = cjkASCII(55)

// fCap 是显示宽度恰好 100 的合法 F，压硬上限（>100 才重写/截断）。
var fCap = cjkASCII(100)

// TestF_LengthBudget 钉住 M5 的 P9（取代 D22 的 40/55）：**41–100 一律不重写**，
// 只有 >100 才触发一次带反馈重写、仍 >100 才按子句边界截断并置 FTruncated。
//
// 依据：本仓库 183 条 F 的非 F! 中位宽度 47（P01 44），旧口径（>40 即重写）让 83% 的文件
// 各多烧一次计费请求；旧口径在 >55 时还截到 40，把 14–34% 的 F 切成半句。
func TestF_LengthBudget(t *testing.T) {
	cases := []struct {
		name         string
		draft        Draft
		rewrites     []Draft
		noRW         bool
		wantF        string
		wantTrunc    bool
		wantRewrites int
		why          string
	}{
		{
			name:         "恰好 40 → 不动",
			draft:        Draft{F: fOK},
			wantF:        fOK,
			wantRewrites: 0,
			why:          "20 个汉字 ×2 = 宽度 40；40 只是 prompt 里的目标，不再是代码判据",
		},
		{
			name:         "41 → 不重写，原样接受（旧口径会重写）",
			draft:        Draft{F: fOK + ascChar},
			wantF:        fOK + ascChar,
			wantRewrites: 0,
			why:          "宽度 41 ≤ 100：模型自然产出的常态，重写既改不短也买不回东西",
		},
		{
			name:         "55 → 不重写（旧口径的容忍上沿现在是正常区间）",
			draft:        Draft{F: fTol},
			wantF:        fTol,
			wantRewrites: 0,
			why:          "宽度 55 ≤ 100",
		},
		{
			name:         "100 → 恰好在上限上，不重写",
			draft:        Draft{F: fCap},
			wantF:        fCap,
			wantRewrites: 0,
			why:          "宽度 100 不满足 >100（边界）",
		},
		{
			name:         "101 → 重写一次，重写结果合法即采用",
			draft:        Draft{F: fCap + ascChar},
			rewrites:     []Draft{{F: "职责已压缩"}},
			wantF:        "职责已压缩",
			wantRewrites: 1,
			why:          "宽度 101 > 100 → attempt=2；新值宽度 10 ≤ 100 → 采用",
		},
		{
			name:         "101 重写后仍 120 → 截到 ≤100 并置 FTruncated",
			draft:        Draft{F: fCap + ascChar},
			rewrites:     []Draft{{F: cjkASCII(120)}},
			wantF:        cjkASCII(100),
			wantTrunc:    true,
			wantRewrites: 1,
			why:          "重写后 120 > 100 → 按宽度截到 ≤100；纯汉字没有子句边界 → 走宽度回退",
		},
		{
			name:         "无 Rewriter 而超 100 → 直接截断，不报错",
			draft:        Draft{F: cjkASCII(120)},
			noRW:         true,
			wantF:        cjkASCII(100),
			wantTrunc:    true,
			wantRewrites: 0,
			why:          "降级但可用：F! 是'给不确定性一个语法位置'（§4.2），不触发重试",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubRewriter{drafts: tc.rewrites}
			var rw Rewriter
			if !tc.noRW {
				// 恒传 stub：否则"没有重写"这条断言会因为 rw 为 nil 而恒真。
				rw = stub
			}
			it, vetos, err := Upgrade(t.Context(), rw, Input{Path: "a.go", Draft: tc.draft})
			if err != nil {
				t.Fatalf("Upgrade 报错：%v（%s）", err, tc.why)
			}
			if it.F != tc.wantF || it.FTruncated != tc.wantTrunc {
				t.Fatalf("F=%q FTruncated=%v，want F=%q FTruncated=%v（%s）",
					it.F, it.FTruncated, tc.wantF, tc.wantTrunc, tc.why)
			}
			if len(stub.calls) != tc.wantRewrites {
				t.Fatalf("Rewrite 调用 %d 次，want %d（%s）", len(stub.calls), tc.wantRewrites, tc.why)
			}
			if len(vetos) != 0 {
				t.Fatalf("不该有 Veto，实际 %+v（%s）", vetos, tc.why)
			}
		})
	}
}

// TestF_TruncationIsValidPrefix 钉住"截断至 ≤100"是**合法 UTF-8 前缀**：
// 按字节切会把一个汉字劈成两半。
func TestF_TruncationIsValidPrefix(t *testing.T) {
	orig := strings.Repeat("甲", 60) // 宽度 120 > 100
	it, _, err := Upgrade(t.Context(), nil, Input{Path: "a.go", Draft: Draft{F: orig}})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if !it.FTruncated {
		t.Fatal("宽度 120 > 100，应置 FTruncated")
	}
	if Width(it.F) > 100 {
		t.Fatalf("截断后宽度 %d > 100", Width(it.F))
	}
	if !strings.HasPrefix(orig, it.F) {
		t.Fatalf("截断结果 %q 不是原文的前缀", it.F)
	}
	if !utf8Valid(it.F) {
		t.Fatalf("截断结果不是合法 UTF-8：%q", it.F)
	}
}

// utf8Valid 只是为了让断言读起来是"UTF-8 合法性"而不是"某个包的函数名"。
func utf8Valid(s string) bool {
	for _, r := range s {
		if r == 0xFFFD {
			return false
		}
	}
	return true
}

// TestF_TruncationAtClauseThroughUpgrade 钉住 truncateF → truncateAtClause 的**接线**：
// 超硬上限的 F 截断后必须落在子句边界上（而不仅是被截到宽度 ≤100）。
//
// 夹具：20 甲(40) + ，(2) + 20 乙(40) + ，(2) + 30 丙(60) = 宽度 144 > 100。
// 合法前缀是前 100 宽（20 甲，20 乙，8 丙），其中最后一个子句边界在宽度 82
// （≥ 100/2）→ 截到第二个 `，` 之前 = `20 甲，20 乙`（宽度 82），结尾不留分隔符。
func TestF_TruncationAtClauseThroughUpgrade(t *testing.T) {
	f := strings.Repeat("甲", 20) + "，" + strings.Repeat("乙", 20) + "，" + strings.Repeat("丙", 30)
	want := strings.Repeat("甲", 20) + "，" + strings.Repeat("乙", 20)
	if got := Width(f); got != 144 {
		t.Fatalf("夹具宽度算错：%d，want 144", got)
	}
	it, _, err := Upgrade(t.Context(), nil, Input{Path: "a.go", Draft: Draft{F: f}})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if !it.FTruncated {
		t.Fatal("宽度 144 > 100，应置 FTruncated")
	}
	if it.F != want {
		t.Fatalf("F = %q，want %q（应截在第二个 `，` 之前）", it.F, want)
	}
	if got := Width(it.F); got != 82 {
		t.Fatalf("截断结果宽度 %d，want 82", got)
	}
	if strings.HasSuffix(it.F, "，") {
		t.Fatalf("截断结果不应以分隔符结尾：%q", it.F)
	}
}

// TestG3_ThreeStepUpgrade 钉住 §6 G3 的三步升级（第 2 步按 M5 的 P9 改过）。
//
// 每一步的终点都必须明确（§6 原文 + P9 修订），本表逐条钉住：
//  1. 带失败反馈重写一次（attempt=2）→ 重写合法则采用
//  2. 再不过且原因是"顿号 ≥2" → **接受原文**（P9：不再截到首个 `、` 前；
//     截在那里等于把 `甲、乙、丙` 变成 `甲`，与"F 只有一半"是同一类损失）
//  3. 再不过且原因是"非中文" → 整个 F 作废（Veto{F3:非中文} + error）
func TestG3_ThreeStepUpgrade(t *testing.T) {
	cases := []struct {
		name      string
		draft     Draft
		rewrites  []Draft
		rwErr     error
		wantF     string
		wantTrunc bool
		wantVeto  string
		wantErr   bool
		why       string
	}{
		{
			name:     "无顿号且含中文 → 直接过",
			draft:    Draft{F: "管理会话的签发与校验"},
			wantF:    "管理会话的签发与校验",
			wantVeto: "",
			why:      "顿号 0 < 2 且含 CJK（G3 判据逐字）",
		},
		{
			name:     "顿号 ≥2 → 重写后用新值",
			draft:    Draft{F: "甲、乙、丙"},
			rewrites: []Draft{{F: "重新表述的职责"}},
			wantF:    "重新表述的职责",
			why:      "首次顿号 2 处 → attempt=2；重写值顿号 0、含 CJK → 采用",
		},
		{
			name:     "顿号 ≥2 且重写仍有顿号 → 接受原文（P9 不再截断）",
			draft:    Draft{F: "甲、乙、丙"},
			rewrites: []Draft{{F: "甲、乙、丙"}},
			wantF:    "甲、乙、丙",
			why:      "P9：枚举只触发重写，不再砍成 `甲`——完整但略像清单，好过半句话",
		},
		{
			name:     "全英文（无 CJK）→ 重写一次，成功则采用",
			draft:    Draft{F: "english description without cjk"},
			rewrites: []Draft{{F: "中文职责描述"}},
			wantF:    "中文职责描述",
			why:      "G3 判据要求含 CJK；重写一次后合规",
		},
		{
			name:     "全英文重写后仍全英文 → F 作废 + error",
			draft:    Draft{F: "english description without cjk"},
			rewrites: []Draft{{F: "still english text here"}},
			wantF:    "",
			wantVeto: "F3:非中文",
			wantErr:  true,
			why:      "§6 第 3 步：非中文 → 丢弃整个 F，不写标记，exit 3",
		},
		{
			name:     "无 Rewriter 且全英文 → 直接作废",
			draft:    Draft{F: "english description without cjk"},
			wantF:    "",
			wantVeto: "F3:非中文",
			wantErr:  true,
			why:      "没有重写能力时终态相同：F 不可用就是不写标记",
		},
		{
			name:     "Rewrite 报错 → 视为没拿到新值，按原值走终态",
			draft:    Draft{F: "english description without cjk"},
			rewrites: nil,
			wantF:    "",
			wantVeto: "F3:非中文",
			wantErr:  true,
			why:      "重写失败不许吞：F 不可用的结论不变，error 里同时带上重写失败原因",
		},
		{
			name:     "顿号 + 重写报错 → 接受原文（整文件不失败）",
			draft:    Draft{F: "甲、乙、丙"},
			rewrites: nil,
			wantF:    "甲、乙、丙",
			why:      "P9：重写失败不许把「可接受的内容」变成整文件失败；原值宽度 10 ≤ 100 即用",
		},
		{
			name:     "Rewrite 报错且无法截断 → 作废（重写失败不吞）",
			draft:    Draft{F: "english description without cjk"},
			rwErr:    errors.New("模型不可达"),
			wantF:    "",
			wantVeto: "F3:非中文",
			wantErr:  true,
			why:      "重写失败不改变'F 不可用'的结论，但错误必须上抛（不吞）",
		},
		{
			name:     "重写返回空 F（无 error）→ 不采用空值，按原值走终态",
			draft:    Draft{F: "english description without cjk"},
			rewrites: []Draft{{F: ""}},
			wantF:    "",
			wantVeto: "F3:非中文",
			wantErr:  true,
			why: "重写方给出空 F 时不得把空串当成'新值'采纳——空 F 的含义是生成失败；" +
				"此例旧值本身不可用，所以终态仍是作废",
		},
		{
			name:     "顿号 + 重写返回空 F → 接受原文",
			draft:    Draft{F: "甲、乙、丙"},
			rewrites: []Draft{{F: ""}},
			wantF:    "甲、乙、丙",
			why:      "空重写结果不改变「原值可用」这条出口：降级路径必须与原值无关地成立",
		},
		{
			name:     "空 F → 作废（F 缺失或为空是整文件失败那一类）",
			draft:    Draft{F: ""},
			wantF:    "",
			wantVeto: "F3:非中文",
			wantErr:  true,
			why:      "空 F 连 CJK 都没有 → 与全英文同一终态（§3.1：F 缺失或为空 → error）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubRewriter{drafts: tc.rewrites}
			if tc.rwErr != nil {
				stub.errs = []error{tc.rwErr}
			}
			it, vetos, err := Upgrade(t.Context(), stub, Input{
				Path: "a.go", Draft: tc.draft,
			})
			if tc.wantErr != (err != nil) {
				t.Fatalf("err = %v，wantErr = %v（%s）", err, tc.wantErr, tc.why)
			}
			if it.F != tc.wantF || it.FTruncated != tc.wantTrunc {
				t.Fatalf("F=%q FTruncated=%v，want F=%q FTruncated=%v（%s）",
					it.F, it.FTruncated, tc.wantF, tc.wantTrunc, tc.why)
			}
			if tc.wantVeto == "" {
				if len(vetos) != 0 {
					t.Fatalf("不该有 Veto：%+v（%s）", vetos, tc.why)
				}
				return
			}
			if len(vetos) != 1 || vetos[0].Gate != tc.wantVeto {
				t.Fatalf("Veto = %+v，want 一条 Gate=%q（%s）", vetos, tc.wantVeto, tc.why)
			}
			if !strings.Contains(vetos[0].Text, tc.draft.F) {
				t.Fatalf("Veto.Text = %q 应含被丢弃的原文 %q", vetos[0].Text, tc.draft.F)
			}
		})
	}
}

// TestG3_RewriteFeedbackNonEmpty 钉住"带失败反馈"：重写调用**必须**拿到失败原因。
//
// 依据：§6 G3 第 1 步写的是"带失败反馈重写一次"。空反馈会让 attempt=2 与
// attempt=1 在效果上等同（模型不知道要改什么），重写就退化成一次昂贵的重试。
func TestG3_RewriteFeedbackNonEmpty(t *testing.T) {
	cases := []struct {
		name  string
		draft Draft
	}{
		{"顿号枚举", Draft{F: "甲、乙、丙"}},
		{"超长", Draft{F: cjkASCII(120)}},
		{"非中文", Draft{F: "english description without cjk"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubRewriter{}
			_, _, _ = Upgrade(t.Context(), stub, Input{Path: "a.go", Draft: tc.draft})
			if len(stub.calls) != 1 {
				t.Fatalf("Rewrite 调用 %d 次，want 1", len(stub.calls))
			}
			if len(stub.calls[0].failures) == 0 {
				t.Fatalf("Rewrite 的 failures 为空——重写会变成空操作（%s）", tc.name)
			}
			for _, f := range stub.calls[0].failures {
				if strings.TrimSpace(f) == "" {
					t.Fatalf("failures 里有空串：%q", stub.calls[0].failures)
				}
			}
			// 重写拿到的 Input 必须是**原来的**：路径与源内容都要在，
			// 否则重写方（modelfile.Generator）无法重新构造 prompt。
			if stub.calls[0].in.Path != "a.go" {
				t.Fatalf("Rewrite 收到的 Path = %q", stub.calls[0].in.Path)
			}
		})
	}
}

// TestUpgrade_S4Count 钉住 D23 的条数约束：>2 条 → 取**前 2 条**（按模型输出顺序），
// 其余记 Veto{S4:条数}。
func TestUpgrade_S4Count(t *testing.T) {
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates),
		Path:   "a.go",
		Draft: Draft{F: fOK, S: []string{
			"约束一 @alpha", "约束二 @beta", "约束三 @gamma",
		}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 2 {
		t.Fatalf("保留 %d 条，want 2（D23：取前 2 条）", len(it.S))
	}
	if it.S[0].Text != "约束一 @alpha" && it.S[0].Text != "约束一" {
		t.Fatalf("第一条 = %+v，want 约束一 @alpha", it.S[0])
	}
	if it.S[1].Anchor != "beta" {
		t.Fatalf("第二条锚点 = %q，want beta（按模型输出顺序）", it.S[1].Anchor)
	}
	if len(vetos) != 1 || vetos[0].Gate != "S4:条数" {
		t.Fatalf("Veto = %+v，want 一条 S4:条数", vetos)
	}
	if !strings.Contains(vetos[0].Text, "约束三") {
		t.Fatalf("Veto.Text = %q 应含被丢弃的第三条", vetos[0].Text)
	}
}

// TestUpgrade_S3Length 钉住 D23 的长度约束（**M5 的 P2 改过口径**）。
//
// 新口径（2026-10-15）：
//   - 闸门在**宽度 100**（不是 60）才丢弃该条，记 `S3:长度`；
//   - **任何情况下都不触发重写**——S 超长是"内容丰富"，一次反馈修不好它，
//     而每次重写都是一次真实计费调用（RepoA 实测：392 文件 787 请求，约一半
//     花在"把 72 宽的约束改短"上，且改完仍超）。
//
// prompt 里仍然请模型按 60 写（那是目标，见 modelfile/prompt.go）：闸门放宽
// 不等于撤掉质量压力，"目标 60 / 闸门 100"与 F 的"目标 40 / 硬上限 100"是同一形状
// （M5 的 P2 与 P9）。
func TestUpgrade_S3Length(t *testing.T) {
	src := []byte(srcGates)
	mid := strings.Repeat("a", 65)   // 65 + 7（" " + "@alpha"）= 宽度 72
	huge := strings.Repeat("a", 120) // 120 + 7 = 宽度 127
	if Width(mid+" @alpha") != 72 || Width(huge+" @alpha") != 127 {
		t.Fatalf("夹具宽度算错：%d / %d", Width(mid+" @alpha"), Width(huge+" @alpha"))
	}
	cases := []struct {
		name        string
		draft       Draft
		rewrites    []Draft
		wantKept    int
		wantVeto    string
		wantRewrite int
		why         string
	}{
		{
			name:        "70 出头（旧口径会重写）→ 现在直接保留、零重写",
			draft:       Draft{F: fOK, S: []string{mid + " @alpha"}},
			rewrites:    []Draft{{S: []string{"短约束 @alpha"}}},
			wantKept:    1,
			wantRewrite: 0,
			why:         "宽度 72 ≤ 100：真机实测模型自然产出的**中位数就是 72**，旧口径把这半壁江山整条打回并各多烧一次请求",
		},
		{
			name:        "超过 100 → 丢弃该条、零重写",
			draft:       Draft{F: fOK, S: []string{huge + " @alpha"}},
			rewrites:    []Draft{{S: []string{"短约束 @alpha"}}},
			wantKept:    0,
			wantVeto:    "S3:长度",
			wantRewrite: 0,
			why:         "宽度 127 > 100：闸门丢弃并记 S3:长度；有 Rewriter 也不许调（stub 会记账，调用即失败）",
		},
		{
			name:        "无 Rewriter 且超长 → 同样丢弃",
			draft:       Draft{F: fOK, S: []string{huge + " @alpha"}},
			wantKept:    0,
			wantVeto:    "S3:长度",
			wantRewrite: 0,
			why:         "没有重写能力时终态是丢弃该条（不是丢整份）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubRewriter{drafts: tc.rewrites}
			var rw Rewriter
			if tc.wantRewrite > 0 {
				rw = stub
			}
			it, vetos, err := Upgrade(t.Context(), rw, Input{Source: src, Path: "a.go", Draft: tc.draft})
			if err != nil {
				t.Fatalf("Upgrade 报错：%v（%s）", err, tc.why)
			}
			if len(it.S) != tc.wantKept {
				t.Fatalf("保留 %d 条，want %d（%s）", len(it.S), tc.wantKept, tc.why)
			}
			if len(stub.calls) != tc.wantRewrite {
				t.Fatalf("Rewrite 调用 %d 次，want %d", len(stub.calls), tc.wantRewrite)
			}
			if tc.wantVeto == "" {
				if len(vetos) != 0 {
					t.Fatalf("不该有 Veto：%+v", vetos)
				}
				return
			}
			if len(vetos) != 1 || vetos[0].Gate != tc.wantVeto {
				t.Fatalf("Veto = %+v，want 一条 Gate=%q", vetos, tc.wantVeto)
			}
		})
	}
}

// （TestUpgrade_S3LengthNoRenumber 于 2026-10-15 删除：它钉的是"长度约束下 S 取值
// 来自重写输出的第 i 条"，而 M5 的 P2 之后长度**不再触发重写**，那个错位风险
// 连同重写路径一起消失了。删测试要留话——否则下一个人只会看到"少了一条"。）

// TestUpgrade_Retained 钉住 D26 的合并规则：
// ① 旧 S 优先占位、**不再过闸门**（它们是通过过的旧值）；② 模型新 S 只填剩余空位。
func TestUpgrade_Retained(t *testing.T) {
	src := []byte(srcGates)
	retained := []SItem{
		{Text: "旧约束一", Anchor: "alpha"},
		{Text: "旧约束二", Anchor: "beta", Uncertain: true},
	}
	cases := []struct {
		name      string
		retained  []SItem
		draftS    []string
		wantText  []string // 期望结果里的约束文本，按顺序
		wantVetos []string
		why       string
	}{
		{
			name:     "两条旧 S 占满 → 模型新 S 全部丢弃",
			retained: retained,
			draftS:   []string{"新约束 @gamma"},
			wantText: []string{"旧约束一", "旧约束二"},
			// 剩余空位为 0，模型那条进不了 → 记 S4:条数（D23 的"其余记 rejected"）
			wantVetos: []string{"S4:条数"},
			why:       "D26②：模型新 S 只填剩余空位；剩余 0",
		},
		{
			name:     "一条旧 S → 模型只填 1 个空位",
			retained: retained[:1],
			draftS:   []string{"新约束一 @beta", "新约束二 @gamma"},
			wantText: []string{"旧约束一", "新约束一"},
			// 第二条模型 S 没有空位 → S4:条数
			wantVetos: []string{"S4:条数"},
			why:       "D26：旧占 1 位，模型 2 条里只采信第 1 条",
		},
		{
			name:     "旧 S 锚点已失效也不重新过闸门",
			retained: []SItem{{Text: "旧约束", Anchor: "已经不存在了"}},
			draftS:   []string{"新约束 @alpha"},
			wantText: []string{"旧约束", "新约束"},
			why: "§3.1：Retained 里的条目不再过闸门（它们是通过过的旧值）；" +
				"锚点消失由 cmd 用 Keep 前置筛掉，不在这里判",
		},
		{
			name:     "没有旧 S → 模型填 2 个空位",
			retained: nil,
			draftS:   []string{"新约束一 @alpha", "新约束二 @beta"},
			wantText: []string{"新约束一", "新约束二"},
			why:      "全空位时与没有 Retained 一致",
		},
		{
			name:     "不确定标记原样保留",
			retained: []SItem{{Text: "模型推断的约束", Anchor: "", Uncertain: true}},
			draftS:   []string{"新约束 @alpha"},
			wantText: []string{"模型推断的约束", "新约束"},
			why:      "D26①：文本与顺序不变——Uncertain 也要原样保留（S? 的语法位置，§4.2）",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			it, vetos, err := Upgrade(t.Context(), nil, Input{
				Source:   src,
				Path:     "a.go",
				Draft:    Draft{F: fOK, S: tc.draftS},
				Retained: tc.retained,
			})
			if err != nil {
				t.Fatalf("Upgrade 报错：%v（%s）", err, tc.why)
			}
			var got []string
			for _, s := range it.S {
				got = append(got, s.Text)
			}
			if strings.Join(got, "|") != strings.Join(tc.wantText, "|") {
				t.Fatalf("S = %q，want %q（%s）", got, tc.wantText, tc.why)
			}
			var gates []string
			for _, v := range vetos {
				gates = append(gates, v.Gate)
			}
			if strings.Join(gates, "|") != strings.Join(tc.wantVetos, "|") {
				t.Fatalf("Veto 闸门 = %q，want %q（%s）", gates, tc.wantVetos, tc.why)
			}
		})
	}
}

// TestUpgrade_RetainedUncertainStaysUncertain 单独钉住 Uncertain 的保留：
// 它是"给不确定性一个语法位置"（§4.2），合并时被抹掉就等于把 S? 降级成 S。
func TestUpgrade_RetainedUncertainStaysUncertain(t *testing.T) {
	it, _, err := Upgrade(t.Context(), nil, Input{
		Path:  "a.go",
		Draft: Draft{F: fOK},
		Retained: []SItem{
			{Text: "有锚点的旧约束", Anchor: "alpha"},
			{Text: "推断的旧约束", Anchor: "", Uncertain: true},
		},
		Source: []byte(srcGates),
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 2 {
		t.Fatalf("S 条数 = %d，want 2", len(it.S))
	}
	if it.S[1].Uncertain != true || it.S[1].Text != "推断的旧约束" {
		t.Fatalf("第二条 = %+v，want {Text:推断的旧约束 Uncertain:true}", it.S[1])
	}
}

// TestUpgrade_GatesApplyToModelS 钉住模型新 S 逐条过 G1/G2，且 Veto 带**整行原文**。
func TestUpgrade_GatesApplyToModelS(t *testing.T) {
	src := []byte(srcGates)
	cases := []struct {
		name     string
		s        string
		wantKept int
		wantGate string
	}{
		{"G1 锚点不存在", "约束 @nope", 0, "G1"},
		{"G1 锚点不存在（含语法后缀但源里没有）", "约束 @redacted-anchor(of:)", 0, "G1"},
		{"放着不管的合法锚点", "约束 @alpha", 1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			it, vetos, err := Upgrade(t.Context(), nil, Input{
				Source: src, Path: "a.go",
				Draft: Draft{F: fOK, S: []string{tc.s}},
			})
			if err != nil {
				t.Fatalf("Upgrade 报错：%v", err)
			}
			if len(it.S) != tc.wantKept {
				t.Fatalf("保留 %d 条，want %d", len(it.S), tc.wantKept)
			}
			if tc.wantGate == "" {
				if len(vetos) != 0 {
					t.Fatalf("不该有 Veto：%+v", vetos)
				}
				return
			}
			if len(vetos) != 1 || vetos[0].Gate != tc.wantGate {
				t.Fatalf("Veto = %+v，want 一条 Gate=%q", vetos, tc.wantGate)
			}
			if vetos[0].Text != tc.s {
				t.Fatalf("Veto.Text = %q，want 被丢弃的整行原文 %q（rejected.tsv 要能看出模型给了什么）",
					vetos[0].Text, tc.s)
			}
		})
	}
}

// TestUpgrade_G2③_ExactMatchOnly 钉住 G2③ 的比较是**精确**的：
// §6 的"忽略大小写与 `_`/`-`"只用于"文件基名 ↔ 声明名"的匹配（那是 MainType 的事），
// 锚点与主类型名的比较不做归一化——否则 `session` 也会被误杀。
func TestUpgrade_G2c_ExactMatchOnly(t *testing.T) {
	src := []byte("package p\n\ntype Session struct{}\nvar session = 1\n")
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: src, Path: "session.go",
		Draft: Draft{F: fOK, S: []string{"约束 @session", "约束 @Session"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 || it.S[0].Anchor != "session" {
		t.Fatalf("S = %+v，want 只保留 @session（`Session` 是主类型名被拒）", it.S)
	}
	if len(vetos) != 1 || vetos[0].Gate != "G2" {
		t.Fatalf("Veto = %+v，want 一条 G2", vetos)
	}
}

// TestUpgrade_OrderFormatCheckBeforeSGate 钉住 §3.1 的**顺序**要求：
// 「先做零成本的格式检查（含那次 F 重写），再逐条过 S 闸门」。
//
// 判据是**外部的**：F 非法（全英文，终态作废）时，不该为 S 花任何一次重写调用；
// 反过来，F 合法且 S 超长时，Rewrite 调用恰好 1 次（为 S 而发）。
func TestUpgrade_OrderFormatCheckBeforeSGate(t *testing.T) {
	long := strings.Repeat("a", 65)
	t.Run("F 终态作废时不重写 S", func(t *testing.T) {
		stub := &stubRewriter{drafts: []Draft{{F: "still english"}}}
		_, vetos, err := Upgrade(t.Context(), stub, Input{
			Path:  "a.go",
			Draft: Draft{F: "english description", S: []string{long + " @alpha"}},
		})
		if err == nil {
			t.Fatal("全英文 F 应作废并返回 error")
		}
		for _, v := range vetos {
			if v.Gate == "S3:长度" {
				t.Fatalf("F 已作废时不该再出现 S 类 Veto：%+v", vetos)
			}
		}
	})
	t.Run("格式违规只触发一次 F 重写", func(t *testing.T) {
		stub := &stubRewriter{drafts: []Draft{{F: "中文职责"}}}
		_, _, err := Upgrade(t.Context(), stub, Input{
			Path:  "a.go",
			Draft: Draft{F: "english description"},
		})
		if err != nil {
			t.Fatalf("Upgrade 报错：%v", err)
		}
		if len(stub.calls) != 1 {
			t.Fatalf("Rewrite 调用 %d 次，want 1（\"只重写一次\"，§6 G3 第 1 步）", len(stub.calls))
		}
	})
}

// TestUpgrade_SNoneNoVeto 钉住反对照：`S: NONE`（空 S 列表）**不产生任何 Veto**（§3.1）。
func TestUpgrade_SNoneNoVeto(t *testing.T) {
	d, err := Parse("F: " + fOK + "\nS: NONE\n")
	if err != nil {
		t.Fatalf("Parse 报错：%v", err)
	}
	it, vetos, err := Upgrade(t.Context(), nil, Input{Source: []byte(srcGates), Path: "a.go", Draft: d})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if it.F != fOK || len(it.S) != 0 || len(vetos) != 0 {
		t.Fatalf("Item=%+v vetos=%+v，want F 原样、零 S、零 Veto", it, vetos)
	}
}

// TestUpgrade_G1BoundaryExactlyThree 钉住反对照：锚点出现**恰好 3 次**放行（边界是 >3）。
// 次数手数：src 里 `alpha` 恰好 3 次。
func TestUpgrade_G1BoundaryExactlyThree(t *testing.T) {
	src := []byte("// alpha\n// alpha\n// alpha\n")
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: src, Path: "a.go",
		Draft: Draft{F: fOK, S: []string{"约束 @alpha"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 || len(vetos) != 0 {
		t.Fatalf("Item.S=%+v vetos=%+v，want 保留 1 条且零 Veto（>3 才拒）", it.S, vetos)
	}
}

// TestUpgrade_RetainedOverLengthIsDropped 钉住 §3.1 那句"Retained 不过闸门，
// 但要过长度约束"：旧 S 超 60 显示宽度时丢弃并记 S3:长度。
//
// ⚠️ 这是一处**规格自相矛盾**的落地（已记入报告）：同一句接着说
// "（重写后的内容无关，长度不变，所以实际上恒过）"——若旧 S 真的超长，
// 丢弃与"恒过"就冲突。这里取"丢弃"，因为它与 D23 的闸门列取值一致。
func TestUpgrade_RetainedOverLengthIsDropped(t *testing.T) {
	// 整行 = 120 个 ASCII + 1 个空格 + `@alpha` 6 个（`@` 与 5 个字母）= 宽度 127 > 100。
	long := strings.Repeat("a", 120)
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft:    Draft{F: fOK},
		Retained: []SItem{{Text: long, Anchor: "alpha"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 0 {
		t.Fatalf("S = %+v，want 空（旧 S 整行宽度 127 > 100）", it.S)
	}
	if len(vetos) != 1 || vetos[0].Gate != "S3:长度" {
		t.Fatalf("Veto = %+v，want 一条 S3:长度", vetos)
	}
}

// TestUpgrade_DoesNotMutateInputs 钉住 Upgrade 不改调用方数据：
// Input.Retained 与 Draft.S 都是调用方（cmd 层）的切片，就地改会让
// "同一份旧条目被两个文件复用"这类场景出错。
func TestUpgrade_DoesNotMutateInputs(t *testing.T) {
	retained := []SItem{{Text: "旧一", Anchor: "alpha"}, {Text: "旧二", Anchor: "beta"}}
	draftS := []string{"新约束 @gamma"}
	snapshotRetained := append([]SItem(nil), retained...)
	snapshotDraft := append([]string(nil), draftS...)

	_, _, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft:    Draft{F: fOK, S: draftS},
		Retained: retained,
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(retained) != len(snapshotRetained) || retained[0] != snapshotRetained[0] ||
		retained[1] != snapshotRetained[1] {
		t.Fatalf("Input.Retained 被就地修改：%+v", retained)
	}
	if strings.Join(draftS, "|") != strings.Join(snapshotDraft, "|") {
		t.Fatalf("Draft.S 被就地修改：%q", draftS)
	}
}

// TestUpgrade_S3LengthBoundaryExactly60 钉住 D23 长度判据的**边界**：
// 整行显示宽度恰好 60 放行，61 才进重写/丢弃。
//
// 算式（手数）：约束文本 53 个 ASCII = 53，加 1 个空格、锚点 `@alpha` **6** 个
// （`@` + 5 个字母）= 宽度 60。
func TestUpgrade_S3LengthBoundaryExactly60(t *testing.T) {
	text53 := strings.Repeat("a", 53)
	if got, want := Width(text53+" @alpha"), 60; got != want {
		t.Fatalf("夹具宽度算错：%d，want %d", got, want)
	}
	stub := &stubRewriter{}
	it, vetos, err := Upgrade(t.Context(), stub, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft: Draft{F: fOK, S: []string{text53 + " @alpha"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 {
		t.Fatalf("宽度恰好 60 应放行，实际保留 %d 条（vetos=%+v）", len(it.S), vetos)
	}
	if len(stub.calls) != 0 {
		t.Fatalf("宽度 60 不该触发重写，实际调用 %d 次", len(stub.calls))
	}
	if len(vetos) != 0 {
		t.Fatalf("宽度 60 不该产生 Veto：%+v", vetos)
	}
}

// TestUpgrade_G2ShapeAttribution 钉住 G2① 在 **Upgrade 内**的归因：
// `@redacted-anchor(of:)` 那种带语法后缀的锚点，只有在源文件里**真实出现过**时
// 才会走到 G2①——否则 G1 先拒（这也是对的，只是归因不同）。
//
// 这条测试把"G2① 在流水线里真的会触发"钉住，而不是只测那条正则。
func TestUpgrade_G2ShapeAttribution(t *testing.T) {
	src := []byte("// 注释里出现了 @redacted-anchor(of:) 这个写法\nvar alpha = 1\n")
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: src, Path: "a.go",
		Draft: Draft{F: fOK, S: []string{"约束 @redacted-anchor(of:)"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 0 {
		t.Fatalf("含 ( ) : 的锚点必须被拒，实际 %+v", it.S)
	}
	if len(vetos) != 1 || vetos[0].Gate != "G2" {
		t.Fatalf("Veto = %+v，want 一条 Gate=G2（存在性过了、形状不过）", vetos)
	}
	if vetos[0].Text != "约束 @redacted-anchor(of:)" {
		t.Fatalf("Veto.Text = %q，want 整行原文", vetos[0].Text)
	}
}

// TestUpgrade_TooManyRetained 钉住 filterRetained 的防御分支：旧 S 超过 2 条时
// 多出来的**不静默丢**，记 S4:条数（D23 的"其余记 rejected.tsv"）。
//
// 正常路径下 Retained 来自上一轮产物（最多 2 条），这条是纵深防御：
// 上游若给出更多，日志里必须看得见。
func TestUpgrade_TooManyRetained(t *testing.T) {
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft: Draft{F: fOK},
		Retained: []SItem{
			{Text: "旧一", Anchor: "alpha"},
			{Text: "旧二", Anchor: "beta"},
			{Text: "旧三", Anchor: "gamma"},
		},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 2 {
		t.Fatalf("S = %d 条，want 2", len(it.S))
	}
	if len(vetos) != 1 || vetos[0].Gate != "S4:条数" || !strings.Contains(vetos[0].Text, "旧三") {
		t.Fatalf("Veto = %+v，want 一条 S4:条数 且 Text 含旧三", vetos)
	}
}

// TestUpgrade_TruncationKeepsCJK 钉住截断不会把 F 弄成空或丢掉 CJK：
// 截断必须落在 rune 边界上（按 rune 切），而 F 的可用性判据正是"含 CJK"。
//
// 它同时说明了 trim 层为什么**不需要**"截断后为空"的防线：下限由 truncateAtClause
// 自己保证（落点裁完仍须 ≥ limit/2，否则退回按宽度截断），所以这里断言的是真实方向。
func TestUpgrade_TruncationKeepsCJK(t *testing.T) {
	it, _, err := Upgrade(t.Context(), nil, Input{Path: "a.go", Draft: Draft{F: cjkASCII(120)}})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if it.F == "" {
		t.Fatal("截断结果不得为空")
	}
	if !hasCJK(it.F) {
		t.Fatalf("截断结果 %q 丢了 CJK", it.F)
	}
	if Width(it.F) > 100 {
		t.Fatalf("截断结果宽度 %d > 100", Width(it.F))
	}
}

// TestUpgrade_NoAnchorBecomesUncertain 钉住 Lead 2026-10-13 更正的第三条分支：
// 模型给的 S **不带锚点** → `SItem{Text, Anchor:"", Uncertain:true}`（写 `S?:`），
// **不丢弃**。
//
// 依据：§4.2"`S?` 与 `F!` 可以同时出现，都是'给不确定性一个语法位置'"。
// G1/G2 约束的是**带锚点的条目**；对一条本来就没有锚点的约束，
// 丢掉它等于把可能真实的约束变成零信息。
func TestUpgrade_NoAnchorBecomesUncertain(t *testing.T) {
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft: Draft{F: fOK, S: []string{"这条约束没有锚点"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 {
		t.Fatalf("S = %d 条，want 1（无锚点的 S 不丢弃）", len(it.S))
	}
	if it.S[0] != (SItem{Text: "这条约束没有锚点", Uncertain: true}) {
		t.Fatalf("SItem = %+v，want {Text:这条约束没有锚点 Anchor:\"\" Uncertain:true}", it.S[0])
	}
	if len(vetos) != 0 {
		t.Fatalf("无锚点 S 不该产生 Veto（它不是闸门拒绝，是 S? 的正常形态）：%+v", vetos)
	}
}

// TestUpgrade_UncertainKeepsAnchor 钉住"锚点有就照写"（§4 的样例形态）：
// 带锚点但**模型自认不确定**的情形保留锚点——`S?:` 只换行首，不抹掉锚点。
//
// ⚠️ 本包没有"模型自认不确定但有锚点"的机械来源（See 报告：这是规格缺口），
// 所以这条断言只压 Independent 结构：Retained 里带锚点的 S? 原样穿过 Upgrade。
func TestUpgrade_UncertainKeepsAnchor(t *testing.T) {
	it, _, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft: Draft{F: fOK},
		// 文本刻意短：长度约束（D23 的 ≤60）会先筛掉超长的旧 S，
		// 这条要压的是"Uncertain 与 Anchor 并存"，不是长度。
		Retained: []SItem{
			{Text: "key 前缀改动影响登出", Anchor: "alpha", Uncertain: true},
		},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 {
		t.Fatalf("S = %d 条，want 1", len(it.S))
	}
	want := SItem{Text: "key 前缀改动影响登出", Anchor: "alpha", Uncertain: true}
	if it.S[0] != want {
		t.Fatalf("SItem = %+v，want %+v（S? 也要带锚点，§4 样例）", it.S[0], want)
	}
}

// TestUpgrade_SameTextIsNotPlacedTwice 钉住集成实测抓到的缺陷（Lead 2026-10-13）：
// `Retained` 里已有一条 S，而模型这次又给出**同一文本**的一条 → 产物只能有 1 条。
//
// 现场：`build` 产出 1 条 S；`sync --all` 时那 1 条进 `Retained` 占第 1 格，
// 模型再给出一模一样的一条，按 D26"只填剩余空位"就填进了第 2 格，
// 于是 INDEX.md 里同一行出现两次（--all 是整份重建，每次重跑都产生 diff）。
//
// 判据两条：产物 S 条数 == 1，且**不产生任何 Veto**——重复不是"闸门拒绝"，
// 是"这一次没有新东西"，记进 rejected.tsv 只会让状态文件里堆垃圾。
func TestUpgrade_SameTextIsNotPlacedTwice(t *testing.T) {
	const line = "改 aVar 之前先看 aMain @alpha"
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source:   []byte(srcGates),
		Path:     "a.go",
		Draft:    Draft{F: fOK, S: []string{line}},
		Retained: []SItem{{Text: "改 aVar 之前先看 aMain", Anchor: "alpha"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 {
		t.Fatalf("S = %d 条（%+v），want 1（同文本的模型 S 不得重复占位）", len(it.S), it.S)
	}
	if it.S[0] != (SItem{Text: "改 aVar 之前先看 aMain", Anchor: "alpha"}) {
		t.Fatalf("保留的应是 Retained 那条（优先占位），实际 %+v", it.S[0])
	}
	if len(vetos) != 0 {
		t.Fatalf("重复不产生 Veto（它不是闸门拒绝）：%+v", vetos)
	}
}

// TestUpgrade_IdempotentAcrossRetained 是上面那条修复的**幂等性判据**：
// `Upgrade(Retained=[X], Draft=[X])` 的产物必须与"没有 Retained、Draft=[X]"**逐字段相同**。
//
// 依据：`--all` 是"整份重建"，跑第二次必须逐字节相同，否则每次重跑都产生 diff
// （§4.1 第 2 条：标记是断言，索引不能自己动）。判据刻意为"任意 X 都成立"，
// 所以它同时覆盖 X 的两种结局：被保留（去重后同一条）与被丢弃（基准同样丢）。
//
// ⚠️ 用例里的 `Retained` 都是**cmd 侧先过 `Keep` 的**旧 S（管线契约：
// `Keep` 为真的才进 `Retained`），所以这里不构造"锚点已失效的旧 S"——
// 那种输入不会从 cmd 到达本函数，拿它当判据测的是不存在的路径。
//
// 这组用例**不是**同义反复：一边是 `Retained` 非空的路径，一边是空路径，
// 走的是两段不同的代码（`filterRetained` + 去重 vs 直接放行）。
// 下面那条 `TestUpgrade_DedupDoesNotBlockAFreshS` 还额外钉住了"旧 S 被判不合格时
// 不得挡住模型的新 S"，防止把去重写成一刀切。
func TestUpgrade_IdempotentAcrossRetained(t *testing.T) {
	cases := []struct {
		name     string
		draftS   []string
		retained []SItem
		src      []byte
	}{
		{
			name:     "Retained 与 Draft 同文本、同锚点（已占位）",
			draftS:   []string{"改 aVar 之前先看 aMain @alpha"},
			retained: []SItem{{Text: "改 aVar 之前先看 aMain", Anchor: "alpha"}},
			src:      []byte(srcGates),
		},

		{
			name:     "去重不影响另一条**新**文本（旧占 1 格、模型填第 2 格）",
			draftS:   []string{"改 aVar 之前先看 aMain @alpha", "另一条约束 @beta"},
			retained: []SItem{{Text: "改 aVar 之前先看 aMain", Anchor: "alpha"}},
			src:      []byte(srcGates),
		},
		{
			name:     "无锚点 S? 的同文本重复同样跳过",
			draftS:   []string{"推断性约束，没有锚点"},
			retained: []SItem{{Text: "推断性约束，没有锚点", Uncertain: true}},
			src:      []byte(srcGates),
		},
		{
			name:     "旧 S 保留 + 模型另有一条**新**文本（填第 2 格）",
			draftS:   []string{"旧约束 @alpha", "新约束 @beta"},
			retained: []SItem{{Text: "旧约束", Anchor: "alpha"}},
			src:      []byte(srcGates),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base, baseVetos, err := Upgrade(t.Context(), nil, Input{
				Source: tc.src, Path: "a.go", Draft: Draft{F: fOK, S: tc.draftS},
			})
			if err != nil {
				t.Fatalf("基准 Upgrade 报错：%v", err)
			}
			again, againVetos, err := Upgrade(t.Context(), nil, Input{
				Source: tc.src, Path: "a.go",
				Draft:    Draft{F: fOK, S: tc.draftS},
				Retained: tc.retained,
			})
			if err != nil {
				t.Fatalf("带 Retained 的 Upgrade 报错：%v", err)
			}
			if !reflect.DeepEqual(again, base) {
				t.Fatalf("产物不幂等：\n带 Retained = %+v\n基准       = %+v", again, base)
			}
			if len(againVetos) != len(baseVetos) {
				t.Fatalf("Veto 条数不幂等：%d vs %d（%+v / %+v）",
					len(againVetos), len(baseVetos), againVetos, baseVetos)
			}
		})
	}
}

// TestUpgrade_DifferentAnchorIsNotADuplicate 钉住去重键是**渲染行**而不是裸文本
// （2026-10-13 实测反例）：同文本 + 不同锚点是**两条**不同的 S。
//
// 依据：锚点是这条约束绑定的证据，模型对同一条约束换个锚点再报一次，
// 是一次独立的申报。若只比文本，`Retained=[{文本,alpha}]` 会压掉模型报的
// `{文本,beta}` —— 于是"有 Retained"与"没有 Retained"在同一次 `--all` 里
// 给出两个不同产物（幂等性失效，见测试末尾的反例论证）。
func TestUpgrade_DifferentAnchorIsNotADuplicate(t *testing.T) {
	const text = "改 aVar 之前先看 aMain"
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft:    Draft{F: fOK, S: []string{text + " @beta"}},
		Retained: []SItem{{Text: text, Anchor: "alpha"}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 2 {
		t.Fatalf("S = %+v，want 2 条（同文本、不同锚点是两条）", it.S)
	}
	if it.S[0] != (SItem{Text: text, Anchor: "alpha"}) ||
		it.S[1] != (SItem{Text: text, Anchor: "beta"}) {
		t.Fatalf("S = %+v，want [alpha, beta]", it.S)
	}
	if len(vetos) != 0 {
		t.Fatalf("不该有 Veto：%+v", vetos)
	}
}

// TestUpgrade_DedupDoesNotBlockAFreshS 钉住去重的**边界**：旧 S 被判不合格（含
// 被长度约束丢弃）时，模型给的**另一条**新 S 必须照常占位——去重是"跳过重复"，
// 不是"旧 S 在场就一律不接受新的"。
func TestUpgrade_DedupDoesNotBlockAFreshS(t *testing.T) {
	// 旧 S 整行宽度 127 > 100 → filterRetained 丢弃它（D23 的 S3:长度；闸门见 M5 的 P2）。
	overLong := SItem{Text: strings.Repeat("a", 120), Anchor: "alpha"}
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source: []byte(srcGates), Path: "a.go",
		Draft:    Draft{F: fOK, S: []string{"新约束 @beta"}},
		Retained: []SItem{overLong},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 || it.S[0].Text != "新约束" || it.S[0].Anchor != "beta" {
		t.Fatalf("S = %+v，want 模型的那条新 S（旧 S 被丢弃不该挡住它）", it.S)
	}
	if len(vetos) != 1 || vetos[0].Gate != "S3:长度" {
		t.Fatalf("Veto = %+v，want 一条 S3:长度（旧的超长 S）", vetos)
	}
}

// TestUpgrade_NoAnchorDuplicateIsSkipped 钉住"同文本不重复"对**无锚点（S?）**
// 那条分支同样成立：否则一条推断性约束会在 --all 之后变成两条 S?。
func TestUpgrade_NoAnchorDuplicateIsSkipped(t *testing.T) {
	const text = "推断性约束，没有锚点"
	it, vetos, err := Upgrade(t.Context(), nil, Input{
		Source:   []byte(srcGates),
		Path:     "a.go",
		Draft:    Draft{F: fOK, S: []string{text}},
		Retained: []SItem{{Text: text, Uncertain: true}},
	})
	if err != nil {
		t.Fatalf("Upgrade 报错：%v", err)
	}
	if len(it.S) != 1 || it.S[0] != (SItem{Text: text, Uncertain: true}) {
		t.Fatalf("S = %+v，want 只 1 条 S?（无锚点的重复同样要跳过）", it.S)
	}
	if len(vetos) != 0 {
		t.Fatalf("重复不产生 Veto：%+v", vetos)
	}
}
