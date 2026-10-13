// Package sourcetest 是 backend 契约测试套件（TESTING §4.0）。
//
// 它必须是一个**能被 import 的普通包**（不是 _test.go）：契约的定义处要与
// 三个 backend 的实现处分离，否则「同一套契约」会退化成三份各写各的测试——
// 而那正是 git / svn / dir 语义漂移的入口。
//
// 用法：每个 backend 在自己的测试里提供 Factory，然后 RunContract(t, f)。
// M1 只跑 git（TESTING §5.1）；M1.5 加 dir；M3 加 svn，契约本身不改。
package sourcetest

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
)

// 契约测试用的固定项目形态。**三个 backend 必须建出完全相同的形态**，
// 否则「同一套契约」就无从谈起。
//
// 选这几个文件是有理由的：
//   - 内容确定（含中文）所以摘要可复现；
//   - 有子目录、多种后缀，路径排序与分隔都过一遍；
//   - **含空格的路径与中文文件名**——真实语料里两样都有（§3.7 / §9.1.0 实测）。
//     前者考验 `ls-tree` 必须按 **TAB** 切分（按空白切会截成 `src/my`），
//     后者考验 `core.quotepath=false`（否则被转义成 `\344\270\255...`）。
const (
	FileMain  = "main.go"
	FileUtil  = "pkg/util.go"
	FileNote  = "docs/note.md"
	FileSpace = "src/my file.go"
	FileCJK   = "src/中文文件.go"
)

// NewFile 不在 FixtureFiles 里：契约要测「本次新增、索引里还没有」的那一类
// 文件——`MISSING` 的判定基础（ARCHITECTURE §9.1）。
const NewFile = "new_feature.go"

// FixtureFiles 是固定语料的内容。Factory.Setup 必须**原样**落盘。
var FixtureFiles = map[string]string{
	FileMain:  "package main\n\nfunc main() { println(\"hi\") }\n",
	FileUtil:  "package pkg\n\n// Util 返回 1。\nfunc Util() int { return 1 }\n",
	FileNote:  "# 说明\n\n中文路径与内容都要能过。\n",
	FileSpace: "package src\n\n// 路径里有空格。\n",
	FileCJK:   "package src\n\n// 中文文件名。\n",
}

// FixturePaths 返回固定语料的路径，已排序。
func FixturePaths() []string {
	paths := make([]string, 0, len(FixtureFiles))
	for p := range FixtureFiles {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// Factory 把「怎么造一个项目」与「契约是什么」分开。
//
// 它只提供四个原语——契约本身不认识 git，也不认识目录遍历。
type Factory struct {
	Name string
	Kind source.Kind

	// Setup 建一个干净的项目（内容 = FixtureFiles），返回 Source 与项目根**物理路径**。
	//
	// ⚠️ 必须解析符号链接（TESTING §4.1）：macOS 上 t.TempDir() 可能落在
	// /var/folders/…，而 /tmp 是 /private/tmp 的符号链接，git 报告的仓库根
	// 与传入路径不一致会触发边界失配。
	Setup func(t *testing.T) (source.Source, string)

	// Copy 复制成另一个**独立副本**（I7′ 与 Changed 契约都要用），
	// 返回副本上的 Source 与副本根路径。
	//
	// ⚠️ git 必须走 `file://` 克隆，不能用默认的本地路径克隆（TESTING §4.1）：
	// `--local` 硬链全部对象、**含不被任何 ref 引用的不可达对象**，于是
	// 「标记里存了不可达 oid」这类缺陷在测试里完全看不见。
	Copy func(t *testing.T, root string) (source.Source, string)

	// Edit 改一个**已跟踪**文件的内容，只动工作区、不提交。
	Edit func(t *testing.T, root, relPath, content string)

	// Commit 提交一次，让「最后一次提交」前移。
	// nil = 该 backend 没有「提交」这个概念（dir）。
	Commit func(t *testing.T, root, msg string)
}

// RunContract 对 f 跑完 TESTING §4.0 的全部契约。
func RunContract(t *testing.T, f Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("Kind 与 Factory 声明一致", func(t *testing.T) {
		src, _ := f.Setup(t)
		// 上层靠 Kind 决定 src_id 与摘要怎么解释（§3.0）。backend 谎报自己的类型，
		// 会让下游拿 sha1 去比 sha256——那是静默给出错误结论。
		if got := src.Kind(); got != f.Kind {
			t.Errorf("Kind() = %q，Factory 声明的是 %q", got, f.Kind)
		}
	})

	t.Run("Identify 稳定且跨副本一致", func(t *testing.T) {
		src, root := f.Setup(t)

		first := identify(t, ctx, src)
		if first == "" {
			t.Fatal("Identify 返回空值：空 src_id 会让下游去跑 `git diff \"\"`（fatal: bad revision）")
		}
		for i := 0; i < 100; i++ {
			if got := identify(t, ctx, src); got != first {
				t.Fatalf("第 %d 次 Identify 结果不同: %q != %q", i, got, first)
			}
		}

		// I7′：换一个副本再算，仍然相同。整条产品命题「索引跟着项目走」全靠它。
		replica, _ := f.Copy(t, root)
		if got := identify(t, ctx, replica); got != first {
			t.Errorf("副本上的 Identify 不同: %q != %q（I7′ 失效：换个副本就判不出新鲜度）", got, first)
		}
	})

	t.Run("Files 与文件系统遍历一致", func(t *testing.T) {
		src, root := f.Setup(t)

		metas := files(t, ctx, src, source.Current)
		if diff := setDiff(pathsOf(metas), walkProject(t, root)); len(diff) != 0 {
			t.Errorf("Files 与遍历结果不一致（A−B 与 B−A 必须都为空）: %v", diff)
		}

		for _, m := range metas {
			info, err := os.Stat(filepath.Join(root, filepath.FromSlash(m.Path)))
			if err != nil {
				t.Errorf("Files 返回了取不到的路径 %s: %v", m.Path, err)
				continue
			}
			if info.Size() != m.Size {
				t.Errorf("%s 的 Size = %d，实际 %d——体积必须来自 backend 已有的那次枚举，不能另算", m.Path, m.Size, info.Size())
			}
			if m.Digest == "" {
				t.Errorf("%s 的 Digest 为空：没有摘要就没有可比对的基线", m.Path)
			}
		}
	})

	t.Run("Files 按 rev 枚举历史状态", func(t *testing.T) {
		src, root := f.Setup(t)
		old := identify(t, ctx, src)
		before := pathsOf(files(t, ctx, src, source.Current))

		setContent(t, f, root, NewFile, "package main\n\n// 新增。\n")

		if f.Kind == source.KindDir {
			// dir 忽略 rev：它每次都遍历工作区，两个 rev 给出同一个集合。
			if after := pathsOf(files(t, ctx, src, source.Current)); !equalStrings(before, after) {
				t.Errorf("dir 忽略 rev，两次枚举必须一致:\n %v\n %v", before, after)
			}
			return
		}

		// git/svn：`status` 必须在**当前状态**（HEAD）上枚举，才能发现
		// 「本次提交新增、索引里还没有」的文件。若在旧 rev 上枚举，新增文件
		// 根本不在集合里，`MISSING` 恒为空——这是 §9.1 的第一行规则，
		// 也是这个参数**不能省**的全部理由。
		if after := pathsOf(files(t, ctx, src, source.Current)); !contains(after, NewFile) {
			t.Errorf("当前状态枚举必须含新增文件 %s:\n %v", NewFile, after)
		}
		if got := pathsOf(files(t, ctx, src, old)); contains(got, NewFile) {
			t.Errorf("Files(旧 rev) 不该含新增文件 %s:\n %v", NewFile, got)
		}
	})

	t.Run("摘要与内容同构", func(t *testing.T) {
		src, root := f.Setup(t)

		first := digestOf(t, ctx, src, FileMain)
		setContent(t, f, root, FileMain, "package main\n\n// 改了。\nfunc main() {}\n")
		if got := digestOf(t, ctx, src, FileMain); got == first {
			t.Errorf("内容变了摘要却没变（%q）：它可能是 mtime、常量或根本没算", first)
		}
		setContent(t, f, root, FileMain, FixtureFiles[FileMain])
		if got := digestOf(t, ctx, src, FileMain); got != first {
			t.Errorf("内容改回来摘要必须回到原值: %q != %q", got, first)
		}
	})

	t.Run("Changed 精确且可归零", func(t *testing.T) {
		src, root := f.Setup(t)
		idx := indexOf(t, ctx, src)

		if got := changed(t, ctx, src, idx); len(got) != 0 {
			t.Fatalf("干净状态下 Changed 必须为空，得到 %v", got)
		}

		// 改一个文件、**不提交** → 必须精确地只报出它。
		f.Edit(t, root, FileMain, "package main\n\n// 未提交。\nfunc main() {}\n")
		if got := changed(t, ctx, src, idx); !equalStrings(got, []string{FileMain}) {
			t.Errorf("未提交的改动必须精确报出 %v，得到 %v", []string{FileMain}, got)
		}

		// 改回 → 净变化为零 → 空。这条区分「内容比对」与「提交列表比对」：
		// 后者会因为「中间确实提交过」而误报（§3.7 实测）。
		f.Edit(t, root, FileMain, FixtureFiles[FileMain])
		if got := changed(t, ctx, src, idx); len(got) != 0 {
			t.Errorf("改了又改回必须归零，得到 %v", got)
		}

		// 独立副本上，内容与记录的快照一致 → 空（I7′ 的运行时表现）。
		replica, _ := f.Copy(t, root)
		if got := changed(t, ctx, replica, idx); len(got) != 0 {
			t.Errorf("副本上的 Changed 必须为空，得到 %v", got)
		}

		// 未跟踪的新文件。它不属于任何提交，sync 永远覆盖不到 → 上层报 `MISSING`
		// 而不是 `STALE`（§3.5）。但它**确实是变化**，Changed 必须报出来，
		// 否则那类文件会永久隐形。
		//
		// 放在最后：它会让工作区相对记录的快照永久非空，前面那条「副本上必须为空」
		// 的断言在 dir 下会被它污染（cp -r 会把这个文件一起带走）。
		f.Edit(t, root, NewFile, "package main\n\n// 还没 add。\n")
		if got := changed(t, ctx, src, idx); !contains(got, NewFile) {
			t.Errorf("未跟踪的新文件必须被报出（否则永久隐形）:\n %v", got)
		}
	})

	t.Run("CoveredBy 在覆盖集合内求值", func(t *testing.T) {
		src, root := f.Setup(t)
		idx := indexOf(t, ctx, src)
		covered := pathsOf(files(t, ctx, src, source.Current))

		if !coveredBy(t, ctx, src, idx, covered) {
			t.Fatal("干净状态下 CoveredBy 必须为 true")
		}

		f.Edit(t, root, FileMain, "package main\n\n// 未提交。\nfunc main() {}\n")
		if f.Commit != nil {
			// git/svn：覆盖谓词**不碰工作区** → 仍为 true。
			// 这是门禁无死锁的契约保证（§3.4）：若这里变成 false，
			// pre-commit 期间的每次改动都会让 verify 失败，用户只剩 --no-verify。
			if !coveredBy(t, ctx, src, idx, covered) {
				t.Error("改了文件但没提交时必须仍为 true——否则 pre-commit 会死锁")
			}

			f.Commit(t, root, "提交这次改动")
			if coveredBy(t, ctx, src, idx, covered) {
				t.Error("最后一次提交前移后必须为 false——否则门禁形同虚设")
			}
		} else {
			// dir：没有「提交」概念，覆盖谓词退化为「集合内摘要是否都没变」。
			if coveredBy(t, ctx, src, idx, covered) {
				t.Error("dir backend 下改了文件必须为 false")
			}
		}

		// §9.1.4：漂移**只在覆盖集合内求值**。covered 之外的文件变了，
		// 结论必须不受影响——否则改一个 PNG 就会阻断提交（R10 的验收）。
		only := []string{FileNote}
		f.Edit(t, root, FileMain, "package main\n\n// 集合外的改动。\nfunc main() {}\n")
		if f.Commit != nil {
			f.Commit(t, root, "集合外的改动")
		}
		if !coveredBy(t, ctx, src, idx, only) {
			t.Error("covered 之外的文件变化不该影响结论（§9.1.4）")
		}
	})

	t.Run("Read 与 Files 对齐", func(t *testing.T) {
		src, root := f.Setup(t)
		rev := identify(t, ctx, src)

		metas := files(t, ctx, src, source.Current)
		if len(metas) == 0 {
			t.Fatal("Files 返回空集合，这条契约就无从验证")
		}
		for _, m := range metas {
			got, err := src.Read(ctx, rev, m.Path)
			if err != nil {
				t.Errorf("Files 返回的路径必须能 Read: %s: %v", m.Path, err)
				continue
			}
			want, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(m.Path)))
			if err != nil {
				t.Fatalf("读工作区文件失败: %v", err)
			}
			// 对照物是工作区：干净副本上两者必须逐字节相同。
			// 一条断言同时证伪「读错版本」与「读错文件」。
			if !bytes.Equal(got, want) {
				t.Errorf("%s 的 Read 内容与工作区不一致:\n 得到 %q\n 期望 %q", m.Path, got, want)
			}
		}

		// 不存在的路径必须报错，**不能返回空内容**：空内容会被上游当成
		// 一个合法的空文件，于是"读不到"变成"读到空的"，静默错下去。
		if got, err := src.Read(ctx, rev, "不存在的路径.go"); err == nil {
			t.Errorf("读取不存在的路径必须报错，却返回了 %q", got)
		}
	})

	if f.Kind == source.KindDir {
		t.Run("无 VCS 目录不报错", func(t *testing.T) {
			_, root := f.Setup(t)
			// 这条契约测的就是「没有任何版本控制元数据」这个前提本身。
			for _, vcs := range []string{".git", ".svn", ".hg"} {
				if _, err := os.Stat(filepath.Join(root, vcs)); err == nil {
					t.Fatalf("dir 夹具里出现了 %s：那测的就不是无 VCS 场景了", vcs)
				}
			}
		})
	}
}

// stateDirs 是文件系统遍历时要跳过的目录：它们属于 backend 的状态/元数据，
// 不是被索引的内容（ARCHITECTURE §9.1）。
var stateDirs = map[string]bool{".git": true, ".svn": true, ".idx": true}

// walkProject 独立地遍历项目根，返回相对路径（`/` 分隔，已排序）。
//
// 它是 Files 契约的**独立事实源**：不复用被测实现的任何解析结果。
func walkProject(t *testing.T, root string) []string {
	t.Helper()

	var paths []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}
		if d.IsDir() {
			if stateDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("遍历项目根失败: %v", err)
	}
	sort.Strings(paths)
	return paths
}

// setContent 改内容并让它成为**新快照**的一部分。
//
// git/svn 的 Files/Read 读的是快照而不是工作区，所以必须先提交一次；
// dir 没有提交概念，改完即生效。这个差异由 Factory 的 Commit 是否为 nil 表达，
// 契约本身不需要知道 backend 是哪个。
func setContent(t *testing.T, f Factory, root, relPath, content string) {
	t.Helper()
	f.Edit(t, root, relPath, content)
	if f.Commit != nil {
		f.Commit(t, root, "set "+relPath)
	}
}

func identify(t *testing.T, ctx context.Context, src source.Source) string {
	t.Helper()
	id, err := src.Identify(ctx)
	if err != nil {
		t.Fatalf("Identify 失败: %v", err)
	}
	return id
}

func files(t *testing.T, ctx context.Context, src source.Source, rev string) []source.FileMeta {
	t.Helper()
	metas, err := src.Files(ctx, rev)
	if err != nil {
		t.Fatalf("Files(%q) 失败: %v", rev, err)
	}
	return metas
}

func changed(t *testing.T, ctx context.Context, src source.Source, idx source.Indexed) []string {
	t.Helper()
	paths, err := src.Changed(ctx, idx)
	if err != nil {
		t.Fatalf("Changed 失败: %v", err)
	}
	sort.Strings(paths)
	return paths
}

func coveredBy(t *testing.T, ctx context.Context, src source.Source, idx source.Indexed, covered []string) bool {
	t.Helper()
	ok, err := src.CoveredBy(ctx, idx, covered)
	if err != nil {
		t.Fatalf("CoveredBy 失败: %v", err)
	}
	return ok
}

// indexOf 构造「从 INDEX.md 读出来的那份断言」。
//
// 这正是 status 会做的事（§3.3）：ID 来自 Identify，Baselines 来自 Files 的摘要。
// 它不读 INDEX.md——那是 indexfile 的职责，契约测试不该把它拉进来。
func indexOf(t *testing.T, ctx context.Context, src source.Source) source.Indexed {
	t.Helper()
	idx := source.Indexed{Kind: src.Kind(), ID: identify(t, ctx, src), Baselines: map[string]string{}}
	for _, m := range files(t, ctx, src, source.Current) {
		idx.Baselines[m.Path] = m.Digest
	}
	return idx
}

func digestOf(t *testing.T, ctx context.Context, src source.Source, path string) string {
	t.Helper()
	for _, m := range files(t, ctx, src, source.Current) {
		if m.Path == path {
			return m.Digest
		}
	}
	t.Fatalf("Files 里没有 %s：夹具形态与契约语料不一致", path)
	return ""
}

func pathsOf(metas []source.FileMeta) []string {
	paths := make([]string, 0, len(metas))
	for _, m := range metas {
		paths = append(paths, m.Path)
	}
	sort.Strings(paths)
	return paths
}

// setDiff 返回两个集合的对称差（A−B 与 B−A）。两边都为空才算一致。
func setDiff(a, b []string) []string {
	inB := make(map[string]bool, len(b))
	for _, s := range b {
		inB[s] = true
	}
	inA := make(map[string]bool, len(a))
	for _, s := range a {
		inA[s] = true
	}

	var diff []string
	for _, s := range a {
		if !inB[s] {
			diff = append(diff, "A−B: "+s)
		}
	}
	for _, s := range b {
		if !inA[s] {
			diff = append(diff, "B−A: "+s)
		}
	}
	sort.Strings(diff)
	return diff
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
