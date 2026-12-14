package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/HosheaLi/idx/internal/coverage"
)

// 本文件实现 `idx rules`：查看 / 修改项目覆盖规则里的后缀白名单。
//
// 为什么需要它：后缀白名单内置 27 项，`.vue` / `.svelte` 这类**项目特定**的类型
// 默认不在里面；而覆盖规则必须随项目走（§2.2 的 I7′：规则只活在本机，同仓库在
// 另一台机器上就会算出不同的 cov 与 src_id）。此前唯一的改法是手写
// `<root>/.idx.toml`——对面板用户不现实。
//
// 命令分成两个动作：
//
//	idx rules                                 看生效规则（默认从内置与 .idx.toml 合并）
//	idx rules set-extensions <ext>...          整体替换白名单并写回 .idx.toml
//
// **写入只动 `extensions` 一项**（coverage.WriteExtensions）：`backend`、
// `max_file_bytes`、`exclude`、`preset` 与注释逐字保留。

// rulesJSONVersion 是 `idx rules --json` 信封的版本（与 status 独立演进）。
const rulesJSONVersion = 1

// rulesEnvelope 与 status 的信封同形（success / data / error / meta），
// 让插件与脚本用同一套判断，不必为第二个命令另写一份解析。
type rulesEnvelope struct {
	Success bool       `json:"success"`
	Data    *rulesData `json:"data"`
	Error   *string    `json:"error"`
	Meta    rulesMeta  `json:"meta"`
}

type rulesMeta struct {
	Version int `json:"version"`
}

// rulesData 是生效的覆盖规则（字段顺序即输出顺序）。
//
// `source` / `path` 让面板知道"这条规则来自内置默认还是项目文件"——
// 改完之后的提示与"是否是项目自己的规则"直接相关。
type rulesData struct {
	Source string `json:"source"` // default | file
	Path   string `json:"path"`   // source=file 时是 .idx.toml 的绝对路径，否则 ""
	// Backend 是 .idx.toml 的顶层 backend（"" = 现场探测）。
	Backend string `json:"backend"`
	// Extensions 是生效白名单（已规范化：小写、不带点、按 .idx.toml 的写法）。
	Extensions []string `json:"extensions"`
	// BuiltinExtensions 是二进制内置默认，**恒为完整 27 项**。
	//
	// 面板的勾选列表要靠它：项目自定义过白名单时，生效列表里已经没有内置项，
	// 但用户仍然需要能把默认项加回来。
	BuiltinExtensions []string `json:"builtin_extensions"`
	MaxFileBytes      int64    `json:"max_file_bytes"`
	Exclude           []string `json:"exclude"`
	Presets           []string `json:"presets"`
	Cov               string   `json:"cov"`
	// Change 只在 set-extensions 时出现，描述这次写入改变了什么。
	Change *rulesChange `json:"change,omitempty"`
}

// rulesChange 是写入前后的差集（按后缀排序）。
type rulesChange struct {
	Added       []string `json:"added"`
	Removed     []string `json:"removed"`
	BeforeCount int      `json:"before_count"`
	AfterCount  int      `json:"after_count"`
	BeforeCov   string   `json:"before_cov"`
	AfterCov    string   `json:"after_cov"`
}

// runRules 实现 `idx rules`。
func runRules(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("rules", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}

	sub := fs.Args()
	if len(sub) > 0 && sub[0] != "set-extensions" {
		fmt.Fprintf(stderr, "未知的子命令 %q（只有 set-extensions）\n", sub[0])
		fmt.Fprintln(stderr, "用法：idx rules [--repo P] [--json]")
		fmt.Fprintln(stderr, "      idx rules [--repo P] [--json] set-extensions <后缀>...")
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		if *asJSON {
			return emitRulesFailure(stdout, stderr, err.Error(), exitUnknown)
		}
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	if len(sub) == 0 {
		return emitRules(stdout, stderr, p.root, p.rules, nil, *asJSON)
	}

	exts := sub[1:]
	if len(exts) == 0 {
		fmt.Fprintln(stderr, "set-extensions 需要至少一个后缀：idx rules set-extensions go py vue")
		return exitUnknown
	}
	before, after, err := coverage.WriteExtensions(p.root, exts)
	if err != nil {
		if *asJSON {
			return emitRulesFailure(stdout, stderr, err.Error(), exitUnknown)
		}
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	change := diffExtensions(before, after)
	return emitRules(stdout, stderr, p.root, after, change, *asJSON)
}

// diffExtensions 求写入前后的增删集合（按后缀排序）。
func diffExtensions(before, after coverage.Rules) *rulesChange {
	oldSet := make(map[string]bool, len(before.Extensions))
	for _, ext := range before.Extensions {
		oldSet[ext] = true
	}
	newSet := make(map[string]bool, len(after.Extensions))
	for _, ext := range after.Extensions {
		newSet[ext] = true
	}
	change := &rulesChange{
		Added:       []string{},
		Removed:     []string{},
		BeforeCount: len(before.Extensions),
		AfterCount:  len(after.Extensions),
		BeforeCov:   before.Fingerprint(),
		AfterCov:    after.Fingerprint(),
	}
	for ext := range newSet {
		if !oldSet[ext] {
			change.Added = append(change.Added, ext)
		}
	}
	for ext := range oldSet {
		if !newSet[ext] {
			change.Removed = append(change.Removed, ext)
		}
	}
	sort.Strings(change.Added)
	sort.Strings(change.Removed)
	return change
}

// emitRules 输出一次规则快照（文本或 JSON）。
func emitRules(stdout, stderr io.Writer, root string, rules coverage.Rules, change *rulesChange, asJSON bool) int {
	path := filepath.Join(root, coverage.ConfigFileName)
	source := "default"
	if _, err := os.Stat(path); err == nil {
		source = "file"
	} else if !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(stderr, "读取 %s 失败：%v\n", path, err)
		return exitUnknown
	} else {
		path = ""
	}

	if asJSON {
		data := &rulesData{
			Source:            source,
			Path:              path,
			Backend:           string(rules.Backend),
			Extensions:        nonNil(rules.Extensions),
			BuiltinExtensions: nonNil(coverage.DefaultRules().Extensions),
			MaxFileBytes:      rules.MaxFileBytes,
			Exclude:           nonNil(rules.Exclude),
			Presets:           nonNil(rules.Presets),
			Cov:               rules.Fingerprint(),
			Change:            change,
		}
		env := rulesEnvelope{Success: true, Data: data, Meta: rulesMeta{Version: rulesJSONVersion}}
		body, err := json.MarshalIndent(env, "", "  ")
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
		if _, err := fmt.Fprintf(stdout, "%s\n", body); err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
		return exitOK
	}

	sourceText := "内置默认（项目根没有 .idx.toml）"
	if source == "file" {
		sourceText = path
	}
	fmt.Fprintf(stdout, "规则来源  %s\n", sourceText)
	fmt.Fprintf(stdout, "cov      %s\n", rules.Fingerprint())
	backend := string(rules.Backend)
	if backend == "" {
		backend = "（未指定，现场探测）"
	}
	fmt.Fprintf(stdout, "backend  %s\n", backend)
	fmt.Fprintf(stdout, "后缀     （%d）%s\n", len(rules.Extensions), strings.Join(rules.Extensions, " "))
	fmt.Fprintf(stdout, "体积上限  %d 字节\n", rules.MaxFileBytes)
	fmt.Fprintf(stdout, "排除     （%d）%s\n", len(rules.Exclude), strings.Join(rules.Exclude, " "))
	presets := "无"
	if len(rules.Presets) > 0 {
		presets = strings.Join(rules.Presets, " ")
	}
	fmt.Fprintf(stdout, "预设     %s\n", presets)

	if change != nil {
		added := "无"
		if len(change.Added) > 0 {
			added = strings.Join(change.Added, " ")
		}
		removed := "无"
		if len(change.Removed) > 0 {
			removed = strings.Join(change.Removed, " ")
		}
		fmt.Fprintf(stdout, "\n已写入 %s\n", path)
		fmt.Fprintf(stdout, "后缀 %d → %d 项（新增：%s；移除：%s）\n", change.BeforeCount, change.AfterCount, added, removed)
		fmt.Fprintf(stdout, "cov %s → %s\n", change.BeforeCov, change.AfterCov)
		if change.BeforeCov != change.AfterCov {
			fmt.Fprintln(stdout, "索引已过期：运行 idx build 重建（新增文件按文件计费；缓存命中的文件不花模型钱）。")
		} else {
			fmt.Fprintln(stdout, "覆盖规则没有变化。")
		}
	}
	return exitOK
}

// emitRulesFailure 输出命令级失败的 JSON（success:false、data:null）。
func emitRulesFailure(stdout, stderr io.Writer, message string, code int) int {
	env := rulesEnvelope{Success: false, Error: &message, Meta: rulesMeta{Version: rulesJSONVersion}}
	body, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if _, err := fmt.Fprintf(stdout, "%s\n", body); err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	return code
}
