package mcpserver_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/cmd"
	"github.com/HosheaLi/idx/internal/mcpserver"
)

// 本文件是 **tools/call** 的测试：三个只读工具的真路径。
//
// 期望值来自冻结的 CLI 契约（ARCHITECTURE §1.1 / §9.2 / §4.3）与手写夹具，
// **不来自实现**：例如 read 的第一行必须是 `^(CLEAN|STALE|UNVERIFIABLE|OVERDUE)`
// 那一套，而不是"实现里写了什么就断言什么"。

// toolEnvelope 是测试自己对 tools/call 响应的解析（不复用实现里的类型）。
type toolEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  *struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// callTool 按 MCP 的形状调一次工具：params = {name, arguments}。
func callTool(t *testing.T, name string, arguments any) toolEnvelope {
	t.Helper()
	params := map[string]any{"name": name}
	if arguments != nil {
		params["arguments"] = arguments
	}
	return callWithParams(t, params)
}

// callWithParams 直接把 params 原样塞进 tools/call（用来测畸形参数）。
func callWithParams(t *testing.T, params any) toolEnvelope {
	t.Helper()
	msg, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": params,
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, write := mcpserver.Run(msg)
	if !write {
		t.Fatal("tools/call 必须回响应（否则客户端永远等下去）")
	}
	var env toolEnvelope
	if err := json.Unmarshal(resp, &env); err != nil {
		t.Fatalf("响应不是合法 JSON: %v\n%s", err, resp)
	}
	if env.JSONRPC != "2.0" || string(env.ID) != "1" {
		t.Fatalf("响应缺 jsonrpc/id: %s", resp)
	}
	return env
}

// isError 取 isError 字段；result 缺失（不该发生）时报一个可读的失败，
// 而不是让测试 panic——panic 的堆栈会掩盖"到底哪条断言错了"。
func isError(t *testing.T, env toolEnvelope) bool {
	t.Helper()
	if env.Result == nil {
		t.Fatalf("响应缺 result（error=%+v）", env.Error)
	}
	return env.Result.IsError
}

// text 取工具结果的文本，并断言它符合 MCP 的形状：
// content 至少一条、type=text、非空；最后一行必须是 `exit code: N`。
func text(t *testing.T, env toolEnvelope) string {
	t.Helper()
	if env.Error != nil {
		t.Fatalf("期望工具结果，得到 JSON-RPC 错误 %d: %s", env.Error.Code, env.Error.Message)
	}
	if env.Result == nil {
		t.Fatal("响应缺 result")
	}
	if len(env.Result.Content) == 0 {
		t.Fatal("工具结果必须至少有一条 content")
	}
	for _, c := range env.Result.Content {
		if c.Type != "text" {
			t.Errorf("content.type = %q，期望 text", c.Type)
		}
		if strings.TrimSpace(c.Text) == "" {
			t.Error("content.text 为空：客户端会认为工具什么都没说")
		}
	}
	joined := env.Result.Content[0].Text
	last := joined[strings.LastIndex(joined, "\n")+1:]
	if !strings.HasPrefix(last, "exit code: ") {
		t.Errorf("结果文本的最后一行必须是 exit code（确定性层唯一的机器可读结论），得到 %q\n全文:\n%s", last, joined)
	}
	return joined
}

// **这条是 M4 的全部意义**（PRD §7 判据 3）：拿到条目时必然带上新鲜度警告，
// 而不是像 `cat` 那样把内容静默交出去。所以第一行必须是 `CLEAN `。
func TestToolsCall_idxRead_第一行是新鲜度头(t *testing.T) {
	root := newIndexedRepo(t)
	env := callTool(t, "idx_read", map[string]any{"repo": root, "paths": []string{fileMain}})

	if isError(t, env) {
		t.Fatalf("读一份干净的索引必须是成功结果，得到 isError=true:\n%s", text(t, env))
	}
	body := text(t, env)
	first := strings.SplitN(body, "\n", 2)[0]
	if !strings.HasPrefix(first, "CLEAN ") {
		t.Errorf("第一行必须是新鲜度头 `CLEAN …`（新鲜度先于内容），得到 %q\n全文:\n%s", first, body)
	}
	if !strings.HasSuffix(body, "exit code: 0") {
		t.Errorf("干净索引的 exit code 应为 0:\n%s", body)
	}
	// 条目正文要在头行之后（同一份内容，位置错了就等于没有警告）。
	if !strings.Contains(body, "## "+fileMain) {
		t.Errorf("结果里要有条目正文:\n%s", body)
	}
}

// 漂移时第一行必须是 STALE，且 **exit 1 不算错误**：它是一次成功执行的结论
// （"有漂移"），read 的头行里已经写着 STALE——把它映射成 isError=true
// 会让 agent 以为工具坏了，而它的正确反应是"索引旧了/文件变了"。
func TestToolsCall_idxRead_漂移时首行STALE且不算错误(t *testing.T) {
	root := driftedRepo(t)
	env := callTool(t, "idx_read", map[string]any{"repo": root, "paths": []string{fileMain}})

	if isError(t, env) {
		t.Fatalf("exit 1 是结论（有漂移）而不是错误，必须 isError=false:\n%s", text(t, env))
	}
	body := text(t, env)
	first := strings.SplitN(body, "\n", 2)[0]
	if !strings.HasPrefix(first, "STALE ") {
		t.Errorf("漂移时第一行必须是 `STALE …`，得到 %q\n全文:\n%s", first, body)
	}
	if !strings.HasSuffix(body, "exit code: 1") {
		t.Errorf("漂移时 exit code 应为 1:\n%s", body)
	}
}

// 多路径按**命令行参数顺序**输出（§4.1）——MCP 客户端按自己给的顺序读，
// 顺序变了它会把两个文件的条目配错。
func TestToolsCall_idxRead_多路径顺序(t *testing.T) {
	root := newIndexedRepo(t)
	env := callTool(t, "idx_read", map[string]any{"repo": root, "paths": []string{fileUtil, fileMain}})

	body := text(t, env)
	iUtil, iMain := strings.Index(body, "## "+fileUtil), strings.Index(body, "## "+fileMain)
	if iUtil < 0 || iMain < 0 {
		t.Fatalf("两个条目都要出现:\n%s", body)
	}
	if iUtil > iMain {
		t.Errorf("条目顺序必须与请求的路径顺序一致（先 %s 后 %s）:\n%s", fileUtil, fileMain, body)
	}
}

// status 的输出是冻结的"裁决行 + 六行"（§9.2 的实现口径）：顺序固定，E2E 才能逐行断言。
//
// 第 1 行必须是**裁决**。这条断言在 2026-10-15 之前是假的：那时第 1 行是
// STALE 行标签，而干净索引的行标签也叫 STALE——断言恒真，于是
// "干净索引的工具结果读起来像陈旧"这个缺陷被测了却测不出来（M2 冻结 §8 修订 R-1）。
func TestToolsCall_idxStatus_裁决行加六行(t *testing.T) {
	root := newIndexedRepo(t)
	env := callTool(t, "idx_status", map[string]any{"repo": root})
	if isError(t, env) {
		t.Fatalf("干净索引上 status 必须是成功结果:\n%s", text(t, env))
	}

	body := text(t, env)
	lines := strings.Split(body, "\n")
	// 去掉最后一行 exit code，正文恰好八行（裁决行 + GATE/FAILED/EXCLUDED 等七行）。
	if len(lines) != 9 {
		t.Fatalf("status 正文必须是 8 行（裁决行 + 七行），得到 %d 行:\n%s", len(lines)-1, body)
	}
	if !strings.HasPrefix(lines[0], "CLEAN ") {
		t.Errorf("干净索引的第 1 行必须是 CLEAN 裁决，得到 %q", lines[0])
	}
	// FAILED 是 M5 的 P6 从 GATE 里拆出来的独立一行（冻结修订 R-2）：
	// 它报的是"整文件失败"，与"闸门丢了一条约束"的后果相反。
	for i, want := range []string{"STALE", "MISSING", "ORPHAN", "UNVERIFIABLE", "GATE", "FAILED", "EXCLUDED"} {
		if !strings.HasPrefix(lines[i+1], want) {
			t.Errorf("第 %d 行必须以 %s 开头（§9.2 的固定顺序），得到 %q", i+2, want, lines[i+1])
		}
	}
	if !strings.HasSuffix(body, "exit code: 0") {
		t.Errorf("干净索引的 status 应为 exit 0:\n%s", body)
	}
}

// 有漂移时 status 也走 exit 1 → 仍是成功结果，且第一行明写 STALE。
func TestToolsCall_idxStatus_漂移时exit1不算错误(t *testing.T) {
	root := driftedRepo(t)
	env := callTool(t, "idx_status", map[string]any{"repo": root})

	if isError(t, env) {
		t.Fatalf("status 的 exit 1 是结论而不是错误:\n%s", text(t, env))
	}
	body := text(t, env)
	if !strings.HasPrefix(body, "STALE ") {
		t.Errorf("漂移时第一行必须是 STALE，得到:\n%s", body)
	}
	if !strings.HasSuffix(body, "exit code: 1") {
		t.Errorf("漂移时 exit code 应为 1:\n%s", body)
	}
}

// verify 用的是**提交↔提交**谓词（§3.4）：落后一次提交 → exit 1，
// stdout 一行 `索引未覆盖到 HEAD（src_id → head）`（§4.3 冻结文案），
// stderr 是修复命令。exit 1 仍是成功结果。
func TestToolsCall_idxVerify_漂移(t *testing.T) {
	root := driftedRepo(t)
	env := callTool(t, "idx_verify", map[string]any{"repo": root})

	if isError(t, env) {
		t.Fatalf("verify 的 exit 1（有漂移）不是错误:\n%s", text(t, env))
	}
	body := text(t, env)
	if !strings.HasPrefix(body, "索引未覆盖到 ") {
		t.Errorf("verify 漂移时必须给出 §4.3 冻结的结论行，得到:\n%s", body)
	}
	if !strings.Contains(body, "stderr:") {
		t.Errorf("stderr 里的修复命令必须一并给出（前面加一行 stderr:）:\n%s", body)
	}
	if !strings.HasSuffix(body, "exit code: 1") {
		t.Errorf("漂移时 exit code 应为 1:\n%s", body)
	}
	// 反面断言：verify 是覆盖谓词，**不碰工作区**，所以它的文案里不该出现
	// 工作区谓词的那几句（那是 read/status 的话）。
	if strings.Contains(body, "已变") {
		t.Errorf("verify 不得使用工作区谓词（§3.4 的死锁防线）:\n%s", body)
	}
}

// 覆盖到 HEAD 时 verify 的 stdout 是**空的**（§4.3）——结果文本里只剩 exit code。
func TestToolsCall_idxVerify_干净(t *testing.T) {
	root := newIndexedRepo(t)
	env := callTool(t, "idx_verify", map[string]any{"repo": root})
	if isError(t, env) {
		t.Fatalf("干净索引上 verify 必须成功:\n%s", text(t, env))
	}
	if got := text(t, env); got != "exit code: 0" {
		t.Errorf("verify 覆盖到 HEAD 时 stdout 应为空，文本只该有 exit code，得到 %q", got)
	}
}

// 环境问题（仓库路径不存在）→ exit 2 → isError=true，且 stderr 原文可见：
// agent 需要看到"哪个路径出错"才能自己纠正。
func TestToolsCall_不存在的仓库_isError(t *testing.T) {
	env := callTool(t, "idx_status", map[string]any{"repo": "/不存在-的-仓库-xyz"})
	if !isError(t, env) {
		t.Fatalf("exit 2（环境问题）必须映射成 isError=true:\n%s", text(t, env))
	}
	body := text(t, env)
	if !strings.Contains(body, "stderr:") || !strings.HasSuffix(body, "exit code: 2") {
		t.Errorf("环境问题要把 stderr 与 exit code 都带给调用方:\n%s", body)
	}
}

// 未建立索引：status 是 exit 3（PRD §8）→ isError=true；read 是 exit 2；
// verify **放行**（exit 0）——同一个现场三种降级语义，逐个钉住。
func TestToolsCall_未建立索引的三种降级(t *testing.T) {
	root := evalSymlinks(t, t.TempDir())
	git(t, "", "init", "-q", "-b", "main", root)
	writeFile(t, root, fileMain, mainV1)
	git(t, root, "add", "-A")
	gitCommit(t, root, "初始提交")

	status := callTool(t, "idx_status", map[string]any{"repo": root})
	if !isError(t, status) || !strings.HasSuffix(text(t, status), "exit code: 3") {
		t.Errorf("未建立索引时 status 是 exit 3 → isError=true:\n%s", text(t, status))
	}
	read := callTool(t, "idx_read", map[string]any{"repo": root, "paths": []string{fileMain}})
	if !isError(t, read) || !strings.HasSuffix(text(t, read), "exit code: 2") {
		t.Errorf("未建立索引时 read 是 exit 2 → isError=true:\n%s", text(t, read))
	}
	verify := callTool(t, "idx_verify", map[string]any{"repo": root})
	if isError(t, verify) {
		t.Errorf("未建立索引时 verify 必须放行（exit 0）:\n%s", text(t, verify))
	}
	if !strings.Contains(text(t, verify), "未建立索引") {
		t.Errorf("verify 放行时也要说明原因:\n%s", text(t, verify))
	}
}

// repo 省略 → 用**服务进程的工作目录**（不猜父目录，§8：不猜）。
func TestToolsCall_repo省略用工作目录(t *testing.T) {
	root := newIndexedRepo(t)
	t.Chdir(root)

	env := callTool(t, "idx_read", map[string]any{"paths": []string{fileMain}})
	if isError(t, env) {
		t.Fatalf("省略 repo 时必须在工作目录上工作，得到 isError=true:\n%s", text(t, env))
	}
	if first := strings.SplitN(text(t, env), "\n", 2)[0]; !strings.HasPrefix(first, "CLEAN ") {
		t.Errorf("省略 repo 时的第一行必须是新鲜度头，得到 %q", first)
	}
}

// ---- 参数校验：一律 -32602（JSON-RPC 的 Invalid params）----------------

func TestToolsCall_未知工具_32602(t *testing.T) {
	for _, name := range []string{"idx_sync", "idx_build", "idx_init", "随便什么", ""} {
		env := callTool(t, name, nil)
		if env.Error == nil || env.Error.Code != -32602 {
			t.Errorf("未暴露的工具 %q 必须回 -32602（不许退化成「跑点什么」），得到 %+v", name, env)
		}
	}
}

func TestToolsCall_idxRead缺paths_32602(t *testing.T) {
	for _, args := range []any{
		nil,                                 // arguments 整个缺失
		map[string]any{},                    // 空对象
		map[string]any{"paths": []string{}}, // 空数组
		map[string]any{"paths": "main.go"},  // 类型不对
		map[string]any{"paths": []any{1}},   // 元素类型不对
	} {
		env := callTool(t, "idx_read", args)
		if env.Error == nil || env.Error.Code != -32602 {
			t.Errorf("idx_read 的 paths 缺失/非法必须回 -32602（args=%v），得到 %+v", args, env)
		}
		if env.Error != nil && env.Error.Message == "" {
			t.Error("错误必须带可读信息")
		}
	}
}

func TestToolsCall_arguments不是对象_32602(t *testing.T) {
	for _, args := range []any{"不是对象", []any{1, 2, 3}, 42} {
		env := callTool(t, "idx_status", args)
		if env.Error == nil || env.Error.Code != -32602 {
			t.Errorf("arguments 不是对象时必须回 -32602（args=%v），得到 %+v", args, env)
		}
	}
}

func TestToolsCall_params不是对象_32602(t *testing.T) {
	for _, params := range []any{[]any{1, 2}, "字符串", 7} {
		env := callWithParams(t, params)
		if env.Error == nil || env.Error.Code != -32602 {
			t.Errorf("params 不是对象时必须回 -32602（params=%v），得到 %+v", params, env)
		}
	}
}

func TestToolsCall_空name_32602(t *testing.T) {
	env := callWithParams(t, map[string]any{"arguments": map[string]any{"repo": "."}})
	if env.Error == nil || env.Error.Code != -32602 {
		t.Errorf("缺 name 必须回 -32602，得到 %+v", env)
	}
}

// params 整个缺失（只有 method）也是 Invalid params——不能当"没有参数"放行，
// 那会让一次拼错的调用变成"在某个仓库上悄悄跑了点什么"。
func TestToolsCall_缺params_32602(t *testing.T) {
	resp, write := mcpserver.Run([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}`))
	if !write {
		t.Fatal("必须回响应")
	}
	var env toolEnvelope
	if err := json.Unmarshal(resp, &env); err != nil {
		t.Fatal(err)
	}
	if env.Error == nil || env.Error.Code != -32602 {
		t.Errorf("tools/call 缺 params 必须回 -32602，得到 %s", resp)
	}
}

// **薄包装的契约**：工具文本必须以 CLI 的 stdout **原文**开头，且 stderr 原文
// 完整出现、exit code 在最后——本层不许改写、截断或重排任何一行。
//
// 这条断言同时证伪"在这里复制一份 read 的逻辑"：一旦有人自己算新鲜度，
// 文本就会与 CLI 的输出出现差异（CLI 的输出由 cmd.Main 现场独立取到）。
func TestToolsCall_文本是CLI输出原文(t *testing.T) {
	root := driftedRepo(t)

	// 独立事实源：直接跑一次 CLI（夹具+期望值都不经过 mcpserver）。
	var out, errb bytes.Buffer
	if code := cmd.Main([]string{"read", "--repo", root, "--", fileMain}, &out, &errb); code != 1 {
		t.Fatalf("夹具前提：漂移时 read 应 exit 1，得到 %d\n%s", code, errb.String())
	}
	cliStdout := strings.TrimRight(out.String(), "\n")
	cliStderr := strings.TrimRight(errb.String(), "\n")

	env := callTool(t, "idx_read", map[string]any{"repo": root, "paths": []string{fileMain}})
	body := text(t, env)

	parts := []string{cliStdout}
	if cliStderr != "" {
		parts = append(parts, "stderr:", cliStderr)
	}
	parts = append(parts, "exit code: 1")
	if want := strings.Join(parts, "\n"); body != want {
		t.Errorf("文本形状必须是 [stdout 原文][stderr:][exit code] 三段:\n得到 %q\n期望 %q", body, want)
	}
	if !strings.HasPrefix(body, "STALE ") {
		t.Errorf("第一行必须是新鲜度头（stdout 原文在最前才做得到）:\n%s", body)
	}
}
