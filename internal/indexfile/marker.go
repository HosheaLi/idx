// Package indexfile 负责 INDEX.md 的解析与序列化。
//
// 它只做纯文本变换，不碰 git、不碰模型、不碰文件系统——所有 IO 由调用方负责。
// 这样漂移检测与闸门都能在测试里用字符串直接驱动。
package indexfile

import (
	"encoding/json"
	"fmt"
	"regexp"
)

// Marker 是 INDEX.md 头部的机器标记。
//
// 它是**断言**而不是日志：只有全部条目都成功生成并通过闸门，才允许写入标记。
// 任一条目失败时必须保持旧标记不变，让 idx status 继续报告陈旧——
// 诚实陈旧好过静默错误。
type Marker struct {
	Version int `json:"v"`

	// SrcTree 是生成本索引时工作树的 git tree 指纹，漂移检测的唯一依据。
	SrcTree string `json:"src_tree"`

	// SrcCommit 是该 tree 对应的提交；从脏工作树同步时为 null（解析为空串）。
	// 它让任何读取方（人、agent、别的工具）不必依赖 idx 二进制就能核对新鲜度：
	// 拿它跟 git rev-parse HEAD 一比即可。
	SrcCommit string `json:"src_commit"`

	// Model 与 Prompt 用于在换模型或改提示词后把整份索引判为过期。
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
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
//	ok=false, err!=nil —— 有标记但解析失败。**必须上抛**：静默当作"没有标记"
//	                      会让漂移检测退化成全量重建，而用户不知道索引已被改坏
func ParseMarker(doc []byte) (Marker, bool, error) {
	m := markerRE.FindSubmatch(doc)
	if m == nil {
		return Marker{}, false, nil
	}

	var marker Marker
	if err := json.Unmarshal(m[1], &marker); err != nil {
		return Marker{}, false, fmt.Errorf("解析 idx-state 标记失败: %w", err)
	}
	return marker, true, nil
}
