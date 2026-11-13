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

## 读代码时的提示（`hint.js`）

实测（2026-11-13，P01）：索引建好后 3 个会话 30 次 `read`、`idx_read` 调用 **0 次**——
模型把 idx 当"进门先看一眼的闸门"，不当读取通道。所以除了系统提示，还在**模型已经决定读原文的那一刻**
补一句：`tools/post-execute` 上监听 `read`，文件若已在 `INDEX.md` 里，就在结果尾部追加一行
`[idx] …`，说明"另有 F/S/A 条目，读条目比通读原文便宜一个数量级"。

四条不变量：

- **只追加、不改语义**：不动 `isError`、不替换 `value`、相邻文本块合并（不新增 framing）；
- **零模型调用**：只读本地 `INDEX.md`（按 mtime 缓存解析）与 `idx status`（60s 缓存，本身不花钱）；
- **不刷屏**：每个 agent 每个文件最多一次，每 agent 上限 12 条；
- **绝不打断读取**：任何异常只记日志、原样返回下游 decision。

## 自动同步的规则

`turn/end` → `idx status --json` → 有漂移且 `drift ≤ maxFilesPerTurn` 且预算够 → `idx sync`。

- **单飞**：同一个项目根同时只允许一次同步；锁在函数入口**同步**获取。
- **追不平就降级**：连续 3 次没追上（漂移超上限或预算不够）→ 标 `degraded`，停止自动花钱，等面板 `catchUp`。
- **没有凭据不花钱**：`DEEPSEEK_API_KEY` 从 DSH 凭据库 `ctx.credentials.resolve()` 取，注入子进程 env，不落盘。
- **成本**：实测每文件约 ¥0.006（2 次计费请求）；`dailyBudgetYuan` 默认 1 元，按上界单价（输入 1 元/M、输出 4 元/M）折算。

## 已验证 / 未验证

已验证（`node --test`，57 条）：

- 两级配置的合并、原子写、坏 JSON 拒绝覆盖、未知键保留；
- 项目根识别（`.git` / `.dsh` / 回退 cwd），家目录与根目录的安全闸；
- `idx` 子进程封装：退出码 0/1/2/3 的语义、`--json` 解析、汇总行解析；
- per-agent 绑定幂等、`off` 时零注册、切模式时回收；
- 新鲜度闭环：无漂移不调、超上限不调、预算不够不调、无凭据不调、失败不记账、单飞、降级与 reset；
- RPC 方法表：字段白名单、路径校验、后台任务单飞；
- 读提示：命中已索引文件才追加、mode=off/失败结果/非 read/value 替换时不追加、同文件只提示一次、
  每 agent 上限、新鲜度 60s 缓存（第二次不再起子进程）、`INDEX.md` 未变时不重解析。

已在真机确认（2026-11-13，装 bundle 后由子会话探测）：

- `idx_status` / `idx_read` / `idx_verify` **以原生工具出现**，不带 `mcp__` 前缀；
- `idx_status` 返回真实索引状态（首行 `STALE（git 后端）`，漂移 `skills/idx/SKILL.md`），
  证明 `repo` 隐式解析与 `--json` 解析都走通了；
- 同会话里 `mcp__idx__idx_status` 仍报「未建立索引」——那正是被取代的那条路。

已在真机确认（2026-11-14，HMR 生效后）：

- `read` 一个已索引文件（`internal/cmd/init.go`）→ 结果尾部出现 `[idx] 该文件已有索引条目…`；
- 再读同一文件 → **不再**提示（每文件一次）；
- `read` 一个不在索引里的文件（`Makefile`）→ 无提示；
- D04 索引此刻 `CLEAN`，提示文案走 CLEAN 分支，与 `idx status` 一致。

已在真机确认（2026-11-13，未重启，靠装配层热更新）：

1. `mcp-idx` 行删掉后 `pgrep -f idx-mcp` 为空、`mcp__idx__*` 从工具表消失；
2. 未启用工作区的会话里没有这三个原生工具；
3. 设置 →「索引」一节可用，能切换模式、看状态与花费。

已在真机端到端确认（2026-11-14 01:2x，用临时探针仓库 `/private/tmp/idx-probe`，
避免污染真实工作区）：

1. 探针仓库 `idx build` 建 3 条条目，提交一个新文件制造漂移（`missing 1`）；
2. 子会话在该目录起一个回合、回合结束 → 插件 `noteTurnEnd` → `idx sync`；
3. 结果：`settings/idx-budget.json` 出现 `2026-11-14: {spendYuan: 0.001118, calls: 2, files: 1}`，
   `~/.cache/idx` 新增 2 个条目，探针 `INDEX.md` 的 `src_id` 前进到新提交、`status` 变为 CLEAN。

也就是说 **凭据 getter 修复后，自动同步真的会花钱并记账**；探针仓库已删除、配置项已摘除。

同一次真机验证里还踩到两个坑（都已修，见提交记录）：

- **`/tmp` 是符号链接**：会话 cwd 报 `/tmp/x`、配置里可能存 `/private/tmp/x`，
  路径不统一就永远匹配不上，表现为"配了 auto 却什么都没注册"。现在 `normalizeRoot`
  解链接，配置仓库按规范化路径复用已有键。
- **git 后端只比提交**：改一个已被索引的文件但不提交，`idx status` 仍报 CLEAN；
  `idx status --worktree` 与 `idx read` 才看得见（idx 的 D29 设计）。
  所以 `idx_status` 的输出里显式写了这条口径。

## 面板

设置 →「索引」：

- 工具栏：`idx` 可执行徽标、二进制路径、今日花费、「＋ 添加工作区」、「刷新」；
- 工作区卡片：名字 + 完整路径 + 状态徽标 + 上次同步时间；一行元信息（模式 / 索引位置 / 预算 / 单回合上限 / 漂移数）；
- 卡片底部：三态分段（关闭 / 仅工具 / 自动）+ 检测 / 建索引 / 同步；同步按钮只在**有漂移**时是主按钮；
- 提示条是**浮层**（`position: fixed` 底部居中，6 秒自动消失、可点 × 关闭），不占流式布局，切换模式时页面不会上下跳；
- 页脚常驻三种模式的解释（关闭 / 仅工具 / 自动），不用点开才知道差别；
- 「建索引」先弹确认条（按文件计费，几百文件要十几分钟），「同步」的 title 里给出本次预估（漂移数 × ¥0.006）；
- 未建立索引的目录会显式提示「先建索引」，而不是只说"未知"。

实现约束（踩过的两个坑）：

1. **卡片内不用固定列宽 grid**：设置弹窗最窄约 600px，四列会把按钮挤出可视区 → 一律可换行 flex。
2. **主按钮必须成对使用** `--dsw-alias-button-primary-fill` + `--dsw-alias-label-primary-foreground`：
   深色主题下 `--dsw-alias-brand-primary` 偏亮，拿它打底配白字会出现"白底白字"的隐形按钮。

## 凭据从哪来

`idx build` / `idx sync` 要调 DeepSeek 模型，需要 `DEEPSEEK_API_KEY`。插件**不把密钥写进任何文件**，而是每次同步时向 DSH 凭据服务现取：

1. `ctx.credentials.resolve('DEEPSEEK_API_KEY')` —— 就是「设置 → 模型」里保存的那个 Key（落在 `~/.dsh/.credentials.yaml` 的 `refs` 段）；
2. 取到的值只作为子进程环境变量传给 `idx`，不进日志、不进配置、不进会话。

看到「自动同步已跳过：未找到 DEEPSEEK_API_KEY」时：

- **它说的事**：凭据服务里没有这个引用（或服务本身不可用），所以插件不敢发起付费调用。
- **怎么配**：设置 → 模型 → 填/重存 DeepSeek API Key；或者在你启动 App 的环境里导出同名变量。
- **改完要不要重启**：不用——凭据是**每次现取**的，重存后点一次「同步」或切一次模式就会重试。

> ⚠️ 0.1.x 的已知坑（已修）：`apply` 时取一次 `ctx.credentials` 存下来，若那时服务还没注册，
> 之后即使存了 Key 也会一直报"未找到"。现在传的是 getter，每次同步现取。

## 安装与验收

```sh
# 1) 装 bundle（设置 → 插件 → 添加本地目录，或 plugin_manager install_bundle）
# 2) 重启 App（host 半边与 MCP 行变更都需要；之后把仓库根加进 profile 的 `hmr.root`，
#    改 lib/*.js 就不再需要重启——见下节）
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
- 提示段与 `[idx]` 提示都是软约束：模型可能仍然先 `read`。这是设计取舍（硬拦的误伤率见 README 顶部表格）。
- `[idx]` 提示只覆盖 `read`，不覆盖 `bash cat/sed`（后者在实测里占大头，但正文里没有可靠的"读了哪个文件"信号，硬猜会误伤）。
- 自动同步不追"索引未建立"（exit 3）与 git 历史改写，只在面板手动建/同步。

## 开发：改代码要重启吗

首装、以及改 `cordis.patch.yml` 那种装配层变更，**必须重启 App**（宿主启动时装配一次）。
日常改 `lib/*.js` 不需要——把仓库根加进 profile 的 `hmr.root` 即可：

```yaml
# ~/.dsh/profiles/desktop/cordis.patch.yml
- id: hmr
  config:
    root:
      - '/Users/lihaoxuan/code/D03_dsh-workspace-scope'
      - '/Users/lihaoxuan/code/D08_dsh-idx'
```

2026-11-14 实测：改完上面这行后 `touch lib/hint.js`，无需重启，下一次 `read` 就带上了 `[idx]` 提示
（说明 `apply` 被重新执行、`tools/post-execute` 监听器已就位，旧实例的注册也被 `ctx.effect` 收干净）。
