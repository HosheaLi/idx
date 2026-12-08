package svnsrc_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/source/sourcetest"
	"github.com/HosheaLi/idx/internal/source/svnsrc"
)

// svnBin / svnadminBin 让"没装 svn"表现为**整包跳过**而不是一片红。
// 契约套件是 backend 之间的对比物，环境缺失时跳过是诚实的做法
// （TESTING §7：测不了的部分必须承认）。
func svnAvailable(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"svn", "svnadmin"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("本机没有 %s：svn backend 的契约测试跳过（%v）", bin, err)
		}
	}
}

// TestContract 跑 TESTING §4.0 的同一套 backend 契约（TESTING §5.1：M3 加 svn）。
//
// 夹具形态与契约语料**逐字节一致**：Fixture() 的全部文件 + 符号链接 FileLink。
// 仓库用 `svnadmin create` + `file://` URL（不用 http：那要起服务器，
// 而契约要的是确定性与可复现，不是网络栈）。
//
// 依据：TESTING §4.0 / §4.1（夹具纪律：file:// 而非本地路径、Setup 返回物理路径）。
func TestContract(t *testing.T) {
	svnAvailable(t)
	sourcetest.RunContract(t, factory(t))
}

// factory 造契约套件要的四个原语。
//
// 每个 Setup 一个全新仓库（TESTING §4.2：测试之间不共享可变状态）。
func factory(t *testing.T) sourcetest.Factory {
	t.Helper()
	return sourcetest.Factory{
		Kind: source.KindSVN,
		Setup: func(t *testing.T) (source.Source, string) {
			t.Helper()
			root := newWorkingCopy(t, nil)
			src, err := svnsrc.Open(context.Background(), root)
			if err != nil {
				t.Fatalf("Open(%s) 失败: %v", root, err)
			}
			// 返回**物理路径**（契约自己的注释要求）：svn 报告的 wc-root 是
			// /private/var/... 而 t.TempDir() 是 /var/...，不解析会触发边界失配。
			return src, src.Root()
		},
		Copy: func(t *testing.T, root string) (source.Source, string) {
			t.Helper()
			// 独立副本：从仓库 URL 重新 checkout（不是 cp -r：那只复制工作区，
			// 连 .svn 一起带走的话节点修订恰好一样，I7′ 就测不出真问题）。
			url := repoURL(t, root)
			dst := filepath.Join(t.TempDir(), "wc")
			runSVN(t, "", "checkout", "-q", "--non-interactive", url, dst)
			src, err := svnsrc.Open(context.Background(), dst)
			if err != nil {
				t.Fatalf("Open(副本 %s) 失败: %v", dst, err)
			}
			return src, src.Root()
		},
		Edit: func(t *testing.T, root, relPath, content string) {
			t.Helper()
			abs := filepath.Join(root, filepath.FromSlash(relPath))
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				t.Fatalf("建目录失败: %v", err)
			}
			if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
				t.Fatalf("写 %s 失败: %v", relPath, err)
			}
		},
		Commit: func(t *testing.T, root, msg string) {
			t.Helper()
			// 新文件要先 add 才会进下一次提交：契约的 setContent 会先 Edit 再
			// Commit（`Files` 必须能看见刚提交的新文件）。
			runSVN(t, root, "add", "-q", "--force", ".")
			runSVN(t, root, "commit", "-q", "-m", msg, "--non-interactive", root)
		},
		// svn 没有 submodule 概念 → contractGitlink 自行 t.Skip。
		AddGitlink: nil,
	}
}

// newWorkingCopy 建一个 svn 仓库 + 工作副本，落盘契约语料（含符号链接），并提交。
//
// extra 为 nil 表示用契约语料；非 nil 时用它（本项目自己的单元测试用）。
func newWorkingCopy(t *testing.T, extra map[string]string) string {
	t.Helper()
	return newWorkingCopyIn(t, t.TempDir(), extra)
}

// newWorkingCopyIn 与 newWorkingCopy 相同，但把仓库建在指定的根下
// （测试"路径里有非 ASCII 字符"这类场景需要控制路径本身）。
func newWorkingCopyIn(t *testing.T, base string, extra map[string]string) string {
	t.Helper()
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatalf("建夹具根失败: %v", err)
	}
	repo := filepath.Join(base, "repo")
	runSvnadmin(t, "create", repo)

	dst := filepath.Join(base, "wc")
	runSVN(t, "", "checkout", "-q", "--non-interactive", "file://"+repo, dst)

	files := sourcetest.Fixture()
	for k, v := range extra {
		files[k] = v
	}
	for rel, content := range files {
		abs := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("建目录失败: %v", err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatalf("写 %s 失败: %v", rel, err)
		}
	}
	// 符号链接由 Setup 单独创建（契约语料只描述普通文件）。
	if err := os.Symlink(sourcetest.FileMain, filepath.Join(dst, sourcetest.FileLink)); err != nil {
		t.Fatalf("建符号链接失败: %v", err)
	}

	runSVN(t, dst, "add", "-q", "--force", ".")
	runSVN(t, dst, "commit", "-q", "-m", "init", "--non-interactive", dst)
	return dst
}

// runSVN / runSvnadmin 跑一条子进程；失败即 Fatal。
//
// `svnadmin create` 是**另一个二进制**（svn 没有 admin 子命令，实测报
// "Unknown subcommand: 'admin'"），夹具必须分别调用。
func runSVN(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return runToolT(t, "svn", dir, args...)
}

func runSvnadmin(t *testing.T, args ...string) string {
	t.Helper()
	return runToolT(t, "svnadmin", "", args...)
}

func runToolT(t *testing.T, bin, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	// UTF-8 的英文 locale：错误信息别被本地化（断言可读），但**必须**是 UTF-8
	// ——LC_ALL=C 会让 `svn commit -m 中文` 直接失败（实测 E000022）。
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v 失败: %v\n%s", bin, args, err, out)
	}
	return string(out)
}

// repoURL 从工作副本读出仓库根 URL。
func repoURL(t *testing.T, root string) string {
	t.Helper()
	out := runSVN(t, root, "info", "--show-item", "url", root)
	return trimNL(out)
}

func trimNL(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}
