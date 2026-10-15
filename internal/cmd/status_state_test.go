package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 切片 25：`status --why` 的状态明细（rejected.tsv 分类 / retired 待裁决 / F! / S? / 完整性警告）。
//
// 依据：ARCHITECTURE §6（`<时间>\t<文件>\t<闸门>\t<原文>`、`idx status` 尾部计数、
// `idx status --why` 出明细）、§4.2（`F!` 与 `S?` 的计数要求）、§7.3（待裁决队列 = retired.tsv）、
// docs/plan/M2-接口冻结.md D23（闸门列取值表）、D26/D27、D28（F 类 = 整文件失败，阻塞写标记）。
//
// 期望值来源：规格给出的列格式 + 手算的计数与路径列表，**不从实现反推**；
// 状态文件由夹具手写（不经 indexfile.AppendRejected），免得用实现给实现造期望值。

// statusLines 是 printStatus 恒定的行数：裁决行 + 七行 = 8 行，--why 的明细追加在它们之后
// （既有 E2E 逐行断言钉着这几行，别把明细混进去比）。
//
// 2026-10-15：6 → 7（裁决行，冻结修订 R-1）→ 8（GATE 拆出 FAILED，修订 R-2）。
// 这个常量是"行数口径"的单一定义处，所以改契约时只有这里要动——那些 --why 用例不必各改一遍。
const statusLines = 8

// whyLines 取出 --why 追加的明细行。
func whyLines(t *testing.T, out string) []string {
	t.Helper()
	ls := lines(out)
	if len(ls) < statusLines {
		t.Fatalf("status 至少应有 %d 行，实际 %d 行:\n%s", statusLines, len(ls), out)
	}
	return ls[statusLines:]
}

// stateDir 返回 fixture 仓库的物理状态目录（git 下是 `<git-dir>/idx`，§2.1）。
// 用 git 自己的 --absolute-git-dir 求值，不假设 `.git` 这个名字。
func (f *fixture) stateDir() string {
	f.t.Helper()
	return filepath.Join(f.git("rev-parse", "--absolute-git-dir"), "idx")
}

// writeState 在状态目录下手写一个状态文件。
func (f *fixture) writeState(name, content string) {
	f.t.Helper()
	dir := f.stateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// rejectedFixture 是 12 条手写记录，闸门列覆盖 D23/D28 点名的全部取值：
// G1×2、G2×1、G3×1，以及全部落"其他"的 S3:/S4:/BINARY/NONUTF8/READ/CACHE/F3:/F:。
// 手算：G1=2 G2=1 G3=1 其他=8，总数 12；F 类（整文件失败）= F3:非中文 + F:格式 = 2。
const rejectedFixture = "" +
	"2026-10-13T16:09:56+08:00\tgate/a.go\tG1\t@缺失\n" +
	"2026-10-13T16:09:57+08:00\tgate/b.go\tG1\t@弱\n" +
	"2026-10-13T16:09:58+08:00\tgate/c.go\tG2\t@id\n" +
	"2026-10-13T16:09:59+08:00\tgate/d.go\tG3\t枚举\n" +
	"2026-10-13T16:10:00+08:00\tgate/e.go\tS3:长度\t超长\n" +
	"2026-10-13T16:10:01+08:00\tgate/f.go\tS4:条数\t第三条\n" +
	"2026-10-13T16:10:02+08:00\tgate/g.go\tBINARY\t二进制\n" +
	"2026-10-13T16:10:03+08:00\tgate/h.go\tNONUTF8\t非法字节\n" +
	"2026-10-13T16:10:04+08:00\tgate/i.go\tREAD\t读不了\n" +
	"2026-10-13T16:10:05+08:00\tgate/j.go\tCACHE\t缓存损坏\n" +
	"2026-10-13T16:10:06+08:00\tgate/k.go\tF3:非中文\tEnglish\n" +
	"2026-10-13T16:10:07+08:00\tgate/l.go\tF:格式\t格式坏了\n"

// GATE 分类 + 完整性警告：闸门列按前缀分四桶，F 类单独警告一行（D28）。
func TestStatusWhyGateBreakdownAndIntegrity(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("b.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(),
		entryBlock("a.go", f.blobDigest("a.go"), "F: 入口")+
			entryBlock("b.go", f.blobDigest("b.go"), "F: 工具"))
	f.writeState("rejected.tsv", rejectedFixture)

	// 尾部计数改用 ReadRejected：12 条记录就报 12（旧实现按行数，遇到被改坏的
	// 状态文件会静默少数）。这一行是既有 E2E 钉着的格式，一个字节都不许动。
	code, out, errb := f.run("status")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, out, errb)
	}
	if !strings.Contains(out, "GATE         丢弃 10 条       ├ G1 2  ├ BINARY 1  ├ CACHE 1  └ 其他 6 条（6 种原因）（历史累计）") {
		t.Errorf("status 的 GATE 行：12 条记录里 2 条是 F 类（整文件失败），闸门/规则级是 10 条；"+
			"原因名要列得出来（M5 的 P6）：\n%s", out)
	}
	if !strings.Contains(out, "FAILED       整文件失败 2 条") {
		t.Errorf("F 类必须单开一行（它与闸门丢弃的后果相反）：\n%s", out)
	}

	code, out, _ = f.run("status", "--why")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitOK, out)
	}
	want := []string{
		"DIGEST_MISSING 0 个  -",
		// --why 是明细视图：**列全部原因**，不折叠成"其他"（status 行才折叠）。
		"GATE 丢弃 10 条  ├ G1 2  ├ BINARY 1  ├ CACHE 1  ├ G2 1  ├ G3 1  ├ NONUTF8 1  ├ READ 1  ├ S3:长度 1  └ S4:条数 1（历史累计）",
		"RETIRED 待裁决 0 条  -",
		"F! 截断 0 条  -",
		"S? 推断 0 条  -",
		"INTEGRITY 有整文件生成失败记录 2 条（这些文件没有条目，索引不完整）",
	}
	why := whyLines(t, out)
	if len(why) != len(want) {
		t.Fatalf("--why 应为 %d 行，实际 %d 行:\n%s", len(want), len(why), out)
	}
	for i, w := range want {
		if why[i] != w {
			t.Errorf("--why 第 %d 行:\n  实际 %q\n  期望 %q", i+1, why[i], w)
		}
	}
}

// retired 待裁决 + F! + S?：路径列表去重、按 INDEX.md 顺序、超 5 个用 `, ...`；
// 没有 F 类记录时**不打** INTEGRITY 行（它是"上次失败过"的警告，不是常态行）。
func TestStatusWhyRetiredTruncatedAndUncertain(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"a.go", "b.go", "c.go", "d.go"} {
		f.write(p, "package main\n")
	}
	head := f.commit("init")
	f.writeIndex(head, defaultCov(),
		// a.go：F 被截断（G3 三步升级的产物，§4.2）→ F! 截断 1 条。
		entryBlock("a.go", f.blobDigest("a.go"), "F!: 被截断的职责")+
			// b.go：两条推断约束 → S? 按**条**计数。
			entryBlock("b.go", f.blobDigest("b.go"), "F: 工具", "S?: 推断一", "S?: 推断二 @key")+
			// c.go：一条推断约束。
			entryBlock("c.go", f.blobDigest("c.go"), "F: 工具", "S?: 推断三")+
			// d.go：有锚点的确定约束，**不算** S?（反向对照）。
			entryBlock("d.go", f.blobDigest("d.go"), "F: 工具", "S: 有锚点 @anchor"))

	// 7 条退役记录，涉及 6 个不同文件（a.go 出现两次）→ 路径去重后 6 个，超 5 个截断。
	f.writeState("retired.tsv", ""+
		"2026-10-13T16:20:00+08:00\ta.go\t锚点消失\t@old1\n"+
		"2026-10-13T16:20:01+08:00\ta.go\t锚点消失\t@old2\n"+
		"2026-10-13T16:20:02+08:00\tb.go\t锚点消失\t@old3\n"+
		"2026-10-13T16:20:03+08:00\tc.go\t锚点消失\t@old4\n"+
		"2026-10-13T16:20:04+08:00\td.go\t锚点消失\t@old5\n"+
		"2026-10-13T16:20:05+08:00\te.go\t锚点消失\t@old6\n"+
		"2026-10-13T16:20:06+08:00\tf.go\t锚点消失\t@old7\n")

	code, out, errb := f.run("status", "--why")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\nstdout:\n%s\nstderr:\n%s", code, exitOK, out, errb)
	}
	want := []string{
		"DIGEST_MISSING 0 个  -",
		"GATE 丢弃 0 条  -",
		"RETIRED 待裁决 7 条  a.go, b.go, c.go, d.go, e.go, ...",
		"F! 截断 1 条  a.go",
		"S? 推断 3 条  b.go, c.go",
	}
	why := whyLines(t, out)
	if len(why) != len(want) {
		t.Fatalf("--why 应为 %d 行（无 F 类记录 → 无 INTEGRITY 行），实际 %d 行:\n%s", len(want), len(why), out)
	}
	for i, w := range want {
		if why[i] != w {
			t.Errorf("--why 第 %d 行:\n  实际 %q\n  期望 %q", i+1, why[i], w)
		}
	}
}

// 状态文件被改坏（列数不符 / 时间非法）→ --why 落一行明确提示，
// 不静默吞掉、也不让计数假装可信。
func TestStatusWhyBrokenStateFiles(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	// 三列（应为四列）+ 时间不是 RFC3339：两种改坏各一条。
	f.writeState("rejected.tsv", "2026-10-13T16:09:56+08:00\ta.go\tG1\n")
	f.writeState("retired.tsv", "昨天\ta.go\t锚点消失\t@x\n")

	code, out, errb := f.run("status")
	if code != exitOK {
		t.Fatalf("status 的 exit 不该受状态文件损坏影响，得到 %d\n%s", code, out)
	}
	// 读不出来时这一格必须是 `?` 而不是 0：PRD §8 点名的失败模式就是
	// "把『无法判定』当成『没问题』"（task-20 的裁决）。同时 stderr 要说明原因。
	if !strings.Contains(out, "GATE         丢弃 ? 条") || !strings.Contains(out, "FAILED       整文件失败 ? 条") {
		t.Errorf("损坏时 GATE 那一格应写 ?:\n%s", out)
	}
	if !strings.Contains(errb, "rejected.tsv") || !strings.Contains(errb, "计数不可信") {
		t.Errorf("stderr 应说明状态文件读不出来:\n%q", errb)
	}

	code, out, _ = f.run("status", "--why")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitOK, out)
	}
	why := whyLines(t, out)
	want := []string{
		"DIGEST_MISSING 0 个  -",
		"GATE 读取 rejected.tsv 失败: ",
		"RETIRED 读取 retired.tsv 失败: ",
		"F! 截断 0 条  -",
		"S? 推断 0 条  -",
	}
	if len(why) != len(want) {
		t.Fatalf("--why 应为 %d 行，实际 %d 行:\n%s", len(want), len(why), out)
	}
	for i, w := range want {
		switch i {
		case 1, 2:
			// 后半段是底层错误原文（含绝对路径），只钉前缀。
			if !strings.HasPrefix(why[i], w) {
				t.Errorf("--why 第 %d 行应以 %q 开头，实际 %q", i+1, w, why[i])
			}
		default:
			if why[i] != w {
				t.Errorf("--why 第 %d 行:\n  实际 %q\n  期望 %q", i+1, why[i], w)
			}
		}
	}
	// 损坏时必须指明"哪儿坏了"，否则这条提示对用户没有用。
	if !strings.Contains(why[1], "期望 4 列") {
		t.Errorf("rejected.tsv 的错误行应说明列数不符: %q", why[1])
	}
	if !strings.Contains(why[2], "RFC3339") {
		t.Errorf("retired.tsv 的错误行应说明时间格式: %q", why[2])
	}

	// --json：计数不可信 → 失败信封 + data:null，error 里两个文件都要点到。
	code, out, _ = f.run("status", "--json")
	if env := decodeJSON(t, out); code == exitOK {
		checkEnvelope(t, env, false)
		if env["data"] != nil {
			t.Errorf("计数不可信时 data 应为 null，实际 %#v", env["data"])
		}
		msg, _ := env["error"].(string)
		if !strings.Contains(msg, "rejected.tsv") || !strings.Contains(msg, "retired.tsv") {
			t.Errorf("error 应同时点到两个状态文件，实际 %q", msg)
		}
	}
}

// 状态目录里一个文件都没有（干净仓库）→ 五个常态行、路径段一律 `-`。
func TestStatusWhyNoStateFiles(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, _ := f.run("status", "--why")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitOK, out)
	}
	want := []string{
		"DIGEST_MISSING 0 个  -",
		"GATE 丢弃 0 条  -",
		"RETIRED 待裁决 0 条  -",
		"F! 截断 0 条  -",
		"S? 推断 0 条  -",
	}
	why := whyLines(t, out)
	if len(why) != len(want) {
		t.Fatalf("--why 应为 %d 行，实际 %d 行:\n%s", len(want), len(why), out)
	}
	for i, w := range want {
		if why[i] != w {
			t.Errorf("--why 第 %d 行:\n  实际 %q\n  期望 %q", i+1, why[i], w)
		}
	}
}

// 只有 retired.tsv 坏：GATE 那一格仍必须是数字（它的计数来自另一个文件），
// stderr 只说明 retired 那条，--why 的 RETIRED 行换成错误行。
// 反过来，rejected.tsv 坏时才把 GATE 那一格打成 `?`（见 TestStatusWhyBrokenStateFiles）。
func TestStatusWhyOnlyRetiredBroken(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	f.writeState("rejected.tsv", "2026-10-13T16:09:56+08:00\ta.go\tG1\t@缺失\n")
	f.writeState("retired.tsv", "昨天\ta.go\t锚点消失\t@x\n")

	code, out, errb := f.run("status")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitOK, out)
	}
	if !strings.Contains(out, "GATE         丢弃 1 条") {
		t.Errorf("rejected.tsv 可读时那一格应照常写数字:\n%s", out)
	}
	if !strings.Contains(errb, "retired.tsv") {
		t.Errorf("stderr 应说明是 retired.tsv 读不出来:\n%q", errb)
	}
	if strings.Contains(errb, "GATE 计数不可信") {
		t.Errorf("retired 坏了不该波及 GATE 计数的可信度:\n%q", errb)
	}

	_, out, _ = f.run("status", "--why")
	why := whyLines(t, out)
	want := []string{
		"DIGEST_MISSING 0 个  -",
		"GATE 丢弃 1 条  └ G1 1（历史累计）",
		"RETIRED 读取 retired.tsv 失败: ",
		"F! 截断 0 条  -",
		"S? 推断 0 条  -",
	}
	if len(why) != len(want) {
		t.Fatalf("--why 应为 %d 行，实际 %d 行:\n%s", len(want), len(why), out)
	}
	for i, w := range want {
		if i == 2 {
			if !strings.HasPrefix(why[i], w) {
				t.Errorf("--why 第 %d 行应以 %q 开头，实际 %q", i+1, w, why[i])
			}
			continue
		}
		if why[i] != w {
			t.Errorf("--why 第 %d 行:\n  实际 %q\n  期望 %q", i+1, why[i], w)
		}
	}

	// --json：只有 retired.tsv 读不出来时同样是失败信封（schema 无法表达"计数未知"），
	// 且 error 里只该点到 retired.tsv——rejected.tsv 是好的。
	code, out, _ = f.run("status", "--json")
	if env := decodeJSON(t, out); code == exitOK {
		checkEnvelope(t, env, false)
		if env["data"] != nil {
			t.Errorf("计数不可信时 data 应为 null，实际 %#v", env["data"])
		}
		msg, _ := env["error"].(string)
		if !strings.Contains(msg, "retired.tsv") || strings.Contains(msg, "rejected.tsv") {
			t.Errorf("error 只该点到 retired.tsv，实际 %q", msg)
		}
	}
}
