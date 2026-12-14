# 变更记录

记录每个发布版本的**用户可见变更**。格式参照 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [SemVer](https://semver.org/lang/zh-CN/)。`0.x` 期间次要版本可能含破坏性变更；
影响对外契约（命令面、输出行、`--json` 字段、MCP 工具描述）的改动显式标注 **BREAKING**。

性能/规模/成本的**数字不在本文件**——它们只有一处权威：[docs/METRICS.md](docs/METRICS.md)。

## [未发布]

### 新增

- `idx rules [--repo P] [--json]` 与 `idx rules set-extensions <ext>...`：查看/修改项目的
  覆盖规则。`set-extensions` **整体替换**后缀白名单并写回 `<root>/.idx.toml`——只动
  `[coverage].extensions` 的值，`backend` / `max_file_bytes` / `exclude` / `preset`
  与注释逐字保留，写入原子（临时文件 + rename）。改完 `cov` 变，所有旧索引判
  `OVERDUE`，需重建（内容没变的文件命中缓存、零模型调用）。
  `--json` 的输出含 `builtin_extensions`（面板要把默认项加回来）与 `change`
  （新增/移除后缀、前后 `cov`）
- `.vue` / `.svelte` 的 SFC 抽取：`A`/`R` 只从 `<script>` 块里取，模板与样式里的
  `import` / 函数字样不再被当成代码；`C0` 判据刻意不裁模板（只改模板也要重写 `F`）。
  这两个后缀**不进内置白名单**——是否索引由项目用 `idx rules set-extensions` /
  `.idx.toml` 决定，避免默认表变更让所有既有索引判 `OVERDUE`
- 设置 →「索引」新增「文件类型」编辑器：勾选最终白名单、从 `idx status` 的
  「后缀非白名单」分布一键加入检测到的后缀、写前确认条列出增删并提示重建；
  写入的是项目的 `.idx.toml`
- `idx repos rm [--keep-state] <name|path>...`：从本机仓库清单移除不再需要的仓库。
  原位删除 `[[repo]]` 段（其余字节逐字保留），默认清理该仓库的本地状态目录
  （stat 缓存 / 墓碑），`--keep-state` 保留；`INDEX.md`、`.idx.toml`、pre-commit 钩子
  与跨仓库共享的 `~/.cache/idx` 都不动。目标接受 `name` 或完整路径，重名不猜（exit 2）
- `idx init` 现在保证 `<root>/AGENTS.md` 里有一行索引指针：缺失则创建、存在则追加、
  幂等（判据是行尾的 `<!-- idx-managed -->` 标记），`--agents=off` 跳过。这一行把
  "读索引用 `idx read`、更新要花模型钱、`git status` 里的 `M INDEX.md` 属预期"
  放进了 agent 宿主自动注入的那个文件——它此前只写在 ARCHITECTURE §2 的布局里，
  从未实现（PRD T13）。`init` 仍不产生任何 commit（R5）
- `idx verify --release`：发布检查的追加轴——覆盖谓词通过后再断言 `INDEX.md` 里
  **`F!` 截断为 0**（旧口径截断留下的残句会被 C0 路径跨提交复用，不重建就永不消失）。
  有截断 exit 1，未建索引 exit 3；`--deep` 与它互斥。不进 pre-commit。
- `idx status --json` 的信封新增 `meta.capabilities.f_truncate_limit`（`entry.MaxFWidth`）：
  调用方据此判断二进制是不是 M5 的 P9 之前的旧口径（40/55，会把 F 截成半句）。
  这是**追加字段**，`meta.version` 不变；缺失表示调用的是旧二进制，消费者须拒绝写索引。
- 仓库入口新增 `make install`（装 `idx` / `idx-mcp` 到 `$(go env GOPATH)/bin`）与
  `make release-check`（= `make check` + `idx verify --release`）。

### 修复

- **插件拒绝用旧口径的 `idx` 二进制写索引**：自动同步与面板手动同步在花钱前先读
  `status --json` 的 `meta.capabilities.f_truncate_limit`，缺失或 <100 即拒绝写
  `INDEX.md` 并提示 `make install`。起因是 2026-12-10 的发布检查：索引 CLEAN、门禁全绿，
  但 16 条 `F` 已被旧二进制（D22 的 40/55）截成残句——而残句会经 C0 路径永久留存。
- **从子目录调用时锚定到 VCS 根**：`idx init` / `build` / `status` / `repos rm` 现在
  向上寻找 `.git` / `.svn` 标记。此前在 git/svn 仓库的子目录里执行 `idx init` 会把
  `backend = "dir"` 写进子目录，`idx build` 在 svn 子目录里另起一份 `INDEX.md` 与
  `.idx`；svn 的 `.svn` 只在工作副本根有一份，这是最容易被踩到的形态。
- **符号链接摘要跨 backend 一致**：`dir` / `svn` 的内容摘要改为按 `readlink` 的
  目标字符串计算（与 `git` 的 blob 语义、`dirsrc`/`svnsrc` 的 `digestOf` 同源）。
  此前它们跟随链接读目标文件，于是只要项目里有符号链接，`idx build` 刚写完的索引
  在 `idx status` 里就显示「索引建于 A，当前 当前清单 B」（同一行自称 CLEAN），
  `idx verify` 恒 exit 1。
- **TOML 数组跨行缺少逗号不再被静默接受**：`extensions = ["go"\n"py"]` 现在报
  `<文件>:<行号>: 数组项之间缺少逗号`；逗号在下一行、以及值后的行内注释仍是合法写法。
- **`idx repos rm` 的状态目录定位**：svn 子目录路径改用 `wc-root` 解析，避免把
  状态目录算到子目录下。
- **`F`（职责）不再被截成半句**：长度上限从"判据 40 / 容忍 55 / 超 55 截到 40"改为
  **目标 40 / 硬上限 100**，超过才在一次带反馈重写后**按子句边界**截断；顿号枚举
  只触发重写、不再砍句子（`甲、乙、丙` 不再变成 `甲`）。真机索引上 `F!` 碎片占
  `F` 的 14–34%，且 73–83% 的文件为一次宽度超 40 各多花一次计费重写——这次一并去掉。
  `INDEX.md` 格式、`idx read` 输出与 `status --json` 字段**不变**；已写好的半句
  需要一次 `idx sync --all` 才会补全——缓存里存的是模型原始输出、闸门每次重跑，
  所以这次回填以缓存命中为主（D04 命中 200 / 真实调用 26；P01 命中 421 / 12），
  见 [M5 § P9](docs/plan/M5-真机验收修复.md)

## [0.0.1] — 2026-10-15

首个公开版本。核心能力：在项目根维护一份**能自我证明新鲜度**的代码索引（`INDEX.md`），
让 AI coding agent 用几十毫秒确认它可信，再用最少的 token 拿到项目全局认知。

### 新增

- `idx` CLI 八个子命令：`status`（漂移报告，第 1 行是裁决）/ `read`（新鲜度先于内容）/
  `verify`（提交↔提交覆盖谓词门禁）/ `sync`（增量生成）/ `build`（全量生成）/
  `init`（写 `.idx.toml` + 装 pre-commit 门禁）/ `repos` / `cache`；另有 `--version` / `-v`
- `idx verify --deep`：逐条检查不变量 I1–I9——只机械断言 I1/I2/I3，其余六条恒报
  `UNVERIFIABLE`（不谎报通过）
- `idx-mcp`：MCP stdio 服务端，只读三工具 `idx_read`/`idx_status`/`idx_verify`
- 三种数据源：git / svn / dir（无版本控制），共用同一套契约测试
- 生成层：OpenAI 兼容模型客户端 + 内容寻址缓存 + 三条机械闸门（锚点存在 / 锚点特异 / 禁枚举），
  未配置模型时 `build` 写骨架条目（免费，仍可校验、可进门禁）
- 随仓库分发的技能 [`skills/idx/SKILL.md`](skills/idx/SKILL.md)：把"读索引走 `idx`"的纪律装进 agent 宿主
- 文档体系：PRD / ARCHITECTURE / TESTING / CONTEXT / [docs/METRICS.md](docs/METRICS.md) /
  [docs/DOC-POLICY.md](docs/DOC-POLICY.md) / `docs/adr/` / `docs/plan/` / `docs/research/`
- `make check`（格式 + 静态检查 + 文档事实一致性 + 全量测试）与同源的 GitHub Actions 工作流

### 修复（M5 真机验收，2026-10-15）

- 模型消耗账下沉到唯一的请求出口：重写不再漏计（一次重写曾报 1 次调用、实为 2 次），token 用量上屏
- `S` 长度判据放宽且**长度不再消耗重写预算**（预算留给 F 的格式失败），失败重试的账单随之下调
- `A` 字段加体积预算，索引里机械转储让位给真约束
- `status` 拆出 `GATE` / `FAILED` 两行并列出真实原因名；`EXCLUDED` 补"后缀非白名单"与
  "submodule"两格——被排除的东西不再隐形
- 排除规则根锚定：`INDEX.md` / `.idx.toml` 只排除根下那一个，不再误杀 `docs/INDEX.md`
- `read` 的"已变"只数已变：被排除 / `MISSING` / `ORPHAN` 不再把干净索引判成 `STALE`
- 首次生成失败的输出可操作：原始报文片段 + 配置类错误的定向提示
- 测试夹具钉住 `IDX_CONFIG_DIR`：按文档配好模型的机器上 `make check` 不再变红

### 安全 / 卫生

- 全仓与**全部历史**（含提交信息）脱敏：私有工程标识符、本机绝对路径、模型对私有源码生成的
  条目正文（`F`/`S`）与锚点、私有仓库的提交信息与提交号，一律换成 `<redacted>` / `<redacted-path>` /
  `<redacted-sha>` 占位符——覆盖 `docs/research/proto/*.json` 的字段、`07`/`04` 里内联的样本正文、
  `keepfix.py` 的夹具三元组。**全部数值字段保留**（长度分布用随附的 `f_len`、`过长` 等数值字段表达，
  占位符本身不声称保留长度）
- 代价写清：`docs/research/proto/` 的一次性脚本不再能复跑**依赖正文**的指标（那些数字结论已固化在
  07/08 与 [docs/METRICS.md](docs/METRICS.md)）；条目正文的原始长度不再可从仓库推出
- `.gitignore` 补凭据类兜底模式

### 已知限制

见 README [「已知限制」](README.md#已知限制不假装已解决)一节——那是唯一权威位置。

### 未落地

- PRD R6 的**云端隐私提示**（首次把代码发给模型服务前提示一次）：见 [PRD §7.5 T11](PRD.md)
- 0.0.1 发布时仓库**尚无远端**，CI 未执行过（它与 `make check` 同源，可在本机逐字复现；首次推送 GitHub 后以 Actions 结果为准）
- 真机验收只覆盖了 git backend 的**一个**真实工程；svn / dir 的真实工程链路未验
