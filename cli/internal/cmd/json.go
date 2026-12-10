package cmd

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/HosheaLi/idx/internal/coverage"
	"github.com/HosheaLi/idx/internal/drift"
	"github.com/HosheaLi/idx/internal/entry"
	"github.com/HosheaLi/idx/internal/indexfile"
)

// 本文件是 `idx status --json`（G1）的信封与字段组装。
//
// schema 冻结在 docs/plan/M2-接口冻结.md §8.1（信封）/ §8.2（data 字段），
// 七条硬要求 J1–J7。三条承重的实现约束：
//
//   - **J1**：空集合写 `[]` 不写 `null`（Go 的 nil slice 默认是 null）→ nonNil；
//   - **J2**：数字与文本模式**同源**——一律复用 classifyGates / countFileFailures /
//     retiredPaths / bodyCounts / excludedTotal，不另算一遍（两处各算必然漂移）；
//   - **J5**：无法判定的状态（OVERDUE / UNVERIFIABLE / 未建立索引 / 标记损坏 /
//     backend 不符）也必须产出 JSON，exit code 与文本模式逐条一致。
//
// 一处规格内部冲突及其取定（已报 Lead）：§8.1 说"失败时 data 为 null"，
// 而 §8.2 的 `status` 枚举里明确列了 `OVERDUE`/`UNVERIFIABLE`/`未建立索引`/`标记损坏`
// ——后者的前提是那些状态下 **data 存在**。取定：**前置门不过的五种状态给 data**
// （status + 标记原值 + 空集合），**命令级失败给 data:null**（读不出状态文件、
// 装配失败——那几种情形连 status 都定不出来）。

// statusJSONVersion 是信封里 meta.version 的值（§8.1）。
const statusJSONVersion = 1

// statusEnvelope 是 §8.1 的四段信封。字段顺序即输出顺序（J7）。
//
// Data/Error 用指针：§8.1 要求成功时 `"error": null`、**命令级**失败时 `"data": null`，
// 只有指针能区分"没有"与"零值"。
type statusEnvelope struct {
	Success bool        `json:"success"`
	Data    *statusData `json:"data"`
	Error   *string     `json:"error"`
	Meta    statusMeta  `json:"meta"`
}

// statusMeta 目前只有版本号与能力声明：schema 一改就加一，消费者据此拒绝不认识的形状。
//
// Capabilities 是**追加字段**（2026-12-10）：消费者必须容忍它缺失（那正说明
// 调用的是旧二进制），不能把它当成必填。
type statusMeta struct {
	Version      int              `json:"version"`
	Capabilities capabilitiesJSON `json:"capabilities"`
}

// capabilitiesJSON 是当前二进制在"索引产物语义"上的能力声明。
//
// FTruncateLimit 对应 entry.MaxFWidth：插件在自动/手动同步前断言它 ≥100，
// 否则拒绝写 INDEX.md——旧口径（D22 的 40/55）会把 F 截成残句，而这种数据
// 一旦写进标记就会跨提交保留下来（C0 路径原样复用旧正文）。
type capabilitiesJSON struct {
	FTruncateLimit int `json:"f_truncate_limit"`
}

// statusData 是 §8.2 的 data，字段顺序即输出顺序（J7）。
type statusData struct {
	Status        string        `json:"status"`
	SrcKind       string        `json:"src_kind"`
	SrcID         string        `json:"src_id"`
	Cov           string        `json:"cov"`
	Model         string        `json:"model"`
	Prompt        string        `json:"prompt"`
	Stale         []string      `json:"stale"`
	Missing       []string      `json:"missing"`
	Orphan        []string      `json:"orphan"`
	DigestMissing []string      `json:"digest_missing"`
	Gate          gateJSON      `json:"gate"`
	Retired       retiredJSON   `json:"retired"`
	TruncatedF    []string      `json:"truncated_f"`
	UncertainS    uncertainJSON `json:"uncertain_s"`
	Excluded      excludedJSON  `json:"excluded"`
}

// gateJSON 是 rejected.tsv 的分类计数（§8.2 的 gate）。
// 各桶口径与 `--why` 的 GATE 行完全同源：G1/G2/G3 按闸门列前缀分桶，
// 其余落 other，file_failures = F 类（整文件失败，D28）。
type gateJSON struct {
	Rejected     int `json:"rejected"`
	G1           int `json:"G1"`
	G2           int `json:"G2"`
	G3           int `json:"G3"`
	Other        int `json:"other"`
	FileFailures int `json:"file_failures"`
}

// retiredJSON 是 §7.3 的待裁决队列（retired.tsv）：count 是记录数，
// paths 是按文件顺序**去重**后的路径（与 `--why` 的 RETIRED 行同一个 helper）。
type retiredJSON struct {
	Count int      `json:"count"`
	Paths []string `json:"paths"`
}

// uncertainJSON 是 §4.2 的 `S?` 推断约束：count 按**条**计（与文本模式一致），
// paths 是按条目去重后的路径（N 与路径数可以不等）。
type uncertainJSON struct {
	Count int      `json:"count"`
	Paths []string `json:"paths"`
}

// excludedJSON 是 §9.1.2 的排除桶计数（§8.2 的 excluded）。
// total 与文本模式的 EXCLUDED 行同源（excludedTotal：体积 + 压缩产物 + 路径排除，
// 不含后缀非白名单；后者单列 wrong_ext）。
type excludedJSON struct {
	Total        int `json:"total"`
	OverSize     int `json:"over_size"`
	Minified     int `json:"minified"`
	PathExcluded int `json:"path_excluded"`
	WrongExt     int `json:"wrong_ext"`
	// WrongExtTop / WrongExtKinds 是"后缀非白名单"的**分布**（2026-10-15 追加，
	// J2 的"与文本同源"照旧：两者都来自 coverage.Evaluate 的那一次求值）。
	// 追加字段不改既有消费者——J1–J7 的语义一个都没动。
	WrongExtTop   []extCountJSON `json:"wrong_ext_top"`
	WrongExtKinds int            `json:"wrong_ext_kinds"`
}

// extCountJSON 是分布里的一项：后缀标签（小写、不含点；无后缀是空串）与条数。
type extCountJSON struct {
	Ext string `json:"ext"`
	N   int    `json:"n"`
}

// writeStatusJSON 输出信封（J6：stdout 只有 JSON；J7：MarshalIndent + 缩进 2 空格）。
//
// data 为 nil → `"data": null`；errText 为 nil → `"error": null` 且 success:true。
func writeStatusJSON(w io.Writer, data *statusData, errText *string) error {
	env := statusEnvelope{
		Success: errText == nil,
		Data:    data,
		Error:   errText,
		Meta: statusMeta{
			Version: statusJSONVersion,
			// 能力声明与生成侧共用同一个常量：插件断言"≥100"就是在断言
			// 这套二进制不会再把 F 截成 D22 的 40 宽残句。
			Capabilities: capabilitiesJSON{FTruncateLimit: entry.MaxFWidth},
		},
	}
	// MarshalIndent 的错误分支在字段只有 string/int/切片时不可达（与 FormatMarker 同一条
	// 理由保留它）：字段类型将来一变，吞掉 error 就会静默输出半份 JSON。
	body, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 status JSON 失败: %w", err)
	}
	// 末尾补一个换行：它属于空白，`| jq` 与逐行 diff 都需要一个行尾。
	if _, err := w.Write(append(body, '\n')); err != nil {
		return fmt.Errorf("写出 status JSON 失败: %w", err)
	}
	return nil
}

// statusDataFor 组装 data（§8.2）。所有数字都来自文本模式用过的同一批函数（J2）。
//
// 传零值 rep / ex / st 就是"没有集合结论"的形态（前置门不过时）：集合类字段全空，
// 只有 status 与标记原值有意义。
func statusDataFor(status string, m indexfile.Marker, detected indexfile.Kind, rep drift.Report, ex coverage.Excluded, st indexState) statusData {
	g1, g2, g3, other := classifyGates(st.rejected)
	truncated, uncertain, uncertainPaths := bodyCounts(st.entries)

	return statusData{
		Status:  status,
		SrcKind: srcKindOf(m, detected),
		// SrcID/Cov/Model/Prompt 取**标记里的原值**：机器据此定位"哪份索引过期了"。
		SrcID:         m.SrcID,
		Cov:           m.Cov,
		Model:         m.Model,
		Prompt:        m.Prompt,
		Stale:         nonNil(rep.Stale),
		Missing:       nonNil(rep.Missing),
		Orphan:        nonNil(rep.Orphan),
		DigestMissing: nonNil(rep.DigestMissing),
		Gate: gateJSON{
			Rejected:     len(st.rejected),
			G1:           g1,
			G2:           g2,
			G3:           g3,
			Other:        other,
			FileFailures: countFileFailures(st.rejected),
		},
		Retired:    retiredJSON{Count: len(st.retired), Paths: nonNil(retiredPaths(st.retired))},
		TruncatedF: nonNil(truncated),
		UncertainS: uncertainJSON{Count: uncertain, Paths: nonNil(uncertainPaths)},
		Excluded: excludedJSON{
			Total:         excludedTotal(ex),
			OverSize:      len(ex.OverSize),
			Minified:      len(ex.Minified),
			PathExcluded:  len(ex.PathExcluded),
			WrongExt:      ex.WrongExt,
			WrongExtTop:   wrongExtTopJSON(ex.WrongExtTop),
			WrongExtKinds: ex.WrongExtKinds,
		},
	}
}

// srcKindOf 取 src_kind：**有标记时用标记里的原值**；没有标记（未建立索引 / 标记损坏）
// 时用现场探测值——§8.2 只对 src_id 注明"未建立索引时为空串"，src_kind 是可判定的。
func srcKindOf(m indexfile.Marker, detected indexfile.Kind) string {
	if m.SrcKind != "" {
		return string(m.SrcKind)
	}
	return string(detected)
}

// nonNil 把 nil 切片换成空切片：J1——`null` 与"这一项不适用"在消费者那里是两件事，
// 而 Go 的 nil slice 默认 marshal 成 null。
func nonNil(paths []string) []string {
	if paths == nil {
		return []string{}
	}
	return paths
}

// wrongExtTopJSON 把"后缀非白名单"的分布转成 JSON 数组，空分布给 `[]` 而不是 null
// （与非 nil 同一条理由，见上）。元素顺序 = 文本模式的顺序：条数降序、同数按后缀升序。
func wrongExtTopJSON(top []coverage.ExtCount) []extCountJSON {
	out := make([]extCountJSON, 0, len(top))
	for _, x := range top {
		out = append(out, extCountJSON{Ext: x.Ext, N: x.N})
	}
	return out
}
