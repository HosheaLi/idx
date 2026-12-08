package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件钉住 `idx repos rm <name|path>... [--keep-state]`。
//
// 期望值来源：
//   - 命令语义与"三样都不碰"（INDEX.md / .idx.toml / 钩子；全局缓存）—— ARCHITECTURE §1、§2.1
//   - 仓库清单的匹配语义（name 可选、缺省取目录基名）—— §2.2 的 `[[repo]]`
//   - exit code 约定（0 正常 / 2 无法判定）—— PRD §8

func runReposCmd(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runRepos(args, &out, &errb)
	return code, out.String(), errb.String()
}

// writeRepoConfig 直接写配置文本（本文件的用例要断言"其余字节不变"，
// 不能用只拼 [[repo]] 的 writeConfig）。
func writeRepoConfig(t *testing.T, cfgDir, body string) string {
	t.Helper()
	dir := filepath.Join(cfgDir, "idx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", path, err)
	}
	return string(data)
}

// seedStateDir 造一个"跑过 build/sync"的状态目录。
func seedStateDir(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, ".git", "idx")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stat.tsv"), []byte("x\t1\t2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestReposRm_ByName 按 name 删除：清单其余字节不动、状态目录删除、另一个仓库不受影响。
func TestReposRm_ByName(t *testing.T) {
	f := newRepoFixture(t)
	a := f.project("git")
	b := f.project("git")
	stateA := seedStateDir(t, a)
	stateB := seedStateDir(t, b)

	cfgPath := writeRepoConfig(t, f.cfgDir, `[model]
name = "m"

# A 的说明
[[repo]]
path = "`+a+`"
name = "A"

[[repo]]
path = "`+b+`"
`)
	// INDEX.md 属于项目，删除清单时必须一个字节都不动。
	indexPath := filepath.Join(a, indexFileName)
	if err := os.WriteFile(indexPath, []byte("# 代码索引\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runReposCmd(t, "rm", "A")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	wantCfg := `[model]
name = "m"

[[repo]]
path = "` + b + `"
`
	if got := readText(t, cfgPath); got != wantCfg {
		t.Errorf("配置不对。\n--- got ---\n%s\n--- want ---\n%s", got, wantCfg)
	}
	if _, err := os.Stat(stateA); !os.IsNotExist(err) {
		t.Errorf("%s 的状态目录应被删除（err = %v）", a, err)
	}
	if _, err := os.Stat(stateB); err != nil {
		t.Errorf("另一个仓库的状态目录不该被删：%v", err)
	}
	if got := readText(t, indexPath); got != "# 代码索引\n" {
		t.Errorf("INDEX.md 被改动了：%q", got)
	}
	if !strings.Contains(out, "已移除 A（"+a+"）") {
		t.Errorf("stdout 缺少移除行：\n%s", out)
	}
	if !strings.Contains(out, "已删除本地状态 "+stateA) {
		t.Errorf("stdout 缺少状态删除行：\n%s", out)
	}
	if !strings.Contains(out, "内容寻址缓存跨仓库共享") {
		t.Errorf("stdout 应说明全局缓存未删除：\n%s", out)
	}
}

// TestReposRm_ByPathAndKeepState 按完整路径删除 + `--keep-state` 保留状态。
func TestReposRm_ByPathAndKeepState(t *testing.T) {
	f := newRepoFixture(t)
	a := f.project("dir") // dir backend：状态目录是 <root>/.idx
	stateA := filepath.Join(a, ".idx")
	if err := os.MkdirAll(stateA, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRepoConfig(t, f.cfgDir, "[[repo]]\npath = \""+a+"\"\nname = \"A\"\n")

	code, out, errOut := runReposCmd(t, "rm", "--keep-state", a)
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if _, err := os.Stat(stateA); err != nil {
		t.Errorf("--keep-state 下状态目录应保留：%v", err)
	}
	if !strings.Contains(out, "已保留本地状态（--keep-state）") {
		t.Errorf("stdout 应说明状态被保留：\n%s", out)
	}
	if cfg := readText(t, filepath.Join(f.cfgDir, "idx", "config.toml")); strings.Contains(cfg, a) {
		t.Errorf("配置里仍有被删仓库：\n%s", cfg)
	}
}

// TestReposRm_MultipleTargets 一次删多个：名字与路径混用。
func TestReposRm_MultipleTargets(t *testing.T) {
	f := newRepoFixture(t)
	a := f.project("git")
	b := f.project("git")
	writeRepoConfig(t, f.cfgDir, `[model]
name = "m"

[[repo]]
path = "`+a+`"
name = "A"

[[repo]]
path = "`+b+`"
`)
	code, out, errOut := runReposCmd(t, "rm", "A", b)
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if cfg := readText(t, filepath.Join(f.cfgDir, "idx", "config.toml")); cfg != "[model]\nname = \"m\"\n" {
		t.Errorf("两条都删除后配置不对：\n%s", cfg)
	}
	if n := strings.Count(out, "已移除 "); n != 2 {
		t.Errorf("应逐条报告 2 个移除行，实际 %d：\n%s", n, out)
	}
}

// TestReposRm_AmbiguousName 同名不同路径：不猜，exit 2，配置不动。
func TestReposRm_AmbiguousName(t *testing.T) {
	f := newRepoFixture(t)
	base := t.TempDir()
	var paths []string
	for _, sub := range []string{"a", "b"} {
		dir := filepath.Join(base, sub, "proj")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		runGitIn(t, dir, "init", "--quiet", "-b", "main")
		paths = append(paths, dir)
	}
	cfgPath := writeRepoConfig(t, f.cfgDir, `[[repo]]
path = "`+paths[0]+`"

[[repo]]
path = "`+paths[1]+`"
`)
	before := readText(t, cfgPath)

	code, _, errOut := runReposCmd(t, "rm", "proj")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2（歧义不猜）", code)
	}
	if !strings.Contains(errOut, "无法确定删哪个") || !strings.Contains(errOut, "完整路径") {
		t.Errorf("stderr 应指出歧义并引导用完整路径：\n%s", errOut)
	}
	if got := readText(t, cfgPath); got != before {
		t.Errorf("歧义失败后配置被改动：\n%s", got)
	}
}

// TestReposRm_NotFound 目标不存在：exit 2，配置不动，并列出可选仓库。
func TestReposRm_NotFound(t *testing.T) {
	f := newRepoFixture(t)
	a := f.project("git")
	cfgPath := writeRepoConfig(t, f.cfgDir, "[[repo]]\npath = \""+a+"\"\n")
	before := readText(t, cfgPath)

	code, _, errOut := runReposCmd(t, "rm", "nope")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 2", code)
	}
	if !strings.Contains(errOut, "仓库清单里没有 \"nope\"") {
		t.Errorf("stderr 未指出未找到：\n%s", errOut)
	}
	if !strings.Contains(errOut, a) {
		t.Errorf("stderr 应列出可选仓库：\n%s", errOut)
	}
	if got := readText(t, cfgPath); got != before {
		t.Errorf("未找到时配置被改动：\n%s", got)
	}
}

// TestReposRm_MissingPathStillRemovable 仓库目录已经不在了：清单仍能删，状态清理跳过。
func TestReposRm_MissingPathStillRemovable(t *testing.T) {
	f := newRepoFixture(t)
	gone := filepath.Join(t.TempDir(), "gone")
	cfgPath := writeRepoConfig(t, f.cfgDir, "[[repo]]\npath = \""+gone+"\"\n")

	code, out, errOut := runReposCmd(t, "rm", gone)
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（目录不在了不是错误）\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "路径不存在，跳过本地状态清理") {
		t.Errorf("stdout 应说明跳过了状态清理：\n%s", out)
	}
	if cfg := readText(t, cfgPath); cfg != "" {
		t.Errorf("配置应被清空，实际：%q", cfg)
	}
}

// TestReposRm_Usage 没有位置参数 / 清单为空：exit 2，不写盘。
func TestReposRm_Usage(t *testing.T) {
	f := newRepoFixture(t)
	writeRepoConfig(t, f.cfgDir, "")
	if code, _, _ := runReposCmd(t, "rm"); code != exitUnknown {
		t.Errorf("无参数 exit = %d，期望 2", code)
	}

	// 空清单：即便给了目标也明确失败（"删不了"比"假装删了"好）。
	if code, _, errOut := runReposCmd(t, "rm", "x"); code != exitUnknown {
		t.Errorf("空清单 exit = %d，期望 2\nstderr:\n%s", code, errOut)
	}
}

// TestRepos_BareStillLists 钉住：加了 `rm` 之后，裸 `repos` 的输出契约不变（G4）。
func TestRepos_BareStillLists(t *testing.T) {
	f := newRepoFixture(t)
	a := f.project("git")
	f.writeConfig([2]string{a, "a"})
	code, out, errOut := runReposCmd(t)
	if code != exitUnknown && code != exitDrift && code != exitOK {
		t.Fatalf("裸 repos exit = %d（越界）\nstderr:\n%s", code, errOut)
	}
	if len(out) == 0 || !strings.HasPrefix(out, "a\t"+a+"\t") {
		t.Errorf("裸 repos 输出格式变了：\n%s", out)
	}
}

// TestReposRm_DirBackendOverride 状态目录跟着 `.idx.toml` 的 backend 走（§3.0.1）：
// git 仓库声明 backend = "dir" 时，状态目录是 `<root>/.idx`，不是 `<git-dir>/idx`。
func TestReposRm_DirBackendOverride(t *testing.T) {
	f := newRepoFixture(t)
	a := f.project("git")
	if err := os.WriteFile(filepath.Join(a, projectConfigName), []byte("backend = \"dir\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stateA := filepath.Join(a, ".idx")
	if err := os.MkdirAll(stateA, 0o755); err != nil {
		t.Fatal(err)
	}
	writeRepoConfig(t, f.cfgDir, "[[repo]]\npath = \""+a+"\"\n")

	code, out, errOut := runReposCmd(t, "rm", a)
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if _, err := os.Stat(stateA); !os.IsNotExist(err) {
		t.Errorf("%s 应被删除（backend = dir 的状态目录），err = %v", stateA, err)
	}
}

// TestReposRm_DuplicatePath 同一个路径声明了两条：按路径删除时一起删（不是歧义）。
func TestReposRm_DuplicatePath(t *testing.T) {
	f := newRepoFixture(t)
	a := f.project("git")
	writeRepoConfig(t, f.cfgDir, "[[repo]]\npath = \""+a+"\"\n\n[[repo]]\npath = \""+a+"\"\nname = \"again\"\n")

	code, out, errOut := runReposCmd(t, "rm", a)
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0（同路径的重复条目一起删）\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	if cfg := readText(t, filepath.Join(f.cfgDir, "idx", "config.toml")); cfg != "" {
		t.Errorf("重复条目应一起删除，实际配置：%q", cfg)
	}
}
