package doccheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// ── 公共夹具 ───────────────────────────────────────────────────────

// repoRoot 从本文件位置向上找 go.mod。用它而不是 os.Getwd()：
// `go test ./internal/doccheck/` 的 cwd 是包目录，向上找才稳定。
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller 失败")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("从 %s 向上找不到 go.mod", filepath.Dir(file))
		}
		dir = parent
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s: %v", path, err)
	}
	return string(b)
}

// fencedBlock 取出第 n 个（从 0 起）``` 围起来的代码块。文档里的树/命令面/配置
// 都写成围栏块，按块取比按行号取抗编辑。
func fencedBlock(t *testing.T, doc string, n int) string {
	t.Helper()
	blocks := regexp.MustCompile("(?s)```[^\n]*\n(.*?)```").FindAllStringSubmatch(doc, -1)
	if n >= len(blocks) {
		t.Fatalf("文档里只有 %d 个围栏块，取不到第 %d 个", len(blocks), n)
	}
	return blocks[n][1]
}

// ── ① 包清单 ───────────────────────────────────────────────────────

// goPackages 返回仓库里所有包的相对路径（`cmd/idx`、`internal/source/gitrepo` …）。
//
// 用 `go list` 而不是自己遍历目录：**它是编译器眼里的包集合**，
// 空目录、只有文档的目录、被 build tag 排除的文件都不会误算进来。
func goPackages(t *testing.T, root string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "./...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list ./... 失败: %v", err)
	}
	rel := make([]string, 0, 24)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "github.com/HosheaLi/idx") {
			t.Fatalf("go list 返回了模块外的包 %q——本检查只认识本模块", line)
		}
		rel = append(rel, strings.TrimPrefix(strings.TrimPrefix(line, "github.com/HosheaLi/idx"), "/"))
	}
	sort.Strings(rel)
	return rel
}

// treeBlockAfter 取出某个标题之后的第一段围栏块。
//
// 按**标题**定位而不是按"含 ├── 的块"定位：ARCHITECTURE 里 §3.4 那两个谓词的示意图
// 也用了 ├─/└─，按形状找会命中它而不是仓库树（第一次实现就栽在这里）。
func treeBlockAfter(t *testing.T, doc, heading, name string) string {
	t.Helper()
	i := strings.Index(doc, heading)
	if i < 0 {
		t.Fatalf("%s：找不到标题 %q", name, heading)
	}
	return fencedBlock(t, doc[i:], 0)
}

// treeTokens 抽出一份文档的树里"看起来是包目录"的名字（`│   ├── source/` → `source`）。
//
// 只认**以 `/` 结尾**的字段（目录），文件（`main.go`）与根（`.`）自然被排除；
// 两种画法都支持：带 ├──/└── 的（ARCHITECTURE）与纯缩进的（README）。
// docs/ 下的目录不是包，跳过；`internal` / `cmd` 是结构性目录，不是包。
func treeTokens(t *testing.T, block, name string) map[string]bool {
	t.Helper()
	tokens := map[string]bool{}
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimLeft(line, " │├└─\t")
		field, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if !strings.HasSuffix(field, "/") {
			continue
		}
		field = strings.TrimSuffix(field, "/")
		if strings.HasPrefix(field, "docs/") {
			continue
		}
		if i := strings.LastIndex(field, "/"); i >= 0 {
			field = field[i+1:]
		}
		switch field {
		case "internal", "docs": // 结构性目录，不是包
			// 注意 "cmd" **不**在这里：它既是顶层目录 cmd/，也是包 internal/cmd，
			// 两边都该被算成"存在"。
			continue
		}
		tokens[field] = true
	}
	return tokens
}

// nonPackageDirTokens 是树里合法但不属于任何包的目录名。
var nonPackageDirTokens = map[string]bool{"adr": true, "plan": true, "research": true, "archive": true, "proto": true}

func baseNames(pkgs []string) map[string]bool {
	set := map[string]bool{}
	for _, p := range pkgs {
		set[p[strings.LastIndex(p, "/")+1:]] = true
	}
	return set
}

// Test包清单与文档一致 钉住"文档树 == 编译器眼里的包集合"。
//
// 正向：磁盘上每个包都必须在 ARCHITECTURE 与 README 的树里出现（漏写 = 读者不知道它存在）。
// 反向（只对 ARCHITECTURE）：树里每个包名都必须在磁盘上存在
// ——**`svnrepo/` 就是死在这条上的**：它在 M3 已改名 `svnsrc`，树里却留了三天。
func Test包清单与文档一致(t *testing.T) {
	root := repoRoot(t)
	pkgs := goPackages(t, root)
	want := baseNames(pkgs)

	archDoc := readFile(t, filepath.Join(root, "ARCHITECTURE.md"))
	readmeDoc := readFile(t, filepath.Join(root, "README.md"))

	for _, d := range []struct{ name, doc, heading string }{
		{"ARCHITECTURE.md", archDoc, "## 10. 仓库结构"},
		{"README.md", readmeDoc, "## 仓库结构"},
	} {
		got := treeTokens(t, treeBlockAfter(t, d.doc, d.heading, d.name), d.name)
		for name := range want {
			if !got[name] {
				t.Errorf("%s 的仓库树里没有包 %q（磁盘上存在，读者看不到它）", d.name, name)
			}
		}
	}

	arch := treeTokens(t, treeBlockAfter(t, archDoc, "## 10. 仓库结构", "ARCHITECTURE.md"), "ARCHITECTURE.md")
	for name := range arch {
		if want[name] || nonPackageDirTokens[name] {
			continue
		}
		t.Errorf("ARCHITECTURE.md 的仓库树里写了 %q，但磁盘上没有这个包——"+
			"文档说了一个不存在的东西（M3 的 svnrepo→svnsrc 就是这么漏的）", name)
	}
}

// ── ② 命令面 ───────────────────────────────────────────────────────

var (
	reSwitchCase = regexp.MustCompile(`(?m)^\tcase "([a-z][a-z-]*)":$`)
	reIdxCommand = regexp.MustCompile(`(?m)^idx ([a-z][a-z-]*)`)
)

// Test命令面与文档一致 钉住"cli.go 的 switch == ARCHITECTURE §1 的命令面"。
func Test命令面与文档一致(t *testing.T) {
	root := repoRoot(t)
	cli := readFile(t, filepath.Join(root, "internal/cmd/cli.go"))

	code := map[string]bool{}
	for _, m := range reSwitchCase.FindAllStringSubmatch(cli, -1) {
		if m[1] == "help" { // 用法入口，不是子命令
			continue
		}
		code[m[1]] = true
	}
	if len(code) == 0 {
		t.Fatal("没能从 cli.go 抽出任何子命令——正则与实现脱节了，检查本身失效")
	}

	block := fencedBlock(t, readFile(t, filepath.Join(root, "ARCHITECTURE.md")), 0)
	doc := map[string]bool{}
	for _, m := range reIdxCommand.FindAllStringSubmatch(block, -1) {
		doc[m[1]] = true
	}

	for name := range code {
		if !doc[name] {
			t.Errorf("cli.go 实现了子命令 %q，ARCHITECTURE §1 的命令面里没有它", name)
		}
	}
	for name := range doc {
		if !code[name] {
			t.Errorf("ARCHITECTURE §1 写了子命令 %q，cli.go 里没有它", name)
		}
	}
}

// ── ③ 配置键 ───────────────────────────────────────────────────────

var (
	reLocalCfgKey = regexp.MustCompile(`(?m)^\t\tcase "([a-z_]+)":$`)
	// [cache] 段只有一个键，实现写成 `if it.Key != "dir"`，没有 case 分支。
	reLocalCfgKeyAlt = regexp.MustCompile(`(?m)^\t\tif it\.Key != "([a-z_]+)"`)
	reTomlKey        = regexp.MustCompile(`(?m)^\s*([a-z_]+)\s*=`)
)

// Test配置键与文档一致 钉住 localcfg 接受的键 == ARCHITECTURE §2.2 的 config.toml 示例。
//
// 键名写错一个字母，用户得到的是 exit 2 的"未知键"——而文档里那个键看起来完全正常。
func Test配置键与文档一致(t *testing.T) {
	root := repoRoot(t)
	src := readFile(t, filepath.Join(root, "internal/localcfg/localcfg.go"))

	code := map[string]bool{}
	for _, re := range []*regexp.Regexp{reLocalCfgKey, reLocalCfgKeyAlt} {
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			code[m[1]] = true
		}
	}
	if len(code) < 6 {
		t.Fatalf("只从 localcfg.go 抽出 %d 个键，正则与实现脱节了", len(code))
	}

	arch := readFile(t, filepath.Join(root, "ARCHITECTURE.md"))
	section := arch[strings.Index(arch, "#### `~/.config/idx/config.toml`"):]
	if i := strings.Index(section, "#### "); i > 0 {
		section = section[:i]
	}
	doc := map[string]bool{}
	for _, m := range reTomlKey.FindAllStringSubmatch(fencedBlock(t, section, 0), -1) {
		doc[m[1]] = true
	}

	for key := range code {
		if !doc[key] {
			t.Errorf("localcfg.go 接受配置键 %q，ARCHITECTURE §2.2 的 config.toml 示例里没有它", key)
		}
	}
	for key := range doc {
		if !code[key] {
			t.Errorf("ARCHITECTURE §2.2 的 config.toml 里写了键 %q，localcfg.go 不认识它（用户会撞 exit 2）", key)
		}
	}
}

// ── ④ 退出码 ───────────────────────────────────────────────────────

// exitCodeContract 是退出码的对外契约（PRD §8）。写在这里而不是从代码里推：
// 这一条**必须**是独立事实源，否则"代码改了、文档没改"永远测不出来。
var exitCodeContract = map[string]string{
	"0": "正常",
	"1": "有漂移",
	"2": "无法判定",
	"3": "生成失败",
}

// Test退出码与PRD一致 钉住 cli.go 的常量 == PRD §8 的约定。
func Test退出码与PRD一致(t *testing.T) {
	root := repoRoot(t)
	cli := readFile(t, filepath.Join(root, "internal/cmd/cli.go"))
	prd := readFile(t, filepath.Join(root, "PRD.md"))

	reConst := regexp.MustCompile(`(?m)^\texit\w+\s*=\s*(\d+)$`)
	code := map[string]bool{}
	for _, m := range reConst.FindAllStringSubmatch(cli, -1) {
		code[m[1]] = true
	}
	for code2, label := range exitCodeContract {
		if !code[code2] {
			t.Errorf("PRD §8 定义了 exit %s，cli.go 里没有对应的常量", code2)
		}
		want := "`" + code2 + "` " + label
		if !strings.Contains(prd, want) {
			t.Errorf("PRD §8 里找不到 %q（退出码契约）", want)
		}
	}
}

// ── ⑤ MCP 工具描述 ─────────────────────────────────────────────────

var reToolDescription = regexp.MustCompile(`(?m)^\t(\w+ToolDescription)\s*=\s*"([^"]*)"$`)

// TestMCP工具描述与冻结文档一致 钉住 tools.go 的描述原文逐字出现在 M4 冻结文档里。
//
// 描述是 MCP 客户端决定"什么时候调用"的唯一依据，它是对外契约的一部分：
// 三份拷贝（代码常量、mcpserver_test 的黄金值、冻结文档）必须字字相同。
// 比较前去掉 Markdown 的反引号——那是排版，不是契约。
func TestMCP工具描述与冻结文档一致(t *testing.T) {
	root := repoRoot(t)
	src := readFile(t, filepath.Join(root, "internal/mcpserver/tools.go"))
	freeze := strings.ReplaceAll(readFile(t, filepath.Join(root, "docs/plan/M4-MCP.md")), "`", "")

	ms := reToolDescription.FindAllStringSubmatch(src, -1)
	if len(ms) != 3 {
		t.Fatalf("tools.go 里应有 3 条工具描述，抽到 %d 条", len(ms))
	}
	for _, m := range ms {
		if !strings.Contains(freeze, m[2]) {
			t.Errorf("tools.go 的 %s 与 M4 冻结文档不一致：\n  代码：%s", m[1], m[2])
		}
	}
	for _, name := range []string{"idx_read", "idx_status", "idx_verify"} {
		if !strings.Contains(src, name) || !strings.Contains(freeze, name) {
			t.Errorf("工具名 %q 必须在 tools.go 与 M4 冻结文档里都出现", name)
		}
	}
}

// ── ⑥ 数字事实源 ───────────────────────────────────────────────────

// Test数字事实源存在且门槛一致 守住 docs/METRICS.md 这个"唯一来源"本身。
//
// 它只查两件事：文件在，且三档门槛在 PRD 与 METRICS 里是同一组值。
// 数字的**值**对人读的部分不做机械判定——那是 §8 变更纪律的事。
func Test数字事实源存在且门槛一致(t *testing.T) {
	root := repoRoot(t)
	metrics := readFile(t, filepath.Join(root, "docs/METRICS.md"))
	prd := readFile(t, filepath.Join(root, "PRD.md"))

	for _, section := range []string{
		"## 1. 端到端：确定性层",
		"## 2. 端到端：svn backend",
		"## 6. 旧数字对照表",
	} {
		if !strings.Contains(metrics, section) {
			t.Errorf("docs/METRICS.md 缺小节 %q——数字的唯一来源被删节了", section)
		}
	}

	for _, threshold := range []string{"≤150ms", "≤300ms", "≤500ms"} {
		if !strings.Contains(metrics, threshold) {
			t.Errorf("docs/METRICS.md 里没有门槛 %s", threshold)
		}
		if !strings.Contains(prd, threshold) {
			t.Errorf("PRD 里没有门槛 %s（门槛只能有一处定义，PRD 与 METRICS 必须同时提到）", threshold)
		}
	}
}

// ── ⑦ 文档相对链接 ─────────────────────────────────────────────────

var (
	reMarkdownLink = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)\)`)
	reFenced       = regexp.MustCompile("(?ms)^```.*?^```")
)

// Test文档相对链接可解析 钉住"仓库内 md 的相对链接都能解析"。
//
// 为什么有这条：2026-10-15 的文档整合清出 13 条死链，其中 7 条是 M1/M1.5 归档时
// 相对层级少写了一层 `../`（`docs/plan/archive/` 引根文件要写 `../../../`）。
// 归档已经过去很久，**没有任何检查抓到它们**——它们只是静默腐烂，直到有人手工点。
// 判据做成测试的理由同包文档：脚本写不出"两侧都查过"，测试可以。
//
// 不检查（有意）：外链（`http(s)://`、`mailto:`）、纯锚点（`#…`）、代码块里的示例链接、
// 以及锚点是否真存在于目标文件（那是渲染器的事，机械判定会在中文标题上误报）。
func Test文档相对链接可解析(t *testing.T) {
	root := repoRoot(t)
	var checked int
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".md" {
			return nil
		}
		body := strings.ReplaceAll(readFile(t, path), "\r\n", "\n")
		body = reFenced.ReplaceAllString(body, "\n") // 代码块里的路径不是链接
		for _, m := range reMarkdownLink.FindAllStringSubmatch(body, -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "#") ||
				strings.HasPrefix(target, "mailto:") {
				continue
			}
			target, _, _ = strings.Cut(target, "#") // 只看文件部分
			if target == "" {
				continue
			}
			checked++
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), target)); err != nil {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s 里的相对链接解析不到：%s（相对层级写错了？）", rel, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历仓库失败：%v", err)
	}
	// 反向：一条链接都没扫到说明正则与语料脱节了，这条检查已经失效。
	if checked < 50 {
		t.Fatalf("只检查到 %d 条相对链接——正则与文档脱节了，检查本身失效", checked)
	}
}
