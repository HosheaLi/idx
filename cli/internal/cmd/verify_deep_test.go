package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/extract"
)

// `idx verify --deep`（G10）的端到端用例。
//
// 期望值来源：
//   - ARCHITECTURE §8 的不变量表 + §10.5 的 G10 裁决（只机械断言 I1/I2/I3；
//     六条运行间性质固定报 UNVERIFIABLE；I3 在状态文件不存在时必须报 UNVERIFIABLE）；
//   - PRD §8 最后一句（绝不把"无法判定"当成"没问题"）。
//
// 三种情形是本任务的硬判据：干净仓库 exit 0 / 人工改坏 A → FAIL + exit 1 /
// 缺状态文件 → I3 UNVERIFIABLE + exit 2。
//
// 夹具纪律照抄 cli_test.go：`newFixture` 已经设好 IDX_CONFIG_DIR（不读真实配置）
// 与 core.quotepath=true。这里只补一个"造状态文件"的工具。

// deepSrc 是夹具里那份代码的内容；它有导出声明，所以 A 非空（否则 I1 会走
// "两边都为空"那支，测不出比对是否真的发生）。
const deepSrc = "package main\n\n// Foo 做点事。\nfunc Foo() {}\n"

// stateDirOf 返回测试仓库的物理状态目录（§2.1：git 下是 `<git-dir>/idx`）。
func stateDirOf(t *testing.T, f *fixture) string {
	t.Helper()
	return filepath.Join(f.git("rev-parse", "--absolute-git-dir"), "idx")
}

// writeStateFiles 造两份状态文件。存在性就是 I3 的判定依据（§2：它们不随克隆传播），
// 内容留空也够——"有记录即算未静默丢失"。
func writeStateFiles(t *testing.T, f *fixture, retired, rejected string) string {
	t.Helper()
	dir := stateDirOf(t, f)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("建状态目录: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "retired.tsv"), []byte(retired), 0o600); err != nil {
		t.Fatalf("写 retired.tsv: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rejected.tsv"), []byte(rejected), 0o600); err != nil {
		t.Fatalf("写 rejected.tsv: %v", err)
	}
	return dir
}

// contractOf 从内容从零重算契约（期望值来自 extract，不是从被测实现反推）。
func contractOf(t *testing.T) string {
	t.Helper()
	c := extract.Contract([]byte(deepSrc), extract.LangGo)
	if c == "" {
		t.Fatal("夹具坏了：这份源码必须有导出声明，否则 I1 什么也没比对")
	}
	return c
}

// deepLines 把 --deep 的 stdout 拆成行；首尾空行不算。
func deepLines(out string) []string { return lines(out) }

func TestVerifyDeepCleanRepoExitsZero(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+contractOf(t)))
	writeStateFiles(t, f, "", "")

	code, out, errb := f.run("verify", "--deep")
	if code != exitOK {
		t.Fatalf("干净仓库 + 状态文件在 → exit 0，实际 %d\nstdout:\n%s\nstderr:\n%s", code, out, errb)
	}

	got := deepLines(out)
	// 9 条不变量 + 1 行汇总（I6 不在 G10 的名单里，顺序也不含它）。
	if len(got) != 10 {
		t.Fatalf("应输出 9 条不变量 + 1 行汇总，实际 %d 行:\n%s", len(got), out)
	}
	wantOrder := []string{"I1", "I2", "I3", "I4", "I5", "I5′", "I7′", "I8", "I9"}
	for i, id := range wantOrder {
		if !strings.HasPrefix(got[i], id+" ") {
			t.Errorf("第 %d 行应以 %q 开头（顺序固定），实际 %q", i+1, id, got[i])
		}
	}
	// 可机械断言的三条：干净仓库上全 PASS。
	for i := 0; i < 3; i++ {
		if !strings.HasPrefix(got[i], wantOrder[i]+" PASS ") {
			t.Errorf("%s 在干净仓库上应 PASS，实际 %q", wantOrder[i], got[i])
		}
	}
	// 六条运行间性质：必须 UNVERIFIABLE，一条都不许 PASS（G10 的核心裁决）。
	for i := 3; i < 9; i++ {
		if !strings.Contains(got[i], " UNVERIFIABLE ") {
			t.Errorf("%s 必须报 UNVERIFIABLE（运行间性质），实际 %q", wantOrder[i], got[i])
		}
		if strings.Contains(got[i], " PASS ") {
			t.Errorf("%s 绝不能报 PASS（G10：把无法判定伪装成通过），实际 %q", wantOrder[i], got[i])
		}
	}
	if want := "DEEP PASS 3 / FAIL 0 / UNVERIFIABLE 6"; got[9] != want {
		t.Errorf("汇总行不符:\n 得到 %q\n 期望 %q", got[9], want)
	}
	if errb != "" {
		t.Errorf("干净时 stderr 应为空，实际 %q", errb)
	}
}

func TestVerifyDeepCorruptAFailsWithExitOne(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	// 人工改坏 A：写一个与重算结果不同的契约。
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: func Bar()"))
	writeStateFiles(t, f, "", "")

	code, out, _ := f.run("verify", "--deep")
	if code != exitDrift {
		t.Fatalf("A 与重算结果不同 → exit 1（只有 exit 1 阻断），实际 %d\n%s", code, out)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[0], "I1 FAIL ") {
		t.Errorf("首行应为 I1 FAIL，实际 %q", got[0])
	}
	// Detail 要具体：点出是哪个文件、两边分别是什么（§8 的"逐字比对"）。
	for _, want := range []string{"a.go", "func Bar()"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("I1 的说明应包含 %q，实际 %q", want, got[0])
		}
	}
	if want := "DEEP PASS 2 / FAIL 1 / UNVERIFIABLE 6"; got[9] != want {
		t.Errorf("汇总行不符：得到 %q，期望 %q", got[9], want)
	}
}

// 缺状态文件的仓库：I3 **必须** UNVERIFIABLE + exit 2。
// 这条是 G10 的核心：状态文件不随克隆传播（§2），新克隆上"有没有 S 被静默丢失"
// 无从判定；报 PASS 就是给一个可能已经丢过约束的索引盖章。
func TestVerifyDeepMissingStateFilesReportsI3Unverifiable(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+contractOf(t)))
	// **不建**状态文件（等价于全新克隆）。

	code, out, _ := f.run("verify", "--deep")
	if code != exitUnknown {
		t.Fatalf("I3 判不了 → exit 2，实际 %d\n%s", code, out)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[2], "I3 UNVERIFIABLE ") {
		t.Fatalf("第三条应为 I3 UNVERIFIABLE，实际 %q", got[2])
	}
	if !strings.Contains(got[2], "不随克隆传播") {
		t.Errorf("I3 的说明应点明原因（§2：不随克隆传播），实际 %q", got[2])
	}
	if want := "DEEP PASS 2 / FAIL 0 / UNVERIFIABLE 7"; got[9] != want {
		t.Errorf("汇总行不符：得到 %q，期望 %q", got[9], want)
	}
}

// --quiet 与 --deep 可共存：抑制 stdout，exit code 不变（沿用既有 verify --quiet 语义）。
func TestVerifyDeepQuietSuppressesOutput(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+contractOf(t)))
	writeStateFiles(t, f, "", "")

	loud, outLoud, _ := f.run("verify", "--deep")
	quiet, outQuiet, _ := f.run("verify", "--deep", "--quiet")
	if quiet != loud {
		t.Errorf("--quiet 不该改变 exit code：%d vs %d", quiet, loud)
	}
	if outQuiet != "" {
		t.Errorf("--quiet 应抑制 stdout，实际 %q", outQuiet)
	}
	if outLoud == "" {
		t.Fatal("不带 --quiet 时必须有输出（否则上一条断言无意义）")
	}
}

// INDEX.md 不存在 → **沿用既有前置门语义**（放行 + 引导），不进入 deep 检查。
func TestVerifyDeepKeepsGateSemanticsWhenNotIndexed(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	f.commit("init")

	code, out, _ := f.run("verify", "--deep")
	if code != exitOK {
		t.Fatalf("未建立索引时 verify 放行（PRD §8），实际 %d\n%s", code, out)
	}
	if !strings.Contains(out, "未建立索引") {
		t.Errorf("应打印引导，实际 %q", out)
	}
	if strings.Contains(out, "DEEP ") {
		t.Errorf("前置门不过时不该进入 deep 检查，实际 %q", out)
	}
}

// --deep 是**只读**的（I9 的精确版）：不写 INDEX.md、不写状态目录里的任何东西。
func TestVerifyDeepWritesNothing(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+contractOf(t)))
	dir := writeStateFiles(t, f, "2026-10-13T00:00:00+08:00\tsrc/x.go\t锚点消失\t旧约束 @x\n", "")

	beforeIndex := f.read(indexFileName)
	beforeState := snapshotTree(t, dir)

	if code, out, errb := f.run("verify", "--deep"); code != exitOK {
		t.Fatalf("夹具应当是干净仓库，实际 exit=%d\n%s\n%s", code, out, errb)
	}

	if after := f.read(indexFileName); after != beforeIndex {
		t.Error("--deep 不该改动 INDEX.md")
	}
	after := snapshotTree(t, dir)
	if len(after) != len(beforeState) {
		t.Fatalf("--deep 不该在状态目录里新建/删除文件: before=%v after=%v", keysOf(beforeState), keysOf(after))
	}
	for p, sum := range beforeState {
		if after[p] != sum {
			t.Errorf("--deep 改动了状态文件 %s", p)
		}
	}
}

// 骨架条目（有导出声明但没有 A 段，D21 的降级路径）→ I1 **UNVERIFIABLE**，
// 不许报 PASS：一份从没生成过 A 的索引不能被盖章说"A 是对的"。
func TestVerifyDeepSkeletonEntryIsUnverifiable(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	writeStateFiles(t, f, "", "")

	code, out, _ := f.run("verify", "--deep")
	if code != exitUnknown {
		t.Fatalf("I1 判不了 → exit 2，实际 %d\n%s", code, out)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[0], "I1 UNVERIFIABLE ") {
		t.Fatalf("骨架条目的 I1 应为 UNVERIFIABLE，实际 %q", got[0])
	}
	if !strings.Contains(got[0], "a.go") {
		t.Errorf("说明里应点出是哪个条目，实际 %q", got[0])
	}
}

// I2 由条目之间的 R 双射决定：索引里正反两侧对不上 → FAIL + exit 1。
func TestVerifyDeepReportsI2Violation(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n\nimport \"fmt\"\n\nfunc Foo() { fmt.Println(1) }\n")
	f.write("b.go", "package main\n\nfunc Bar() {}\n")
	head := f.commit("init")
	ca := extract.Contract([]byte(f.read("a.go")), extract.LangGo)
	cb := extract.Contract([]byte(f.read("b.go")), extract.LangGo)
	// a 说"我引用 b"，但 b 的反向引用里没有 a → 双射缺一半。
	f.writeIndex(head, defaultCov(),
		entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+ca, "R: b.go")+
			"\n"+
			entryBlock("b.go", f.blobDigest("b.go"), "F: 入口", "A: "+cb))
	writeStateFiles(t, f, "", "")

	code, out, _ := f.run("verify", "--deep")
	if code != exitDrift {
		t.Fatalf("I2 违反 → exit 1，实际 %d\n%s", code, out)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[1], "I2 FAIL ") {
		t.Fatalf("第二条应为 I2 FAIL，实际 %q", got[1])
	}
	for _, want := range []string{"a.go", "b.go"} {
		if !strings.Contains(got[1], want) {
			t.Errorf("I2 的说明应具体到路径，缺少 %q：%q", want, got[1])
		}
	}
}

// ── 测试工具 ────────────────────────────────────────────────────

// snapshotTree 记录一棵目录树里每个文件的 sha256（相对路径 → 摘要），
// 用来断言"没写过任何东西"。
func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		rel, _ := filepath.Rel(dir, p)
		sum := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 %s: %v", dir, err)
	}
	return out
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// ── 口径分支：不许"静默跳过"，也不许"真空通过" ────────────────────

// 覆盖集合外的条目（ORPHAN，§9.2 的正常状态）**不参与 I1**，但跳过这件事
// 必须写进说明——静默跳过就是"把无法判定伪装成通过"的另一种形态。
func TestVerifyDeepSkipsOrphanEntries(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(),
		entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+contractOf(t))+
			"\n"+
			entryBlock("gone.go", "0123456789ab", "F: 文件已删"))
	writeStateFiles(t, f, "", "")

	code, out, _ := f.run("verify", "--deep")
	if code != exitOK {
		t.Fatalf("ORPHAN 是正常状态，不该影响 exit（实际 %d）:\n%s", code, out)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[0], "I1 PASS ") {
		t.Fatalf("a.go 应当比对上 → I1 PASS，实际 %q", got[0])
	}
	if !strings.Contains(got[0], "1 条条目不参与") {
		t.Errorf("跳过 ORPHAN 这件事必须写在说明里（不许静默），实际 %q", got[0])
	}
}

// 空的条目区（标记有效、条目一条没有）→ I1/I2 都**没有可比的条目**，
// 必须报 UNVERIFIABLE 而不是"成立"：那是最典型的真空 PASS。
func TestVerifyDeepEmptyIndexIsUnverifiable(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), "") // 标记在，条目区为空
	writeStateFiles(t, f, "", "")

	code, out, _ := f.run("verify", "--deep")
	if code != exitUnknown {
		t.Fatalf("没有可比条目 → exit 2，实际 %d\n%s", code, out)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[0], "I1 UNVERIFIABLE ") {
		t.Errorf("I1 应以 UNVERIFIABLE 报「没有可比条目」，实际 %q", got[0])
	}
	if !strings.HasPrefix(got[1], "I2 UNVERIFIABLE ") {
		t.Errorf("I2 应以 UNVERIFIABLE 报「没有可比条目」，实际 %q", got[1])
	}
}

// 条目在覆盖集合内、但在 marker.SrcID 那个状态里读不出内容 → **UNVERIFIABLE**，
// 不报 FAIL："读不出来"与"内容变了"是两件事（PRD §8：绝不把无法判定当成没问题）。
//
// 顺带钉住" --deep 不跑漂移轴"：这个夹具的索引确实落后 HEAD，但 --deep 的结论
// 只关于"条目与它记录的那份源状态自不自洽"。
func TestVerifyDeepUnreadableContentIsUnverifiable(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	// 手工给 b.go 写条目——此刻 b.go 还不存在（下一步才加进来并提交）。
	f.writeIndex(head, defaultCov(),
		entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+contractOf(t))+
			"\n"+
			entryBlock("b.go", "0123456789ab", "F: 手写的", "A: func B()"))
	f.write("b.go", "package main\n\nfunc B() {}\n")
	f.commit("加 b.go")

	code, out, errb := f.run("verify", "--deep")
	if code != exitUnknown {
		t.Fatalf("有一条读不出内容 → exit 2，实际 %d\n%s\n%s", code, out, errb)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[0], "I1 UNVERIFIABLE ") {
		t.Fatalf("读不出内容必须报 UNVERIFIABLE（不是 FAIL），实际 %q", got[0])
	}
	if !strings.Contains(got[0], "b.go") {
		t.Errorf("说明里应点出是哪条条目读不出来，实际 %q", got[0])
	}
}

// 状态文件在但**读坏了**（列数不符）→ I3 报 UNVERIFIABLE：记录不可信比"没有记录"
// 更危险，这时给它一个 PASS 就是把坏掉的证据当成证据。
func TestVerifyDeepCorruptStateFileIsUnverifiable(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", deepSrc)
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口", "A: "+contractOf(t)))
	writeStateFiles(t, f, "这一行只有一列\n", "") // 四列格式被改坏

	code, out, _ := f.run("verify", "--deep")
	if code != exitUnknown {
		t.Fatalf("状态文件读不出来 → exit 2，实际 %d\n%s", code, out)
	}
	got := deepLines(out)
	if !strings.HasPrefix(got[2], "I3 UNVERIFIABLE ") {
		t.Fatalf("I3 应为 UNVERIFIABLE，实际 %q", got[2])
	}
	if !strings.Contains(got[2], "读不出来") {
		t.Errorf("说明里应点明状态文件读不出来，实际 %q", got[2])
	}
}

// joinCapped 是"一行输出不能无限长"的实现：超过上限要截断并报出总条数。
func TestJoinCapped(t *testing.T) {
	if got, want := joinCapped([]string{"a.go", "b.go"}, 3), "a.go；b.go"; got != want {
		t.Errorf("未超限时应原样连接：得到 %q，期望 %q", got, want)
	}
	got := joinCapped([]string{"a", "b", "c", "d", "e"}, 3)
	if !strings.HasPrefix(got, "a；b；c") {
		t.Errorf("只该取前 3 条，得到 %q", got)
	}
	if !strings.Contains(got, "共 5 条") {
		t.Errorf("截断后必须报出总条数（读者要知道还有多少），得到 %q", got)
	}
}

// dir backend（无 VCS）上的 --deep 同样是**零副作用**的。
//
// 这条专门盯 stat.tsv：I9 允许写它，但 --deep 的口径是一个字节都不写。
// 而 dir 的覆盖集合走 `cachedWalk` 时结尾必然 `statcache.Save()`——
// 所以 checkI1 刻意改用只读的 `Files` + `Evaluate` 现算（见 verify.go 的注释）。
func TestVerifyDeepDirBackendWritesNothing(t *testing.T) {
	// 两个环境变量都必须钉住：IDX_CONFIG_DIR 指向空目录 → 没有 [model] 段（D21 骨架路径）；
	// DEEPSEEK_API_KEY 清空 → 就算本机真配了 key，这里也不会发真实网络请求（TESTING §4.3）。
	t.Setenv("IDX_CONFIG_DIR", t.TempDir())
	t.Setenv("DEEPSEEK_API_KEY", "")

	f := newDirFixture(t)
	f.write("a.go", "package main\n") // 没有导出声明 → I1 两边都空 → PASS

	if code, out, errb := f.run("build"); code != exitOK {
		t.Skipf("dir 上的 build 当前不可用（exit %d）:\n%s\n%s", code, out, errb)
	}

	// 造两份状态文件：否则 I3 会（正确地）报 UNVERIFIABLE —— 这一条测的是只读，
	// 不是 I3 的判定（那三种情形在 git 夹具里已经覆盖）。
	stateDir := filepath.Join(f.root, ".idx")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatalf("建状态目录: %v", err)
	}
	for _, name := range []string{"retired.tsv", "rejected.tsv"} {
		if err := os.WriteFile(filepath.Join(stateDir, name), nil, 0o600); err != nil {
			t.Fatalf("写 %s: %v", name, err)
		}
	}

	// 删掉 build 留下的 stat.tsv：**这就是判据**——若 --deep 走 cachedWalk
	// （dir 的 snapshotCoverage 会走），它会把这个文件重新写出来。
	if err := os.Remove(filepath.Join(stateDir, "stat.tsv")); err != nil && !os.IsNotExist(err) {
		t.Fatalf("删 stat.tsv: %v", err)
	}
	before := snapshotTree(t, stateDir)

	code, out, _ := f.run("verify", "--deep")
	if code != exitOK {
		t.Fatalf("dir 上的干净索引 → exit 0，实际 %d\n%s", code, out)
	}
	if got := len(deepLines(out)); got != 10 {
		t.Errorf("应输出 9 条不变量 + 1 行汇总，实际 %d 行:\n%s", got, out)
	}

	after := snapshotTree(t, stateDir)
	if _, ok := after["stat.tsv"]; ok {
		t.Error("--deep 写回了 stat.tsv：说明 I1 又走回了 cachedWalk（它结尾必然 statcache.Save）")
	}
	if len(after) != len(before) {
		t.Errorf("--deep 不该在状态目录里增删文件: before=%v after=%v", keysOf(before), keysOf(after))
	}
	for p, sum := range before {
		if after[p] != sum {
			t.Errorf("--deep 改动了状态文件 %s", p)
		}
	}
}
