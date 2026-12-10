package cmd

import (
	"strings"
	"testing"
)

// `idx verify --release` 的端到端用例（2026-12-10 发布事故的防回归）。
//
// 期望值来源：
//   - ARCHITECTURE §1 的命令面（`verify` 的 exit code 语义：0/1/2/3）；
//   - 本次事故的判据：索引 CLEAN、覆盖谓词为真，但 16 条 F 是旧口径（D22 的 40/55）
//     截断的残句——发布检查必须因此阻断；
//   - `F!` 的语义在 indexfile §4.2：写了 `F!:` 就是"这次 F 被截断"的事实，不能静默。
//
// 三种情形是硬判据：干净 exit 0 / 有 F! exit 1 / 未建索引 exit 3；
// 另加一条 flag 互斥（--deep 与 --release 问的不是同一件事）。

// releaseFixture 造一个覆盖谓词为真的干净仓库（INDEX.md 已写、src_id = HEAD）。
func releaseFixture(t *testing.T, fields ...string) *fixture {
	t.Helper()
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), fields...))
	return f
}

func TestVerifyReleaseClean(t *testing.T) {
	f := releaseFixture(t, "F: 入口")

	code, out, errb := f.run("verify", "--release")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\nstdout:%s\nstderr:%s", code, exitOK, out, errb)
	}
	if !strings.Contains(out, "发布检查通过") {
		t.Errorf("stdout 应报告发布检查通过，实际：%q", out)
	}
}

func TestVerifyReleaseBlocksTruncatedF(t *testing.T) {
	// F! 单独一条就够：它的存在说明 F 曾被截断，而 C0 路径会原样复用旧正文，
	// 不重建就永远不会自愈。
	f := releaseFixture(t, "F!: 说明本仓库含索引引擎与 DSH 插件两个独立")

	code, out, errb := f.run("verify", "--release")
	if code != exitDrift {
		t.Fatalf("exit = %d，期望 %d（有 F! 应阻断发布）\nstdout:%s\nstderr:%s", code, exitDrift, out, errb)
	}
	if !strings.Contains(errb, "F! 截断 1 条") {
		t.Errorf("stderr 应报出 F! 截断条数，实际：%q", errb)
	}
	if !strings.Contains(errb, "a.go") || !strings.Contains(errb, "sync --all") {
		t.Errorf("stderr 应给出路径与重建建议，实际：%q", errb)
	}
}

func TestVerifyReleaseRequiresIndex(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.commit("init")
	// 不写 INDEX.md：常规 verify 会放行（PRD §8），但发布检查不能。
	code, _, errb := f.run("verify", "--release")
	if code != exitNoIndex {
		t.Fatalf("exit = %d，期望 %d（未建索引时发布检查应失败）\nstderr:%s", code, exitNoIndex, errb)
	}
	if !strings.Contains(errb, "发布检查需要已建立的索引") {
		t.Errorf("stderr 应说明原因，实际：%q", errb)
	}
}

func TestVerifyReleaseRejectsDeepCombination(t *testing.T) {
	f := releaseFixture(t, "F: 入口")
	code, _, errb := f.run("verify", "--deep", "--release")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 %d（两个 flag 互斥）", code, exitUnknown)
	}
	if !strings.Contains(errb, "不能同时使用") {
		t.Errorf("stderr 应说明互斥，实际：%q", errb)
	}
}
