# dsh-idx

按**工作区**把 idx 索引接到 DSH 上：启用的工作区拿到三个原生工具与一条提示段，回合结束时按预算把索引追上代码；未启用的工作区什么都不注册。

## 它解决什么

| 现状（本机实测，167 个会话） | 数值 |
|---|---|
| `read` 调用 | 2,226 次 / 12.5M 字符 |
| 同文件重复读 | 24.9%（其中同参数完全重复只有 2.5%） |
| 读了但全程没改过（认知性读取） | 60.6% / 8.72M 字符 |
| `bash` 里 `cat/sed/head` 倒文件 | 26.5M 字符（是 `read` 的 2.1 倍） |
| 索引相关调用 | 13 次（≈0：装了索引但没人用） |

插件对付的是最后一行：让"读之前先查索引"变成宿主行为，而不是模型自觉。

## 三种模式

| mode | 提示段 + 工具 | 回合结束自动同步 |
|---|---|---|
| `off`（默认） | 无 | 无 |
| `manual` | 有 | 无（面板手动触发） |
| `auto` | 有 | 有（受预算与单回合上限约束） |

配置两级，项目层优先：

```jsonc
// $DSH_HOME/settings/idx-index.json（面板唯一写入点）
{
  "version": 1,
  "defaultMode": "off",
  "workspaces": {
    "/Users/you/code/proj": { "mode": "auto", "shared": false, "autoSync": true, "dailyBudgetYuan": 1, "maxFilesPerTurn": 8 }
  }
}
```

```jsonc
// <项目根>/.dsh/idx.json —— 只写要覆盖的字段
{ "mode": "manual" }
```

- `shared:false`（默认）= 索引本机独享；`shared:true` 只适合 git 后端（索引跟提交走），与 `auto` 互斥。
- 家目录与文件系统根**拒绝**自动启用（覆盖集合会大到没有意义，而建索引按文件计费）。

## 为什么是原生工具而不是 MCP

MCP 与原生注册进的是**同一个** `ctx.tools` 注册表；差别在作用域与参数：

| | MCP（`idx-mcp`） | 原生（本插件） |
|---|---|---|
| 可见范围 | 全局，每个工作区都吃 schema | 只在启用工作区，挂 `agent.ctx` |
| `repo` | 模型必须自己传绝对路径（MCP 进程 cwd 是 profile 目录，省略必失败） | 插件隐式传入 |
| 进程 | 多一个 stdio 服务 | 无 |
| 实现成本 | 零 | 三份 CLI 调用归本插件维护 |

## 自动同步的规则

`turn/end` → `idx status --json` → 有漂移且 `drift ≤ maxFilesPerTurn` 且预算够 → `idx sync`。

- **单飞**：同一个项目根同时只允许一次同步；锁在函数入口**同步**获取。
- **追不平就降级**：连续 3 次没追上（漂移超上限或预算不够）→ 标 `degraded`，停止自动花钱，等面板 `catchUp`。
- **没有凭据不花钱**：`DEEPSEEK_API_KEY` 从 DSH 凭据库 `ctx.credentials.resolve()` 取，注入子进程 env，不落盘。
- **成本**：实测每文件约 ¥0.006（2 次计费请求）；`dailyBudgetYuan` 默认 1 元，按上界单价（输入 1 元/M、输出 4 元/M）折算。

## 已验证 / 未验证

已验证（`node --test`，34 条）：

- 两级配置的合并、原子写、坏 JSON 拒绝覆盖、未知键保留；
- 项目根识别（`.git` / `.dsh` / 回退 cwd），家目录与根目录的安全闸；
- `idx` 子进程封装：退出码 0/1/2/3 的语义、`--json` 解析、汇总行解析；
- per-agent 绑定幂等、`off` 时零注册、切模式时回收；
- 新鲜度闭环：无漂移不调、超上限不调、预算不够不调、无凭据不调、失败不记账、单飞、降级与 reset。

**尚未验证**（安装后必须逐条确认，见下节）：

1. `@deepseek-ai/dsh-tools` 的 `defineTool` 能否从 profile bundle 解析；
2. 解析不到时，纯对象定义能否被 `ctx.tools.register` 接受；
3. `agent.ctx.systemPrompt.section({ order: 300 })` 是否被接受；
4. 工具是否真的只出现在启用工作区的模型 schema 里；
5. 真实 `turn/end` → `idx sync` 的端到端（含凭据注入）。

## 安装与验收

```sh
# 1) 装 bundle（设置 → 插件 → 添加本地目录，或 plugin_manager install_bundle）
# 2) 重启 App（host 半边与 MCP 行变更都需要）
pgrep -f idx-mcp          # 期望：无输出（MCP 已被原生取代）
```

然后在启用工作区开新会话，逐条核对：

- 会话里能直接调 `idx_status`（不是 `mcp__idx__*`）；
- 未启用工作区的会话里没有这三个工具；
- 改一个文件、等一个回合，`idx read <文件>` 报 CLEAN；
- 无改动回合 `stat -f %m INDEX.md` 不变。

## 已知限制

- 只支持 `idx` 已有的后端语义；`dir` 后端的反向引用只增不减（idx 的既有约束）。
- 自动同步不处理"索引未建立"（exit 3）——要先在面板建一次。
- 提示段是软约束：模型可能仍然先 `read`。这是设计取舍（硬拦的误伤率见 README 顶部表格）。
- 面板（设置页）尚未实现，目前只能手改配置文件。
