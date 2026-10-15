// Package mcpserver 把 `idx` 的读取层暴露成一个 MCP 服务端（M4）。
//
// **它只做参数拼装**：三个工具都以 `cmd.Main(args, stdout, stderr)` 的方式
// 跑一遍真正的 CLI，再把 stdout 原文与 exit code 包装成 MCP 的工具结果。
// 这里**不复制** read/status/verify 的任何判断——复制一份就等于把
// "新鲜度先于内容"（ARCHITECTURE §1.1）这条契约抄两遍，两份必然漂移，
// 而漂移的表现是 MCP 客户端拿到**没有新鲜度警告**的条目：
// 那正是这一层存在的反面（PRD §7 判据 3 的前提是"读取方走 idx read 而不是 cat"）。
//
// 只暴露三个**只读**工具：`sync` / `build` 会花钱，而 MCP 客户端不该在用户
// 不知情时花钱；"生成层只由显式命令触发"也是 R5。
//
// 传输是 stdio 上的 JSON-RPC 2.0，**一行一个 JSON 对象**：MCP 的 stdio 消息
// 不得含内嵌换行，所以帧就是行。零第三方依赖（只用 encoding/json 与 bufio）。
package mcpserver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/HosheaLi/idx/internal/version"
)

const (
	// serverName / serverVersion 出现在 initialize 的 serverInfo 里。
	// 版本号只有一处定义（internal/version），CLI 的 `idx --version` 读的是同一个常量。
	serverName    = "idx"
	serverVersion = version.Version

	// defaultProtocolVersion 只在客户端**没有**给 protocolVersion 时使用。
	// 客户端给了就原样回显（见 initializeResult）：本层实现的是一个稳定的
	// 子集（initialize / tools/list / tools/call），装作支持某个具体版本
	// 反而不如把客户端的版本原样还给它。
	defaultProtocolVersion = "2025-06-18"
)

// JSON-RPC 2.0 的标准错误码。
const (
	codeParseError     = -32700 // 这一行不是合法 JSON
	codeInvalidRequest = -32600 // 不是合法请求（缺 method）
	codeMethodNotFound = -32601 // 方法不认识
	codeInvalidParams  = -32602 // 参数不认识 / 缺必需项
)

// request 是一条 JSON-RPC 请求/通知。
//
// ID 用 json.RawMessage 是为了**原样回显**：id 可以是数字、字符串或 null，
// 转成 any 再序列化会改变形态（`1` 变 `1`，但大整数会丢精度），
// 而客户端按 id 配对响应——形态变了就配不上。
// 字段缺失时 len(ID)==0，据此区分"通知"（没有 id）与"id 为 null 的请求"。
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// response 是 JSON-RPC 响应。
//
// 字段顺序（jsonrpc → id → result → error）是**输出字节的一部分**：
// 逐字节断言依赖它，所以不要调整这里的字段顺序。
type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Run 处理**一行** JSON-RPC 消息，返回（要写出的响应, 是否需要写出）。
//
// 需要写出的第二返回值存在的唯一理由：通知不能回响应，而"不回"与
// "回一个空对象"在客户端看来完全不同——后者会让它的响应队列错位。
func Run(msg []byte) ([]byte, bool) {
	line := bytes.TrimSpace(msg)
	if len(line) == 0 {
		// 空行/纯空白行只是分隔符（stdio 传输里很常见），不是消息。
		return nil, false
	}

	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		// 解析失败时无从知道 id，按 JSON-RPC 2.0 用 null 回一条 -32700。
		return encode(failure(nil, codeParseError, "无法解析这一行 JSON: "+err.Error())), true
	}

	// 通知（没有 id）**绝不能**回响应。`notifications/*` 即使带着 id 也按通知处理：
	// 给通知回一条响应比不回更糟——客户端没有东西与它配对。
	if len(req.ID) == 0 || strings.HasPrefix(req.Method, "notifications/") {
		return nil, false
	}

	if req.Method == "" {
		return encode(failure(req.ID, codeInvalidRequest, "请求缺少 method 字段")), true
	}

	switch req.Method {
	case "initialize":
		return encode(success(req.ID, initialize(req.Params))), true
	case "tools/list":
		return encode(success(req.ID, toolsListResult{Tools: tools()})), true
	case "tools/call":
		result, rpcErr := callTool(req.Params)
		if rpcErr != nil {
			return encode(response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}), true
		}
		return encode(success(req.ID, result)), true
	case "ping":
		// MCP base protocol 的探活（不属于任何 capability，无法通过 capabilities
		// 声明"别 ping 我"）。必须回空结果：回 -32601 会让一次探活被读成"服务端坏了"。
		return encode(success(req.ID, struct{}{})), true
	default:
		return encode(failure(req.ID, codeMethodNotFound,
			"未知方法: "+req.Method+"（本服务端只提供 initialize / ping / tools/list / tools/call）")), true
	}
}

// initializeResult 是 initialize 的 result（§M4：原样回显协议版本）。
type initializeResult struct {
	ProtocolVersion string       `json:"protocolVersion"`
	Capabilities    capabilities `json:"capabilities"`
	ServerInfo      serverInfo   `json:"serverInfo"`
}

type capabilities struct {
	// 空结构体序列化成 `{}`：本服务端只提供 tools 一类能力。
	Tools struct{} `json:"tools"`
}

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// initialize 读客户端的 protocolVersion 并原样回显；缺省时用默认值。
func initialize(params json.RawMessage) initializeResult {
	version := defaultProtocolVersion
	if len(params) > 0 {
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		// params 不是对象时 Unmarshal 会失败——握手不该因此断掉，退回默认值。
		if err := json.Unmarshal(params, &p); err == nil && p.ProtocolVersion != "" {
			version = p.ProtocolVersion
		}
	}
	return initializeResult{
		ProtocolVersion: version,
		Capabilities:    capabilities{},
		ServerInfo:      serverInfo{Name: serverName, Version: serverVersion},
	}
}

// toolsListResult 是 tools/list 的 result。
type toolsListResult struct {
	Tools []toolDescriptor `json:"tools"`
}

// toolDescriptor 是一个工具的对外描述。InputSchema 用 json.RawMessage：
// schema 是**逐字节冻结**的输出，让它原样进入响应（不再被序列化一遍）。
type toolDescriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func success(id json.RawMessage, result any) response {
	return response{JSONRPC: "2.0", ID: id, Result: result}
}

func failure(id json.RawMessage, code int, message string) response {
	return response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}

// encode 序列化响应。
//
// 序列化失败在这里不可达（响应里只有我们自己构造的值：字符串、数字、
// 结构体与 RawMessage），但**绝不能 panic**：那会让整个 MCP 服务端死掉，
// 而客户端只会看到连接断开。
func encode(resp response) []byte {
	b, err := json.Marshal(resp)
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,` +
			`"error":{"code":-32603,"message":"内部错误：无法序列化响应"}}`)
	}
	return b
}

// maxMessageBytes 是单条消息的读入上限。
//
// 8 MiB 远大于任何合理的请求（tools/call 的参数就是几个路径），
// 它防的是"对端不是 MCP 客户端"或客户端发疯时把内存吃光。
const maxMessageBytes = 8 << 20

// Serve 在读端与写端之间跑一个 MCP 会话，直到读端 EOF。返回进程 exit code。
//
// 帧是**行**：一行一条 JSON-RPC 消息。每条响应之后**立即 Flush**——
// 客户端在等这一条响应，攒在缓冲区里就是死锁（这是 stdio 传输最常见的翻车点）。
//
// 退出码：读到 EOF（客户端正常关闭）→ 0；读端出错或写不出去（客户端断开、
// 单行超长）→ 1。服务端不做任何"重试"：对端已经不在了，重试没有意义。
func Serve(in io.Reader, out io.Writer) int {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64<<10), maxMessageBytes)

	w := bufio.NewWriter(out)
	for sc.Scan() {
		resp, write := Run(sc.Bytes())
		if !write {
			// 通知与空行：没有响应要写。
			continue
		}
		if _, err := w.Write(resp); err != nil {
			return 1
		}
		if err := w.WriteByte('\n'); err != nil {
			return 1
		}
		if err := w.Flush(); err != nil {
			return 1
		}
	}
	if err := sc.Err(); err != nil {
		// 读端出错（含单行超过 maxMessageBytes）：会话没有正常结束。
		return 1
	}
	return 0
}
