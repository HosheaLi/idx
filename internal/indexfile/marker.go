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

// MarkerVersion 是当前支持的标记版本。
//
// v1 存的是 `src_tree`（工作树的临时树对象）；那个对象不被任何 commit 引用，
// 克隆后消失，会让 `idx status` 直接 `fatal: bad object`。v2 改为只存 `src_commit`。
// **不同版本的语义不同，读不认识的版本必须报错，不能猜着读。**
const MarkerVersion = 2

// Marker 是 INDEX.md 头部的机器标记。
//
// 它是**断言**而不是日志：它断言"这份索引描述的是 SrcCommit 那个提交的代码状态"。
// 只有**一次 sync 整体成功**才允许写入；进程中断、网络失败、认证失败时必须保持旧标记，
// 让 idx status 继续报告陈旧——诚实陈旧好过静默错误。
//
// 注意"闸门丢弃单条 S"**不算**整体失败：那只是少了一条约束，索引本身仍然自洽。
type Marker struct {
	Version int `json:"v"`

	// SrcCommit 是生成本索引时索引的那个提交，漂移检测的唯一依据。
	//
	// 它必须是**可达对象**（commit/tag 的 sha）。绝不存 tree oid 或任何
	// "本机刚好还在"的对象——那些不随克隆传输，gc 之后也会被清掉。
	//
	// 它同时是防线①：任何读取方（人、agent、别的工具）不必依赖 idx 二进制，
	// 拿它跟 git rev-parse HEAD 一比就知道要不要细查。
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
//	ok=false, err!=nil —— 有标记但不能用（JSON 损坏 / 版本不认识 / 缺必填字段）。
//	                      **必须上抛**：静默当作"没有标记"会让漂移检测退化成全量重建，
//	                      而用户不知道索引已被改坏
func ParseMarker(doc []byte) (Marker, bool, error) {
	m := markerRE.FindSubmatch(doc)
	if m == nil {
		return Marker{}, false, nil
	}

	var marker Marker
	if err := json.Unmarshal(m[1], &marker); err != nil {
		return Marker{}, false, fmt.Errorf("解析 idx-state 标记失败: %w", err)
	}

	// 形状合法不等于能用。缺 SrcCommit 的标记会让下游去跑 `git diff "" HEAD`，
	// 那是 `fatal: bad revision ''`——比"没有标记"危险得多，因为调用方以为一切正常。
	if marker.Version != MarkerVersion {
		return Marker{}, false, fmt.Errorf(
			"idx-state 标记版本 %d 无法识别（本版本只支持 %d）；请运行 idx build 重建索引",
			marker.Version, MarkerVersion)
	}
	if marker.SrcCommit == "" {
		return Marker{}, false, fmt.Errorf("idx-state 标记缺少 src_commit，无法据此判断新鲜度")
	}
	return marker, true, nil
}
