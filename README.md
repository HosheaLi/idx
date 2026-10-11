# idx

> 在项目根维护一份**能自我证明新鲜度**的代码索引，让 AI coding agent 用几十毫秒（2000 文件量级）确认它可信，
> 再用最少的 token 拿到项目全局认知。

**状态：M1 实现中。** 目前只有 `internal/indexfile` 的标记解析（含测试）。
设计已定稿，可执行规格见下方文档。

---

## 它解决什么

AI agent 每进一个项目都要靠搜索和重读代码建立全局认知——贵、重复，而且跨模块的隐含耦合
往往在改坏了之后才被发现。`idx` 在仓库根放一份 `INDEX.md`：

- **住在项目里**：纯文本、进 Git、跟代码一起版本化
- **读得起**：500 个文件约 28K token（**推估**，只含 `F`+`S`，未计 `R`/`A`——见 [PRD R2](PRD.md)），
  且 `idx read` 把新鲜度放在内容之前输出
- **一个工具管所有仓库**：没有每仓库一个进程、一份配置
- **不会悄悄腐烂**：陈旧要么在读取时看到，要么在提交时被拦住

## 三条设计主张

| 主张 | 一句话理由 |
|---|---|
| **不做守护进程** | 它只在 commit 后更新，agent 干活期间索引照样是旧的——把"陈旧"从可见变成不可见 |
| **按需调用，不做事件触发** | 事件驱动天生自我激励；内容驱动天生幂等（实测：判定式让 `F` 6 次提交膨胀 4.38×） |
| **机械闸门先于模型判断** | 锚点存在性/特异性、禁枚举全部可确定性检查，且**比模型自觉可靠**（两家模型都不肯说 `S: NONE`） |

## 文档

| 读什么 | 何时读 |
|---|---|
| [PRD.md](PRD.md) | 要什么、为什么、验收标准 |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 怎么做：命令面、格式、模型层、闸门、更新策略 |
| [TESTING.md](TESTING.md) | 怎么测：TDD 循环、seam 定义、切片计划 |
| [CONTEXT.md](CONTEXT.md) | 术语表——**含已废弃的说法，看到就改** |
| [docs/research/](docs/research/) | 调研档案（冻结）。想知道"某个数字怎么测出来的"读它 |

## 仓库结构

```
cmd/idx/                  CLI 入口（只做参数解析与装配）        ← 计划
internal/
  indexfile/              INDEX.md 的解析与序列化（纯函数）      ← 实现中
  drift/                  漂移分类（纯函数）                     ← 计划
  entry/                  条目模型 + 三条机械闸门（纯函数）      ← 计划
  gitrepo/                唯一调用 git 的地方（接口）            ← 计划
  modelfile/              模型客户端（OpenAI 兼容）              ← 计划
docs/research/            调研档案 + 一次性验证脚本
```

## 开发

```bash
go test ./... -cover     # 测试（纯函数包门槛 ≥90%）
go vet ./...             # 静态检查
gofmt -l .               # 格式检查
```

改动走 TDD：RED → FAIL → GREEN → PASS → IMPROVE → Verify。完整流程与 seam 定义见 [TESTING.md](TESTING.md)。

**环境要求**：Go 1.26+，以及 **git ≥ 2.30**（漂移检测全部走 git plumbing，这是唯一的外部依赖）。

## 为什么用 Go

早期判断是 Python 更快（原型就是 Python 写的）。**开源推翻了那个前提**：
安装体验变成陌生人的第一道门槛，而 pre-commit 钩子失败会阻塞 `git commit`——
Python 在 venv / pyenv / conda / homebrew / 系统解释器之间找错一次，用户的提交就被卡住。

详见 [PRD §5.3](PRD.md)。
