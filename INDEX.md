# 代码索引

<!-- idx-state: {"v":4,"src_kind":"git","src_id":"2ffac802c6d940dce023a08c157568a9cbe35a03","cov":"bb49fb7394d2","model":"deepseek-flash","prompt":"v1"} -->

> 本文件是索引快照，不包含新鲜度信息。请用 `idx read <path>` 读取（会先报新鲜度），
> 或先跑 `idx status`。

## .github/workflows/ci.yml 48d21da32bf2
F: 在 Actions 上复现 make check 的远端 CI 门禁。
S: 契约测试依赖 svn CLI，runner 不自带须显式安装 @subversion
S: svn CLI 需显式安装，runner 不保证自带 @subversion

## AGENTS.md 1cdfff11fc17
F: 维护单仓双包协作纪律与完成判据，架构以 ARCHITECTURE.md 为准
S: 提交前须 idx_verify 返回 exit 0，不得靠重跑索引刷绿 @idx_verify
S: 提交前 idx_verify 须 exit 0，漂移按明细处理，勿重跑索引刷绿 @idx_verify

## README.en.md f1060a92733b
F: 仓库总览文档，说明 idx 引擎与 DSH 插件两个独立产物的分层、构建与验证方式。

## README.md 2d30163b05aa
F: 单仓双包总览：索引引擎与 DSH 插件的分层、构建与验证。
S: 改 cli 索引生成逻辑后须 make install，插件调 ~/go/bin/idx @IDX_BIN

## cli/ARCHITECTURE.md 8707e84c5b6a
F: 定义 idx 的分层架构、命令契约与正确性不变量，是规格的唯一权威来源。

## cli/CHANGELOG.md 42b0994198d6
F: 记录各版本用户可见变更与破坏性改动，是发布历史权威。
S: 影响命令面、输出行、--json 字段、MCP 工具描述的改动须显式标注 BREAKING @BREAKING
S: 影响对外契约的改动须显式标注 BREAKING @BREAKING

## cli/CONTEXT.md 21b66b4f96de
F: 定义项目共享术语表，统一代码文档提交信息中的用词，并标注已废弃说法。
S: 标记只允许一次 sync 整体成功才写入，中断或失败须保留旧标记 @marker

## cli/PRD.md d7b690585b4b
F: 定义 idx 代码索引服务的需求、验收标准与关键决策，是实现的规格源头。

## cli/README.md c1f4d6c0cc21
F: idx 项目说明文档，讲命令面、接入方式与已知限制。

## cli/TESTING.md 2e64a1599330
F: 定义 TDD 六步循环与测试分层，规定各 seam 的测试类型与覆盖率门槛。
S: 夹具须设 core.quotepath=true 且克隆走 file://，否则实现缺陷被遮蔽 @newTestRepo
S: 性能断言必须用真实形态目录树 + file:// 克隆态仓库，否则数字不可信 @TestStatusPerformance

## cli/cmd/idx-mcp/main.go e4bdf065a165
F: idx 的 MCP 服务端入口，把标准输入输出交给 mcpserver 处理并以其返回值退出。

## cli/cmd/idx/main.go 0ce474623546
F: 代码索引服务的 CLI 入口，仅转发参数与退出码，逻辑全在 internal/cmd。

## cli/docs/DOC-POLICY.md 8c862b53a5af
F: 定义文档分层与单一事实源，规定各层更新触发、链接纪律与机械检查。

## cli/docs/METRICS.md 082e8f157fba
F: 汇总项目全部性能与成本数字的唯一权威来源，供各文档引用。

## cli/docs/adr/0002-工作区谓词与-racy-git.md 37e10b24cd9f
F: 记录工作区谓词与 racy git 的 ADR，决定自建 stat 缓存而不写 .git/index。
S: 不写 .git/index、不用 update-index --refresh，保持只读 @I9

## cli/docs/adr/0003-VCS-无关化.md 204e8b2f7905
F: 记录 VCS 无关化决策：抽象 Source 接缝，支持 git/svn/dir 三种后端。

## cli/docs/adr/0004-索引正文语言.md 7b127853b287
F: 记录索引正文语言保持中文的决策依据与实测数据，否决英文化方案。
S: 改 F/S 语言须同步重测 G1/G2/G3 基准并升 PromptVersion @PromptVersion

## cli/docs/adr/README.md 477d5fed265b
F: ADR 目录索引，记录被推翻或待决策的架构决策及其状态与出处。

## cli/docs/plan/M2-接口冻结.md 654e16346b20
F: M2 接口冻结与实施计划，定义 entry/extract/modelfile 等包签名、闸门规则与 sync 流程。
S: 缓存键不含旧 F 与退役清单，改动会破坏 S 跨运行稳定性 @D41

## cli/docs/plan/M2-端到端演练.py d93b8840f6c4
F: 用真二进制与真 git 仓库跑端到端演练，验证索引构建与同步行为。
R: cli/internal/cmd/json.go
A: ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))); BIN = os.path.join(tempfile.mkdtemp(prefix="idxbin-"), "idx"); class Fake(BaseHTTPRequestHandler); def log_message(self, *a); def do_POST(self); def run(args, cwd, env, expect=0); def width(s); def git(repo, *args); def main()
S: 假模型对重写路径刻意只追加旧 F，用于验证代码兜住超长 F @append_mode

## cli/docs/plan/M2.5-端到端演练.py d733a4046c32
F: 端到端演练脚本，用真二进制与真 git 仓库验证 init 钩子门禁与 idx-mcp stdio 链路。
R: cli/internal/cmd/json.go
A: ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))); BIN_DIR = tempfile.mkdtemp(prefix="idxbin-"); IDX = os.path.join(BIN_DIR, "idx"); MCP = os.path.join(BIN_DIR, "idx-mcp"); def build(); def run(args, cwd, env, expect=None); def git(repo, *args, env=None); def main()

## cli/docs/plan/M3-svn.md a0be5d2b05de
F: 记录 svn backend 的接口冻结决策与性能实测结论，供 ADR 与后续实现引用。
S: 门槛数字只写报告不写死测试，perf_test 仅留 30s 回归哨兵 @TestPerf

## cli/docs/plan/M4-MCP.md f99febe690cc
F: 定义 MCP 只读服务端的接口冻结规格，约束三工具、协议边界与错误映射。
S: 结果文本必须 stdout 原文在最前，否则新鲜度头被挤到第二行 @Serve
S: verify 文本不得出现工作区谓词「已变」，两谓词说法不可混用 @idx_verify

## cli/docs/plan/M5-真机验收修复.md 70e2bf5100cc
F: M5 真机验收修复计划，记录 P/G 系列发现项处置、批次状态与实测数据。
S: 批次 C（P3 submodule 一等公民）未动，排 M6，勿在 M5 内实现 @Submoduler

## cli/docs/plan/archive/M1-phase1-接口冻结.md d70c8a760a2d
F: M1 剩余切片的实施计划与接口冻结文档，定义四个包的签名、CLI 输出格式与决策记录。
S: cov 指纹须按 27 项（含 ext:go）重算，非文档原 26 项 @Fingerprint

## cli/docs/plan/archive/M1.5-接口冻结.md 10719d7a1a67
F: M1.5 接口冻结与实施计划，界定 idx build 最小写入路径与 dir backend 的边界、签名与决策。
S: 12 位基线摘要与 64 位 sha256 比较须按前缀口径，否则 build 后 verify 必假红 @Changed

## cli/docs/plan/archive/README.md 8f4388244c78
F: 归档里程碑冻结文档的索引，说明归档原因、当前权威来源与引用纪律。

## cli/docs/research/00-调研总结.md dd82a1808c8f
F: 冻结的调研档案，汇总代码索引服务各阶段结论、实测数据与待决事项，供后续决策续接。

## cli/docs/research/01-aoci项目调研.md 82a174c404b4
F: 冻结的 aoci-code 项目调研档案，记录实测结论、社区负面反馈与许可证约束，供自研格式决策参考。
S: 本文件已冻结，当前规格以 PRD 与 ARCHITECTURE 为准，不得据此文件更新规格 @PRD

## cli/docs/research/02-目标形态与设计.md a9ef6d8298b9
F: 冻结的调研档案，记录目标索引形态的设计取舍与对 aoci 的差异论证。
S: 文中"每次会话重付索引 token"为已更正错误说法，勿再引用 @aoci_overview

## cli/docs/research/03-自主索引服务设计.md 92edc8bcc52f
F: 调研自主索引服务的可行性，评估常驻守护进程、git 触发与本地小模型写索引条目的风险。

## cli/docs/research/04-实验记录.md 033a068f2d33
F: 记录 aoci-code 本机验证与原型实验的原始数据、复现命令和结论，供后续续接。

## cli/docs/research/05-实施方式.md 33c78e3d7284
F: 冻结的调研档案，论证用内容漂移触发取代守护进程来消除索引循环。

## cli/docs/research/06-字段更新与正确性.md 5d4bc2b56b8f
F: 定义索引四字段的增量更新规则与正确性校验机制，是字段级编辑策略的调研档案。

## cli/docs/research/07-M0基准测试结果.md f56b9ab3b12f
F: M0 阶段本地 9B 模型基准测试档案，验证其能否胜任索引生成并定稿 prompt 规格。

## cli/docs/research/08-真实工程实测.md 4cf4fb747173
F: 记录 RepoC 真实工程实测数据，验证漂移谓词与覆盖集合规则在现实语料下的表现。

## cli/docs/research/README.md 1aac950d741e
F: 冻结的调研档案索引，指引读者按问题定位历史文档与原始实测数据。

## cli/docs/research/proto/analyze.py f6165fc43204
F: 读取 results.json 并打印 M0 基准测试的汇总统计报告。
R: cli/internal/cmd/json.go
A: def avg(xs)

## cli/docs/research/proto/analyze2.py 1df8f9fa930c
F: M0 补充分析脚本：统计索引条目体积与 token 成本，并重跑修正后的 T3 协议验证。
R: cli/docs/research/proto/bench.py, cli/docs/research/proto/churn.py, cli/internal/cmd/json.go
A: AOCI = 375

## cli/docs/research/proto/bench.py 2d3a17992840
F: 验证 Qwen3.5-9B 能否胜任索引条目撰写的 M0 基准测试脚本。
R: cli/docs/research/proto/churn.py, cli/internal/cmd/json.go, [[cli/docs/research/proto/analyze2.py]], [[cli/docs/research/proto/keepfix.py]], [[cli/docs/research/proto/keepfix2.py]], [[cli/docs/research/proto/replay.py]], [[cli/docs/research/proto/verify_fix.py]]
A: ENDPOINT = os.environ.get("IDXBENCH_ENDPOINT", "http://127.0.0.1:8899/v1/chat/completions"); REPO = os.environ.get("IDXBENCH_REPO", "~/code/RepoB"); OUT = os.environ.get("IDXBENCH_OUT", "/tmp/idxbench/results.json"); MAX_TOK = 512…（另有 14 个声明，见源文件）
S: T3 依赖同目录 churn 模块的 git/classify，且会 chdir 到 REPO，须在读取语料之后执行 @main

## cli/docs/research/proto/bench_cloud.py aadc90cbaccb
F: 云端模型基准脚本，用同一 prompt 对比 DeepSeek 与本地 9B 的索引生成质量、稳定性与成本。
R: cli/internal/cmd/json.go
A: ENDPOINT = os.environ.get("IDXBENCH_ENDPOINT", "https://api.deepseek.com/v1/chat/completions"); MODEL = os.environ.get("IDXBENCH_MODEL", "deepseek-flash"); KEY = os.environ["DEEPSEEK_API_KEY"]; HERE = os.path.dirname(os.path.abspath(__file__)); PROMPT =; PLATITUDE = ["空指针", "非空", "异常处理", "错误处理", "边界条件", "越界", "性能", "线程安全", "并发安全", "内存", "注意", "需要确保", "应当注意", "考虑", "建议", "最佳实践", "可读性", "命名规范"]; def chat(user: str, max_tokens: int = 700, model: str = MODEL) -> dict; def comments(src: str) -> list[str]; def evaluate(out: str, src: str) -> dict; def main() -> int
S: 改 PROMPT 会破坏与本地那轮实验的可比性，须同步改本地脚本 @PROMPT

## cli/docs/research/proto/bench_p01.py 0437c8d1b9b6
F: 在 RepoA 语料上交叉验证定稿 prompt 的合规性与回放有界性。
R: cli/internal/cmd/json.go, [[cli/docs/research/proto/replay_p01.py]]
A: HERE = os.path.dirname(os.path.abspath(__file__)); ENDPOINT = "http://127.0.0.1:8899/v1/chat/completions"; REPO = os.environ.get("IDXBENCH_REPO", "~/code/RepoA"); OUT = os.path.join(HERE, "p01_results.json"); MAX_TOK = 400…（另有 8 个声明，见源文件）
S: 长度上限按显示宽度计（CJK 算 2），非字符数 @MAX_F
S: 锚点须为源码中存在的单一标识符，否则判幻觉 @idents

## cli/docs/research/proto/churn.py dd3bf899631e
F: 原型脚本，统计 git 历史中各提交改动的分类占比，估算增量更新需调用模型的次数。
R: [[cli/docs/research/proto/analyze2.py]], [[cli/docs/research/proto/bench.py]], [[cli/docs/research/proto/keepfix.py]], [[cli/docs/research/proto/keepfix2.py]], [[cli/docs/research/proto/replay.py]]
A: MAX_COMMITS = int(sys.argv[1]) if len(sys.argv) > 1 else 400; MAX_BYTES = 200_000; INDEXABLE = {; DECL_KEYWORDS = re.compile( r"\b(?:fun|class|interface|object|enum|record|struct|trait|impl|def|func|" r"type|var|val|const|let|function|export|import|package|module|namespace|" r"public|private|protected|internal|abstract|sealed|data)\b" )…（另有 6 个声明，见源文件）
S: 分类依赖 git show 取父提交内容，根提交无父版本会取空串致误判 @classify
S: 必须让 git 自行解析 %x00，Python 传真实 NUL 会因 argv 限制失败 @main

## cli/docs/research/proto/cloud_results.json a6a946326721
F: 存放多仓库代码注释质量评估的模型调用结果，供后续统计与稳定性分析。

## cli/docs/research/proto/determinism.py b8c686014a97
F: 实测同一输入在思考/非思考模式下重复调用 LLM 的输出确定性，对比正文与思考链的一致性。
R: cli/internal/cmd/json.go
A: ENDPOINT = "http://127.0.0.1:8899/v1/chat/completions"; REPO = "~/code/RepoB"; PATH = "RepoB/Services/<redacted-file>.swift"; N = 5; PROMPT =; def chat(think: bool, max_tokens: int)
S: 读取的源文件路径相对 REPO 展开，REPO 用 ~ 需依赖 shell 展开，直接运行不会展开 @REPO

## cli/docs/research/proto/dirsrc.py 88788b70d2d5
F: dir 后端原型，验证无版本控制目录的清单身份、stat 缓存与漂移判定。
R: cli/docs/research/proto/real_scan.py, cli/internal/cmd/json.go
A: DIGEST_LEN = 12; DIGEST_RE = re.compile(r"^[0-9a-f]{%d}$" % DIGEST_LEN); def digest_of(full); class StatCache; def digest(self, root, rel, size, mt, baseline); def save(self); def structural_ok(rel, size); def content_ok(full); def walk_files(root); def files_of(root, known=None); def write_index(root, index_path, cache); def manifest_id(digests); def read_index(index_path); def status(root, index_path); def profile(root, index_path); def T(label, fn, n=5); def main(); def run()

## cli/docs/research/proto/dirsrc_results.json 6e17a25dfade
F: 记录 dir backend 原型的性能基准与功能验证结果，供规格修订参考。

## cli/docs/research/proto/flen_results.json 5dde8ab7d4c6
F: 记录 flen 长度控制实验各 cap 档位下模型输出的引用、幻觉与耗时指标，供研究分析。

## cli/docs/research/proto/flen_sweep.py ca347f7eb08d
F: 测量 F 职责描述在不同长度上限下的信息量曲线，为长度上限取值提供数据依据。
R: cli/internal/cmd/json.go
A: ENDPOINT = "https://api.deepseek.com/v1/chat/completions"; MODEL = os.environ.get("IDXBENCH_MODEL", "deepseek-flash"); KEY = os.environ["DEEPSEEK_API_KEY"]; HERE = os.path.dirname(os.path.abspath(__file__)); REPO = "~/code/RepoA"; CAPS = [30, 40, 50, 60, 80, 0]…（另有 6 个声明，见源文件）
S: 长度上限按显示宽度计（CJK 与全角标点算 2），非字符数 @CAPS

## cli/docs/research/proto/idx.py 0542b58b8448
F: 原型验证无守护进程下用 git 树指纹做索引漂移检测与幂等收敛。
R: cli/internal/cmd/json.go
A: INDEX = "INDEX.md"; SELF_PATHS = (INDEX,); MARKER = re.compile(r"^<!--\s*idx-state:\s*(\{.*?\})\s*-->\s*$", re.M); def git(*args: str, env: dict | None = None) -> str; def worktree_tree() -> str; def current_tree() -> tuple[str, str, float]; def read_marker() -> dict; def drift() -> tuple[list[str], str, str, float]; def gen_entry(path: str, text: str, nondeterministic: bool = False) -> str; def parse_index() -> dict[str, str]; def quantify(drifted: list[str]) -> str; def cmd_read(paths: list[str]) -> int; def cmd_sync(nondeterministic: bool = False) -> int…（另有 1 个声明，见源文件）
S: 干净工作树复用 HEAD tree，脏树才走临时 index，两者结果须等价 @current_tree

## cli/docs/research/proto/idx_tokens.py 0283be621a23
F: 按字段统计 INDEX.md 的 token 占用，供体积实验前后对比。
A: TOKENIZER_URL = ( "https://huggingface.co/deepseek-ai/DeepSeek-V3/resolve/main/tokenizer.json" ); DEFAULT_CACHE = Path.home() / ".cache" / "idx-tokenizer" / "tokenizer.json"; FIELD_RE = re.compile(r"^(## |F!:|F:|S\?:|S:|R:|A:)"); def load_tokenizer(); def width(s: str) -> int; def field_of(line: str) -> str; def value_of(line: str) -> str; def main(argv: list[str]) -> int; def ntok(s: str) -> int
S: 行首前缀匹配顺序必须先长后短，否则 F!: 会被误判为 F: @FIELD_RE
S: 取字段值须按首个冒号切分而非固定长度，否则宽度判据偏差 1 @value_of

## cli/docs/research/proto/keepfix.json 02db3b1a1100
F: 记录 keepfix 实验各用例在 base 与 fixed 两版下的保留/替换结果，供回归对比。

## cli/docs/research/proto/keepfix.py 5a12cf38940e
F: 验证 KEEP/REPLACE 协议三项修复在 12 个用例上的效果并输出对比报告。
R: cli/docs/research/proto/bench.py, cli/docs/research/proto/churn.py, cli/internal/cmd/json.go, [[cli/docs/research/proto/keepfix2.py]], [[cli/docs/research/proto/replay.py]]
A: MAX_F = 40; ARM_A = [ ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ("<redacted-sha>", "<redacted-path>", "<redacted>"), ]…（另有 6 个声明，见源文件）

## cli/docs/research/proto/keepfix2.json 4f2303a994b4
F: 记录 keepfix2 实验中各文件在 A/B 两组下的基线替换与修复后长度变化数据。

## cli/docs/research/proto/keepfix2.py cc67bd2bde12
F: 对比判定式与固定预算重写式两种 KEEP/REPLACE 方案，用长度与改动幅度评估协议质量。
R: cli/docs/research/proto/bench.py, cli/docs/research/proto/churn.py, cli/docs/research/proto/keepfix.py, cli/internal/cmd/json.go, [[cli/docs/research/proto/replay.py]]
A: MAX_F = 40; REWRITE =; def main() -> int; def delta(a, b)

## cli/docs/research/proto/loop_sim.py d61a91f59c6b
F: 模拟 commit 触发索引重算的守护进程，验证四种配置组合下循环是否收敛。
A: INDEX = "INDEX.md"; CAP = 25; def git(*args: str, cwd: str) -> str; def fresh_repo() -> str; def render(repo: str, nondet: bool) -> str; def simulate(filter_self: bool, skip_identical: bool, nondet: bool) -> tuple[int, str]
S: 触发范围必须取上次索引提交后的 diff 文件列表，否则循环无法推进 @changed

## cli/docs/research/proto/p01_results.json f61e6f70f4be
F: 记录各文件索引生成耗时与提示词规模，供基准对比分析。

## cli/docs/research/proto/real_results.json 9911e3c3a8e6
F: 记录真实仓库扫描与 git 谓词基准的实测数据，供架构决策引用。
S: 工作区谓词接门禁会死锁，覆盖谓词才是放行依据 @deadlock_demo

## cli/docs/research/proto/real_scan.py 6fe62f795d3d
F: 在真实工程上只读实测 R10 覆盖集合、vendor 分层与 §3 漂移谓词，并复现死锁与旧版误判。
R: cli/internal/cmd/json.go, [[cli/docs/research/proto/dirsrc.py]]
A: EXT_WHITELIST = {; SIZE_CAP = 256 * 1024; BINARY_PROBE = 8 * 1024; VCS_DIRS = {".git", ".svn", ".hg", ".bzr", "CVS"}; CONVENTIONAL_EXTERNAL = {"node_modules", "vendor", "bower_components", "third_party"}; AGENT_DIRS = {".claude", ".qoder", ".cursor", ".aider"}; LIB_DIR_RE = re.compile( r"/(jquery|codemirror|webuploader|spreadjs|bootstrap|layui|echarts|moment|" r"ztree|ueditor|kindeditor|highcharts|font-?awesome|tinymce|ckeditor|" r"third-party)[^/]*/", re.I); MINIFIED_RE = re.compile(r"\.min\.(js|css)$", re.I); def is_minified(rel); def excluded_by_path(rel)…（另有 14 个声明，见源文件）
S: vendor 分层分母必须是后缀候选集，用最终覆盖集则 L0 恒为 0 @vendor_layers

## cli/docs/research/proto/replay.py dbc2c01387b0
F: 回放真实提交历史，对比判定式与重写式协议下 F 长度是否累积膨胀。
R: cli/docs/research/proto/bench.py, cli/docs/research/proto/churn.py, cli/docs/research/proto/keepfix.py, cli/docs/research/proto/keepfix2.py
A: PATH = "RepoB/Views/<redacted-file>.swift"; def main() -> int
S: 回放起点必须取首次改动的前一版本，否则基线 F 已含该次改动 @first

## cli/docs/research/proto/replay_p01.py 79e83f0b1318
F: 回放固定预算的 F 重写实验，定位 F 合规失败原因并验证有界性。
R: cli/docs/research/proto/bench_p01.py, cli/internal/cmd/json.go
A: HERE = os.path.dirname(os.path.abspath(__file__)); def git(*a: str) -> str; REWRITE =; JUDGE =
S: 字数上限按显示宽度算，CJK 与全角标点各计 2，其余计 1 @MAX_F

## cli/docs/research/proto/results.json 97868e12b06b
F: 记录 Qwen3.5-9B 在 t1/t2/t3 三类任务上的推理输出与自动检查评分结果。
S: t1/t2/t3 各数组元素顺序与原始评测样本一一对应，不可重排或过滤 @t1

## cli/docs/research/proto/verify_fix.py be4e33329f49
F: 验证 F+S 合并单次调用并加长度/锚点约束后，索引条目体积能否压到可用区间。
R: cli/docs/research/proto/bench.py, cli/internal/cmd/json.go
A: PROMPT =; FILES = [ "RepoB/Services/<redacted-file>.swift", "RepoB/Services/<redacted-file>.swift", "RepoB/Views/<redacted-file>.swift", "RepoB/Views/<redacted-file>.swift", "tools/finetune/<redacted-symbol>.py", "RepoB/Tests/<redacted-file>.swift", ]
S: 长度上限按显示宽度算，CJK 与全角标点各计 2，英文技术名词会撑爆字符数 @PROMPT

## cli/internal/cmd/agentsmd.go 1398a5af8fd7
F: 在项目根 AGENTS.md 中幂等写入一行 idx 索引指针，缺失则创建、无标记则追加。

## cli/internal/cmd/agentsmd_test.go e2458b7b1001
F: 测试钉住 idx init 写入 AGENTS.md 指针行的创建、追加、幂等与关闭行为。
A: TestInit_AgentsPointerCreated(t *testing.T); TestInit_AgentsPointerAppended(t *testing.T); TestInit_AgentsPointerIdempotent(t *testing.T); TestInit_AgentsPointerOff(t *testing.T); TestInit_AgentsPointerBadTarget(t *testing.T); TestInit_AgentsPointerDeterministic(t *testing.T)
S: 幂等判据必须靠标记行而非内容比对，否则重复 init 会产生 diff 提交循环 @agentsMarker
S: 追加时原文件字节必须逐字节保留在前，任何改写都是不可逆破坏 @agentsPointer

## cli/internal/cmd/build.go da9faaa4c526
F: 实现 `idx build` 全量重建索引命令，丢弃旧条目并原子写入 INDEX.md。
S: 状态目录必须显式排除，否则写状态会改变清单造成自漂移 @stateDirPrefix
S: dirFilter 与 cachedWalk 剪枝必须一致，否则清单与条目描述不同批文件 @dirFilter

## cli/internal/cmd/build_test.go 571f7942dff8
F: 验证 dir 与 git 两种 backend 下 build/status/read/verify 全链路行为的测试文件。
A: TestDirBuildStatusReadLoop(t *testing.T); TestDirCopyKeepsIdentity(t *testing.T); TestDirStateDirDoesNotSelfDrift(t *testing.T); TestDirEditMakesItStale(t *testing.T); TestDirMissingAndOrphan(t *testing.T); TestDirBuildIsIdempotent(t *testing.T); TestDirBuildRevFlagRejected(t *testing.T); TestBuildRefusesEmptyCoverage(t *testing.T); TestGitBuildLoop(t *testing.T); TestGitBuildIndexesCommitNotWorktree(t *testing.T)

## cli/internal/cmd/cache.go bb5b407dbf71
F: 实现 idx cache gc/stat 子命令，统计并清理内容寻址缓存中的垃圾条目。
S: gc 判据必须与 Cache.Get 完全一致，否则会误删可命中项或留下死文件 @junkCacheFile

## cli/internal/cmd/cache_test.go 39271ea43e67
F: 验证 idx cache 子命令的 stat 与 gc 行为，覆盖只读性、清理判据与用法错误。
A: TestCacheStat_数字来自手算(t *testing.T); TestCacheStat_不创建不存在的目录(t *testing.T); TestCacheGC_只删损坏与非法键(t *testing.T); TestCacheGC_不碰stat缓存(t *testing.T); TestCacheGC_目录不存在(t *testing.T); TestCache_用法错误(t *testing.T)

## cli/internal/cmd/cli.go 6786bd6dc69a
F: 子命令入口层，解析参数、装配依赖，输出结果与退出码。
A: Main(args []string, stdout, stderr io.Writer) int
S: exitGenFail 与 exitNoIndex 同值 3 是刻意设计，改动其一须同步另一处 @exitGenFail
S: Main 的 stdout/stderr 分离与逐字节输出被 E2E 冻结断言，不可改动格式 @Main

## cli/internal/cmd/cli_test.go 5f96095aa48d
F: 端到端测试夹具与 CLI 集成测试，覆盖 status/read/verify/version 的退出码与输出契约。
A: TestStatusExcludedVisibility(t *testing.T); TestStatusExcludedShowsWrongExtTop(t *testing.T); TestStatusWhyCountsDigestMissing(t *testing.T); TestReadMissingEntryGetsPlaceholder(t *testing.T); TestReadOrphanEntry(t *testing.T); TestReadExcludedPathExplainsWhy(t *testing.T); TestReadExcludedExtNamesTheSuffix(t *testing.T); TestStatusJSONExitCodeParity(t *testing.T); TestStatusWorktreeCacheNeverChangesConclusion(t *testing.T); TestVerifyPassesWarningWhenUnverifiable(t *testing.T); TestStatusClean(t *testing.T); TestVerdictLineNamesTheBuildPoint(t *testing.T)…（另有 17 个声明，见源文件）

## cli/internal/cmd/config.go 9f07f6e6fb41
F: 读取本机配置并装配模型层，决定走生成器还是降级骨架索引路径。
S: 降级判据是「无 [model] 段且 api_key_env 环境变量为空」，两者任一成立即视为已配置 @configured

## cli/internal/cmd/generate.go eafeb05c299b
F: 把单个源文件变成索引条目，统一 sync 与 build 的生成流水线。
A: noRewrite.Rewrite(context.Context, entry.Input, []string) (entry.Draft, error); genRewriter.Rewrite(ctx context.Context, in entry.Input, failures []string) (entry.Draft, error)

## cli/internal/cmd/init.go d12718682a08
F: 实现 idx init：写项目配置、维护 AGENTS.md 指针，可选装卸 git pre-commit 钩子。
S: 钩子内写死 idx 绝对路径且不解析软链，否则升级后钩子指向已删文件 @installHook
S: 钩子内写死本次运行的 idx 绝对路径且不解析软链，取不到就拒绝安装 @installHook

## cli/internal/cmd/init_test.go 1326ce69c702
F: 测试 idx init 写配置与装钩子的行为
A: TestInit_WritesIDXTolm(t *testing.T); TestInit_ExistingConfigUntouched(t *testing.T); TestInit_NoCommitProduced(t *testing.T); TestInit_HookInstalled(t *testing.T); TestInit_Hook_缺失或不可执行时放行(t *testing.T); TestInit_Hook_不依赖PATH(t *testing.T); TestShellQuote(t *testing.T); TestInit_HookIdempotent(t *testing.T); TestInit_HookRefusesForeignHook(t *testing.T); TestInit_HookOff(t *testing.T); TestInit_HookOnNonGitIsExit2(t *testing.T); TestInit_ConflictingHookFlags(t *testing.T); TestInit_WorktreeHookLandsInGitDir(t *testing.T); TestInitAndRepos_Dispatched(t *testing.T)…（另有 1 个声明，见源文件）
S: 钩子必须落在 git 给出的 common-dir 路径，per-worktree git-dir 下的钩子不会被执行 @hookScriptFor
S: 钩子须写死 os.Executable() 绝对路径，裸调 idx 在剥离 PATH 时 exit 127 会永久挡住提交 @hookScriptFor

## cli/internal/cmd/json.go 6a80baf79e3a
F: 组装 `idx status --json` 的 JSON 信封与 data 字段，复用文本模式同源统计。
R: [[cli/docs/plan/M2-端到端演练.py]], [[cli/docs/plan/M2.5-端到端演练.py]], [[cli/docs/research/proto/analyze.py]], [[cli/docs/research/proto/analyze2.py]], [[cli/docs/research/proto/bench.py]], [[cli/docs/research/proto/bench_cloud.py]], [[cli/docs/research/proto/bench_p01.py]], [[cli/docs/research/proto/determinism.py]], [[cli/docs/research/proto/dirsrc.py]], [[cli/docs/research/proto/flen_sweep.py]], [[cli/docs/research/proto/idx.py]], [[cli/docs/research/proto/keepfix.py]], [[cli/docs/research/proto/keepfix2.py]], [[cli/docs/research/proto/real_scan.py]], [[cli/docs/research/proto/replay_p01.py]], [[cli/docs/research/proto/verify_fix.py]], [[cli/internal/extract/testdata/auth/client.py]]
S: 前置门不过的五种状态须给 data，命令级失败才给 data:null @statusDataFor
S: 前置门不过的五种状态必须给 data，命令级失败才给 data:null @statusDataFor

## cli/internal/cmd/json_test.go a51e47b1f10b
F: 校验 status --json 的冻结 schema、退出码与文本模式同源。
A: TestStatusJSONClean(t *testing.T); TestStatusJSONStale(t *testing.T); TestStatusJSONOverdue(t *testing.T); TestStatusJSONNotIndexed(t *testing.T); TestStatusJSONCorruptMarker(t *testing.T); TestStatusJSONUnverifiable(t *testing.T); TestStatusJSONIgnoresWhyAndExcluded(t *testing.T); TestStatusJSONWorktreeSameSchema(t *testing.T); TestStatusJSONCountsMatchTextMode(t *testing.T); TestStatusJSONUnreadableStateFile(t *testing.T); TestStatusJSONGoldenClean(t *testing.T); TestStatusJSONWrongExtTopMatchesText(t *testing.T); TestStatusJSONGoldenStale(t *testing.T)…（另有 6 个声明，见源文件）
S: 文本与 JSON 的计数必须同源，禁止两处各算一遍 @TestStatusJSONCountsMatchTextMode

## cli/internal/cmd/perf_test.go 0f3456509cdc
F: 无 VCS 目录与 file:// clone 仓库上 status 冷热路径的性能验收测试，含夹具构造与独立 cov 指纹校验。
A: TestDirStatusPerformance(t *testing.T); TestStatusPerformanceOnClonedRepo(t *testing.T)
S: 性能夹具必须钉住 IDX_CONFIG_DIR，否则会读开发者真实配置并对数千文件发请求 @TestDirStatusPerformance
S: 冷路径测量前须删掉 .idx 缓存，否则量到的是页缓存而非无缓存路径 @TestDirStatusPerformance

## cli/internal/cmd/project.go 8a3680073ca2
F: 装配项目根与数据源及覆盖规则和索引，供各命令复用。
S: 标记损坏不得退化成"无标记"，否则漂移检测静默失效 @markerErr
S: 标记损坏不得退化为无标记，否则漂移检测静默失效 @markerErr

## cli/internal/cmd/read.go 86a680addbbb
F: 实现 idx read 命令：逐路径判定新鲜度并原样输出索引条目字节。
S: 明细行顺序必须等于命令行参数顺序，不能按索引顺序 @classifyRequested

## cli/internal/cmd/relation.go cf6a0b9c9db4
F: 把导入集合解析成 R 字段的正向引用与反向引用，纯函数、结果稳定可复现。
S: 点号命名空间必须按路径后缀匹配，前缀匹配会全部落空 @resolveDotted
S: Go 分支须在相对导入之前返回，否则源码里的 "./x" 会被误解析 @resolve

## cli/internal/cmd/relation_test.go d4a493a9d3f0
F: relation_test.go 验证关系解析、计划分类与二进制检测等核心逻辑。
A: TestRelation_Go模块内导入解析到目录下全部文件(t *testing.T); TestRelation_Go标准库与外部包落空(t *testing.T); TestRelation_无goMod时Go导入一律落空(t *testing.T); TestRelation_TS相对导入按字面路径命中(t *testing.T); TestRelation_Java点号命名空间映射到同名文件(t *testing.T); TestRelation_自引用被排除(t *testing.T); TestRelation_截断到上限且稳定(t *testing.T); TestRelation_merge与parse往返(t *testing.T); TestRelation_readGoModule(t *testing.T); TestPlanFor_C0到C4的动作表(t *testing.T); TestIsBinary_只看头8KB(t *testing.T)
S: 二进制检测只看头 8KB 窗口，窗口外 NUL 不触发 @binarySniffBytes

## cli/internal/cmd/repos.go f3dce3f7f18c
F: 实现 `idx repos` 总览命令，逐仓库输出状态行并汇总 exit code，兼分发 `repos rm`。
S: 覆盖判定链不得调用工作区谓词或逐文件摘要，否则破坏 G4 成本纪律 @coverageRow

## cli/internal/cmd/repos_rm.go 3d556a6f0f94
F: 实现 `idx repos rm`，从本机仓库清单移除条目并清理本地状态目录。
S: 重名歧义时绝不能猜，必须报错让用户改用完整路径 @resolveRemoveTargets
S: 删除前必须校验状态目录基名只能是 idx 或 .idx @purgeRepoState

## cli/internal/cmd/repos_rm_test.go 8d8a9073ebfb
F: 测试 `idx repos rm` 的删除语义、配置字节保持与状态目录清理。
A: TestReposRm_ByName(t *testing.T); TestReposRm_ByPathAndKeepState(t *testing.T); TestReposRm_MultipleTargets(t *testing.T); TestReposRm_AmbiguousName(t *testing.T); TestReposRm_NotFound(t *testing.T); TestReposRm_MissingPathStillRemovable(t *testing.T); TestReposRm_Usage(t *testing.T); TestRepos_BareStillLists(t *testing.T); TestReposRm_DirBackendOverride(t *testing.T); TestReposRm_DuplicatePath(t *testing.T)

## cli/internal/cmd/repos_test.go 1848653ef436
F: 验证 idx repos 命令的输出格式与退出码。
A: TestRepos_CleanDriftAndMissing(t *testing.T); TestRepos_ExitCodePrecedence(t *testing.T); TestRepos_NoConfig(t *testing.T); TestRepos_ConfigErrorIsExit2(t *testing.T); TestRepos_SubprocessBudget(t *testing.T); TestRepos_DirBackendHasNoSubprocess(t *testing.T); TestRepos_NameFallsBackToBaseName(t *testing.T); TestRepos_TildeExpanded(t *testing.T)

## cli/internal/cmd/status.go 027562b01e44
F: 实现 idx status 命令：前置门校验后做漂移集合运算，输出文本或 JSON 报告。

## cli/internal/cmd/status_state_test.go 28414a960fe5
F: 验证 status --why 明细输出与状态文件损坏时的降级行为
A: TestStatusWhyGateBreakdownAndIntegrity(t *testing.T); TestStatusWhyRetiredTruncatedAndUncertain(t *testing.T); TestStatusWhyBrokenStateFiles(t *testing.T); TestStatusWhyNoStateFiles(t *testing.T); TestStatusWhyOnlyRetiredBroken(t *testing.T)
S: 损坏状态文件时 GATE 格须为 ? 而非 0，不可当没问题 @TestStatusWhyBrokenStateFiles

## cli/internal/cmd/svn_test.go 8045e34bb1b9
F: 用真实 svn 工作副本端到端验证 CLI 与 svn backend 的接线。
A: TestSVNBackend_CLI全链路(t *testing.T); TestSVNBackend_覆盖集合只含受版本控制的文件(t *testing.T); TestSVNBackend_子目录调用锚定到工作副本根(t *testing.T); TestSVNBackend_普通文件以link开头不被当成符号链接(t *testing.T)

## cli/internal/cmd/sync.go 7e5e1591d1d9
F: 实现 idx sync 增量索引：以 INDEX.md 标记为基线，只重做变化文件并写出带正文的条目。

## cli/internal/cmd/sync_test.go 9c3236722649
F: 为 sync 与 build 命令提供端到端测试夹具与用例。
A: TestSync_Build产完整条目且增量只动漂移文件(t *testing.T); TestSync_缓存命中不发请求(t *testing.T); TestSync_闸门丢弃单条S不影响标记(t *testing.T); TestSync_整文件失败时一个字节都不写(t *testing.T); TestBuild_未配置模型时写骨架条目(t *testing.T); TestSync_All在OVERDUE下可用(t *testing.T); TestSync_Rev把标记指向指定提交(t *testing.T); TestSync_删除文件会移除条目(t *testing.T); TestSync_二进制文件只写摘要不生成正文(t *testing.T); TestSync_固定预算重写的输入含旧F(t *testing.T); TestSync_DirBackend全链路(t *testing.T); TestSync_无INDEX时提示先build(t *testing.T); TestModelStats_重写也要计数(t *testing.T); TestBuild_配置类失败要给可操作指引(t *testing.T)

## cli/internal/cmd/verify.go 5f3308716530
F: 实现 idx verify 提交门禁：覆盖谓词判定索引覆盖到 HEAD，另含 --deep 不变量与 --release 发布检查
S: --deep 的 exit code 只按可机械断言的 I1/I2/I3 算，六条运行间性质恒 UNVERIFIABLE 不参与 @deepExit
S: checkI1 刻意不用 snapshotCoverage，因 cachedWalk 会写 stat.tsv，--deep 必须零副作用 @checkI1

## cli/internal/cmd/verify_deep_test.go 8c4092c6943c
F: `idx verify --deep` 的端到端测试，钉住 G10 裁决与三种硬判据。
A: TestVerifyDeepCleanRepoExitsZero(t *testing.T); TestVerifyDeepCorruptAFailsWithExitOne(t *testing.T); TestVerifyDeepMissingStateFilesReportsI3Unverifiable(t *testing.T); TestVerifyDeepQuietSuppressesOutput(t *testing.T); TestVerifyDeepKeepsGateSemanticsWhenNotIndexed(t *testing.T); TestVerifyDeepWritesNothing(t *testing.T); TestVerifyDeepSkeletonEntryIsUnverifiable(t *testing.T); TestVerifyDeepReportsI2Violation(t *testing.T); TestVerifyDeepSkipsOrphanEntries(t *testing.T); TestVerifyDeepEmptyIndexIsUnverifiable(t *testing.T)…（另有 4 个声明，见源文件）
S: 空条目区或读不出内容须 UNVERIFIABLE，不许真空 PASS @TestVerifyDeepEmptyIndexIsUnverifiable

## cli/internal/cmd/verify_release_test.go acc452c4104f
F: 为 `idx verify --release` 提供端到端防回归测试，覆盖发布事故的四种硬判据。
A: TestVerifyReleaseClean(t *testing.T); TestVerifyReleaseBlocksTruncatedF(t *testing.T); TestVerifyReleaseRequiresIndex(t *testing.T); TestVerifyReleaseRejectsDeepCombination(t *testing.T)
S: F! 用例的期望是阻断而非放行，C0 路径复用旧正文不会自愈 @TestVerifyReleaseBlocksTruncatedF

## cli/internal/cmd/walk.go 6d04c25adccc
F: 遍历工作区求覆盖集合与摘要，为 dir 与 git 两条消费者提供缓存遍历结果。
S: 缓存只用于证伪，查不到基线仅致不命中，绝不能据此判定未变 @Unchanged
S: 非普通文件必须报错而非静默跳过，读 FIFO 会永久阻塞 @WalkDir

## cli/internal/coverage/classify.go 73b4d16ed694
F: 结构层排除分类：按 D5 优先级判定每个候选文件是否覆盖，并归入四桶统计。
A: Reason string; ReasonPath Reason = "路径排除"; ReasonMinified Reason = "压缩产物"; ReasonExt Reason = "后缀非白名单"; ReasonSize Reason = "超过体积上限"; Exclusion struct; ExtCount struct; Excluded struct; Excluded.Total() int; Rules.Classify(f source.FileMeta) (covered bool, ex *Exclusion); Rules.Evaluate(files []source.FileMeta) (covered []string, excluded Excluded); Rules.MatchDir(relDir string) string; ExtOf(rel string) string

## cli/internal/coverage/classify_test.go aecb461ff2ec
F: 覆盖分类规则的回归测试，钉住目录匹配、四桶互斥与预设默认关闭等语义。
A: TestClassify_DirRuleMatchesAnywhere(t *testing.T); TestClassify_StructuralRules(t *testing.T); TestClassify_UnknownSizeNotJudgedBySize(t *testing.T); TestClassify_SizeLimitIsInclusive(t *testing.T); TestClassify_GlobUsesBaseNameNotFullPath(t *testing.T); TestClassify_ZeroValueRules(t *testing.T); TestEvaluate_BucketInvariant(t *testing.T); TestEvaluate_WrongExtTop(t *testing.T); TestEvaluate_Sorted(t *testing.T); TestEvaluate_DeduplicatesInput(t *testing.T); TestEvaluate_PresetVendorLibs(t *testing.T); TestDefaultRules_NoFalsePositiveOnRealProjectPaths(t *testing.T)…（另有 3 个声明，见源文件）

## cli/internal/coverage/fingerprint_test.go c1997d7c88fd
F: 用独立规格字面量钉住内置默认规则集与指纹，防止规范化规则被无意改动。
A: TestDefaultRules_MatchesSpecLineByLine(t *testing.T); TestFingerprint_MatchesSpecLiteral(t *testing.T); TestFingerprint_OrderAndDuplicateInsensitive(t *testing.T); TestFingerprint_ChangesWithEachDimension(t *testing.T); TestFingerprint_NeverPhysicalPath(t *testing.T); TestValidate(t *testing.T); TestValidate_NamesLegalForms(t *testing.T); TestFingerprintStable(t *testing.T)
S: 指纹有意变更时须同步更新 specFingerprint 与行数/后缀/排除计数 @TestFingerprintStable

## cli/internal/coverage/rules.go 1ad1f890d860
F: 纯函数层，判定索引覆盖集合与排除原因，并算规则指纹。
A: StateDirRule = "<state-dir>/"; DefaultMaxFileBytes int64 = 256 * 1024; Rules struct; DefaultRules() Rules; Rules.Fingerprint() string; Rules.Validate() error
S: 改 defaultExtensions 即改规格，旧索引全部判 OVERDUE @defaultExtensions
S: 根锚定排除不进 Exclude 但必须参与 cov 指纹 @rootExclude

## cli/internal/coverage/toml.go e589d6598ff9
F: 解析项目根目录 .idx.toml 覆盖规则，做领域校验并叠加到内置默认。
A: ConfigFileName = ".idx.toml"; LoadRules(root string) (Rules, error)

## cli/internal/coverage/toml_test.go 908212d5b063
F: 校验 .idx.toml 加载规则，钉住默认值、替换与追加语义及报错行号。
A: TestLoadRules_NoFileUsesBuiltinDefaults(t *testing.T); TestLoadRules_SpecExample(t *testing.T); TestLoadRules_WhitelistReplacesNotAppends(t *testing.T); TestLoadRules_ExcludeAppends(t *testing.T); TestLoadRules_OmittedKeysKeepDefaults(t *testing.T); TestLoadRules_NormalizesExtensions(t *testing.T); TestLoadRules_PresetForms(t *testing.T); TestLoadRules_CommentsAndEmptyFile(t *testing.T); TestLoadRules_UnreadableFileIsError(t *testing.T); TestLoadRules_SyntaxErrors(t *testing.T); TestLoadRules_ValueErrors(t *testing.T); TestLoadRules_MultiLineArrayLineNumbers(t *testing.T)…（另有 2 个声明，见源文件）

## cli/internal/doccheck/doc.go 38825e5970c1
F: 把文档事实钉在代码上的测试包，覆盖包清单与链接等。
S: 每条断言必须同时查正向与反向，只查一侧会漏掉文档瞎写 @doccheck

## cli/internal/doccheck/doccheck_test.go 8728f2e346c1
F: 校验文档与代码一致性的测试集。
A: Test包清单与文档一致(t *testing.T); Test命令面与文档一致(t *testing.T); Test配置键与文档一致(t *testing.T); Test退出码与PRD一致(t *testing.T); TestMCP工具描述与冻结文档一致(t *testing.T); Test数字事实源存在且门槛一致(t *testing.T); Test文档相对链接可解析(t *testing.T)
S: 退出码契约必须独立于代码手写，不能从 cli.go 推导 @exitCodeContract

## cli/internal/drift/classify_test.go 01a8287c471d
F: 用规格文本手写期望值，钉死 Classify 的七条判定规则、空切片口径与 Drifted 语义。
A: TestClassify_七条判定规则(t *testing.T); TestClassify_空输入输出必须非nil(t *testing.T); TestClassify_签名里没有前置门字段(t *testing.T); TestClassify_DigestMissing必是Stale子集(t *testing.T); TestReport_Drifted只由Stale决定(t *testing.T); TestStatus常量取值(t *testing.T)

## cli/internal/drift/drift.go 97dbf513e7ea
F: 纯函数漂移判定包，做标记自洽性前置门与集合内漂移分类，零 IO。
A: Status string; Clean Status = "CLEAN"; Stale Status = "STALE"; Unverifiable Status = "UNVERIFIABLE"; Overdue Status = "OVERDUE"; Breach int; BreachNone Breach = iota; BreachNotIndexed; BreachCorrupt; BreachBackendMismatch; BreachOverdue; BreachUnverifiable; Verdict struct; PrecheckInput struct; Precheck(in PrecheckInput) Verdict; Input struct; Report struct; Classify(in Input) Report; Report.Drifted() bool
S: 标记或当前配置的 model/prompt 为空时不参与判定，空不等于变更 @changedModelField

## cli/internal/drift/precheck_test.go 5e18db180299
F: 逐字节钉住 Precheck 六条门禁文案、判定优先级与 stdout/stderr 分工的规格测试。
A: TestPrecheck_六条文案逐字节(t *testing.T); TestPrecheck_stdout与stderr分工(t *testing.T); TestPrecheck_文案用全角括号与半角竖线(t *testing.T); TestBreach常量互异(t *testing.T)

## cli/internal/entry/contract_test.go 6b29e63f7a69
F: 编译期钉住 entry 包冻结签名与结构体字段，防远端漂移。
A: TestFrozenStructFields(t *testing.T); TestErrFNoCJKIsSentinel(t *testing.T); TestFrozenGateNames(t *testing.T)

## cli/internal/entry/gate.go a0735e8fdfc0
F: 实现锚点闸门 G1/G2 与主类型识别，供生成与保留共用同一判据。
A: SItem struct; Item struct; Veto struct; IdentifierRe = `^[A-Za-z_][A-Za-z0-9_]*$`; SourceHas(src []byte, anchor string) bool; CheckAnchor(src []byte, anchor, mainType string) (Veto, bool); Keep(src []byte, path, anchor string) bool; SplitSLine(line string) (text, anchor string); MainType(src []byte, path string) string
S: SplitSLine 不得剥离锚点语法后缀，否则 §6 反例拦不住 @SplitSLine

## cli/internal/entry/gate_test.go 95fc17d24eff
F: 钉住 ARCHITECTURE §6 三条机械闸门与冻结签名的回归测试。
A: TestG1_AnchorMustExist(t *testing.T); TestG2_AnchorShape(t *testing.T); TestGateOrder_G1BeforeG2(t *testing.T); TestG2_AnchorTooCommon(t *testing.T); TestG2_AnchorIsMainType(t *testing.T); TestG1_TakesPrecedenceOverG2(t *testing.T); TestCheckAnchor_VetoCarriesBareAnchor(t *testing.T); TestSplitSLine(t *testing.T); TestMainType_SpecTable(t *testing.T); TestMainType_TopLevelMeansNoIndent(t *testing.T); TestTruncateWidth(t *testing.T); TestTruncateWidth_ResultIsValidUTF8Prefix(t *testing.T); TestSplitSLine_Empty(t *testing.T); TestVetoAndItemZeroValues(t *testing.T)…（另有 7 个声明，见源文件）
S: 期望值须与 §6 表格逐字一致，改动实现时不得顺手改测试期望 @TestMainType_SpecTable
S: G1 必须先于 G2 判定，否则 status --why 归因错误 @TestGateOrder_G1BeforeG2

## cli/internal/entry/keep_test.go 616b5bfef319
F: 钉住 Keep 保留判据的语义与边界，并验证 Upgrade 与 Keep 共用同一锚点闸门。
A: TestKeep_Matrix(t *testing.T); TestKeep_SharesCheckAnchorWithUpgrade(t *testing.T); TestKeep_AnchorEmptyIsNotAKeepQuestion(t *testing.T); TestKeep_DoesNotMutateSource(t *testing.T)

## cli/internal/entry/parse.go 94ca41d7858f
F: 解析模型两段式输出，提取职责与约束，F 缺失即整文件失败。
A: Draft struct; Parse(text string) (Draft, error)
S: 多行 F 须按序空格拼接，缺 S 段等同 S: NONE 而非失败 @Parse
S: 列表前缀只剥一层，`-- F:` 不认，避免误认解释文字 @Parse

## cli/internal/entry/parse_test.go 0f734457df09
F: 钉住 Parse 的冻结语义，防止实现漂移。
A: TestParse_SpecFormat(t *testing.T); TestParse_SNoneCaseInsensitive(t *testing.T); TestParse_IgnoresFencesAndProse(t *testing.T); TestParse_ListPrefixes(t *testing.T); TestParse_MissingF(t *testing.T); TestParse_FWithoutS(t *testing.T); TestParse_OnlyLeadingColon(t *testing.T); TestParse_CRLF(t *testing.T); TestParse_DuplicateFLines(t *testing.T); TestParse_ErrorsAreNonNilAndDescriptive(t *testing.T)
S: 多行 F 行按空格拼接而非丢弃，此读法规格未定义 @TestParse_DuplicateFLines
S: 缺 S 段视为空列表而非整文件失败，此读法规格未明说 @TestParse_FWithoutS

## cli/internal/entry/upgrade.go 226bfa2520b6
F: 升级流程的闸门编排器：跑 F/S 格式约束与 G1/G2 锚点校验，产出可写入条目。
A: MaxFWidth = 100; Input struct; Rewriter interface; Upgrade(ctx context.Context, rw Rewriter, in Input) (Item, []Veto, error)
S: 去重键须为含锚点的渲染行且含被丢弃项，否则 --all 幂等性失效 @placeDraftS
S: 去重键须为含锚点的渲染行，只比文本会破坏 --all 幂等 @placeDraftS

## cli/internal/entry/upgrade_test.go d32cd6151a26
F: 钉住 Upgrade 的闸门与升级语义，覆盖 F 长度上限、S 条数与长度、锚点校验、Retained 合并去重及幂等性。
A: stubRewriter.Rewrite(_ context.Context, in Input, failures []string) (Draft, error); TestF_LengthBudget(t *testing.T); TestF_TruncationIsValidPrefix(t *testing.T); TestF_TruncationAtClauseThroughUpgrade(t *testing.T); TestG3_ThreeStepUpgrade(t *testing.T); TestG3_RewriteFeedbackNonEmpty(t *testing.T); TestUpgrade_S4Count(t *testing.T); TestUpgrade_S3Length(t *testing.T); TestUpgrade_Retained(t *testing.T); TestUpgrade_RetainedUncertainStaysUncertain(t *testing.T); TestUpgrade_GatesApplyToModelS(t *testing.T); TestUpgrade_G2c_ExactMatchOnly(t *testing.T)…（另有 16 个声明，见源文件）

## cli/internal/entry/width.go 53ff884c8146
F: 按显示宽度判定与截断条目文本，供长度预算与闸门使用。
A: Width(s string) int
S: 半角片假名区 U+FF61–U+FF9F 夹在全角区块中，整段按 ≥U+FF00 判宽会误算 @isWide
S: 子句落点须在半程之后，否则剥尾后可能只剩关键词，须回退按宽度截断 @truncateAtClause

## cli/internal/entry/width_test.go 9c6e1ae30d16
F: 钉住显示宽度判据（CJK/全角=2、其余=1）与子句边界截断规则的测试。
A: TestWidth_HandComputed(t *testing.T); TestWidth_HalfwidthPunctIsOne(t *testing.T); TestWidth_LengthBudgetIsDisplayWidthNotRuneCount(t *testing.T); TestWidth_Additive(t *testing.T); TestTruncateAtClause(t *testing.T)
S: 半角片假名区 FF61–FF9F 夹在全角区中，不能按"≥U+FF00 即 2"整段判定 @TestWidth_HalfwidthPunctIsOne
S: 截断落点须落在最后一个子句边界且剥掉结尾分隔符，边界过前或裁空时回退按宽度截断 @truncateAtClause

## cli/internal/extract/classify.go 809eeb2912ba
F: 按 D25 顺序把一次内容变更判定为 C1–C4 分类，C0 交由调用方处理。
A: Class int; C1 Class = iota; C2; C3; C4; Class.String() string; Classify(oldSrc, newSrc []byte, lang Lang, status byte) Class
S: 状态位 A/D/R 或 oldSrc 为空时直接返回 C4，不校验状态位与内容是否一致 @status
S: 任一侧声明抽取 uncertain 时必须在集合比较前降级为 C4 @uncertain

## cli/internal/extract/classify_test.go bafcc5f69adb
F: 为 Classify 五分类与 D25 优先级提供表驱动测试，钉死各语言分类边界与保守降级行为。
A: TestClassify_D25顺序(t *testing.T); TestClassify_判不准一律C4(t *testing.T); TestClassify_稳定(t *testing.T); TestClass_String(t *testing.T)

## cli/internal/extract/decl.go c9db81c451f2
F: 从源码抽取导出声明，生成 A 契约字段并做预算截断。
A: Exported(src []byte, lang Lang) []string; Contract(src []byte, lang Lang) string
S: 截断必须按声明边界且标注剩余条数，否则 I1 校验会对超长 A 全报 FAIL @trimContract

## cli/internal/extract/decl_a.go c739b524b15e
F: 用行级正则抽取 Go/Python/TS/JS 的公开声明，产出 A 的签名形态。
S: 组声明块内成员须按花括号深度 0 判定，否则 struct 字段会被误抄成假导出 @goGroupDecls
S: 方法签名须保留接收者类型，否则方法迁移会被误判为 C1 而非 C2 @goFuncDecl

## cli/internal/extract/decl_b.go e03cf02ffcc8
F: 为 Java/C#/Kotlin/Swift/Rust/Ruby/C/C++ 抽取导出声明，按各语言可见性规则过滤。
S: C# 的 internal 视为导出，因索引读者是同程序集 agent @isCSharpDecl

## cli/internal/extract/decl_other_test.go 61fdfddc265b
F: 覆盖 Kotlin/Rust/Ruby/C/C++/JS 等非 Go 语言导出声明的抽取测试与边界用例。
A: TestExported_其余语言(t *testing.T); TestExported_LangOther为空(t *testing.T); TestExported_边界(t *testing.T); TestExported_其余语言稳定(t *testing.T)

## cli/internal/extract/decl_sample_test.go f35b1c582deb
F: 用五语言真实样料手算断言 Exported/Contract 的导出集合、顺序与体积预算。
A: TestExported_五语言真实样料(t *testing.T); TestContract_形态(t *testing.T); TestExported_稳定且有序去重(t *testing.T); TestContract_预算(t *testing.T); TestContract_未超预算时一个字节都不动(t *testing.T)
S: 截断必须停在声明边界 `; ` 上，不得切开单条声明 @maxContractRunes

## cli/internal/extract/edge_test.go 0d1ed25a3a6c
F: 验证 Go/C#/TS 导出声明抽取与 Normalize 字符串边界处理的测试集。
A: TestExported_Go成组声明(t *testing.T); TestExported_Go接收者(t *testing.T); TestExported_CSharp(t *testing.T); TestExported_TS修饰符(t *testing.T); TestNormalize_字符串边界(t *testing.T); TestClassify_畸形声明降级C4(t *testing.T); TestNormalize_LangOther保留结构(t *testing.T); TestExported_跨行字符串里没有声明(t *testing.T)

## cli/internal/extract/imports.go 387e810686a9
F: 把各语言导入声明抽成排序去重的规范化集合，供 C3 判定与 R 正向使用。
A: Imports(src []byte, lang Lang) []string
S: 静态导入非通配形态须去掉末段成员，依赖是类而非成员 @collectJavaImports

## cli/internal/extract/imports_test.go 4d13b778fb72
F: 验证 Imports 对各语言导入语法的提取结果，覆盖去重、排序与注释字符串误报。
A: TestImports_Go(t *testing.T); TestImports_Python(t *testing.T); TestImports_TS(t *testing.T); TestImports_Java(t *testing.T); TestImports_其他语言(t *testing.T); TestImports_注释与字符串不误报(t *testing.T); TestImports_LangOther为空(t *testing.T); TestImports_稳定且有序(t *testing.T)
S: 静态导入依赖落在类上、按需导入去掉通配符，勿按字面截取 @TestImports_Java

## cli/internal/extract/lang.go 5ee760ed0569
F: 按扩展名判定源码语言，供抽取器选择对应语法规则。
A: Lang string; LangGo Lang = "go"; LangSwift Lang = "swift"; LangPython Lang = "python"; LangTS Lang = "typescript"; LangJS Lang = "javascript"; LangJava Lang = "java"; LangKotlin Lang = "kotlin"; LangRust Lang = "rust"; LangRuby Lang = "ruby"; LangC Lang = "c"; LangCPP Lang = "cpp"; LangCSharp Lang = "csharp"; LangOther Lang = "other"; Detect(filePath string) Lang
S: 后缀白名单须与 coverage 的 Rules.Extensions 同口径，否则代码文件 A/R 恒为空 @langByExt
S: 后缀判定须大小写不敏感，否则同一文件跨平台产出不同 A/R @Detect

## cli/internal/extract/lang_test.go b25174102efb
F: 校验 Detect 后缀判定与 Lang 字面量，并守住覆盖白名单对齐。
A: TestDetect_后缀判定(t *testing.T); TestDetect_无声明与未知后缀(t *testing.T); TestDetect_大小写不敏感(t *testing.T); TestLang_字面量(t *testing.T); TestDetect_与覆盖白名单对齐(t *testing.T)

## cli/internal/extract/lex.go 633ebbc0cd3e
F: 把源码转为可正则扫描的文本，字符串感知地剥离注释，保留行结构。
S: 跨行字符串内容置空仅用于按行扫描的声明/导入识别，不可用于 Normalize @codeScoped
S: 单行引号行尾未闭合须判为非字符串，否则会吞掉后续多行 @matchString

## cli/internal/extract/normalize.go 9c305bf00459
F: 对源码做去注释、去行首尾空白的归一化，供 C0 判据比较。
A: Normalize(src []byte, lang Lang) string
S: 行内空白不折叠，否则会误改字符串字面量内容造出假 C0 @Normalize
S: LangOther 只去行尾空白，保留空行与行首缩进 @LangOther

## cli/internal/extract/normalize_test.go 90394f3847b6
F: 验证 Normalize 对各语言注释与字符串的归一化行为，覆盖 C0 判据正反例、稳定性与边界。
A: TestNormalize_字面量(t *testing.T); TestNormalize_C0判据_仅注释与空白变化(t *testing.T); TestNormalize_非C0必须不等(t *testing.T); TestNormalize_稳定(t *testing.T); TestNormalize_边界(t *testing.T)

## cli/internal/extract/testdata/app/SampleController.java c7eb6f205cce
F: 样例控制器，演示订单列表查询与删除接口，供提取器测试用。
A: public class SampleController; public static final int MAX_PAGE_SIZE = 100; public SampleController(OrderService service); public List<Order> list(int page, int size); public void delete(String id, boolean force) throws IllegalStateException; protected boolean canDelete(String id)

## cli/internal/extract/testdata/app/SessionManager.swift 93d0b28f3c7d
F: 会话管理器，负责签发与校验会话令牌，并管理会话存储与过期时间。
A: public final class SessionManager; public var ttl: TimeInterval = 900; public init(store: SessionStore); public func issue(userID: String) throws -> Token; public protocol SessionStore; func load(_ id: String) -> Data?; func remove(_ id: String); public struct Token; public let value: String; public let expiresAt: Date; func makeDefaultManager() -> SessionManager
S: issue 生成的 Token 过期时间用当前时间而非 ttl 计算，ttl 实际未被使用 @ttl
S: revoke 为私有方法，外部无法直接调用，只能通过 store 间接移除 @revoke

## cli/internal/extract/testdata/auth/client.py fdd7d84b102c
F: 提供订单数据类与按 id 取单的客户端函数，供提取测试使用。
R: cli/internal/cmd/json.go
A: DEFAULT_TIMEOUT = 30; class Order; def total(self) -> int; def fetch_order(order_id: str, timeout: int = DEFAULT_TIMEOUT) -> Order; async def fetch_all(ids: list[str]) -> list[Order]

## cli/internal/extract/testdata/auth/session.go b10283bb4b4d
F: 提供会话 token 的签发与校验，并定义过期错误与内部吊销逻辑。
A: ErrExpired = errors.New("token expired"); Token struct; Session struct; Issuer struct; Issue(userID string) (Token, error); Issuer.Verify(t string) (Session, error)
S: tokenTTL 固定 15 分钟，签发与校验必须共用同一时钟源 @now
S: revoke 不导出，外部只能通过 Issuer 方法间接失效会话 @revoke

## cli/internal/extract/testdata/web/user_service.ts 4f3c14f9bf97
F: 提供用户查询与列表服务，封装仓库访问并导出工厂函数。
A: export interface User; export type UserID = string; export const MAX_PAGE = 100; export class UserService extends Base implements Service; export default function createUserService(repo: Repo): UserService; export async function listUsers(page = 1): Promise<User[]>

## cli/internal/indexfile/body.go 248016a1c976
F: 条目正文四段的写出与读回，保证写出去能原样读回来。
A: Body struct; SLine struct; NewEntryWithBody(path, digest string, b Body) (Entry, error); ParseBody(e Entry) Body

## cli/internal/indexfile/body_test.go 454c6676a8f8
F: 验证条目正文的序列化与解析：逐字节对齐 ARCHITECTURE §4 代码块，覆盖往返、非法输入与锚点形状。
A: TestNewEntryWithBody_与ARCHITECTURE_4代码块逐字节一致(t *testing.T); TestNewEntryWithBody_往返逐字段(t *testing.T); TestNewEntryWithBody_全空正文等价于NewEntry(t *testing.T); TestNewEntryWithBody_非法输入_报错且返回零值(t *testing.T); TestNewEntryWithBody_合法锚点边界(t *testing.T); TestNewEntryWithBody_路径变体往返(t *testing.T); TestParseBody_骨架条目_零值Body(t *testing.T); TestParseBody_六种行首与未知行(t *testing.T); TestParseBody_F截断(t *testing.T); TestParseBody_行内内容原样保留(t *testing.T); TestParseBody_重复字段取首个(t *testing.T); TestParseBody_锚点形状判定(t *testing.T); TestParseBody_CRLF行尾(t *testing.T); TestNewEntryWithBody_整份文档往返(t *testing.T)

## cli/internal/indexfile/doc.go fc644c9f2e7f
F: 负责 INDEX.md 写出侧：构造骨架条目与组装整份文档，与解析侧共用形状判据。
A: NewEntry(path, digest string) (Entry, error); FormatDoc(m Marker, entries []Entry) (string, error)
S: 条目摘要须匹配解析侧 entryDigestRE，否则写出读不回的条目 @entryDigestRE

## cli/internal/indexfile/doc_test.go 97c97d329b36
F: 测试 NewEntry 与 FormatDoc 的构造、序列化与往返契约，期望值均为手算字面量。
A: TestFormatDoc_往返两条目(t *testing.T); TestFormatDoc_往返零条目(t *testing.T); TestFormatDoc_输出字节精确(t *testing.T); TestFormatDoc_零条目输出字节精确(t *testing.T); TestFormatDoc_保留条目正文原样字节(t *testing.T); TestFormatDoc_幂等连算两次字节相同(t *testing.T); TestFormatDoc_不修改调用方切片(t *testing.T); TestFormatDoc_非法标记_报错且不返回半份文档(t *testing.T); TestNewEntry_合法(t *testing.T); TestNewEntry_非法摘要_报错(t *testing.T); TestNewEntry_与FormatEntries组合可被ParseEntries读回(t *testing.T); TestNewEntry_含空格路径在整份文档里往返(t *testing.T)
S: 期望值必须手抄自 ARCHITECTURE §4 与冻结文档，不得从被测实现反推 @wantMarkerLine

## cli/internal/indexfile/edge_test.go f96793c485ac
F: 验证索引标记解析器对缺字段、未知版本与非法取值的报错行为。
A: TestParseMarker_缺必填字段_必须报错(t *testing.T); TestParseMarker_版本不认识_必须报错(t *testing.T); TestParseMarker_边界情况(t *testing.T); TestParseMarker_v4_接受三种backend(t *testing.T); TestParseMarker_v4_未知backend必须报错(t *testing.T); TestParseMarker_v2标记必须报错(t *testing.T)

## cli/internal/indexfile/entries.go 152f11c40806
F: 解析与序列化 INDEX.md 条目块，提供路径查找与基线映射。
A: Entry struct; ParseEntries(text []byte) ([]Entry, error); Entry.HeaderPath() string; FormatEntries(entries []Entry) string; Doc struct; ParseDoc(text []byte) (Doc, error); Doc.Find(path string) (Entry, bool); Doc.Baselines() map[string]string
S: 非法摘要末段仍须留在 HeaderPath 里，否则含空格路径兜底找不回原文 @HeaderPath
S: Baselines 对空 Path 也建键，畸形条目须在 ORPHAN 可见而非被吞 @Baselines

## cli/internal/indexfile/entries_test.go 62855473ab9b
F: 测试 INDEX.md 条目区解析与序列化，钉住摘要拆分、Raw 原样与往返契约。
A: TestParseEntries_条目头解析(t *testing.T); TestParseEntries_块范围与Raw(t *testing.T); TestParseEntries_块内空行保留(t *testing.T); TestParseEntries_头紧跟头(t *testing.T); TestParseEntries_无条目文档(t *testing.T); TestParseEntries_CRLF(t *testing.T); TestFormatEntries_块间空行与末尾换行(t *testing.T); TestFormatEntries_空与单条目(t *testing.T); TestFormatEntries_按字段重建头行(t *testing.T); TestFormatEntries_Raw优先(t *testing.T); TestFormatEntries_往返逐字段相等(t *testing.T); TestFormatEntries_条目区逐字节稳定(t *testing.T); TestFormatEntries_重建条目往返(t *testing.T); TestParseEntries_全字段行原样保留(t *testing.T)…（另有 10 个声明，见源文件）

## cli/internal/indexfile/format_test.go d0055813e2df
F: 测试标记序列化与解析的往返一致性。
A: TestFormatMarker_往返一致(t *testing.T); TestFormatMarker_与规格示例逐字节一致(t *testing.T); TestFormatMarker_空字段被省略(t *testing.T); TestFormatMarker_拒绝写不出断言的标记(t *testing.T); TestFormatMarker_确定性(t *testing.T); TestFormatMarker_不能破坏注释边界(t *testing.T); TestFormatMarker_放进文档仍能解析(t *testing.T)

## cli/internal/indexfile/marker.go 09183c9df894
F: 定义 INDEX.md 头部机器标记的结构、版本语义与解析/序列化，是漂移检测的断言基础。
A: MarkerVersion = 4; Kind string; KindGit Kind = "git"; KindSVN Kind = "svn"; KindDir Kind = "dir"; Marker struct; ParseMarker(doc []byte) (Marker, bool, error); FormatMarker(m Marker) (string, error)
S: 标记正则须容忍畸形 JSON 与行首空白，否则静默退化为无标记 @markerRE
S: 序列化必须走 json.Marshal 的 HTML 转义，防 SrcID 穿出注释 @FormatMarker

## cli/internal/indexfile/marker_test.go 4ca0fba3c3c0
F: 测试 INDEX.md 机器标记的解析，覆盖合法、缺失与损坏三种情况。
A: TestParseMarker_有合法标记_返回全部字段(t *testing.T); TestParseMarker_没有标记_报告不存在且不报错(t *testing.T); TestParseMarker_标记JSON损坏_返回错误(t *testing.T)
S: 标记 JSON 损坏必须返回错误，绝不能静默当作"没有标记" @ParseMarker
S: 无标记是正常状态，ok=false 且 err=nil，调用方据此走全量建索引 @ParseMarker

## cli/internal/indexfile/state.go c798681459aa
F: 负责 rejected.tsv 与 retired.tsv 两个状态文件的追加写入与读回解析。
A: Rejected struct; Retired struct; AppendRejected(stateDir string, r Rejected) error; AppendRetired(stateDir string, r Retired) error; ReadRejected(stateDir string) ([]Rejected, error); ReadRetired(stateDir string) ([]Retired, error)
S: 转义表必须先替换反斜杠，否则后续替换产生的反斜杠会被重扫 @fieldEscaper
S: 测试通过替换 appendWrite 注入写失败，用完必须立即恢复 @appendWrite

## cli/internal/indexfile/state_test.go ccd3252cd57c
F: 测试状态文件读写格式与转义规则
A: TestAppendRejected_写入格式与规格一致(t *testing.T); TestAppendRetired_写入格式与规格一致(t *testing.T); TestAppendRead_含制表符与换行的原文原样读回(t *testing.T); TestAppendRead_Retired往返(t *testing.T); TestAppend_纯追加_已有行不动(t *testing.T); TestRead_文件不存在_返回nil且不报错(t *testing.T); TestRead_空文件_返回空且不报错(t *testing.T); TestRead_列数不符_报错(t *testing.T); TestRead_时间格式非法_报错(t *testing.T); TestReadRetired_列数不符_报错(t *testing.T); TestRead_文件不可读时报错(t *testing.T); TestAppend_写入失败时报错(t *testing.T); TestRead_未知转义_报错(t *testing.T); TestRead_空行与CRLF容错(t *testing.T); TestAppend_创建缺失的状态目录(t *testing.T)…（另有 5 个声明，见源文件）

## cli/internal/invariant/invariant.go ccb7831b6ad5
F: 纯函数包，逐条机械断言 INDEX.md 的 I1/I2/I3 不变量，其余六条固定报 Unverifiable。
A: Verdict int; Pass Verdict = iota; Fail; Unverifiable; Verdict.String() string; Finding struct; CheckA(entryA string, src []byte, lang extract.Lang) Finding; CheckI2(entries map[string]indexfile.Body) []Finding; CheckI3(retired []indexfile.Retired, rejected []indexfile.Rejected, stateFilesPresent bool) Finding; RuntimeOnly() []Finding
S: 状态文件不随克隆传播，缺失时必须报 Unverifiable 而非 Pass @CheckI3

## cli/internal/invariant/invariant_test.go d84ab274255c
F: 校验索引不变量 I1/I2/I3 并固定输出六条运行间性质的 UNVERIFIABLE 结论。
A: TestVerdict_字面量与零值(t *testing.T); TestCheckA_正例逐字相同即PASS(t *testing.T); TestCheckA_反例逐字不同即FAIL(t *testing.T); TestCheckA_条目无A而内容有声明即UNVERIFIABLE(t *testing.T); TestCheckA_两边都为空即PASS(t *testing.T); TestCheckA_内容为空但条目有A即FAIL(t *testing.T); TestCheckA_超长值在Detail里截断(t *testing.T); TestCheckA_确定性(t *testing.T); TestCheckI2_双射成立无违反(t *testing.T); TestCheckI2_正向有而反向缺即FAIL(t *testing.T); TestCheckI2_反向有而正向缺即FAIL(t *testing.T); TestCheckI2_对端不在索引里不报(t *testing.T); TestCheckI2_自引用(t *testing.T); TestCheckI2_方括号与正向同指(t *testing.T); TestCheckI2_空集合(t *testing.T)…（另有 9 个声明，见源文件）

## cli/internal/localcfg/localcfg.go 8afb970fcf5a
F: 读写本机 idx/config.toml，解析模型、缓存与仓库清单，供 CLI 读取。
A: Model struct; Repo struct; Config struct; Dir() string; Path() string; Load() (Config, error)
S: 未知段与未知键必须报错，不能静默忽略，否则用户误以为配置生效 @knownSections

## cli/internal/localcfg/localcfg_test.go eb5c60b9cd12
F: localcfg 包的测试，钉住配置目录优先级、TOML 解析语义与错误行号。
A: TestDir_Precedence(t *testing.T); TestDir_NoHomeAndLoad(t *testing.T); TestLoad_MissingFileIsNotAnError(t *testing.T); TestLoad_EmptyAndCommentOnly(t *testing.T); TestLoad_ModelSection(t *testing.T); TestLoad_SpecExample(t *testing.T); TestLoad_MultipleRepos(t *testing.T); TestLoad_Errors(t *testing.T); TestLoad_ReadError(t *testing.T); TestLoad_ErrorMentionsFilePath(t *testing.T); TestLoad_CommentsAndCRLF(t *testing.T); TestLoad_ArrayWhereScalarExpected(t *testing.T); TestAssign_RepoIndexOutOfRange(t *testing.T)

## cli/internal/localcfg/remove.go 6dd3c3337e29
F: 原位删除 config.toml 中指定下标的 [[repo]] 段，保留其余字节与注释。
A: RemoveRepos(remove []int) ([]Repo, error)

## cli/internal/localcfg/remove_test.go 037364322f53
F: 测试本机配置仓库段原位删除的字节级行为。
A: TestRemoveRepos_Middle(t *testing.T); TestRemoveRepos_FirstSection(t *testing.T); TestRemoveRepos_All(t *testing.T); TestRemoveRepos_KeepsCommentsOfNeighbour(t *testing.T); TestRemoveRepos_CRLF(t *testing.T); TestRemoveRepos_InvalidIndex(t *testing.T); TestRemoveRepos_MissingFile(t *testing.T); TestRemoveRepoBlocks_Dedupes(t *testing.T); TestRemoveRepoBlocks_NoTrailingNewline(t *testing.T)

## cli/internal/mcpserver/call.go a8257b344215
F: 把 MCP 工具调用翻译成 CLI 参数并包装结果。
S: exit 1 是"有漂移"结论而非工具错误，IsError 只在 code>=2 时为真 @IsError
S: read 的路径必须放在 `--` 之后，否则以 `-` 开头的路径会被当选项 @cliArgs

## cli/internal/mcpserver/fixture_test.go ab650edfe7c0
F: 为 mcpserver 测试提供临时 git 仓库夹具，用真实 build 生成索引。
S: 必须钉住 IDX_CONFIG_DIR，否则会读开发者真实配置并发起网络请求 @IDX_CONFIG_DIR
S: 临时路径必须 EvalSymlinks，否则 git 报告的仓库根与传入路径不一致 @evalSymlinks

## cli/internal/mcpserver/mcpserver.go c2f3776c3a89
F: 把 idx 读取层包装成 stdio JSON-RPC 的 MCP 服务端，仅做参数拼装与结果转发。
A: Run(msg []byte) ([]byte, bool); Serve(in io.Reader, out io.Writer) int
S: 通知绝不能回响应，否则客户端响应队列错位 @Run

## cli/internal/mcpserver/mcpserver_test.go 4e0f81042c88
F: 协议层测试：逐字节校验 MCP 帧、响应体与 JSON-RPC 错误码。
A: TestInitialize_逐字节(t *testing.T); TestInitialize_协议版本原样回显(t *testing.T); TestToolsList_逐字节(t *testing.T); TestToolsList_schema关键字段(t *testing.T); TestPing_回空结果(t *testing.T); Test通知不回响应(t *testing.T); Test未知方法_32601(t *testing.T); Test非法JSON_32700(t *testing.T); Test空行不产生响应(t *testing.T); Test每个响应都带id(t *testing.T); Test缺method_32600(t *testing.T)
S: 期望值须独立抄写规格，不得复用实现常量 @readDescription
S: 断言工具集恰为三个只读工具，禁写命令 @idx_sync

## cli/internal/mcpserver/serve_test.go 08e75f2c7371
F: 测试 Serve 的 stdio 会话帧与生命周期。
A: TestServe_多行会话(t *testing.T); TestServe_CRLF行尾(t *testing.T); TestServe_空输入立即返回(t *testing.T); TestServe_读错误返回非零(t *testing.T); TestServe_写错误返回非零(t *testing.T); failWriter.Write([]byte) (int, error); TestServe_端到端三个工具(t *testing.T); TestServe_超长响应的写出错(t *testing.T)

## cli/internal/mcpserver/tools.go fec4f0d0aa33
F: 定义 M4 对外暴露的三个只读工具（read/status/verify）的名称、描述与输入 schema。
S: 工具顺序与 schema 字节被测试逐字节断言，改动即破坏对外契约 @tools
S: 描述文本须吸收图例与边界口径，MCP 面拿不到 --why/--excluded @readToolDescription

## cli/internal/mcpserver/tools_test.go e80a32ee6401
F: 测试 tools/call 三个只读工具的真路径，期望值取自冻结 CLI 契约而非实现。
A: TestToolsCall_idxRead_第一行是新鲜度头(t *testing.T); TestToolsCall_idxRead_漂移时首行STALE且不算错误(t *testing.T); TestToolsCall_idxRead_多路径顺序(t *testing.T); TestToolsCall_idxStatus_裁决行加六行(t *testing.T); TestToolsCall_idxStatus_漂移时exit1不算错误(t *testing.T); TestToolsCall_idxVerify_漂移(t *testing.T); TestToolsCall_idxVerify_干净(t *testing.T); TestToolsCall_不存在的仓库_isError(t *testing.T); TestToolsCall_未建立索引的三种降级(t *testing.T); TestToolsCall_repo省略用工作目录(t *testing.T); TestToolsCall_未知工具_32602(t *testing.T); TestToolsCall_idxRead缺paths_32602(t *testing.T)…（另有 5 个声明，见源文件）

## cli/internal/modelfile/cache.go 09cfdc52df6a
F: 内容寻址缓存，按 sha256 键存取模型原始输出，跨进程复用避免重跑。
A: Key(contentSHA256, promptVersion, modelName string, attempt int) string; Cache struct; OpenCache(dir string) (*Cache, error); Cache.Get(key string) (string, bool); Cache.Put(key, text string) error
S: 键算法变更必须同步改 cacheKeyPrefix，否则旧键与新键混用 @cacheKeyPrefix

## cli/internal/modelfile/cache_test.go 727dba926d40
F: 验证缓存键与读写行为符合冻结规范。
A: TestKey_与冻结规范串的sha256一致(t *testing.T); TestKey_形状(t *testing.T); TestKey_attempt1与2不同(t *testing.T); TestCache_PutGet往返(t *testing.T); TestCache_目录0700文件0600(t *testing.T); TestCache_文件名与临时文件(t *testing.T); TestCache_损坏即未命中(t *testing.T); TestCache_正常值能读回(t *testing.T); TestCache_非法键(t *testing.T); TestOpenCache_空目录(t *testing.T); TestOpenCache_展开波浪号(t *testing.T); TestCache_Put写出的值形状(t *testing.T)

## cli/internal/modelfile/client.go aa7f62f2d2aa
F: 封装 OpenAI 兼容 chat/completions 调用，负责单次超时、指数退避重试与错误分类。
A: Request struct; Response struct; Usage struct; Client interface; OpenAI struct; NewOpenAI(cfg Config) (*OpenAI, error); OpenAI.Complete(ctx context.Context, req Request) (Response, error)
S: 空正文视为确定性配置错误不可重试，重试会重复烧钱 @Complete
S: 无 key 时不发 Authorization 头且不报错，降级决策由 cmd 层负责 @Complete

## cli/internal/modelfile/client_test.go 8e0df0e25c49
F: 打桩测试 OpenAI 客户端的请求体、认证、重试与超时行为。
A: TestOpenAI_请求体含写死参数(t *testing.T); TestOpenAI_请求体关键字段(t *testing.T); TestOpenAI_Authorization头(t *testing.T); TestOpenAI_响应解析(t *testing.T); TestOpenAI_超时与重试次数(t *testing.T); TestOpenAI_认证失败不重试(t *testing.T); TestOpenAI_重试后成功(t *testing.T); TestOpenAI_400不重试(t *testing.T); TestOpenAI_错误体截断(t *testing.T); TestOpenAI_畸形响应(t *testing.T); TestOpenAI_ctx取消(t *testing.T); TestNewOpenAI_默认值与校验(t *testing.T)

## cli/internal/modelfile/config.go 10e65987533a
F: 模型层配置的运行时默认值来源
A: Config struct
S: 零值即缺省，默认值只在此处补齐，localcfg 不做默认 @withDefaults

## cli/internal/modelfile/edge_test.go 3bd0dbe52312
F: 覆盖缓存与 OpenAI 客户端的边界与失败路径测试，确保错误可见而非静默降级。
A: TestCache_拒绝写入空文本(t *testing.T); TestCache_零值缓存(t *testing.T); TestCache_零值版本号补成当前版本(t *testing.T); TestCache_目标位置被目录占住(t *testing.T); TestOpenCache_展开裸波浪号(t *testing.T); TestOpenCache_主目录不可知(t *testing.T); TestOpenCache_父路径是文件(t *testing.T); TestNewGenerator_缓存目录不可用(t *testing.T); TestOpenAI_退避期间被取消(t *testing.T); TestOpenAI_响应体截断(t *testing.T); TestBackoffFor(t *testing.T); TestSleepCtx_非正时长(t *testing.T)
S: 零值 Cache 的 Get 必须当未命中、Put 必须报错，不能 nil 解引用 @Cache
S: 退避必须可被 ctx 取消打断，取消后不得再发请求 @backoffFor

## cli/internal/modelfile/generator.go ea7972049de4
F: 封装模型生成与内容寻址缓存，是 sync 获取 F/S 文本的唯一出口。
A: GenInput struct; Generator struct; Stats struct; Generator.Stats() Stats; NewGenerator(cfg Config) (*Generator, error); Generator.ModelName() string; Generator.Generate(ctx context.Context, in GenInput) (Response, error)

## cli/internal/modelfile/generator_test.go 72a2b8175b7b
F: 验证生成器缓存键与请求体契约的测试集。
A: TestGenerate_缓存命中服务器零请求(t *testing.T); TestGenerate_attempt必须在缓存键里(t *testing.T); TestGenerate_内容与模型都进键(t *testing.T); TestGenerate_缓存损坏后重新请求(t *testing.T); TestGenerate_用Put预置的条目也能命中(t *testing.T); TestGenerate_发出去的请求体(t *testing.T); TestGenerate_写入的缓存文件形状(t *testing.T); TestGenerate_attempt2写进缓存值(t *testing.T); TestGenerate_模型失败不留半份产物(t *testing.T); TestGenerate_缓存写失败必须上抛(t *testing.T); TestGenerator_ModelName(t *testing.T); TestNewGenerator_构造期校验(t *testing.T); TestNewGenerator_用默认缓存目录(t *testing.T); TestStats_失败也要计数且不收token(t *testing.T)

## cli/internal/modelfile/modelfile.go 0c6b176da483
F: 模型层：OpenAI 兼容客户端、内容寻址缓存与 prompt v1，把模型产物冻结在首次生成上。
S: 包边界禁止 import entry 与 localcfg，也不得引入配置判定 @package

## cli/internal/modelfile/prompt.go 73145dd8341a
F: 拼装发给模型的完整 user 消息，按固定段序组合基准段与各条件段。
A: PromptVersion = "v1"
S: 改 promptBase 文本必须同步改 PromptVersion，否则旧索引被误判为新 @PromptVersion

## cli/internal/modelfile/prompt_test.go dafb1e44b67d
F: 验证 prompt 渲染结果与冻结文档、实测基准脚本逐字节一致。
A: TestPrompt_基准段与实测基准逐字节一致(t *testing.T); TestPrompt_占位符替换逐字节(t *testing.T); TestPrompt_恒有的显示宽度段(t *testing.T); TestPrompt_固定预算重写段只在有旧F时出现(t *testing.T); TestPrompt_不要重复段只在有退役S时出现(t *testing.T); TestPrompt_失败反馈段只在有失败时出现(t *testing.T); TestPrompt_段序与冻结表一致(t *testing.T)
S: 基准段必须与 bench_cloud.py 的 PROMPT 逐字节一致，读不到该文件须直接失败 @benchCloudPROMPT

## cli/internal/source/dirsrc/contract_test.go c129d18de18f
F: dir backend 的契约测试，用共享 sourcetest 套件验证 dir 与 git 语义一致。
A: TestDirBackend_契约(t *testing.T)
S: 套件本身一行不改，放宽会让 git 护栏一起失效 @RunContract
S: Copy 必须用 cp -R 而非 -r，BSD 的 -r 会跟随链接致副本不忠实 @Copy

## cli/internal/source/dirsrc/dirsrc.go 22aa8868daa9
F: 无版本控制裸目录的 Source 后端，遍历工作区提供文件清单、摘要与变更判定。
A: Filter func(source.FileMeta) bool; Repo struct; Open(root string, filter Filter) (*Repo, error); Repo.Kind() source.Kind; Repo.Root() string; Repo.StateDir() string; Manifest(files []source.FileMeta) string; Repo.Identify(ctx context.Context) (string, error); Repo.Files(ctx context.Context, rev string) ([]source.FileMeta, error); Repo.Changed(ctx context.Context, idx source.Indexed) ([]string, error); Repo.CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error); Repo.Read(ctx context.Context, rev, path string) ([]byte, error)

## cli/internal/source/dirsrc/dirsrc_test.go b93dacf244b2
F: dirsrc 包内测试，钉死 dir 独有口径与基线前缀比较。
A: TestManifest_规范化形式与长度前缀(t *testing.T); TestManifest_空集合是空串的sha256(t *testing.T); TestManifest_按路径排序且可区分不同集合(t *testing.T); TestOpen_Root是物理路径且StateDir不创建(t *testing.T); TestOpen_非法根报错(t *testing.T); TestFiles_跳过状态目录并保持符号链接blob语义(t *testing.T); TestIdentify_是过滤通过文件的Manifest(t *testing.T); TestIdentify_nilFilter等于全部候选(t *testing.T); TestIdentify_跨cp副本一致且仍随内容变(t *testing.T); TestFiles与Read忽略rev(t *testing.T); TestChanged_三类变化且不过滤覆盖集合(t *testing.T); TestChanged_空srcId报错(t *testing.T); Test基线按前缀比较(t *testing.T); TestCoveredBy_只在覆盖集合内求值(t *testing.T)…（另有 7 个声明，见源文件）
S: 状态目录名单须与 sourcetest.walkProject 的 stateDirs 完全一致 @stateDirs

## cli/internal/source/gitrepo/gitrepo.go c3849541e891
F: git 后端，唯一调用 git 的地方，向上层提供 Source 接缝的仓库读写与比对能力。
A: Repo struct; Open(ctx context.Context, dir string) (*Repo, error); Repo.Root() string; Repo.GitDir() string; Repo.Kind() source.Kind; Repo.Identify(ctx context.Context) (string, error); Repo.Submodules(ctx context.Context, rev string) ([]string, error); Repo.Files(ctx context.Context, rev string) ([]source.FileMeta, error); Repo.Changed(ctx context.Context, idx source.Indexed) ([]string, error); Repo.StateDir() string; Repo.ChangedBetween(ctx context.Context, from, to string) ([]string, error)…（另有 5 个声明，见源文件）
S: 状态目录须基于 --absolute-git-dir，worktree 下 .git 是文件 @StateDir

## cli/internal/source/gitrepo/gitrepo_test.go a9ee838ffe48
F: git 后端契约测试，覆盖仓库解析、变更检测与探活边界。
A: TestGitBackend_契约(t *testing.T); TestGitBackend_从子目录调用结果一致(t *testing.T); TestGitBackend_worktree工作树可用(t *testing.T); TestGitBackend_根与状态目录由git解析(t *testing.T); TestGitBackend_空仓库报错(t *testing.T); TestChangedBetween_提交间精确且可归零(t *testing.T); TestChangedBetween_从子目录调用一致(t *testing.T); TestChangedBetween_参数缺失或提交不存在时报错(t *testing.T); TestHasCommit_正常提交与探活边界(t *testing.T); TestHasCommit_浅克隆的边界提交缺失(t *testing.T); TestHasCommit_amend与gc后旧提交消失(t *testing.T); TestStateDir_按gitdir解析且不创建(t *testing.T)

## cli/internal/source/gitrepo/status_test.go 61a42d58ec9b
F: 验证 git 状态解析契约的测试文件。
A: TestStatusBetween_五种状态位与命名改动的两段路径(t *testing.T); TestStatusBetween_同一提交无变化(t *testing.T); TestStatusBetween_参数缺失或提交不存在时报错(t *testing.T); TestStatusBetween_特殊路径原样输出(t *testing.T); TestStatusBetween_实现了可选接缝(t *testing.T)

## cli/internal/source/source.go d2edfc29ec8c
F: 定义索引对被索引对象的全部依赖接口，是 git/svn/dir 三后端的统一抽象。
A: Kind = indexfile.Kind; Submoduler interface; KindGit = indexfile.KindGit; KindSVN = indexfile.KindSVN; KindDir = indexfile.KindDir; Current = ""; FileMeta struct; Indexed struct; FileChange struct; ChangeDetail interface; Source interface
S: 可选能力须用类型断言探测，不得并入 Source 接口 @Submoduler
S: CoveredBy 语义按 backend 不同，契约测试须分开断言 @CoveredBy

## cli/internal/source/sourcetest/contract.go 4b72643fd476
F: 为 git/svn/dir 三个 backend 提供统一契约测试套件，定义固定语料与 Factory 原语。
A: FileMain = "main.go"; FileUtil = "pkg/util.go"; FileNote = "docs/note.md"; FileSpace = "src/my file.go"; FileCJK = "src/中文文件.go"; FileQuote = `src/qu"ote.go`; FileLink = "link.go"; Submodule = "vendor_sub"; NewFile = "new_feature.go"; Fixture() map[string]string; FixturePaths() []string; Factory struct; RunContract(t *testing.T, f Factory); Identify(t *testing.T, ctx context.Context, src source.Source) string; Files(t *testing.T, ctx context.Context, src source.Source, rev string) []source.FileMeta; PathsOf(metas []source.FileMeta) []string…（另有 1 个声明，见源文件）

## cli/internal/source/svnsrc/contract_test.go 773844fcc9ce
F: svn backend 的契约测试，用真实 svn 仓库验证 source 接口行为。
A: TestContract(t *testing.T)
S: 环境变量必须为 UTF-8 locale，LC_ALL=C 会让中文提交失败 @runToolT
S: Copy 必须从仓库 URL 重新 checkout，cp -r 会带走 .svn 使修订相同 @Copy

## cli/internal/source/svnsrc/internal_test.go 2f3dfc14f99b
F: 白盒测试 svnsrc 包内纯函数，钉住解析口径、路径校验与失败分支。
A: TestParseSvnversion(t *testing.T); TestBaselineMatches(t *testing.T); TestWithDefaultTimeout(t *testing.T); TestParseStatusXML(t *testing.T); TestRunTool_FailureModes(t *testing.T); TestRepo_AbsPathRejectsEscapes(t *testing.T); TestDigestOfPath_NonRegularFile(t *testing.T); TestOpen_WithoutPATH(t *testing.T); TestDigestOfPath_StatError(t *testing.T)
S: 越界路径必须在读盘前被拒，isFile/isDir 须退化为 false @absPath
S: 非普通文件与取不到 stat 必须报错，不存在路径返回空摘要 @digestOfPath

## cli/internal/source/svnsrc/perf_test.go aac957a688e5
F: 实测 svn 子进程性能并守住回归哨兵
A: TestPerf(t *testing.T)
S: 默认跳过，须设 IDX_SVN_PERF=1 才运行，避免拖慢常规测试 @TestPerf

## cli/internal/source/svnsrc/svnsrc.go 61fa45c851fa
F: svn 工作副本的 Source 后端，用 svnversion 最大修订做 src_id，枚举快照文件并判定覆盖。
A: Repo struct; Open(ctx context.Context, dir string) (*Repo, error); Repo.Root() string; Repo.URL() string; Repo.Kind() source.Kind; Repo.StateDir() string; Repo.Identify(ctx context.Context) (string, error); Repo.Files(ctx context.Context, rev string) ([]source.FileMeta, error); Repo.Changed(ctx context.Context, idx source.Indexed) ([]string, error); Repo.CoveredBy(ctx context.Context, idx source.Indexed, covered []string) (bool, error); Repo.Read(ctx context.Context, rev, path string) ([]byte, error)

## cli/internal/source/svnsrc/svnsrc_test.go e296c5b107d9
F: svnsrc 包的契约测试，覆盖打开、识别、枚举、变更、覆盖与读取。
A: TestKindAndStateDir(t *testing.T); TestOpen_NotAWorkingCopy(t *testing.T); TestOpen_NonASCIIPath(t *testing.T); TestOpen_NormalizesToWorkingCopyRoot(t *testing.T); TestIdentify_AdvancesOnCommitAndIgnoresWorktree(t *testing.T); TestIdentify_IsNotRootNodeRevision(t *testing.T); TestFiles_ExcludesUnversionedAndScheduledAdds(t *testing.T); TestFiles_MatchesFixtureExactly(t *testing.T); TestFiles_DigestIsContentSHA256(t *testing.T); TestFiles_SnapshotNotWorktree(t *testing.T); TestFiles_HistoricalRev(t *testing.T); TestChanged_DetectsSameSizeSameMtimeEdit(t *testing.T)…（另有 19 个声明，见源文件）
S: 期望摘要须来自独立事实源，不得用被测实现算 @wantDigestMain
S: 非 ASCII 路径测试要求进程无 locale 设置，否则跳过 @TestOpen_NonASCIIPath

## cli/internal/statcache/integration_test.go d6657fc17c6e
F: 验证 statcache 在真 git clone 态下的 racy 冷热路径与缓存损坏行为，结论须与 git 基线一致。
A: TestRacy冷路径_clone态两条路径结论一致(t *testing.T); Test缓存损坏只能变慢不改变结论(t *testing.T)
S: 克隆必须用 file:// 而非默认 --local，否则硬链不可达对象会让缺陷隐形 @gitClone

## cli/internal/statcache/statcache.go 31c619e8a979
F: 只用于证伪的 stat 缓存，跳过哈希加速 git diff，命中需四项全等且出 racy 窗口。
A: Record struct; Cache struct; Open(path string, kind indexfile.Kind) (*Cache, error); Cache.Lookup(path string) (Record, bool); Cache.Put(r Record); Cache.Save() error; Cache.Unchanged(path string, size, mtime int64, baseline string, now time.Time, granularity time.Duration) bool; FileSystemMTimeGranularity(dir string) (time.Duration, error); Hash(path string, kind indexfile.Kind) (string, error)
S: 摘要算法随 src_kind 变，git 存 blob sha1、svn/dir 存 sha256，两者不可混比 @Hash
S: 符号链接按 blob 语义存 readlink 结果，绝不跟随链接读目标 @Hash

## cli/internal/statcache/statcache_test.go c51d8584ae02
F: 测试 statcache 的读写与哈希行为。
A: TestOpen_不存在的文件返回空缓存(t *testing.T); TestOpen_路径为空或kind未知时报错(t *testing.T); TestOpen_读取错误必须上抛(t *testing.T); TestOpen_畸形行跳过(t *testing.T); TestSave_父目录不存在时自建(t *testing.T); TestCache零值可用(t *testing.T); TestSave_目录不可写时报错(t *testing.T); TestSave_格式冻结且按路径排序(t *testing.T); TestSave_原子替换不留tmp(t *testing.T); TestSave_失败路径(t *testing.T); TestUnchanged_四项全等逐项证伪(t *testing.T); TestUnchanged_摘要按基线长度前缀比对(t *testing.T); TestUnchanged_racy窗口内必须重新哈希(t *testing.T); TestFileSystemMTimeGranularity(t *testing.T); TestHash_git与lsTree同源(t *testing.T); TestHash_dir与svn用sha256(t *testing.T)…（另有 1 个声明，见源文件）

## cli/internal/tomlx/tomlx.go 21118887ae38
F: 最小 TOML 子集扫描器，为 config.toml 与 .idx.toml 提供带行号的解析。
A: Kind int; KindString Kind = iota; KindInt; KindBool; KindStringArray; ArrayItem struct; Item struct; Section struct; Doc struct; Error struct; Error.Error() string; Scan(text string) ([]Item, error); Parse(text string) (Doc, error)

## cli/internal/tomlx/tomlx_test.go 80363fcd636a
F: tomlx 解析器测试集，钉住解析形状、错误行号与 TOML 子集边界。
A: TestParse_Shape(t *testing.T); TestParse_ScanIsThinWrapper(t *testing.T); TestParse_CommentsAndWhitespace(t *testing.T); TestParse_StringEscapes(t *testing.T); TestParse_StringArray(t *testing.T); TestParse_CRLF(t *testing.T); TestParse_Values(t *testing.T); TestParse_SyntaxErrors(t *testing.T); TestParse_ArraySectionInstances(t *testing.T); TestError_Format(t *testing.T); TestParse_KeyCharacters(t *testing.T)
S: 期望行号须独立手数，不得用被测实现反推 @TestParse_Shape
S: 期望行号须手数或独立工具得出，不得从被测实现反推 @wantSections

## cli/internal/version/version.go 5b177bcd86f9
F: 产品版本号的唯一来源，供 CLI 与 MCP 两个出口读取。
A: Version = "0.0.1"
S: 改动 Version 等于声明一次发布，开发期提交不得修改 @Version

## cli/skills/idx/SKILL.md e631d9ec6dbe
F: 教 agent 用 idx 命令读项目索引并判读新鲜度裁决。
S: 密钥只在 DSH 凭据库，直接跑 build/sync 会 401 退出 @DEEPSEEK_API_KEY

## plugin/dsh-idx/README.md e9c2b7630b3f
F: 按工作区接入 idx 索引，注册原生工具与提示段，回合结束按预算自动同步。
S: 家目录与文件系统根必须拒绝自动启用，否则覆盖集合过大且按文件计费 @normalizeRoot
S: 家目录与文件系统根拒绝自动启用，建索引按文件计费 @normalizeRoot

## plugin/dsh-idx/cordis.patch.yml b6379676f239
F: 将 dsh-idx 的 host 半边插入 profile 的 host 组合，client 半边由 package.json 自动加载。
S: 新增条目 id 必须与 package.json 的 dsh.client 声明一致，否则 client 半边不会加载 @id

## plugin/dsh-idx/lib/agentbind.js b4329eed1969
F: 将 idx 配置绑定到 agent，注册提示段与三个原生工具，并负责幂等重绑与回收。
R: plugin/dsh-idx/lib/prompt.js, plugin/dsh-idx/lib/scope.js, plugin/dsh-idx/lib/tools.js, [[plugin/dsh-idx/lib/index.js]], [[plugin/dsh-idx/test/agentbind.test.js]]
A: export function effectiveCwdOf(ctx, agent); export function createAgentBinder({ ctx, store, cli, definePromise = Promise.resolve((tool) => tool), logger })
S: 插件卸载不会自动销毁 agent.ctx 上的注册，必须靠 disposeAll 清账 @disposeAll

## plugin/dsh-idx/lib/budget.js e1ccc4ba3f57
F: 按工作区估算并落盘每日花费账，为预算守卫提供上界判断与记账。
R: [[plugin/dsh-idx/lib/index.js]], [[plugin/dsh-idx/lib/rpc.js]], [[plugin/dsh-idx/test/budget.test.js]]
A: export const PRICE_PER_MTOK = Object.freeze({ input: 1, output: 4 }); export const BUDGET_VERSION = 2; export function estimateCostYuan({ tokensIn = 0, tokensOut = 0 } = {}); export function createBudget({ dshHome, logger, now = () => new Date() } = {})
S: 临时文件名需带 pid 与自增序号，否则并发写撞名 rename 报 ENOENT @tmpSeq

## plugin/dsh-idx/lib/client.js c7eb7b3d509c
F: 设置页索引面板的浏览器端界面，渲染工作区卡片并调用面板 RPC。
R: [[plugin/dsh-idx/test/client.test.js]]
A: exports.apply = apply; exports.inject = ['slots']; exports.__logic = { shortenPath, baseName, shortTime, money, MODES, summarizeLog }

## plugin/dsh-idx/lib/config.js 28ddf50ae5a1
F: 负责 dsh-idx 全局默认与项目覆盖两级配置的读取合并及原子写入。
R: plugin/dsh-idx/lib/scope.js, [[plugin/dsh-idx/lib/index.js]], [[plugin/dsh-idx/test/agentbind.test.js]]
A: export const CONFIG_VERSION = 1; export const MODES = Object.freeze(['off', 'manual', 'auto']); export const DEFAULT_ENTRY = Object.freeze({ mode: 'off', shared: false, autoSync: true, dailyBudgetYuan: 5, maxFilesPerTurn: 100, }); export const DEFAULT_MODE = 'off'; export function normalizeEntry(raw, where = 'workspace'); export function mergeEntries(base, over, where = 'project'); export function createConfigStore({ dshHome, logger } = {})
S: 项目层只覆盖显式写过的字段，缺省值不得物化，否则删除显式配置失效 @mergeEntries
S: 项目层只覆盖显式写过的字段，缺省值不能物化，否则删除显式配置失去意义 @mergeEntries

## plugin/dsh-idx/lib/freshness.js 90593010833b
F: 回合结束时按漂移与预算决定是否自动同步索引，并管理降级状态。
R: plugin/dsh-idx/lib/budget.js, plugin/dsh-idx/lib/idxcli.js, plugin/dsh-idx/lib/rootlock.js, [[plugin/dsh-idx/lib/index.js]]
A: export const DEGRADE_AFTER = 3; export const YUAN_PER_FILE = 0.006; export function createFreshness({ store, cli, credentials, budget, logger, lock = createRootLock(), log })

## plugin/dsh-idx/lib/hint.js 3f83cad3b700
F: 读工具后置提示器，在模型读原文时追加索引条目提示，不改变结果语义。
R: [[plugin/dsh-idx/lib/index.js]]
A: export const HINT_CAP = 12; export const STATUS_TTL_MS = 60_000; export const HINT_PREFIX = '[idx]'; export function indexPathOf(root); export function parseIndexedPaths(text, root); export function readTargetsOf(args, root); export function appendTextBlock(content, text); export function buildHintText({ status, drift } = {}); export function createReadHint({ binder, store, cli, logger, cap = HINT_CAP, now = () => Date.now(), readFileImpl = readFile, statImpl = stat, } = const indexCache = new Map(); const statusCache = new Map(); const seenByAgent = new WeakMap()
S: 提示去重账本按 agent 对象弱引用存储，root 变化即重置，勿改为按 root 全局共享 @seenByAgent
S: 注入前必须跳过已带 value 的 decision，否则会覆盖下游替换结果 @inject

## plugin/dsh-idx/lib/idxcli.js 2f8be4f85c7e
F: 封装 idx 二进制的 spawn 调用层，统一超时、退出码语义与凭据注入。
R: [[plugin/dsh-idx/lib/index.js]], [[plugin/dsh-idx/lib/rpc.js]]
A: export const TIMEOUTS = Object.freeze({ status: 30_000, read: 30_000, verify: 60_000, sync: 15 * 60_000, build: 60 * 60_000, }); export function defaultBinPath({ env = process.env, home = homedir() } = {}); export const REQUIRED_F_TRUNCATE_LIMIT = 100; export function checkCapabilities(meta); export async function resolveCredential(source, name = 'DEEPSEEK_API_KEY'); export async function credentialEnv(source, name = 'DEEPSEEK_API_KEY'); export function parseSyncSummary(text); export function createIdxCli({ bin = defaultBinPath(), logger, spawnImpl = spawn } = {})
S: 凭据服务须传 getter 现取，apply 时可能尚未注册 @resolveCredential
S: 同步/建索引前须校验二进制 F 闸门能力，缺失即拒绝 @ensureCapabilities

## plugin/dsh-idx/lib/index.js 4a5c96cc1c4a
F: 插件入口，按工作区配置为 agent 注册 idx 工具与提示，并接线 RPC、自动同步与读提示。
R: plugin/dsh-idx/lib/agentbind.js, plugin/dsh-idx/lib/budget.js, plugin/dsh-idx/lib/config.js, plugin/dsh-idx/lib/freshness.js, plugin/dsh-idx/lib/hint.js, plugin/dsh-idx/lib/idxcli.js, plugin/dsh-idx/lib/log.js, plugin/dsh-idx/lib/rootlock.js, plugin/dsh-idx/lib/rpc.js
A: export const name = 'idx'; export const inject = ['tools', 'agents']; export function apply(ctx)
S: 凭据须每次现取，不可在 apply 时缓存，否则后注册的凭据服务永远不可见 @credentialsOf

## plugin/dsh-idx/lib/log.js 21fa7f0f1b6d
F: 提供跨工作区共用的当天索引日志，负责追加、读取与跨日重置。
R: [[plugin/dsh-idx/lib/index.js]], [[plugin/dsh-idx/test/log.test.js]]
A: export const LOG_KINDS = Object.freeze(['build', 'sync', 'error', 'note', 'drift']); export function createIndexLog({ dshHome, logger, now = () => new Date() } = {})

## plugin/dsh-idx/lib/prompt.js 173bcc5b7b3f
F: 为 idx 索引生成稳定的 system prompt 提示段文本，供模型了解只读工具用法。
R: [[plugin/dsh-idx/lib/agentbind.js]], [[plugin/dsh-idx/test/agentbind.test.js]]
A: export const SECTION_NAME = 'idx:index'; export const SECTION_ORDER = 300; export function buildSectionText({ root })
S: 段文本必须保持稳定，任何变动都会使整段前缀缓存作废 @buildSectionText
S: 段内不得写入 CLEAN/STALE 或覆盖文件数等每次同步会变的值 @buildSectionText

## plugin/dsh-idx/lib/rootlock.js 924a992294c0
F: 提供项目根级互斥锁，确保同一仓库同时只有一个同步或建索引进程。
R: [[plugin/dsh-idx/lib/index.js]], [[plugin/dsh-idx/lib/rpc.js]], [[plugin/dsh-idx/test/rootlock.test.js]]
A: export function createRootLock()
S: release 必须传入与获取时相同的 owner，否则锁不会被释放 @release
S: tryAcquire 不等待不排队，拿不到须由上层决定重试或提示 @tryAcquire

## plugin/dsh-idx/lib/rpc.js 021a6852992b
F: 面板 RPC 方法表与同源路由注册，管工作区配置、同步/建索引后台任务与删除。
R: plugin/dsh-idx/lib/budget.js, plugin/dsh-idx/lib/idxcli.js, plugin/dsh-idx/lib/rootlock.js, plugin/dsh-idx/lib/scope.js, plugin/dsh-idx/lib/state.js, [[plugin/dsh-idx/lib/index.js]]
A: export const RPC_PATH = '/api/idx/rpc'; export function createRpcMethods({ ctx, store, cli, budget, freshness, credentials, onConfigChanged, logger, lock = createRootLock(), log, removeState = removeStateDir }); export function registerRpcSurface({ ctx, methods, logger })
S: 后台任务记账须在任务内完成，不能放在 HTTP 请求生命周期里 @runSyncJob
S: 删除工作区后项目层 .dsh/idx.json 仍可生效，须如实回报 @effectiveMode

## plugin/dsh-idx/lib/scope.js 309c7e006b63
F: 判定项目根并拦截过宽根目录，为插件自动启用提供安全闸。
R: [[plugin/dsh-idx/lib/agentbind.js]], [[plugin/dsh-idx/lib/config.js]], [[plugin/dsh-idx/lib/rpc.js]], [[plugin/dsh-idx/test/config.test.js]], [[plugin/dsh-idx/test/scope.test.js]]
A: export function normalizeRoot(path); export function projectRootOf(cwd, { exists = existsSync } = {}); export function assertSafeRoot(root, { home = homedir() } = {}); export function looksVersioned(root)
S: 无标记时须返回规范化后的 cwd 本身，不能返回空或上层目录 @projectRootOf

## plugin/dsh-idx/lib/state.js 8fec253bd28f
F: 定位并删除工作区本地索引状态目录，供面板删除工作区使用。
R: [[plugin/dsh-idx/lib/rpc.js]], [[plugin/dsh-idx/test/state.test.js]]
A: export async function stateDirOf(root, { git = runGit } = {}); export async function removeStateDir(root, { git = runGit } = {})
S: 状态目录基名只允许 idx 或 .idx，定位出错时须跳过而非递归删除 @removeStateDir
S: git 仓库若 .idx.toml 声明 backend="dir"，状态目录是 <root>/.idx 而非 git 目录下 @declaresDirBackend

## plugin/dsh-idx/lib/tools.js 1bdc19d69a7d
F: 定义 idx_status/idx_read/idx_verify 三个原生工具的模型侧契约与文本渲染。
R: [[plugin/dsh-idx/lib/agentbind.js]], [[plugin/dsh-idx/test/agentbind.test.js]]
A: export const TOOL_NAMES = Object.freeze({ status: 'idx_status', read: 'idx_read', verify: 'idx_verify', }); export function renderStatus(data); export function createToolDefinitions({ root, cli, define = (tool) => tool })
S: 工具不抛异常表达业务结果，未建索引与漂移须作为文本返回 @execute
S: 状态文本须声明只比提交不含未提交改动，否则模型误读为新鲜 @renderStatus

## plugin/dsh-idx/locale/en.json 80b4c4bf1faf
F: 提供 idx 插件在英文环境下的界面标题与功能描述文案。

## plugin/dsh-idx/locale/zh.json 457893ddfd16
F: 提供 idx 插件的中文元数据，声明标题与按工作区开关索引的说明。

## plugin/dsh-idx/package.json b1aba018595b
F: dsh-idx 插件包元数据与导出入口，声明 web 客户端注入与打包补丁。
S: dsh.client.inject 列出的两个 UI 包名改动需与宿主实际包名一致，写错不会报错只是插槽静默失效 @inject

## plugin/dsh-idx/test/agentbind.test.js cbf6ffa13239
F: 测试 agent 绑定器注册与解绑行为。
R: plugin/dsh-idx/lib/agentbind.js, plugin/dsh-idx/lib/config.js, plugin/dsh-idx/lib/prompt.js, plugin/dsh-idx/lib/tools.js
S: 安全闸不过时须回收旧注册，不能残留指向旧项目 @assertSafeRoot

## plugin/dsh-idx/test/budget.test.js 4493aca8d399
F: 测试预算模块的分账与跨日重置及旧账本迁移。
R: plugin/dsh-idx/lib/budget.js

## plugin/dsh-idx/test/client.test.js 90a7c8d2f1fa
F: 为 client 浏览器 bundle 提供最小 window/react 替身并测试 __logic 纯函数。
R: plugin/dsh-idx/lib/client.js

## plugin/dsh-idx/test/config.test.js a024d1a076eb
F: 测试配置模块的归一化与读写删行为。
R: plugin/dsh-idx/lib/scope.js

## plugin/dsh-idx/test/freshness.test.js 5a9ce80bdfd4
F: 校验回合末新鲜度自动同步的降级、单飞与记账行为。
R: plugin/dsh-idx/lib/freshness.js, plugin/dsh-idx/lib/rootlock.js

## plugin/dsh-idx/test/hint.test.js 838f7c64c084
F: 为 read 工具结果追加索引提示的测试，覆盖去重与缓存行为。

## plugin/dsh-idx/test/idxcli.test.js 742fe35e4dc3
F: 为 idxcli 模块提供单元测试，覆盖汇总行解析与 status/sync 退出码及凭据解析。
R: plugin/dsh-idx/lib/idxcli.js
S: run 的 spawn 同步抛错路径须返回 code -1，避免引用未初始化 timer @spawnImpl

## plugin/dsh-idx/test/log.test.js aa951a224fbf
F: 为索引日志模块提供单元测试，覆盖追加、跨日、并发与字段兜底。
R: plugin/dsh-idx/lib/log.js
S: 跨日判定依赖注入的 now，测试用假时钟推进日期，真实时钟下无法复现清空行为 @now

## plugin/dsh-idx/test/rootlock.test.js e61574eb25ee
F: 验证根锁的互斥与按持有者释放语义，确保同根单持有、异根互不影响。
R: plugin/dsh-idx/lib/rootlock.js
S: release 必须校验持有者身份，否则会误删他人锁 @release

## plugin/dsh-idx/test/rpc.test.js 5023ddf433fc
F: 为 RPC 方法表提供纯逻辑单元测试，覆盖校验、字段白名单与后台任务单飞。
R: plugin/dsh-idx/lib/budget.js, plugin/dsh-idx/lib/config.js, plugin/dsh-idx/lib/freshness.js, plugin/dsh-idx/lib/rootlock.js, plugin/dsh-idx/lib/rpc.js, plugin/dsh-idx/lib/scope.js
S: 测试依赖假 cli 的 meta.capabilities 能力守卫，缺失时 freshness 会拒绝同步 @capabilities

## plugin/dsh-idx/test/scope.test.js ad5b4c1a56fd
F: 测试 scope 模块的项目根解析、根目录安全校验与路径规范化行为。
R: plugin/dsh-idx/lib/scope.js

## plugin/dsh-idx/test/state.test.js 22f0e8d89ee0
F: 测试 stateDirOf 与 removeStateDir 的目录解析、git 探测与清理边界。
R: plugin/dsh-idx/lib/state.js
