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
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
)

// 契约测试用的固定项目形态。**三个 backend 必须建出完全相同的形态**，
// 否则「同一套契约」就无从谈起。
//
// 每一条语料都对应一个实测踩过的坑：
//   - 含空格的路径 → `ls-tree` 必须按 **TAB** 切分（按空白切会截成 `src/my`）；
//   - 中文文件名 → 同样靠 `-z`（没有它就会被转义成 `\344\270\255...`）；
//   - **含 `"` 的路径** → 必须用 `-z` 输出（见 FileQuote）；
//   - **符号链接** → 体积与内容都不是"看起来那样"（见 FileLink）。
const (
	FileMain  = "main.go"
	FileUtil  = "pkg/util.go"
	FileNote  = "docs/note.md"
	FileSpace = "src/my file.go"
	FileCJK   = "src/中文文件.go"

	// FileQuote 的路径含 `"`。git 对这类路径**无条件**做 C 风格转义，
	// `core.quotepath=false` 只管非 ASCII——所以 backend 的路径输出必须走 `-z`。
	// 否则 `Files` 会返回 `"src/qu\"ote.go"` 这种**假路径**：它与文件系统对不上，
	// 拿它去 `Read` 必定失败（实测 `fatal: path does not exist`），
	// 而覆盖集合里会多出一个永远 MISSING 的幽灵。
	FileQuote = `src/qu"ote.go`

	// FileLink 是指向 FileMain 的符号链接。
	//
	// 它钉死一条极容易写错的语义：**符号链接的"内容"是链接目标本身**，
	// 不是目标文件的内容（git 的 blob 存的就是链接目标）。
	// 所以体积要用 `os.Lstat` 对照（`os.Stat` 会跟随链接），
	// Read 的对照物是 `os.Readlink`。
	FileLink = "link.go"

	// Submodule 是 Factory 造出来的 gitlink（submodule 条目）路径。
	// 它**必须不出现在 Files 里**：内容不在本仓库，Read 必定失败。
	Submodule = "vendor_sub"
)

// NewFile 不在语料里：契约要测「本次新增、索引里还没有」的那一类文件
// ——`MISSING` 的判定基础（ARCHITECTURE §9.1）。
const NewFile = "new_feature.go"

// fixtureFiles 是语料内容。**不导出**：包级共享的可变夹具是禁止的
// （TESTING §4.2），而 Go 的 map 表达不了只读——对外只给 Fixture() 的副本。
var fixtureFiles = map[string]string{
	FileMain:  "package main\n\nfunc main() { println(\"hi\") }\n",
	FileUtil:  "package pkg\n\n// Util 返回 1。\nfunc Util() int { return 1 }\n",
	FileNote:  "# 说明\n\n中文路径与内容都要能过。\n",
	FileSpace: "package src\n\n// 路径里有空格。\n",
	FileCJK:   "package src\n\n// 中文文件名。\n",
	FileQuote: "package src\n\n// 路径里有引号。\n",
}

// Fixture 返回固定语料的一份**副本**。Factory.Setup 必须原样落盘
// （符号链接见 FileLink，由 Setup 单独创建）。
func Fixture() map[string]string {
	out := make(map[string]string, len(fixtureFiles))
	for k, v := range fixtureFiles {
		out[k] = v
	}
	return out
}

// FixturePaths 返回固定语料的路径，已排序（不含符号链接）。
func FixturePaths() []string {
	paths := make([]string, 0, len(fixtureFiles)+1)
	for p := range fixtureFiles {
		paths = append(paths, p)
	}
	paths = append(paths, FileLink)
	sort.Strings(paths)
	return paths
}

// Factory 把「怎么造一个项目」与「契约是什么」分开。
//
// 它只提供四个原语——契约本身不认识 git，也不认识目录遍历。
type Factory struct {
	Kind source.Kind

	// Setup 建一个干净的项目：语料内容 = Fixture()，外加一条符号链接 FileLink；
	// 返回 Source 与项目根**物理路径**。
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

	// Edit 写一个文件的内容，只动工作区、**不提交**。
	//
	// 已跟踪的文件会变成"已改"，不存在的会变成"未跟踪的新文件"——
	// 契约两条都要用（§3.5）。
	Edit func(t *testing.T, root, relPath, content string)

	// Commit 提交一次，让「最后一次提交」前移。
	// nil = 该 backend 没有「提交」这个概念（dir）。
	Commit func(t *testing.T, root, msg string)

	// AddGitlink 造一个 submodule 条目（gitlink）并提交，返回它的路径。
	// nil = 该 backend 没有这个概念（dir）。
	//
	// 它**只被"符号链接与 gitlink"这条契约调用**：gitlink 会让工作区相对记录
	// 的快照永久非空（工作区里没有那个目录），留在 Setup 里会污染
	// 「Changed 干净状态下必须为空」等一串断言。
	AddGitlink func(t *testing.T, root string) string
}

// RunContract 对 f 跑完 TESTING §4.0 的全部契约。
//
// 每个契约是一个独立函数：它们各自自建项目（TESTING §4.2），互不共享状态。
func RunContract(t *testing.T, f Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("Kind 与 Factory 声明一致", func(t *testing.T) { contractKind(t, f) })
	t.Run("Identify 稳定且跨副本一致", func(t *testing.T) { contractIdentify(t, ctx, f) })
	t.Run("Files 与文件系统遍历一致", func(t *testing.T) { contractFiles(t, ctx, f) })
	t.Run("Files 按 rev 枚举历史状态", func(t *testing.T) { contractFilesRev(t, ctx, f) })
	t.Run("符号链接按 blob 语义处理", func(t *testing.T) { contractSymlink(t, ctx, f) })
	t.Run("gitlink 必须排除", func(t *testing.T) { contractGitlink(t, ctx, f) })
	t.Run("摘要与内容同构", func(t *testing.T) { contractDigest(t, ctx, f) })
	t.Run("Changed 精确且可归零", func(t *testing.T) { contractChanged(t, ctx, f) })
	t.Run("CoveredBy 在覆盖集合内求值", func(t *testing.T) { contractCoveredBy(t, ctx, f) })
	t.Run("基线是 12 位前缀时结论不变", func(t *testing.T) { contractTruncatedBaselines(t, ctx, f) })
	t.Run("Read 与 Files 对齐", func(t *testing.T) { contractRead(t, ctx, f) })
	t.Run("错误语义", func(t *testing.T) { contractErrors(t, ctx, f) })

	if f.Kind == source.KindDir {
		t.Run("无 VCS 目录不报错", func(t *testing.T) { contractNoVCS(t, f) })
	}
}

// 上层靠 Kind 决定 src_id 与摘要怎么解释（§3.0）。backend 谎报自己的类型，
// 会让下游拿 sha1 去比 sha256——那是静默给出错误结论。
func contractKind(t *testing.T, f Factory) {
	src, _ := f.Setup(t)
	if got := src.Kind(); got != f.Kind {
		t.Errorf("Kind() = %q，Factory 声明的是 %q", got, f.Kind)
	}
}

// I7′：身份必须**任何副本上都能独立重算**。整条产品命题「索引跟着项目走」全靠它。
func contractIdentify(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)

	first := Identify(t, ctx, src)
	if first == "" {
		t.Fatal("Identify 返回空值：空 src_id 会让下游去跑 `git diff \"\"`（fatal: bad revision）")
	}
	for i := 0; i < 100; i++ {
		if got := Identify(t, ctx, src); got != first {
			t.Fatalf("第 %d 次 Identify 结果不同: %q != %q", i, got, first)
		}
	}

	replica, _ := f.Copy(t, root)
	if got := Identify(t, ctx, replica); got != first {
		t.Errorf("副本上的 Identify 不同: %q != %q（I7′ 失效：换个副本就判不出新鲜度）", got, first)
	}
}

// Files 是覆盖集合的候选来源，它错一个路径，下游就会多一条幽灵条目。
func contractFiles(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)

	metas := Files(t, ctx, src, source.Current)
	if diff := setDiff(PathsOf(metas), walkProject(t, root)); len(diff) != 0 {
		t.Errorf("Files 与遍历结果不一致（A−B 与 B−A 必须都为空）: %v", diff)
	}

	for _, m := range metas {
		// ⚠️ 用 Lstat：符号链接的体积是**链接目标**的字节数，
		// os.Stat 会跟随链接、算成目标文件的大小（实测 17 vs 18）。
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(m.Path)))
		if err != nil {
			t.Errorf("Files 返回了取不到的路径 %s: %v", m.Path, err)
			continue
		}
		if info.Size() != m.Size {
			t.Errorf("%s 的 Size = %d，Lstat 实际 %d——体积必须来自 backend 已有的那次枚举，不能另算", m.Path, m.Size, info.Size())
		}
		if m.Digest == "" {
			t.Errorf("%s 的 Digest 为空：没有摘要就没有可比对的基线", m.Path)
		}
	}
}

// `Files(rev)` 的 rev **不能省**：`status` 必须在当前状态上枚举，
// 才能发现「本次提交新增、索引里还没有」的文件（否则 `MISSING` 恒为空）。
func contractFilesRev(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)
	old := Identify(t, ctx, src)

	setContent(t, f, root, NewFile, "package main\n\n// 新增。\n")

	if f.Kind == source.KindDir {
		// dir 忽略 rev：**同一状态下**换 rev 必须给出同一个集合。
		//
		// ⚠️ 两次取值都必须在 setContent **之后**：早先这里拿"改动前"的集合去比
		// "改动后"的集合，测的其实是"状态有没有变"，而 dir 的实现改完立即生效，
		// 于是这条断言与 contractFiles（Files 必须与文件系统遍历全等）**互相矛盾**——
		// 无解。它测错了对象，不是实现错了。
		current := PathsOf(Files(t, ctx, src, source.Current))
		withOldRev := PathsOf(Files(t, ctx, src, old))
		if !slices.Equal(current, withOldRev) {
			t.Errorf("dir 忽略 rev，两个 rev 必须给出同一集合:\n current %v\n old     %v", current, withOldRev)
		}
		return
	}

	if after := PathsOf(Files(t, ctx, src, source.Current)); !slices.Contains(after, NewFile) {
		t.Errorf("当前状态枚举必须含新增文件 %s:\n %v", NewFile, after)
	}
	if got := PathsOf(Files(t, ctx, src, old)); slices.Contains(got, NewFile) {
		t.Errorf("Files(旧 rev) 不该含新增文件 %s:\n %v", NewFile, got)
	}
}

// 符号链接：体积是**链接目标**的字节数（`os.Stat` 会跟随链接、算成目标文件的大小），
// Read 返回链接目标本身（git blob 的语义）——两条都不是"看起来那样"。
func contractSymlink(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)

	linkAbs := filepath.Join(root, filepath.FromSlash(FileLink))
	info, err := os.Lstat(linkAbs)
	if err != nil {
		t.Fatalf("夹具里没有符号链接 %s（Factory.Setup 必须造出它）: %v", FileLink, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s 不是符号链接——这条契约测的就是链接语义", FileLink)
	}

	var link *source.FileMeta
	for _, m := range Files(t, ctx, src, source.Current) {
		if m.Path == FileLink {
			mm := m
			link = &mm
			break
		}
	}
	if link == nil {
		t.Fatalf("符号链接 %s 必须出现在 Files 里（它是被跟踪的文件）", FileLink)
	}
	if link.Size != info.Size() {
		t.Errorf("%s 的 Size = %d，Lstat 实际 %d——symlink 的体积是链接目标的字节数",
			FileLink, link.Size, info.Size())
	}

	target, err := os.Readlink(linkAbs)
	if err != nil {
		t.Fatalf("读符号链接失败: %v", err)
	}
	got, err := src.Read(ctx, Identify(t, ctx, src), FileLink)
	if err != nil {
		t.Errorf("符号链接必须能 Read（否则 Files 给出了一个读不到的路径）: %v", err)
	} else if string(got) != target {
		t.Errorf("%s 的 Read = %q，期望链接目标 %q——blob 存的是链接目标，不是目标文件内容；\n"+
			"若某个 backend 让 Read 跟随了链接，那是**规格决策点**（dir/svn 在 M1.5/M3 决定），不要在这里放宽契约",
			FileLink, got, target)
	}
}

// gitlink（submodule）**必须排除**：它的内容不在本仓库，Read 必定失败
// （TESTING §4.0 的「Files 返回的每个路径都能 Read」）。
func contractGitlink(t *testing.T, ctx context.Context, f Factory) {
	if f.AddGitlink == nil {
		t.Skip("该 backend 没有 submodule 概念")
	}
	src, root := f.Setup(t)
	gitlink := f.AddGitlink(t, root)

	got := PathsOf(Files(t, ctx, src, source.Current))
	if slices.Contains(got, gitlink) {
		t.Errorf("gitlink %s 必须在 Files 里排除：它的内容不在本仓库，Read 必定失败:\n %v", gitlink, got)
	}
}

// 摘要必须是内容的函数——这条不需要知道用的是 sha1 还是 sha256，
// 但足以证伪「摘要其实是 mtime / 随机数 / 常量」。
func contractDigest(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)

	first := digestOf(t, ctx, src, FileMain)
	setContent(t, f, root, FileMain, "package main\n\n// 改了。\nfunc main() {}\n")
	if got := digestOf(t, ctx, src, FileMain); got == first {
		t.Errorf("内容变了摘要却没变（%q）：它可能是 mtime、常量或根本没算", first)
	}
	setContent(t, f, root, FileMain, fixtureFiles[FileMain])
	if got := digestOf(t, ctx, src, FileMain); got != first {
		t.Errorf("内容改回来摘要必须回到原值: %q != %q", got, first)
	}
}

// Changed 是**工作区谓词**：含未提交改动、不过滤覆盖集合（§9.1.4）。
func contractChanged(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)
	idx := IndexOf(t, ctx, src)

	if got := changed(t, ctx, src, idx); len(got) != 0 {
		t.Fatalf("干净状态下 Changed 必须为空，得到 %v", got)
	}

	// 改一个文件、**不提交** → 必须精确地只报出它。
	f.Edit(t, root, FileMain, "package main\n\n// 未提交。\nfunc main() {}\n")
	if got := changed(t, ctx, src, idx); !slices.Equal(got, []string{FileMain}) {
		t.Errorf("未提交的改动必须精确报出 %v，得到 %v", []string{FileMain}, got)
	}

	// 改回 → 净变化为零 → 空。这条区分「内容比对」与「提交列表比对」：
	// 后者会因为「中间确实提交过」而误报（§3.7 实测）。
	f.Edit(t, root, FileMain, fixtureFiles[FileMain])
	if got := changed(t, ctx, src, idx); len(got) != 0 {
		t.Errorf("改了又改回必须归零，得到 %v", got)
	}

	// 独立副本上，内容与记录的快照一致 → 空（I7′ 的运行时表现）。
	replica, _ := f.Copy(t, root)
	if got := changed(t, ctx, replica, idx); len(got) != 0 {
		t.Errorf("副本上的 Changed 必须为空，得到 %v", got)
	}

	// 未跟踪的新文件：它不属于任何提交，sync 永远覆盖不到 → 上层报 `MISSING`
	// 而不是 `STALE`（§3.5）。但它**确实是变化**，必须报出来，否则永久隐形。
	//
	// 放在最后：它会让工作区相对记录的快照永久非空，前面那条「副本上必须为空」
	// 的断言在 dir 下会被它污染（cp -r 会把这个文件一起带走）。
	f.Edit(t, root, NewFile, "package main\n\n// 还没 add。\n")
	if got := changed(t, ctx, src, idx); !slices.Contains(got, NewFile) {
		t.Errorf("未跟踪的新文件必须被报出（否则永久隐形）:\n %v", got)
	}
}

// 基线在 INDEX.md 里是 **12 位十六进制**（§3.3），而 Files 给出的摘要更长：
// git 是 40 位 blob sha1、dir 是 64 位内容 sha256。谓词必须按**前缀**比较。
//
// 为什么单列一条契约：`IndexOf` 用 Files 的**完整**摘要造基线，于是"全等比较"
// 在这里天然成立——真实的 INDEX.md 形态被绕过去了。这个缺陷第一次暴露是在
// CLI 端到端：dir 上刚 build 完，verify 却报"未覆盖"（拿 12 位前缀比 64 位摘要，
// 永远不相等），而两边打印的 src_id 一模一样。契约不测这一条，它就只能在
// 端到端才现形。
func contractTruncatedBaselines(t *testing.T, ctx context.Context, f Factory) {
	src, _ := f.Setup(t)
	idx := IndexOf(t, ctx, src)

	truncated := source.Indexed{Kind: idx.Kind, ID: idx.ID, Baselines: map[string]string{}}
	for p, d := range idx.Baselines {
		if len(d) > 12 {
			d = d[:12]
		}
		truncated.Baselines[p] = d
	}
	covered := PathsOf(Files(t, ctx, src, source.Current))

	if !coveredBy(t, ctx, src, truncated, covered) {
		t.Error("干净状态下，12 位前缀基线也必须判为已覆盖（按前缀比较，不是全等）")
	}
	if got := changed(t, ctx, src, truncated); len(got) != 0 {
		t.Errorf("干净状态下，12 位前缀基线不该报出变化: %v", got)
	}
}

// CoveredBy 是**门禁用的覆盖谓词**：不碰工作区，且只在覆盖集合内求值。
func contractCoveredBy(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)
	idx := IndexOf(t, ctx, src)
	covered := PathsOf(Files(t, ctx, src, source.Current))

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
}

// Read 的对照物是工作区（符号链接除外，见 §4.0 的特殊条目契约）。
func contractRead(t *testing.T, ctx context.Context, f Factory) {
	src, root := f.Setup(t)
	rev := Identify(t, ctx, src)

	metas := Files(t, ctx, src, source.Current)
	if len(metas) == 0 {
		t.Fatal("Files 返回空集合，这条契约就无从验证")
	}
	for _, m := range metas {
		if m.Path == FileLink {
			continue // 符号链接的内容语义在 contractSpecialEntries 里专门断言
		}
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
}

// 接口写明的错误语义必须有测试兜底：没有断言的分支等于「改了行为测试依然通过」，
// 而这几条正是 PRD §8 承诺的 exit 2 路径。
func contractErrors(t *testing.T, ctx context.Context, f Factory) {
	src, _ := f.Setup(t)
	idx := IndexOf(t, ctx, src)

	// ⚠️ 除了"必须报错"，还要求错误信息**可辨认**：把 git 的
	// `fatal: ambiguous argument ''` 原样抛给用户，等于把"标记坏了"说成"命令用错了"。
	// 这一条也顺带保证实现真的做了检查，而不是碰巧被下游的报错兜住。
	if _, err := src.CoveredBy(ctx, idx, nil); err == nil {
		t.Error("covered 为空必须报错：那是「无法判定」，不是「没有漂移」（PRD §8：exit 2）")
	} else if !strings.Contains(err.Error(), "覆盖集合") {
		t.Errorf("错误信息要点明是覆盖集合为空: %v", err)
	}

	broken := source.Indexed{Kind: src.Kind()} // 没有 ID 的标记 = 损坏的标记
	if _, err := src.Changed(ctx, broken); err == nil {
		t.Error("src_id 为空必须报错，不能静默当成「没有变化」")
	} else if !strings.Contains(err.Error(), "src_id") {
		t.Errorf("错误信息要点明是 src_id 缺失（不能把 git 的 fatal 原样抛给用户）: %v", err)
	}
	if _, err := src.CoveredBy(ctx, broken, []string{FileMain}); err == nil {
		t.Error("src_id 为空必须报错，不能静默当成「已覆盖」")
	} else if !strings.Contains(err.Error(), "src_id") {
		t.Errorf("错误信息要点明是 src_id 缺失: %v", err)
	}

	// ctx 取消必须被尊重：这些调用跑在 pre-commit 的**提交路径**上，
	// 一个不理会取消的实现会把用户的提交卡住。
	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	calls := []struct {
		name string
		call func() error
	}{
		{"Identify", func() error { _, err := src.Identify(cancelled); return err }},
		{"Files", func() error { _, err := src.Files(cancelled, source.Current); return err }},
		{"Changed", func() error { _, err := src.Changed(cancelled, idx); return err }},
		{"CoveredBy", func() error { _, err := src.CoveredBy(cancelled, idx, []string{FileMain}); return err }},
		{"Read", func() error { _, err := src.Read(cancelled, source.Current, FileMain); return err }},
	}
	for _, c := range calls {
		if err := c.call(); err == nil {
			t.Errorf("已取消的 ctx 必须让 %s 失败（它跑在 pre-commit 的提交路径上）", c.name)
		}
	}
}

// 这条契约测的就是「没有任何版本控制元数据」这个前提本身。
func contractNoVCS(t *testing.T, f Factory) {
	_, root := f.Setup(t)
	for _, vcs := range []string{".git", ".svn", ".hg"} {
		if _, err := os.Lstat(filepath.Join(root, vcs)); err == nil {
			t.Fatalf("dir 夹具里出现了 %s：那测的就不是无 VCS 场景了", vcs)
		}
	}
}

// Identify / Files / PathsOf / IndexOf 导出给 backend 自己的集成测试复用。
//
// 导出的理由不是"通用"，而是**防漂移**：三份手抄的副本必然走样
// （套件里的 PathsOf 排了序，副本忘了排，同一条断言就在两处给出不同结论）。
func Identify(t *testing.T, ctx context.Context, src source.Source) string {
	t.Helper()
	id, err := src.Identify(ctx)
	if err != nil {
		t.Fatalf("Identify 失败: %v", err)
	}
	return id
}

func Files(t *testing.T, ctx context.Context, src source.Source, rev string) []source.FileMeta {
	t.Helper()
	metas, err := src.Files(ctx, rev)
	if err != nil {
		t.Fatalf("Files(%q) 失败: %v", rev, err)
	}
	return metas
}

// PathsOf 返回元数据里的路径，已排序（集合比较的前提）。
func PathsOf(metas []source.FileMeta) []string {
	paths := make([]string, 0, len(metas))
	for _, m := range metas {
		paths = append(paths, m.Path)
	}
	sort.Strings(paths)
	return paths
}

// IndexOf 构造「从 INDEX.md 读出来的那份断言」。
//
// 这正是 status 会做的事（§3.3）：ID 来自 Identify，Baselines 来自 Files 的摘要。
// 它不读 INDEX.md——那是 indexfile 的职责，契约测试不该把它拉进来。
func IndexOf(t *testing.T, ctx context.Context, src source.Source) source.Indexed {
	t.Helper()
	idx := source.Indexed{Kind: src.Kind(), ID: Identify(t, ctx, src), Baselines: map[string]string{}}
	for _, m := range Files(t, ctx, src, source.Current) {
		idx.Baselines[m.Path] = m.Digest
	}
	return idx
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

func digestOf(t *testing.T, ctx context.Context, src source.Source, path string) string {
	t.Helper()
	for _, m := range Files(t, ctx, src, source.Current) {
		if m.Path == path {
			return m.Digest
		}
	}
	t.Fatalf("Files 里没有 %s：夹具形态与契约语料不一致", path)
	return ""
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
