// Command idx-mcp 是 idx 的 MCP 服务端入口（M4）。
//
// 它只做一件事：把 stdin/stdout 交给 mcpserver.Serve，把返回的 exit code
// 交给 os.Exit。协议、参数拼装与结果包装都在 internal/mcpserver——那里能在
// 进程内逐字节断言（不必每次起进程），分层同 cmd/idx。
//
// 客户端配置示例（command + args，无需任何参数）：
//
//	{"mcpServers":{"idx":{"command":"idx-mcp"}}}
//
// 三个只读工具：idx_read / idx_status / idx_verify，全部等价于对应的
// `idx <cmd> --repo <repo>`；工作目录就是 MCP 客户端启动它时的工作目录。
package main

import (
	"os"

	"github.com/HosheaLi/idx/internal/mcpserver"
)

func main() {
	os.Exit(mcpserver.Serve(os.Stdin, os.Stdout))
}
