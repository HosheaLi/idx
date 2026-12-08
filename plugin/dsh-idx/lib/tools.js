/**
 * 三个原生工具的模型侧契约。
 *
 * 为什么是原生而不是 MCP：MCP 服务器把 schema 注册进**同一个** `ctx.tools` 注册表，
 * 但它是全局的——每个工作区都要吃这份 schema，而且 `repo` 要模型自己传（本机 MCP 进程
 * 的 cwd 是 profile 目录，省略必失败）。原生注册挂在 `agent.ctx` 上，只在启用的
 * 工作区可见，`repo` 由插件隐式传入。
 *
 * 工具**不抛异常表达业务结果**：未建立索引、有漂移都是正常答案，作为文本返回；
 * 只有插件自身故障才抛（那会变成 `Error: …`）。
 *
 * @module dsh-idx/tools
 */

/** 三个工具的固定名字（与技能正文、面板文案共用一处）。 */
export const TOOL_NAMES = Object.freeze({
  status: 'idx_status',
  read: 'idx_read',
  verify: 'idx_verify',
});

/**
 * 把 `idx status --json` 的 data 折成一段给人看的文本。
 *
 * @param data - status JSON 的 `data`。
 * @returns 多行文本。
 */
export function renderStatus(data) {
  const lines = [
    `${data.status}（${data.src_kind} 后端）`,
    `索引建于 ${data.src_id}`,
  ];
  if (data.stale?.length) lines.push(`漂移 ${data.stale.length} 个：${data.stale.slice(0, 20).join(', ')}${data.stale.length > 20 ? ' …' : ''}`);
  if (data.missing?.length) lines.push(`缺条目 ${data.missing.length} 个：${data.missing.slice(0, 20).join(', ')}`);
  if (data.orphan?.length) lines.push(`幽灵条目 ${data.orphan.length} 个：${data.orphan.slice(0, 20).join(', ')}`);
  const gate = data.gate;
  if (gate !== undefined && gate.rejected > 0) {
    lines.push(`闸门历史累计丢弃 ${gate.rejected} 条（G2 ${gate.G2 ?? 0}）——口径，不是当前错误`);
  }
  // 口径：idx 索引的是**已提交状态**（D29），未提交的改动不算漂移。说清楚，
  // 否则模型会把"根级 CLEAN"误读成"我刚改的这几个文件也新鲜"。
  lines.push('口径：只比提交，不含未提交改动（逐文件新鲜度看 idx_read 的第一行）。');
  lines.push('下一步：判断代码职责用 idx_read；提交前用 idx_verify。');
  return lines.join('\n');
}

/**
 * 造三个工具定义。
 *
 * @param params - 依赖。
 * @param params.root - 项目根（绝对路径）。
 * @param params.cli - {@link module:dsh-idx/idxcli} 的调用器。
 * @param params.define - `defineTool`（宿主可解析时）或恒等函数。
 * @returns 工具定义数组。
 */
export function createToolDefinitions({ root, cli, define = (tool) => tool }) {
  const text = (value) => ({ schema: { type: 'string' }, render: (_args, result) => [{ type: 'text', text: result }] });

  const status = define({
    name: TOOL_NAMES.status,
    description: '查看本仓库 idx 索引的新鲜度与漂移明细（约 80ms，零模型调用）。进入仓库、判断代码结构之前先调用一次。',
    parameters: {},
    output: text(),
    isConcurrencySafe: () => true,
    async execute() {
      const res = await cli.status(root);
      if (!res.ok) {
        if (res.code === 3) return `未建立索引（${root}）。先在设置页的「索引」里建一次，或让用户跑 idx init + idx build。`;
        return `idx status 失败（exit ${res.code}）：${res.error ?? '无输出'}`;
      }
      return renderStatus(res.data);
    },
  });

  const read = define({
    name: TOOL_NAMES.read,
    description: '读索引条目：职责 F / 约束 S / 对外契约 A / 关系 R，第一行是新鲜度裁决。用于判断"这个文件干什么、有什么不能弄错的约束"，比通读全文便宜一个数量级。编辑前仍需 read 原文。',
    parameters: {
      paths: { type: 'array', items: { type: 'string' }, required: true, description: '相对项目根的路径列表' },
    },
    output: text(),
    isConcurrencySafe: () => true,
    async execute(args) {
      const paths = Array.isArray(args?.paths) ? args.paths.filter((p) => typeof p === 'string' && p !== '') : [];
      if (paths.length === 0) return '参数 paths 不能为空。';
      const res = await cli.read(root, paths);
      return res.text.trim() === '' ? `idx read 无输出（exit ${res.code}）。` : res.text;
    },
  });

  const verify = define({
    name: TOOL_NAMES.verify,
    description: '跑索引门禁（提交前用，不是日常读取）：exit 0 表示覆盖谓词为真；有漂移时返回明细。',
    parameters: {},
    output: text(),
    isConcurrencySafe: () => true,
    async execute() {
      const res = await cli.verify(root);
      if (res.ok) return 'verify 通过（覆盖谓词为真）。';
      return `verify 未通过（exit ${res.code}）：\n${res.text.trim()}`;
    },
  });

  return [status, read, verify];
}
