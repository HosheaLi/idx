package mcpserver_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/HosheaLi/idx/internal/cmd"
)

// 夹具（TESTING §4.1）：
//   - 临时路径必须 EvalSymlinks（macOS 上 /var/folders 与 /private 的符号链接
//     会让 git 报告的仓库根与传入路径不一致）；
//   - 每个测试自建仓库，不共享可变夹具（§4.2）；
//   - **索引由真实的 cmd.Main build 生成**，不手写 INDEX.md——
//     手写的那份会掩盖"标记/摘要与仓库对不上"这类缺陷。
const (
	fileMain = "main.go"
	fileUtil = "util.go"

	mainV1 = "package main\n\nfunc main() {}\n"
	mainV2 = "package main\n\nfunc main() { println(1) }\n"
	utilV1 = "package pkg\n\n// U 返回 1。\nfunc U() int { return 1 }\n"
)

// newIndexedRepo 建一个临时 git 仓库并写一份骨架索引。
//
// `build` 在未配置模型时走降级路径（只写路径与摘要，不调模型、不联网），
// 所以这个夹具是确定性的、零成本的。
func newIndexedRepo(t *testing.T) string {
	t.Helper()
	// **必须钉住本机配置目录**（M5 的 T1）：下面要走一次真实的 `idx build`，
	// 不钉就会读开发者真实的 `~/.config/idx/config.toml`——配了模型的人跑
	// `go test ./...` 会在这里真发请求，然后按 exit 3 全红（2026-10-15 踩到）。
	t.Setenv("IDX_CONFIG_DIR", t.TempDir())
	root := evalSymlinks(t, t.TempDir())
	git(t, "", "init", "-q", "-b", "main", root)
	// 与实现所需的值**相反**：夹具不许替实现兜底（TESTING §4.1）。
	git(t, root, "config", "core.quotepath", "true")
	writeFile(t, root, fileMain, mainV1)
	writeFile(t, root, fileUtil, utilV1)
	git(t, root, "add", "-A")
	gitCommit(t, root, "初始提交")

	var out, errb bytes.Buffer
	if code := cmd.Main([]string{"build", "--repo", root}, &out, &errb); code != 0 {
		t.Fatalf("夹具 build 失败 exit=%d\nstdout:%s\nstderr:%s", code, out.String(), errb.String())
	}
	return root
}

// driftedRepo 在索引建立**之后**再提交一次改动。
//
// 覆盖谓词是提交↔提交（§3.4），所以这一个提交就让 read/status/verify
// 三条路径都进入漂移分支——正是 M4 要暴露给人的情形。
func driftedRepo(t *testing.T) string {
	t.Helper()
	root := newIndexedRepo(t)
	writeFile(t, root, fileMain, mainV2)
	git(t, root, "add", "-A")
	gitCommit(t, root, "改 main.go")
	return root
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// git 的身份信息全部走 -c：不改也不依赖跑测试那台机器的全局 git 配置。
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := args
	if dir != "" {
		full = append([]string{"-C", dir}, args...)
	}
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 失败: %v\n%s", args, err, out)
	}
	return string(out)
}

func gitCommit(t *testing.T, root, msg string) {
	t.Helper()
	git(t, root,
		"-c", "user.name=idx-test",
		"-c", "user.email=idx-test@example.invalid",
		"-c", "commit.gpgsign=false",
		"commit", "-q", "--no-verify", "-m", msg)
}

func evalSymlinks(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("解析符号链接失败 %s: %v", path, err)
	}
	return resolved
}
