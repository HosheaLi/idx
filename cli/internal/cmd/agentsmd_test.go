package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件钉住 `idx init` 写进 `<root>/AGENTS.md` 的那一行指针（ARCHITECTURE §2
// 项目根布局：一行指针，缺失则创建、存在则追加、幂等）。
//
// 为什么是 AGENTS.md 而不是别的通道：agent 宿主只自动注入这个文件，技能与 MCP
// 都要"先知道要读"才生效，而这一行恰好在 agent 看到任何代码之前就在上下文里。
//
// 期望值来源：
//   - 内容承载三件事，各自对应一个已发生的失败：读索引的入口（而不是让 agent
//     通读 INDEX.md）、生成层花钱（`idx sync` 不能因为"想变绿"就跑）、
//     `M INDEX.md` 属预期（否则 agent 会把它当自己的改动去还原）
//   - 幂等判据是标记行（同 `# idx-managed` 的做法），不是"内容看起来像我们的"

// TestInit_AgentsPointerCreated 钉住"没有 AGENTS.md → 创建，且只有那一行"。
func TestInit_AgentsPointerCreated(t *testing.T) {
	for _, kind := range []string{"git", "dir"} {
		t.Run(kind, func(t *testing.T) {
			root := initRepo(t, kind)
			code, stdout, stderr := runInitIn(t, root)
			if code != exitOK {
				t.Fatalf("exit = %d，want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			got := readAgents(t, root)
			if strings.Count(got, agentsMarker) != 1 {
				t.Fatalf("AGENTS.md 里 idx 标记应恰好 1 个，实际：\n%s", got)
			}
			for _, want := range []string{"INDEX.md", "idx read", "idx sync", "M INDEX.md"} {
				if !strings.Contains(got, want) {
					t.Fatalf("AGENTS.md 缺少 %q：\n%s", want, got)
				}
			}
			if !strings.Contains(stdout, agentsFileName) {
				t.Fatalf("stdout 应提到写了什么：%q", stdout)
			}
			if stderr != "" {
				t.Fatalf("成功路径不该有 stderr：%q", stderr)
			}
		})
	}
}

// TestInit_AgentsPointerAppended 钉住"已有 AGENTS.md → 追加，且原字节一个不动"。
//
// 用户手写的 AGENTS.md 是项目的说明书；init 只允许在末尾加，任何改写都是
// 不可逆的破坏（同一类判据见 init.go 对用户 pre-commit 钩子的拒绝覆盖）。
func TestInit_AgentsPointerAppended(t *testing.T) {
	root := initRepo(t, "git")
	orig := "# 我的项目\n\n- 提交前跑 make test\n- 注释写中文"
	path := filepath.Join(root, agentsFileName)
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := runInitIn(t, root)
	if code != exitOK {
		t.Fatalf("exit = %d，want 0\nstderr: %s", code, stderr)
	}
	got := readAgents(t, root)
	if !strings.HasPrefix(got, orig+"\n") {
		t.Fatalf("原有内容必须逐字节保留在前面，实际：\n%q", got)
	}
	if !strings.HasSuffix(got, agentsPointer+"\n") {
		t.Fatalf("指针应在文件末尾，实际：\n%q", got)
	}
}

// TestInit_AgentsPointerIdempotent 钉住"重复 init 不改字节"。
//
// 两次的字节必须完全相同：一旦带时间戳（或"最近更新于…"），每次 init 都会
// 产生一个 diff，而 AGENTS.md 是入库文件——无限提交循环。
func TestInit_AgentsPointerIdempotent(t *testing.T) {
	root := initRepo(t, "git")
	if code, _, stderr := runInitIn(t, root); code != exitOK {
		t.Fatalf("第一次 init exit = %d\nstderr: %s", code, stderr)
	}
	first := readAgents(t, root)

	code, stdout, stderr := runInitIn(t, root)
	if code != exitOK {
		t.Fatalf("第二次 init exit = %d\nstderr: %s", code, stderr)
	}
	if second := readAgents(t, root); second != first {
		t.Fatalf("第二次 init 改了字节：\n第一次：%q\n第二次：%q", first, second)
	}
	if !strings.Contains(stdout, "未改动") {
		t.Fatalf("幂等路径应报未改动：%q", stdout)
	}
}

// TestInit_AgentsPointerOff 钉住 `--agents=off`：一个字节都不写。
func TestInit_AgentsPointerOff(t *testing.T) {
	root := initRepo(t, "git")
	code, stdout, stderr := runInitIn(t, root, "--agents=off")
	if code != exitOK {
		t.Fatalf("exit = %d，want 0\nstderr: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(root, agentsFileName)); !os.IsNotExist(err) {
		t.Fatalf("--agents=off 不该创建 %s（stat err = %v）", agentsFileName, err)
	}
	if !strings.Contains(stdout, "--agents=off") {
		t.Fatalf("stdout 应说明跳过了什么：%q", stdout)
	}
}

// TestInit_AgentsPointerBadTarget 钉住"目标位置不可写 → exit 2，且不吞错"。
//
// AGENTS.md 是个目录（或只读）时，静默跳过会让用户以为指针写好了，
// 而 agent 永远看不到入口——这正是 G5（不静默）拒绝的那类失败。
func TestInit_AgentsPointerBadTarget(t *testing.T) {
	root := initRepo(t, "git")
	if err := os.Mkdir(filepath.Join(root, agentsFileName), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runInitIn(t, root)
	if code != exitUnknown {
		t.Fatalf("exit = %d，want %d", code, exitUnknown)
	}
	if !strings.Contains(stderr, agentsFileName) {
		t.Fatalf("stderr 应指出是哪个文件：%q", stderr)
	}
}

// TestInit_AgentsPointerDeterministic 钉住"不同仓库上写出的字节一致"。
//
// 它排除的是"内容里混进了路径 / 时间 / 探测结果"这类隐性变化：
// 那会让同一版本的 init 在不同机器上写出不同文件，而它是入库的。
func TestInit_AgentsPointerDeterministic(t *testing.T) {
	a, b := initRepo(t, "git"), initRepo(t, "dir")
	if code, _, stderr := runInitIn(t, a); code != exitOK {
		t.Fatalf("init a exit = %d\nstderr: %s", code, stderr)
	}
	if code, _, stderr := runInitIn(t, b); code != exitOK {
		t.Fatalf("init b exit = %d\nstderr: %s", code, stderr)
	}
	if readAgents(t, a) != readAgents(t, b) {
		t.Fatalf("两个仓库上写出的 AGENTS.md 不同：\n%q\n%q", readAgents(t, a), readAgents(t, b))
	}
}

func readAgents(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, agentsFileName))
	if err != nil {
		t.Fatalf("读 %s: %v", agentsFileName, err)
	}
	return string(data)
}
