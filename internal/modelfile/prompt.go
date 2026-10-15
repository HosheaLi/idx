package modelfile

import (
	"fmt"
	"strings"
)

// PromptVersion 是 prompt 的版本号，写进标记的 `prompt` 字段（D35）。
//
// **改了 Prompt 文本就必须同时改它**——否则 OVERDUE 判不出来，一整份用旧 prompt
// 生成的索引会被当成新的继续用。它是常量而不是配置项，理由就是这个：配置项会漂移。
const PromptVersion = "v1"

// promptBase 是 prompt v1 的**基准段**：逐字节取自实测基准脚本
// docs/research/proto/bench_cloud.py 的 `PROMPT` 常量。
//
// 为什么必须逐字节：§6 的闸门通过率（G1 2/16 不存在、G2 仅 9/16 特异、
// G3 顿号 0.0 vs 2.8）与 §12 的"禁复述"实验（相似度 0.42 → 0.14）都是在这段文本上
// 测出来的。改一个字，那些数字就不再描述当前实现。
//
// 它是**模板**：`{path}` / `{lang}` / `{content}` 与原脚本的 `.format()` 同名同位。
// 这段文本里有 ``` 围栏，所以只能用双引号字面量，不能用反引号原始字符串。
//
// 守卫：internal/modelfile/prompt_test.go 的
// TestPrompt_基准段与实测基准逐字节一致 直接从那个 .py 文件里读出来比对。
const promptBase = "为下面这个文件写索引条目。\n\n【F 职责】一句话，中文，不超过 40 字，描述它在项目里承担什么角色。\n\n【S 约束】只写这种约束：**改动时绝不能弄错、但文件里的注释没有写、光读代码也很难意识到**的隐含前提。\n- 最多 2 条，每条不超过 60 字\n- 格式：S: <约束> @<标识符>\n- @ 后面只能是一个标识符名\n- 文件注释里已经讲清楚的内容一律不要写（那是复述，没有增量价值）\n- 只靠读代码就能直接看出来的，也不要写\n- 如果确实没有这类约束，就写：S: NONE\n\n严格按下面格式输出，不要任何多余文字：\nF: <职责>\nS: <约束> @<标识符>\n\n文件路径：{path}\n```{lang}\n{content}\n```"

// promptRewriteSpec 是**固定预算重写**段（仅在 OldF != "" 时出现）。
//
// 出处：07 §6.3 的原文——"请在不超过 40 个汉字的预算内，重新表述这个文件的职责。
// 如果职责没有变化，就尽量沿用原描述；如果需要更新，请整体重写，不要在原文后面追加
// ——把非核心内容挤掉，而不是越写越长。"
//
// 一处有据的改动：原文写"40 个汉字"，这里按 §10.2 判定的"可复现的 prompt 缺陷"
// 与 D22 改成"显示宽度"。§10.2 实测两条超限的 F（RedactedTypeX 47 字、
// Provider 43 字）都是"按字符数超限"，用"汉字数"卡它们本来就是误伤。
//
// 这一段的职责是**有界性**：§6.4 的六次提交回放里，KEEP/REPLACE 判定式让 F 从 32 字
// 膨胀到 140 字（4.38×），固定预算重写是 32 → 24（0.75×）。
const promptRewriteSpec = `【重写而不是追加】请在不超过 40 个**显示宽度**的预算内，重新表述这个文件的职责。
如果职责没有变化，就尽量沿用原描述；如果需要更新，请**整体重写**，
不要在原文后面追加——把非核心内容挤掉，而不是越写越长。

当前条目里的旧职责（可能已经过时）：
%s`

// promptRetiredSpec 是**不要重复**段（仅在 RetiredText 非空时出现）。
//
// 出处：D26 的第 ③ 条与 §7.3——退役的 S 进 retired.tsv 的用途就是
// "防止模型反复重新发明同一条错约束"。没有这一段，`sync` 会一轮一轮把同一条
// 已经判为不可用的约束重新写回来。
const promptRetiredSpec = `【不要重复】下面这些约束在这个文件里写过、但锚点已经消失，已被退役。
不要再写同一条——它们已经被判为不可用：
%s`

// promptFailuresSpec 是**失败反馈**段（仅在 Failures 非空时出现，对应 attempt=2）。
//
// 出处：§6 G3 第 1 步"带失败反馈重写一次" + D22 的 F 超长反馈。
// 它和 attempt 是同一件事的两面：有反馈才重写，而**重写必须换一个缓存键**
// （§6 G3 第 1 步的 ⚠️：否则内容寻址缓存命中同一份失败产物，重写变成空操作）。
const promptFailuresSpec = `【上一次没有通过】上一次的输出没有通过机械闸门，原因如下：
%s
请针对这些原因重写，不要重复上一次的写法。`

// promptWidthSpec 是**恒有**的显示宽度定义与两条反例。
//
// 出处：§3.5 表格最后一行 + §10.2——那里判定这是"可复现的 prompt 缺陷，不是模型
// 能力问题"：上限写的是"40 字"，模型理解成"40 个字符"，中英混排时英文技术名词撑爆
// 字数（实测 47 字、43 字两条，汉字 21/22 个 + 拉丁字符 26/21 个）。
// 所以判据要显式定义成显示宽度（CJK 与全角标点算 2，其余算 1），并把两条反例原文
// 摆出来当反例——**正文已按发布纪律换成合成例子**，只保留 §10.2 实测的形态与数字。
const promptWidthSpec = `【长度怎么算】上面说的上限指的是**显示宽度**：CJK 汉字与全角标点每个算 2，其余字符每个算 1。
中英混排时英文技术名词会撑爆字符数——按显示宽度算才是公平的判据。
下面两条是实测反例（正文按发布纪律换成合成例子，只保留形态与计数）。
计数口径：只数**汉字**与**拉丁字母/数字**，空格与标点不计。
- TelemetryPipelineService.swift（54 字：汉字 25 个、拉丁字符 29 个）：
  负责采集端 WatchSession 数据通道管理、批量落盘与失败重试的协调服务（TelemetryPipeline）。
- TelemetrySnapshotTelemetrySnapshotProvider.swift（51 字：汉字 35 个、拉丁字符 16 个）：
  从本地 CacheStore 加载当日统计，计算跨天边界并生成 Widget 时间线，读取失败时回退到上一次的快照。`

// prompt 拼出一次调用的完整 user 消息。
//
// 段序 = docs/plan/M2-接口冻结.md §3.5 表格的行序：
// 基准段 → 固定预算重写（OldF 非空）→ 不要重复（RetiredText 非空）
// → 失败反馈（Failures 非空，即 attempt=2）→ 显示宽度（恒有）。
//
// 段间空一行：模型对"小标题 + 空行"的分段最稳，而这几段各自是独立指令，
// 粘在一起会被读成同一段的一部分。
func prompt(in GenInput) string {
	// 占位符替换只作用在模板上：Replacer 不会回头扫描替换进去的值，
	// 所以文件内容里出现 `{path}` 之类的字面量也不会被二次替换。
	base := strings.NewReplacer(
		"{path}", in.Path,
		"{lang}", in.Lang,
		"{content}", string(in.Content),
	).Replace(promptBase)

	var b strings.Builder
	b.WriteString(base)
	if in.OldF != "" {
		b.WriteString("\n\n")
		fmt.Fprintf(&b, promptRewriteSpec, in.OldF)
	}
	if len(in.RetiredText) > 0 {
		b.WriteString("\n\n")
		fmt.Fprintf(&b, promptRetiredSpec, bulletList(in.RetiredText))
	}
	if len(in.Failures) > 0 {
		b.WriteString("\n\n")
		fmt.Fprintf(&b, promptFailuresSpec, bulletList(in.Failures))
	}
	b.WriteString("\n\n")
	b.WriteString(promptWidthSpec)
	return b.String()
}

// bulletList 把若干条文本排成 `- ` 前缀的清单（模型对清单纯文本的遵循度最高）。
func bulletList(items []string) string {
	var b strings.Builder
	for i, s := range items {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("- ")
		b.WriteString(s)
	}
	return b.String()
}
