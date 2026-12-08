package localcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件钉住 `RemoveRepos`：从本机配置里**原位**删除 `[[repo]]` 段，其余字节不动。
//
// 期望值全部是手写的字面量（TESTING §1：期望值必须来自独立事实源）。
// 判据有三条，一条都不能松：
//   - 被删段之外的字节逐字不变（注释、段顺序、其他 `[[repo]]`）
//   - 紧贴段头的注释跟着走，紧贴下一段头的注释留下（否则输出会"张冠李戴"）
//   - 删空后剩下的文件仍然是合法配置（Load 能读回）

func readConfig(t *testing.T, cfgRoot string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(cfgRoot, subdir, fileName))
	if err != nil {
		t.Fatalf("读回配置失败: %v", err)
	}
	return string(data)
}

// TestRemoveRepos_Middle 删除中间一条：前后的段、注释、其他仓库逐字保留。
func TestRemoveRepos_Middle(t *testing.T) {
	root := withConfig(t, `# 本机配置
[model]
name = "m"

# 仓库 A
[[repo]]
path = "/a"
name = "a"

[[repo]]
path = "/b"

[cache]
dir = "~/.cache/idx"
`)

	removed, err := RemoveRepos([]int{0})
	if err != nil {
		t.Fatalf("RemoveRepos: %v", err)
	}
	if len(removed) != 1 || removed[0].Path != "/a" || removed[0].Name != "a" {
		t.Fatalf("removed = %+v，期望只有 /a（name=a）", removed)
	}

	want := `# 本机配置
[model]
name = "m"

[[repo]]
path = "/b"

[cache]
dir = "~/.cache/idx"
`
	if got := readConfig(t, root); got != want {
		t.Errorf("删除中间的仓库后配置不对。\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestRemoveRepos_FirstSection 第一条仓库段在文件开头：删完不许留下开头的空行。
func TestRemoveRepos_FirstSection(t *testing.T) {
	root := withConfig(t, `[[repo]]
path = "/a"

[[repo]]
path = "/b"
`)

	if _, err := RemoveRepos([]int{0}); err != nil {
		t.Fatalf("RemoveRepos: %v", err)
	}
	want := `[[repo]]
path = "/b"
`
	if got := readConfig(t, root); got != want {
		t.Errorf("删除首段后配置不对。\n--- got ---\n%q\n--- want ---\n%q", got, want)
	}
}

// TestRemoveRepos_All 删光全部仓库：其他段照旧，Load 仍能读回。
func TestRemoveRepos_All(t *testing.T) {
	root := withConfig(t, `[model]
name = "m"

[[repo]]
path = "/a"

[[repo]]
path = "/b"
`)

	removed, err := RemoveRepos([]int{0, 1})
	if err != nil {
		t.Fatalf("RemoveRepos: %v", err)
	}
	if len(removed) != 2 {
		t.Fatalf("removed = %+v，期望 2 条", removed)
	}
	want := `[model]
name = "m"
`
	if got := readConfig(t, root); got != want {
		t.Errorf("删光仓库后配置不对。\n--- got ---\n%q\n--- want ---\n%q", got, want)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("删空仓库后 Load 不应报错: %v", err)
	}
	if len(cfg.Repos) != 0 {
		t.Errorf("删空后 Load 仍读到 %d 个仓库", len(cfg.Repos))
	}
	if cfg.Model.Name != "m" {
		t.Errorf("[model] 段被波及：name = %q", cfg.Model.Name)
	}
}

// TestRemoveRepos_KeepsCommentsOfNeighbour 紧贴下一段头的注释必须留下。
func TestRemoveRepos_KeepsCommentsOfNeighbour(t *testing.T) {
	root := withConfig(t, `[[repo]]
path = "/a"
# 这是 B 的说明
[[repo]]
path = "/b"
`)

	if _, err := RemoveRepos([]int{0}); err != nil {
		t.Fatalf("RemoveRepos: %v", err)
	}
	want := `# 这是 B 的说明
[[repo]]
path = "/b"
`
	if got := readConfig(t, root); got != want {
		t.Errorf("紧贴下一段头的注释被误删或错位。\n--- got ---\n%q\n--- want ---\n%q", got, want)
	}
}

// TestRemoveRepos_CRLF 剩余行保持 CRLF（只删行，不重写标点）。
func TestRemoveRepos_CRLF(t *testing.T) {
	root := withConfig(t, "# 头\r\n[model]\r\nname = \"m\"\r\n\r\n[[repo]]\r\npath = \"/a\"\r\n\r\n[[repo]]\r\npath = \"/b\"\r\n")
	if _, err := RemoveRepos([]int{0}); err != nil {
		t.Fatalf("RemoveRepos: %v", err)
	}
	want := "# 头\r\n[model]\r\nname = \"m\"\r\n\r\n[[repo]]\r\npath = \"/b\"\r\n"
	if got := readConfig(t, root); got != want {
		t.Errorf("CRLF 文件删除后字节不对。\n--- got ---\n%q\n--- want ---\n%q", got, want)
	}
}

// TestRemoveRepos_InvalidIndex 越界下标必须报错，且一个字节都不写。
func TestRemoveRepos_InvalidIndex(t *testing.T) {
	root := withConfig(t, "[[repo]]\npath = \"/a\"\n")
	before := readConfig(t, root)

	for _, bad := range [][]int{{1}, {-1}, {0, 5}} {
		if _, err := RemoveRepos(bad); err == nil {
			t.Errorf("RemoveRepos(%v) = nil error，期望越界错误", bad)
		}
	}
	if got := readConfig(t, root); got != before {
		t.Errorf("越界失败后配置被改动：\n%q", got)
	}
}

// TestRemoveRepos_MissingFile 没有配置文件时明确报错，不静默成功。
func TestRemoveRepos_MissingFile(t *testing.T) {
	emptyConfigDir(t)
	if _, err := RemoveRepos([]int{0}); err == nil {
		t.Fatal("配置文件不存在时 RemoveRepos 应报错（不能假装删掉了）")
	}
}

// TestRemoveRepoBlocks_Dedupes 同一个下标给两次只删一次。
func TestRemoveRepoBlocks_Dedupes(t *testing.T) {
	in := "[[repo]]\npath = \"/a\"\n\n[[repo]]\npath = \"/b\"\n"
	got, err := removeRepoBlocks(in, []int{0, 0})
	if err != nil {
		t.Fatalf("removeRepoBlocks: %v", err)
	}
	want := "[[repo]]\npath = \"/b\"\n"
	if got != want {
		t.Errorf("重复下标处理不对：got %q, want %q", got, want)
	}
}

// TestRemoveRepoBlocks_NoTrailingNewline 文件末尾没有换行时不要把最后一行吞掉。
func TestRemoveRepoBlocks_NoTrailingNewline(t *testing.T) {
	in := "[model]\nname = \"m\"\n\n[[repo]]\npath = \"/a\""
	got, err := removeRepoBlocks(in, []int{0})
	if err != nil {
		t.Fatalf("removeRepoBlocks: %v", err)
	}
	want := "[model]\nname = \"m\"\n"
	if strings.TrimRight(got, "\n") != strings.TrimRight(want, "\n") {
		t.Errorf("末尾无换行时结果不对：got %q, want %q", got, want)
	}
	if strings.Contains(got, "/a") {
		t.Errorf("被删仓库还留在结果里：%q", got)
	}
}
