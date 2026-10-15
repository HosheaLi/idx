package mcpserver

import "encoding/json"

// 三个**只读**工具的名字。它们是 M4 对外暴露的全部接口面。
//
// 刻意没有 idx_sync / idx_build：那两个要调用模型（花钱），而 MCP 客户端
// 不该在用户不知情时花钱；"生成层只由显式命令触发"也是 R5。
const (
	toolRead   = "idx_read"
	toolStatus = "idx_status"
	toolVerify = "idx_verify"
)

// repoArgDescription 是 repo 参数的说明（三个工具共用）。
const repoArgDescription = "项目路径；省略时用服务进程的工作目录"

// 三个工具的描述文本。客户端靠它决定什么时候调用，所以写清"等价于哪条命令行"
// 以及"结果里有什么"（尤其 read 的**新鲜度先于内容**）。
//
// read/status 两条另带**图例与边界口径**（2026-10-15 补，走 M4 冻结 §3 的修订）：
// 一次真实审查里，agent 拿到 `F!` 不知道这个词的含义、拿到状态头哈希与
// `git rev-parse HEAD` 不符时要自己写一段解释——**这两笔成本都该由描述吸收**，
// 它们是"读法"，不是"内容"。同一原因：MCP 面拿不到 `--why`/`--excluded`，
// 描述里直接给出下钻命令，免得 agent 以为边界不存在。
const (
	readToolDescription   = "读取索引条目：新鲜度先于内容（第一行恒为 CLEAN/STALE 等新鲜度头，其后是分隔线与条目正文）。字段：F 职责、S 约束、A 对外契约、R 关系；F! 表示职责超长被截断（尾部已丢，别当完整），S? 表示模型推断（须自己核实）。等价于 idx read --repo REPO PATH…。"
	statusToolDescription = "漂移报告（零模型、零网络）：第 1 行是裁决（CLEAN/STALE），其后固定七行 STALE/MISSING/ORPHAN/UNVERIFIABLE/GATE/FAILED/EXCLUDED。注意第 1 行括号里的哈希是「索引覆盖点」，不是当前 HEAD（索引自身的提交会让 HEAD 前进一格，与 git rev-parse HEAD 不符属正常）。F! 截断与 S? 推断的计数只在 CLI 的 idx status --why 里，后缀非白名单等排除明细在 idx status --excluded。等价于 idx status --repo REPO。"
	verifyToolDescription = "门禁语义的只读校验：只用「提交↔提交」覆盖谓词，不碰工作区；覆盖到 HEAD 时 exit 0 且无输出，落后提交时 exit 1 并给出结论行。等价于 idx verify --repo REPO。"
)

// inputSchema 是**逐字节冻结**的 schema 文本。
//
// 用 json.RawMessage 常量而不是结构体：schema 会被原样放进 tools/list 的响应，
// 顺序与空格都由这里说了算，测试也就能逐字节断言（结构体方案下任何一次
// 字段重排都会静默改变对外契约）。
var (
	repoOnlySchema = json.RawMessage(`{"type":"object","properties":{` +
		`"repo":{"type":"string","description":"` + repoArgDescription + `"}}}`)

	readToolSchema = json.RawMessage(`{"type":"object","properties":{` +
		`"repo":{"type":"string","description":"` + repoArgDescription + `"},` +
		`"paths":{"type":"array","items":{"type":"string"},"minItems":1,` +
		`"description":"相对项目根的路径，至少 1 个"}` +
		`},"required":["paths"]}`)
)

// tools 返回三个只读工具的对外描述，顺序固定（read → status → verify）。
func tools() []toolDescriptor {
	return []toolDescriptor{
		{Name: toolRead, Description: readToolDescription, InputSchema: readToolSchema},
		{Name: toolStatus, Description: statusToolDescription, InputSchema: repoOnlySchema},
		{Name: toolVerify, Description: verifyToolDescription, InputSchema: repoOnlySchema},
	}
}
