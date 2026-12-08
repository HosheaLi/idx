/**
 * dsh-idx —— host 半边。
 *
 * 三件事：
 *  1. **按工作区开关**：配置里 `mode` 为 `manual`/`auto` 的工作区，给该工作区的
 *     agent 注册提示段与三个原生 idx 工具（`off` 什么都不注册）。
 *  2. **原生取代 MCP**：工具挂在 `agent.ctx` 上，`repo` 隐式传入，不再需要
 *     `idx-mcp` 进程与全局 schema。
 *  3. **回合结束的自动同步**在 `freshness.js`（P2），面板在 `rpc.js`/`client.js`（P3）。
 *  4. **读取时的索引提示**在 `hint.js`：`read` 命中已索引文件时在结果尾追加一行，
 *     因为实测"索引干净时模型也不主动用 idx_read"。
 *
 * `apply` **必须同步**：Cordis 不把 `async apply` 的 Promise 当启动工作，其中抛错
 * 不会让插件激活失败，而会成为 unhandled rejection。所以这里同步装配，异步收尾
 * 全部 `.catch()`。
 *
 * @module dsh-idx
 */

import { createAgentBinder } from './agentbind.js';
import { createBudget } from './budget.js';
import { createConfigStore } from './config.js';
import { createFreshness } from './freshness.js';
import { createReadHint } from './hint.js';
import { createIdxCli } from './idxcli.js';
import { createRpcMethods, registerRpcSurface } from './rpc.js';
import { createIndexLog } from './log.js';
import { createRootLock } from './rootlock.js';

export const name = 'idx';

/** 需要的服务：工具注册表与 agent 花名册。`credentials` 走可选解析（见 freshness）。 */
export const inject = ['tools', 'agents'];

/**
 * 取 `defineTool`。
 *
 * 宿主文档里工具定义的标准来源是 `@deepseek-ai/dsh-tools` 的 `defineTool`；bundled
 * 包从 dsh 安装解析。解析不到时退化成恒等函数——注册表只读 `name/description/
 * parameters/output/execute` 这些字段，纯对象同样成立（这是本次实现要验证的假设，
 * 见 README 的「已验证 / 待验证」）。
 *
 * @param logger - 日志器。
 * @returns `defineTool` 或恒等函数。
 */
async function loadDefineTool(logger) {
  try {
    const mod = await import('@deepseek-ai/dsh-tools');
    if (typeof mod?.defineTool === 'function') return mod.defineTool;
    logger?.warn?.('idx: @deepseek-ai/dsh-tools 没有 defineTool，退化为纯对象注册');
  } catch (error) {
    logger?.warn?.(`idx: 解析不到 defineTool，退化为纯对象注册（${String(error?.message ?? error)}）`);
  }
  return (tool) => tool;
}

/**
 * 插件入口（同步，见模块头注释）。
 *
 * @param ctx - 插件上下文。
 */
export function apply(ctx) {
  const logger = ctx.logger;
  const store = createConfigStore({ logger });
  const cli = createIdxCli({ logger });
  const definePromise = loadDefineTool(logger);

  const binder = createAgentBinder({ ctx, store, cli, definePromise, logger });

  // 读工具结果的索引提示：不改语义、不花钱、不刷屏（见 hint.js 的四条不变量）。
  const hint = createReadHint({ binder, store, cli, logger });
  ctx.on('tools/post-execute', (exec, result, next) => hint.postExecute(exec, result, next), { prepend: true });

  /**
   * 凭据服务**每次现取**。
   *
   * 不能在这里取一次存下来：`apply` 早于 `dsh-credentials-local` 注册时拿到 undefined，
   * 之后即使用户在「设置 → 模型」里存了 key，插件也永远看不到（本轮真机踩到过：
   * 卡片报「未找到 DEEPSEEK_API_KEY」，而凭据库里其实有）。
   */
  const credentialsOf = () => {
    try {
      return ctx.get?.('credentials');
    } catch {
      return undefined;
    }
  };

  const budget = createBudget({ logger });
  // 今日动态：所有工作区共用一份，只留当天（见 log.js）。
  const indexLog = createIndexLog({ logger });
  // 一把锁管两条花钱路径（回合末自动同步 / 面板按钮），见 rootlock.js。
  const lock = createRootLock();
  const freshness = createFreshness({ store, cli, credentials: credentialsOf, budget, logger, lock, log: indexLog });

  /** 按 agent 重新绑定；失败只记日志，不让事件回调炸掉宿主。 */
  function rebind(agent) {
    void binder.bind(agent).catch((error) => {
      logger?.warn?.(`idx: 绑定失败（agent ${String(agent?.id)}）：${String(error?.message ?? error)}`);
    });
  }

  /** 面板改了某个工作区的配置：把在场的 agent 全部重绑（成本低，且不会漏掉 `cd` 过的会话）。 */
  function rebindAll() {
    for (const agent of ctx.agents.list()) rebind(agent);
  }

  // 面板 RPC：早注册、逐请求鉴权（见 rpc.js 的模块头注释）。
  const methods = createRpcMethods({ ctx, store, cli, budget, freshness, credentials: credentialsOf, onConfigChanged: rebindAll, logger, lock, log: indexLog });
  const disposeRoute = registerRpcSurface({ ctx, methods, logger });
  ctx.effect(() => disposeRoute, 'idx: panel route');

  // 插件热加载时已经存在的 agent，以及此后创建的 agent（create 与 resume 都走 agent/created）。
  for (const agent of ctx.agents.list()) rebind(agent);

  ctx.on('agent/created', async ({ agent }) => {
    rebind(agent);
  });

  ctx.on('agent/disposed', ({ agent }) => {
    binder.unbind(agent);
  });

  // 会话事件：`cd` 要重绑（项目根可能变了）；`turn/end` 触发一次自动同步。
  ctx.on('session/event', (session, event) => {
    const type = event?.type;
    if (type !== 'working-directory/change' && type !== 'turn/end') return;
    const agent = ctx.agents.list().find((candidate) => candidate?.session === session);
    if (agent === undefined) return;

    if (type === 'working-directory/change') {
      rebind(agent);
      return;
    }

    const root = binder.rootOfAgent(agent);
    if (root === undefined) return;
    void freshness.noteTurnEnd(root).catch((error) => {
      logger?.warn?.(`idx: 回合结束同步失败（${root}）：${String(error?.message ?? error)}`);
    });
  });

  // 插件卸载 / HMR：agent 层注册不随插件 fiber 自动消失，必须显式收尾。
  ctx.effect(() => () => binder.disposeAll(), 'idx: agent-layer cleanup');
}
