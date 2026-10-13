package cmd

import (
	"context"
	"fmt"
	"io"

	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/source"
)

// runVerify 实现 `idx verify` —— pre-commit 门禁（ARCHITECTURE §1、PRD R8）。
//
// 它与 status 是**两个谓词**：verify 只用覆盖谓词（提交↔提交，不碰工作区）。
// 用工作区谓词会死锁：pre-commit 时工作区必然领先 src_id，而 sync 只能索引
// 已存在的提交 → 谓词永远非空 → 用户唯一出路是 `--no-verify`（§3.4）。
//
// **只有 exit 1 阻断提交。** exit 2（无法判定）与 exit 3（生成失败）只警告：
// 一个没有 in-band 出路的环境问题不能拦住提交——`git commit --amend` 之后
// src_id 变孤儿就是这种情形，用户不该因此再也提交不了（R8）。
func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("verify", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	quiet := fs.Bool("quiet", false, "不输出正文（exit code 不变）")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "verify 不接受位置参数\n")
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		// 装配失败是环境问题 → exit 2，钩子放行。
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	say := func(format string, a ...any) {
		if !*quiet {
			fmt.Fprintf(stdout, format, a...)
		}
	}

	switch p.verdict.Breach {
	case drift.BreachNone:
	case drift.BreachNotIndexed:
		// PRD §8：INDEX.md 不存在 → 放行。否则"没配 key / 离线"的新用户永远无法提交。
		say("未建立索引：跳过门禁校验（运行 idx build 建立索引）\n")
		return exitOK
	case drift.BreachOverdue, drift.BreachUnverifiable:
		fmt.Fprintln(stderr, p.verdict.Line)
		return exitUnknown
	default:
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitUnknown
	}

	// covered 是覆盖集合**在当前状态**上的求值结果，它是谓词本身的一部分：
	// 缺了它就变成"提交里任何一个字节变了都算陈旧"，改一个 PNG 也会阻断提交（R10）。
	//
	// 用 snapshotCoverage 而不是 snapshot：门禁只要覆盖集合，提交级的 Identify/diff
	// 是白花钱——verify 的单项成本（9.4ms）是它能进 pre-commit 的全部理由。
	s, err := p.snapshotCoverage(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if len(s.covered) == 0 {
		fmt.Fprintln(stderr, "覆盖集合为空，无法判定")
		return exitUnknown
	}

	// Baselines 对 git 的 CoveredBy 用不上（它是提交↔提交比对），但传进去是免费的，
	// 且对 dir 是必需的——那里没有提交，谓词退化为"集合内摘要是否都没变"。
	_, baselines := p.resolveEntries(s.covered)
	idx := source.Indexed{Kind: p.kind, ID: p.marker.SrcID, Baselines: baselines}
	ok, err := p.src.CoveredBy(ctx, idx, s.covered)
	if err != nil {
		// 环境问题（src_id 缺失、git 挂了）→ exit 2，放行。
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if ok {
		return exitOK
	}

	head, err := p.src.Identify(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	say("索引未覆盖到 %s（%s → %s）\n", p.stateWord(), p.marker.SrcID, head)
	fmt.Fprintln(stderr, "运行 idx sync 更新索引，或 idx build 全量重建")
	return exitDrift
}
