package cmd

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件钉住 `idx init`（ARCHITECTURE §1 命令面 + §10.5 的 G5 + PRD R5）。
//
// 期望值来源（每条用例注释里再写一遍）：
//   - `.idx.toml` 的内容来自 §2.2 的配置模板与 §3.0.1 的探测顺序（"省略 = 现场探测"，
//     而 init 做的是把它**写实**，所以只有一行 `backend = "<探测结果>"`）
//   - 钩子里的标记行来自 task-18 的接口描述；门禁调用与"缺失即放行"来自 PRD R9
//     （钩子里写 `os.Executable()` 的绝对路径 + 二进制缺失/不可执行时 exit 0 + 警告）
//   - 权限 0755 来自"装一个可执行脚本"这条要求（git 不执行非可执行钩子）
//
// 夹具纪律（TESTING §4.1）：临时目录一律 EvalSymlinks——macOS 的 /var/folders
// 与 /private/var 不一致，git 报的仓库根与传入路径不符会触发边界失配。

// initRepo 建一个临时项目目录：kind 为 "git" 时顺便 git init。
//
// 它**不**复用 cli_test.go 的 fixture：那份夹具带 INDEX.md 标记与 --repo 注入，
// 而 init 要测的是"什么都没有的新项目"。夹具是共享代码，改它就是改别人的测试。
func initRepo(t *testing.T, kind string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	switch kind {
	case "git":
		runGitIn(t, root, "init", "--quiet", "-b", "main")
		runGitIn(t, root, "config", "user.email", "idx@example.com")
		runGitIn(t, root, "config", "user.name", "idx test")
	case "svn":
		if err := os.MkdirAll(filepath.Join(root, ".svn"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// runGitIn 在 dir 里跑一条 git 命令（测试夹具用，与被测实现无关）。
func runGitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s 失败: %v\nstderr: %s", strings.Join(args, " "), err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

// runInitIn 在进程内跑 `idx init`（不经 E2E，因为 `--repo` 在 init 上没有意义：
// init 的语义就是"对当前项目做接入"，它只接受位置前的 flag）。
func runInitIn(t *testing.T, dir string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runInit(append([]string{"--repo", dir}, args...), &out, &errb)
	return code, out.String(), errb.String()
}

// ── A1. `.idx.toml` ────────────────────────────────────────────────

// TestInit_WritesIDXTolm 钉住第一次 init 写出的字节与退出码。
//
// 内容判据（§2.2 + §3.0.1）：只写探测到的 backend，**不写**用户还没做的选择。
// 预置一个 extensions 列表等于替用户决定覆盖集合，而覆盖集合决定 src_id——
// 那是"init 之后 diff 一片红"的源头。
func TestInit_WritesIDXTolm(t *testing.T) {
	cases := []struct {
		kind string
		want string
	}{
		{"git", "backend = \"git\"\n"},
		{"dir", "backend = \"dir\"\n"},
		{"svn", "backend = \"svn\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			root := initRepo(t, tc.kind)
			code, stdout, stderr := runInitIn(t, root)
			if code != exitOK {
				t.Fatalf("exit = %d，want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			got, err := os.ReadFile(filepath.Join(root, ".idx.toml"))
			if err != nil {
				t.Fatalf("读 .idx.toml: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf(".idx.toml = %q，want %q", got, tc.want)
			}
			if !strings.Contains(stdout, ".idx.toml") {
				t.Fatalf("stdout 应提到写了什么：%q", stdout)
			}
			if stderr != "" {
				t.Fatalf("成功路径不该有 stderr：%q", stderr)
			}
		})
	}
}

// TestInit_ExistingConfigUntouched 钉住"已存在 → 不动"（逐字节）。
//
// 依据：`.idx.toml` 决定**覆盖集合**，而覆盖集合决定 INDEX.md 的内容与 src_id
// （§2.2）。init 若"顺手对齐"一次，用户手写的 exclude/extensions 会被抹掉，
// 而那份索引的 src_id 立刻全部失效。
func TestInit_ExistingConfigUntouched(t *testing.T) {
	root := initRepo(t, "git")
	path := filepath.Join(root, ".idx.toml")
	// 用户自己写的、带覆盖规则的配置（**故意不是** init 会写的那种）。
	orig := "backend = \"dir\"\n\n[coverage]\nmax_file_bytes = 1024\nexclude = [\"gen/\"]\n"
	if err := os.WriteFile(path, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runInitIn(t, root)
	if code != exitOK {
		t.Fatalf("exit = %d，want 0（已存在不是错误）\nstderr: %s", code, stderr)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != orig {
		t.Fatalf(".idx.toml 被改动了：\n原 %q\n现 %q", orig, got)
	}
	if !strings.Contains(stdout, "已存在") || !strings.Contains(stdout, "未改动") {
		t.Fatalf("stdout 应说明\"已存在，未改动\"：%q", stdout)
	}
}

// TestInit_NoCommitProduced 钉住 PRD R5：**init 不产生任何 commit**。
//
// 它是"没有自动提交"这条结构性保证的一部分（ARCHITECTURE §1 的三行实测表：
// 在提交钩子里再提交会 ref 锁失败 / 递归 / 推不上去）。判据取 git 自己的权威输出：
// HEAD 必须还是 init 之前的那个（空仓库 → rev-parse 失败），且 status 里没有新增提交。
func TestInit_NoCommitProduced(t *testing.T) {
	root := initRepo(t, "git")
	before := strings.TrimSpace(gitOut(t, root, "rev-parse", "HEAD")) // 空仓库 → ""
	code, _, stderr := runInitIn(t, root, "--hook")
	if code != exitOK {
		t.Fatalf("exit = %d，want 0\nstderr: %s", code, stderr)
	}
	after := strings.TrimSpace(gitOut(t, root, "rev-parse", "HEAD"))
	if before != after {
		t.Fatalf("HEAD 变了：%q → %q（init 不得产生提交）", before, after)
	}
	if n := strings.Count(gitOut(t, root, "log", "--oneline", "--all"), "\n"); n > 0 {
		t.Fatalf("仓库里出现了 commit：%q", gitOut(t, root, "log", "--oneline", "--all"))
	}
}

// gitOut 跑一条 git 命令并返回 stdout（**允许失败**，用于"空仓库"这类预期失败）。
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out bytes.Buffer
	cmd.Stdout = &out
	_ = cmd.Run()
	return out.String()
}

// ── A2. 钩子安装 ───────────────────────────────────────────────────

// TestInit_HookInstalled 钉住 `--hook` 装出来的路径、权限与内容。
//
// 判据：
//   - 路径 = `<git-common-dir>/hooks/pre-commit`，用 git 自己解析（**不硬编码**）
//   - 权限 0755（git 不执行非可执行钩子，"装了等于没装"）
//   - 内容含幂等/卸载判据 `# idx-managed`，以及**写死绝对路径**的门禁调用（PRD R9）
func TestInit_HookInstalled(t *testing.T) {
	root := initRepo(t, "git")
	code, stdout, stderr := runInitIn(t, root, "--hook")
	if code != exitOK {
		t.Fatalf("exit = %d，want 0\nstderr: %s", code, stderr)
	}

	// git 自己给出的 hooks 路径（独立事实源：不读实现拼接的那个路径）。
	hooksDir := filepath.Join(
		strings.TrimSpace(gitOut(t, root, "rev-parse", "--absolute-git-dir")), "hooks")
	hookPath := filepath.Join(hooksDir, "pre-commit")

	fi, err := os.Lstat(hookPath)
	if err != nil {
		t.Fatalf("钩子没装上（%s 不存在）：%v\nstdout: %s", hookPath, err, stdout)
	}
	if fi.Mode().Perm() != 0o755 {
		t.Fatalf("钩子权限 = %o，want 755（非可执行钩子 git 不会跑）", fi.Mode().Perm())
	}
	body, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# idx-managed", "#!/bin/sh", `exec "$IDX_BIN" verify --quiet`} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("钩子内容缺 %q：\n%s", want, body)
		}
	}
	// R9：钩子必须写死**本次运行的 idx 自己的绝对路径**。独立事实源是
	// os.Executable()——测试进程自己就是"当前这个 idx 二进制"的替身。
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), bin) {
		t.Fatalf("钩子必须写死 idx 的绝对路径 %q（R9：裸 `idx` 依赖 PATH，127 会永久挡住提交）：\n%s", bin, body)
	}
	if strings.Contains(string(body), "exec idx ") {
		t.Fatalf("钩子不得裸调 `idx`（R9）：\n%s", body)
	}
	if !strings.Contains(stdout, hookPath) {
		t.Fatalf("stdout 应报出装到哪（否则用户找不到它）：%q", stdout)
	}
}

// ── A2′. R9：钩子的绝对路径与"缺失时放行" ──────────────────────────

// runHookScript 把 hookScriptFor(bin) 写成一个可执行钩子并**用 /bin/sh 真跑一遍**。
//
// 环境刻意只给一个不存在的 PATH：这正是 R9 要防的场景（macOS GUI git 客户端的
// PATH 只有 /usr/bin:/bin:/usr/sbin:/sbin，`go install` 的 GOPATH/bin 不在里面）。
// 同时刻意**不带** IDX_VERIFY_HOOK，否则守卫会让钩子直接 exit 0，测试就变成恒真。
func runHookScript(t *testing.T, bin string) (int, string) {
	t.Helper()
	hook := filepath.Join(t.TempDir(), "pre-commit")
	if err := os.WriteFile(hook, []byte(hookScriptFor(bin)), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", hook)
	cmd.Env = []string{"PATH=/nonexistent-idx-test-path"}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err == nil {
		return 0, out.String()
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("跑钩子失败: %v\n输出:\n%s", err, out.String())
	}
	return ee.ExitCode(), out.String()
}

// TestInit_Hook_缺失或不可执行时放行 钉住 PRD R9 的后两条。
//
// 判据是"exit 0 + 有警告"这一对：只放行不警告会让门禁静默失效（用户以为装着），
// 只警告不放行会卡住提交。两者缺一都不算通过。
func TestInit_Hook_缺失或不可执行时放行(t *testing.T) {
	cases := []struct {
		name string
		bin  func(t *testing.T) string
	}{
		{"二进制不存在", func(t *testing.T) string {
			return filepath.Join(t.TempDir(), "没有这个 idx")
		}},
		{"二进制不可执行", func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "idx")
			if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return p
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out := runHookScript(t, tc.bin(t))
			if code != 0 {
				t.Fatalf("R9：工具不可用时必须放行（exit 0），实际 exit=%d\n输出:\n%s", code, out)
			}
			if !strings.Contains(out, "警告") {
				t.Fatalf("R9：放行时必须打警告，否则门禁静默失效\n输出:\n%s", out)
			}
		})
	}
}

// TestInit_Hook_不依赖PATH 钉住 R9 的头一条：钩子写的是绝对路径。
//
// 反面就是缺陷本身：裸 `exec idx` 在这个环境里报 "idx: not found" 并 exit 127，
// 而 git 把**任何**非零退出都当作"钩子失败"→ 永久挡住所有提交。
// 假二进制的路径里放一个空格，顺带钉住 shell 引号（不引会在这里当场裂开）。
func TestInit_Hook_不依赖PATH(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "invoked")
	bin := filepath.Join(dir, "fake idx")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf invoked > "+shellQuote(marker)+"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	code, out := runHookScript(t, bin)
	if code != 0 {
		t.Fatalf("钩子应当把 exit code 透传出来（假 idx exit 0），实际 exit=%d\n输出:\n%s", code, out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("PATH 被剥离后钩子仍必须执行到绝对路径上的二进制（R9）：%v\n输出:\n%s", err, out)
	}
}

// TestShellQuote 钉住引号规则本身（含路径里的单引号这一处唯一的转义）。
func TestShellQuote(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/usr/local/bin/idx", "'/usr/local/bin/idx'"},
		{"/Users/x/My Tools/idx", "'/Users/x/My Tools/idx'"},
		{"/tmp/a$b/`c`/idx", "'/tmp/a$b/`c`/idx'"},
		{"/tmp/it's/idx", `'/tmp/it'\''s/idx'`},
	}
	for _, tc := range cases {
		if got := shellQuote(tc.in); got != tc.want {
			t.Errorf("shellQuote(%q) = %q，want %q", tc.in, got, tc.want)
		}
	}
}

// TestInit_HookIdempotent 钉住重复 `--hook` 不改字节（幂等）。
//
// 判据是**逐字节相同**：钩子在用户的提交路径上，多跑一次 init 就换一个字节，
// 会让"谁在什么时候动过钩子"变成不可回答的问题。
func TestInit_HookIdempotent(t *testing.T) {
	root := initRepo(t, "git")
	if code, _, stderr := runInitIn(t, root, "--hook"); code != exitOK {
		t.Fatalf("首次 --hook exit = %d\nstderr: %s", code, stderr)
	}
	hookPath := filepath.Join(
		strings.TrimSpace(gitOut(t, root, "rev-parse", "--absolute-git-dir")), "hooks", "pre-commit")
	first, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runInitIn(t, root, "--hook")
	if code != exitOK {
		t.Fatalf("再次 --hook exit = %d，want 0（幂等）\nstderr: %s", code, stderr)
	}
	second, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("重复安装改了字节：\n1 %q\n2 %q", first, second)
	}
	if !strings.Contains(stdout, "已安装") {
		t.Fatalf("stdout 应说明已安装：%q", stdout)
	}
	_ = stderr
}

// TestInit_HookRefusesForeignHook 是**承重**用例：已存在非 idx 装的同名钩子 → 拒绝，
// exit 2，且**原文件一个字节都不改**。
//
// 依据：用户的 pre-commit 可能跑着一整套 lint / 测试 / 签名；静默覆盖是**不可逆的
// 外部可见破坏**。判据就是 `# idx-managed` 那行标记。
func TestInit_HookRefusesForeignHook(t *testing.T) {
	root := initRepo(t, "git")
	hookPath := filepath.Join(
		strings.TrimSpace(gitOut(t, root, "rev-parse", "--absolute-git-dir")), "hooks", "pre-commit")
	if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
		t.Fatal(err)
	}
	userHook := "#!/bin/sh\necho 用户自己的 lint\n./gradlew ktlintCheck\n"
	if err := os.WriteFile(hookPath, []byte(userHook), 0o755); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runInitIn(t, root, "--hook")
	if code != exitUnknown {
		t.Fatalf("exit = %d，want 2（拒绝覆盖用户钩子）\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	got, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != userHook {
		t.Fatalf("用户钩子被改动了：\n原 %q\n现 %q", userHook, got)
	}
	if !strings.Contains(stderr, hookPath) {
		t.Fatalf("stderr 应指出是哪个文件挡住了（要用户手工合并）：%q", stderr)
	}
	if !strings.Contains(stderr, "手工合并") && !strings.Contains(stderr, "合并") {
		t.Fatalf("stderr 应提示手工合并：%q", stderr)
	}
}

// TestInit_HookOff 钉住 `--hook=off`：只删带标记的那个；别人的不动。
func TestInit_HookOff(t *testing.T) {
	t.Run("卸载 idx 装的", func(t *testing.T) {
		root := initRepo(t, "git")
		if code, _, stderr := runInitIn(t, root, "--hook"); code != exitOK {
			t.Fatalf("安装失败：exit %d，%s", code, stderr)
		}
		hookPath := filepath.Join(
			strings.TrimSpace(gitOut(t, root, "rev-parse", "--absolute-git-dir")), "hooks", "pre-commit")
		code, stdout, stderr := runInitIn(t, root, "--hook=off")
		if code != exitOK {
			t.Fatalf("exit = %d，want 0\nstderr: %s", code, stderr)
		}
		if _, err := os.Lstat(hookPath); !os.IsNotExist(err) {
			t.Fatalf("钩子应被删除，实际 %v", err)
		}
		if !strings.Contains(stdout, "卸载") {
			t.Fatalf("stdout 应说明卸载了：%q", stdout)
		}
	})

	t.Run("非 idx 装的不动", func(t *testing.T) {
		root := initRepo(t, "git")
		hookPath := filepath.Join(
			strings.TrimSpace(gitOut(t, root, "rev-parse", "--absolute-git-dir")), "hooks", "pre-commit")
		if err := os.MkdirAll(filepath.Dir(hookPath), 0o755); err != nil {
			t.Fatal(err)
		}
		userHook := "#!/bin/sh\necho 不是我装的\n"
		if err := os.WriteFile(hookPath, []byte(userHook), 0o755); err != nil {
			t.Fatal(err)
		}
		code, _, stderr := runInitIn(t, root, "--hook=off")
		if code != exitOK {
			t.Fatalf("exit = %d，want 0（别人的钩子不是错误）\nstderr: %s", code, stderr)
		}
		got, err := os.ReadFile(hookPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != userHook {
			t.Fatalf("非 idx 装的钩子被动了：%q", got)
		}
	})

	t.Run("没装过", func(t *testing.T) {
		root := initRepo(t, "git")
		code, stdout, stderr := runInitIn(t, root, "--hook=off")
		if code != exitOK {
			t.Fatalf("exit = %d，want 0\nstderr: %s", code, stderr)
		}
		if !strings.Contains(stdout, "未安装") {
			t.Fatalf("stdout 应说明未安装：%q", stdout)
		}
	})
}

// ── A3. G5：无 VCS / 冲突 flag 的确定行为 ──────────────────────────

// TestInit_HookOnNonGitIsExit2 钉住 G5：dir 与 svn 下 `--hook` **exit 2**，
// 不是静默成功。
//
// 依据（ARCHITECTURE §10.5 G5）："没有『提交』这个动作可挂载（svn 的钩子是服务端的）"，
// 并提示改用 CI/Makefile 跑 `idx verify`。静默成功会让用户以为门禁挂上了，
// 而实际上永远不会触发——那正是"索引悄悄变旧"的来源。
//
// 同时钉住：`.idx.toml` **仍然写**（--hook 失败不吞掉接入的第一半）。
func TestInit_HookOnNonGitIsExit2(t *testing.T) {
	for _, kind := range []string{"dir", "svn"} {
		t.Run(kind, func(t *testing.T) {
			root := initRepo(t, kind)
			code, stdout, stderr := runInitIn(t, root, "--hook")
			if code != exitUnknown {
				t.Fatalf("exit = %d，want 2（%s 下没有提交可挂载）\nstdout: %s\nstderr: %s",
					code, kind, stdout, stderr)
			}
			if !strings.Contains(stderr, "提交") {
				t.Fatalf("stderr 应说明\"没有提交这个动作可挂载\"：%q", stderr)
			}
			if !strings.Contains(stderr, "verify") {
				t.Fatalf("stderr 应提示改用 CI/Makefile 跑 idx verify：%q", stderr)
			}
			// 失败发生在钩子那一步，先写的 .idx.toml 不该被回滚。
			if _, err := os.Stat(filepath.Join(root, ".idx.toml")); err != nil {
				t.Fatalf(".idx.toml 应已写入（--hook 失败不吞掉接入的第一半）：%v", err)
			}
		})
	}
}

// TestInit_ConflictingHookFlags 钉住 `--hook` 与 `--hook=off` 同时给 → exit 2。
//
// 依据：两个动作相反，取哪一个都是猜；而 init 会写文件，猜错就是**不可逆的外部
// 可见操作**（PRD 的安全纪律：不可逆操作先确认意图，不猜）。
func TestInit_ConflictingHookFlags(t *testing.T) {
	root := initRepo(t, "git")
	code, _, stderr := runInitIn(t, root, "--hook", "--hook=off")
	if code != exitUnknown {
		t.Fatalf("exit = %d，want 2\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "hook") {
		t.Fatalf("stderr 应指出冲突的 flag：%q", stderr)
	}
	if _, err := os.Stat(filepath.Join(root, "hooks")); err == nil {
		t.Fatal("冲突时不得做任何改动")
	}
}

// TestInit_WorktreeHookLandsInGitDir 钉住"**不要硬编码 `<root>/.git`**"（§2.1），
// 并且钉住"钩子要落在**会被执行**的那个目录"。
//
// 两件事在这条测试里合一，因为它们的实测结论都是"别自己拼路径"：
//
//  1. worktree 里 `.git` 是一个**文件**（内容是 `gitdir: …`）——
//     `mkdir -p .git/hooks` 会报 `mkdir: .git: Not a directory`（§2.1 实测）。
//
//  2. **per-worktree git-dir 下的钩子不会被 git 执行**。本机实测（2026-10-13，
//     Apple Git 2.54），同一个脚本放两个位置：
//
//     <per-worktree-git-dir>/hooks/pre-commit → 提交时**没有执行**
//     <common-dir>/hooks/pre-commit          → 提交时执行了
//
// 所以实现走 `git rev-parse --git-path hooks/pre-commit`（一条命令给出正确目录
// 并尊重 `core.hooksPath`）。这条测试用 **git 自己**的输出做期望值，
// 而不是拿实现的拼接逻辑反推——否则实现拼错时测试会跟着错。
func TestInit_WorktreeHookLandsInGitDir(t *testing.T) {
	base := initRepo(t, "git")
	if err := os.WriteFile(filepath.Join(base, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitIn(t, base, "add", "-A")
	runGitIn(t, base, "commit", "--quiet", "-m", "init")

	wt := filepath.Join(filepath.Dir(base), filepath.Base(base)+"-wt")
	runGitIn(t, base, "worktree", "add", "--quiet", "-b", "wt", wt)
	t.Cleanup(func() { _ = exec.Command("git", "-C", base, "worktree", "remove", "--force", wt).Run() })

	// 前提：worktree 里 `.git` 必须是**文件**（否则这条测试没有区分力）。
	fi, err := os.Lstat(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatalf("worktree 的 .git 不存在：%v", err)
	}
	if fi.IsDir() {
		t.Fatal("worktree 的 .git 是目录——夹具前提不成立，这条测试没有区分力")
	}

	code, stdout, stderr := runInitIn(t, wt, "--hook")
	if code != exitOK {
		t.Fatalf("worktree 下 --hook exit = %d，want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}

	// 期望值来自 git 自己：它说 pre-commit 在哪，钩子就必须在哪。
	wantHook := strings.TrimSpace(gitOut(t, wt, "rev-parse", "--git-path", "hooks/pre-commit"))
	if !filepath.IsAbs(wantHook) {
		wantHook = filepath.Join(wt, wantHook)
	}
	body, err := os.ReadFile(wantHook)
	if err != nil {
		t.Fatalf("钩子不在 git 给出的路径 %s：%v\nstdout: %s", wantHook, err, stdout)
	}
	if !strings.Contains(string(body), hookMarker) {
		t.Fatalf("钩子内容不含标记：%q", body)
	}

	// 反向断言：per-worktree git-dir 下**不该**有钩子（那份永远不会被执行，
	// 写进去就是"装了但门禁不生效"——比不装更危险）。
	wtGitDir := strings.TrimSpace(gitOut(t, wt, "rev-parse", "--absolute-git-dir"))
	if p := filepath.Join(wtGitDir, "hooks", "pre-commit"); p != wantHook {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("不得往 per-worktree git-dir 写钩子（它不会被执行）：%s", p)
		}
	}

	// `<root>/.git` 是文件，不该被当成目录写入。
	if _, err := os.Stat(filepath.Join(wt, ".git", "hooks")); err == nil {
		t.Fatal("不得往 `<root>/.git` 下写（那是文件，说明按目录用了）")
	}
}

// TestInitAndRepos_Dispatched 钉住 `cli.go` 的接线：`Main` 必须把 init / repos
// 送到各自的实现，并且 `usage()` 里提到它们。
//
// 这条测试是 Lead 明确要求的那两处改动（dispatch 两支 + usage 两行）的判据：
// 签名对了但忘了接线，用户敲 `idx init` 会拿到"未知子命令"——而 Go 编译器
// 不会为此报错（未使用的函数是合法的）。
func TestInitAndRepos_Dispatched(t *testing.T) {
	t.Run("init 被 dispatch", func(t *testing.T) {
		root := initRepo(t, "dir")
		var out, errb bytes.Buffer
		if code := Main([]string{"init", "--repo", root}, &out, &errb); code != exitOK {
			t.Fatalf("Main(init) exit = %d，want 0\nstdout: %s\nstderr: %s", code, out.String(), errb.String())
		}
		if !strings.Contains(out.String(), ".idx.toml") {
			t.Fatalf("init 的输出不像 init：%q", out.String())
		}
		if strings.Contains(errb.String(), "未知子命令") {
			t.Fatalf("init 没有被 dispatch：%q", errb.String())
		}
	})

	t.Run("repos 被 dispatch", func(t *testing.T) {
		// 无仓库配置 → 一行提示 + exit 0（最省依赖的路径，且能证明接线通了）。
		t.Setenv("IDX_CONFIG_DIR", t.TempDir())
		var out, errb bytes.Buffer
		if code := Main([]string{"repos"}, &out, &errb); code != exitOK {
			t.Fatalf("Main(repos) exit = %d，want 0\nstdout: %s\nstderr: %s", code, out.String(), errb.String())
		}
		if !strings.Contains(out.String(), "未配置仓库清单") {
			t.Fatalf("repos 的输出不像 repos：%q", out.String())
		}
		if strings.Contains(errb.String(), "未知子命令") {
			t.Fatalf("repos 没有被 dispatch：%q", errb.String())
		}
	})

	t.Run("usage 提到两条新命令", func(t *testing.T) {
		var out bytes.Buffer
		usage(&out)
		for _, want := range []string{"idx init", "idx repos"} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("usage 里缺 %q：\n%s", want, out.String())
			}
		}
	})
}

// TestInit_子目录调用锚定到仓库根 钉住 §2.1/§3.0.1 的根解析：
// 从 git 仓库的子目录执行 `idx init`，`.idx.toml` 与 `AGENTS.md` 必须落在仓库根，
// backend 必须是 `git`（而不是把子目录当 dir 项目）。
//
// 反例来自 2026-12 的审查复现：旧实现只查**当前目录**有没有 `.git`，于是
// `src/` 里会写出 `backend = "dir"`，把接入配置埋进了一个子目录。
func TestInit_子目录调用锚定到仓库根(t *testing.T) {
	root := initRepo(t, "git")
	sub := filepath.Join(root, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runInitIn(t, sub)
	if code != exitOK {
		t.Fatalf("exit = %d，want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}

	got, err := os.ReadFile(filepath.Join(root, projectConfigName))
	if err != nil {
		t.Fatalf("仓库根没有 .idx.toml: %v", err)
	}
	if want := "backend = \"git\"\n"; string(got) != want {
		t.Fatalf("根 .idx.toml = %q，want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(sub, projectConfigName)); err == nil {
		t.Fatal("子目录里不该出现 .idx.toml（它会与仓库根配置分叉）")
	}
	if _, err := os.Stat(filepath.Join(root, agentsFileName)); err != nil {
		t.Fatalf("AGENTS.md 应写在仓库根: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sub, agentsFileName)); err == nil {
		t.Fatal("子目录里不该出现 AGENTS.md")
	}
}
