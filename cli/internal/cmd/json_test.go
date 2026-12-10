package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"
)

// 切片 28：`idx status --json`（G1）。schema 冻结在 docs/plan/M2-接口冻结.md §8
// （J1–J7 七条硬要求），exit code 与文本模式逐条一致（PRD §8）。
//
// 期望值来源：§8.1 的信封（success/data/error/meta + 失败时也有 JSON）、
// §8.2 的字段表（字段名、类型、含义）、PRD §8 的 exit code 表。
// 本文件先钉"结构与语义"（字段名/类型/空集合/失败路径/exit code/flag 交互），
// 逐字节的 schema 黄金样例见文件末尾的 TestStatusJSONGolden*。

// decodeJSON 只解 stdout（J6：stdout 只有 JSON，一个字节的多余文本都不许有）。
func decodeJSON(t *testing.T, out string) map[string]any {
	t.Helper()
	if !strings.HasPrefix(out, "{") {
		t.Fatalf("--json 的 stdout 必须是 JSON 对象，实际开头 %q", firstLines(out, 2))
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout 不是合法 JSON: %v\n%s", err, out)
	}
	return env
}

// jsonData 取信封里的 data 对象（失败时 data 可能是 null）。
func jsonData(t *testing.T, env map[string]any) map[string]any {
	t.Helper()
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("data 应为对象，实际 %#v（整份 %#v）", env["data"], env)
	}
	return data
}

// jsonArray 取一个数组字段；空集合必须是 `[]`（J1），所以用 `[]any{}` 判定。
func jsonArray(t *testing.T, data map[string]any, key string) []any {
	t.Helper()
	v, ok := data[key]
	if !ok {
		t.Fatalf("data 缺字段 %q：%#v", key, data)
	}
	arr, ok := v.([]any)
	if !ok {
		t.Fatalf("data[%q] 应是数组（空集合写 []），实际 %#v", key, v)
	}
	return arr
}

func jsonStr(t *testing.T, m map[string]any, key string) string {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("缺字段 %q：%#v", key, m)
	}
	s, ok := v.(string)
	if !ok {
		t.Fatalf("字段 %q 应是字符串，实际 %#v", key, v)
	}
	return s
}

func jsonNum(t *testing.T, m map[string]any, key string) int {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("缺字段 %q：%#v", key, m)
	}
	f, ok := v.(float64)
	if !ok {
		t.Fatalf("字段 %q 应是数字，实际 %#v", key, v)
	}
	return int(f)
}

func firstLines(s string, n int) string {
	ls := strings.SplitN(s, "\n", n+1)
	if len(ls) > n {
		ls = ls[:n]
	}
	return strings.Join(ls, "\n")
}

// 信封骨架 + meta.version（§8.1）。meta 的 version 是 1。
//
// meta.capabilities 是 2026-12-10 追加的**能力声明**：插件用 f_truncate_limit
// 判断手里的二进制是不是 P9 之前的旧口径（旧口径会把 F 截成 40 宽残句）。
// 契约值钉死成 100（字面量），改它等于改 §8.1，必须同时改文档与插件断言。
func checkEnvelope(t *testing.T, env map[string]any, wantSuccess bool) {
	t.Helper()
	success, ok := env["success"].(bool)
	if !ok {
		t.Fatalf("success 应是布尔，实际 %#v", env["success"])
	}
	if success != wantSuccess {
		t.Errorf("success = %v，期望 %v", success, wantSuccess)
	}
	meta, ok := env["meta"].(map[string]any)
	if !ok {
		t.Fatalf("meta 应是对象，实际 %#v", env["meta"])
	}
	if v := jsonNum(t, meta, "version"); v != 1 {
		t.Errorf("meta.version = %d，期望 1", v)
	}
	caps, ok := meta["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("meta.capabilities 应是对象，实际 %#v", meta["capabilities"])
	}
	if v := jsonNum(t, caps, "f_truncate_limit"); v != 100 {
		t.Errorf("meta.capabilities.f_truncate_limit = %d，期望 100（P9 硬上限）", v)
	}
	if wantSuccess {
		if env["error"] != nil {
			t.Errorf("成功时 error 应为 null，实际 %#v", env["error"])
		}
	} else {
		msg, ok := env["error"].(string)
		if !ok || msg == "" {
			t.Errorf("失败时 error 应有值，实际 %#v", env["error"])
		}
	}
}

// 干净仓库：success:true + status CLEAN + 所有集合是 `[]`（J1）而不是 null。
func TestStatusJSONClean(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	cov := defaultCov()
	f.writeIndex(head, cov, entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("status", "--json")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 %d\nstdout:%s\nstderr:%s", code, exitOK, out, errb)
	}
	env := decodeJSON(t, out)
	checkEnvelope(t, env, true)
	data := jsonData(t, env)

	if got := jsonStr(t, data, "status"); got != "CLEAN" {
		t.Errorf("status = %q，期望 CLEAN", got)
	}
	if got := jsonStr(t, data, "src_kind"); got != "git" {
		t.Errorf("src_kind = %q，期望 git", got)
	}
	if got := jsonStr(t, data, "src_id"); got != head {
		t.Errorf("src_id = %q，期望标记里的 %q", got, head)
	}
	if got := jsonStr(t, data, "cov"); got != cov {
		t.Errorf("cov = %q，期望 %q", got, cov)
	}
	// 标记里没有 model/prompt（骨架索引）→ 空串，不是缺字段（§8.2）。
	if got := jsonStr(t, data, "model"); got != "" {
		t.Errorf("model = %q，期望空串", got)
	}
	if got := jsonStr(t, data, "prompt"); got != "" {
		t.Errorf("prompt = %q，期望空串", got)
	}
	for _, key := range []string{"stale", "missing", "orphan", "digest_missing"} {
		if arr := jsonArray(t, data, key); len(arr) != 0 {
			t.Errorf("%s 应为空数组，实际 %#v", key, arr)
		}
	}
	// J1：空集合必须是 `[]`。Go 的 nil slice 默认 marshal 成 null。
	for _, key := range []string{"stale", "missing", "orphan", "digest_missing", "truncated_f"} {
		if !strings.Contains(out, `"`+key+`": []`) {
			t.Errorf("J1：%q 应写成 []，实际输出没有 `\"%s\": []`：\n%s", key, key, out)
		}
	}
	// J6：stdout 只有 JSON——六行文本报告一个字节都不许出现。
	if strings.Contains(out, "STALE        漂移") || strings.Contains(out, "GATE         丢弃") {
		t.Errorf("J6：stdout 混进了文本模式的报告:\n%s", out)
	}
}

// 漂移仓库：status STALE、stale 有路径、exit 1（与文本模式一致），success 仍为 true
// （查询成功完成；"有没有漂移"由 status/exit code 表达，不由 success 表达）。
//
// 注意 L1 的口径：默认 status 看的是**记录状态 ↔ HEAD**，工作区未提交的改动看不见
// （那是 --worktree/L2 的事，见 TestStatusJSONWorktreeSameSchema）。所以要 STALE
// 必须让 HEAD 前进一次。
func TestStatusJSONStale(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	f.write("a.go", "package main // 改了\n")
	// 只提交 a.go：INDEX.md 保持未跟踪，否则它会被提交进 HEAD 并出现在 EXCLUDED 里，
	// 让这条"只测漂移"的夹具多出一个与主题无关的计数。
	f.git("add", "a.go")
	f.git("commit", "--quiet", "-m", "再改一次")

	code, out, errb := f.run("status", "--json")
	if code != exitDrift {
		t.Fatalf("exit = %d，期望 %d\nstdout:%s\nstderr:%s", code, exitDrift, out, errb)
	}
	env := decodeJSON(t, out)
	checkEnvelope(t, env, true)
	data := jsonData(t, env)
	if got := jsonStr(t, data, "status"); got != "STALE" {
		t.Errorf("status = %q，期望 STALE", got)
	}
	if got := jsonStr(t, data, "src_id"); got != head {
		t.Errorf("src_id = %q，期望标记里那个旧提交 %q", got, head)
	}
	stale := jsonArray(t, data, "stale")
	if len(stale) != 1 || stale[0] != "a.go" {
		t.Errorf("stale = %#v，期望 [a.go]", stale)
	}
	if errb != "" {
		t.Errorf("--json 的 stderr 应为空（信息都在 JSON 里），实际 %q", errb)
	}
}

// OVERDUE（cov 不符）：J5——失败路径也必须产出 JSON；exit code 与文本模式一致（2）。
func TestStatusJSONOverdue(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	// 形状合法但与当前规则不符的 cov：模拟"用户改了 .idx.toml"。
	f.writeIndex(head, "000000000000", entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	code, out, errb := f.run("status", "--json")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 %d\nstdout:%s\nstderr:%s", code, exitUnknown, out, errb)
	}
	env := decodeJSON(t, out)
	checkEnvelope(t, env, false)
	data := jsonData(t, env)
	if got := jsonStr(t, data, "status"); got != "OVERDUE" {
		t.Errorf("status = %q，期望 OVERDUE", got)
	}
	// 标记还在：这几个字段是**标记里的原值**（机器据此定位"哪份索引过期了"）。
	if got := jsonStr(t, data, "src_id"); got != head {
		t.Errorf("src_id = %q，期望 %q", got, head)
	}
	if got := jsonStr(t, data, "cov"); got != "000000000000" {
		t.Errorf("cov = %q，期望标记里的 000000000000", got)
	}
	if msg, _ := env["error"].(string); !strings.Contains(msg, "覆盖规则已变更") {
		t.Errorf("error 应说明原因，实际 %q", msg)
	}
}

// 未建立索引：J5 的第二种失败路径；exit code 与文本模式一致（3），src_id 为空串（§8.2）。
func TestStatusJSONNotIndexed(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.commit("init")

	code, out, _ := f.run("status", "--json")
	if code != exitNoIndex {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitNoIndex, out)
	}
	env := decodeJSON(t, out)
	checkEnvelope(t, env, false)
	data := jsonData(t, env)
	if got := jsonStr(t, data, "status"); got != "未建立索引" {
		t.Errorf("status = %q，期望 未建立索引", got)
	}
	if got := jsonStr(t, data, "src_id"); got != "" {
		t.Errorf("未建立索引时 src_id 应为空串，实际 %q", got)
	}
	if got := jsonStr(t, data, "src_kind"); got != "git" {
		t.Errorf("src_kind 取现场探测值 git，实际 %q", got)
	}
	if msg, _ := env["error"].(string); msg != "未建立索引" {
		t.Errorf("error = %q，期望 未建立索引", msg)
	}
	if !strings.Contains(out, `"stale": []`) {
		t.Errorf("J1：失败路径的空集合同样要写 []：\n%s", out)
	}
}

// 标记损坏：J5 的第三种失败路径（不是"未建立索引"）。
func TestStatusJSONCorruptMarker(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.commit("init")
	// 有标记但不能用：JSON 损坏。
	f.write("INDEX.md", "# 代码索引\n\n<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\": -->\n\n## a.go 111111111111\n")

	code, out, _ := f.run("status", "--json")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitUnknown, out)
	}
	env := decodeJSON(t, out)
	checkEnvelope(t, env, false)
	if got := jsonStr(t, jsonData(t, env), "status"); got != "标记损坏" {
		t.Errorf("status = %q，期望 标记损坏", got)
	}
}

// UNVERIFIABLE：src_id 被 amend+gc 之后不可重算（PRD §8：exit 2，不谎报 CLEAN）。
func TestStatusJSONUnverifiable(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	old := f.commit("init")
	f.writeIndex(old, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	f.git("commit", "--quiet", "--amend", "-m", "改个提交信息")
	f.git("reflog", "expire", "--expire=now", "--all")
	f.git("gc", "--prune=now", "--quiet")

	code, out, _ := f.run("status", "--json")
	if code != exitUnknown {
		t.Fatalf("exit = %d，期望 %d\n%s", code, exitUnknown, out)
	}
	env := decodeJSON(t, out)
	checkEnvelope(t, env, false)
	data := jsonData(t, env)
	if got := jsonStr(t, data, "status"); got != "UNVERIFIABLE" {
		t.Errorf("status = %q，期望 UNVERIFIABLE", got)
	}
	if got := jsonStr(t, data, "src_id"); got != old {
		t.Errorf("src_id = %q，期望 %q", got, old)
	}
}

// J3：--json 与 --why/--excluded 同时给时**忽略后两者**，不是报错、也不改输出。
func TestStatusJSONIgnoresWhyAndExcluded(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	f.write("logo.png", "\x89PNG\r\n\x1a\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	f.writeState("rejected.tsv", "2026-10-13T16:09:56+08:00\ta.go\tG1\t@缺失\n")

	base, baseOut, _ := f.run("status", "--json")
	for _, extra := range [][]string{{"--why"}, {"--excluded"}, {"--why", "--excluded"}} {
		args := append([]string{"status", "--json"}, extra...)
		code, out, errb := f.run(args...)
		if code != base {
			t.Errorf("--json %v 的 exit = %d，期望与纯 --json 相同（%d）", extra, code, base)
		}
		if out != baseOut {
			t.Errorf("--json %v 应被忽略，输出却不同:\n--- 纯 --json ---\n%s\n--- 带 %v ---\n%s", extra, baseOut, extra, out)
		}
		if errb != "" {
			t.Errorf("--json %v 不该报错，stderr = %q", extra, errb)
		}
	}
}

// J4：--json 与 --worktree 可共存——口径（L1/L2）变，schema 不变。
func TestStatusJSONWorktreeSameSchema(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	// 工作区改动：L1 看不见，L2 看得见 —— 结论不同、schema 必须相同。
	f.write("a.go", "package main // 改了\n")

	codeL1, outL1, _ := f.run("status", "--json")
	dataL1 := jsonData(t, decodeJSON(t, outL1))
	codeL2, outL2, _ := f.run("status", "--json", "--worktree")
	dataL2 := jsonData(t, decodeJSON(t, outL2))

	keys := func(m map[string]any) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	if got, want := strings.Join(keys(dataL2), ","), strings.Join(keys(dataL1), ","); got != want {
		t.Errorf("--worktree 改变了 schema:\n L1 %s\n L2 %s", want, got)
	}
	if got := jsonStr(t, dataL1, "status"); got != "CLEAN" {
		t.Errorf("L1 应报 CLEAN（改动未提交），实际 %q", got)
	}
	if got := jsonStr(t, dataL2, "status"); got != "STALE" {
		t.Errorf("L2 应报 STALE，实际 %q", got)
	}
	if codeL1 != exitOK || codeL2 != exitDrift {
		t.Errorf("exit 应为 L1=0 / L2=1，实际 %d / %d", codeL1, codeL2)
	}
}

// J2：JSON 的数字与文本模式同源——同一份夹具上，JSON 的 gate/retired/truncated_f/uncertain_s
// 必须与 `--why` 那几行逐字对得上（不许各算一遍，否则会出现"文本 12、JSON 11"）。
func TestStatusJSONCountsMatchTextMode(t *testing.T) {
	f := newFixture(t)
	for _, p := range []string{"a.go", "b.go", "c.go"} {
		f.write(p, "package main\n")
	}
	head := f.commit("init")
	f.writeIndex(head, defaultCov(),
		entryBlock("a.go", f.blobDigest("a.go"), "F!: 被截断的职责")+
			entryBlock("b.go", f.blobDigest("b.go"), "F: 工具", "S?: 推断一", "S?: 推断二 @key")+
			entryBlock("c.go", f.blobDigest("c.go"), "F: 工具"))
	f.writeState("rejected.tsv", rejectedFixture)
	f.writeState("retired.tsv", ""+
		"2026-10-13T16:20:00+08:00\ta.go\t锚点消失\t@old1\n"+
		"2026-10-13T16:20:01+08:00\tb.go\t锚点消失\t@old2\n")

	code, out, _ := f.run("status", "--json")
	if code != exitOK {
		t.Fatalf("exit = %d，期望 0\n%s", code, out)
	}
	env := decodeJSON(t, out)
	data := jsonData(t, env)

	gate, ok := data["gate"].(map[string]any)
	if !ok {
		t.Fatalf("gate 应是对象，实际 %#v", data["gate"])
	}
	// 手算：rejectedFixture 12 条 = G1 2 + G2 1 + G3 1 + 其他 8；F 类 2。
	wantGate := map[string]int{
		"rejected": 12, "G1": 2, "G2": 1, "G3": 1, "other": 8, "file_failures": 2,
	}
	for k, w := range wantGate {
		if got := jsonNum(t, gate, k); got != w {
			t.Errorf("gate.%s = %d，期望 %d", k, got, w)
		}
	}
	retired, ok := data["retired"].(map[string]any)
	if !ok {
		t.Fatalf("retired 应是对象，实际 %#v", data["retired"])
	}
	if got := jsonNum(t, retired, "count"); got != 2 {
		t.Errorf("retired.count = %d，期望 2", got)
	}
	if got := jsonArray(t, retired, "paths"); len(got) != 2 || got[0] != "a.go" || got[1] != "b.go" {
		t.Errorf("retired.paths = %#v，期望 [a.go b.go]", got)
	}
	if got := jsonArray(t, data, "truncated_f"); len(got) != 1 || got[0] != "a.go" {
		t.Errorf("truncated_f = %#v，期望 [a.go]", got)
	}
	uncertain, ok := data["uncertain_s"].(map[string]any)
	if !ok {
		t.Fatalf("uncertain_s 应是对象，实际 %#v", data["uncertain_s"])
	}
	if got := jsonNum(t, uncertain, "count"); got != 2 {
		t.Errorf("uncertain_s.count = %d，期望 2（按条计）", got)
	}
	if got := jsonArray(t, uncertain, "paths"); len(got) != 1 || got[0] != "b.go" {
		t.Errorf("uncertain_s.paths = %#v，期望 [b.go]", got)
	}

	// 与文本模式逐字对照（同源判据）：--why 的行里出现同样的数字与路径。
	_, whyOut, _ := f.run("status", "--why")
	for _, line := range []string{
		// 文本的 GATE 行只算非 F 类（10 条），F 类 2 条由 FAILED 行与 INTEGRITY 行表达；
		// JSON 侧的 gate.rejected=12 / file_failures=2 与它们同源（J2）。
		"GATE 丢弃 10 条  ├ G1 2  ├ BINARY 1  ├ CACHE 1  ├ G2 1  ├ G3 1  ├ NONUTF8 1  ├ READ 1  ├ S3:长度 1  └ S4:条数 1（历史累计）",
		"RETIRED 待裁决 2 条  a.go, b.go",
		"F! 截断 1 条  a.go",
		"S? 推断 2 条  b.go",
		"INTEGRITY 有整文件生成失败记录 2 条（这些文件没有条目，索引不完整）",
	} {
		if !strings.Contains(whyOut, line) {
			t.Errorf("文本模式没有对应的行（J2 同源判据失败）：%q\n%s", line, whyOut)
		}
	}
}

// 状态文件存在但读不出来：schema 里没有"计数未知"的表示法，
// 所以整份响应判为不可用（success:false + data:null + error 说明原因），
// 但 exit code 仍与文本模式一致（PRD §8：绝不把"无法判定"当成"没问题"）。
func TestStatusJSONUnreadableStateFile(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	f.writeState("rejected.tsv", "2026-10-13T16:09:56+08:00\ta.go\tG1\n") // 三列，应为四列

	textCode, textOut, _ := f.run("status")
	if !strings.Contains(textOut, "GATE         丢弃 ? 条") {
		t.Fatalf("文本模式应把无法计数写成 ?，实际:\n%s", textOut)
	}

	code, out, errb := f.run("status", "--json")
	if code != textCode {
		t.Errorf("exit = %d，期望与文本模式一致（%d）", code, textCode)
	}
	env := decodeJSON(t, out)
	checkEnvelope(t, env, false)
	if env["data"] != nil {
		t.Errorf("计数不可信时 data 应为 null，实际 %#v", env["data"])
	}
	if msg, _ := env["error"].(string); !strings.Contains(msg, "rejected.tsv") {
		t.Errorf("error 应指明哪个状态文件坏了，实际 %q", msg)
	}
	// --json 下 stderr 保持干净：原因在 error 字段里，机器与人读的是同一份。
	if errb != "" {
		t.Errorf("--json 的 stderr 应为空，实际 %q", errb)
	}
}

// ── 逐字节黄金样例（J7：字段顺序 + 缩进 2 空格；J1：空集合写 []）────────────────
//
// cleanGolden 是 CLEAN 的**完整**期望文档，逐字抄自 §8.1/§8.2 并手工排版；
// 两个 %s 是 src_id 与 cov（这两项随夹具变化）。另外三种状态在这个骨架上
// 做**显式文本替换**（每处替换都对着规格写），而不是再抄三份——一份骨架
// 才能保证"四种状态的格式不可能各自漂移"。
const cleanGolden = `{
  "success": true,
  "data": {
    "status": "CLEAN",
    "src_kind": "git",
    "src_id": "%s",
    "cov": "%s",
    "model": "",
    "prompt": "",
    "stale": [],
    "missing": [],
    "orphan": [],
    "digest_missing": [],
    "gate": {
      "rejected": 0,
      "G1": 0,
      "G2": 0,
      "G3": 0,
      "other": 0,
      "file_failures": 0
    },
    "retired": {
      "count": 0,
      "paths": []
    },
    "truncated_f": [],
    "uncertain_s": {
      "count": 0,
      "paths": []
    },
    "excluded": {
      "total": 0,
      "over_size": 0,
      "minified": 0,
      "path_excluded": 0,
      "wrong_ext": 0,
      "wrong_ext_top": [],
      "wrong_ext_kinds": 0
    }
  },
  "error": null,
  "meta": {
    "version": 1,
    "capabilities": {
      "f_truncate_limit": 100
    }
  }
}
`

func TestStatusJSONGoldenClean(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	cov := defaultCov()
	f.writeIndex(head, cov, entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	_, out, _ := f.run("status", "--json")
	if want := fmt.Sprintf(cleanGolden, head, cov); out != want {
		t.Errorf("CLEAN 的 JSON 与黄金样例不符:\n--- 实际 ---\n%s\n--- 期望 ---\n%s", out, want)
	}
}

// TestStatusJSONWrongExtTopMatchesText 是 J2「数字只算一遍」在新增字段上的延续：
// JSON 的分布与文本 `--excluded` 的分布必须来自同一次求值、逐项相同。
// 两个渲染器各算一遍是这类漂移的经典形态（"上面说 .png 3、下面说 .png 2"）。
func TestStatusJSONWrongExtTopMatchesText(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	for _, p := range []string{"a.png", "b.png", "Info.plist", "x.xcconfig"} {
		f.write(p, "x")
	}
	head := f.commit("init")
	f.writeIndex(head, defaultCov(), entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	_, out, _ := f.run("status", "--json")
	data := jsonData(t, decodeJSON(t, out))
	ex, ok := data["excluded"].(map[string]any)
	if !ok {
		t.Fatalf("excluded 应是对象，实际 %#v", data["excluded"])
	}
	if got := jsonNum(t, ex, "wrong_ext"); got != 4 {
		t.Errorf("excluded.wrong_ext = %d，期望 4", got)
	}
	if got := jsonNum(t, ex, "wrong_ext_kinds"); got != 3 {
		t.Errorf("excluded.wrong_ext_kinds = %d，期望 3", got)
	}
	top := jsonArray(t, ex, "wrong_ext_top")
	want := []struct {
		ext string
		n   int
	}{{"png", 2}, {"plist", 1}, {"xcconfig", 1}}
	if len(top) != len(want) {
		t.Fatalf("wrong_ext_top 长度 = %d，期望 %d（%#v）", len(top), len(want), top)
	}
	for i, w := range want {
		item, ok := top[i].(map[string]any)
		if !ok {
			t.Fatalf("wrong_ext_top[%d] 应是对象，实际 %#v", i, top[i])
		}
		if got := jsonStr(t, item, "ext"); got != w.ext {
			t.Errorf("wrong_ext_top[%d].ext = %q，期望 %q", i, got, w.ext)
		}
		if got := jsonNum(t, item, "n"); got != w.n {
			t.Errorf("wrong_ext_top[%d].n = %d，期望 %d", i, got, w.n)
		}
	}

	// 同源：文本 `--excluded` 的分布行必须与 JSON 逐项一致。
	_, text, _ := f.run("status", "--excluded")
	wantLine := "后缀非白名单  4 个（不逐条列出） | top 后缀：.png 2、.plist 1、.xcconfig 1"
	if !strings.Contains(text, wantLine) {
		t.Errorf("文本分布与 JSON 不同源：\n%s\nwant 含：%s", text, wantLine)
	}
}

func TestStatusJSONGoldenStale(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	cov := defaultCov()
	f.writeIndex(head, cov, entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))
	f.write("a.go", "package main // 改了\n")
	f.git("add", "a.go")
	f.git("commit", "--quiet", "-m", "再改一次")

	// 三处与 CLEAN 不同：status、stale 数组有元素、（exit code 另测）。
	want := fmt.Sprintf(cleanGolden, head, cov)
	want = strings.Replace(want, `"status": "CLEAN"`, `"status": "STALE"`, 1)
	want = strings.Replace(want, `"stale": []`, "\"stale\": [\n      \"a.go\"\n    ]", 1)

	_, out, _ := f.run("status", "--json")
	if out != want {
		t.Errorf("STALE 的 JSON 与黄金样例不符:\n--- 实际 ---\n%s\n--- 期望 ---\n%s", out, want)
	}
}

func TestStatusJSONGoldenOverdue(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	cov := defaultCov()
	// 标记里的 cov 与当前规则不符 → OVERDUE（§1.1 的头行模板进 error 字段）。
	f.writeIndex(head, "000000000000", entryBlock("a.go", f.blobDigest("a.go"), "F: 入口"))

	want := fmt.Sprintf(cleanGolden, head, cov)
	want = strings.Replace(want, `"success": true`, `"success": false`, 1)
	want = strings.Replace(want, `"status": "CLEAN"`, `"status": "OVERDUE"`, 1)
	want = strings.Replace(want, `"cov": "`+cov+`"`, `"cov": "000000000000"`, 1)
	want = strings.Replace(want, `"error": null`,
		`"error": "OVERDUE 覆盖规则已变更（标记 000000000000，当前 `+cov+`） | 运行 idx build 重建索引"`, 1)

	_, out, _ := f.run("status", "--json")
	if out != want {
		t.Errorf("OVERDUE 的 JSON 与黄金样例不符:\n--- 实际 ---\n%s\n--- 期望 ---\n%s", out, want)
	}
}

func TestStatusJSONGoldenNotIndexed(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package main\n")
	head := f.commit("init")
	cov := defaultCov()

	// 没有标记 → src_id / cov / model / prompt 全为空串；src_kind 取现场探测值（§8.2）。
	want := fmt.Sprintf(cleanGolden, head, cov)
	want = strings.Replace(want, `"success": true`, `"success": false`, 1)
	want = strings.Replace(want, `"status": "CLEAN"`, `"status": "未建立索引"`, 1)
	want = strings.Replace(want, `"src_id": "`+head+`"`, `"src_id": ""`, 1)
	want = strings.Replace(want, `"cov": "`+cov+`"`, `"cov": ""`, 1)
	want = strings.Replace(want, `"error": null`, `"error": "未建立索引"`, 1)

	_, out, _ := f.run("status", "--json")
	if out != want {
		t.Errorf("未建立索引的 JSON 与黄金样例不符:\n--- 实际 ---\n%s\n--- 期望 ---\n%s", out, want)
	}
}

// errWriter 让写操作立即失败：真机上 stdout 断开不可复现，而"JSON 没写出去"
// 绝不能当成"输出成功"（否则管道里的消费者拿到空输入还以为命令成功了）。
type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("管道断了") }

func TestWriteStatusJSON_写出失败时报错(t *testing.T) {
	if err := writeStatusJSON(errWriter{}, nil, nil); err == nil {
		t.Error("写出失败时必须报错，不能静默当成输出成功")
	}
}

// 装配失败时连项目都拿不到（p == nil）且状态名定不出来（status == ""）：
// 信封里 data 必须是 null，而写失败仍要报错而不是假装成功。
func TestEmitStatusFailure_装配失败时data为null(t *testing.T) {
	var buf strings.Builder
	code := emitStatusFailure(&buf, io.Discard, nil, "", "读不了 INDEX.md", exitUnknown)
	if code != exitUnknown {
		t.Errorf("exit = %d，期望 %d", code, exitUnknown)
	}
	out := buf.String()
	env := decodeJSON(t, out)
	checkEnvelope(t, env, false)
	if env["data"] != nil {
		t.Errorf("连状态名都没有时 data 应为 null，实际 %#v", env["data"])
	}
	if msg, _ := env["error"].(string); msg != "读不了 INDEX.md" {
		t.Errorf("error = %q，期望原样带上失败原因", msg)
	}
}

func TestEmitStatusFailure_写出失败时报错(t *testing.T) {
	if code := emitStatusFailure(errWriter{}, io.Discard, nil, "", "x", exitDrift); code != exitUnknown {
		t.Errorf("写不出去时 exit = %d，期望 %d（不能假装成功）", code, exitUnknown)
	}
}
