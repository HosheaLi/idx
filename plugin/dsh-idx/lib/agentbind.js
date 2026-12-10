/**
 * 把配置落到具体的 agent 上：注册提示段 + 三个原生工具。
 *
 * 三条机制约束（都来自宿主文档与现有插件的实测）：
 * 1. **注册归属调用方作用域**：在 `agent.ctx` 上注册 = 只对该 agent 生效，agent 销毁
 *    时随之消失；但**插件卸载不会替你销毁**，所以这里同时留一份 disposer 清账。
 * 2. **`agent/created` 会被 await**：宿主等监听器返回的 Promise，所以子 agent 起跑前
 *    工具已经就位。
 * 3. **重绑必须幂等**：会话内 `cd`、面板改配置都会再调一次 `bind`，重复注册同名工具
 *    会抛"already registered"。
 *
 * @module dsh-idx/agentbind
 */

import { projectRootOf, assertSafeRoot } from './scope.js';
import { buildSectionText, SECTION_NAME, SECTION_ORDER } from './prompt.js';
import { createToolDefinitions } from './tools.js';

/**
 * 取 agent 会话的当前工作目录。
 *
 * 与宿主 `workingDirectory.ensure` 同源：会话内 `cd` 后取新值；服务不可用时回落
 * `session.header.cwd`（旧宿主行为）。
 *
 * @param ctx - 插件上下文。
 * @param agent - agent 对象。
 * @returns 绝对路径或 `undefined`。
 */
export function effectiveCwdOf(ctx, agent) {
  const session = agent?.session;
  if (session === undefined || session === null) return undefined;
  let current;
  try {
    current = ctx?.get?.('workingDirectory')?.get?.(session);
  } catch {
    current = undefined;
  }
  if (typeof current === 'string' && current !== '') return current;
  const header = session.header?.cwd;
  return typeof header === 'string' && header !== '' ? header : undefined;
}

/**
 * 创建绑定器。
 *
 * @param options - 依赖。
 * @param options.ctx - 插件上下文。
 * @param options.store - 配置仓库。
 * @param options.cli - idx 调用器。
 * @param options.define - `defineTool` 或恒等函数。
 * @param options.logger - 日志器。
 * @returns `{ bind, unbind, disposeAll, rootOfAgent }`。
 */
export function createAgentBinder({ ctx, store, cli, definePromise = Promise.resolve((tool) => tool), logger }) {
  /** agent.id → { root, dispose }。`dispose` 一次性回收工具与提示段。 */
  const bound = new Map();
  /**
   * agent.id → 该 agent 上一条 bind 的收尾 Promise。
   *
   * `bind` 中间有 await（读配置、等 definePromise），两次重绑（`cd` 与面板改配置
   * 同时发生）会交错：两边都看到"还没绑"，于是各自注册一遍同名工具——后一个
   * 必然抛 already registered，前一次注册则留在半成品状态。按 agent 串行即可。
   */
  const pending = new Map();

  /**
   * 求某个 agent 的项目根。
   * @param agent - agent 对象。
   * @returns 规范化后的项目根或 `undefined`。
   */
  function rootOfAgent(agent) {
    const cwd = effectiveCwdOf(ctx, agent);
    return cwd === undefined ? undefined : projectRootOf(cwd);
  }

  /**
   * 绑定一个 agent（幂等）。同一个 agent 的多次调用按到达顺序串行执行。
   *
   * @param agent - agent 对象。
   * @returns 生效的模式；`off` 表示什么都没注册。
   */
  function bind(agent) {
    const id = agent?.id;
    const previous = pending.get(id) ?? Promise.resolve();
    const run = () => bindOnce(agent);
    const next = previous.then(run, run);
    // 队列只需要"上一笔结束"这个信号，不需要把失败继续传给下一笔；
    // 调用方拿到的仍是 next（失败会照常上报，由 rebind 记日志）。
    pending.set(id, next.catch(() => {}));
    return next;
  }

  /** bind 的实际实现（串行化见 {@link bind}）。 */
  async function bindOnce(agent) {
    const root = rootOfAgent(agent);
    if (root === undefined) return 'off';

    const { entry } = await store.read(root);
    const existing = bound.get(agent.id);

    if (entry.mode === 'off') {
      if (existing !== undefined) {
        existing.dispose();
        bound.delete(agent.id);
      }
      return 'off';
    }

    const safe = assertSafeRoot(root);
    if (!safe.ok) {
      // 根从"安全"变成"过宽"（会话 cd 到 ~ 或 /）时，旧注册必须回收：
      // 否则 agent 仍然拿着上一个项目的工具根，读的是另一个仓库的条目。
      if (existing !== undefined) {
        existing.dispose();
        bound.delete(agent.id);
      }
      logger?.warn?.(`idx: 跳过 ${root}：${safe.reason}`);
      return 'off';
    }

    // 已经绑过同一个根：只做 no-op（避免同名重复注册）。
    if (existing !== undefined && existing.root === root) return entry.mode;
    if (existing !== undefined) {
      existing.dispose();
      bound.delete(agent.id);
    }

    const disposers = [];
    const define = await definePromise;
    try {
      const systemPrompt = agent.ctx?.get?.('systemPrompt');
      if (systemPrompt !== undefined && systemPrompt !== null) {
        disposers.push(systemPrompt.section({
          name: SECTION_NAME,
          order: SECTION_ORDER,
          text: buildSectionText({ root }),
          interpolate: false,
        }));
      }
      for (const definition of createToolDefinitions({ root, cli, define })) {
        disposers.push(agent.ctx.tools.register(definition));
      }
      bound.set(agent.id, {
        root,
        dispose: () => {
          for (const dispose of disposers) {
            try {
              dispose?.();
            } catch (error) {
              logger?.warn?.(`idx: 回收注册失败：${String(error?.message ?? error)}`);
            }
          }
        },
      });
      return entry.mode;
    } catch (error) {
      for (const dispose of disposers) {
        try {
          dispose?.();
        } catch {
          /* 清账阶段的失败不再递归 */
        }
      }
      throw error;
    }
  }

  /**
   * 解绑一个 agent。
   * @param agent - agent 对象。
   */
  function unbind(agent) {
    const existing = bound.get(agent?.id);
    if (existing === undefined) return;
    existing.dispose();
    bound.delete(agent.id);
    pending.delete(agent.id);
  }

  /** 插件卸载时回收全部注册（agent.ctx 的注册不随插件 fiber 消失）。 */
  function disposeAll() {
    for (const existing of bound.values()) existing.dispose();
    bound.clear();
    pending.clear();
  }

  return { bind, unbind, disposeAll, rootOfAgent, boundCount: () => bound.size };
}
