package mcpserver_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/mcpserver"
)

// 本文件是**协议层**的测试：帧、响应体与错误码。
//
// 全部进程内、零网络（TESTING §4.3 的"网络依赖用 mock"在这里是"根本不需要网络"）。
// 期望值来自规格文本（JSON-RPC 2.0 / MCP 的 stdio 传输 / task-21 冻结的响应形状），
// **不来自实现**——所以 initialize 与 tools/list 是逐字节断言。

// run 调一次 Run。
func run(msg string) (string, bool) {
	resp, write := mcpserver.Run([]byte(msg))
	return string(resp), write
}

// 下面是**测试侧**对规格的独立抄写：三个工具的描述与 schema、缺省协议版本。
//
// 刻意与实现里的常量分开写——逐字节断言的价值全在于"两份独立转录"，
// 复用实现里的常量就等于拿实现证明实现。
const (
	defaultProtocolVersion = "2025-06-18"

	readDescription   = "读取索引条目：新鲜度先于内容（第一行恒为 CLEAN/STALE 等新鲜度头，其后是分隔线与条目正文）。字段：F 职责、S 约束、A 对外契约、R 关系；F! 表示职责超长被截断（尾部已丢，别当完整），S? 表示模型推断（须自己核实）。等价于 idx read --repo REPO PATH…。"
	statusDescription = "漂移报告（零模型、零网络）：第 1 行是裁决（CLEAN/STALE），其后固定七行 STALE/MISSING/ORPHAN/UNVERIFIABLE/GATE/FAILED/EXCLUDED。注意第 1 行括号里的哈希是「索引覆盖点」，不是当前 HEAD（索引自身的提交会让 HEAD 前进一格，与 git rev-parse HEAD 不符属正常）。F! 截断与 S? 推断的计数只在 CLI 的 idx status --why 里，后缀非白名单等排除明细在 idx status --excluded。等价于 idx status --repo REPO。"
	verifyDescription = "门禁语义的只读校验：只用「提交↔提交」覆盖谓词，不碰工作区；覆盖到 HEAD 时 exit 0 且无输出，落后提交时 exit 1 并给出结论行。等价于 idx verify --repo REPO。"

	repoOnlySchema = `{"type":"object","properties":{"repo":{"type":"string","description":"项目路径；省略时用服务进程的工作目录"}}}`

	readSchema = `{"type":"object","properties":{` +
		`"repo":{"type":"string","description":"项目路径；省略时用服务进程的工作目录"},` +
		`"paths":{"type":"array","items":{"type":"string"},"minItems":1,"description":"相对项目根的路径，至少 1 个"}` +
		`},"required":["paths"]}`
)

// initialize 的响应形状是冻结的：原样回显客户端的 protocolVersion、
// capabilities 至少要声明 tools、serverInfo 固定 idx/0.0.1（版本号唯一来源 internal/version）。
//
// 逐字节断言的理由：这一条是客户端**唯一**的握手依据，字段名拼错
// （protocolVersion / serverInfo 是驼峰）或漏掉 capabilities 都会让它
// 认为服务端不可用，而错误信息只会是"初始化失败"。
func TestInitialize_逐字节(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"c","version":"1"}}}`
	want := `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"idx","version":"0.0.1"}}}`

	got, write := run(in)
	if !write {
		t.Fatal("initialize 必须回响应")
	}
	if got != want {
		t.Errorf("initialize 响应逐字节不符:\n得到 %s\n期望 %s", got, want)
	}
}

// protocolVersion **原样回显**客户端请求的值（连不认识的版本也回显）：
// 这层只暴露三个只读工具，协商失败比"声称支持一个没实现的版本"更糟——
// 后者会让客户端按新版本的假设发消息。缺省时给一个明确的默认值。
func TestInitialize_协议版本原样回显(t *testing.T) {
	for _, v := range []string{"2024-11-05", "2025-03-26", "2099-01-01"} {
		got, _ := run(`{"jsonrpc":"2.0","id":7,"method":"initialize","params":{"protocolVersion":"` + v + `"}}`)
		if !strings.Contains(got, `"protocolVersion":"`+v+`"`) {
			t.Errorf("必须原样回显 %q，得到 %s", v, got)
		}
	}

	// 没有 params / 没有 protocolVersion：仍然要给一个合法响应，
	// 而不是报错或漏字段（客户端会卡在握手）。
	for _, in := range []string{
		`{"jsonrpc":"2.0","id":8,"method":"initialize"}`,
		`{"jsonrpc":"2.0","id":8,"method":"initialize","params":{}}`,
	} {
		got, write := run(in)
		if !write {
			t.Fatalf("initialize 必须回响应: %s", in)
		}
		if !strings.Contains(got, `"protocolVersion":"`+defaultProtocolVersion+`"`) {
			t.Errorf("缺省时要用默认协议版本 %s，得到 %s", defaultProtocolVersion, got)
		}
	}
}

// tools/list 的响应形状同样冻结，且**逐字节**断言三个工具的
// name / description / inputSchema——它是客户端唯一能看到工具契约的地方，
// 而这三个工具的 schema 就是 M4 对外暴露的全部接口面。
func TestToolsList_逐字节(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	want := `{"jsonrpc":"2.0","id":2,"result":{"tools":[` +
		`{"name":"idx_read","description":"` + readDescription + `","inputSchema":` + readSchema + `},` +
		`{"name":"idx_status","description":"` + statusDescription + `","inputSchema":` + repoOnlySchema + `},` +
		`{"name":"idx_verify","description":"` + verifyDescription + `","inputSchema":` + repoOnlySchema + `}` +
		`]}}`

	got, write := run(in)
	if !write {
		t.Fatal("tools/list 必须回响应")
	}
	if got != want {
		t.Errorf("tools/list 响应逐字节不符:\n得到 %s\n期望 %s", got, want)
	}
}

// schema 的关键字段要有**结构化**断言，不能只有逐字节比较：
// 逐字节比较对"两边抄错同一个字"是盲的，而 required 少了 paths、
// minItems 少了 1 这类错误恰好表现为工具被调用成空 paths。
func TestToolsList_schema关键字段(t *testing.T) {
	got, _ := run(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)

	var env struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				InputSchema struct {
					Type       string `json:"type"`
					Properties map[string]struct {
						Type     string `json:"type"`
						MinItems int    `json:"minItems"`
					} `json:"properties"`
					Required []string `json:"required"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(got), &env); err != nil {
		t.Fatalf("响应不是合法 JSON: %v\n%s", err, got)
	}
	tools := env.Result.Tools
	if len(tools) != 3 {
		t.Fatalf("必须恰好暴露 3 个**只读**工具（sync/build 要花钱、且 R5 只许显式触发），得到 %d 个", len(tools))
	}
	byName := map[string]int{}
	for i, tool := range tools {
		byName[tool.Name] = i
	}
	for _, name := range []string{"idx_read", "idx_status", "idx_verify"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("缺工具 %s（暴露的工具: %v）", name, byName)
		}
	}
	// 反断言：写命令一个都不许出现。
	for _, banned := range []string{"idx_sync", "idx_build", "idx_init", "idx_cache"} {
		if _, ok := byName[banned]; ok {
			t.Errorf("不许暴露写命令 %s：MCP 客户端不该在用户不知情时花钱（R5）", banned)
		}
	}

	for _, tool := range tools {
		if tool.InputSchema.Type != "object" {
			t.Errorf("%s 的 inputSchema.type = %q，期望 object", tool.Name, tool.InputSchema.Type)
		}
		if tool.Description == "" {
			t.Errorf("%s 没有 description：客户端靠它决定什么时候调用", tool.Name)
		}
		if _, ok := tool.InputSchema.Properties["repo"]; !ok {
			t.Errorf("%s 缺 repo 参数", tool.Name)
		}
		switch tool.Name {
		case "idx_read":
			p, ok := tool.InputSchema.Properties["paths"]
			if !ok {
				t.Fatalf("idx_read 缺 paths 参数")
			}
			if p.Type != "array" || p.MinItems != 1 {
				t.Errorf("idx_read.paths 必须是 minItems=1 的 array，得到 %+v", p)
			}
			if len(tool.InputSchema.Required) != 1 || tool.InputSchema.Required[0] != "paths" {
				t.Errorf("idx_read 必须要求 paths，得到 required=%v", tool.InputSchema.Required)
			}
		default:
			if len(tool.InputSchema.Required) != 0 {
				t.Errorf("%s 的参数都可省略（repo 缺省 = 服务进程工作目录），得到 required=%v",
					tool.Name, tool.InputSchema.Required)
			}
			if len(tool.InputSchema.Properties) != 1 {
				t.Errorf("%s 只该有 repo 一个参数，得到 %v", tool.Name, tool.InputSchema.Properties)
			}
		}
	}
}

// ping 是 MCP **base protocol** 的工具（不属于任何 capability）：客户端可以在
// 任何时候用它探活，而我们无法通过 capabilities 声明"别 ping 我"。
// 回 -32601 会让一次探活被读成"服务端坏了"，所以必须回空结果。
func TestPing_回空结果(t *testing.T) {
	got, write := run(`{"jsonrpc":"2.0","id":42,"method":"ping"}`)
	if !write {
		t.Fatal("ping 必须回响应（客户端在等探活结果）")
	}
	if want := `{"jsonrpc":"2.0","id":42,"result":{}}`; got != want {
		t.Errorf("ping 响应逐字节不符:\n得到 %s\n期望 %s", got, want)
	}
	// 作为通知发来的 ping 仍然不许回。
	if _, write := run(`{"jsonrpc":"2.0","method":"ping"}`); write {
		t.Error("没有 id 的 ping 是通知，不许回响应")
	}
}

// 通知**绝不能**回响应（JSON-RPC 2.0：服务端不得回复通知）。
// 回一条空响应会让客户端的消息流错位——它按顺序配对响应，多出来的一条
// 会被当成下一个请求的答案。
func Test通知不回响应(t *testing.T) {
	for _, in := range []string{
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`,
		// 未知方法 + 没有 id 也是通知：同样不许回。
		`{"jsonrpc":"2.0","method":"不存在的通知"}`,
	} {
		got, write := run(in)
		if write {
			t.Errorf("通知必须不回响应，却回了 %s（输入 %s）", got, in)
		}
		if got != "" {
			t.Errorf("通知的响应必须是空，得到 %q", got)
		}
	}
}

// 未知方法（带 id 的请求）→ -32601，且 id 原样回显。
func Test未知方法_32601(t *testing.T) {
	got, write := run(`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`)
	if !write {
		t.Fatal("带 id 的未知方法必须回响应（否则客户端永远等下去）")
	}
	env := decodeError(t, got)
	if env.Error.Code != -32601 {
		t.Errorf("未知方法要用 -32601，得到 %d（%s）", env.Error.Code, env.Error.Message)
	}
	if string(env.ID) != "3" {
		t.Errorf("id 必须原样回显，得到 %s", env.ID)
	}
	if env.Result != nil {
		t.Errorf("错误响应不该带 result: %s", got)
	}
}

// 解析不了的行 → -32700，id 为 null（此时无从知道客户端的 id）。
func Test非法JSON_32700(t *testing.T) {
	for _, in := range []string{`{oops`, `{"jsonrpc":"2.0",`, `42`, `"一个字符串"`} {
		got, write := run(in)
		if !write {
			t.Errorf("解析失败必须回响应（否则客户端卡死）: %s", in)
			continue
		}
		env := decodeError(t, got)
		if env.Error.Code != -32700 {
			t.Errorf("%s 的解析错误码应为 -32700，得到 %d", in, env.Error.Code)
		}
		if string(env.ID) != "null" {
			t.Errorf("解析失败时 id 只能是 null，得到 %s", env.ID)
		}
		if !strings.Contains(got, `"jsonrpc":"2.0"`) {
			t.Errorf("响应必须是 JSON-RPC 2.0: %s", got)
		}
	}
}

// 空行与只有空白的行不产生响应：stdio 传输里它们只是分隔符。
func Test空行不产生响应(t *testing.T) {
	for _, in := range []string{"", "\n", "   ", "\t", "\r\n"} {
		if got, write := run(in); write {
			t.Errorf("空白输入 %q 不该产生响应，得到 %s", in, got)
		}
	}
}

// 每一个响应都必须带 id 字段（哪怕是 null）：MCP 客户端按 id 配对，
// 缺字段会被解析成"没有 id 的消息"，表现就是界面卡在等待。
func Test每个响应都带id(t *testing.T) {
	inputs := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":"abc","method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":9,"method":"未知"}`,
		`不是 JSON`,
	}
	for _, in := range inputs {
		got, write := run(in)
		if !write {
			t.Fatalf("这些输入都该有响应: %s", in)
		}
		var probe map[string]json.RawMessage
		if err := json.Unmarshal([]byte(got), &probe); err != nil {
			t.Fatalf("响应不是 JSON 对象: %v\n%s", err, got)
		}
		if _, ok := probe["id"]; !ok {
			t.Errorf("响应缺 id 字段: %s", got)
		}
	}

	// 字符串 id 必须原样回显（不能变成数字或加引号两次）。
	got, _ := run(`{"jsonrpc":"2.0","id":"abc","method":"tools/list"}`)
	if !strings.Contains(got, `"id":"abc"`) {
		t.Errorf("字符串 id 必须原样回显: %s", got)
	}
}

// errorEnvelope 是测试自己对错误响应的解析（**不复用实现里的类型**）。
type errorEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeError(t *testing.T, resp string) errorEnvelope {
	t.Helper()
	var env errorEnvelope
	if err := json.Unmarshal([]byte(resp), &env); err != nil {
		t.Fatalf("响应不是合法 JSON: %v\n%s", err, resp)
	}
	if env.JSONRPC != "2.0" {
		t.Errorf(`jsonrpc 必须是 "2.0"，得到 %q`, env.JSONRPC)
	}
	if env.Error.Message == "" {
		t.Errorf("错误响应必须带可读的 message: %s", resp)
	}
	return env
}

// 是对象但没有 method：JSON-RPC 的 Invalid Request（-32600），不是"未知方法"。
// 两者的区别对排查有用：前者是请求本身不合法，后者是服务端没实现。
func Test缺method_32600(t *testing.T) {
	got, write := run(`{"jsonrpc":"2.0","id":5}`)
	if !write {
		t.Fatal("带 id 的非法请求必须回响应")
	}
	env := decodeError(t, got)
	if env.Error.Code != -32600 {
		t.Errorf("缺 method 要用 -32600，得到 %d（%s）", env.Error.Code, env.Error.Message)
	}
	if string(env.ID) != "5" {
		t.Errorf("id 必须原样回显，得到 %s", env.ID)
	}
}
