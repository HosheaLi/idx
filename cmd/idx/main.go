// Command idx 是代码索引服务的 CLI 入口。
//
// 它只做一件事：把 os.Args 交给 internal/cmd.Main，并把返回的 exit code 交给 os.Exit。
// 参数解析、装配与输出都在 internal/cmd——那里能在进程内测 E2E（stdout 与 exit code
// 都是可断言的返回值），不必每次编译二进制。分层见 ARCHITECTURE §10。
package main

import (
	"os"

	"github.com/HosheaLi/idx/internal/cmd"
)

func main() {
	os.Exit(cmd.Main(os.Args[1:], os.Stdout, os.Stderr))
}
