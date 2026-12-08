package drift

import (
	"errors"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/indexfile"
)

// Precheck 的期望值来源是**规格文本**：
//   - docs/plan/archive/M1-phase1-接口冻结.md §3.2 的「前置门文案」表（逐字节冻结）；
//   - ARCHITECTURE §9.2 的前置门表（四种不过情形与顺序）、§1.1 的 STATUS/头行模板
//     （全角括号、` | ` 分隔符）、§4.1 的 model/prompt 语义（可省略 = 该维度不参与判定）。
//
// 这些字符串是手抄的，不从实现反推——否则等于没测（TESTING §1）。

const (
	testSrcID  = "0123456789abcdef0123456789abcdef01234567"
	testCovOld = "8f4b2c1d9e0a"
	testCovNew = "1a2b3c4d5e6f"
)

// okPrecheckInput 是一份"门通过"的输入；各用例在它上面只改一个维度，
// 这样断言失败时能直接看出是哪个维度坏了。
func okPrecheckInput() PrecheckInput {
	return PrecheckInput{
		MarkerOK: true,
		Marker: indexfile.Marker{
			Version: indexfile.MarkerVersion,
			SrcKind: indexfile.KindGit,
			SrcID:   testSrcID,
			Cov:     testCovOld,
		},
		Detected:   indexfile.KindGit,
		Cov:        testCovOld,
		Verifiable: true,
	}
}

func TestPrecheck_六条文案逐字节(t *testing.T) {
	cases := []struct {
		name string
		in   PrecheckInput
		want Verdict
	}{
		{
			name: "门通过 → BreachNone / CLEAN，两路都不输出",
			in:   okPrecheckInput(),
			want: Verdict{Breach: BreachNone, Status: Clean},
		},
		{
			// §1.1 的「无法判定」分工：stdout 为空、提示写 stderr。
			// 用户唯一可做的是重建索引，所以文案只说这一件事，不夹带其它提示。
			name: "标记不存在 → 未建立索引（stderr）",
			in: PrecheckInput{
				MarkerOK:   false,
				MarkerErr:  nil,
				Detected:   indexfile.KindGit,
				Cov:        testCovOld,
				Verifiable: false, // 连标记都没有时"可不可重算"根本无从谈起
			},
			want: Verdict{Breach: BreachNotIndexed, Stderr: "未建立索引"},
		},
		{
			// 损坏的原文（JSON 解析错误）**不上屏**：用户要的是"这份索引不能用了"，
			// 把解析器内部错误打出来只会让人以为是自己改坏了哪个字节。
			// 原始 error 由调用方按需写日志。
			name: "标记损坏 → 标记损坏（stderr），错误原文不上屏",
			in: PrecheckInput{
				MarkerOK:   false,
				MarkerErr:  errors.New("解析 idx-state 标记失败: unexpected end of JSON input"),
				Detected:   indexfile.KindGit,
				Cov:        testCovOld,
				Verifiable: true,
			},
			want: Verdict{Breach: BreachCorrupt, Stderr: "标记损坏"},
		},
		{
			name: "backend 不符：索引 git / 现场 dir",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Detected = indexfile.KindDir
				return in
			}(),
			want: Verdict{
				Breach: BreachBackendMismatch,
				Stderr: "backend 不符：索引为 git，现场探测为 dir",
			},
		},
		{
			name: "backend 不符：索引 svn / 现场 git",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.SrcKind = indexfile.KindSVN
				return in
			}(),
			want: Verdict{
				Breach: BreachBackendMismatch,
				Stderr: "backend 不符：索引为 svn，现场探测为 git",
			},
		},
		{
			// OVERDUE 走 **stdout 一行**（§1.1 头行模板 + 决策 D3），
			// 这样 E2E 才能用 `^(CLEAN|STALE|UNVERIFIABLE|OVERDUE)` 断言第一行。
			name: "cov 不符 → OVERDUE 覆盖规则已变更（stdout 一行，逐字节）",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Cov = testCovNew
				return in
			}(),
			want: Verdict{
				Breach: BreachOverdue,
				Status: Overdue,
				Line:   "OVERDUE 覆盖规则已变更（标记 8f4b2c1d9e0a，当前 1a2b3c4d5e6f） | 运行 idx build 重建索引",
			},
		},
		{
			// 口径：cov 与 model 同属「整份索引的断言基础」，
			// 但 cov 一变，MISSING/ORPHAN/EXCLUDED 的判定基础整体改变（§2.2），
			// 所以先报 cov——先修规则，再谈模型。
			name: "cov 与 model 同时不符 → 优先报覆盖规则已变更",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.Model = "deepseek-flash"
				in.Cov = testCovNew
				in.Model = "local-qwen3"
				return in
			}(),
			want: Verdict{
				Breach: BreachOverdue,
				Status: Overdue,
				Line:   "OVERDUE 覆盖规则已变更（标记 8f4b2c1d9e0a，当前 1a2b3c4d5e6f） | 运行 idx build 重建索引",
			},
		},
		{
			name: "model 不符 → OVERDUE 模型已变更（stdout 一行，逐字节）",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.Model = "deepseek-flash"
				in.Model = "local-qwen3"
				return in
			}(),
			want: Verdict{
				Breach: BreachOverdue,
				Status: Overdue,
				Line:   "OVERDUE 模型已变更（标记 deepseek-flash，当前 local-qwen3） | 运行 idx build 重建索引",
			},
		},
		{
			// §1.1 的 `<什么变了>` 只有两种取值，model 与 prompt 合起来是一个「模型」维度
			// （`模型已变更`），冻结文案里只有一行模板。prompt 单独变化时占位符取
			// **真正变了的那个字段**的值：模板若一律填 model，就会出现
			// `标记 m，当前 m` 这种自相矛盾、对读者毫无信息量的一行——那正是本项目
			// 反复防的"静默挂错"（§4.1.1 的兜底规则是同一个判据：宁可露出异常，不许挂错）。
			name: "prompt 单独不符 → 同一行模板（模型维度）",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.Model = "deepseek-flash"
				in.Marker.Prompt = "v1"
				in.Model = "deepseek-flash"
				in.Prompt = "v2"
				return in
			}(),
			want: Verdict{
				Breach: BreachOverdue,
				Status: Overdue,
				Line:   "OVERDUE 模型已变更（标记 v1，当前 v2） | 运行 idx build 重建索引",
			},
		},
		{
			// §4.1：`model`/`prompt` 可省略——省略 = 这份索引不是模型生成的。
			// 标记里非空而当前配置为空时**同样不判定**：空值表示"没有可比的新值"，
			// 不表示"值变成了空"。把它当变更报出去，每台没配模型的机器都会看到 OVERDUE。
			name: "标记有 model、当前配置为空 → 该维度不参与判定",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.Model = "deepseek-flash"
				in.Model = ""
				return in
			}(),
			want: Verdict{Breach: BreachNone, Status: Clean},
		},
		{
			name: "标记有 prompt、当前配置为空 → 该维度不参与判定",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.Prompt = "v1"
				in.Prompt = ""
				return in
			}(),
			want: Verdict{Breach: BreachNone, Status: Clean},
		},
		{
			// M1 就是这一支：标记里没有 model/prompt，当前配置也没配。
			name: "标记没有 model、当前配置有值 → 不判定（没有可比的旧值）",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.Model = ""
				in.Model = "local-qwen3"
				return in
			}(),
			want: Verdict{Breach: BreachNone, Status: Clean},
		},
		{
			name: "model 与 prompt 都一样 → 不判定",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Marker.Model = "deepseek-flash"
				in.Marker.Prompt = "v2"
				in.Model = "deepseek-flash"
				in.Prompt = "v2"
				return in
			}(),
			want: Verdict{Breach: BreachNone, Status: Clean},
		},
		{
			// TESTING §5 切片 5 场景 6：verifiable=false 不能崩溃、也不能谎报 CLEAN。
			// src_id 在头行里输出**完整值**（§1.1）——读取方据此自己复核，
			// 截断等于把这条能力削掉。
			name: "src_id 不可重算 → UNVERIFIABLE（stdout 一行，src_id 不截断）",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Verifiable = false
				return in
			}(),
			want: Verdict{
				Breach: BreachUnverifiable,
				Status: Unverifiable,
				Line:   "UNVERIFIABLE src_id 0123456789abcdef0123456789abcdef01234567 无法在本副本上重算 | 运行 idx build 重建索引",
			},
		},
		{
			name: "标记损坏优先于不可重算（先判有没有可断言的东西）",
			in: PrecheckInput{
				MarkerOK:   false,
				MarkerErr:  errors.New("标记版本 3 无法识别"),
				Detected:   indexfile.KindGit,
				Cov:        testCovOld,
				Verifiable: false,
			},
			want: Verdict{Breach: BreachCorrupt, Stderr: "标记损坏"},
		},
		{
			name: "未建立索引优先于不可重算",
			in: PrecheckInput{
				MarkerOK:   false,
				MarkerErr:  nil,
				Detected:   indexfile.KindDir,
				Cov:        "ffffffffffff",
				Verifiable: false,
			},
			want: Verdict{Breach: BreachNotIndexed, Stderr: "未建立索引"},
		},
		{
			// §9.2 前置门表的顺序：标记损坏 → backend 不符 → cov/model → src_id 重算。
			// 表序不是排版，它决定了"哪个结论先说出来"：不可重算的修法与 cov 不符
			// 是同一个动作（重建索引），先说 cov 能让用户知道是规则变了。
			name: "cov 不符优先于不可重算（§9.2 表序）",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Cov = testCovNew
				in.Verifiable = false
				return in
			}(),
			want: Verdict{
				Breach: BreachOverdue,
				Status: Overdue,
				Line:   "OVERDUE 覆盖规则已变更（标记 8f4b2c1d9e0a，当前 1a2b3c4d5e6f） | 运行 idx build 重建索引",
			},
		},
		{
			name: "backend 不符优先于 cov 不符（§9.2 表序）",
			in: func() PrecheckInput {
				in := okPrecheckInput()
				in.Detected = indexfile.KindDir
				in.Cov = testCovNew
				return in
			}(),
			want: Verdict{
				Breach: BreachBackendMismatch,
				Stderr: "backend 不符：索引为 git，现场探测为 dir",
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Precheck(c.in)
			if got != c.want {
				t.Errorf("Precheck 结果不符:\n 得到 %+v\n 期望 %+v", got, c.want)
			}
		})
	}
}

// TestPrecheck_stdout与stderr分工 把 §1.1 那条可断言的规则钉住：
// **stdout 非空时，第一行必然匹配 `^(CLEAN|STALE|UNVERIFIABLE|OVERDUE)`**。
// 于是：OVERDUE / UNVERIFIABLE 只能走 Line；其余三种只能走 Stderr；
// 门通过时两路都空。把提示混进 stdout，E2E 就没法这么断言了。
func TestPrecheck_stdout与stderr分工(t *testing.T) {
	cases := []struct {
		name string
		in   PrecheckInput
	}{
		{"门通过", okPrecheckInput()},
		{"未建立索引", PrecheckInput{Detected: indexfile.KindGit, Cov: testCovOld}},
		{"标记损坏", PrecheckInput{MarkerErr: errors.New("坏"), Detected: indexfile.KindGit, Cov: testCovOld}},
		{"backend 不符", func() PrecheckInput { in := okPrecheckInput(); in.Detected = indexfile.KindSVN; return in }()},
		{"cov 不符", func() PrecheckInput { in := okPrecheckInput(); in.Cov = testCovNew; return in }()},
		{"不可重算", func() PrecheckInput { in := okPrecheckInput(); in.Verifiable = false; return in }()},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Precheck(c.in)
			switch got.Breach {
			case BreachOverdue, BreachUnverifiable:
				if got.Line == "" {
					t.Errorf("breach %v 必须打到 stdout（Line 非空）：%+v", got.Breach, got)
				}
				if got.Stderr != "" {
					t.Errorf("breach %v 不该同时写 stderr：%+v", got.Breach, got)
				}
				if !strings.HasPrefix(got.Line, string(got.Status)+" ") {
					t.Errorf("stdout 首行必须以 STATUS 开头（§1.1 头行模板），得到 %q", got.Line)
				}
				if got.Status != Overdue && got.Status != Unverifiable {
					t.Errorf("stdout 分支的 Status 只能是 OVERDUE / UNVERIFIABLE，得到 %q", got.Status)
				}
			case BreachNotIndexed, BreachCorrupt, BreachBackendMismatch:
				if got.Stderr == "" {
					t.Errorf("breach %v 必须打到 stderr：%+v", got.Breach, got)
				}
				if got.Line != "" {
					t.Errorf("breach %v 必须保持 stdout 为空：%+v", got.Breach, got)
				}
				if got.Status != "" {
					t.Errorf("该分支不产出 STATUS（CLI 不打印头行），得到 %q", got.Status)
				}
			case BreachNone:
				if got.Line != "" || got.Stderr != "" {
					t.Errorf("门通过时两路都该为空：%+v", got)
				}
				if got.Status != Clean {
					t.Errorf("门通过的 Status 必须是 CLEAN，得到 %q", got.Status)
				}
			default:
				t.Fatalf("未知 Breach：%v", got.Breach)
			}
		})
	}
}

// TestPrecheck_文案用全角括号与半角竖线 钉住两处最容易在重构里被"顺手改成半角"的字节。
// 括号必须是全角：路径里可能出现半角括号，用全角才不会歧义（§1.1）。
// 分隔符必须是 ` | `（前后各一个半角空格）。
func TestPrecheck_文案用全角括号与半角竖线(t *testing.T) {
	lines := []string{
		func() string { in := okPrecheckInput(); in.Cov = testCovNew; return Precheck(in).Line }(),
		func() string {
			in := okPrecheckInput()
			in.Marker.Model, in.Model = "deepseek-flash", "local-qwen3"
			return Precheck(in).Line
		}(),
		func() string { in := okPrecheckInput(); in.Verifiable = false; return Precheck(in).Line }(),
	}

	for _, line := range lines {
		if strings.ContainsAny(line, "()") {
			t.Errorf("文案里的括号必须是全角（）：%q", line)
		}
		if !strings.Contains(line, " | 运行 idx build 重建索引") {
			t.Errorf("必须以 ` | 运行 idx build 重建索引` 结尾：%q", line)
		}
		if !strings.HasSuffix(line, "运行 idx build 重建索引") {
			t.Errorf("重建索引提示必须在行尾：%q", line)
		}
	}
}

// TestBreach常量互异 钉住零值语义：BreachNone 必须是零值（门通过 = 零值 Verdict），
// 其余取值互不相同（否则 switch 分支会互相遮蔽）。
func TestBreach常量互异(t *testing.T) {
	if BreachNone != 0 {
		t.Errorf("BreachNone 必须是零值，得到 %d", BreachNone)
	}
	named := []struct {
		name string
		b    Breach
	}{
		{"BreachNone", BreachNone},
		{"BreachNotIndexed", BreachNotIndexed},
		{"BreachCorrupt", BreachCorrupt},
		{"BreachBackendMismatch", BreachBackendMismatch},
		{"BreachOverdue", BreachOverdue},
		{"BreachUnverifiable", BreachUnverifiable},
	}
	seen := map[Breach]string{}
	for _, n := range named {
		if prev, ok := seen[n.b]; ok {
			t.Errorf("Breach 取值重复：%s 与 %s 相同（%d）", prev, n.name, n.b)
		}
		seen[n.b] = n.name
	}
}
