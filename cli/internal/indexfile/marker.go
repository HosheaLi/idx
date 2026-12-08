// Package indexfile 负责 INDEX.md 的解析与序列化，以及两个状态文件
// （rejected.tsv / retired.tsv）的追加读写。
//
// INDEX.md 那一半只做纯文本变换，不碰 git、不碰模型、不碰文件系统——所有 IO 由调用方负责。
// 这样漂移检测与闸门都能在测试里用字符串直接驱动。
//
// 状态文件那一半（state.go）是**本包唯一的 IO**：冻结接口把它们放在这里
// （docs/plan/M2-接口冻结.md §3.4、D27/D28），因为它们与条目正文共享同一套
// "写出去的必须读得回来"的纪律。它们的内容不进 INDEX.md。
//
// **状态文件的转义规则**：四个字段里的 `\` `TAB` `LF` `CR` 分别写成
// `\\` `\t` `\n` `\r`，其余字节原样。于是**一条记录恒占一行、恒四列**，
// "列数不符 → error"这条判据就不会被记录内容本身（原文里的 TAB 或换行）触发。
// 时间用 time.RFC3339，只写状态文件，**绝不进 INDEX.md**（§4.1 第 2 条：
// 写运行时刻会让每次重跑都变字节，实测导致无限提交循环）。
package indexfile

import (
	"encoding/json"
	"fmt"
	"regexp"
)

// MarkerVersion 是当前支持的标记版本。
//
//   - v1 存 `src_tree`（工作树的临时树对象）。那个对象不被任何 commit 引用，
//     克隆后消失，会让 `idx status` 直接 `fatal: bad object`。
//   - v2 存 `src_commit`。只在 git 下有意义——svn 和无版本控制时没有"commit"可言。
//   - v3 存 `src_kind` + `src_id`，与数据源无关（见 docs/adr/0003）。
//   - **v4 增加 `cov`（覆盖规则指纹）**：规则一变，`MISSING`/`ORPHAN`/`EXCLUDED`
//     的判定基础整体改变，而这个变化在 v3 下**不可检出**——用户只会看到一堆
//     来历不明的 `MISSING`/`ORPHAN`（ARCHITECTURE §2.2）。
//
// **不同版本的语义不同，读不认识的版本必须报错，不能猜着读。**
const MarkerVersion = 4

// Kind 是数据源类型。取值只有三个，未知值一律判为损坏。
type Kind string

const (
	KindGit Kind = "git" // src_id = commit sha
	KindSVN Kind = "svn" // src_id = revision 号
	KindDir Kind = "dir" // src_id = 清单 sha256（无版本控制）
)

func (k Kind) valid() bool {
	return k == KindGit || k == KindSVN || k == KindDir
}

// Marker 是 INDEX.md 头部的机器标记。
//
// 它是**断言**而不是日志：它断言"这份索引描述的是 SrcKind/SrcID 标识的那个状态"。
// 只有**一次 sync 整体成功**才允许写入；进程中断、网络失败、认证失败时必须保持旧标记，
// 让 idx status 继续报告陈旧——诚实陈旧好过静默错误。
//
// 注意"闸门丢弃单条 S"**不算**整体失败：那只是少了一条约束，索引本身仍然自洽。
type Marker struct {
	Version int `json:"v"`

	// SrcKind 说明 SrcID 该怎么解释：git / svn / dir。
	SrcKind Kind `json:"src_kind"`

	// SrcID 是生成本索引时那个状态的标识，漂移检测的唯一依据。
	//
	// 它必须满足 **I7′「指纹可重算」**：在**任何副本**上都能独立重算——
	// 另一次克隆、导出的压缩包、另一台机器。
	//
	// 绝不存 tree oid、本机序号、绝对路径或任何"别处算不出来"的东西：
	// 那些不随克隆/复制传播，换台机器就读不懂自己的索引。
	//
	// 它同时是防线①：任何读取方（人、agent、别的工具）不必依赖 idx 二进制，
	// 拿它跟当前状态一比就知道要不要细查。
	SrcID string `json:"src_id"`

	// Cov 是**覆盖规则指纹**（12 个小写十六进制字符）：生成这份索引时所用的
	// 那套覆盖规则（后缀白名单 / 体积上限 / 排除表）的 sha256 前 12 位。
	// 算法见 ARCHITECTURE §2.2。
	//
	// 它与 Model/Prompt 是同一类判据——"整份索引的断言基础变了"：
	// 规则变了，`MISSING`/`ORPHAN`/`EXCLUDED` 全都换了含义，那份索引不能再被当作
	// "只是某些文件陈旧"。检出不符 → 报 OVERDUE 并提示重建。
	//
	// 它同样受 I7′ 约束：规则来自项目根的 `.idx.toml` 与二进制内置默认，
	// 任何副本上都能独立重算。
	Cov string `json:"cov"`

	// Model 与 Prompt 用于在换模型或改提示词后把整份索引判为过期。
	// 为空表示"这份索引不是模型生成的"（M1 的骨架阶段就是这样），因此省略不写。
	Model  string `json:"model,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

// covRE 是覆盖规则指纹的形状：12 个小写十六进制字符——与每条目摘要同形（§3.3）。
var covRE = regexp.MustCompile(`^[0-9a-f]{12}$`)

// validate 是"这个标记能不能当断言用"的**唯一**判据。
//
// ParseMarker 与 FormatMarker 共用它。两处各写一遍必然会漂移，
// 而漂移的表现就是"写出去的标记自己读不回来"——那正是标记最不该有的性质。
func (m Marker) validate() error {
	if m.Version != MarkerVersion {
		return fmt.Errorf(
			"idx-state 标记版本 %d 无法识别（本版本只支持 %d）；请运行 idx build 重建索引",
			m.Version, MarkerVersion)
	}
	if !m.SrcKind.valid() {
		return fmt.Errorf(
			"idx-state 标记的 src_kind %q 无法识别（只支持 git / svn / dir）；请运行 idx build 重建索引",
			m.SrcKind)
	}
	// 缺 SrcID 的标记会让下游去跑 `git diff "" HEAD`，那是 `fatal: bad revision ''`——
	// 比"没有标记"危险得多，因为调用方以为一切正常。
	if m.SrcID == "" {
		return fmt.Errorf("idx-state 标记缺少 src_id，无法据此判断新鲜度")
	}
	// cov 的形状也要校验：被改坏的 cov 与"规则真的变了"对用户的行动是一样的（重建），
	// 但让它显式暴露成"标记损坏"，好过伪装成一次规则变更。
	if !covRE.MatchString(m.Cov) {
		return fmt.Errorf(
			"idx-state 标记的 cov %q 不是 12 位小写十六进制（覆盖规则指纹）；请运行 idx build 重建索引",
			m.Cov)
	}
	return nil
}

// markerRE 匹配独占一行的机器标记，**不要求中间的 JSON 合法**。
//
// 这一点是承重的：若正则要求 JSON 结构完整（如 `(\{.*\})`），畸形标记会匹配失败，
// 于是被当成"没有标记"——漂移检测静默退化成全量重建，而用户不知道索引被改坏了。
// 先把标记形状的东西取出来，合法性交给 json.Unmarshal 判断。
//
// 允许行首空白：严格匹配会把「被误缩进的标记」当成没有标记，
// 同样静默丢掉漂移依据。宽容匹配最坏只是多认出一个标记，代价小得多。
var markerRE = regexp.MustCompile(`(?m)^[ \t]*<!--\s*idx-state:\s*(.*?)\s*-->\s*$`)

// ParseMarker 从 INDEX.md 的完整文本里提取机器标记。
//
// 三种结果，语义各不相同：
//
//	ok=true,  err=nil  —— 找到并解析成功
//	ok=false, err=nil  —— 没有标记。这是正常状态（从未建立过索引），
//	                      调用方据此走"全量建索引"分支
//	ok=false, err!=nil —— 有标记但不能用（JSON 损坏 / 版本不认识 / backend 不认识 /
//	                      缺必填字段）。**必须上抛**：静默当作"没有标记"会让漂移检测
//	                      退化成全量重建，而用户不知道索引已被改坏
func ParseMarker(doc []byte) (Marker, bool, error) {
	m := markerRE.FindSubmatch(doc)
	if m == nil {
		return Marker{}, false, nil
	}

	var marker Marker
	if err := json.Unmarshal(m[1], &marker); err != nil {
		return Marker{}, false, fmt.Errorf("解析 idx-state 标记失败: %w", err)
	}
	if err := marker.validate(); err != nil {
		return Marker{}, false, err
	}
	return marker, true, nil
}

// FormatMarker 把标记序列化成 INDEX.md 头部独占一行（**不含换行**）的 HTML 注释。
//
// 输出是**源的函数**：同一个 Marker 连算一百次字节相同——不含时间戳、不含随机数。
// 否则每次重跑都产生一个 diff，实测直接导致无限提交循环（docs/research/04 §12）。
//
// 非法标记**拒绝序列化并返回错误**，不"尽力而为"地写出去：写一个读不回来的标记，
// 等于把"索引被改坏"伪装成"一切正常"。
func FormatMarker(m Marker) (string, error) {
	if err := m.validate(); err != nil {
		return "", err
	}
	// json.Marshal 默认转义 `<` `>` `&`（HTML escaping）。这不是可选项：
	// 它保证 SrcID 里即使出现 `-->` 或 `<script>` 也关不掉这段注释、穿不出标记。
	//
	// 这条错误分支在 Marker 只有 string/int 时不可达（覆盖率因此停在 96%），
	// 但保留它：字段类型将来一变，吞掉 error 就会静默写出半截标记。
	body, err := json.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("序列化 idx-state 标记失败: %w", err)
	}
	return "<!-- idx-state: " + string(body) + " -->", nil
}
