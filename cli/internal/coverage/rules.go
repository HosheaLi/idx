// Package coverage 求值「索引覆盖集合」的**结构层规则**（ARCHITECTURE §9.1）：
// 后缀白名单、单文件体积上限、压缩产物、路径排除，以及项目配置 `.idx.toml`
// 的解析与写进标记的覆盖规则指纹 `cov`（§2.2）。
//
// 它是纯函数层：输入是 source.FileMeta 与配置文本，输出是「覆盖 / 为什么排除」。
// 零文件系统遍历、零 git 调用——遍历是 source 的事。这样 status / verify / sync
// 三条路径（以及将来 dir backend）对"覆盖集合"用的是同一份判定，不会各写一遍。
//
// 依赖方向：本包 import source 与 indexfile（数据源与持久格式），以及 tomlx
// （最小 TOML 子集扫描器，M2 起与 localcfg 共用）；反向没有依赖——
// 覆盖规则属于上层，backend 不该知道白名单，扫描器也不该知道后缀白名单。
package coverage

import (
	"crypto/sha256"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/HosheaLi/idx/internal/indexfile"
)

// StateDirRule 是状态目录在排除表里的**逻辑名**（ARCHITECTURE §2.2）。
//
// git 下真实路径是 `<git-dir>/idx/`，worktree 里还带 worktree 名——那个路径
// 在别的副本上算不出来，写进 cov 就直接违反 I7′（"指纹在任何副本上都能重算"）。
// 所以排除表里放的是这个逻辑名，物理路径由 CLI 自己解析后单独处理。
//
// 它同时是**防自漂移的结构要求**：写状态（stat.tsv / retired.tsv / lock）
// 会改变清单 → 报 STALE，所以状态目录必须永远不在覆盖集合里（§9.1）。
const StateDirRule = "<state-dir>/"

// DefaultMaxFileBytes 是单文件体积上限的内置默认：256 KB（§9.1 结构层表）。
//
// 取这个数的依据是实测：`ls-tree -l` 免费给出体积，超限文件直接排除，
// 而一个 757 KB 的 Java 文件被排除时**用户必须看得见**（§9.1.2）。
const DefaultMaxFileBytes int64 = 256 * 1024 // 262144

// defaultExtensions 是内置后缀白名单（27 项），**逐字来自 ARCHITECTURE §2.2 的
// 规范化规则行代码块**（该块 2026-10-13 由 Lead 补回漏列的 `ext:go`，
// 与 §9.1 后缀白名单、PRD R10 的 `.go` 验收三处对齐）。
//
// 改这张表**就是改规格**：它一变 cov 就变，所有旧索引被判 OVERDUE（§2.2）。
// 配套防线是 fingerprint_test.go 里那条"展开成规范化行与文档块逐行比对"的测试。
var defaultExtensions = []string{
	"c", "cpp", "css", "ftl", "go", "h", "html", "java", "js", "json",
	"jsp", "jsx", "kt", "md", "properties", "py", "rb", "rs",
	"scss", "sql", "swift", "toml", "ts", "tsx", "xml", "yaml", "yml",
}

// defaultExclude 是内置排除表，**逐字来自 ARCHITECTURE §2.2 L323-333 的代码块**。
//
// 保持字典序：命中多条规则时取列表里第一条，内置规则因此永远优先于用户追加项
// ——内置表里有几条是安全边界（`.git/`、状态目录、INDEX.md、.idx.toml），
// 不能让一条用户规则把归因抢走。
//
// 这些条目**不是偏好，是结构要求**：VCS 元数据不是项目内容；INDEX.md 把自己
// 索引进去会让每次写入都改变下一次的清单；`.idx.toml` 改规则会同时改变
// "集合"与"集合里的一个文件"，无法归因（§2.2）。所以没有任何配置键能删掉它们。
var defaultExclude = []string{
	"*.min.css", "*.min.js",
	".claude/", ".cursor/", ".dart_tool/", ".git/", ".hg/",
	".qoder/", ".svn/", StateDirRule,
	"DerivedData/",
	"bower_components/", "build/", "dist/", "node_modules/",
	"target/", "third_party/", "vendor/",
}

// rootExclude 是**根锚定**的结构排除：只命中项目根下的这些确切路径。
//
// 它们曾经混在 defaultExclude 里写成基名 glob（`INDEX.md` / `.idx.toml`），
// 而基名 glob 匹配**任意深度**——于是真机验收里 RepoA 自己的 `docs/INDEX.md`
// （它的资料索引，AGENTS.md 明确引用）被静默排除，读者只会看到"排除 1 个"。
//
// 语义上要排除的**从来不是"任何叫 INDEX.md 的文件"，而是"本工具在项目根写的
// 那个文件"**（M5 的 G3）。`<root>/INDEX.md` 不进索引，是因为写入它会改变下一次
// 的清单（自漂移）；`<root>/.idx.toml` 同理——改规则会同时改变"集合"与"集合里的
// 一个文件"，无法归因。子目录里的同名文件与这两条理由都无关。
//
// 它们**不是用户可配置项**：不进 Rules.Exclude（也就不用过 Validate 的形态校验），
// 但**参与 cov 指纹**（`root:` 行）——改了它，覆盖集合的定义就变了。
var rootExclude = []string{"INDEX.md", ".idx.toml"}

// presetVendorLibs 是可选预设 `vendor-libs` 的规则表（§9.1.1 的 L1 层）。
//
// **默认不开**：它是启发式，实测会误杀含库名的自有代码——真实工程里
// `com.example.app.echarts` 这个 Java 包名会命中 197 个 `.java`（§9.1.1）。
// 预设有两个后果必须成对出现：默认关闭 + 命中清单逐条可列出（§9.1.2）。
//
// 规则词表**没有权威文档名单**（ARCHITECTURE §9.1.1 只给了 `jquery/`、`spreadJs/`、
// `codemirror/`、`echarts/` 四个举例）。本表取自原型脚本
// docs/research/proto/real_scan.py 的 LIB_DIR_RE —— 即那次实测所用的同一份词表：
// jquery|codemirror|webuploader|spreadjs|bootstrap|layui|echarts|moment|
// ztree|ueditor|kindeditor|highcharts|font-awesome|tinymce|ckeditor|third-party。
// 取它的理由：§9.1.1 的命中数（662 个 / 其中 197 个 `.java`）就是用它测出来的，
// 换一份词表那个数字就对不上。风险可控：预设默认不开，且每条命中都带规则列出，
// 用户可自行判断要不要开。
//
// 大小写按书写原样保留在命中清单里；匹配时大小写不敏感（见 matchDirSegments）。
var presetVendorLibs = []string{
	"jquery/", "codemirror/", "webuploader/", "spreadJs/", "bootstrap/",
	"layui/", "echarts/", "moment/", "ztree/", "ueditor/", "kindeditor/",
	"highcharts/", "font-awesome/", "tinymce/", "ckeditor/", "third-party/",
}

// knownPresets 是"认识哪些预设名"的唯一判据。
//
// 不认识的预设名**报错**而不是忽略：静默忽略会让用户以为 vendor-libs 生效了
// （`preset` 拼错成 `presets` 时正是这类困惑，§2.2 对未知键的态度同样）。
var knownPresets = map[string][]string{
	"vendor-libs": presetVendorLibs,
}

// Rules 是一套生效的覆盖规则。
//
// 它的零值**不是**一套有意义的规则（白名单空 → 什么都覆盖）；要默认值请用
// DefaultRules()，要读项目配置请用 LoadRules(root)（文件缺失时自动回落到默认）。
type Rules struct {
	// Backend 是 .idx.toml 声明的数据源，"" = 未指定（由现场探测决定，§3.0.1）。
	//
	// 它**不参与指纹**：cov 描述的是覆盖集合的语义（哪些文件进索引），
	// 而 backend 只决定"从哪里枚举"，改 backend 不改集合定义。
	Backend indexfile.Kind

	// MaxFileBytes 是单文件体积上限（字节）。
	MaxFileBytes int64

	// Extensions 是生效白名单：小写、不带点。
	//
	// 语义是**整体替换**——配置里给出 extensions 就完全取代内置默认（§2.2），
	// 不做"追加"。理由：白名单是可枚举集合，两种合并语义叠在一起，
	// 就没人算得出"到底包含哪些后缀"。
	Extensions []string

	// Exclude 是生效排除规则：内置默认 + 用户追加（§2.2 的两种形态）。
	//
	// 形态只有两种（Validate 强制）：以 `/` 结尾的目录规则，或不含 `/` 的基名 glob。
	// 目录规则在路径的**任意深度**按完整目录段序列命中（`node_modules/` 命中
	// `packages/a/node_modules/`，`gen/` 不命中 `mygen/`）——详见 MatchDir。
	// 预设在**求值时**参与匹配、不并进这个切片——否则 `rule:` 行会与 `preset:` 行
	// 重复表达同一件事，而 §2.2 的代码块明确不给预设列 `rule:` 行。
	Exclude []string

	// Presets 是启用的预设名（目前只有 vendor-libs）。
	Presets []string
}

// DefaultRules 返回二进制内置的默认规则。
//
// 返回的切片是**副本**：调用方拿到的是自己的切片，改它不会污染进程内其他调用者
// （默认规则是全局共享的，被就地修改过一次就会让同一进程里两处算出的 cov 不同）。
func DefaultRules() Rules {
	return Rules{
		Backend:      "", // 省略 = 现场探测（§2.2 优先级表）
		MaxFileBytes: DefaultMaxFileBytes,
		Extensions:   append([]string(nil), defaultExtensions...),
		Exclude:      append([]string(nil), defaultExclude...),
		// Presets 为空：预设默认不开（§9.1.1）。
	}
}

// Fingerprint 是 cov：sha256(规范化规则行，字典序排序去重，每行以 \n 结尾)[:12]（§2.2）。
//
// 它必须与 ARCHITECTURE §2.2 的规范化行**逐字形**一致，且任何副本上都能独立重算
// （I7′）——所以规则行里绝不能出现物理路径或任何本机事实。
func (r Rules) Fingerprint() string {
	h := sha256.New()
	for _, line := range canonicalLines(r) {
		// 每行以 \n 结尾：行本身不含 \n，所以"行序列"与"拼接文本"一一对应，
		// 不会出现 ["ab","c"] 与 ["a","bc"] 撞成同一个指纹的歧义。
		h.Write([]byte(line))
		h.Write([]byte("\n"))
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:12]
}

// canonicalLines 把规则展开成规范化行：ext: / max: / rule: / preset:（§2.2）。
//
// 排序去重在这里一次做完：调用方（测试、`idx status --excluded` 的规则清单）拿到的就是
// 参与指纹计算的**同一份**行，不必各自再排一遍。
func canonicalLines(r Rules) []string {
	seen := make(map[string]struct{}, len(r.Extensions)+len(r.Exclude)+len(r.Presets)+1)
	for _, ext := range r.Extensions {
		// 小写、去前导点：这两个规范化是"同一套规则的不同写法给出同一个 cov"的前提。
		seen["ext:"+strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")] = struct{}{}
	}
	seen[fmt.Sprintf("max:%d", r.MaxFileBytes)] = struct{}{}
	for _, rule := range r.Exclude {
		seen["rule:"+rule] = struct{}{}
	}
	// 根锚定的结构排除参与指纹（M5 的 G3）：`root:INDEX.md` 与 `root:.idx.toml`。
	// 它们不是配置项，但"排除了什么"确实变了，所以 cov 必须跟着变。
	for _, p := range rootExclude {
		seen["root:"+p] = struct{}{}
	}
	for _, p := range r.Presets {
		seen["preset:"+p] = struct{}{}
	}

	lines := make([]string, 0, len(seen))
	for line := range seen {
		lines = append(lines, line)
	}
	sort.Strings(lines)
	return lines
}

// Validate 校验规则形态：排除项只允许「目录（以 / 结尾）」与「基名 glob（不含 /）」两种（§2.2）。
//
// 它是**形态**校验，不查文件系统：`node_modules/` 写对了但项目里没有这个目录，
// 依然是合法规则（命中 0 个文件，`idx status --excluded` 会如实报 0）。
func (r Rules) Validate() error {
	switch r.Backend {
	case "", indexfile.KindGit, indexfile.KindSVN, indexfile.KindDir:
	default:
		return fmt.Errorf("backend %q 不认识（只支持 git / svn / dir，省略则由现场探测决定）", r.Backend)
	}
	if r.MaxFileBytes < 0 {
		return fmt.Errorf("体积上限不能为负（%d）：-1 之类的值会让每个文件都被排除", r.MaxFileBytes)
	}
	for _, ext := range r.Extensions {
		if ext == "" {
			return fmt.Errorf("后缀白名单里有空项：空后缀会匹配到没有后缀的文件（如 LICENSE）")
		}
		if ext != strings.ToLower(ext) {
			return fmt.Errorf("后缀 %q 不是小写：白名单统一小写、不带点，避免 Go/go 被当成两个后缀", ext)
		}
		if strings.Contains(ext, ".") {
			return fmt.Errorf("后缀 %q 带点：白名单写法是 %q 而不是 %q（§2.2）", ext, strings.TrimPrefix(ext, "."), ext)
		}
		if strings.Contains(ext, "/") {
			return fmt.Errorf("后缀 %q 含 /：后缀是文件扩展名，路径匹配请用 exclude 规则", ext)
		}
	}
	for _, rule := range r.Exclude {
		if err := validateExcludeRule(rule); err != nil {
			return err
		}
	}
	for _, p := range r.Presets {
		if _, ok := knownPresets[p]; !ok {
			return fmt.Errorf("预设 %q 不认识（目前只有 vendor-libs，且默认不开；§9.1.1）", p)
		}
	}
	return nil
}

// validateExcludeRule 判定一条排除规则的形态，并在错误信息里**指出两种合法形态**。
//
// 用户写 `src/*.go` 时最需要知道的不是"你错了"，而是"应该写成 `*.go` 或 `src/`"。
func validateExcludeRule(rule string) error {
	if rule == "" {
		return fmt.Errorf("排除规则不能为空字符串")
	}
	if strings.HasPrefix(rule, "/") {
		return fmt.Errorf("排除规则 %q 是绝对路径：规则相对项目根，绝对路径在任何副本上都匹配不到，"+
			"而且会让 cov 违反 I7′（§2.2）", rule)
	}
	if strings.HasSuffix(rule, "/") {
		return nil // 目录形态
	}
	if strings.Contains(rule, "/") {
		return fmt.Errorf("排除规则 %q 含 / 却不以 / 结尾：只允许两种形态——"+
			"目录规则以 / 结尾（如 node_modules/），基名 glob 不含 /（如 *.pb.go）；"+
			"要收窄范围请用 extensions 收窄后缀，本项目不支持正则与反选（§2.2）", rule)
	}
	// 基名 glob 必须是合法 glob：`[` 形态上是基名 glob，但 path.Match 永远报错，
	// 静默接受等于让这条规则永远不生效（而用户以为它在生效）。
	if _, err := path.Match(strings.ToLower(rule), ""); err != nil {
		return fmt.Errorf("排除规则 %q 不是合法的 glob（path.Match 语义，§2.2）：%v", rule, err)
	}
	return nil // 基名 glob 形态
}
