package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/coverage"
	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/statcache"
)

// runRead 实现 `idx read`（ARCHITECTURE §1.1，逐字节契约）。
//
// 它用的谓词比 status 多一步：覆盖谓词（L1，9.4ms）**＋ 被请求路径的局部比对**（L1′）。
// 只看 L1 的话，「改了文件还没提交」这种陈旧在读取时刻看不见——而那恰是 agent
// 一边改一边读的常态，PRD §7 判据 3 就落空了。L1′ 只读被请求的那几个文件，
// 不遍历目录、不用缓存，成本是微秒级。
func runRead(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("read", stderr)
	repo := fs.String("repo", "", "项目路径（默认当前目录）")
	if err := fs.Parse(args); err != nil {
		return exitUnknown
	}
	raw := fs.Args()
	if len(raw) == 0 {
		// read 的语义是"读这几个"；不给路径就退化成"读整份"，与 R2 相抵触。
		fmt.Fprintln(stderr, "read 至少需要一个 <path>（要读整份请用 idx status）")
		return exitUnknown
	}

	ctx := context.Background()
	p, err := openProject(ctx, *repo)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}

	// ── 前置门（§9.2）：不过就没有任何可断言的东西 ──────────────────
	switch p.verdict.Breach {
	case drift.BreachNone:
	case drift.BreachNotIndexed:
		fmt.Fprintln(stderr, p.verdict.Stderr)
		fmt.Fprintln(stderr, "运行 idx build 建立索引")
		return exitUnknown
	case drift.BreachCorrupt, drift.BreachBackendMismatch:
		fmt.Fprintln(stderr, p.verdict.Stderr)
		return exitUnknown
	case drift.BreachOverdue, drift.BreachUnverifiable:
		// 这两种有头行模板（§1.1），走 stdout，exit 2。
		fmt.Fprintln(stdout, p.verdict.Line)
		return exitUnknown
	}

	// ── 先预检全部路径，再输出（§1.1）──────────────────────────────
	// 输出要么完整、要么没有：半份输出会被当成"其余的不存在"。
	paths := make([]string, len(raw))
	for i, r := range raw {
		rel, err := normalizeRelPath(r)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return exitUnknown
		}
		paths[i] = rel
	}
	for _, rel := range paths {
		if _, ok := p.doc.Find(rel); ok {
			continue
		}
		// 不在索引里的路径也可能是合法的（未索引的新文件、被排除的文件），
		// 所以还要看工作区。只有两者都没有才叫"不存在于项目中"。
		if _, err := os.Lstat(filepath.Join(p.root, filepath.FromSlash(rel))); err != nil {
			fmt.Fprintf(stderr, "路径不存在于项目中: %s\n", rel)
			return exitUnknown
		}
	}

	s, err := p.snapshot(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitUnknown
	}
	if len(s.covered) == 0 {
		fmt.Fprintln(stderr, "覆盖集合为空")
		return exitUnknown
	}
	rep := drift.Classify(p.baseInput(s))

	items := p.classifyRequested(s, paths)

	// ── ① 新鲜度头（恒为第 1 行）───────────────────────────────────
	// 覆盖谓词为假（元数据层漂移）优先于局部变化：前者是"整份索引落后了"，
	// 后者是"你正要读的这几个文件变了"，读者需要先看到更严重的那条。
	// **只数"已变"**（M5 的 P8，真机安装时暴露）：MISSING / ORPHAN / EXCLUDED 是
	// "这次请求超出了索引的范围"，不是"索引脏了"。旧实现把"status 非空"都算作已变，
	// 于是 `idx read <一个被排除的 .plist>` 的首行是
	// `STALE 覆盖 HEAD（…） | 请求 1 个，已变 1 个（未提交）`——**索引明明是干净的**。
	// 对 agent 来说这是信任噪音：MCP 的 idx_read 首行说"索引脏了"，它就会开始怀疑
	// 后面每一条内容（而"新鲜度先于内容"这一层的全部价值就在这一行）。
	// 三种非"已变"状态照样逐条打在下面的明细里，读者不会失去信息。
	changed := 0
	for _, it := range items {
		if it.status == statusChanged {
			changed++
		}
	}
	switch {
	case rep.Drifted():
		fmt.Fprintf(stdout,
			"STALE 未覆盖 %s（%s → %s） | 覆盖集合内 %d 个文件已变 | 请求 %d 个，已变 %d 个\n",
			p.stateWord(), p.marker.SrcID, s.head, len(rep.Stale), len(paths), changed)
	case changed == 0:
		fmt.Fprintf(stdout,
			"CLEAN 覆盖集合与 %s 一致%s | 覆盖集合 %d 个文件 | 请求 %d 个，已变 0 个\n",
			p.stateWord(), coverPointClause(p, s), len(s.covered), len(paths))
	default:
		// `STALE` 在这里说的是"**你请求的这几个文件**在本地已变"，不是"索引与当前状态
		// 对不上"——所以前半句照旧断言覆盖集合一致，理由落在末尾的 `（未提交）`。
		// 旧措辞 `覆盖 HEAD（<src_id>）` 把建点写成了 HEAD（R-8）。
		fmt.Fprintf(stdout,
			"STALE 覆盖集合与 %s 一致%s | 覆盖集合 %d 个文件 | 请求 %d 个，已变 %d 个（未提交）\n",
			p.stateWord(), coverPointClause(p, s), len(s.covered), len(paths), changed)
	}

	// ── ② 逐路径明细（仅当存在非 CLEAN 的路径）─────────────────────
	// 字段间固定两个空格、不做列对齐：对齐会让 E2E 断言依赖终端宽度（§1.1）。
	for _, it := range items {
		if it.status == "" {
			continue
		}
		fmt.Fprintf(stdout, "  %s  %s  %s\n", it.status, it.rel, it.note)
	}

	// ── ③ 分隔线与条目正文（原样字节）───────────────────────────────
	blocks := make([]string, len(items))
	for i, it := range items {
		blocks[i] = it.block
	}
	fmt.Fprintln(stdout, "---")
	fmt.Fprintln(stdout, strings.Join(blocks, "\n\n"))

	if rep.Drifted() || changed > 0 {
		return exitDrift
	}
	return exitOK
}

// readItem 是单条被请求路径的判定结果。
type readItem struct {
	rel    string
	status string // "" = CLEAN；否则是 §1.1 的四个取值之一
	note   string // 明细行的说明
	block  string // 条目块原样字节，或占位块
}

// classifyRequested 逐条判定被请求的路径（§1.1 的 L1′）。
//
// 顺序即命令行参数顺序——E2E 要按那个顺序逐行断言，不能按索引里的顺序。
// statusChanged 是 §1.1 明细里的第一种状态（"工作区摘要 ≠ 基线"）。
//
// 抽成常量是因为它现在有两个用途：明细行的文本，以及**新鲜度头里"已变 k 个"的计数判据**
// （M5 的 P8：只有它才算"变"，MISSING/ORPHAN/EXCLUDED 不算）。
const statusChanged = "已变"

func (p *project) classifyRequested(s *snapshot, paths []string) []readItem {
	inCovered := make(map[string]bool, len(s.covered))
	for _, c := range s.covered {
		inCovered[c] = true
	}
	// 条目表按 §4.1.1 的兜底解析（含空格路径的末段若恰为 12 hex，整行才是路径）。
	entries, _ := p.resolveEntries(s.covered)

	items := make([]readItem, 0, len(paths))
	for _, rel := range paths {
		entry, hasEntry := entries[rel]
		it := readItem{rel: rel}

		switch {
		case inCovered[rel] && hasEntry:
			it.block = entry.Raw
			switch {
			case !entry.DigestOK:
				// 摘要缺失/非法 → 判为已变（§3.3）。原型在这里"显式跳过"过，
				// 结果是文件内容真改了仍报 stale=0 的静默漏报。
				it.status = statusChanged
				it.note = "条目头摘要缺失或非法（无可信基线，判为已变）"
			default:
				wd, err := p.worktreeDigest(rel)
				switch {
				case err != nil:
					// 读不到工作区文件时**不能**报 CLEAN：那正是"静默错误"。
					it.status = statusChanged
					it.note = "无法读取工作区文件：" + err.Error()
				case wd != entry.Digest:
					it.status = statusChanged
					it.note = fmt.Sprintf("工作区 %s ≠ 基线 %s", wd, entry.Digest)
				}
			}
		case inCovered[rel]:
			// 在覆盖集合里、索引里没有 → MISSING（§9.2）。它是六种状态里最危险的一种：
			// agent 对这块代码完全没有认知，而且不知道自己没有。
			it.status = "MISSING"
			it.note = "在覆盖集合内、索引无条目"
			it.block = placeholderBlock(rel, "（索引中没有这个文件的条目；它在覆盖集合内 —— 运行 idx sync 补上）")
		case hasEntry:
			it.status = "ORPHAN"
			it.note = "索引有、覆盖集合无（文件已删或已移出集合）"
			it.block = entry.Raw
		default:
			it.status = "EXCLUDED"
			it.note = p.exclusionNote(rel)
			it.block = placeholderBlock(rel, "（索引中没有这个文件的条目；它不在覆盖集合内 —— 见 idx status --excluded）")
		}
		items = append(items, it)
	}
	return items
}

// worktreeDigest 算工作区内容摘要的前 12 位（L1′ 的对照物）。
func (p *project) worktreeDigest(rel string) (string, error) {
	abs := filepath.Join(p.root, filepath.FromSlash(rel))
	d, err := statcache.Hash(abs, p.kind)
	if err != nil {
		return "", err
	}
	return shortDigest(d), nil
}

// exclusionNote 用覆盖规则重算一次该文件被排除的原因（§9.1.2 的可见性）。
func (p *project) exclusionNote(rel string) string {
	size := int64(-1)
	if info, err := os.Lstat(filepath.Join(p.root, filepath.FromSlash(rel))); err == nil {
		size = info.Size()
	}
	_, ex := p.rules.Classify(source.FileMeta{Path: rel, Size: size})
	if ex == nil {
		return "不在覆盖集合内"
	}
	switch ex.Reason {
	case coverage.ReasonSize:
		return fmt.Sprintf("后缀在白名单内但 %d B > %d B", size, p.rules.MaxFileBytes)
	case coverage.ReasonMinified:
		return "压缩产物（命中 " + ex.Rule + "）"
	case coverage.ReasonPath:
		return "路径排除（命中 " + ex.Rule + "）"
	case coverage.ReasonExt:
		// 报出**它自己的后缀**（2026-10-15 补）：只说"不在白名单内"时，读者得自己去
		// 查白名单才知道 `.xcconfig` 这种配置在不在里面——而"索引里没有 ≠ 项目里没有"
		// 正是这一行要挡住的那类误读。全量分布见 `idx status --excluded`。
		if ext := coverage.ExtOf(rel); ext != "" {
			return fmt.Sprintf("后缀 .%s 不在白名单内（分布见 idx status --excluded）", ext)
		}
		return "无后缀，不在白名单内（分布见 idx status --excluded）"
	default:
		return string(ex.Reason)
	}
}

// placeholderBlock 是"索引里没有这个文件的条目"时的占位块（§1.1）：
// 读者据此知道"不是漏印"，而是索引里确实没有。
func placeholderBlock(rel, why string) string {
	return "## " + rel + "\n" + why
}

// normalizeRelPath 把命令行给的路径规范化成相对项目根的 `/` 分隔形式。
//
// 拒绝绝对路径与任何逃出项目根的路径：路径最终会与 git 的输出（永远相对仓库根）
// 求交，一边是绝对路径的话交集恒为空——那种失配在结果上表现为"什么都没变"，最难查。
func normalizeRelPath(p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", fmt.Errorf("空路径")
	}
	if filepath.IsAbs(p) {
		return "", fmt.Errorf("路径必须是相对项目根的相对路径: %s", p)
	}
	clean := path.Clean(filepath.ToSlash(p))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("路径不能逃出项目根: %s", p)
	}
	return clean, nil
}
