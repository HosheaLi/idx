# 代码索引

<!-- idx-state: {"v":4,"src_kind":"git","src_id":"846b97966f90963b46fc31b28a87c5f393a6766d","cov":"bb49fb7394d2","model":"deepseek-flash","prompt":"v1"} -->

> 本文件是索引快照，不包含新鲜度信息。请用 `idx read <path>` 读取（会先报新鲜度），
> 或先跑 `idx status`。

## .github/workflows/ci.yml dd7e1d210c12
F: 在 GitHub Actions 上复现本地 make check 的全部检查，作为远端 CI 门禁。

## AGENTS.md d2446a66f907
F: 维护索引服务完成判据与协作纪律，架构以 ARCHITECTURE.md 为准
S: 提交前须 idx_verify 返回 exit 0，不得靠重跑索引刷绿 @idx_verify

## ARCHITECTURE.md a9c12d764abf
F: 定义 idx 架构规格：命令面、数据源抽象、索引格式、模型层、闸门与不变量

## CHANGELOG.md 959245f8e4a2
F: 项目变更记录，按版本记录用户可见变更与破坏性改动。
S: 影响对外契约的改动必须显式标注 BREAKING @BREAKING
S: 影响对外契约的改动须显式标注 BREAKING @BREAKING

## CONTEXT.md 21b66b4f96de
F: 定义项目共享术语表，统一代码文档提交信息中的用词，并标注已废弃说法。
S: 标记里绝不能出现运行时刻时间戳，否则每次重跑字节不同会引发无限提交循环 @marker
S: 门禁必须用覆盖谓词而非工作区谓词，混用会在 pre-commit 时死锁 @gate

## PRD.md 16b43cb2d23d
F: 定义 idx 代码索引服务的全部产品需求、验收标准与关键决策，是实现的规格源头。

## README.md f2d0ea4cda65
F: 项目根代码索引工具的用户文档，说明命令面、接入方式与已知限制。

## TESTING.md 2e64a1599330
F: 定义 TDD 六步循环与测试分层，规定各 seam 的测试类型与覆盖率门槛。
S: 夹具须设 core.quotepath=true 且克隆走 file://，否则实现缺陷被遮蔽 @newTestRepo
S: 性能断言必须用真实形态目录树 + file:// 克隆态仓库，否则数字不可信 @TestStatusPerformance

## cmd/idx-mcp/main.go e4bdf065a165
F: idx 的 MCP 服务端入口，把标准输入输出交给 mcpserver 处理并以其返回值退出。
R: internal/mcpserver/call.go, internal/mcpserver/fixture_test.go, internal/mcpserver/mcpserver.go, internal/mcpserver/mcpserver_test.go, internal/mcpserver/serve_test.go, internal/mcpserver/tools.go, internal/mcpserver/tools_test.go

## cmd/idx/main.go 0ce474623546
F: 代码索引服务的 CLI 入口，仅转发参数与退出码，逻辑全在 internal/cmd。
R: internal/cmd/agentsmd.go, internal/cmd/agentsmd_test.go, internal/cmd/build.go, internal/cmd/build_test.go, internal/cmd/cache.go, internal/cmd/cache_test.go, internal/cmd/cli.go, internal/cmd/cli_test.go, internal/cmd/config.go, internal/cmd/generate.go, internal/cmd/init.go, internal/cmd/init_test.go

## docs/DOC-POLICY.md 216959c1a6f9
F: 定义文档分层与单一事实源，规定各层更新触发与链接纪律。

## docs/METRICS.md 082e8f157fba
F: 汇总项目全部性能与成本数字的唯一权威来源，供各文档引用。

## docs/adr/0002-工作区谓词与-racy-git.md 37e10b24cd9f
F: 记录工作区谓词与 racy git 的 ADR，决定自建 stat 缓存而不写 .git/index。
S: 不写 .git/index、不用 update-index --refresh，保持只读 @I9

## docs/adr/0003-VCS-无关化.md 204e8b2f7905
F: 记录 VCS 无关化决策：抽象 Source 接缝，支持 git/svn/dir 三种后端。

## docs/adr/0004-索引正文语言.md 7b127853b287
F: 记录索引正文语言保持中文的决策依据与实测数据，否决英文化方案。
S: 改 F/S 语言须同步重测 G1/G2/G3 基准并升 PromptVersion @PromptVersion

## docs/adr/README.md 477d5fed265b
F: ADR 目录索引，记录被推翻或待决策的架构决策及其状态与出处。

## docs/plan/M2-接口冻结.md 8147f154e089
F: M2 阶段接口冻结与实施计划，定义 entry/extract/modelfile 等包的签名、闸门规则与 sync 流程。
S: cov 指纹变更会使所有既有索引报 OVERDUE，须同步两处字面量 @specFingerprint
S: 缓存键不含旧 F 与退役清单，改动会破坏 S 跨运行稳定性 @D41

## docs/plan/M2-端到端演练.py d93b8840f6c4
F: 用真二进制与真 git 仓库跑端到端演练，验证索引构建与同步行为。
R: internal/cmd/json.go
A: ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))); BIN = os.path.join(tempfile.mkdtemp(prefix="idxbin-"), "idx"); class Fake(BaseHTTPRequestHandler); def log_message(self, *a); def do_POST(self); def run(args, cwd, env, expect=0); def width(s); def git(repo, *args); def main()
S: 假模型对重写路径刻意只追加旧 F，用于验证代码兜住超长 F @append_mode

## docs/plan/M2.5-端到端演练.py d733a4046c32
F: 端到端演练脚本，用真二进制与真 git 仓库验证 init 钩子门禁与 idx-mcp stdio 链路。
R: internal/cmd/json.go
A: ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))); BIN_DIR = tempfile.mkdtemp(prefix="idxbin-"); IDX = os.path.join(BIN_DIR, "idx"); MCP = os.path.join(BIN_DIR, "idx-mcp"); def build(); def run(args, cwd, env, expect=None); def git(repo, *args, env=None); def main()

## docs/plan/M3-svn.md a0be5d2b05de
F: 记录 svn backend 的接口冻结决策与性能实测结论，供 ADR 与后续实现引用。
S: 门槛数字只写报告不写死测试，perf_test 仅留 30s 回归哨兵 @TestPerf

## docs/plan/M4-MCP.md f99febe690cc
F: 定义 MCP 只读服务端的接口冻结规格，约束三工具、协议边界与错误映射。
S: 结果文本必须 stdout 原文在最前，否则新鲜度头被挤到第二行 @Serve
S: verify 文本不得出现工作区谓词「已变」，两谓词说法不可混用 @idx_verify

## docs/plan/M5-真机验收修复.md 70e2bf5100cc
F: M5 真机验收修复计划，记录 P/G 系列发现项处置、批次状态与实测数据。
S: 批次 B 的 P2/P4 参数已按裁决落地为 100/600，正文推荐值 80/400 已过时，勿据正文改回 @maxSLineWidth
S: 批次 C（P3 submodule 一等公民）未动，排 M6，勿在 M5 内实现 @Submoduler

## docs/plan/archive/M1-phase1-接口冻结.md d70c8a760a2d
F: M1 剩余切片的实施计划与接口冻结文档，定义四个包的签名、CLI 输出格式与决策记录。
S: cov 指纹须按 27 项（含 ext:go）重算，非文档原 26 项 @Fingerprint

## docs/plan/archive/M1.5-接口冻结.md 10719d7a1a67
F: M1.5 接口冻结与实施计划，界定 idx build 最小写入路径与 dir backend 的边界、签名与决策。
S: 12 位基线摘要与 64 位 sha256 比较须按前缀口径，否则 build 后 verify 必假红 @Changed

## docs/plan/archive/README.md 8f4388244c78
F: 归档里程碑冻结文档的索引，说明归档原因、当前权威来源与引用纪律。

## docs/research/00-调研总结.md dd82a1808c8f
F: 冻结的调研档案，汇总代码索引服务各阶段结论、实测数据与待决事项，供后续决策续接。

## docs/research/01-aoci项目调研.md 82a174c404b4
F: 冻结的 aoci-code 项目调研档案，记录实测结论、社区负面反馈与许可证约束，供自研格式决策参考。
S: 本文件已冻结，当前规格以 PRD 与 ARCHITECTURE 为准，不得据此文件更新规格 @PRD

## docs/research/02-目标形态与设计.md a9ef6d8298b9
F: 冻结的调研档案，记录目标索引形态的设计取舍与对 aoci 的差异论证。
S: 文中"每次会话重付索引 token"为已更正错误说法，勿再引用 @aoci_overview

## docs/research/03-自主索引服务设计.md 92edc8bcc52f
F: 调研自主索引服务的可行性，评估常驻守护进程、git 触发与本地小模型写索引条目的风险。

## docs/research/04-实验记录.md 033a068f2d33
F: 记录 aoci-code 本机验证与原型实验的原始数据、复现命令和结论，供后续续接。

## docs/research/05-实施方式.md 33c78e3d7284
F: 冻结的调研档案，论证用内容漂移触发取代守护进程来消除索引循环。

## docs/research/06-字段更新与正确性.md 5d4bc2b56b8f
F: 定义索引四字段的增量更新规则与正确性校验机制，是字段级编辑策略的调研档案。

## docs/research/07-M0基准测试结果.md f56b9ab3b12f
F: M0 阶段本地 9B 模型基准测试档案，验证其能否胜任索引生成并定稿 prompt 规格。

## docs/research/08-真实工程实测.md 4cf4fb747173
F: 记录 RepoC 真实工程实测数据，验证漂移谓词与覆盖集合规则在现实语料下的表现。

## docs/research/README.md 1aac950d741e
F: 冻结的调研档案索引，指引读者按问题定位历史文档与原始实测数据。

## docs/research/proto/analyze.py f6165fc43204
F: 读取 results.json 并打印 M0 基准测试的汇总统计报告。
R: internal/cmd/json.go
A: def avg(xs)

## docs/research/proto/analyze2.py 1df8f9fa930c
F: M0 补充分析脚本：统计索引条目体积与 token 成本，并重跑修正后的 T3 协议验证。
R: docs/research/proto/bench.py, docs/research/proto/churn.py, internal/cmd/json.go
A: AOCI = 375

## docs/research/proto/bench.py 2d3a17992840
F: 验证 Qwen3.5-9B 能否胜任索引条目撰写的 M0 基准测试脚本。
R: docs/research/proto/churn.py, internal/cmd/json.go, [[docs/research/proto/analyze2.py]], [[docs/research/proto/keepfix.py]], [[docs/research/proto/keepfix2.py]], [[docs/research/proto/replay.py]], [[docs/research/proto/verify_fix.py]]
A: ENDPOINT = os.environ.get("IDXBENCH_ENDPOINT", "http://127.0.0.1:8899/v1/chat/completions"); REPO = os.environ.get("IDXBENCH_REPO", "~/code/RepoB"); OUT = os.environ.get("IDXBENCH_OUT", "/tmp/idxbench/results.json"); MAX_TOK = 512…（另有 14 个声明，见源文件）
S: T3 依赖同目录 churn 模块的 git/classify，且会 chdir 到 REPO，须在读取语料之后执行 @main

## docs/research/proto/bench_cloud.py aadc90cbaccb
F: 云端模型基准脚本，用同一 prompt 对比 DeepSeek 与本地 9B 的索引生成质量、稳定性与成本。
R: internal/cmd/json.go
A: ENDPOINT = os.environ.get("IDXBENCH_ENDPOINT", "https://api.deepseek.com/v1/chat/completions"); MODEL = os.environ.get("IDXBENCH_MODEL", "deepseek-flash"); KEY = os.environ["DEEPSEEK_API_KEY"]; HERE = os.path.dirname(os.path.abspath(__file__)); PROMPT =; PLATITUDE = ["空指针", "非空", "异常处理", "错误处理", "边界条件", "越界", "性能", "线程安全", "并发安全", "内存", "注意", "需要确保", "应当注意", "考虑", "建议", "最佳实践", "可读性", "命名规范"]; def chat(user: str, max_tokens: int = 700, model: str = MODEL) -> dict; def comments(src: str) -> list[str]; def evaluate(out: str, src: str) -> dict; def main() -> int
S: 改 PROMPT 会破坏与本地那轮实验的可比性，须同步改本地脚本 @PROMPT

## docs/research/proto/bench_p01.py 0437c8d1b9b6
F: 在 RepoA 语料上交叉验证定稿 prompt 的合规性与回放有界性。
R: internal/cmd/json.go, [[docs/research/proto/replay_p01.py]]
A: HERE = os.path.dirname(os.path.abspath(__file__)); ENDPOINT = "http://127.0.0.1:8899/v1/chat/completions"; REPO = os.environ.get("IDXBENCH_REPO", "~/code/RepoA"); OUT = os.path.join(HERE, "p01_results.json"); MAX_TOK = 400…（另有 8 个声明，见源文件）
S: 长度上限按显示宽度计（CJK 算 2），非字符数 @MAX_F
S: 锚点须为源码中存在的单一标识符，否则判幻觉 @idents

## docs/research/proto/churn.py dd3bf899631e
F: 原型脚本，统计 git 历史中各提交改动的分类占比，估算增量更新需调用模型的次数。
R: [[docs/research/proto/analyze2.py]], [[docs/research/proto/bench.py]], [[docs/research/proto/keepfix.py]], [[docs/research/proto/keepfix2.py]], [[docs/research/proto/replay.py]]
A: MAX_COMMITS = int(sys.argv[1]) if len(sys.argv) > 1 else 400; MAX_BYTES = 200_000; INDEXABLE = {; DECL_KEYWORDS = re.compile( r"\b(?:fun|class|interface|object|enum|record|struct|trait|impl|def|func|" r"type|var|val|const|let|function|export|import|package|module|namespace|" r"public|private|protected|internal|abstract|sealed|data)\b" )…（另有 6 个声明，见源文件）
S: 分类依赖 git show 取父提交内容，根提交无父版本会取空串致误判 @classify
S: 必须让 git 自行解析 %x00，Python 传真实 NUL 会因 argv 限制失败 @main

## docs/research/proto/cloud_results.json a6a946326721
F: 存放多仓库代码注释质量评估的模型调用结果，供后续统计与稳定性分析。

## docs/research/proto/determinism.py b8c686014a97
F: 实测同一输入在思考/非思考模式下重复调用 LLM 的输出确定性，对比正文与思考链的一致性。
R: internal/cmd/json.go
A: ENDPOINT = "http://127.0.0.1:8899/v1/chat/completions"; REPO = "~/code/RepoB"; PATH = "RepoB/Services/<redacted-file>.swift"; N = 5; PROMPT =; def chat(think: bool, max_tokens: int)
S: 读取的源文件路径相对 REPO 展开，REPO 用 ~ 需依赖 shell 展开，直接运行不会展开 @REPO

## docs/research/proto/dirsrc.py 88788b70d2d5
F: dir 后端原型，验证无版本控制目录的清单身份、stat 缓存与漂移判定。
R: docs/research/proto/real_scan.py, internal/cmd/json.go
A: DIGEST_LEN = 12; DIGEST_RE = re.compile(r"^[0-9a-f]{%d}$" % DIGEST_LEN); def digest_of(full); class StatCache; def digest(self, root, rel, size, mt, baseline); def save(self); def structural_ok(rel, size); def content_ok(full); def walk_files(root); def files_of(root, known=None); def write_index(root, index_path, cache); def manifest_id(digests); def read_index(index_path); def status(root, index_path); def profile(root, index_path); def T(label, fn, n=5); def main(); def run()

## docs/research/proto/dirsrc_results.json 6e17a25dfade
F: 记录 dir backend 原型的性能基准与功能验证结果，供规格修订参考。

## docs/research/proto/flen_results.json 5dde8ab7d4c6
F: 记录 flen 长度控制实验各 cap 档位下模型输出的引用、幻觉与耗时指标，供研究分析。

## docs/research/proto/flen_sweep.py ca347f7eb08d
F: 测量 F 职责描述在不同长度上限下的信息量曲线，为长度上限取值提供数据依据。
R: internal/cmd/json.go
A: ENDPOINT = "https://api.deepseek.com/v1/chat/completions"; MODEL = os.environ.get("IDXBENCH_MODEL", "deepseek-flash"); KEY = os.environ["DEEPSEEK_API_KEY"]; HERE = os.path.dirname(os.path.abspath(__file__)); REPO = "~/code/RepoA"; CAPS = [30, 40, 50, 60, 80, 0]…（另有 6 个声明，见源文件）
S: 长度上限按显示宽度计（CJK 与全角标点算 2），非字符数 @CAPS

## docs/research/proto/idx.py 0542b58b8448
F: 原型验证无守护进程下用 git 树指纹做索引漂移检测与幂等收敛。
R: internal/cmd/json.go
A: INDEX = "INDEX.md"; SELF_PATHS = (INDEX,); MARKER = re.compile(r"^<!--\s*idx-state:\s*(\{.*?\})\s*-->\s*$", re.M); def git(*args: str, env: dict | None = None) -> str; def worktree_tree() -> str; def current_tree() -> tuple[str, str, float]; def read_marker() -> dict; def drift() -> tuple[list[str], str, str, float]; def gen_entry(path: str, text: str, nondeterministic: bool = False) -> str; def parse_index() -> dict[str, str]; def quantify(drifted: list[str]) -> str; def cmd_read(paths: list[str]) -> int; def cmd_sync(nondeterministic: bool = False) -> int…（另有 1 个声明，见源文件）
S: 干净工作树复用 HEAD tree，脏树才走临时 index，两者结果须等价 @current_tree

## docs/research/proto/idx_tokens.py 0283be621a23
F: 按字段统计 INDEX.md 的 token 占用，供体积实验前后对比。
A: TOKENIZER_URL = ( "https://huggingface.co/deepseek-ai/DeepSeek-V3/resolve/main/tokenizer.json" ); DEFAULT_CACHE = Path.home() / ".cache" / "idx-tokenizer" / "tokenizer.json"; FIELD_RE = re.compile(r"^(## |F!:|F:|S\?:|S:|R:|A:)"); def load_tokenizer(); def width(s: str) -> int; def field_of(line: str) -> str; def value_of(line: str) -> str; def main(argv: list[str]) -> int; def ntok(s: str) -> int
S: 行首前缀匹配顺序必须先长后短，否则 F!: 会被误判为 F: @FIELD_RE
S: 取字段值须按首个冒号切分而非固定长度，否则宽度判据偏差 1 @value_of

## docs/research/proto/keepfix.json 02db3b1a1100
F: 记录 keepfix 实验各用例在 base 与 fixed 两版下的保留/替换结果，供回归对比。

## docs/research/proto/keepfix.py 5a12cf38940e
F: 验证 KEEP/REPLACE 协议三项修复在 12 个用例上的效果并输出对比报告。
R: docs/research/proto/bench.py, docs/research/proto/churn.py, internal/cmd/json.go, [[docs/research/proto/keepfix2.py]], [[docs/research/proto/replay.py]]
A: MAX_F = 40; ARM_A = [ ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ]…（另有 6 个声明，见源文件）

## docs/research/proto/keepfix2.json 4f2303a994b4
F: 记录 keepfix2 实验中各文件在 A/B 两组下的基线替换与修复后长度变化数据。

## docs/research/proto/keepfix2.py cc67bd2bde12
F: 对比判定式与固定预算重写式两种 KEEP/REPLACE 方案，用长度与改动幅度评估协议质量。
R: docs/research/proto/bench.py, docs/research/proto/churn.py, docs/research/proto/keepfix.py, internal/cmd/json.go, [[docs/research/proto/replay.py]]
A: MAX_F = 40; REWRITE =; def main() -> int; def delta(a, b)

## docs/research/proto/loop_sim.py d61a91f59c6b
F: 模拟 commit 触发索引重算的守护进程，验证四种配置组合下循环是否收敛。
A: INDEX = "INDEX.md"; CAP = 25; def git(*args: str, cwd: str) -> str; def fresh_repo() -> str; def render(repo: str, nondet: bool) -> str; def simulate(filter_self: bool, skip_identical: bool, nondet: bool) -> tuple[int, str]
S: 触发范围必须取上次索引提交后的 diff 文件列表，否则循环无法推进 @changed

## docs/research/proto/p01_results.json f61e6f70f4be
F: 记录各文件索引生成耗时与提示词规模，供基准对比分析。

## docs/research/proto/real_results.json 9911e3c3a8e6
F: 记录真实仓库扫描与 git 谓词基准的实测数据，供架构决策引用。
S: 工作区谓词接门禁会死锁，覆盖谓词才是放行依据 @deadlock_demo

## docs/research/proto/real_scan.py 6fe62f795d3d
F: 在真实工程上只读实测 R10 覆盖集合、vendor 分层与 §3 漂移谓词，并复现死锁与旧版误判。
R: internal/cmd/json.go, [[docs/research/proto/dirsrc.py]]
A: EXT_WHITELIST = {; SIZE_CAP = 256 * 1024; BINARY_PROBE = 8 * 1024; VCS_DIRS = {".git", ".svn", ".hg", ".bzr", "CVS"}; CONVENTIONAL_EXTERNAL = {"node_modules", "vendor", "bower_components", "third_party"}; AGENT_DIRS = {".claude", ".qoder", ".cursor", ".aider"}; LIB_DIR_RE = re.compile( r"/(jquery|codemirror|webuploader|spreadjs|bootstrap|layui|echarts|moment|" r"ztree|ueditor|kindeditor|highcharts|font-?awesome|tinymce|ckeditor|" r"third-party)[^/]*/", re.I); MINIFIED_RE = re.compile(r"\.min\.(js|css)$", re.I); def is_minified(rel); def excluded_by_path(rel)…（另有 14 个声明，见源文件）
S: vendor 分层分母必须是后缀候选集，用最终覆盖集则 L0 恒为 0 @vendor_layers

## docs/research/proto/replay.py dbc2c01387b0
F: 回放真实提交历史，对比判定式与重写式协议下 F 长度是否累积膨胀。
R: docs/research/proto/bench.py, docs/research/proto/churn.py, docs/research/proto/keepfix.py, docs/research/proto/keepfix2.py
A: PATH = "RepoB/Views/<redacted-file>.swift"; def main() -> int
S: 回放起点必须取首次改动的前一版本，否则基线 F 已含该次改动 @first

## docs/research/proto/replay_p01.py 79e83f0b1318
F: 回放固定预算的 F 重写实验，定位 F 合规失败原因并验证有界性。
R: docs/research/proto/bench_p01.py, internal/cmd/json.go
A: HERE = os.path.dirname(os.path.abspath(__file__)); def git(*a: str) -> str; REWRITE =; JUDGE =
S: 字数上限按显示宽度算，CJK 与全角标点各计 2，其余计 1 @MAX_F

## docs/research/proto/results.json 97868e12b06b
F: 记录 Qwen3.5-9B 在 t1/t2/t3 三类任务上的推理输出与自动检查评分结果。
S: t1/t2/t3 各数组元素顺序与原始评测样本一一对应，不可重排或过滤 @t1

## docs/research/proto/verify_fix.py be4e33329f49
F: 验证 F+S 合并单次调用并加长度/锚点约束后，索引条目体积能否压到可用区间。
R: docs/research/proto/bench.py, internal/cmd/json.go
A: PROMPT =; FILES = [ "RepoB/Services/<redacted-file>.swift", "RepoB/Services/<redacted-file>.swift", "RepoB/Views/<redacted-file>.swift", "RepoB/Views/<redacted-file>.swift", "tools/finetune/<redacted-symbol>.py", "RepoB/Tests/<redacted-file>.swift", ]
S: 长度上限按显示宽度算，CJK 与全角标点各计 2，英文技术名词会撑爆字符数 @PROMPT

## internal/cmd/agentsmd.go 1398a5af8fd7
F: 在项目根 AGENTS.md 中幂等写入一行 idx 索引指针，缺失则创建、无标记则追加。
R: [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]

## internal/cmd/agentsmd_test.go e2458b7b1001
F: 测试钉住 idx init 写入 AGENTS.md 指针行的创建、追加、幂等与关闭行为。
R: [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: TestInit_AgentsPointerCreated(t *testing.T); TestInit_AgentsPointerAppended(t *testing.T); TestInit_AgentsPointerIdempotent(t *testing.T); TestInit_AgentsPointerOff(t *testing.T); TestInit_AgentsPointerBadTarget(t *testing.T); TestInit_AgentsPointerDeterministic(t *testing.T)
S: 幂等判据必须靠标记行而非内容比对，否则重复 init 会产生 diff 提交循环 @agentsMarker
S: 追加时原文件字节必须逐字节保留在前，任何改写都是不可逆破坏 @agentsPointer

## internal/cmd/build.go da9faaa4c526
F: 实现 `idx build` 全量重建索引命令，丢弃旧条目并原子写入 INDEX.md。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
S: 状态目录必须显式排除，否则写状态会改变清单造成自漂移 @stateDirPrefix
S: dirFilter 与 cachedWalk 剪枝必须一致，否则清单与条目描述不同批文件 @dirFilter

## internal/cmd/build_test.go 571f7942dff8
F: 验证 dir 与 git 两种 backend 下 build/status/read/verify 全链路行为的测试文件。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: TestDirBuildStatusReadLoop(t *testing.T); TestDirCopyKeepsIdentity(t *testing.T); TestDirStateDirDoesNotSelfDrift(t *testing.T); TestDirEditMakesItStale(t *testing.T); TestDirMissingAndOrphan(t *testing.T); TestDirBuildIsIdempotent(t *testing.T); TestDirBuildRevFlagRejected(t *testing.T); TestBuildRefusesEmptyCoverage(t *testing.T); TestGitBuildLoop(t *testing.T); TestGitBuildIndexesCommitNotWorktree(t *testing.T)

## internal/cmd/cache.go bb5b407dbf71
F: 实现 idx cache gc/stat 子命令，统计并清理内容寻址缓存中的垃圾条目。
R: internal/localcfg/localcfg.go, internal/localcfg/localcfg_test.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
S: gc 判据必须与 Cache.Get 完全一致，否则会误删可命中项或留下死文件 @junkCacheFile

## internal/cmd/cache_test.go 39271ea43e67
F: 验证 idx cache 子命令的 stat 与 gc 行为，覆盖只读性、清理判据与用法错误。
R: [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: TestCacheStat_数字来自手算(t *testing.T); TestCacheStat_不创建不存在的目录(t *testing.T); TestCacheGC_只删损坏与非法键(t *testing.T); TestCacheGC_不碰stat缓存(t *testing.T); TestCacheGC_目录不存在(t *testing.T); TestCache_用法错误(t *testing.T)

## internal/cmd/cli.go 70678f64e68b
F: 子命令入口与依赖装配层，解析参数、装配并输出结果。
R: internal/version/version.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: Main(args []string, stdout, stderr io.Writer) int
S: exitGenFail 与 exitNoIndex 同值 3，改动退出码时两者必须保持相等 @exitGenFail
S: Main 的 args 不含程序名，且必须返回 exit code 而非直接 os.Exit @Main

## internal/cmd/cli_test.go 5f96095aa48d
F: 端到端测试夹具与 CLI 集成测试，覆盖 status/read/verify/version 的退出码与输出契约。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: TestStatusExcludedVisibility(t *testing.T); TestStatusExcludedShowsWrongExtTop(t *testing.T); TestStatusWhyCountsDigestMissing(t *testing.T); TestReadMissingEntryGetsPlaceholder(t *testing.T); TestReadOrphanEntry(t *testing.T); TestReadExcludedPathExplainsWhy(t *testing.T); TestReadExcludedExtNamesTheSuffix(t *testing.T); TestStatusJSONExitCodeParity(t *testing.T); TestStatusWorktreeCacheNeverChangesConclusion(t *testing.T); TestVerifyPassesWarningWhenUnverifiable(t *testing.T); TestStatusClean(t *testing.T); TestVerdictLineNamesTheBuildPoint(t *testing.T)…（另有 17 个声明，见源文件）

## internal/cmd/config.go 9f07f6e6fb41
F: 读取本机配置并装配模型层，决定走生成器还是降级骨架索引路径。
R: internal/localcfg/localcfg.go, internal/localcfg/localcfg_test.go, internal/modelfile/cache.go, internal/modelfile/cache_test.go, internal/modelfile/client.go, internal/modelfile/client_test.go, internal/modelfile/config.go, internal/modelfile/edge_test.go, internal/modelfile/generator.go, internal/modelfile/generator_test.go, internal/modelfile/modelfile.go, internal/modelfile/prompt.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
S: 降级判据是「无 [model] 段且 api_key_env 环境变量为空」，两者任一成立即视为已配置 @configured

## internal/cmd/generate.go eafeb05c299b
F: 把单个源文件变成索引条目，统一 sync 与 build 的生成流水线。
R: internal/entry/contract_test.go, internal/entry/gate.go, internal/entry/gate_test.go, internal/entry/keep_test.go, internal/entry/parse.go, internal/entry/parse_test.go, internal/entry/upgrade.go, internal/entry/upgrade_test.go, internal/entry/width.go, internal/entry/width_test.go, internal/extract/classify.go, internal/extract/classify_test.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: noRewrite.Rewrite(context.Context, entry.Input, []string) (entry.Draft, error); genRewriter.Rewrite(ctx context.Context, in entry.Input, failures []string) (entry.Draft, error)

## internal/cmd/init.go 864493ca8f98
F: 实现 idx init：写项目配置、维护 AGENTS.md 指针，可选装卸 git pre-commit 钩子。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
S: 钩子内必须写 idx 自身绝对路径且不解析软链，否则升级后钩子失效 @installHook
S: 钩子内写死 idx 绝对路径且不解析软链，否则升级后钩子指向已删文件 @installHook

## internal/cmd/init_test.go 24f972ec41a4
F: 测试 idx init 写配置与装钩子的行为
R: [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: TestInit_WritesIDXTolm(t *testing.T); TestInit_ExistingConfigUntouched(t *testing.T); TestInit_NoCommitProduced(t *testing.T); TestInit_HookInstalled(t *testing.T); TestInit_Hook_缺失或不可执行时放行(t *testing.T); TestInit_Hook_不依赖PATH(t *testing.T); TestShellQuote(t *testing.T); TestInit_HookIdempotent(t *testing.T); TestInit_HookRefusesForeignHook(t *testing.T); TestInit_HookOff(t *testing.T); TestInit_HookOnNonGitIsExit2(t *testing.T); TestInit_ConflictingHookFlags(t *testing.T); TestInit_WorktreeHookLandsInGitDir(t *testing.T); TestInitAndRepos_Dispatched(t *testing.T)
S: 钩子必须落在 git 给出的 common-dir 路径，per-worktree git-dir 下的钩子不会被执行 @hookScriptFor
S: 钩子须写死 os.Executable() 绝对路径，裸调 idx 在剥离 PATH 时 exit 127 会永久挡住提交 @hookScriptFor

## internal/cmd/json.go 6ba68cd018b9
F: 组装 `idx status --json` 的 JSON 信封与 data 字段，复用文本模式同源统计。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, [[cmd/idx/main.go]], [[docs/plan/M2-端到端演练.py]], [[docs/plan/M2.5-端到端演练.py]], [[docs/research/proto/analyze.py]], [[docs/research/proto/analyze2.py]], [[docs/research/proto/bench.py]], [[docs/research/proto/bench_cloud.py]], [[docs/research/proto/bench_p01.py]], [[docs/research/proto/determinism.py]], [[docs/research/proto/dirsrc.py]], [[docs/research/proto/flen_sweep.py]], [[docs/research/proto/idx.py]], [[docs/research/proto/keepfix.py]], [[docs/research/proto/keepfix2.py]], [[docs/research/proto/real_scan.py]], [[docs/research/proto/replay_p01.py]], [[docs/research/proto/verify_fix.py]], [[internal/extract/testdata/auth/client.py]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
S: 前置门不过的五种状态须给 data，命令级失败才给 data:null @statusDataFor

## internal/cmd/json_test.go dde8a577e0bf
F: 校验 status --json 的冻结 schema 与退出码。
R: [[cmd/idx/main.go]], [[internal/mcpserver/call.go]], [[internal/mcpserver/fixture_test.go]], [[internal/mcpserver/tools_test.go]]
A: TestStatusJSONClean(t *testing.T); TestStatusJSONStale(t *testing.T); TestStatusJSONOverdue(t *testing.T); TestStatusJSONNotIndexed(t *testing.T); TestStatusJSONCorruptMarker(t *testing.T); TestStatusJSONUnverifiable(t *testing.T); TestStatusJSONIgnoresWhyAndExcluded(t *testing.T); TestStatusJSONWorktreeSameSchema(t *testing.T); TestStatusJSONCountsMatchTextMode(t *testing.T); TestStatusJSONUnreadableStateFile(t *testing.T); TestStatusJSONGoldenClean(t *testing.T); TestStatusJSONWrongExtTopMatchesText(t *testing.T); TestStatusJSONGoldenStale(t *testing.T)…（另有 6 个声明，见源文件）
S: 文本与 JSON 的计数必须同源，禁止两处各算一遍 @TestStatusJSONCountsMatchTextMode

## internal/cmd/perf_test.go 0f3456509cdc
F: 无 VCS 目录与 file:// clone 仓库上 status 冷热路径的性能验收测试，含夹具构造与独立 cov 指纹校验。
A: TestDirStatusPerformance(t *testing.T); TestStatusPerformanceOnClonedRepo(t *testing.T)
S: 性能夹具必须钉住 IDX_CONFIG_DIR，否则会读开发者真实配置并对数千文件发请求 @TestDirStatusPerformance
S: 冷路径测量前须删掉 .idx 缓存，否则量到的是页缓存而非无缓存路径 @TestDirStatusPerformance

## internal/cmd/project.go bbefe1a33d00
F: 装配项目根、数据源、覆盖规则与索引，供各命令复用。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go
S: 标记损坏不得退化成"无标记"，否则漂移检测静默失效 @markerErr

## internal/cmd/read.go 86a680addbbb
F: 实现 idx read 命令：逐路径判定新鲜度并原样输出索引条目字节。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/source/source.go, internal/statcache/integration_test.go, internal/statcache/statcache.go
S: 明细行顺序必须等于命令行参数顺序，不能按索引顺序 @classifyRequested

## internal/cmd/relation.go cf6a0b9c9db4
F: 把导入集合解析成 R 字段的正向引用与反向引用，纯函数、结果稳定可复现。
R: internal/extract/classify.go, internal/extract/classify_test.go, internal/extract/decl.go, internal/extract/decl_a.go, internal/extract/decl_b.go, internal/extract/decl_other_test.go, internal/extract/decl_sample_test.go, internal/extract/edge_test.go, internal/extract/imports.go, internal/extract/imports_test.go, internal/extract/lang.go, internal/extract/lang_test.go
S: 点号命名空间必须按路径后缀匹配，前缀匹配会全部落空 @resolveDotted
S: Go 分支须在相对导入之前返回，否则源码里的 "./x" 会被误解析 @resolve

## internal/cmd/relation_test.go d4a493a9d3f0
F: relation_test.go 验证关系解析、计划分类与二进制检测等核心逻辑。
R: internal/extract/classify.go, internal/extract/classify_test.go, internal/extract/decl.go, internal/extract/decl_a.go, internal/extract/decl_b.go, internal/extract/decl_other_test.go, internal/extract/decl_sample_test.go, internal/extract/edge_test.go, internal/extract/imports.go, internal/extract/imports_test.go, internal/extract/lang.go, internal/extract/lang_test.go
A: TestRelation_Go模块内导入解析到目录下全部文件(t *testing.T); TestRelation_Go标准库与外部包落空(t *testing.T); TestRelation_无goMod时Go导入一律落空(t *testing.T); TestRelation_TS相对导入按字面路径命中(t *testing.T); TestRelation_Java点号命名空间映射到同名文件(t *testing.T); TestRelation_自引用被排除(t *testing.T); TestRelation_截断到上限且稳定(t *testing.T); TestRelation_merge与parse往返(t *testing.T); TestRelation_readGoModule(t *testing.T); TestPlanFor_C0到C4的动作表(t *testing.T); TestIsBinary_只看头8KB(t *testing.T)
S: 二进制检测只看头 8KB 窗口，窗口外 NUL 不触发 @binarySniffBytes

## internal/cmd/repos.go 99230159c580
F: 实现 idx repos 命令，对配置中每个仓库输出一行确定性状态并汇总退出码。
R: internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/localcfg/localcfg.go, internal/localcfg/localcfg_test.go, internal/source/source.go
S: 状态词是 G4 冻结的外部契约，改动会破坏 E2E 与 CI 断言 @repoClean

## internal/cmd/repos_test.go 1848653ef436
F: 验证 idx repos 命令的输出格式与退出码。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go
A: TestRepos_CleanDriftAndMissing(t *testing.T); TestRepos_ExitCodePrecedence(t *testing.T); TestRepos_NoConfig(t *testing.T); TestRepos_ConfigErrorIsExit2(t *testing.T); TestRepos_SubprocessBudget(t *testing.T); TestRepos_DirBackendHasNoSubprocess(t *testing.T); TestRepos_NameFallsBackToBaseName(t *testing.T); TestRepos_TildeExpanded(t *testing.T)

## internal/cmd/status.go 027562b01e44
F: 实现 idx status 命令：前置门校验后做漂移集合运算，输出文本或 JSON 报告。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go

## internal/cmd/status_state_test.go 28414a960fe5
F: 验证 status --why 明细输出与状态文件损坏时的降级行为
A: TestStatusWhyGateBreakdownAndIntegrity(t *testing.T); TestStatusWhyRetiredTruncatedAndUncertain(t *testing.T); TestStatusWhyBrokenStateFiles(t *testing.T); TestStatusWhyNoStateFiles(t *testing.T); TestStatusWhyOnlyRetiredBroken(t *testing.T)
S: 损坏状态文件时 GATE 格须为 ? 而非 0，不可当没问题 @TestStatusWhyBrokenStateFiles

## internal/cmd/svn_test.go e18b03296be2
F: svn backend 与 CLI 接线的端到端测试，用真实 svn 工作副本钉住 src_id、L1/L2 口径与 --rev 拒绝。
A: TestSVNBackend_CLI全链路(t *testing.T); TestSVNBackend_覆盖集合只含受版本控制的文件(t *testing.T)

## internal/cmd/sync.go 7e5e1591d1d9
F: 实现 idx sync 增量索引：以 INDEX.md 标记为基线，只重做变化文件并写出带正文的条目。
R: internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/extract/classify.go, internal/extract/classify_test.go, internal/extract/decl.go, internal/extract/decl_a.go, internal/extract/decl_b.go, internal/extract/decl_other_test.go, internal/extract/decl_sample_test.go, internal/extract/edge_test.go, internal/extract/imports.go

## internal/cmd/sync_test.go 9c3236722649
F: 为 sync 与 build 命令提供端到端测试夹具与用例。
R: internal/localcfg/localcfg.go, internal/localcfg/localcfg_test.go
A: TestSync_Build产完整条目且增量只动漂移文件(t *testing.T); TestSync_缓存命中不发请求(t *testing.T); TestSync_闸门丢弃单条S不影响标记(t *testing.T); TestSync_整文件失败时一个字节都不写(t *testing.T); TestBuild_未配置模型时写骨架条目(t *testing.T); TestSync_All在OVERDUE下可用(t *testing.T); TestSync_Rev把标记指向指定提交(t *testing.T); TestSync_删除文件会移除条目(t *testing.T); TestSync_二进制文件只写摘要不生成正文(t *testing.T); TestSync_固定预算重写的输入含旧F(t *testing.T); TestSync_DirBackend全链路(t *testing.T); TestSync_无INDEX时提示先build(t *testing.T); TestModelStats_重写也要计数(t *testing.T); TestBuild_配置类失败要给可操作指引(t *testing.T)

## internal/cmd/verify.go dfd0334e6dd4
F: 实现 idx verify 提交门禁，用覆盖谓词判定索引是否覆盖到 HEAD，并支持 --deep 逐条检查不变量。
R: internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/extract/classify.go, internal/extract/classify_test.go, internal/extract/decl.go, internal/extract/decl_a.go, internal/extract/decl_b.go, internal/extract/decl_other_test.go, internal/extract/decl_sample_test.go, internal/extract/edge_test.go, internal/extract/imports.go
S: --deep 的 exit code 只按可机械断言的 I1/I2/I3 算，六条运行间性质恒 UNVERIFIABLE 不参与 @deepExit
S: checkI1 刻意不用 snapshotCoverage，因 cachedWalk 会写 stat.tsv，--deep 必须零副作用 @checkI1

## internal/cmd/verify_deep_test.go 8c4092c6943c
F: `idx verify --deep` 的端到端测试，钉住 G10 裁决与三种硬判据。
R: internal/extract/classify.go, internal/extract/classify_test.go, internal/extract/decl.go, internal/extract/decl_a.go, internal/extract/decl_b.go, internal/extract/decl_other_test.go, internal/extract/decl_sample_test.go, internal/extract/edge_test.go, internal/extract/imports.go, internal/extract/imports_test.go, internal/extract/lang.go, internal/extract/lang_test.go
A: TestVerifyDeepCleanRepoExitsZero(t *testing.T); TestVerifyDeepCorruptAFailsWithExitOne(t *testing.T); TestVerifyDeepMissingStateFilesReportsI3Unverifiable(t *testing.T); TestVerifyDeepQuietSuppressesOutput(t *testing.T); TestVerifyDeepKeepsGateSemanticsWhenNotIndexed(t *testing.T); TestVerifyDeepWritesNothing(t *testing.T); TestVerifyDeepSkeletonEntryIsUnverifiable(t *testing.T); TestVerifyDeepReportsI2Violation(t *testing.T); TestVerifyDeepSkipsOrphanEntries(t *testing.T); TestVerifyDeepEmptyIndexIsUnverifiable(t *testing.T)…（另有 4 个声明，见源文件）
S: 空条目区或读不出内容须 UNVERIFIABLE，不许真空 PASS @TestVerifyDeepEmptyIndexIsUnverifiable

## internal/cmd/walk.go 6d04c25adccc
F: 遍历工作区求覆盖集合与摘要，为 dir 与 git 两条消费者提供缓存遍历结果。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, internal/drift/classify_test.go, internal/drift/drift.go, internal/drift/precheck_test.go, internal/source/source.go, internal/statcache/integration_test.go, internal/statcache/statcache.go
S: 缓存只用于证伪，查不到基线仅致不命中，绝不能据此判定未变 @Unchanged
S: 非普通文件必须报错而非静默跳过，读 FIFO 会永久阻塞 @WalkDir

## internal/coverage/classify.go 73b4d16ed694
F: 结构层排除分类：按 D5 优先级判定每个候选文件是否覆盖，并归入四桶统计。
R: internal/source/source.go, [[internal/cmd/cli_test.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/cmd/walk.go]], [[internal/extract/lang_test.go]]
A: Reason string; ReasonPath Reason = "路径排除"; ReasonMinified Reason = "压缩产物"; ReasonExt Reason = "后缀非白名单"; ReasonSize Reason = "超过体积上限"; Exclusion struct; ExtCount struct; Excluded struct; Excluded.Total() int; Rules.Classify(f source.FileMeta) (covered bool, ex *Exclusion); Rules.Evaluate(files []source.FileMeta) (covered []string, excluded Excluded); Rules.MatchDir(relDir string) string; ExtOf(rel string) string

## internal/coverage/classify_test.go aecb461ff2ec
F: 覆盖分类规则的回归测试，钉住目录匹配、四桶互斥与预设默认关闭等语义。
R: internal/source/source.go, [[internal/cmd/cli_test.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/cmd/walk.go]], [[internal/extract/lang_test.go]]
A: TestClassify_DirRuleMatchesAnywhere(t *testing.T); TestClassify_StructuralRules(t *testing.T); TestClassify_UnknownSizeNotJudgedBySize(t *testing.T); TestClassify_SizeLimitIsInclusive(t *testing.T); TestClassify_GlobUsesBaseNameNotFullPath(t *testing.T); TestClassify_ZeroValueRules(t *testing.T); TestEvaluate_BucketInvariant(t *testing.T); TestEvaluate_WrongExtTop(t *testing.T); TestEvaluate_Sorted(t *testing.T); TestEvaluate_DeduplicatesInput(t *testing.T); TestEvaluate_PresetVendorLibs(t *testing.T); TestDefaultRules_NoFalsePositiveOnRealProjectPaths(t *testing.T)…（另有 3 个声明，见源文件）

## internal/coverage/fingerprint_test.go c1997d7c88fd
F: 用独立规格字面量钉住内置默认规则集与指纹，防止规范化规则被无意改动。
R: [[internal/cmd/cli_test.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/cmd/walk.go]], [[internal/extract/lang_test.go]]
A: TestDefaultRules_MatchesSpecLineByLine(t *testing.T); TestFingerprint_MatchesSpecLiteral(t *testing.T); TestFingerprint_OrderAndDuplicateInsensitive(t *testing.T); TestFingerprint_ChangesWithEachDimension(t *testing.T); TestFingerprint_NeverPhysicalPath(t *testing.T); TestValidate(t *testing.T); TestValidate_NamesLegalForms(t *testing.T); TestFingerprintStable(t *testing.T)
S: 指纹有意变更时须同步更新 specFingerprint 与行数/后缀/排除计数 @TestFingerprintStable

## internal/coverage/rules.go 1ad1f890d860
F: 纯函数层，判定索引覆盖集合与排除原因，并算规则指纹。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[internal/cmd/cli_test.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/cmd/walk.go]], [[internal/extract/lang_test.go]]
A: StateDirRule = "<state-dir>/"; DefaultMaxFileBytes int64 = 256 * 1024; Rules struct; DefaultRules() Rules; Rules.Fingerprint() string; Rules.Validate() error
S: 改 defaultExtensions 即改规格，旧索引全部判 OVERDUE @defaultExtensions
S: 根锚定排除不进 Exclude 但必须参与 cov 指纹 @rootExclude

## internal/coverage/toml.go e589d6598ff9
F: 解析项目根目录 .idx.toml 覆盖规则，做领域校验并叠加到内置默认。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[internal/cmd/cli_test.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/cmd/walk.go]], [[internal/extract/lang_test.go]]
A: ConfigFileName = ".idx.toml"; LoadRules(root string) (Rules, error)

## internal/coverage/toml_test.go 908212d5b063
F: 校验 .idx.toml 加载规则，钉住默认值、替换与追加语义及报错行号。
R: internal/tomlx/tomlx.go, internal/tomlx/tomlx_test.go, [[internal/cmd/cli_test.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/cmd/walk.go]], [[internal/extract/lang_test.go]]
A: TestLoadRules_NoFileUsesBuiltinDefaults(t *testing.T); TestLoadRules_SpecExample(t *testing.T); TestLoadRules_WhitelistReplacesNotAppends(t *testing.T); TestLoadRules_ExcludeAppends(t *testing.T); TestLoadRules_OmittedKeysKeepDefaults(t *testing.T); TestLoadRules_NormalizesExtensions(t *testing.T); TestLoadRules_PresetForms(t *testing.T); TestLoadRules_CommentsAndEmptyFile(t *testing.T); TestLoadRules_UnreadableFileIsError(t *testing.T); TestLoadRules_SyntaxErrors(t *testing.T); TestLoadRules_ValueErrors(t *testing.T); TestLoadRules_MultiLineArrayLineNumbers(t *testing.T)…（另有 2 个声明，见源文件）

## internal/doccheck/doc.go 38825e5970c1
F: 把文档事实钉在代码上的测试包，覆盖包清单与链接等。
S: 每条断言必须同时查正向与反向，只查一侧会漏掉文档瞎写 @doccheck

## internal/doccheck/doccheck_test.go 8728f2e346c1
F: 校验文档与代码一致性的测试集。
A: Test包清单与文档一致(t *testing.T); Test命令面与文档一致(t *testing.T); Test配置键与文档一致(t *testing.T); Test退出码与PRD一致(t *testing.T); TestMCP工具描述与冻结文档一致(t *testing.T); Test数字事实源存在且门槛一致(t *testing.T); Test文档相对链接可解析(t *testing.T)
S: 退出码契约必须独立于代码手写，不能从 cli.go 推导 @exitCodeContract

## internal/drift/classify_test.go 01a8287c471d
F: 用规格文本手写期望值，钉死 Classify 的七条判定规则、空切片口径与 Drifted 语义。
R: [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos.go]], [[internal/cmd/status.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/walk.go]]
A: TestClassify_七条判定规则(t *testing.T); TestClassify_空输入输出必须非nil(t *testing.T); TestClassify_签名里没有前置门字段(t *testing.T); TestClassify_DigestMissing必是Stale子集(t *testing.T); TestReport_Drifted只由Stale决定(t *testing.T); TestStatus常量取值(t *testing.T)

## internal/drift/drift.go 97dbf513e7ea
F: 纯函数漂移判定包，做标记自洽性前置门与集合内漂移分类，零 IO。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos.go]], [[internal/cmd/status.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/walk.go]]
A: Status string; Clean Status = "CLEAN"; Stale Status = "STALE"; Unverifiable Status = "UNVERIFIABLE"; Overdue Status = "OVERDUE"; Breach int; BreachNone Breach = iota; BreachNotIndexed; BreachCorrupt; BreachBackendMismatch; BreachOverdue; BreachUnverifiable; Verdict struct; PrecheckInput struct; Precheck(in PrecheckInput) Verdict; Input struct; Report struct; Classify(in Input) Report; Report.Drifted() bool
S: 标记或当前配置的 model/prompt 为空时不参与判定，空不等于变更 @changedModelField

## internal/drift/precheck_test.go 5e18db180299
F: 逐字节钉住 Precheck 六条门禁文案、判定优先级与 stdout/stderr 分工的规格测试。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/read.go]], [[internal/cmd/repos.go]], [[internal/cmd/status.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/walk.go]]
A: TestPrecheck_六条文案逐字节(t *testing.T); TestPrecheck_stdout与stderr分工(t *testing.T); TestPrecheck_文案用全角括号与半角竖线(t *testing.T); TestBreach常量互异(t *testing.T)

## internal/entry/contract_test.go 6b29e63f7a69
F: 编译期钉住 entry 包冻结签名与结构体字段，防远端漂移。
R: [[internal/cmd/generate.go]]
A: TestFrozenStructFields(t *testing.T); TestErrFNoCJKIsSentinel(t *testing.T); TestFrozenGateNames(t *testing.T)

## internal/entry/gate.go a0735e8fdfc0
F: 实现锚点闸门 G1/G2 与主类型识别，供生成与保留共用同一判据。
R: [[internal/cmd/generate.go]]
A: SItem struct; Item struct; Veto struct; IdentifierRe = `^[A-Za-z_][A-Za-z0-9_]*$`; SourceHas(src []byte, anchor string) bool; CheckAnchor(src []byte, anchor, mainType string) (Veto, bool); Keep(src []byte, path, anchor string) bool; SplitSLine(line string) (text, anchor string); MainType(src []byte, path string) string
S: SplitSLine 不得剥离锚点语法后缀，否则 §6 反例拦不住 @SplitSLine

## internal/entry/gate_test.go 95fc17d24eff
F: 钉住 ARCHITECTURE §6 三条机械闸门与冻结签名的回归测试。
R: [[internal/cmd/generate.go]]
A: TestG1_AnchorMustExist(t *testing.T); TestG2_AnchorShape(t *testing.T); TestGateOrder_G1BeforeG2(t *testing.T); TestG2_AnchorTooCommon(t *testing.T); TestG2_AnchorIsMainType(t *testing.T); TestG1_TakesPrecedenceOverG2(t *testing.T); TestCheckAnchor_VetoCarriesBareAnchor(t *testing.T); TestSplitSLine(t *testing.T); TestMainType_SpecTable(t *testing.T); TestMainType_TopLevelMeansNoIndent(t *testing.T); TestTruncateWidth(t *testing.T); TestTruncateWidth_ResultIsValidUTF8Prefix(t *testing.T); TestSplitSLine_Empty(t *testing.T); TestVetoAndItemZeroValues(t *testing.T)…（另有 7 个声明，见源文件）
S: 期望值须与 §6 表格逐字一致，改动实现时不得顺手改测试期望 @TestMainType_SpecTable
S: G1 必须先于 G2 判定，否则 status --why 归因错误 @TestGateOrder_G1BeforeG2

## internal/entry/keep_test.go 616b5bfef319
F: 钉住 Keep 保留判据的语义与边界，并验证 Upgrade 与 Keep 共用同一锚点闸门。
R: [[internal/cmd/generate.go]]
A: TestKeep_Matrix(t *testing.T); TestKeep_SharesCheckAnchorWithUpgrade(t *testing.T); TestKeep_AnchorEmptyIsNotAKeepQuestion(t *testing.T); TestKeep_DoesNotMutateSource(t *testing.T)

## internal/entry/parse.go 94ca41d7858f
F: 解析模型两段式输出，提取职责与约束，F 缺失即整文件失败。
R: [[internal/cmd/generate.go]]
A: Draft struct; Parse(text string) (Draft, error)
S: 多行 F 须按序空格拼接，缺 S 段等同 S: NONE 而非失败 @Parse
S: 列表前缀只剥一层，`-- F:` 不认，避免误认解释文字 @Parse

## internal/entry/parse_test.go 0f734457df09
F: 钉住 Parse 的冻结语义，防止实现漂移。
R: [[internal/cmd/generate.go]]
A: TestParse_SpecFormat(t *testing.T); TestParse_SNoneCaseInsensitive(t *testing.T); TestParse_IgnoresFencesAndProse(t *testing.T); TestParse_ListPrefixes(t *testing.T); TestParse_MissingF(t *testing.T); TestParse_FWithoutS(t *testing.T); TestParse_OnlyLeadingColon(t *testing.T); TestParse_CRLF(t *testing.T); TestParse_DuplicateFLines(t *testing.T); TestParse_ErrorsAreNonNilAndDescriptive(t *testing.T)
S: 多行 F 行按空格拼接而非丢弃，此读法规格未定义 @TestParse_DuplicateFLines
S: 缺 S 段视为空列表而非整文件失败，此读法规格未明说 @TestParse_FWithoutS

## internal/entry/upgrade.go 051ef9f94c62
F: 升级流程的闸门编排器：跑 F/S 格式约束与 G1/G2 锚点校验，产出可写入条目。
R: [[internal/cmd/generate.go]]
A: Input struct; Rewriter interface; Upgrade(ctx context.Context, rw Rewriter, in Input) (Item, []Veto, error)
S: 去重键须用含锚点的渲染行而非裸文本，否则同文本不同锚点会破坏 --all 幂等 @placeDraftS
S: 去重键须为含锚点的渲染行且含被丢弃项，否则 --all 幂等性失效 @placeDraftS

## internal/entry/upgrade_test.go d32cd6151a26
F: 钉住 Upgrade 的闸门与升级语义，覆盖 F 长度上限、S 条数与长度、锚点校验、Retained 合并去重及幂等性。
R: [[internal/cmd/generate.go]]
A: stubRewriter.Rewrite(_ context.Context, in Input, failures []string) (Draft, error); TestF_LengthBudget(t *testing.T); TestF_TruncationIsValidPrefix(t *testing.T); TestF_TruncationAtClauseThroughUpgrade(t *testing.T); TestG3_ThreeStepUpgrade(t *testing.T); TestG3_RewriteFeedbackNonEmpty(t *testing.T); TestUpgrade_S4Count(t *testing.T); TestUpgrade_S3Length(t *testing.T); TestUpgrade_Retained(t *testing.T); TestUpgrade_RetainedUncertainStaysUncertain(t *testing.T); TestUpgrade_GatesApplyToModelS(t *testing.T); TestUpgrade_G2c_ExactMatchOnly(t *testing.T)…（另有 16 个声明，见源文件）

## internal/entry/width.go 53ff884c8146
F: 按显示宽度判定与截断条目文本，供长度预算与闸门使用。
R: [[internal/cmd/generate.go]]
A: Width(s string) int
S: U+FF61–U+FF9F 半角片假名区夹在全角区块内，必须排除，否则半角标点被误算为 2 @isWide
S: 半角片假名区 U+FF61–U+FF9F 夹在全角区块中，整段按 ≥U+FF00 判宽会误算 @isWide

## internal/entry/width_test.go 9c6e1ae30d16
F: 钉住显示宽度判据（CJK/全角=2、其余=1）与子句边界截断规则的测试。
R: [[internal/cmd/generate.go]]
A: TestWidth_HandComputed(t *testing.T); TestWidth_HalfwidthPunctIsOne(t *testing.T); TestWidth_LengthBudgetIsDisplayWidthNotRuneCount(t *testing.T); TestWidth_Additive(t *testing.T); TestTruncateAtClause(t *testing.T)
S: 半角片假名区 FF61–FF9F 夹在全角标点中，不能按 ≥U+FF00 一律算 2 @TestWidth_HalfwidthPunctIsOne
S: 长度预算按显示宽度而非 rune 数判定，两者必须可区分 @TestWidth_LengthBudgetIsDisplayWidthNotRuneCount

## internal/extract/classify.go 809eeb2912ba
F: 按 D25 顺序把一次内容变更判定为 C1–C4 分类，C0 交由调用方处理。
R: [[internal/cmd/generate.go]], [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: Class int; C1 Class = iota; C2; C3; C4; Class.String() string; Classify(oldSrc, newSrc []byte, lang Lang, status byte) Class
S: 状态位 A/D/R 或 oldSrc 为空时直接返回 C4，不校验状态位与内容是否一致 @status
S: 任一侧声明抽取 uncertain 时必须在集合比较前降级为 C4 @uncertain

## internal/extract/classify_test.go bafcc5f69adb
F: 为 Classify 五分类与 D25 优先级提供表驱动测试，钉死各语言分类边界与保守降级行为。
R: [[internal/cmd/generate.go]], [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: TestClassify_D25顺序(t *testing.T); TestClassify_判不准一律C4(t *testing.T); TestClassify_稳定(t *testing.T); TestClass_String(t *testing.T)

## internal/extract/decl.go c9db81c451f2
F: 从源码抽取导出声明，生成 A 契约字段并做预算截断。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: Exported(src []byte, lang Lang) []string; Contract(src []byte, lang Lang) string
S: 截断必须按声明边界且标注剩余条数，否则 I1 校验会对超长 A 全报 FAIL @trimContract

## internal/extract/decl_a.go c739b524b15e
F: 用行级正则抽取 Go/Python/TS/JS 的公开声明，产出 A 的签名形态。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
S: 组声明块内成员须按花括号深度 0 判定，否则 struct 字段会被误抄成假导出 @goGroupDecls
S: 方法签名须保留接收者类型，否则方法迁移会被误判为 C1 而非 C2 @goFuncDecl

## internal/extract/decl_b.go e03cf02ffcc8
F: 为 Java/C#/Kotlin/Swift/Rust/Ruby/C/C++ 抽取导出声明，按各语言可见性规则过滤。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
S: C# 的 internal 视为导出，因索引读者是同程序集 agent @isCSharpDecl

## internal/extract/decl_other_test.go 61fdfddc265b
F: 覆盖 Kotlin/Rust/Ruby/C/C++/JS 等非 Go 语言导出声明的抽取测试与边界用例。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: TestExported_其余语言(t *testing.T); TestExported_LangOther为空(t *testing.T); TestExported_边界(t *testing.T); TestExported_其余语言稳定(t *testing.T)

## internal/extract/decl_sample_test.go f35b1c582deb
F: 用五语言真实样料手算断言 Exported/Contract 的导出集合、顺序与体积预算。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: TestExported_五语言真实样料(t *testing.T); TestContract_形态(t *testing.T); TestExported_稳定且有序去重(t *testing.T); TestContract_预算(t *testing.T); TestContract_未超预算时一个字节都不动(t *testing.T)
S: 截断必须停在声明边界 `; ` 上，不得切开单条声明 @maxContractRunes

## internal/extract/edge_test.go 0d1ed25a3a6c
F: 验证 Go/C#/TS 导出声明抽取与 Normalize 字符串边界处理的测试集。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: TestExported_Go成组声明(t *testing.T); TestExported_Go接收者(t *testing.T); TestExported_CSharp(t *testing.T); TestExported_TS修饰符(t *testing.T); TestNormalize_字符串边界(t *testing.T); TestClassify_畸形声明降级C4(t *testing.T); TestNormalize_LangOther保留结构(t *testing.T); TestExported_跨行字符串里没有声明(t *testing.T)

## internal/extract/imports.go 387e810686a9
F: 把各语言导入声明抽成排序去重的规范化集合，供 C3 判定与 R 正向使用。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/sync.go]], [[internal/cmd/verify.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: Imports(src []byte, lang Lang) []string
S: 静态导入非通配形态须去掉末段成员，依赖是类而非成员 @collectJavaImports

## internal/extract/imports_test.go 4d13b778fb72
F: 验证 Imports 对各语言导入语法的提取结果，覆盖去重、排序与注释字符串误报。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: TestImports_Go(t *testing.T); TestImports_Python(t *testing.T); TestImports_TS(t *testing.T); TestImports_Java(t *testing.T); TestImports_其他语言(t *testing.T); TestImports_注释与字符串不误报(t *testing.T); TestImports_LangOther为空(t *testing.T); TestImports_稳定且有序(t *testing.T)
S: 静态导入依赖落在类上、按需导入去掉通配符，勿按字面截取 @TestImports_Java

## internal/extract/lang.go 5ee760ed0569
F: 按扩展名判定源码语言，供抽取器选择对应语法规则。
R: [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: Lang string; LangGo Lang = "go"; LangSwift Lang = "swift"; LangPython Lang = "python"; LangTS Lang = "typescript"; LangJS Lang = "javascript"; LangJava Lang = "java"; LangKotlin Lang = "kotlin"; LangRust Lang = "rust"; LangRuby Lang = "ruby"; LangC Lang = "c"; LangCPP Lang = "cpp"; LangCSharp Lang = "csharp"; LangOther Lang = "other"; Detect(filePath string) Lang
S: 后缀白名单须与 coverage 的 Rules.Extensions 同口径，否则代码文件 A/R 恒为空 @langByExt
S: 后缀判定须大小写不敏感，否则同一文件跨平台产出不同 A/R @Detect

## internal/extract/lang_test.go b25174102efb
F: 校验 Detect 后缀判定与 Lang 字面量，并守住覆盖白名单对齐。
R: internal/coverage/classify.go, internal/coverage/classify_test.go, internal/coverage/fingerprint_test.go, internal/coverage/rules.go, internal/coverage/toml.go, internal/coverage/toml_test.go, [[internal/cmd/relation.go]], [[internal/cmd/relation_test.go]], [[internal/cmd/verify_deep_test.go]], [[internal/invariant/invariant.go]], [[internal/invariant/invariant_test.go]]
A: TestDetect_后缀判定(t *testing.T); TestDetect_无声明与未知后缀(t *testing.T); TestDetect_大小写不敏感(t *testing.T); TestLang_字面量(t *testing.T); TestDetect_与覆盖白名单对齐(t *testing.T)

## internal/extract/lex.go 633ebbc0cd3e
F: 把源码转为可正则扫描的文本，字符串感知地剥离注释，保留行结构。
S: 跨行字符串内容置空仅用于按行扫描的声明/导入识别，不可用于 Normalize @codeScoped
S: 单行引号行尾未闭合须判为非字符串，否则会吞掉后续多行 @matchString

## internal/extract/normalize.go 9c305bf00459
F: 对源码做去注释、去行首尾空白的归一化，供 C0 判据比较。
A: Normalize(src []byte, lang Lang) string
S: 行内空白不折叠，否则会误改字符串字面量内容造出假 C0 @Normalize
S: LangOther 只去行尾空白，保留空行与行首缩进 @LangOther

## internal/extract/normalize_test.go 90394f3847b6
F: 验证 Normalize 对各语言注释与字符串的归一化行为，覆盖 C0 判据正反例、稳定性与边界。
A: TestNormalize_字面量(t *testing.T); TestNormalize_C0判据_仅注释与空白变化(t *testing.T); TestNormalize_非C0必须不等(t *testing.T); TestNormalize_稳定(t *testing.T); TestNormalize_边界(t *testing.T)

## internal/extract/testdata/app/SampleController.java c7eb6f205cce
F: 样例控制器，演示订单列表查询与删除接口，供提取器测试用。
A: public class SampleController; public static final int MAX_PAGE_SIZE = 100; public SampleController(OrderService service); public List<Order> list(int page, int size); public void delete(String id, boolean force) throws IllegalStateException; protected boolean canDelete(String id)

## internal/extract/testdata/app/SessionManager.swift 93d0b28f3c7d
F: 会话管理器，负责签发与校验会话令牌，并管理会话存储与过期时间。
A: public final class SessionManager; public var ttl: TimeInterval = 900; public init(store: SessionStore); public func issue(userID: String) throws -> Token; public protocol SessionStore; func load(_ id: String) -> Data?; func remove(_ id: String); public struct Token; public let value: String; public let expiresAt: Date; func makeDefaultManager() -> SessionManager
S: issue 生成的 Token 过期时间用当前时间而非 ttl 计算，ttl 实际未被使用 @ttl
S: revoke 为私有方法，外部无法直接调用，只能通过 store 间接移除 @revoke

## internal/extract/testdata/auth/client.py fdd7d84b102c
F: 提供订单数据类与按 id 取单的客户端函数，供提取测试使用。
R: internal/cmd/json.go
A: DEFAULT_TIMEOUT = 30; class Order; def total(self) -> int; def fetch_order(order_id: str, timeout: int = DEFAULT_TIMEOUT) -> Order; async def fetch_all(ids: list[str]) -> list[Order]

## internal/extract/testdata/auth/session.go b10283bb4b4d
F: 提供会话 token 的签发与校验，并定义过期错误与内部吊销逻辑。
A: ErrExpired = errors.New("token expired"); Token struct; Session struct; Issuer struct; Issue(userID string) (Token, error); Issuer.Verify(t string) (Session, error)
S: tokenTTL 固定 15 分钟，签发与校验必须共用同一时钟源 @now
S: revoke 不导出，外部只能通过 Issuer 方法间接失效会话 @revoke

## internal/extract/testdata/web/user_service.ts 4f3c14f9bf97
F: 提供用户查询与列表服务，封装仓库访问并导出工厂函数。
A: export interface User; export type UserID = string; export const MAX_PAGE = 100; export class UserService extends Base implements Service; export default function createUserService(repo: Repo): UserService; export async function listUsers(page = 1): Promise<User[]>

## internal/indexfile/body.go 248016a1c976
F: 条目正文四段的写出与读回，保证写出去能原样读回来。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/cli_test.go]], [[internal/cmd/init.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: Body struct; SLine struct; NewEntryWithBody(path, digest string, b Body) (Entry, error); ParseBody(e Entry) Body

## internal/indexfile/body_test.go 454c6676a8f8
F: 验证条目正文的序列化与解析：逐字节对齐 ARCHITECTURE §4 代码块，覆盖往返、非法输入与锚点形状。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/cli_test.go]], [[internal/cmd/init.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: TestNewEntryWithBody_与ARCHITECTURE_4代码块逐字节一致(t *testing.T); TestNewEntryWithBody_往返逐字段(t *testing.T); TestNewEntryWithBody_全空正文等价于NewEntry(t *testing.T); TestNewEntryWithBody_非法输入_报错且返回零值(t *testing.T); TestNewEntryWithBody_合法锚点边界(t *testing.T); TestNewEntryWithBody_路径变体往返(t *testing.T); TestParseBody_骨架条目_零值Body(t *testing.T); TestParseBody_六种行首与未知行(t *testing.T); TestParseBody_F截断(t *testing.T); TestParseBody_行内内容原样保留(t *testing.T); TestParseBody_重复字段取首个(t *testing.T); TestParseBody_锚点形状判定(t *testing.T); TestParseBody_CRLF行尾(t *testing.T); TestNewEntryWithBody_整份文档往返(t *testing.T)

## internal/indexfile/doc.go fc644c9f2e7f
F: 负责 INDEX.md 写出侧：构造骨架条目与组装整份文档，与解析侧共用形状判据。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/cli_test.go]], [[internal/cmd/init.go]], [[internal/cmd/json.go]], [[internal/cmd/project.go]], [[internal/cmd/repos_test.go]], [[internal/cmd/status.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: NewEntry(path, digest string) (Entry, error); FormatDoc(m Marker, entries []Entry) (string, error)
S: 条目摘要须匹配解析侧 entryDigestRE，否则写出读不回的条目 @entryDigestRE

## internal/indexfile/doc_test.go 97c97d329b36
F: 测试 NewEntry 与 FormatDoc 的构造、序列化与往返契约，期望值均为手算字面量。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/cli_test.go]], [[internal/cmd/init.go]], [[internal/cmd/repos_test.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: TestFormatDoc_往返两条目(t *testing.T); TestFormatDoc_往返零条目(t *testing.T); TestFormatDoc_输出字节精确(t *testing.T); TestFormatDoc_零条目输出字节精确(t *testing.T); TestFormatDoc_保留条目正文原样字节(t *testing.T); TestFormatDoc_幂等连算两次字节相同(t *testing.T); TestFormatDoc_不修改调用方切片(t *testing.T); TestFormatDoc_非法标记_报错且不返回半份文档(t *testing.T); TestNewEntry_合法(t *testing.T); TestNewEntry_非法摘要_报错(t *testing.T); TestNewEntry_与FormatEntries组合可被ParseEntries读回(t *testing.T); TestNewEntry_含空格路径在整份文档里往返(t *testing.T)
S: 期望值必须手抄自 ARCHITECTURE §4 与冻结文档，不得从被测实现反推 @wantMarkerLine

## internal/indexfile/edge_test.go f96793c485ac
F: 验证索引标记解析器对缺字段、未知版本与非法取值的报错行为。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/cli_test.go]], [[internal/cmd/init.go]], [[internal/cmd/repos_test.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: TestParseMarker_缺必填字段_必须报错(t *testing.T); TestParseMarker_版本不认识_必须报错(t *testing.T); TestParseMarker_边界情况(t *testing.T); TestParseMarker_v4_接受三种backend(t *testing.T); TestParseMarker_v4_未知backend必须报错(t *testing.T); TestParseMarker_v2标记必须报错(t *testing.T)

## internal/indexfile/entries.go 152f11c40806
F: 解析与序列化 INDEX.md 条目块，提供路径查找与基线映射。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/cli_test.go]], [[internal/cmd/init.go]], [[internal/cmd/repos_test.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: Entry struct; ParseEntries(text []byte) ([]Entry, error); Entry.HeaderPath() string; FormatEntries(entries []Entry) string; Doc struct; ParseDoc(text []byte) (Doc, error); Doc.Find(path string) (Entry, bool); Doc.Baselines() map[string]string
S: 非法摘要末段仍须留在 HeaderPath 里，否则含空格路径兜底找不回原文 @HeaderPath
S: Baselines 对空 Path 也建键，畸形条目须在 ORPHAN 可见而非被吞 @Baselines

## internal/indexfile/entries_test.go 62855473ab9b
F: 测试 INDEX.md 条目区解析与序列化，钉住摘要拆分、Raw 原样与往返契约。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/init.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: TestParseEntries_条目头解析(t *testing.T); TestParseEntries_块范围与Raw(t *testing.T); TestParseEntries_块内空行保留(t *testing.T); TestParseEntries_头紧跟头(t *testing.T); TestParseEntries_无条目文档(t *testing.T); TestParseEntries_CRLF(t *testing.T); TestFormatEntries_块间空行与末尾换行(t *testing.T); TestFormatEntries_空与单条目(t *testing.T); TestFormatEntries_按字段重建头行(t *testing.T); TestFormatEntries_Raw优先(t *testing.T); TestFormatEntries_往返逐字段相等(t *testing.T); TestFormatEntries_条目区逐字节稳定(t *testing.T); TestFormatEntries_重建条目往返(t *testing.T); TestParseEntries_全字段行原样保留(t *testing.T)…（另有 10 个声明，见源文件）

## internal/indexfile/format_test.go d0055813e2df
F: 测试标记序列化与解析的往返一致性。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/init.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: TestFormatMarker_往返一致(t *testing.T); TestFormatMarker_与规格示例逐字节一致(t *testing.T); TestFormatMarker_空字段被省略(t *testing.T); TestFormatMarker_拒绝写不出断言的标记(t *testing.T); TestFormatMarker_确定性(t *testing.T); TestFormatMarker_不能破坏注释边界(t *testing.T); TestFormatMarker_放进文档仍能解析(t *testing.T)

## internal/indexfile/marker.go 09183c9df894
F: 定义 INDEX.md 头部机器标记的结构、版本语义与解析/序列化，是漂移检测的断言基础。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/init.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: MarkerVersion = 4; Kind string; KindGit Kind = "git"; KindSVN Kind = "svn"; KindDir Kind = "dir"; Marker struct; ParseMarker(doc []byte) (Marker, bool, error); FormatMarker(m Marker) (string, error)
S: 标记正则须容忍畸形 JSON 与行首空白，否则静默退化为无标记 @markerRE
S: 序列化必须走 json.Marshal 的 HTML 转义，防 SrcID 穿出注释 @FormatMarker

## internal/indexfile/marker_test.go 4ca0fba3c3c0
F: 测试 INDEX.md 机器标记的解析，覆盖合法、缺失与损坏三种情况。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/init.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: TestParseMarker_有合法标记_返回全部字段(t *testing.T); TestParseMarker_没有标记_报告不存在且不报错(t *testing.T); TestParseMarker_标记JSON损坏_返回错误(t *testing.T)
S: 标记 JSON 损坏必须返回错误，绝不能静默当作"没有标记" @ParseMarker
S: 无标记是正常状态，ok=false 且 err=nil，调用方据此走全量建索引 @ParseMarker

## internal/indexfile/state.go c798681459aa
F: 负责 rejected.tsv 与 retired.tsv 两个状态文件的追加写入与读回解析。
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/init.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: Rejected struct; Retired struct; AppendRejected(stateDir string, r Rejected) error; AppendRetired(stateDir string, r Retired) error; ReadRejected(stateDir string) ([]Rejected, error); ReadRetired(stateDir string) ([]Retired, error)
S: 转义表必须先替换反斜杠，否则后续替换产生的反斜杠会被重扫 @fieldEscaper
S: 测试通过替换 appendWrite 注入写失败，用完必须立即恢复 @appendWrite

## internal/indexfile/state_test.go ccd3252cd57c
F: 测试状态文件读写格式与转义规则
R: [[internal/cmd/build.go]], [[internal/cmd/build_test.go]], [[internal/cmd/init.go]], [[internal/coverage/rules.go]], [[internal/coverage/toml.go]], [[internal/drift/drift.go]], [[internal/drift/precheck_test.go]], [[internal/source/source.go]], [[internal/statcache/integration_test.go]], [[internal/statcache/statcache.go]], [[internal/statcache/statcache_test.go]]
A: TestAppendRejected_写入格式与规格一致(t *testing.T); TestAppendRetired_写入格式与规格一致(t *testing.T); TestAppendRead_含制表符与换行的原文原样读回(t *testing.T); TestAppendRead_Retired往返(t *testing.T); TestAppend_纯追加_已有行不动(t *testing.T); TestRead_文件不存在_返回nil且不报错(t *testing.T); TestRead_空文件_返回空且不报错(t *testing.T); TestRead_列数不符_报错(t *testing.T); TestRead_时间格式非法_报错(t *testing.T); TestReadRetired_列数不符_报错(t *testing.T); TestRead_文件不可读时报错(t *testing.T); TestAppend_写入失败时报错(t *testing.T); TestRead_未知转义_报错(t *testing.T); TestRead_空行与CRLF容错(t *testing.T); TestAppend_创建缺失的状态目录(t *testing.T)…（另有 5 个声明，见源文件）

## internal/invariant/invariant.go ccb7831b6ad5
F: 纯函数包，逐条机械断言 INDEX.md 的 I1/I2/I3 不变量，其余六条固定报 Unverifiable。
R: internal/extract/classify.go, internal/extract/classify_test.go, internal/extract/decl.go, internal/extract/decl_a.go, internal/extract/decl_b.go, internal/extract/decl_other_test.go, internal/extract/decl_sample_test.go, internal/extract/edge_test.go, internal/extract/imports.go, internal/extract/imports_test.go, internal/extract/lang.go, internal/extract/lang_test.go
A: Verdict int; Pass Verdict = iota; Fail; Unverifiable; Verdict.String() string; Finding struct; CheckA(entryA string, src []byte, lang extract.Lang) Finding; CheckI2(entries map[string]indexfile.Body) []Finding; CheckI3(retired []indexfile.Retired, rejected []indexfile.Rejected, stateFilesPresent bool) Finding; RuntimeOnly() []Finding
S: 状态文件不随克隆传播，缺失时必须报 Unverifiable 而非 Pass @CheckI3

## internal/invariant/invariant_test.go d84ab274255c
F: 校验索引不变量 I1/I2/I3 并固定输出六条运行间性质的 UNVERIFIABLE 结论。
R: internal/extract/classify.go, internal/extract/classify_test.go, internal/extract/decl.go, internal/extract/decl_a.go, internal/extract/decl_b.go, internal/extract/decl_other_test.go, internal/extract/decl_sample_test.go, internal/extract/edge_test.go, internal/extract/imports.go, internal/extract/imports_test.go, internal/extract/lang.go, internal/extract/lang_test.go
A: TestVerdict_字面量与零值(t *testing.T); TestCheckA_正例逐字相同即PASS(t *testing.T); TestCheckA_反例逐字不同即FAIL(t *testing.T); TestCheckA_条目无A而内容有声明即UNVERIFIABLE(t *testing.T); TestCheckA_两边都为空即PASS(t *testing.T); TestCheckA_内容为空但条目有A即FAIL(t *testing.T); TestCheckA_超长值在Detail里截断(t *testing.T); TestCheckA_确定性(t *testing.T); TestCheckI2_双射成立无违反(t *testing.T); TestCheckI2_正向有而反向缺即FAIL(t *testing.T); TestCheckI2_反向有而正向缺即FAIL(t *testing.T); TestCheckI2_对端不在索引里不报(t *testing.T); TestCheckI2_自引用(t *testing.T); TestCheckI2_方括号与正向同指(t *testing.T); TestCheckI2_空集合(t *testing.T)…（另有 9 个声明，见源文件）

## internal/localcfg/localcfg.go c2f0f41b575f
F: 读取本机 idx/config.toml，解析模型、缓存与仓库清单配置。
R: internal/tomlx/tomlx.go, internal/tomlx/tomlx_test.go, [[internal/cmd/cache.go]], [[internal/cmd/config.go]], [[internal/cmd/repos.go]], [[internal/cmd/sync_test.go]]
A: Model struct; Repo struct; Config struct; Dir() string; Path() string; Load() (Config, error)

## internal/localcfg/localcfg_test.go eb5c60b9cd12
F: localcfg 包的测试，钉住配置目录优先级、TOML 解析语义与错误行号。
R: internal/tomlx/tomlx.go, internal/tomlx/tomlx_test.go, [[internal/cmd/cache.go]], [[internal/cmd/config.go]], [[internal/cmd/repos.go]], [[internal/cmd/sync_test.go]]
A: TestDir_Precedence(t *testing.T); TestDir_NoHomeAndLoad(t *testing.T); TestLoad_MissingFileIsNotAnError(t *testing.T); TestLoad_EmptyAndCommentOnly(t *testing.T); TestLoad_ModelSection(t *testing.T); TestLoad_SpecExample(t *testing.T); TestLoad_MultipleRepos(t *testing.T); TestLoad_Errors(t *testing.T); TestLoad_ReadError(t *testing.T); TestLoad_ErrorMentionsFilePath(t *testing.T); TestLoad_CommentsAndCRLF(t *testing.T); TestLoad_ArrayWhereScalarExpected(t *testing.T); TestAssign_RepoIndexOutOfRange(t *testing.T)

## internal/mcpserver/call.go a8257b344215
F: 把 MCP 工具调用翻译成 CLI 参数并包装结果。
R: internal/cmd/agentsmd.go, internal/cmd/agentsmd_test.go, internal/cmd/build.go, internal/cmd/build_test.go, internal/cmd/cache.go, internal/cmd/cache_test.go, internal/cmd/cli.go, internal/cmd/cli_test.go, internal/cmd/config.go, internal/cmd/generate.go, internal/cmd/init.go, internal/cmd/init_test.go, [[cmd/idx-mcp/main.go]], [[internal/mcpserver/mcpserver_test.go]], [[internal/mcpserver/serve_test.go]]
S: exit 1 是"有漂移"结论而非工具错误，IsError 只在 code>=2 时为真 @IsError
S: read 的路径必须放在 `--` 之后，否则以 `-` 开头的路径会被当选项 @cliArgs

## internal/mcpserver/fixture_test.go ab650edfe7c0
F: 为 mcpserver 测试提供临时 git 仓库夹具，用真实 build 生成索引。
R: internal/cmd/agentsmd.go, internal/cmd/agentsmd_test.go, internal/cmd/build.go, internal/cmd/build_test.go, internal/cmd/cache.go, internal/cmd/cache_test.go, internal/cmd/cli.go, internal/cmd/cli_test.go, internal/cmd/config.go, internal/cmd/generate.go, internal/cmd/init.go, internal/cmd/init_test.go, [[cmd/idx-mcp/main.go]], [[internal/mcpserver/mcpserver_test.go]], [[internal/mcpserver/serve_test.go]]
S: 必须钉住 IDX_CONFIG_DIR，否则会读开发者真实配置并发起网络请求 @IDX_CONFIG_DIR
S: 临时路径必须 EvalSymlinks，否则 git 报告的仓库根与传入路径不一致 @evalSymlinks

## internal/mcpserver/mcpserver.go c2f3776c3a89
F: 把 idx 读取层包装成 stdio JSON-RPC 的 MCP 服务端，仅做参数拼装与结果转发。
R: internal/version/version.go, [[cmd/idx-mcp/main.go]], [[internal/mcpserver/mcpserver_test.go]], [[internal/mcpserver/serve_test.go]]
A: Run(msg []byte) ([]byte, bool); Serve(in io.Reader, out io.Writer) int
S: 通知绝不能回响应，否则客户端响应队列错位 @Run

## internal/mcpserver/mcpserver_test.go 4e0f81042c88
F: 协议层测试：逐字节校验 MCP 帧、响应体与 JSON-RPC 错误码。
R: internal/mcpserver/call.go, internal/mcpserver/fixture_test.go, internal/mcpserver/mcpserver.go, internal/mcpserver/serve_test.go, internal/mcpserver/tools.go, internal/mcpserver/tools_test.go, [[cmd/idx-mcp/main.go]], [[internal/mcpserver/serve_test.go]]
A: TestInitialize_逐字节(t *testing.T); TestInitialize_协议版本原样回显(t *testing.T); TestToolsList_逐字节(t *testing.T); TestToolsList_schema关键字段(t *testing.T); TestPing_回空结果(t *testing.T); Test通知不回响应(t *testing.T); Test未知方法_32601(t *testing.T); Test非法JSON_32700(t *testing.T); Test空行不产生响应(t *testing.T); Test每个响应都带id(t *testing.T); Test缺method_32600(t *testing.T)
S: 期望值须独立抄写规格，不得复用实现常量 @readDescription
S: 断言工具集恰为三个只读工具，禁写命令 @idx_sync

## internal/mcpserver/serve_test.go 08e75f2c7371
F: 测试 Serve 的 stdio 会话帧与生命周期。
R: internal/mcpserver/call.go, internal/mcpserver/fixture_test.go, internal/mcpserver/mcpserver.go, internal/mcpserver/mcpserver_test.go, internal/mcpserver/tools.go, internal/mcpserver/tools_test.go, [[cmd/idx-mcp/main.go]], [[internal/mcpserver/mcpserver_test.go]]
A: TestServe_多行会话(t *testing.T); TestServe_CRLF行尾(t *testing.T); TestServe_空输入立即返回(t *testing.T); TestServe_读错误返回非零(t *testing.T); TestServe_写错误返回非零(t *testing.T); failWriter.Write([]byte) (int, error); TestServe_端到端三个工具(t *testing.T); TestServe_超长响应的写出错(t *testing.T)

## internal/mcpserver/tools.go fec4f0d0aa33
F: 定义 M4 对外暴露的三个只读工具（read/status/verify）的名称、描述与输入 schema。
R: [[cmd/idx-mcp/main.go]], [[internal/mcpserver/mcpserver_test.go]], [[internal/mcpserver/serve_test.go]]
S: 工具顺序与 schema 字节被测试逐字节断言，改动即破坏对外契约 @tools
S: 描述文本须吸收图例与边界口径，MCP 面拿不到 --why/--excluded @readToolDescription

## internal/mcpserver/tools_test.go e80a32ee6401
F: 测试 tools/call 三个只读工具的真路径，期望值取自冻结 CLI 契约而非实现。
R: internal/cmd/agentsmd.go, internal/cmd/agentsmd_test.go, internal/cmd/build.go, internal/cmd/build_test.go, internal/cmd/cache.go, internal/cmd/cache_test.go, internal/cmd/cli.go, internal/cmd/cli_test.go, internal/cmd/config.go, internal/cmd/generate.go, internal/cmd/init.go, internal/cmd/init_test.go, [[cmd/idx-mcp/main.go]], [[internal/mcpserver/mcpserver_test.go]], [[internal/mcpserver/serve_test.go]]
A: TestToolsCall_idxRead_第一行是新鲜度头(t *testing.T); TestToolsCall_idxRead_漂移时首行STALE且不算错误(t *testing.T); TestToolsCall_idxRead_多路径顺序(t *testing.T); TestToolsCall_idxStatus_裁决行加六行(t *testing.T); TestToolsCall_idxStatus_漂移时exit1不算错误(t *testing.T); TestToolsCall_idxVerify_漂移(t *testing.T); TestToolsCall_idxVerify_干净(t *testing.T); TestToolsCall_不存在的仓库_isError(t *testing.T); TestToolsCall_未建立索引的三种降级(t *testing.T); TestToolsCall_repo省略用工作目录(t *testing.T); TestToolsCall_未知工具_32602(t *testing.T); TestToolsCall_idxRead缺paths_32602(t *testing.T)…（另有 5 个声明，见源文件）

## internal/modelfile/cache.go 09cfdc52df6a
F: 内容寻址缓存，按 sha256 键存取模型原始输出，跨进程复用避免重跑。
R: [[internal/cmd/config.go]]
A: Key(contentSHA256, promptVersion, modelName string, attempt int) string; Cache struct; OpenCache(dir string) (*Cache, error); Cache.Get(key string) (string, bool); Cache.Put(key, text string) error
S: 键算法变更必须同步改 cacheKeyPrefix，否则旧键与新键混用 @cacheKeyPrefix

## internal/modelfile/cache_test.go 727dba926d40
F: 验证缓存键与读写行为符合冻结规范。
R: [[internal/cmd/config.go]]
A: TestKey_与冻结规范串的sha256一致(t *testing.T); TestKey_形状(t *testing.T); TestKey_attempt1与2不同(t *testing.T); TestCache_PutGet往返(t *testing.T); TestCache_目录0700文件0600(t *testing.T); TestCache_文件名与临时文件(t *testing.T); TestCache_损坏即未命中(t *testing.T); TestCache_正常值能读回(t *testing.T); TestCache_非法键(t *testing.T); TestOpenCache_空目录(t *testing.T); TestOpenCache_展开波浪号(t *testing.T); TestCache_Put写出的值形状(t *testing.T)

## internal/modelfile/client.go aa7f62f2d2aa
F: 封装 OpenAI 兼容 chat/completions 调用，负责单次超时、指数退避重试与错误分类。
R: [[internal/cmd/config.go]]
A: Request struct; Response struct; Usage struct; Client interface; OpenAI struct; NewOpenAI(cfg Config) (*OpenAI, error); OpenAI.Complete(ctx context.Context, req Request) (Response, error)
S: 空正文视为确定性配置错误不可重试，重试会重复烧钱 @Complete
S: 无 key 时不发 Authorization 头且不报错，降级决策由 cmd 层负责 @Complete

## internal/modelfile/client_test.go 8e0df0e25c49
F: 打桩测试 OpenAI 客户端的请求体、认证、重试与超时行为。
R: [[internal/cmd/config.go]]
A: TestOpenAI_请求体含写死参数(t *testing.T); TestOpenAI_请求体关键字段(t *testing.T); TestOpenAI_Authorization头(t *testing.T); TestOpenAI_响应解析(t *testing.T); TestOpenAI_超时与重试次数(t *testing.T); TestOpenAI_认证失败不重试(t *testing.T); TestOpenAI_重试后成功(t *testing.T); TestOpenAI_400不重试(t *testing.T); TestOpenAI_错误体截断(t *testing.T); TestOpenAI_畸形响应(t *testing.T); TestOpenAI_ctx取消(t *testing.T); TestNewOpenAI_默认值与校验(t *testing.T)

## internal/modelfile/config.go 10e65987533a
F: 模型层配置的运行时默认值来源
R: [[internal/cmd/config.go]]
A: Config struct
S: 零值即缺省，默认值只在此处补齐，localcfg 不做默认 @withDefaults

## internal/modelfile/edge_test.go 3bd0dbe52312
F: 覆盖缓存与 OpenAI 客户端的边界与失败路径测试，确保错误可见而非静默降级。
R: [[internal/cmd/config.go]]
A: TestCache_拒绝写入空文本(t *testing.T); TestCache_零值缓存(t *testing.T); TestCache_零值版本号补成当前版本(t *testing.T); TestCache_目标位置被目录占住(t *testing.T); TestOpenCache_展开裸波浪号(t *testing.T); TestOpenCache_主目录不可知(t *testing.T); TestOpenCache_父路径是文件(t *testing.T); TestNewGenerator_缓存目录不可用(t *testing.T); TestOpenAI_退避期间被取消(t *testing.T); TestOpenAI_响应体截断(t *testing.T); TestBackoffFor(t *testing.T); TestSleepCtx_非正时长(t *testing.T)
S: 零值 Cache 的 Get 必须当未命中、Put 必须报错，不能 nil 解引用 @Cache
S: 退避必须可被 ctx 取消打断，取消后不得再发请求 @backoffFor

## internal/modelfile/generator.go ea7972049de4
F: 封装模型生成与内容寻址缓存，是 sync 获取 F/S 文本的唯一出口。
R: [[internal/cmd/config.go]]
A: GenInput struct; Generator struct; Stats struct; Generator.Stats() Stats; NewGenerator(cfg Config) (*Generator, error); Generator.ModelName() string; Generator.Generate(ctx context.Context, in GenInput) (Response, error)

## internal/modelfile/generator_test.go 72a2b8175b7b
F: 验证生成器缓存键与请求体契约的测试集。
R: [[internal/cmd/config.go]]
A: TestGenerate_缓存命中服务器零请求(t *testing.T); TestGenerate_attempt必须在缓存键里(t *testing.T); TestGenerate_内容与模型都进键(t *testing.T); TestGenerate_缓存损坏后重新请求(t *testing.T); TestGenerate_用Put预置的条目也能命中(t *testing.T); TestGenerate_发出去的请求体(t *testing.T); TestGenerate_写入的缓存文件形状(t *testing.T); TestGenerate_attempt2写进缓存值(t *testing.T); TestGenerate_模型失败不留半份产物(t *testing.T); TestGenerate_缓存写失败必须上抛(t *testing.T); TestGenerator_ModelName(t *testing.T); TestNewGenerator_构造期校验(t *testing.T); TestNewGenerator_用默认缓存目录(t *testing.T); TestStats_失败也要计数且不收token(t *testing.T)

## internal/modelfile/modelfile.go 0c6b176da483
F: 模型层：OpenAI 兼容客户端、内容寻址缓存与 prompt v1，把模型产物冻结在首次生成上。
R: [[internal/cmd/config.go]]
S: 包边界禁止 import entry 与 localcfg，也不得引入配置判定 @package

## internal/modelfile/prompt.go 73145dd8341a
F: 拼装发给模型的完整 user 消息，按固定段序组合基准段与各条件段。
R: [[internal/cmd/config.go]]
A: PromptVersion = "v1"
S: 改 promptBase 文本必须同步改 PromptVersion，否则旧索引被误判为新 @PromptVersion

## internal/modelfile/prompt_test.go dafb1e44b67d
F: 验证 prompt 渲染结果与冻结文档、实测基准脚本逐字节一致。
A: TestPrompt_基准段与实测基准逐字节一致(t *testing.T); TestPrompt_占位符替换逐字节(t *testing.T); TestPrompt_恒有的显示宽度段(t *testing.T); TestPrompt_固定预算重写段只在有旧F时出现(t *testing.T); TestPrompt_不要重复段只在有退役S时出现(t *testing.T); TestPrompt_失败反馈段只在有失败时出现(t *testing.T); TestPrompt_段序与冻结表一致(t *testing.T)
S: 基准段必须与 bench_cloud.py 的 PROMPT 逐字节一致，读不到该文件须直接失败 @benchCloudPROMPT

## internal/source/dirsrc/contract_test.go c129d18de18f
F: dir backend 的契约测试，用共享 sourcetest 套件验证 dir 与 git 语义一致。
R: internal/source/dirsrc/dirsrc.go, internal/source/dirsrc/dirsrc_test.go, internal/source/source.go, internal/source/sourcetest/contract.go, [[internal/source/dirsrc/dirsrc_test.go]]
A: TestDirBackend_契约(t *testing.T)
S: 套件本身一行不改，放宽会让 git 护栏一起失效 @RunContract
S: Copy 必须用 cp -R 而非 -r，BSD 的 -r 会跟随链接致副本不忠实 @Copy

## internal/source/dirsrc/dirsrc.go 22aa8868daa9
F: 无版本控制裸目录的 Source 后端，遍历工作区提供文件清单、摘要与变更判定。
R: internal/source/source.go, [[internal/source/dirsrc/contract_test.go]], [[internal/source/dirsrc/dirsrc_test.go]]
A: Filter func(source.FileMeta) bool; Repo struct; Open(root string, filter Filter) (*Repo, error); Repo.Kind() source.Kind; Repo.Root() string; Repo.StateDir() string; Manifest(files []source.FileMeta) string; Repo.Identify(ctx context.Context) (string, error); Repo.Files(ctx context.Context, rev string) ([]source.FileMeta, error); Repo.Changed(ctx context.Context, idx source.Indexed) ([]string, error); Repo.CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error); Repo.Read(ctx context.Context, rev, path string) ([]byte, error)

## internal/source/dirsrc/dirsrc_test.go b93dacf244b2
F: dirsrc 包内测试，钉死 dir 独有口径与基线前缀比较。
R: internal/source/dirsrc/contract_test.go, internal/source/dirsrc/dirsrc.go, internal/source/source.go, [[internal/source/dirsrc/contract_test.go]]
A: TestManifest_规范化形式与长度前缀(t *testing.T); TestManifest_空集合是空串的sha256(t *testing.T); TestManifest_按路径排序且可区分不同集合(t *testing.T); TestOpen_Root是物理路径且StateDir不创建(t *testing.T); TestOpen_非法根报错(t *testing.T); TestFiles_跳过状态目录并保持符号链接blob语义(t *testing.T); TestIdentify_是过滤通过文件的Manifest(t *testing.T); TestIdentify_nilFilter等于全部候选(t *testing.T); TestIdentify_跨cp副本一致且仍随内容变(t *testing.T); TestFiles与Read忽略rev(t *testing.T); TestChanged_三类变化且不过滤覆盖集合(t *testing.T); TestChanged_空srcId报错(t *testing.T); Test基线按前缀比较(t *testing.T); TestCoveredBy_只在覆盖集合内求值(t *testing.T)…（另有 7 个声明，见源文件）
S: 状态目录名单须与 sourcetest.walkProject 的 stateDirs 完全一致 @stateDirs

## internal/source/gitrepo/gitrepo.go c3849541e891
F: git 后端，唯一调用 git 的地方，向上层提供 Source 接缝的仓库读写与比对能力。
R: internal/source/source.go, [[internal/source/gitrepo/gitrepo_test.go]]
A: Repo struct; Open(ctx context.Context, dir string) (*Repo, error); Repo.Root() string; Repo.GitDir() string; Repo.Kind() source.Kind; Repo.Identify(ctx context.Context) (string, error); Repo.Submodules(ctx context.Context, rev string) ([]string, error); Repo.Files(ctx context.Context, rev string) ([]source.FileMeta, error); Repo.Changed(ctx context.Context, idx source.Indexed) ([]string, error); Repo.StateDir() string; Repo.ChangedBetween(ctx context.Context, from, to string) ([]string, error)…（另有 5 个声明，见源文件）
S: 状态目录须基于 --absolute-git-dir，worktree 下 .git 是文件 @StateDir

## internal/source/gitrepo/gitrepo_test.go a9ee838ffe48
F: git 后端契约测试，覆盖仓库解析、变更检测与探活边界。
R: internal/source/gitrepo/gitrepo.go, internal/source/gitrepo/status_test.go, internal/source/source.go, internal/source/sourcetest/contract.go
A: TestGitBackend_契约(t *testing.T); TestGitBackend_从子目录调用结果一致(t *testing.T); TestGitBackend_worktree工作树可用(t *testing.T); TestGitBackend_根与状态目录由git解析(t *testing.T); TestGitBackend_空仓库报错(t *testing.T); TestChangedBetween_提交间精确且可归零(t *testing.T); TestChangedBetween_从子目录调用一致(t *testing.T); TestChangedBetween_参数缺失或提交不存在时报错(t *testing.T); TestHasCommit_正常提交与探活边界(t *testing.T); TestHasCommit_浅克隆的边界提交缺失(t *testing.T); TestHasCommit_amend与gc后旧提交消失(t *testing.T); TestStateDir_按gitdir解析且不创建(t *testing.T)

## internal/source/gitrepo/status_test.go 61a42d58ec9b
F: 验证 git 状态解析契约的测试文件。
R: internal/source/source.go, [[internal/source/gitrepo/gitrepo_test.go]]
A: TestStatusBetween_五种状态位与命名改动的两段路径(t *testing.T); TestStatusBetween_同一提交无变化(t *testing.T); TestStatusBetween_参数缺失或提交不存在时报错(t *testing.T); TestStatusBetween_特殊路径原样输出(t *testing.T); TestStatusBetween_实现了可选接缝(t *testing.T)

## internal/source/source.go d2edfc29ec8c
F: 定义索引对被索引对象的全部依赖接口，是 git/svn/dir 三后端的统一抽象。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[internal/cmd/read.go]], [[internal/cmd/repos.go]], [[internal/cmd/walk.go]], [[internal/coverage/classify.go]], [[internal/coverage/classify_test.go]], [[internal/source/dirsrc/contract_test.go]], [[internal/source/dirsrc/dirsrc.go]], [[internal/source/dirsrc/dirsrc_test.go]], [[internal/source/gitrepo/gitrepo.go]], [[internal/source/gitrepo/gitrepo_test.go]], [[internal/source/gitrepo/status_test.go]], [[internal/source/sourcetest/contract.go]], [[internal/source/svnsrc/contract_test.go]], [[internal/source/svnsrc/perf_test.go]], [[internal/source/svnsrc/svnsrc.go]], [[internal/source/svnsrc/svnsrc_test.go]]
A: Kind = indexfile.Kind; Submoduler interface; KindGit = indexfile.KindGit; KindSVN = indexfile.KindSVN; KindDir = indexfile.KindDir; Current = ""; FileMeta struct; Indexed struct; FileChange struct; ChangeDetail interface; Source interface
S: 可选能力须用类型断言探测，不得并入 Source 接口 @Submoduler
S: CoveredBy 语义按 backend 不同，契约测试须分开断言 @CoveredBy

## internal/source/sourcetest/contract.go 4b72643fd476
F: 为 git/svn/dir 三个 backend 提供统一契约测试套件，定义固定语料与 Factory 原语。
R: internal/source/source.go, [[internal/source/dirsrc/contract_test.go]], [[internal/source/gitrepo/gitrepo_test.go]], [[internal/source/svnsrc/contract_test.go]], [[internal/source/svnsrc/svnsrc_test.go]]
A: FileMain = "main.go"; FileUtil = "pkg/util.go"; FileNote = "docs/note.md"; FileSpace = "src/my file.go"; FileCJK = "src/中文文件.go"; FileQuote = `src/qu"ote.go`; FileLink = "link.go"; Submodule = "vendor_sub"; NewFile = "new_feature.go"; Fixture() map[string]string; FixturePaths() []string; Factory struct; RunContract(t *testing.T, f Factory); Identify(t *testing.T, ctx context.Context, src source.Source) string; Files(t *testing.T, ctx context.Context, src source.Source, rev string) []source.FileMeta; PathsOf(metas []source.FileMeta) []string…（另有 1 个声明，见源文件）

## internal/source/svnsrc/contract_test.go 773844fcc9ce
F: svn backend 的契约测试，用真实 svn 仓库验证 source 接口行为。
R: internal/source/source.go, internal/source/sourcetest/contract.go, internal/source/svnsrc/internal_test.go, internal/source/svnsrc/perf_test.go, internal/source/svnsrc/svnsrc.go, internal/source/svnsrc/svnsrc_test.go, [[internal/source/svnsrc/perf_test.go]], [[internal/source/svnsrc/svnsrc_test.go]]
A: TestContract(t *testing.T)
S: 环境变量必须为 UTF-8 locale，LC_ALL=C 会让中文提交失败 @runToolT
S: Copy 必须从仓库 URL 重新 checkout，cp -r 会带走 .svn 使修订相同 @Copy

## internal/source/svnsrc/internal_test.go 40d2b26b8810
F: 白盒测试 svnsrc 包内纯函数与常量逻辑，钉住解析口径、路径校验与失败分支。
R: [[internal/source/svnsrc/contract_test.go]], [[internal/source/svnsrc/perf_test.go]], [[internal/source/svnsrc/svnsrc_test.go]]
A: TestParseSvnversion(t *testing.T); TestSvnSymlinkTarget(t *testing.T); TestBaselineMatches(t *testing.T); TestWithDefaultTimeout(t *testing.T); TestParseStatusXML(t *testing.T); TestRunTool_FailureModes(t *testing.T); TestRepo_AbsPathRejectsEscapes(t *testing.T); TestDigestOfPath_NonRegularFile(t *testing.T); TestOpen_WithoutPATH(t *testing.T); TestDigestOfPath_StatError(t *testing.T)
S: 越界路径必须在读盘前被拒，isFile/isDir 须退化为 false @absPath
S: 非普通文件与取不到 stat 必须报错，不存在路径返回空摘要 @digestOfPath

## internal/source/svnsrc/perf_test.go aac957a688e5
F: 实测 svn 子进程性能并守住回归哨兵
R: internal/source/source.go, internal/source/svnsrc/contract_test.go, internal/source/svnsrc/internal_test.go, internal/source/svnsrc/svnsrc.go, internal/source/svnsrc/svnsrc_test.go, [[internal/source/svnsrc/contract_test.go]], [[internal/source/svnsrc/svnsrc_test.go]]
A: TestPerf(t *testing.T)
S: 默认跳过，须设 IDX_SVN_PERF=1 才运行，避免拖慢常规测试 @TestPerf

## internal/source/svnsrc/svnsrc.go d9736f1ff9d7
F: svn 工作副本的 Source 后端，用 svnversion 最大修订做 src_id，枚举快照文件并判定覆盖。
R: internal/source/source.go, [[internal/source/svnsrc/contract_test.go]], [[internal/source/svnsrc/perf_test.go]], [[internal/source/svnsrc/svnsrc_test.go]]
A: Repo struct; Open(ctx context.Context, dir string) (*Repo, error); Repo.Root() string; Repo.URL() string; Repo.Kind() source.Kind; Repo.StateDir() string; Repo.Identify(ctx context.Context) (string, error); Repo.Files(ctx context.Context, rev string) ([]source.FileMeta, error); Repo.Changed(ctx context.Context, idx source.Indexed) ([]string, error); Repo.CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error); Repo.Read(ctx context.Context, rev, path string) ([]byte, error)

## internal/source/svnsrc/svnsrc_test.go e296c5b107d9
F: svnsrc 包的契约测试，覆盖打开、识别、枚举、变更、覆盖与读取。
R: internal/source/source.go, internal/source/sourcetest/contract.go, internal/source/svnsrc/contract_test.go, internal/source/svnsrc/internal_test.go, internal/source/svnsrc/perf_test.go, internal/source/svnsrc/svnsrc.go, [[internal/source/svnsrc/contract_test.go]], [[internal/source/svnsrc/perf_test.go]]
A: TestKindAndStateDir(t *testing.T); TestOpen_NotAWorkingCopy(t *testing.T); TestOpen_NonASCIIPath(t *testing.T); TestOpen_NormalizesToWorkingCopyRoot(t *testing.T); TestIdentify_AdvancesOnCommitAndIgnoresWorktree(t *testing.T); TestIdentify_IsNotRootNodeRevision(t *testing.T); TestFiles_ExcludesUnversionedAndScheduledAdds(t *testing.T); TestFiles_MatchesFixtureExactly(t *testing.T); TestFiles_DigestIsContentSHA256(t *testing.T); TestFiles_SnapshotNotWorktree(t *testing.T); TestFiles_HistoricalRev(t *testing.T); TestChanged_DetectsSameSizeSameMtimeEdit(t *testing.T)…（另有 19 个声明，见源文件）
S: 期望摘要须来自独立事实源，不得用被测实现算 @wantDigestMain
S: 非 ASCII 路径测试要求进程无 locale 设置，否则跳过 @TestOpen_NonASCIIPath

## internal/statcache/integration_test.go d6657fc17c6e
F: 验证 statcache 在真 git clone 态下的 racy 冷热路径与缓存损坏行为，结论须与 git 基线一致。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[internal/cmd/read.go]], [[internal/cmd/walk.go]]
A: TestRacy冷路径_clone态两条路径结论一致(t *testing.T); Test缓存损坏只能变慢不改变结论(t *testing.T)
S: 克隆必须用 file:// 而非默认 --local，否则硬链不可达对象会让缺陷隐形 @gitClone

## internal/statcache/statcache.go 3b33eb7b7d4d
F: 只用于证伪的 stat 缓存，跳过哈希加速 git diff，命中需四项全等且出 racy 窗口。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go, [[internal/cmd/read.go]], [[internal/cmd/walk.go]]
A: Record struct; Cache struct; Open(path string, kind indexfile.Kind) (*Cache, error); Cache.Lookup(path string) (Record, bool); Cache.Put(r Record); Cache.Save() error; Cache.Unchanged(path string, size, mtime int64, baseline string, now time.Time, granularity time.Duration) bool; FileSystemMTimeGranularity(dir string) (time.Duration, error); Hash(path string, kind indexfile.Kind) (string, error)
S: 摘要算法随 src_kind 变，git 存 blob sha1、svn/dir 存 sha256，两者不可混比 @Hash
S: 符号链接按 blob 语义存 readlink 结果，绝不跟随链接读目标 @Hash

## internal/statcache/statcache_test.go c6369410a3ed
F: 校验 statcache 的读写、比对与哈希行为。
R: internal/indexfile/body.go, internal/indexfile/body_test.go, internal/indexfile/doc.go, internal/indexfile/doc_test.go, internal/indexfile/edge_test.go, internal/indexfile/entries.go, internal/indexfile/entries_test.go, internal/indexfile/format_test.go, internal/indexfile/marker.go, internal/indexfile/marker_test.go, internal/indexfile/state.go, internal/indexfile/state_test.go
A: TestOpen_不存在的文件返回空缓存(t *testing.T); TestOpen_路径为空或kind未知时报错(t *testing.T); TestOpen_读取错误必须上抛(t *testing.T); TestOpen_畸形行跳过(t *testing.T); TestSave_父目录不存在时自建(t *testing.T); TestCache零值可用(t *testing.T); TestSave_目录不可写时报错(t *testing.T); TestSave_格式冻结且按路径排序(t *testing.T); TestSave_原子替换不留tmp(t *testing.T); TestSave_失败路径(t *testing.T); TestUnchanged_四项全等逐项证伪(t *testing.T); TestUnchanged_摘要按基线长度前缀比对(t *testing.T); TestUnchanged_racy窗口内必须重新哈希(t *testing.T); TestFileSystemMTimeGranularity(t *testing.T); TestHash_git与lsTree同源(t *testing.T); TestHash_dir与svn用sha256(t *testing.T)…（另有 1 个声明，见源文件）

## internal/tomlx/tomlx.go 98bddf201768
F: 最小 TOML 子集扫描器，为 config.toml 与 .idx.toml 提供带行号的解析。
R: [[internal/coverage/toml_test.go]], [[internal/localcfg/localcfg.go]], [[internal/localcfg/localcfg_test.go]]
A: Kind int; KindString Kind = iota; KindInt; KindBool; KindStringArray; ArrayItem struct; Item struct; Section struct; Doc struct; Error struct; Error.Error() string; Scan(text string) ([]Item, error); Parse(text string) (Doc, error)

## internal/tomlx/tomlx_test.go c5c14291d48b
F: tomlx 解析器的测试集，钉住形状、错误行号与子集边界。
R: [[internal/coverage/toml_test.go]], [[internal/localcfg/localcfg.go]], [[internal/localcfg/localcfg_test.go]]
A: TestParse_Shape(t *testing.T); TestParse_ScanIsThinWrapper(t *testing.T); TestParse_CommentsAndWhitespace(t *testing.T); TestParse_StringEscapes(t *testing.T); TestParse_StringArray(t *testing.T); TestParse_CRLF(t *testing.T); TestParse_Values(t *testing.T); TestParse_SyntaxErrors(t *testing.T); TestParse_ArraySectionInstances(t *testing.T); TestError_Format(t *testing.T); TestParse_KeyCharacters(t *testing.T)
S: 期望行号须独立手数，不得用被测实现反推 @TestParse_Shape

## internal/version/version.go 5b177bcd86f9
F: 产品版本号的唯一来源，供 CLI 与 MCP 两个出口读取。
R: [[internal/cmd/cli.go]], [[internal/mcpserver/mcpserver.go]]
A: Version = "0.0.1"
S: 改动 Version 等于声明一次发布，开发期提交不得修改 @Version

## skills/idx/SKILL.md e631d9ec6dbe
F: 教 agent 用 idx 命令读索引并判读新鲜度裁决。
S: MCP 调用 repo 须给绝对路径，进程 cwd 不是工作区 @repo
S: 密钥只在 DSH 凭据库，直接跑 build/sync 会 401 退出 @DEEPSEEK_API_KEY
