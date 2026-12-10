package cmd

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/indexfile"
	"github.com/HosheaLi/idx/internal/source/gitrepo"
	"github.com/HosheaLi/idx/internal/source/svnsrc"
)

// projectConfigName 是项目配置的文件名（§2.2：覆盖规则随项目走，所以它必须入库）。
const projectConfigName = ".idx.toml"

// hookMarker 是"这个钩子是 idx 装的"的唯一判据。
//
// 它同时承担三件事：重复安装的幂等判据、安全卸载的判据、以及**拒绝覆盖用户钩子**
// 的判据。用一行注释而不是文件权限 / 时间戳：那两样用户改一次就失准，
// 而注释是用户看得见、也删得掉的显式契约。
const hookMarker = "# idx-managed"

// hookScriptFor 生成装进 `<git-common-dir>/hooks/pre-commit` 的脚本。
//
// 四处设计：
//   - **写死 `bin` 的绝对路径**（PRD R9）：裸 `idx` 依赖 PATH，而 `go install`
//     落在 `$(go env GOPATH)/bin`（默认不在 PATH）、macOS GUI git 客户端的 PATH
//     只有 `/usr/bin:/bin:/usr/sbin:/sbin`——裸调会 127，**永久挡住所有提交**。
//   - **二进制缺失 / 不可执行 → 打警告 + exit 0 放行**（PRD R9 的同一条）：
//     工具没装不能成为卡住用户提交的理由。放行是这里唯一安全的方向。
//   - `IDX_VERIFY_HOOK` 守卫：钩子内**不再**触发钩子。这与 §1 实测的
//     "post-commit 内提交会失控递归"是同一类风险；这里跑的是只读的门禁，
//     守卫是纵深防御（也让用户能一眼看出这行是干什么的）。
//   - `verify --quiet`：**只有 exit 1 阻断提交**（R8）。exit 2/3
//     （无法判定 / 未建立索引）必须放行，否则 amend 一次就再也提交不了。
//     不吞错误、不重定向输出：门禁的提示要出现在用户的提交输出里。
func hookScriptFor(bin string) string {
	return `#!/bin/sh
` + hookMarker + `
# 由 idx init --hook 安装；卸载用 ` + "`idx init --hook=off`" + `，或直接删掉本文件。
# 幂等/归属判据是上面那行 "# idx-managed"：没有它的同名钩子，init 一律拒绝覆盖。
if [ -n "$IDX_VERIFY_HOOK" ]; then
  exit 0
fi
IDX_BIN=` + shellQuote(bin) + `
if [ ! -x "$IDX_BIN" ]; then
  echo "警告：idx 不在 $IDX_BIN（已删除或不可执行），本次跳过索引门禁；重跑 'idx init --hook' 可重装，卸载用 'idx init --hook=off'" >&2
  exit 0
fi
export IDX_VERIFY_HOOK=1
exec "$IDX_BIN" verify --quiet
`
}

// shellQuote 把路径包成单引号字面量；路径里若含单引号，按 POSIX 的标准做法替换成
// 四个字符的序列（单引号、反斜杠、单引号、单引号：先闭合、转义一个、再重开）。
//
// 为什么不用双引号：`$`、反引号、`\` 在双引号里仍然有特殊含义，而路径里出现它们
// 完全合法（`/Users/x/My Tools/`、`/tmp/a$b/`）。单引号是唯一对这些字符
// 语义中立的写法，代价只有"路径含单引号时"那一处转义。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// hookState 是目标钩子位置的三种状态。
type hookState int

const (
	hookAbsent  hookState = iota // 没有这个文件
	hookManaged                  // 有，且是 idx 装的（带标记）
	hookForeign                  // 有，但不是 idx 装的 —— **绝不覆盖**
)

// errForeignHook 表示目标位置已有用户自己的钩子。调用方映射成 exit 2。
var errForeignHook = errors.New("已存在非 idx 安装的 pre-commit 钩子")

// runInit 实现 `idx init [--repo P] [--hook] [--hook=off] [--agents=off]` 的接入层
// （PRD R5、G5）。
//
// 它做三件事，且**顺序固定**：
//
//	① 把现场探测到的 backend 写实到 `<root>/.idx.toml`（已存在则一个字节都不动）
//	② 保证 `<root>/AGENTS.md` 里有一行索引指针（§2 项目根布局：缺失则创建、
//	   存在则追加、幂等）
//	③ 可选地装 / 卸载 pre-commit 钩子
//
// 顺序的理由：钩子失败（dir / svn 下没有提交可挂载）不该把前两步吞掉——
// 用户改用 CI 跑 verify 时，`.idx.toml` 与那行指针仍然是必需的。
//
// **不产生任何 commit**（R5，以及 §1 那三行"钩子里再提交"的实测）。
func runInit(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("init", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	// `--hook` 必须是**bool** flag：Go 的 flag 只对 bool 支持"裸 flag 不带值"，
	// 而命令面写的就是裸的 `--hook`（ARCHITECTURE §1）。`--hook=off` 是同一个
	// flag 的另一个取值，由 normalizeOffFlags 在解析前翻译成下面这个内部 flag。
	hook := fs.Bool("hook", false, "安装 pre-commit 钩子（仅 git）")
	hookOff := fs.Bool("hook-off", false, "卸载 idx 安装的 pre-commit 钩子（用户写法是 --hook=off）")
	// 默认开：接入的默认状态应该是"agent 知道索引存在"，而不是"使用者先读过 README"。
	// `--agents=off` 是给"这个 AGENTS.md 由别的工具托管"的项目留的出口。
	agents := fs.Bool("agents", true, "维护 AGENTS.md 里的一行索引指针（用户写法 --agents=off 跳过）")
	if err := fs.Parse(normalizeOffFlags(args)); err != nil {
		return exitUnknown
	}
	install, off, err := hookMode(*hook, *hookOff, wasSet(fs, "hook"), wasSet(fs, "hook-off"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	_ = repo
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "init 不接受位置参数: %s\n", strings.Join(fs.Args(), " "))
		return exitUnknown
	}
	root, determined, err := resolveInitRoot(*repo)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	// ① .idx.toml
	if err := writeProjectConfig(root, determined, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	// ② AGENTS.md 的一行指针（agent 宿主的自动注入通道，见 agentsmd.go）
	if *agents {
		if err := ensureAgentsPointer(root, stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
	} else {
		fmt.Fprintf(stdout, "已跳过 %s（--agents=off）\n", agentsFileName)
	}

	// ③ 钩子（只有显式要求时才动；不带 flag 的 init 只写配置与指针）
	switch {
	case install:
		return installHook(context.Background(), root, determined, stdout, stderr)
	case off:
		return removeHook(context.Background(), root, determined, stdout, stderr)
	default:
		return exitOK
	}
}

// normalizeOffFlags 把命令面里 `--hook=off` / `--agents=off`（ARCHITECTURE §1 的写法）
// 翻译成 flag 包能解析的形态。
//
// 为什么要在解析前翻译：Go 的 flag 包里 bool flag 只认 `true`/`false`，而命令面
// 写的是 `off`；同时 `--hook` 还必须是 bool（裸 flag 不带值）。翻译表只有 `off`
// 一个值，两个 flag 各一条。
//
// 其余取值（`--hook=disable` 这类拼错）不在这里拦：让 flag 包按它的规则报
// "bool flag 不接受值"，比我们自己猜用户想干什么更安全。
func normalizeOffFlags(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		switch a {
		case "--hook=off", "-hook=off":
			out = append(out, "--hook-off")
		case "--agents=off", "-agents=off":
			out = append(out, "--agents=false")
		default:
			out = append(out, a)
		}
	}
	return out
}

// wasSet 报告某个 flag 是否**在命令行出现过**。
//
// 用它而不是"值不为零"：`--hook=false` 与"没写 --hook"在值上都是 false，
// 但前者是用户明确说了"别装"——而 `--hook=off` 才是"卸"。两者混淆会让
// `idx init --hook=false` 静默变成不做事，正是 G5 拒绝的那类静默。
func wasSet(fs *flag.FlagSet, name string) bool {
	seen := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			seen = true
		}
	})
	return seen
}

// hookMode 把两个 flag 的"出现情况 + 取值"翻译成"装 / 卸 / 不做"。
//
// 取值表（命令面 §1 只有两种用法）：
//
//	不带 flag          → 只写配置，不碰钩子
//	`--hook`           → 安装
//	`--hook=off`       → 卸载
//	`--hook=false`     → **报错**，不猜（卸载请写 `--hook=off`）
//	`--hook` + `--hook=off` → 报错（一装一卸，取哪个都是猜）
func hookMode(hook, hookOff, hookSet, offSet bool) (install, off bool, err error) {
	if hookSet && offSet {
		return false, false, errors.New("--hook 与 --hook=off 不能同时给：一个装、一个卸，取哪个都是猜")
	}
	if offSet {
		return false, true, nil
	}
	if hookSet {
		if !hook {
			return false, false, errors.New(
				"--hook=false 的语义不明确（卸载请写 `--hook=off`）：不猜，也不静默不做事")
		}
		return true, false, nil
	}
	return false, false, nil
}

// writeProjectConfig 写出 `<root>/.idx.toml`，并把"写了 / 没动"报给用户。
//
// **已存在就一个字节都不改**：`.idx.toml` 决定覆盖集合，而覆盖集合决定
// INDEX.md 的内容与 src_id（§2.2）。init 若"顺手对齐"一次，用户手写的
// exclude / extensions 会被抹掉，而那份索引的 src_id 立刻全部失效。
func writeProjectConfig(root string, kind indexfile.Kind, stdout, stderr io.Writer) error {
	cfgPath := filepath.Join(root, projectConfigName)
	_, err := os.Stat(cfgPath)
	switch {
	case err == nil:
		fmt.Fprintf(stdout, "%s 已存在，未改动\n", projectConfigName)
		return nil
	case !errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("检查 %s 失败: %w", cfgPath, err)
	}
	if err := os.WriteFile(cfgPath, []byte(projectConfigLine(kind)), 0o644); err != nil {
		return fmt.Errorf("写 %s 失败: %w", cfgPath, err)
	}
	fmt.Fprintf(stdout, "已写入 %s（backend = %q）\n", projectConfigName, kind)
	_ = stderr
	return nil
}

// projectConfigLine 是 init 写进 `.idx.toml` 的**唯一**内容。
//
// 只写现场探测到的 backend：预置 extensions / exclude 等于替用户决定覆盖集合，
// 而覆盖集合决定 INDEX.md 的内容与 src_id（§2.2）——"init 之后 diff 一片红"
// 就是这么来的。省略即内置默认，这是 §2.2 的既有语义。
func projectConfigLine(kind indexfile.Kind) string {
	return fmt.Sprintf("backend = %q\n", string(kind))
}

// resolveInitRoot 求出 init 要作用的项目根与现场探测到的 backend（§3.0.1 的 ③）。
//
// 它**不用** openProject：init 的语义是"接入一个项目"，而这个项目此刻可能
// 连 `.idx.toml` 都没有、也不是 git 仓库——那正是最需要 init 的场景。
// openProject 会因为"backend 未实现 / 打不开仓库"直接失败，把它挡在门外。
func resolveInitRoot(repoFlag string) (string, indexfile.Kind, error) {
	dir := repoFlag
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", "", fmt.Errorf("取当前目录失败: %w", err)
		}
		dir = wd
	}
	kind := detectKind(dir)
	switch kind {
	case indexfile.KindGit:
		// git 的根取 `--show-toplevel`：从子目录调用时 `.idx.toml` 必须落在仓库根，
		// 否则同一份配置会出现在每个子目录里（而且它们互不相关）。
		ctx := context.Background()
		repo, err := gitrepo.Open(ctx, dir)
		if err != nil {
			return "", "", fmt.Errorf("打开 git 仓库 %s 失败: %w", dir, err)
		}
		return repo.Root(), kind, nil
	case indexfile.KindSVN:
		// 与 git 同一条语义：SVN 1.7+ 的 `.svn` 只在工作副本根，从子目录 init
		// 必须把 `.idx.toml` 写到 WC 根，而不是子目录里。
		//
		// 与 git 的唯一差别是**失败不阻断**：init 只写配置，需要的是"根在哪"，
		// 不是"这个工作副本此刻可读"。svn CLI 没装 / 副本损坏时退化为
		// "最近的含 `.svn` 的祖先目录"——把接入挡在门外比写错根更糟的是
		// 用户以为 init 对 svn 不工作。
		ctx := context.Background()
		if repo, err := svnsrc.Open(ctx, dir); err == nil {
			return repo.Root(), kind, nil
		}
		root := dir
		found := false
		for {
			if _, err := os.Lstat(filepath.Join(root, ".svn")); err == nil {
				found = true
				break
			}
			parent := filepath.Dir(root)
			if parent == root {
				break
			}
			root = parent
		}
		if !found {
			// 探测与解析之间标记消失（TOCTOU）：退回原目录，绝不把根算成 `/`。
			root = dir
		}
		phys, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", "", fmt.Errorf("解析 svn 工作副本根 %s 失败: %w", root, err)
		}
		return phys, kind, nil
	default:
		root, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", "", fmt.Errorf("解析目录 %s 失败: %w", dir, err)
		}
		return root, kind, nil
	}
}

// installHook 装 pre-commit 钩子。返回进程 exit code。
//
// 三种情形（判据都是 `# idx-managed` 那行标记）：
//   - 位置为空 → 写入
//   - 已存在 idx 装的 → 幂等：**不改字节**，报"已安装"
//   - 已存在别人装的 → 拒绝，exit 2，一个字节都不动
func installHook(ctx context.Context, root string, kind indexfile.Kind, stdout, stderr io.Writer) int {
	if kind != indexfile.KindGit {
		fmt.Fprintln(stderr,
			"没有\"提交\"这个动作可挂载，装不了 pre-commit 钩子"+
				"（svn 的钩子在服务端）：请在 CI 或 Makefile 里跑 `idx verify`")
		return exitUnknown
	}

	hookPath, err := preCommitPath(ctx, root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	state, err := readHookState(hookPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	switch state {
	case hookForeign:
		// 用户的 pre-commit 可能跑着一整套 lint / 测试 / 签名。静默覆盖是
		// **不可逆的外部可见破坏**——拒绝，并明确指出是哪个文件挡住了。
		fmt.Fprintf(stderr, "%v：%s\n请手工合并这两段（或先备份再删掉它）后重跑 `idx init --hook`\n",
			errForeignHook, hookPath)
		return exitUnknown
	case hookManaged:
		fmt.Fprintf(stdout, "已安装：%s\n", hookPath)
		return exitOK
	}

	if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
		fmt.Fprintf(stderr, "建 hooks 目录失败: %v\n", err)
		return exitUnknown
	}
	// R9：钩子里写**本次运行的 idx 自己的绝对路径**。取不到就拒绝安装——
	// 装一个"写不出路径"的钩子只剩两条路：裸调 `idx`（PATH 依赖 → 127 挡住提交）
	// 或装个空壳（假装有门禁）。两者都比报错更坏。
	//
	// **刻意不 EvalSymlinks**：用户把 idx 装在 /usr/local/bin 并指向带版本的路径时，
	// 记软链才能跟着升级走；解析成实路径会让升级后钩子指向一个被删掉的旧文件。
	bin, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "取不到 idx 自身的可执行路径，装不了钩子（R9 要求钩子里写绝对路径）: %v\n", err)
		return exitUnknown
	}
	// 0755：git 不执行非可执行钩子，"装了等于没装"。
	if err := os.WriteFile(hookPath, []byte(hookScriptFor(bin)), 0o755); err != nil {
		fmt.Fprintf(stderr, "写钩子 %s 失败: %v\n", hookPath, err)
		return exitUnknown
	}
	fmt.Fprintf(stdout, "已安装 pre-commit 钩子：%s（门禁调用 %s）\n", hookPath, bin)
	return exitOK
}

// removeHook 只卸载**带 idx 标记**的钩子（`--hook=off`）。
//
// 非 idx 装的、以及本来就没有的，都是 exit 0：它们不是错误，而是"不需要做"。
// 这里**绝不能**顺手删掉别人的钩子——那是同一类不可逆破坏的反面。
func removeHook(ctx context.Context, root string, kind indexfile.Kind, stdout, stderr io.Writer) int {
	if kind != indexfile.KindGit {
		fmt.Fprintln(stdout, "未安装：非 git 项目没有 pre-commit 钩子可卸载")
		return exitOK
	}
	hookPath, err := preCommitPath(ctx, root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	state, err := readHookState(hookPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	switch state {
	case hookAbsent:
		fmt.Fprintln(stdout, "未安装：没有 pre-commit 钩子")
		return exitOK
	case hookForeign:
		fmt.Fprintf(stdout, "未安装：%s 不是 idx 装的，不动它\n", hookPath)
		return exitOK
	}
	if err := os.Remove(hookPath); err != nil {
		fmt.Fprintf(stderr, "删除钩子 %s 失败: %v\n", hookPath, err)
		return exitUnknown
	}
	fmt.Fprintf(stdout, "已卸载 pre-commit 钩子：%s\n", hookPath)
	return exitOK
}

// preCommitPath 解析 `<git-common-dir>/hooks/pre-commit`（实测见下）。
//
// ⚠️ **绝不硬编码 `<root>/.git`**：worktree / submodule 里 `.git` 是一个**文件**
// （内容是 `gitdir: …`），`mkdir -p .git/hooks` 会直接报
// `mkdir: .git: Not a directory`（§2.1 实测）。
//
// **也不拼 `--absolute-git-dir` + /hooks**：那是 **per-worktree** 的 git dir，
// 而 worktree 里的钩子只从 **common dir** 读。本机实测（2026-10-13，Apple Git 2.54）：
//
//	把脚本放进 <per-worktree-git-dir>/hooks/pre-commit → 提交时**没有执行**
//	把同一个脚本放进 <common-dir>/hooks/pre-commit      → 提交时执行了
//
// 所以要问 git 要"这个仓库的 pre-commit 到底在哪"：`rev-parse --git-path hooks/pre-commit`
// 一条命令同时给出正确的目录（common dir）并**顺带尊重 `core.hooksPath`**——
// 用户若把钩子目录改到别处，写错了就是"装了但永远不会跑"。
//
// 它是 cmd 里唯一直接起 git 子进程的地方：`gitrepo` 只暴露 `GitDir()`，
// 而这里需要的是另一个问题（"钩子路径"）的答案。多这一条 `rev-parse`
// 换来的是钩子真的会被执行，值。
func preCommitPath(ctx context.Context, root string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--git-path", "hooks/pre-commit")
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("解析 %s 的钩子路径失败: %w: %s", root, err, strings.TrimSpace(errBuf.String()))
	}
	// 输出可能是相对路径（普通仓库给 `.git/hooks/pre-commit`）——它相对的是
	// **项目根**，不是进程的 cwd：从子目录调用 `idx init --repo ..` 时两者不同。
	p := strings.TrimSpace(out.String())
	if p == "" {
		return "", fmt.Errorf("git 没有给出 %s 的钩子路径", root)
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	return p, nil
}

// readHookState 判定目标路径的三种状态。
func readHookState(path string) (hookState, error) {
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return hookAbsent, nil
	case err != nil:
		return hookAbsent, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	// 判据是标记行，不是"内容看起来像我们的"：用户可能改过脚本（加了一行 lint），
	// 那仍然是 idx 装的，重装/卸载都该认它。
	if strings.Contains(string(data), hookMarker) {
		return hookManaged, nil
	}
	return hookForeign, nil
}
