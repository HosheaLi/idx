package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/HosheaLi/idx/internal/cmd"
)

// callParams 是 tools/call 的 params。
type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// toolArgs 是三个只读工具的参数。
//
// repo 省略（""）时**不拼 --repo**：让 CLI 用它自己的工作目录。
// 本层不许自己向上找仓库根（§8「不猜」）——猜出来的根一旦猜错，
// 返回的是另一个仓库的条目，而调用方看不出来。
type toolArgs struct {
	Repo  string   `json:"repo"`
	Paths []string `json:"paths"`
}

// callResult 是 tools/call 的 result。
type callResult struct {
	Content []contentItem `json:"content"`
	IsError bool          `json:"isError"`
}

type contentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// callTool 执行一次工具调用，返回（result, rpcError）。
//
// **这里是本层唯一的逻辑**：校验参数形状、拼命令行、把结果包装成 MCP 的形状。
// 所有语义（新鲜度、六种状态、覆盖谓词）都在 cmd.Main 里，一行都不复制。
func callTool(params json.RawMessage) (callResult, *rpcError) {
	if len(params) == 0 {
		return callResult{}, invalidParams("tools/call 需要 params 对象（含 name 与 arguments）")
	}
	var p callParams
	// params 是数组/字符串/数字时在这里失败；缺失 name 也一样。
	if err := json.Unmarshal(params, &p); err != nil {
		return callResult{}, invalidParams("tools/call 的 params 必须是对象: " + err.Error())
	}
	if p.Name == "" {
		return callResult{}, invalidParams("tools/call 缺少 name")
	}

	switch p.Name {
	case toolRead, toolStatus, toolVerify:
	default:
		return callResult{}, invalidParams(
			"未知工具: " + p.Name + "（只提供 " + toolRead + " / " + toolStatus + " / " + toolVerify +
				"；写命令要花钱，不通过 MCP 暴露）")
	}

	var args toolArgs
	if len(p.Arguments) > 0 {
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return callResult{}, invalidParams("arguments 必须是对象: " + err.Error())
		}
	}
	// 「至少 1 个路径」是 read 的语义要求：不给路径就退化成"读整份"，
	// 与 R2（按需读取、体积受控）相抵触，而且答案会大到没有用。
	if p.Name == toolRead && len(args.Paths) == 0 {
		return callResult{}, invalidParams(toolRead + " 需要 paths（至少 1 个路径）")
	}

	stdout, stderr, code := runCLI(p.Name, args)
	return callResult{
		Content: []contentItem{{Type: "text", Text: toolText(stdout, stderr, code)}},
		// 0 与 1 都是**成功执行**：exit 1 是"有漂移"这个结论——read/status 的
		// 头行里已经写着 STALE，把它报成工具错误会让 agent 以为工具坏了，
		// 而它该做的是"索引旧了/文件变了"。只有 2（无法判定）与 3（未建立索引 /
		// 生成失败）才是"这次没有可信结论"。
		IsError: code >= 2,
	}, nil
}

// runCLI 跑一次真正的 CLI。**本层对 cmd 的全部依赖就是这一行。**
func runCLI(tool string, args toolArgs) (stdout, stderr string, code int) {
	var out, errb bytes.Buffer
	code = cmd.Main(cliArgs(tool, args), &out, &errb)
	return out.String(), errb.String(), code
}

// cliArgs 把一次工具调用翻译成 CLI 参数。
func cliArgs(tool string, args toolArgs) []string {
	argv := []string{toolCommand(tool)}
	if args.Repo != "" {
		argv = append(argv, "--repo", args.Repo)
	}
	if tool == toolRead {
		// `--` 之后一律是位置参数：路径若以 `-` 开头（合法文件名），
		// 不加它就会被 flag 当成未知选项，命令还没跑就 exit 2。
		argv = append(argv, "--")
		argv = append(argv, args.Paths...)
	}
	return argv
}

// toolCommand 把工具名映射成子命令名。
func toolCommand(tool string) string {
	switch tool {
	case toolRead:
		return "read"
	case toolStatus:
		return "status"
	case toolVerify:
		return "verify"
	}
	// 不可达：callTool 已经筛过工具名。返回空串会让 cmd.Main 打用法并 exit 2，
	// 比 panic 好——服务端不该因为一次调用死掉。
	return ""
}

// toolText 把 CLI 的 stdout/stderr 与 exit code 拼成工具结果的文本。
//
// 形状（顺序是承重的）：
//
//	<CLI 的 stdout 原文>
//	stderr:
//	<CLI 的 stderr 原文>
//	exit code: N
//
// **stdout 原文必须在最前面**：read 的第一行是新鲜度头，任何前缀都会把它
// 挤到第二行去——那正好是本层存在的意义被抹掉。stderr 段前面那行 `stderr:`
// 是给读者（与模型）的分隔标记；exit code 放最后，因为它是确定性层唯一
// 机器可读的结论，其余都是给人看的。
func toolText(stdout, stderr string, code int) string {
	parts := make([]string, 0, 3)
	if s := strings.TrimRight(stdout, "\n"); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimRight(stderr, "\n"); s != "" {
		parts = append(parts, "stderr:", s)
	}
	parts = append(parts, fmt.Sprintf("exit code: %d", code))
	return strings.Join(parts, "\n")
}

func invalidParams(message string) *rpcError {
	return &rpcError{Code: codeInvalidParams, Message: message}
}
