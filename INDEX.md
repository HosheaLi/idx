# 代码索引

<!-- idx-state: {"v":4,"src_kind":"git","src_id":"1cf7758c165c4ddff84072fc89e320ad1e2afc40","cov":"bb49fb7394d2","model":"deepseek-flash","prompt":"v1"} -->

> 本文件是索引快照，不包含新鲜度信息。请用 `idx read <path>` 读取（会先报新鲜度），
> 或先跑 `idx status`。

## .github/workflows/ci.yml dd7e1d210c12

## ARCHITECTURE.md 48b341abf84f
F: 定义 idx 的架构规格与不变量，是实现的唯一权威依据。

## CHANGELOG.md ba08ed1aaba9

## CONTEXT.md cc2f9317aa36

## PRD.md 9bba1dda9d3d
F: 定义 idx 代码索引服务的需求与验收标准

## README.md 580d096663e5
F!: 项目根代码索引工具，让 agent 低成本确认

## TESTING.md 2e64a1599330
F!: 定义 TDD 六步循环与测试分层，规定各 seam
S: 夹具须设 core.quotepath=true 且克隆走 file://，否则实现缺陷被遮蔽 @newTestRepo
S: 性能断言必须用真实形态目录树 + file:// 克隆态仓库，否则数字不可信 @TestStatusPerformance

## cmd/idx-mcp/main.go e4bdf065a165

## cmd/idx/main.go 0ce474623546

## docs/DOC-POLICY.md 216959c1a6f9

## docs/METRICS.md 71126ac0588f

## docs/adr/0002-工作区谓词与-racy-git.md 37e10b24cd9f

## docs/adr/0003-VCS-无关化.md 204e8b2f7905

## docs/adr/README.md 64c9f75c50fe

## docs/plan/M2-接口冻结.md 7757f4e46b14
F: M2 接口冻结与实施计划，定本轮范围、冻结签名与决策记录。
S: cov 指纹变更会使所有既有索引报 OVERDUE，须同步两处字面量 @specFingerprint

## docs/plan/M2-端到端演练.py d93b8840f6c4

## docs/plan/M2.5-端到端演练.py d733a4046c32

## docs/plan/M3-svn.md a0be5d2b05de

## docs/plan/M4-MCP.md f99febe690cc
F!: 定义 MCP 只读服务端接口冻结：三工具、协
S: 结果文本必须 stdout 原文在最前，否则新鲜度头被挤到第二行 @Serve
S: verify 文本不得出现工作区谓词「已变」，两谓词说法不可混用 @idx_verify

## docs/plan/M5-真机验收修复.md c639c4e2cbe1

## docs/plan/archive/M1-phase1-接口冻结.md d70c8a760a2d

## docs/plan/archive/M1.5-接口冻结.md 10719d7a1a67

## docs/plan/archive/README.md 8f4388244c78

## docs/research/00-调研总结.md dd82a1808c8f

## docs/research/01-aoci项目调研.md 82a174c404b4

## docs/research/02-目标形态与设计.md a9ef6d8298b9

## docs/research/03-自主索引服务设计.md 92edc8bcc52f

## docs/research/04-实验记录.md 033a068f2d33

## docs/research/05-实施方式.md 33c78e3d7284

## docs/research/06-字段更新与正确性.md 5d4bc2b56b8f

## docs/research/07-M0基准测试结果.md f56b9ab3b12f

## docs/research/08-真实工程实测.md 4cf4fb747173

## docs/research/README.md 27fa81cd57a0

## docs/research/proto/analyze.py f6165fc43204

## docs/research/proto/analyze2.py 1df8f9fa930c

## docs/research/proto/bench.py 2d3a17992840

## docs/research/proto/bench_cloud.py aadc90cbaccb

## docs/research/proto/bench_p01.py 0437c8d1b9b6

## docs/research/proto/churn.py dd3bf899631e

## docs/research/proto/cloud_results.json a6a946326721

## docs/research/proto/determinism.py b8c686014a97

## docs/research/proto/dirsrc.py 88788b70d2d5

## docs/research/proto/dirsrc_results.json 6e17a25dfade

## docs/research/proto/flen_results.json 5dde8ab7d4c6

## docs/research/proto/flen_sweep.py ca347f7eb08d

## docs/research/proto/idx.py 0542b58b8448

## docs/research/proto/keepfix.json 02db3b1a1100

## docs/research/proto/keepfix.py 5a12cf38940e

## docs/research/proto/keepfix2.json 4f2303a994b4

## docs/research/proto/keepfix2.py cc67bd2bde12

## docs/research/proto/loop_sim.py d61a91f59c6b

## docs/research/proto/p01_results.json f61e6f70f4be

## docs/research/proto/real_results.json 9911e3c3a8e6

## docs/research/proto/real_scan.py 6fe62f795d3d

## docs/research/proto/replay.py dbc2c01387b0

## docs/research/proto/replay_p01.py 79e83f0b1318

## docs/research/proto/results.json 97868e12b06b

## docs/research/proto/verify_fix.py be4e33329f49

## internal/cmd/build.go da9faaa4c526

## internal/cmd/build_test.go 571f7942dff8
F!: 验证无版本控制目录下 build/status/read 

## internal/cmd/cache.go bb5b407dbf71

## internal/cmd/cache_test.go 39271ea43e67

## internal/cmd/cli.go a219b06e2bda

## internal/cmd/cli_test.go 5f96095aa48d
F: 端到端测试 CLI 的 status/read/verify 行为与退出码。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go
A: TestStatusExcludedVisibility(t *testing.T); TestStatusExcludedShowsWrongExtTop(t *testing.T); TestStatusWhyCountsDigestMissing(t *testing.T); TestReadMissingEntryGetsPlaceholder(t *testing.T); TestReadOrphanEntry(t *testing.T); TestReadExcludedPathExplainsWhy(t *testing.T); TestReadExcludedExtNamesTheSuffix(t *testing.T); TestStatusJSONExitCodeParity(t *testing.T); TestStatusWorktreeCacheNeverChangesConclusion(t *testing.T); TestVerifyPassesWarningWhenUnverifiable(t *testing.T); TestStatusClean(t *testing.T); TestVerdictLineNamesTheBuildPoint(t *testing.T)…（另有 17 个声明，见源文件）

## internal/cmd/config.go 9f07f6e6fb41

## internal/cmd/generate.go eafeb05c299b

## internal/cmd/init.go 5f3ec4cf117b

## internal/cmd/init_test.go 24f972ec41a4

## internal/cmd/json.go 6ba68cd018b9
F!: 组装 status --json 信封与 data 字段，复
S: 前置门不过的五种状态须给 data，命令级失败才给 data:null @statusDataFor

## internal/cmd/json_test.go dde8a577e0bf
F: 校验 status --json 的冻结 schema 与退出码。
A: TestStatusJSONClean(t *testing.T); TestStatusJSONStale(t *testing.T); TestStatusJSONOverdue(t *testing.T); TestStatusJSONNotIndexed(t *testing.T); TestStatusJSONCorruptMarker(t *testing.T); TestStatusJSONUnverifiable(t *testing.T); TestStatusJSONIgnoresWhyAndExcluded(t *testing.T); TestStatusJSONWorktreeSameSchema(t *testing.T); TestStatusJSONCountsMatchTextMode(t *testing.T); TestStatusJSONUnreadableStateFile(t *testing.T); TestStatusJSONGoldenClean(t *testing.T); TestStatusJSONWrongExtTopMatchesText(t *testing.T); TestStatusJSONGoldenStale(t *testing.T)…（另有 6 个声明，见源文件）
S: 文本与 JSON 的计数必须同源，禁止两处各算一遍 @TestStatusJSONCountsMatchTextMode

## internal/cmd/perf_test.go 0f3456509cdc

## internal/cmd/project.go bbefe1a33d00
F!: 装配项目根
S: 标记损坏不得退化成"无标记"，否则漂移检测静默失效 @markerErr

## internal/cmd/read.go 86a680addbbb
F!: 实现 idx read 命令，按逐字节契约输出新鲜
S: 明细行顺序必须等于命令行参数顺序，不能按索引顺序 @classifyRequested

## internal/cmd/relation.go cf6a0b9c9db4

## internal/cmd/relation_test.go d4a493a9d3f0

## internal/cmd/repos.go 99230159c580
F: 汇总各仓库索引状态并输出每仓一行总览。
S: 状态词是 G4 冻结的外部契约，改动会破坏 E2E 与 CI 断言 @repoClean

## internal/cmd/repos_test.go 1848653ef436

## internal/cmd/status.go 027562b01e44
F: 实现 idx status 命令，输出索引漂移判决与七行报告。

## internal/cmd/status_state_test.go 28414a960fe5

## internal/cmd/svn_test.go e18b03296be2

## internal/cmd/sync.go 7e5e1591d1d9

## internal/cmd/sync_test.go 9c3236722649

## internal/cmd/verify.go dfd0334e6dd4

## internal/cmd/verify_deep_test.go 8c4092c6943c

## internal/cmd/walk.go 6d04c25adccc

## internal/coverage/classify.go 73b4d16ed694
F!: 结构层排除分类：按 D5 优先级判定文件是否
R: internal/source/source.go, [[internal/cmd/cli_test.go]]
A: Reason string; ReasonPath Reason = "路径排除"; ReasonMinified Reason = "压缩产物"; ReasonExt Reason = "后缀非白名单"; ReasonSize Reason = "超过体积上限"; Exclusion struct; ExtCount struct; Excluded struct; Excluded.Total() int; Rules.Classify(f source.FileMeta) (covered bool, ex *Exclusion); Rules.Evaluate(files []source.FileMeta) (covered []string, excluded Excluded); Rules.MatchDir(relDir string) string; ExtOf(rel string) string

## internal/coverage/classify_test.go aecb461ff2ec
F!: 覆盖分类规则的回归测试，钉住目录匹配、四
R: internal/source/source.go, [[internal/cmd/cli_test.go]]
A: TestClassify_DirRuleMatchesAnywhere(t *testing.T); TestClassify_StructuralRules(t *testing.T); TestClassify_UnknownSizeNotJudgedBySize(t *testing.T); TestClassify_SizeLimitIsInclusive(t *testing.T); TestClassify_GlobUsesBaseNameNotFullPath(t *testing.T); TestClassify_ZeroValueRules(t *testing.T); TestEvaluate_BucketInvariant(t *testing.T); TestEvaluate_WrongExtTop(t *testing.T); TestEvaluate_Sorted(t *testing.T); TestEvaluate_DeduplicatesInput(t *testing.T); TestEvaluate_PresetVendorLibs(t *testing.T); TestDefaultRules_NoFalsePositiveOnRealProjectPaths(t *testing.T)…（另有 3 个声明，见源文件）

## internal/coverage/fingerprint_test.go c1997d7c88fd
R: [[internal/cmd/cli_test.go]]

## internal/coverage/rules.go 1ad1f890d860
R: [[internal/cmd/cli_test.go]]

## internal/coverage/toml.go e589d6598ff9
R: [[internal/cmd/cli_test.go]]

## internal/coverage/toml_test.go 908212d5b063
R: [[internal/cmd/cli_test.go]]

## internal/doccheck/doc.go 38825e5970c1

## internal/doccheck/doccheck_test.go 8728f2e346c1

## internal/drift/classify_test.go 01a8287c471d

## internal/drift/drift.go 97dbf513e7ea

## internal/drift/precheck_test.go 5e18db180299

## internal/entry/contract_test.go 6b29e63f7a69

## internal/entry/gate.go 7d09d4455737

## internal/entry/gate_test.go bc78e1f4ec61

## internal/entry/keep_test.go 616b5bfef319

## internal/entry/parse.go 94ca41d7858f

## internal/entry/parse_test.go 0f734457df09

## internal/entry/upgrade.go 9cca10254795

## internal/entry/upgrade_test.go 93c05282d99e

## internal/entry/width.go 8a4977a4fe18

## internal/entry/width_test.go 569646c70247

## internal/extract/classify.go 809eeb2912ba

## internal/extract/classify_test.go bafcc5f69adb

## internal/extract/decl.go c9db81c451f2

## internal/extract/decl_a.go c739b524b15e

## internal/extract/decl_b.go e03cf02ffcc8

## internal/extract/decl_other_test.go 61fdfddc265b

## internal/extract/decl_sample_test.go f35b1c582deb

## internal/extract/edge_test.go 0d1ed25a3a6c

## internal/extract/imports.go 387e810686a9

## internal/extract/imports_test.go 4d13b778fb72

## internal/extract/lang.go 5ee760ed0569

## internal/extract/lang_test.go b25174102efb

## internal/extract/lex.go 633ebbc0cd3e

## internal/extract/normalize.go 9c305bf00459

## internal/extract/normalize_test.go 90394f3847b6

## internal/extract/testdata/app/SampleController.java c7eb6f205cce

## internal/extract/testdata/app/SessionManager.swift 93d0b28f3c7d

## internal/extract/testdata/auth/client.py fdd7d84b102c

## internal/extract/testdata/auth/session.go b10283bb4b4d

## internal/extract/testdata/web/user_service.ts 4f3c14f9bf97

## internal/indexfile/body.go a2069ca1db26
R: [[internal/cmd/cli_test.go]]

## internal/indexfile/body_test.go 454c6676a8f8
R: [[internal/cmd/cli_test.go]]

## internal/indexfile/doc.go fc644c9f2e7f
R: [[internal/cmd/cli_test.go]]

## internal/indexfile/doc_test.go 97c97d329b36
R: [[internal/cmd/cli_test.go]]

## internal/indexfile/edge_test.go f96793c485ac
R: [[internal/cmd/cli_test.go]]

## internal/indexfile/entries.go 152f11c40806
R: [[internal/cmd/cli_test.go]]

## internal/indexfile/entries_test.go 62855473ab9b

## internal/indexfile/format_test.go d0055813e2df

## internal/indexfile/marker.go 09183c9df894

## internal/indexfile/marker_test.go 4ca0fba3c3c0

## internal/indexfile/state.go c798681459aa

## internal/indexfile/state_test.go ccd3252cd57c

## internal/invariant/invariant.go ccb7831b6ad5

## internal/invariant/invariant_test.go d84ab274255c

## internal/localcfg/localcfg.go c2f0f41b575f

## internal/localcfg/localcfg_test.go eb5c60b9cd12

## internal/mcpserver/call.go a8257b344215

## internal/mcpserver/fixture_test.go ab650edfe7c0

## internal/mcpserver/mcpserver.go c2f3776c3a89

## internal/mcpserver/mcpserver_test.go 4e0f81042c88
F: 协议层测试：帧、响应体与错误码，零网络。
S: 期望值须独立抄写规格，不得复用实现常量 @readDescription
S: 断言工具集恰为三个只读工具，禁写命令 @idx_sync

## internal/mcpserver/serve_test.go 08e75f2c7371

## internal/mcpserver/tools.go fec4f0d0aa33
F: 定义 MCP 三个只读工具的名称、描述与冻结 schema。
S: 工具顺序与 schema 字节被测试逐字节断言，改动即破坏对外契约 @tools
S: 描述文本须吸收图例与边界口径，MCP 面拿不到 --why/--excluded @readToolDescription

## internal/mcpserver/tools_test.go e80a32ee6401

## internal/modelfile/cache.go 09cfdc52df6a

## internal/modelfile/cache_test.go 727dba926d40

## internal/modelfile/client.go aa7f62f2d2aa

## internal/modelfile/client_test.go 8e0df0e25c49

## internal/modelfile/config.go 10e65987533a

## internal/modelfile/edge_test.go 3bd0dbe52312

## internal/modelfile/generator.go 22b263639e72

## internal/modelfile/generator_test.go 72a2b8175b7b

## internal/modelfile/modelfile.go 0c6b176da483

## internal/modelfile/prompt.go 73145dd8341a

## internal/modelfile/prompt_test.go dafb1e44b67d

## internal/source/dirsrc/contract_test.go c129d18de18f

## internal/source/dirsrc/dirsrc.go 22aa8868daa9

## internal/source/dirsrc/dirsrc_test.go b93dacf244b2

## internal/source/gitrepo/gitrepo.go c3849541e891

## internal/source/gitrepo/gitrepo_test.go a9ee838ffe48

## internal/source/gitrepo/status_test.go 61a42d58ec9b

## internal/source/source.go d2edfc29ec8c
R: [[internal/coverage/classify.go]], [[internal/coverage/classify_test.go]]

## internal/source/sourcetest/contract.go 4b72643fd476

## internal/source/svnsrc/contract_test.go 773844fcc9ce

## internal/source/svnsrc/internal_test.go 40d2b26b8810

## internal/source/svnsrc/perf_test.go aac957a688e5

## internal/source/svnsrc/svnsrc.go d9736f1ff9d7

## internal/source/svnsrc/svnsrc_test.go e296c5b107d9

## internal/statcache/integration_test.go d6657fc17c6e

## internal/statcache/statcache.go 3b33eb7b7d4d

## internal/statcache/statcache_test.go c6369410a3ed

## internal/tomlx/tomlx.go 98bddf201768

## internal/tomlx/tomlx_test.go c5c14291d48b

## internal/version/version.go 5b177bcd86f9

## skills/idx/SKILL.md 29f10305bc3d
F: 教 agent 用 idx 命令读项目索引并判读新鲜度裁决。
