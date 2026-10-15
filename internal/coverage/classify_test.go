package coverage

import (
	"reflect"
	"strings"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
)

// rulesWith 在内置默认之上追加排除规则，避免从零构造 Rules 时漏掉内置表。
func rulesWith(exclude ...string) Rules {
	r := DefaultRules()
	r.Exclude = append(r.Exclude, exclude...)
	return r
}

func meta(path string, size int64) source.FileMeta {
	return source.FileMeta{Path: path, Size: size}
}

// TestClassify_DirRuleMatchesAnywhere 是目录规则语义的**定案回归**（Lead 裁决）：
// 规则的目录段序列在路径的目录段序列中**任意位置连续出现**即命中，不要求从根开始。
//
// 依据是 §9.1.1 的实测数据——它只能在这个语义下成立：
//
//   - 877 个自有前端文件在 `src/main/webapp/WEB-INF/static/` **之下**
//   - 662 个库文件里 197 个 `.java` 在 `com/example/app/echarts/` **之下**
//
// 从根前缀语义下这两条规则命中 0 个，与文档自己记录的数字矛盾。
func TestClassify_DirRuleMatchesAnywhere(t *testing.T) {
	// 内建目录规则：单仓/单体工程里 native_modules 与 dist 常常埋在子包里。
	builtin := DefaultRules()
	builtinCases := []struct {
		path string
		rule string
	}{
		{"packages/a/node_modules/x.js", "node_modules/"},
		{"packages/a/dist/y.js", "dist/"},
		{"modules/web/src/target/classes/A.class", "target/"},
		{"third_party/zlib/zlib.c", "third_party/"},
		{"a/b/.git/config", ".git/"},
		{"apps/ui/DerivedData/Build/x.swift", "DerivedData/"},
	}
	for _, c := range builtinCases {
		covered, ex := builtin.Classify(meta(c.path, 100))
		if covered || ex == nil || ex.Reason != ReasonPath || ex.Rule != c.rule {
			t.Errorf("Classify(%q) = covered=%v ex=%+v, want 路径排除命中 %q", c.path, covered, ex, c.rule)
		}
	}

	// 用户规则：§9.1.1 的原样复现——`WEB-INF/static/` 必须命中深路径里的自有前端代码。
	user := rulesWith("WEB-INF/static/")
	covered, ex := user.Classify(meta("src/main/webapp/WEB-INF/static/app.js", 100))
	if covered || ex == nil || ex.Rule != "WEB-INF/static/" {
		t.Errorf("WEB-INF/static/ 未命中深路径：covered=%v ex=%+v", covered, ex)
	}

	// 预设：开启后 `echarts/` 命中 `com/example/app/echarts/` 下的 Java 源码。
	// 这正是 §9.1.1 记录的"启发式误杀 197 个 .java"——所以预设**默认不开**，
	// 只在用户显式打开后生效，且每条命中可列出。
	opened := DefaultRules()
	opened.Presets = []string{"vendor-libs"}
	victim := meta("src/main/java/com/example/app/echarts/Legend.java", 100)
	if covered, _ := DefaultRules().Classify(victim); !covered {
		t.Fatal("默认规则不该排除这份 Java 源码")
	}
	covered, ex = opened.Classify(victim)
	if covered || ex == nil || ex.Rule != "echarts/" {
		t.Errorf("开启 vendor-libs 后应命中 echarts/：covered=%v ex=%+v", covered, ex)
	}
}

// TestClassify_StructuralRules 是结构层的逐条判定表（§9.1 结构层表格）。
//
// 每条用例的期望都直接来自文档的规则描述，而不是从实现里反推。
func TestClassify_StructuralRules(t *testing.T) {
	rules := rulesWith("gen/")

	cases := []struct {
		name    string
		file    source.FileMeta
		covered bool
		reason  Reason
		rule    string
		why     string
	}{
		{"白名单内", meta("main.go", 100), true, "", "", "后缀在白名单、体积达标"},
		{"白名单内（大写后缀）", meta("Main.GO", 100), true, "", "", "后缀判定大小写不敏感（大小写不敏感文件系统上 .GO 就是 .go）"},
		{"目录规则：自身", meta("gen/a.go", 100), false, ReasonPath, "gen/", "gen/ 命中 gen 整棵子树"},
		{"目录规则：任意深度子树", meta("gen/sub/deep/a.go", 100), false, ReasonPath, "gen/", "整棵子树排除"},
		{"目录规则：路径中段（任意位置连续出现）", meta("a/gen/a.go", 100), false, ReasonPath, "gen/", "语义定案：不要求从根开始；§9.1.1 的 WEB-INF/static/ 与 echarts/ 都在深路径里"},
		{"目录规则：更深的中段", meta("a/b/gen/deep/a.go", 100), false, ReasonPath, "gen/", "连续目录段出现在任意位置都命中"},
		{"目录段边界必须对齐：genx", meta("genx/a.go", 100), true, "", "", "gen/ 匹配的是完整的目录段 gen，不是字符串前缀 genx"},
		{"目录段边界必须对齐：mygen", meta("mygen/a.go", 100), true, "", "", "mygen 不是 gen 段"},
		{"目录段边界必须对齐：agent", meta("agent/a.go", 100), true, "", "", "agent 不是 gen 段"},
		{"目录段边界必须对齐：gen2", meta("gen2/a.go", 100), true, "", "", "gen2 不是 gen 段"},
		{"node_modules", meta("node_modules/lib/a.js", 100), false, ReasonPath, "node_modules/", "约定外部依赖目录"},
		{"vendor", meta("vendor/a.go", 100), false, ReasonPath, "vendor/", "约定外部依赖目录"},
		{"bower_components", meta("bower_components/a.js", 100), false, ReasonPath, "bower_components/", "约定外部依赖目录"},
		{"third_party", meta("third_party/a.c", 100), false, ReasonPath, "third_party/", "约定外部依赖目录"},
		{"构建产物 build/", meta("build/a.go", 100), false, ReasonPath, "build/", "构建产物目录"},
		{"构建产物 dist/", meta("dist/main.js", 100), false, ReasonPath, "dist/", "构建产物目录"},
		{"构建产物 target/", meta("target/a.rs", 100), false, ReasonPath, "target/", "构建产物目录"},
		{"构建产物 DerivedData/", meta("DerivedData/a.swift", 100), false, ReasonPath, "DerivedData/", "Xcode 构建产物"},
		{"构建产物 .dart_tool/", meta(".dart_tool/package_config.json", 100), false, ReasonPath, ".dart_tool/", "Dart 工具目录"},
		{"VCS 元数据 .git/", meta(".git/config", 100), false, ReasonPath, ".git/", "VCS 元数据不是项目内容"},
		{"VCS 元数据 .svn/", meta(".svn/entries", 100), false, ReasonPath, ".svn/", "VCS 元数据不是项目内容"},
		{"VCS 元数据 .hg/", meta(".hg/store", 100), false, ReasonPath, ".hg/", "VCS 元数据不是项目内容"},
		{"agent 工作目录 .claude/", meta(".claude/settings.json", 100), false, ReasonPath, ".claude/", "agent 工作目录"},
		{"agent 工作目录 .qoder/", meta(".qoder/rules.md", 100), false, ReasonPath, ".qoder/", "agent 工作目录"},
		{"agent 工作目录 .cursor/", meta(".cursor/rules.md", 100), false, ReasonPath, ".cursor/", "agent 工作目录"},
		// 根锚定（M5 的 G3）：排除的是"本工具在项目根写的那个文件"，
		// **不是"任何叫 INDEX.md 的文件"**。真机验收里 RepoA 自己的 docs/INDEX.md
		// （它的资料索引）就是被旧的基名 glob 误杀的。
		{"索引自身（根）", meta("INDEX.md", 100), false, ReasonPath, "INDEX.md", "索引把自己索引进去 → 每次写入都改变下一行"},
		{"配置自身（根）", meta(".idx.toml", 100), false, ReasonPath, ".idx.toml", "改规则会同时改变集合与集合里的一个文件"},
		{"状态目录逻辑名", meta("<state-dir>/stat.tsv", 100), false, ReasonPath, StateDirRule, "写状态就会改变清单 → 自漂移"},
		// 反向（G3 的判据）：同名文件在别的深度**必须进覆盖集合**。
		// 真机验收里 RepoA 的 docs/INDEX.md 是它自己的资料索引（AGENTS.md 引用它），
		// 被旧的基名 glob 静默排除后，用户只看到"排除 1 个"。
		{"同名索引在子目录：进集合", meta("docs/INDEX.md", 100), true, "", "", "根锚定只排除根下的那个文件（M5 的 G3）"},
		{"同名配置在子目录：进集合", meta("sub/.idx.toml", 100), true, "", "", "同上：排除的是本工具写在项目根的那一份"},
		{"压缩产物 *.min.js", meta("app.min.js", 100), false, ReasonMinified, "*.min.js", "后缀白名单挡不住它（合法的 .js）"},
		{"压缩产物大小写不敏感", meta("app.MIN.JS", 100), false, ReasonMinified, "*.min.js", "压缩产物判定大小写不敏感"},
		{"压缩产物任意深度", meta("static/js/app.min.css", 100), false, ReasonMinified, "*.min.css", "基名 glob 匹配任意深度"},
		{"路径排除优先于压缩产物（D5）", meta("node_modules/app.min.js", 100), false, ReasonPath, "node_modules/", "四桶必须互斥，优先级按 D5"},
		{"后缀不在白名单", meta("logo.png", 100), false, ReasonExt, "", "本来就不该进索引的噪声"},
		{"无后缀", meta("LICENSE", 100), false, ReasonExt, "", "无后缀不在白名单"},
		{"点文件后缀不在白名单", meta(".gitignore", 100), false, ReasonExt, "", ".gitignore 的后缀是 gitignore"},
		{"后缀不在白名单优先于体积（D5）", meta("huge.png", 1<<20), false, ReasonExt, "", "D5：后缀非白名单 > 体积"},
		{"超过体积上限（后缀在白名单内）", meta("FileUtils.java", 757*1024), false, ReasonSize, "", "§9.1.2 的实测案例：被静默排除的代码文件最危险"},
		{"恰好等于上限不算超", meta("exact.go", DefaultMaxFileBytes), true, "", "", "≤ 上限即通过"},
		{"超限的压缩产物仍算压缩产物（D5）", meta("big.min.js", 1<<20), false, ReasonMinified, "*.min.js", "D5：压缩产物 > 体积"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			covered, ex := rules.Classify(c.file)
			if covered != c.covered {
				t.Fatalf("covered = %v, want %v（%s）", covered, c.covered, c.why)
			}
			if c.covered {
				if ex != nil {
					t.Fatalf("covered 的文件不应带排除原因：%+v", ex)
				}
				return
			}
			if ex == nil {
				t.Fatal("被排除的文件必须带原因（否则 status 无法报出来）")
			}
			if ex.Path != c.file.Path {
				t.Errorf("Exclusion.Path = %q, want %q", ex.Path, c.file.Path)
			}
			if ex.Reason != c.reason {
				t.Errorf("Reason = %q, want %q", ex.Reason, c.reason)
			}
			if ex.Rule != c.rule {
				t.Errorf("Rule = %q, want %q（命中清单要能指出是哪条规则）", ex.Rule, c.rule)
			}
		})
	}
}

// TestClassify_UnknownSizeNotJudgedBySize 钉住 size < 0 = 未知，不参与体积判定。
//
// 未知时**宁可收录也不排除**：误杀的代价是 agent 永久失明，而漏收只浪费一次调用（§9.1.1）。
func TestClassify_UnknownSizeNotJudgedBySize(t *testing.T) {
	rules := DefaultRules()
	for _, size := range []int64{-1, 0} {
		covered, ex := rules.Classify(meta("a.go", size))
		if !covered {
			t.Fatalf("size=%d 的文件被体积规则排除了（%+v）：未知体积不参与判定", size, ex)
		}
	}
}

// TestClassify_SizeLimitIsInclusive 钉住边界：正好等于上限通过，+1 才排除。
func TestClassify_SizeLimitIsInclusive(t *testing.T) {
	rules := DefaultRules()
	if covered, _ := rules.Classify(meta("a.go", rules.MaxFileBytes)); !covered {
		t.Error("size == 上限 应当通过")
	}
	covered, ex := rules.Classify(meta("a.go", rules.MaxFileBytes+1))
	if covered || ex == nil || ex.Reason != ReasonSize {
		t.Fatalf("size == 上限+1 应判体积超限，got covered=%v ex=%+v", covered, ex)
	}
}

// TestClassify_GlobUsesBaseNameNotFullPath 钉住基名 glob 的语义：
// 只匹配文件基名、匹配任意深度、**不跨 / **（§2.2 表格第 2 行）。
func TestClassify_GlobUsesBaseNameNotFullPath(t *testing.T) {
	// 把 bak 也放进白名单：这样"未被 *.pb.go 命中"才表现为 covered=true，
	// 否则它会被后缀规则挡掉，测不出 glob 本身的行为。
	rules := rulesWith("*.pb.go")
	rules.Extensions = append(rules.Extensions, "bak")

	cases := []struct {
		path    string
		covered bool
	}{
		{"api.pb.go", false},     // 基名命中
		{"x/y/api.pb.go", false}, // 任意深度
		{"api.pb.go.bak", true},  // 后缀不是 .pb.go（glob 不跨后缀）
		{"pb.go/x.go", true},     // 目录名里有 pb.go —— 目录不参与基名匹配
	}
	for _, c := range cases {
		got, ex := rules.Classify(meta(c.path, 10))
		if got != c.covered {
			t.Errorf("Classify(%q).covered = %v (ex=%+v), want %v", c.path, got, ex, c.covered)
		}
		if !c.covered && (ex == nil || ex.Rule != "*.pb.go") {
			t.Errorf("Classify(%q) 命中规则 = %+v, want *.pb.go", c.path, ex)
		}
	}
}

// TestClassify_ZeroValueRulesAreNotUsable 钉住"零值 Rules 不是一套有意义的规则"：
// 空白名单 → 一切都被判「后缀非白名单」；上限为 0 → 每个非空文件都被判超限。
// 所以调用方必须用 DefaultRules()/LoadRules()（README 与文档都这么要求）。
func TestClassify_ZeroValueRules(t *testing.T) {
	covered, ex := Rules{}.Classify(meta("a.go", 1))
	if covered || ex == nil || ex.Reason != ReasonExt {
		t.Fatalf("零值 Rules 应把所有文件判为后缀非白名单，got covered=%v ex=%+v", covered, ex)
	}

	// 只把上限设成 0：体积判定是兜底的那一层（D5 的最后一档）。
	onlySize := Rules{MaxFileBytes: 0, Extensions: []string{"go"}}
	covered, ex = onlySize.Classify(meta("a.go", 1))
	if covered || ex == nil || ex.Reason != ReasonSize {
		t.Fatalf("上限为 0 时应判体积超限，got covered=%v ex=%+v", covered, ex)
	}
	if covered, _ := onlySize.Classify(meta("a.go", 0)); !covered {
		t.Error("size=0 不应被判为超限")
	}
}

// TestEvaluate_BucketInvariant 是决策 D5 的**不变量测试**：
// 路径排除 > 压缩产物 > 后缀非白名单 > 超过体积上限，四桶互斥且计数之和
// 必须等于被排除总数——否则 §9.1.2 的"排除 27 个"对不上分项之和。
func TestEvaluate_BucketInvariant(t *testing.T) {
	files := []source.FileMeta{
		meta("main.go", 10),               // covered
		meta("docs.md", 10),               // covered
		meta("gen/a.go", 10),              // 路径排除（用户追加的 gen/）
		meta("node_modules/x.min.js", 10), // 路径排除（优先于压缩产物）
		meta("app.min.js", 10),            // 压缩产物
		meta("big.min.js", 1<<20),         // 压缩产物（优先于体积）
		meta("huge.go", 1<<20),            // 超过体积上限
		meta("logo.png", 10),              // 后缀非白名单
		meta("big.png", 1<<20),            // 后缀非白名单（优先于体积）
	}
	rules := rulesWith("gen/")

	covered, ex := rules.Evaluate(files)

	// 独立事实源：手算的分项计数。
	if len(covered) != 2 {
		t.Errorf("covered = %q, want 2 个（main.go, docs.md）", covered)
	}
	if len(ex.PathExcluded) != 2 {
		t.Errorf("PathExcluded = %+v, want 2 个", ex.PathExcluded)
	}
	if len(ex.Minified) != 2 {
		t.Errorf("Minified = %+v, want 2 个", ex.Minified)
	}
	if len(ex.OverSize) != 1 {
		t.Errorf("OverSize = %+v, want 1 个", ex.OverSize)
	}
	if ex.WrongExt != 2 {
		t.Errorf("WrongExt = %d, want 2", ex.WrongExt)
	}

	// 不变量①：四桶之和 == 被排除总数
	sum := len(ex.OverSize) + len(ex.Minified) + len(ex.PathExcluded) + ex.WrongExt
	if sum != len(files)-len(covered) {
		t.Fatalf("四桶计数之和 %d != 被排除总数 %d（Decision D5 的互斥性被破坏）", sum, len(files)-len(covered))
	}
	if got, want := ex.Total(), sum; got != want {
		t.Fatalf("Excluded.Total() = %d, want %d", got, want)
	}

	// 不变量②：每条路径恰好出现在一个桶或 covered 里。
	//
	// 例外是 WrongExt —— 按冻结的 Excluded 形状它**只有计数、不列明细**
	// （§9.1.2：那些文件本来就不该进索引，逐条报出来会淹没真正需要被看见的一类）。
	// 所以对它的断言是"只被计数、不出现在任何明细里"。
	seen := map[string]int{}
	for _, p := range covered {
		seen[p]++
	}
	for _, bucket := range [][]Exclusion{ex.PathExcluded, ex.Minified, ex.OverSize} {
		for _, e := range bucket {
			seen[e.Path]++
		}
	}
	for _, f := range files {
		_, one := rules.Classify(f)
		isWrongExt := one != nil && one.Reason == ReasonExt
		want := 1
		if isWrongExt {
			want = 0
		}
		if seen[f.Path] != want {
			t.Errorf("路径 %q 出现在 %d 处，want %d（wrongExt=%v）", f.Path, seen[f.Path], want, isWrongExt)
		}
	}
	// 反向：不应有任何路径被列为明细却不在输入里。
	for p := range seen {
		found := false
		for _, f := range files {
			if f.Path == p {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("排除明细里出现了输入之外的路径 %q", p)
		}
	}

	// 不变量③：桶里的每条都带原因与命中规则（§9.1.2 「列出每个被排除的文件及其命中的规则」）
	for _, bucket := range [][]Exclusion{ex.PathExcluded, ex.Minified, ex.OverSize} {
		for _, e := range bucket {
			if e.Reason == "" {
				t.Errorf("%q 的排除原因为空", e.Path)
			}
			if e.Rule == "" && e.Reason != ReasonSize {
				t.Errorf("%q 的原因 %q 应当能报出命中规则", e.Path, e.Reason)
			}
		}
	}
}

// TestEvaluate_WrongExtTop 钉住"后缀非白名单"的**分布**（2026-10-15 真机审查补）：
// 只给一个总数时，读者无法判断"这 163 个里有没有我的代码"——于是"索引里没有"
// 被读成"项目里没有"，而那正是 §9.1.2 要防的失败模式。分布是能回答这个问题的最小
// 信息，且**仍然不列文件名**（§9.1.2 拒绝的是噪声，不是信息）。
func TestEvaluate_WrongExtTop(t *testing.T) {
	files := []source.FileMeta{
		meta("a.png", 10), meta("b.png", 10), meta("c.png", 10), // .png 3
		meta("Info.plist", 10), meta("Ent.plist", 10), // .plist 2
		meta("x.xcconfig", 10), // 1
		meta("LICENSE", 10),    // 无后缀 1
		meta(".gitignore", 10), // 1
		meta("a.go", 10),       // covered，不进分布
	}
	_, ex := (DefaultRules()).Evaluate(files)

	if ex.WrongExt != 8 {
		t.Fatalf("WrongExt = %d, want 8", ex.WrongExt)
	}
	// 手算的期望：条数降序；同数（1）按后缀名升序 —— ""（无后缀）< gitignore < xcconfig。
	want := []ExtCount{{"png", 3}, {"plist", 2}, {"", 1}, {"gitignore", 1}, {"xcconfig", 1}}
	if !reflect.DeepEqual(ex.WrongExtTop, want) {
		t.Errorf("WrongExtTop = %+v，want %+v", ex.WrongExtTop, want)
	}
	if ex.WrongExtKinds != 5 {
		t.Errorf("WrongExtKinds = %d，want 5（不同后缀的种数）", ex.WrongExtKinds)
	}

	// 反面断言：分布项里**不许出现文件名或路径**（§9.1.2 拒绝的是噪声，不是信息）。
	for _, x := range ex.WrongExtTop {
		if strings.ContainsAny(x.Ext, "/.") {
			t.Errorf("分布项 %q 看着像路径或带点后缀——分布只报后缀标签", x.Ext)
		}
	}

	// 上限：种数超过 wrongExtTopN 时头部截断，但**种数照实报**（"其余 N 种"靠它算）。
	many := []source.FileMeta{
		meta("a.aaa", 10), meta("b.bbb", 10), meta("c.ccc", 10),
		meta("d.ddd", 10), meta("e.eee", 10), meta("f.fff", 10), meta("g.ggg", 10),
	}
	_, exMany := (DefaultRules()).Evaluate(many)
	if len(exMany.WrongExtTop) != wrongExtTopN {
		t.Errorf("头部长度 = %d，want 上限 %d", len(exMany.WrongExtTop), wrongExtTopN)
	}
	if exMany.WrongExtKinds != 7 {
		t.Errorf("WrongExtKinds = %d，want 7（种数不受头部上限影响）", exMany.WrongExtKinds)
	}
	sum := 0
	for _, x := range exMany.WrongExtTop {
		sum += x.N
	}
	if sum > exMany.WrongExt {
		t.Errorf("头部之和 %d > 总数 %d", sum, exMany.WrongExt)
	}
}

// TestEvaluate_Sorted 钉住输出的确定性：覆盖集合与各桶都按路径字典序排序
// （E2E 才能逐行断言，两次运行才能字节相同）。
func TestEvaluate_Sorted(t *testing.T) {
	files := []source.FileMeta{
		meta("z.go", 10),
		meta("a.go", 10),
		meta("m.min.js", 10),
		meta("b.min.js", 10),
		meta("q.png", 10),
	}
	covered, ex := (DefaultRules()).Evaluate(files)
	if !reflect.DeepEqual(covered, []string{"a.go", "z.go"}) {
		t.Errorf("covered = %q, want [a.go z.go]", covered)
	}
	if got := []string{ex.Minified[0].Path, ex.Minified[1].Path}; !reflect.DeepEqual(got, []string{"b.min.js", "m.min.js"}) {
		t.Errorf("Minified 未排序：%q", got)
	}
}

// TestEvaluate_DeduplicatesInput 钉住幂等：同一路径出现两次不会让计数翻倍
// （它直接参与集合运算，"排除 N 个"必须是个集合的基数）。
func TestEvaluate_DeduplicatesInput(t *testing.T) {
	files := []source.FileMeta{meta("a.go", 10), meta("a.go", 10), meta("b.min.js", 10), meta("b.min.js", 10)}
	covered, ex := (DefaultRules()).Evaluate(files)
	if !reflect.DeepEqual(covered, []string{"a.go"}) {
		t.Errorf("covered = %q, want [a.go]", covered)
	}
	if ex.Total() != 1 {
		t.Errorf("Total = %d, want 1", ex.Total())
	}
}

// TestEvaluate_PresetVendorLibs 钉住预设的两条要求：
// **默认不开**（§9.1.1）+ 开启后命中清单**逐条可列出**（§9.1.2 的可见性）。
func TestEvaluate_PresetVendorLibs(t *testing.T) {
	files := []source.FileMeta{
		meta("jquery/a.js", 10),
		meta("codemirror/b.js", 10),
		meta("pkg/echarts/c.js", 10), // 路径中段也命中（目录段序列任意位置连续出现）
		meta("main.go", 10),
	}

	// 默认：一个都不排除（启发式默认关闭——它会误杀含库名的自有代码）
	covered, ex := DefaultRules().Evaluate(files)
	if len(covered) != 4 || ex.Total() != 0 {
		t.Fatalf("默认规则排除了 %+v，preset 必须默认不开", ex)
	}

	// 开启预设：命中的逐条可列出，且带命中规则
	opened := DefaultRules()
	opened.Presets = []string{"vendor-libs"}
	covered, ex = opened.Evaluate(files)
	if !reflect.DeepEqual(covered, []string{"main.go"}) {
		t.Errorf("covered = %q, want [main.go]", covered)
	}
	if len(ex.PathExcluded) != 3 {
		t.Fatalf("PathExcluded = %+v, want 3 条（codemirror/、jquery/、echarts/）", ex.PathExcluded)
	}
	wantRules := map[string]string{
		"jquery/a.js":      "jquery/",
		"codemirror/b.js":  "codemirror/",
		"pkg/echarts/c.js": "echarts/",
	}
	for _, e := range ex.PathExcluded {
		if wantRules[e.Path] != e.Rule {
			t.Errorf("%q 命中规则 = %q, want %q", e.Path, e.Rule, wantRules[e.Path])
		}
	}
	// 预设进指纹：开了预设 cov 必须变，否则规则变更不可检出。
	if opened.Fingerprint() == DefaultRules().Fingerprint() {
		t.Error("开启预设后 cov 没变")
	}
}

// TestDefaultRules_NoFalsePositiveOnRealProjectPaths 是 PRD R10 的**误杀回归夹具**：
// 把真实工程（29,294 文件）里实测会被"库名规则"误杀的路径固化成夹具，
// 断言**默认规则一个都不排除**。
//
// 路径取自 docs/research/08-真实工程实测.md §2.1：
//
//   - `com/example/app/echarts/` 下的 Java 源码：那个工程有个 Java 包就叫
//     `com.example.app.echarts`（封装 ECharts），库名匹配会误杀 197 个 `.java`
//   - `WEB-INF/static/` 下的前端代码：它是这类 Java Web 工程存放**自有**前端
//     代码的地方，路径模式匹配会误杀 877 个文件
//   - 文件名像库的自有模板（`..._spread.html`）
//
// 这条夹具的判据是"默认表里**没有**任何按名字判定 vendor 的规则"（§9.1.1 的结论），
// 而不是"排得准"。库名规则只能是**可选预设**，且默认关闭。
func TestDefaultRules_NoFalsePositiveOnRealProjectPaths(t *testing.T) {
	paths := []string{
		"trunk/app/module_a/src/main/java/com/example/app/echarts/Legend.java",
		"trunk/app/module_a/src/main/java/com/example/app/echarts/Basic.java",
		"trunk/app/module_b/src/main/webapp/WEB-INF/static/flow/common_xy_judge.js",
		"trunk/app/module_b/src/main/webapp/WEB-INF/static/messages/messages.js",
		"trunk/app/module_b/src/main/webapp/template/reportDefinition_template_spread.html",
		"trunk/app/module_a/src/main/java/com/example/app/report/ReportService.java",
	}

	files := make([]source.FileMeta, 0, len(paths))
	for _, p := range paths {
		// 体积给远小于上限的值：这里要测的是**路径/后缀规则**不误杀。
		files = append(files, meta(p, 4*1024))
	}

	rules := DefaultRules()
	covered, _ := rules.Evaluate(files)
	if len(covered) != len(paths) {
		for _, f := range files {
			if ok, ex := rules.Classify(f); !ok {
				t.Errorf("默认规则排除了自有代码 %q（原因 %s，命中规则 %q）：这是 PRD R10 点名的误杀",
					f.Path, ex.Reason, ex.Rule)
			}
		}
		t.Fatalf("默认规则排除后只剩 %d 条，want %d 条全部覆盖", len(covered), len(paths))
	}

	// 反证：默认表里没有任何按名字判定 vendor 的规则，**装上预设就有了**——
	// 这正是 §9.1.1 记录的启发式误杀（`com/example/app/echarts/` 下的 197 个 `.java`），
	// 也是预设默认不开的唯一理由。两条断言一起才说明"默认安全 + 预设是知情选择"。
	opened := rulesWith()
	opened.Presets = []string{"vendor-libs"}
	_, openEx := opened.Evaluate(files)
	if openEx.Total() == 0 {
		t.Error("装上 vendor-libs 预设后一条都没命中：预设应当命中 com/example/app/echarts/ 这类深路径")
	}
	for _, e := range openEx.PathExcluded {
		if !strings.Contains(e.Path, "/echarts/") || e.Rule != "echarts/" {
			t.Errorf("预设命中项 %q（规则 %q）：预期只有 echarts/ 这一类（WEB-INF/static/ 不在预设词表里）", e.Path, e.Rule)
		}
	}
	// WEB-INF/static/ 下的自有前端代码**不在预设词表**里，开启预设也不该被排除。
	for _, e := range openEx.PathExcluded {
		if strings.Contains(e.Path, "WEB-INF/static/") {
			t.Errorf("预设排除了 WEB-INF/static/ 下的自有前端代码 %q：它不该在 vendor-libs 词表里", e.Path)
		}
	}
}

// TestMatchDir 钉住目录剪枝的语义（Lead 追加的冻结接口，语义按 Lead 裁决定案）。
//
// 语义（Lead 裁决定案）：规则的目录段序列在路径的目录段序列中**任意位置连续出现**
// 即命中——`gen/` 命中 `gen`、`gen/sub`、`a/gen`、`a/b/gen/deep`；
// 段边界必须对齐，`genx`/`mygen`/`agent`/`gen2` 都不命中。
// 基名 glob（不含 /）不参与目录剪枝。
func TestMatchDir(t *testing.T) {
	rules := rulesWith("gen/")
	opened := rulesWith()
	opened.Presets = []string{"vendor-libs"}

	cases := []struct {
		name  string
		rules Rules
		dir   string
		want  string
	}{
		{"目录自身", rules, "gen", "gen/"},
		{"子树", rules, "gen/sub", "gen/"},
		{"深层子树", rules, "gen/sub/deep", "gen/"},
		{"路径中段（定案语义）", rules, "a/gen", "gen/"},
		{"更深的中段", rules, "a/b/gen/deep", "gen/"},
		{"段边界：genx", rules, "genx", ""},
		{"段边界：mygen", rules, "mygen", ""},
		{"段边界：agent", rules, "agent", ""},
		{"段边界：gen2", rules, "gen2", ""},
		{"内建 VCS 目录", rules, ".git", ".git/"},
		{"内建 VCS 目录的子树", rules, ".git/objects", ".git/"},
		{"内建外部依赖目录", rules, "node_modules", "node_modules/"},
		{"内建目录在路径中段（monorepo）", rules, "packages/a/node_modules", "node_modules/"},
		{"内建构建产物目录", rules, "dist", "dist/"},
		{"内建构建产物在路径中段", rules, "packages/a/dist", "dist/"},
		{"状态目录逻辑名", rules, "<state-dir>", "<state-dir>/"},
		{"根目录", rules, "", ""},
		{"带尾部斜杠的入参也接受", rules, "gen/", "gen/"},
		{"大小写不敏感（大小写不敏感文件系统上 .GIT 就是 .git）", rules, ".GIT", ".git/"},
		{"基名 glob 不参与目录剪枝", rulesWith("*.min.js"), "app.min.js", ""},
		{"预设默认不开", rules, "jquery", ""},
		{"预设开启后参与剪枝", opened, "jquery", "jquery/"},
		{"预设开启后子树也剪", opened, "echarts/lib/js", "echarts/"},
		{"多规则同时命中时取规则表里靠前的那条（内建优先于预设）", opened, "echarts/build", "build/"},
		{"预设目录在路径中段（§9.1.1 的 com/example/app/echarts）", opened, "src/main/java/com/example/app/echarts", "echarts/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.rules.MatchDir(c.dir); got != c.want {
				t.Fatalf("MatchDir(%q) = %q, want %q", c.dir, got, c.want)
			}
		})
	}
}

// TestMatchDir_ReturnsRuleAsWritten 钉住返回的是规则**原文**：
// 命中清单要能被用户拿去改配置，所以不能返回归一化后的形态。
func TestMatchDir_ReturnsRuleAsWritten(t *testing.T) {
	r := rulesWith("WEB-INF/static/")
	if got := r.MatchDir("src/main/webapp/WEB-INF/static/js"); got != "WEB-INF/static/" {
		t.Fatalf("MatchDir = %q, want WEB-INF/static/（返回规则原文，且路径中段也命中）", got)
	}
}

// TestValidate_RejectsBadGlob 钉住"基名 glob 必须是合法 glob"：
// `[` 形态上是基名 glob，但 path.Match 会一直报 ErrBadPattern，
// 静默接受等于让这条规则永远不生效。
func TestValidate_RejectsBadGlob(t *testing.T) {
	err := Rules{MaxFileBytes: 1, Exclude: []string{"["}}.Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want error")
	}
	if !strings.Contains(err.Error(), "[") {
		t.Fatalf("错误信息 %q 未指出出错的规则", err.Error())
	}
}
