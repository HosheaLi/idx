// Package gitrepo 是 Source 接缝的 git backend。
//
// 它是**唯一**调用 `git` 的地方：上层（漂移检测、三个只读命令、写入路径）
// 只认 source.Source，不认识 git（ARCHITECTURE §3.0）。
//
// 路径输出的纪律，**承重的是 `-z`**：
//
//   - 所有**输出路径**的命令带 `-z`。NUL 分隔的输出不做**任何**转义——实测含
//     `"`、反斜杠、控制字符、非 ASCII 的路径都原样给出；
//   - 所有命令另带 `-c core.quotepath=false`，它是**冗余兜底**：路径输出既然都走
//     `-z`，这个参数就已不生效（实测）。留着它是为了防止将来新增一个不带 `-z`
//     的输出命令时悄悄退回转义——那时 `Read` 会拿到**假路径**并必定失败。
//
// 转义的后果是实测过的：`ls-tree` 把 `src/qu"ote.go` 输出成 `"src/qu\"ote.go"`、
// 把 `中文.go` 输出成 `"\344\270\255\346\226\207.go"`，拿它们 `cat-file` 得到
// `fatal: path does not exist`，而覆盖集合里会多出一个永远 `MISSING` 的幽灵。
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HosheaLi/idx/internal/source"
)

// gitTimeout 是单条 git 子进程的兜底超时。
//
// 调用方 ctx 上的 deadline 优先；没有时才用它。理由很实际：
// 这三个只读命令跑在 pre-commit 的**提交路径**上，一个挂死的 git
// （网络文件系统、被别的进程持有的锁）不该让用户的提交永远等下去。
const gitTimeout = 30 * time.Second

// gitlinkMode 是 submodule 在 ls-tree 里的 mode。它是**唯一**的定义处：
// `Files` 用它跳过 gitlink（内容不在本仓库），`Submodules` 用它挑出它们（M5 的 G2）。
const gitlinkMode = "160000"

// Repo 是一个 git 数据源。
//
// 它本身**不持有任何缓存**：每次调用都去问 git。缓存是 §3.2 自建 stat 缓存的
// 职责，它有自己明确的"只用于证伪"规则，混进这里会让那套规则失效。
type Repo struct {
	// root 是项目根（`--show-toplevel` 的结果，物理路径）。
	//
	// ⚠️ **不是** Open 时传入的目录：从子目录调用时，两者不同。
	// 覆盖集合里的路径必须始终相对仓库根，否则同一个仓库在两个目录下
	// 会给出两份结论（TESTING §5 的回归防线）。
	root string

	// gitDir 是 `--absolute-git-dir` 的结果。git 下它就是 <状态目录> 的父目录
	// （per-worktree，§2.1）；worktree 里它是 `.git/worktrees/<name>`，
	// 所以上层**绝不能**硬编码 `<root>/.git/idx`。
	gitDir string
}

var _ source.Source = (*Repo)(nil)

// StatusBetween 不在 Source 接口里，是可选能力（source.ChangeDetail）；
// 这行断言让它仍然"编译期可见"——签名写错会在编译时报出来，而不是等到
// 上层类型断言失败后悄悄退化成"保守按 C4 处理"。
var _ source.ChangeDetail = (*Repo)(nil)

// Open 打开 dir 所在的 git 仓库。dir 可以是仓库内的**任意目录**。
func Open(ctx context.Context, dir string) (*Repo, error) {
	rootOut, _, err := execGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		// 不猜原因。实测：unborn HEAD（只有 init、没有提交）上
		// `--show-toplevel` 是 **exit 0**，所以"没有提交历史"这个说法不成立；
		// 而 git 根本没装时，exec 的错误也会落到这里——那是环境问题，
		// 不是"这个目录不是仓库"，让用户按错的线索去查会更久。
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("未找到 git 可执行文件（git backend 需要 git ≥ 2.30 在 PATH 中）: %w", err)
		}
		return nil, fmt.Errorf("无法把 %s 解析为 git 仓库: %w", dir, err)
	}
	root := strings.TrimSpace(string(rootOut))
	if root == "" {
		return nil, fmt.Errorf("%s 不是 git 仓库：rev-parse --show-toplevel 返回空", dir)
	}

	// 用 --absolute-git-dir 而不是拼接 root/.git：worktree 与 submodule 里
	// `.git` 是一个**文件**（内容是 `gitdir: …`），拼接会得到
	// `mkdir: .git: Not a directory`（实测，§2.1）。
	gitDirOut, _, err := execGit(ctx, root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, fmt.Errorf("解析 %s 的 git 目录失败: %w", root, err)
	}

	return &Repo{root: root, gitDir: strings.TrimSpace(string(gitDirOut))}, nil
}

// Root 返回项目根（物理路径）。上层用它找 INDEX.md 与 `.idx.toml`。
func (r *Repo) Root() string { return r.root }

// GitDir 返回 per-worktree 的 git 目录。状态目录 `<git-dir>/idx/` 建在它下面（§2.1）。
//
// 调用方是切片 7/9 的状态目录与写入路径；测试用它在 worktree 下断言
// 它不等于 `<root>/.git`——那是个**文件**。
func (r *Repo) GitDir() string { return r.gitDir }

func (r *Repo) Kind() source.Kind { return source.KindGit }

// Identify 返回 HEAD 的 commit sha。
func (r *Repo) Identify(ctx context.Context) (string, error) {
	out, _, err := execGit(ctx, r.root, "rev-parse", "HEAD")
	if err != nil {
		// unborn HEAD（只有 init、没有提交）会走到这里。上层据 PRD §8
		// 报「尚无提交，无可索引内容」并 exit 2——**不能**报成 CLEAN。
		return "", fmt.Errorf("取 HEAD 失败（仓库尚无提交？）: %w", err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return "", errors.New("HEAD 为空：仓库尚无提交，没有可索引的内容")
	}
	return id, nil
}

// Submodules 返回 rev 上的 submodule（gitlink）路径，按路径排序。
//
// 它是 **Source 的可选能力**（不是接口方法）：只有 git 有 gitlink 这个概念，
// 把它加进 `Source` 会逼着 dir/svn 各实现一个恒空的方法、还要动契约套件。
// 调用方用类型断言探测（`cmd` 侧见 snapshot 的 submodules 字段）。
//
// M5 的 G2：真机验收发现 RepoA 的两个真实依赖（GRDB.swift / Factory）是 submodule，
// 它们**不进覆盖集合**（内容不在本仓库，`Read` 必定失败），于是读索引的 agent
// 完全不知道这两个依赖存在。这里只把"有哪些"暴露出来，让 status 报得出来；
// 让它们成为一等公民（生成条目 + R 可指向）是 M6 的事。
func (r *Repo) Submodules(ctx context.Context, rev string) ([]string, error) {
	// 与 Files 同一条纪律：`source.Current` 是空串哨兵，直接喂给 git 会得到
	// `fatal: Not a valid object name`——M5 实现这条时第一次跑测试就是这么红的。
	if rev == source.Current {
		rev = "HEAD"
	}
	out, _, err := execGit(ctx, r.root, "ls-tree", "-r", "-z", rev)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, line := range splitNUL(out) {
		meta, path, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		// 形如 `<mode> <type> <sha>`；只认 gitlink（mode 160000）。
		if fields := strings.Fields(meta); len(fields) == 3 && fields[0] == gitlinkMode {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// Files 枚举 rev 上的全部被跟踪文件（含体积与 blob sha1）。
//
// 它**不做**白名单/体积/二进制过滤：那些是 §9.1 的覆盖集合规则，属于上层。
// 这里返回的是「候选」——一个有确定口径、可被独立复核的集合。
func (r *Repo) Files(ctx context.Context, rev string) ([]source.FileMeta, error) {
	if rev == source.Current {
		rev = "HEAD"
	}

	// `-l` 会按偏移读对象头，实测 `ls-tree -r` 14.6ms → `-r -l` 18.7ms（+4.1ms）。
	// 这 4ms 换来的是**不必对每个文件 stat**，值。
	// `-z`：路径按 NUL 分隔、**不做 C 风格转义**（见包注释）。
	// `-l` 与 `-z` 可同时用，条目内部仍是 `meta<TAB>path`（实测）。
	out, _, err := execGit(ctx, r.root, "ls-tree", "-r", "-l", "-z", rev)
	if err != nil {
		return nil, fmt.Errorf("枚举 %s 的文件失败: %w", rev, err)
	}

	lines := splitNUL(out)
	metas := make([]source.FileMeta, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		// ⚠️ metadata 与 path 之间是 **TAB**，metadata 内部是空格（§9.1.0 实测）。
		// 按空白切会把 `my file.go` 截成 `my`。
		meta, path, ok := strings.Cut(line, "\t")
		if !ok {
			return nil, fmt.Errorf("ls-tree 输出缺少 TAB 分隔，无法解析: %q", line)
		}
		fields := strings.Fields(meta)
		if len(fields) != 4 {
			return nil, fmt.Errorf("ls-tree 输出字段数不是 4: %q", line)
		}
		mode, digest, size := fields[0], fields[2], fields[3]

		// submodule（gitlink）的两个理由都要排除：
		//   1. 它的第 4 列是 `-`，ParseInt 会失败；
		//   2. 更根本的是内容根本不在本仓库里，Read 必定失败——
		//      契约要求「Files 返回的每个路径都能 Read」。
		// `ls-tree -r` 也不递归进 submodule，所以里面的文件本就不在覆盖集合里。
		if mode == gitlinkMode {
			continue
		}

		n, err := strconv.ParseInt(size, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ls-tree 体积列无法解析（mode=%s）: %q", mode, line)
		}
		metas = append(metas, source.FileMeta{Path: path, Size: n, Digest: digest})
	}
	return metas, nil
}

// Changed 返回相对**记录的**快照变化的路径（含未提交改动）。
//
// 它是**工作区谓词**，不过滤覆盖集合（§9.1.4 的过滤是上层的事）。
// 门禁不得使用它——见 source.Source 的注释与 ARCHITECTURE §3.4。
func (r *Repo) Changed(ctx context.Context, idx source.Indexed) ([]string, error) {
	if idx.ID == "" {
		return nil, errors.New("记录的快照没有 src_id，无法比对（标记损坏？）")
	}

	// 只给一个 commit：另一端是**工作区**，因此包含未提交的改动。
	// 用内容比对而不是提交列表比对——后者在「改了又改回」时会误报（§3.7 实测）。
	tracked, _, err := execGit(ctx, r.root, "diff", "--name-only", "-z", idx.ID)
	if err != nil {
		return nil, fmt.Errorf("比对 %s 与工作区失败: %w", idx.ID, err)
	}
	// 未跟踪文件：它们不属于任何提交，sync 永远覆盖不到，
	// 上层据此报 MISSING 而不是 STALE，否则就是永久 STALE（§3.5）。
	untracked, _, err := execGit(ctx, r.root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("枚举未跟踪文件失败: %w", err)
	}

	return dedupSorted(tracked, untracked), nil
}

// StateDir 返回 per-worktree 的状态目录 `<git-dir>/idx`（§2.1）。
//
// 它**不创建目录**：status / read 是只读命令，算一个路径不该在仓库里留下东西
// （D9 只允许写 stat.tsv 这个缓存，而写它的人负责建目录）。
//
// 用 gitDir 而不是拼接 `<root>/.git`：worktree 与 submodule 里 `.git` 是一个
// **文件**（内容是 `gitdir: …`），拼接会得到 `mkdir: .git: Not a directory`（实测）。
func (r *Repo) StateDir() string { return filepath.Join(r.gitDir, "idx") }

// ChangedBetween 返回两个提交之间变化的路径（提交↔提交，**不碰工作区**）。
//
// 它是 status 的 **L1 判据**（§9.1.3.1），成本 9.4ms 且不随规模变。
// 排序、去重，因为上游要逐行断言（E2E）。
//
// 两个错误分支都是承重的：
//
//   - 空 rev 必须报错。`git diff <from>`（只给一个 rev）比的是 from↔**工作区**——
//     那正是切片 6 禁用的工作区谓词。放行空参数 = 让这个谓词静默变形，
//     而门禁接上它就是死锁（§3.4）。
//   - 不存在的 rev 交给 git 报错，**绝不返回空清单**：空清单在上游的意思是
//     「没有漂移」，而这里的意思是「无法比对」；两者混淆就是一次静默的 CLEAN。
func (r *Repo) ChangedBetween(ctx context.Context, from, to string) ([]string, error) {
	if from == "" || to == "" {
		return nil, fmt.Errorf(
			"比对两个提交需要两个 rev（from=%q, to=%q）：只给一个会退化成与工作区比对", from, to)
	}
	// `-z`：路径按 NUL 分隔、不做任何转义（包注释）。
	// `--end-of-options`：rev 来自 INDEX.md 的标记，是外部输入；它若以 `-` 开头，
	// 不加这个就会被 git 当成选项解析。git ≥ 2.24 支持，项目本就要求 ≥ 2.30。
	out, _, err := execGit(ctx, r.root,
		"diff", "--name-only", "-z", "--end-of-options", from, to)
	if err != nil {
		return nil, fmt.Errorf("比对 %s 与 %s 失败: %w", from, to, err)
	}
	return dedupSorted(out), nil
}

// StatusBetween 返回两个状态之间的变化**与状态位**（source.ChangeDetail）。
//
// 用 `diff --name-status -M -z`，输出契约由 git 定，实测（Apple Git 2.54）：
//
//	D\0b.go\0M\0d/c.go\0A\0new.go\0R100\0a.go\0renamed.go\0
//
// 即"状态 token 与路径交替出现"，改名/复制多带一段旧路径。`-M` 打开改名检测：
// 不开的话改名会退化成"一个删除 + 一个新增"，而 §7.1 的 C4 对改名的动作包含
// `[[引用]]` 重定向——丢掉这个信息就只能靠路径猜，猜错的表现是邻居的反向表残留。
//
// 只保留**首字母**作为状态位：`R100` 的相似度分数对本项目没有用途，
// 而把 `R100` 原样当状态用，会让上层的 `switch status` 永远匹配不上 `'R'`。
func (r *Repo) StatusBetween(ctx context.Context, from, to string) ([]source.FileChange, error) {
	if from == "" || to == "" {
		return nil, fmt.Errorf(
			"比对两个提交需要两个 rev（from=%q, to=%q）：只给一个会退化成与工作区比对", from, to)
	}
	out, _, err := execGit(ctx, r.root,
		"diff", "--name-status", "-M", "-z", "--end-of-options", from, to)
	if err != nil {
		return nil, fmt.Errorf("比对 %s 与 %s 的状态失败: %w", from, to, err)
	}
	parts := splitNUL(out)
	changes := make([]source.FileChange, 0, len(parts)/2)
	for i := 0; i < len(parts); i += 2 {
		status := parts[i]
		if status == "" || i+1 >= len(parts) {
			// 奇数个 token 或空 token：输出被截断或形状变了。
			// **报错而不是跳过**——跳过会让"解析器坏了"表现为"这次提交只改了几个文件"。
			return nil, fmt.Errorf("git diff --name-status 输出形状异常：第 %d 段为 %q", i+1, status)
		}
		c := source.FileChange{Path: parts[i+1], Status: status[0]}
		switch c.Status {
		case 'R', 'C':
			if i+2 >= len(parts) {
				return nil, fmt.Errorf("git diff --name-status 的 %s 记录缺少新路径", status)
			}
			c.OldPath, c.Path = c.Path, parts[i+2]
			i++
		}
		changes = append(changes, c)
	}
	return changes, nil
}

// HasCommit 报告 id 是否是**本副本上**可用的提交——即 src_id 能不能重算（§3.7）。
//
// 缺失 → (false, nil)，调用方据此报 UNVERIFIABLE（exit 2 **放行**）；
// 其他失败（git 不可用 / ctx 取消）→ error。把两者混起来，就是让一次
// `git commit --amend` 把用户挡在提交之外。
//
// 探活用 `rev-parse --verify --quiet <id>^{commit}`，**不是**冻结文档点名的
// `cat-file -e`。实测（Apple Git 2.54，本机）：
//
//	git cat-file -e <缺失对象>^{commit}   →  exit **128** + "fatal: Not a valid object name"
//	git cat-file -e <blob>^{commit}       →  exit **128** + "expected commit type"
//	git rev-parse --verify --quiet <上述>  →  exit **1**、无输出
//
// 也就是说本机 git 上 `cat-file -e` 根本不返回文档化的 exit 1，按退出码无法把
// 「对象不在本副本」与「git 故障」分开；而按错误文案判定会被 locale 带偏
// （git 的 fatal 文案走 gettext）。`--verify --quiet` 恰是 git 给脚本准备的探活
// 原语，语义与冻结要求逐条一致：存在且能剥成 commit → exit 0（+ oid）；
// 缺失 / 非提交 / 非法 id → exit 1 且无输出；其余为非 1 的真实故障。
// 只跑一条子进程，不解析任何文案。
func (r *Repo) HasCommit(ctx context.Context, id string) (bool, error) {
	// 空 id 必须报错：空串会让 git 去解释一个空 rev，而调用方会把它误读成
	// 「这个 src_id 不可验」——实际是标记缺少 src_id，两件事的修法不同。
	if id == "" {
		return false, errors.New("提交 id 为空，无法探活（标记缺少 src_id？）")
	}
	oid, err := r.ResolveCommit(ctx, id)
	if err != nil {
		return false, err
	}
	return oid != "", nil
}

// ResolveCommit 把任意 rev（短 sha / tag / 分支名 / HEAD）解析成**完整的提交 sha**。
//
// 不存在 / 不是提交 / 非法 id → ("", nil)；其他失败（git 不可用、ctx 取消）→ error。
//
// 为什么要"解析成完整 sha"而不是原样用：`src_id` 是**断言**——"这份索引描述的是
// 那个提交"。把 tag 名写进去，断言就变成"那个名字此刻指向的提交"，
// 而 tag 会移动、分支名更会。标记里只能出现不可变的东西（I7′ 的同一条纪律）。
//
// 实现与探活共用一条子进程：`rev-parse --verify --quiet <id>^{commit}`
// 既能判"是不是提交"，也能顺带给出 sha——拆成两次调用只是多一次 fork。
func (r *Repo) ResolveCommit(ctx context.Context, rev string) (string, error) {
	if rev == "" {
		return "", errors.New("rev 为空，无法解析（标记缺少 src_id？）")
	}
	out, code, err := execGit(ctx, r.root,
		"rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	switch {
	case err == nil:
		return strings.TrimSpace(string(out)), nil
	case code == 1:
		// git 明确回答"这个 rev 在本副本上不是提交"——这是正常结论，不是错误。
		return "", nil
	default:
		// code == -1（进程没正常退出：启动失败/被 ctx 打断）或非 1 的退出码。
		return "", fmt.Errorf("解析 %s 失败: %w", rev, err)
	}
}

// CoveredBy 报告记录的快照是否覆盖 HEAD——**门禁用的谓词**。
//
// 两段式，因为这两个成本差一个量级，而门禁跑在用户的提交路径上：
//
//	快路径  git diff --quiet <id> HEAD            —— 无差异就返回，实测 9.4ms、不随规模变
//	慢路径  git diff --name-only <id> HEAD + 客户端求交 —— 只有真落后时才走
//
// ⚠️ **不把 covered 当命令行 pathspec**（虽然 R8 的验收公式是那个形状）：
// 6,616 个路径 ≈ 200KB，逼近 macOS 的 ARG_MAX（256KB）；而 `git diff` 也不支持
// `--pathspec-from-file`（实测 exit 129，Apple Git 2.54）。分批调用会把 1 次
// 子进程变成十几次，恰好毁掉这条路唯一的优点。
func (r *Repo) CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error) {
	if idx.ID == "" {
		return false, errors.New("记录的快照没有 src_id，无法判定覆盖关系（标记损坏？）")
	}
	// 空覆盖集合不是「无事发生」，而是「无法判定」：上层映射为 exit 2
	// （PRD §8：覆盖集合为空不报 CLEAN）。
	if len(covered) == 0 {
		return false, errors.New("覆盖集合为空，无法判定覆盖关系")
	}

	_, code, err := execGit(ctx, r.root, "diff", "--quiet", idx.ID, "HEAD")
	switch {
	case err == nil:
		return true, nil // 两个提交之间没有任何差异
	case code == 1:
		// 有差异——但要回到**覆盖集合内**判断（§9.1.4）：
		// 否则改一个 PNG、改一个构建产物都会阻断提交，直接违反 R10 的验收。
	default:
		return false, fmt.Errorf("比对 %s 与 HEAD 失败: %w", idx.ID, err)
	}

	// 慢路径复用 ChangedBetween（同一份「提交↔提交」语义只有一处）。
	// ⚠️ 上面的 `diff --quiet` 快路径**必须先跑**：慢路径要付一次完整 diff 的代价，
	// 而快路径实测 9.4ms 且不随规模变（§3.7，6,616 文件）——那是 `idx verify` 的成本。
	changed, err := r.ChangedBetween(ctx, idx.ID, "HEAD")
	if err != nil {
		return false, fmt.Errorf("取 %s 与 HEAD 的差异清单失败: %w", idx.ID, err)
	}
	inCovered := make(map[string]bool, len(covered))
	for _, p := range covered {
		inCovered[p] = true
	}
	for _, p := range changed {
		if inCovered[p] {
			return false, nil
		}
	}
	return true, nil
}

// Read 读取 rev 对应状态下 path 的内容。
func (r *Repo) Read(ctx context.Context, rev, path string) ([]byte, error) {
	if rev == source.Current {
		rev = "HEAD"
	}
	// `cat-file blob <rev>:<path>`：path 里的冒号不会造成歧义（git 按第一个冒号
	// 切分 rev），而这里传进来的路径来自 ls-tree，永远是相对仓库根的相对路径。
	out, _, err := execGit(ctx, r.root, "cat-file", "blob", rev+":"+path)
	if err != nil {
		return nil, fmt.Errorf("读取 %s:%s 失败: %w", rev, path, err)
	}
	return out, nil
}

// execGit 是所有 git 子进程的唯一入口。
//
// 返回的 code 只在正常退出（0）或 git 自己以非零码退出时才有意义：
//
//	0   —— 成功
//	>0  —— git 的退出码（`diff --quiet` 的 1 表示"有差异"，不是错误）
//	-1  —— **进程根本没正常退出**（启动失败 / 被 ctx 打断），此时 err 一定非空
//
// 调用方判断"有差异"这类语义时只看 code；把 -1 当成 1 会静默吞掉环境故障。
func execGit(ctx context.Context, dir string, args ...string) (stdout []byte, code int, err error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	full := append([]string{"-C", dir, "-c", "core.quotepath=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf

	// WaitDelay 让超时成为**硬上界**：Stdout 是 bytes.Buffer 时 Go 走
	// os.Pipe + 拷贝 goroutine，若 git 派生的子进程（分页器、`diff.external`）
	// 还攥着写端，Run() 会越过 deadline 一直等下去——而这条路径上等着的是
	// 用户的 `git commit`。
	cmd.WaitDelay = 2 * time.Second

	if runErr := cmd.Run(); runErr != nil {
		// 被 ctx 打断（超时/取消）与 git 自己失败要分开：前者是环境问题，
		// 后者多半是命令用错了。
		if ctxErr := ctx.Err(); ctxErr != nil {
			return out.Bytes(), -1, fmt.Errorf("git %s 被中断: %w", strings.Join(args, " "), ctxErr)
		}
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return out.Bytes(), exitErr.ExitCode(), fmt.Errorf(
				"git %s 退出码 %d: %s",
				strings.Join(args, " "), exitErr.ExitCode(), strings.TrimSpace(errBuf.String()))
		}
		return nil, -1, fmt.Errorf("执行 git %s 失败: %w", strings.Join(args, " "), runErr)
	}
	return out.Bytes(), 0, nil
}

// withDefaultTimeout 在调用方没给 deadline 时兜底一个。
func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, gitTimeout)
}

// splitNUL 切开 git `-z` 的输出。
//
// **路径类的输出必须走 -z**：git 对含 `"`、`\`、控制字符的路径无条件做
// C 风格转义，`core.quotepath=false` 只关得掉非 ASCII 那一半（见包注释）。
// NUL 分隔的输出不做任何转义，这是拿到真实路径的唯一方式。
func splitNUL(out []byte) []string {
	text := strings.TrimRight(string(out), "\x00")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\x00")
}

// dedupSorted 把若干段 `-z` 输出合并成**排序、去重**的路径清单。
//
// `Changed`（工作区改动 + 未跟踪）与 `ChangedBetween`（提交↔提交）都要这个形状，
// 而它们的输出都要被上游逐行断言（E2E），所以顺序必须是确定的。
// 写在一处：两份手抄的循环迟早会有一份忘了排序。
func dedupSorted(outs ...[]byte) []string {
	seen := make(map[string]bool)
	var paths []string
	for _, out := range outs {
		for _, p := range splitNUL(out) {
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}
	sort.Strings(paths)
	return paths
}
