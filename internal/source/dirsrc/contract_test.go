// 切片 T7：dir backend 的**契约测试**（TESTING §4.0；M1.5 §5.1 判据 2）。
//
// 同一套 sourcetest 对 git 与 dir 各跑一遍——「dir 契约全绿」是 M1.5 的完成判据
// 之一，也是 git/dir 语义不漂移的唯一保证。**套件本身一行不改**：它是三个
// backend 共用的，任何"为让 dir 通过而放宽"的改动都会把 git 的护栏一起拆掉。
//
// dir 是与 git 差别最大的一个 backend，Factory 的三个 nil/非 nil 决定正好
// 把差异表达完：
//
//	Commit     nil —— dir 没有「提交」概念（ARCHITECTURE §3.0：没有跟踪/未跟踪之分）
//	AddGitlink nil —— 没有 submodule 概念，contractGitlink 自动跳过
//	Copy       cp -r —— 它同时是 I7′ 的验证场（TESTING §4.0 的 dir 专属段落）
package dirsrc_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/source/dirsrc"
	"github.com/HosheaLi/idx/internal/source/sourcetest"
)

// 契约先立住，再谈实现怎么遍历目录——顺序反过来就是让实现来定义契约，
// 而实现只想让它自己通过。
func TestDirBackend_契约(t *testing.T) {
	sourcetest.RunContract(t, dirFactory())
}

func dirFactory() sourcetest.Factory {
	return sourcetest.Factory{
		Kind: source.KindDir,

		// Setup 建一个**无 VCS** 的干净项目：Fixture() 的全部语料 + FileLink 符号链接。
		Setup: func(t *testing.T) (source.Source, string) {
			t.Helper()

			// ⚠️ 必须解析符号链接（TESTING §4.1）：macOS 上 t.TempDir() 可能落在
			// /var/folders/…，而 /var 是 /private/var 的符号链接——返回给契约的
			// root 必须是**物理路径**，否则 Root() 与外部拼出来的路径会在边界上失配。
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatalf("EvalSymlinks(t.TempDir()) 失败: %v", err)
			}
			writeTree(t, root, sourcetest.Fixture())

			// FileLink 必须真的造出来：contractSymlink 会先 Lstat 断言它是符号链接，
			// 而 contractFiles 要求它出现在 Files 里（它是被索引的文件）。
			// 目标用**相对路径** FileMain：契约只要求 Read == os.Readlink 的结果。
			if err := os.Symlink(sourcetest.FileMain, filepath.Join(root, sourcetest.FileLink)); err != nil {
				t.Fatalf("建符号链接 %s 失败: %v", sourcetest.FileLink, err)
			}

			// filter = nil：覆盖集合 = 全部候选。契约测的是枚举与身份本身，
			// 覆盖规则（coverage 包）由别的 seam 负责。
			src, err := dirsrc.Open(root, nil)
			if err != nil {
				t.Fatalf("Open 失败: %v", err)
			}
			return src, root
		},

		// Copy 用 `cp -R`：这个原语同时是 I7′ 的验证场——副本上必须能**独立**
		// 重算出同一个 src_id（「索引跟着项目走」能否成立的根本）。
		//
		// ⚠️ 必须是 `-R`，**不能**用 `-r`（冻结文档 §3.1 原本写的就是 `cp -r`，
		// 那是照 Linux 的习惯写的，在 macOS 上是错的）。本机实测（macOS 27.0.1）：
		//
		//	cp -r  → 副本里 link.go 变成**普通文件**（islink=False, size=3=目标正文）
		//	cp -R  → link.go 仍是符号链接（islink=True, size=7="main.go"）
		//
		// BSD 的 `-r` 是"跟随链接"的历史遗留语义，`-R` 才保留链接（`-a` = `-RpP`）。
		// 用 `-r` 会得到一份**不忠实的副本**：src_id 变了，而那是复制方式的缺陷，
		// 不是 I7′ 的缺陷——契约测不出它想测的东西。
		Copy: func(t *testing.T, root string) (source.Source, string) {
			t.Helper()
			dst := filepath.Join(newRoot(t), "copy")
			if out, err := exec.Command("cp", "-R", root, dst).CombinedOutput(); err != nil {
				t.Fatalf("cp -R %s %s 失败: %v: %s", root, dst, err, out)
			}
			src, err := dirsrc.Open(dst, nil)
			if err != nil {
				t.Fatalf("在副本上 Open 失败: %v", err)
			}
			return src, dst
		},

		// Edit 只动工作区、**不提交**。dir 下改完即生效（没有提交这一步），
		// 这正是 contractFilesRev/contractChanged 的 dir 分支所依赖的差异。
		Edit: func(t *testing.T, root, relPath, content string) {
			t.Helper()
			abs := filepath.Join(root, filepath.FromSlash(relPath))
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				t.Fatalf("建目录失败: %v", err)
			}
			if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
				t.Fatalf("改文件失败 %s: %v", relPath, err)
			}
		},

		Commit:     nil, // dir 没有「提交」概念
		AddGitlink: nil, // dir 没有 submodule 概念
	}
}
