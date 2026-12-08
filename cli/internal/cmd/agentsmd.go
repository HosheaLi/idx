package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// agentsFileName 是 agent 宿主自动注入的项目说明文件（ARCHITECTURE §2 项目根布局）。
//
// 选它的理由不是习惯：技能要"先被想到"才加载，MCP 要"先被配置"才可用，而
// AGENTS.md 是 agent 在读到任何代码之前就已经在上下文里的唯一通道。
const agentsFileName = "AGENTS.md"

// agentsMarker 是"这行指针是 idx 写的"的唯一判据。
//
// 与 pre-commit 钩子的 `# idx-managed` 同一套做法：用一行显式标记，而不是
// "内容看起来像我们的"——用户可能改过这一行的措辞（改成自己项目的说法），
// 那仍然是 idx 写的，重复 init 时不该再追加一行。
const agentsMarker = "<!-- idx-managed -->"

// agentsPointer 是 init 追加进 AGENTS.md 的**唯一一行**。
//
// 每个分句对应一个已经发生过的失败，删任何一句都请先看这里的依据：
//   - **读它用 `idx read`**：入口是 §1 的命令面。不写这句，agent 会整份通读
//     INDEX.md 或干脆不知道它存在（PRD T10 的原始症状）。
//   - **`idx sync` 花钱**：生成层调云端模型（R6）。不写这句，"让状态变绿"
//     就是一个看起来无害、实际每次几百 KB 代码外发的动作（T11）。
//   - **`M INDEX.md` 属预期**：INDEX.md 随代码入库，一次提交之后索引必然落后
//     一格（§9.1 的"提交即 STALE"）。不写这句，agent 会把这个脏状态当成自己
//     的疏漏去"清理"——`git checkout -- .` 顺手就把他人的未提交改动一起丢掉。
//
// 内容是**确定的**：没有时间戳、没有路径、没有探测结果。它随项目入库，任何
// 每次不同的字节都会变成每个仓库的常驻 diff（同 `<root>/INDEX.md` 的标记纪律）。
const agentsPointer = "> 本仓库的代码索引在 `INDEX.md`（唯一正确性来源）：读它用 `idx read <path>`" +
	"（第一行是新鲜度），路径未知就 grep；更新用 `idx sync`（花模型钱，按需）；" +
	"`git status` 里的 `M INDEX.md` 属预期，勿还原。" + agentsMarker

// ensureAgentsPointer 保证 `<root>/AGENTS.md` 里有一行 idx 指针（§2：缺失则创建、
// 存在则追加、幂等），并把做了什么报给用户。
//
// 三种情形与各自的安全性：
//   - 文件不存在 → 创建（只有这一行）
//   - 存在但没有标记 → **追加**到末尾，原有字节一个不动
//   - 已有标记 → 一个字节都不改。wording 在版本间演进时不就地更新：那要求
//     知道"哪一版是对的"，而用户可能已经把这句话改成自己项目的说法
//
// 目标位置不可写（AGENTS.md 是目录、只读）时返回错误，**不静默跳过**：
// 用户会以为指针写好了，而 agent 永远看不到入口（G5：不静默）。
func ensureAgentsPointer(root string, stdout io.Writer) error {
	path := filepath.Join(root, agentsFileName)
	old, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.WriteFile(path, []byte(agentsPointer+"\n"), 0o644); err != nil {
			return fmt.Errorf("写 %s 失败: %w", path, err)
		}
		fmt.Fprintf(stdout, "已写入 %s（一行索引指针）\n", agentsFileName)
		return nil
	case err != nil:
		return fmt.Errorf("读 %s 失败: %w", path, err)
	}

	if strings.Contains(string(old), agentsMarker) {
		fmt.Fprintf(stdout, "%s 已有 idx 指针，未改动\n", agentsFileName)
		return nil
	}
	if err := os.WriteFile(path, []byte(appendPointer(string(old))), 0o644); err != nil {
		return fmt.Errorf("写 %s 失败: %w", path, err)
	}
	fmt.Fprintf(stdout, "已向 %s 追加一行索引指针\n", agentsFileName)
	return nil
}

// appendPointer 把指针接到已有内容末尾，两侧各留一个空行——Markdown 里紧贴
// 上一段会把指针并进那个段落，注入时读起来就不再是独立的一行。
func appendPointer(old string) string {
	if strings.TrimSpace(old) == "" {
		return agentsPointer + "\n"
	}
	if !strings.HasSuffix(old, "\n") {
		old += "\n"
	}
	return old + "\n" + agentsPointer + "\n"
}
