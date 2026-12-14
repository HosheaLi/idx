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

	"github.com/HosheaLi/idx/internal/version"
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
	case "sync":
		return runSync(args[1:], stdout, stderr)
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "repos":
		return runRepos(args[1:], stdout, stderr)
	case "cache":
		return runCache(args[1:], stdout, stderr)
	case "rules":
		return runRules(args[1:], stdout, stderr)
	case "-v", "--version":
		fmt.Fprintf(stdout, "idx %s\n", version.Version)
		return exitOK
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
  idx verify  [--repo P] [--quiet] [--release]               门禁语义：有漂移 exit 1；
                                                              --release 追加发布检查（F! 截断须为 0）
  idx sync    [--repo P] [--all] [--rev R]                   增量：只处理漂移文件
  idx build   [--repo P] [--rev R]                           全量重建
  idx init    [--repo P] [--hook] [--hook=off] [--agents=off]
                                                            接入：写 .idx.toml + AGENTS.md 指针 + 装提交门禁
  idx repos                                                  多仓库总览（零模型、零网络）
  idx repos rm [--keep-state] <name|path>...                 从本机仓库清单移除；默认清理
                                                            本地状态（不改 INDEX.md）
  idx cache   gc | stat                                      内容寻址缓存：清理与统计
  idx rules   [--repo P] [--json]                            查看生效的覆盖规则（后缀白名单等）
  idx rules   [--repo P] [--json] set-extensions <ext>...    整体替换后缀白名单，写回 <root>/.idx.toml
                                                             （只改 extensions，其余键与注释保留）
  idx --version                                              打印版本号

exit code：0 正常 / 1 有漂移或校验失败 / 2 无法判定 / 3 未建立索引或生成失败

数据源：git（需要 git ≥ 2.30）、svn（需要 svn ≥ 1.7）与 dir（无版本控制，零外部依赖）。
sync / build 生成 F/R/A/S 需要模型（~/.config/idx/config.toml 的 [model] 段）；
未配置模型时 build 写骨架条目（只有路径与摘要），sync 只更新摘要与标记。
idx verify --deep 逐条检查不变量：只机械断言 I1/I2/I3，其余六条是运行间性质、恒报 UNVERIFIABLE（不谎报通过）。`)
}
