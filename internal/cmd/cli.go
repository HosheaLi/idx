// Package cmd 是 idx 的子命令实现与依赖装配层。
//
// 它只做三件事：解析参数、装配（Source / 覆盖规则 / INDEX.md）、把结果打到
// stdout/stderr 并给出 exit code。**所有判断逻辑都在 indexfile / drift / coverage 里**，
// 那些包是纯函数、零 IO（TESTING §2 的 S1/S2），因此可以单独被测满。
//
// 输出契约见 ARCHITECTURE §1.1（read）与 §9.2（status），逐字节冻结；
// E2E 断言的就是这里的字节。
package cmd

import (
	"flag"
	"fmt"
	"io"
)

// exit code 约定（PRD §8）。
//
//	0  正常
//	1  有漂移或校验失败 —— **只有它会阻断 pre-commit**（R8）
//	2  无法判定（环境问题）—— 钩子只警告不阻断
//	3  未建立索引 / 生成失败（可重试）
const (
	exitOK      = 0
	exitDrift   = 1
	exitUnknown = 2
	exitNoIndex = 3
	// exitGenFail 与 exitNoIndex 同值不是巧合：PRD §8 把 3 定义为"生成失败"，
	// 而 `status` 在未建立索引时也用它——两者都是"这次没结果，去跑 idx build"。
	exitGenFail = 3
)

// indexFileName 是索引本体在项目根的文件名（ARCHITECTURE §2）。
const indexFileName = "INDEX.md"

// Main 是 CLI 的唯一入口：args 不含程序名，返回进程 exit code。
//
// 抽出成函数（而不是直接写在 main 里）是为了让 E2E 能在进程内断言 stdout 与 exit code，
// 不必每次编译二进制。
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUnknown
	}
	switch args[0] {
	case "status":
		return runStatus(args[1:], stdout, stderr)
	case "read":
		return runRead(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "build":
		return runBuild(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		usage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "未知子命令 %q\n", args[0])
		usage(stderr)
		return exitUnknown
	}
}

// newFlagSet 建一个不自己打印用法的 FlagSet：用法错误只打一行，退出码一律 2。
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {}
	return fs
}

func usage(w io.Writer) {
	fmt.Fprint(w, `idx —— 代码索引服务

用法：
  idx status  [--repo P] [--why] [--excluded] [--worktree]   漂移报告（零模型、零网络）
  idx read    [--repo P] <path>...                           读条目：新鲜度先于内容
  idx verify  [--repo P] [--quiet]                           门禁语义：有漂移 exit 1
  idx build   [--repo P]                                     全量重建（写骨架条目，不调模型）

exit code：0 正常 / 1 有漂移或校验失败 / 2 无法判定 / 3 未建立索引或生成失败

数据源：git（需要 git ≥ 2.30）与 dir（无版本控制，零外部依赖）。
生成层（sync / 模型）属 M2；钩子与 idx init 在此之后。`)
}
