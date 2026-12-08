package indexfile

import (
	"fmt"
	"strings"
)

// 本文件是 INDEX.md 的**写出侧**：骨架条目构造（NewEntry）与整份文档组装（FormatDoc）。
// 解析侧在 marker.go（标记）与 entries.go（条目、Doc、ParseDoc），读写两半共用同一套
// 形状判据——entryDigestRE、Marker.validate——所以"写出去的东西自己读得回来"是结构性的，
// 而不是靠两处各自小心。
//
// 格式出处：ARCHITECTURE §4（完整文档形状）、§4.1（标记三条硬规则）、§4.1.1（条目行）、
// §3.3（每条目摘要 12 hex）；签名与往返契约冻结在 docs/plan/archive/M1.5-接口冻结.md §3.2。

// docTitle 是 INDEX.md 的第一行标题（ARCHITECTURE §4 代码块，逐字节）。
const docTitle = "# 代码索引"

// docHint 是标题与标记之后的固定说明引用（ARCHITECTURE §4 代码块，逐字节，两行）。
//
// 它是**常量**而不是模板：这份文档的读者是人也是 agent，说明文字一旦随调用点变化，
// "索引快照不含新鲜度信息、要用 idx read 读"这条唯一提示就会在某些投影里消失。
// 结尾不带换行——换行由 FormatDoc 统一安排，块间恰好一个空行。
const docHint = "> 本文件是索引快照，不包含新鲜度信息。请用 `idx read <path>` 读取（会先报新鲜度），\n" +
	"> 或先跑 `idx status`。"

// NewEntry 造一个骨架条目：只有头行（`## <path> <12hex>`），没有 F/R/A/S。
// M1.5 的 `idx build` 只写骨架，正文由 M2 的 sync 填（决策 D10）。
//
// digest 必须匹配 ^[0-9a-f]{12}$（§3.3：git 用 blob sha1 前 12 位，svn/dir 用内容
// sha256 前 12 位），否则返回 error——写一个读不回来的条目与写一个读不回来的标记是
// 同一类错误：它把"索引被改坏"伪装成"一切正常"。判据直接复用解析侧的 entryDigestRE，
// 两处各写一遍必然漂移，而漂移的表现正是"写出去的条目自己读不回来"。
//
// path 按原样写进头行，不做转义、不做校验：它是枚举层（git ls-tree / 目录遍历）给出的
// 相对路径，保证非空且不含换行。含换行的路径在该格式里无法表示，属调用方责任。
func NewEntry(path, digest string) (Entry, error) {
	if !entryDigestRE.MatchString(digest) {
		return Entry{}, fmt.Errorf(
			"条目摘要 %q 不是 12 位小写十六进制（应该是 git blob sha1 或内容 sha256 的前 12 位）", digest)
	}
	return Entry{
		Path:     path,
		Digest:   digest,
		DigestOK: true,
		// Raw 就是头行本身：read 承诺"读出来的与写进去的逐字节相同"（§1.1），
		// 于是这里给出原样字节，而不是留给 FormatEntries 按字段重建。
		Raw: "## " + path + " " + digest,
	}, nil
}

// FormatDoc 组装整份 INDEX.md：标题 + 标记 + 固定说明 + 条目区。
//
// 标记非法 → error（沿用 FormatMarker 的判据，不写出一个不能断言的标记），
// 且**不返回半份文档**：返回 "" 而不是"拼到一半的文本"——半份文本会被
// 原子替换当成成功写出，把损坏的标记落盘。
//
// 输出是**源的函数**：同一 (m, entries) 连算多次字节相同，不含时间戳
// （ARCHITECTURE §4.1 第 2 条——含时刻会让每次重跑都产生 diff，实测导致无限提交循环）。
//
// 形状（§4，块间恰好一个空行、末尾单个 \n）：
//
//	# 代码索引
//	<空行>
//	<!-- idx-state: {...} -->
//	<空行>
//	> 本文件是索引快照，…（两行说明）
//	<空行>            ← 仅当有条目
//	## <path> <12hex>
//	<空行>
//	## <path> <12hex>
//
// 条目区委托 FormatEntries（块间一个空行、末尾一个换行），零条目时整段不出现，
// 说明引用之后直接收尾——留一个孤立空行会让 read 多输出一行。
func FormatDoc(m Marker, entries []Entry) (string, error) {
	line, err := FormatMarker(m)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString(docTitle)
	b.WriteString("\n\n")
	b.WriteString(line)
	b.WriteString("\n\n")
	b.WriteString(docHint)
	b.WriteString("\n")
	if len(entries) > 0 {
		b.WriteString("\n")
		// FormatEntries 已保证块间恰好一个空行、末尾恰好一个 \n，
		// 这里不再补：补一次就多一个空行，末尾多一个换行。
		b.WriteString(FormatEntries(entries))
	}
	return b.String(), nil
}
