package indexfile

import (
	"strings"
	"testing"
)

// 切片 2：把标记序列化回 INDEX.md 首行。
//
// 方向是**往返**：解析出来的必须能原样写回去，写回去的必须能原样解析出来。
// 这条性质是承重的——标记是"源的函数"，同一个提交重跑一百次必须字节相同，
// 否则每次 sync 都产生一个 diff（实测会导致无限提交循环，见 docs/research/04 §12）。

const (
	testSrcID = "0123456789abcdef0123456789abcdef01234567"
	testCov   = "8f4b2c1d9e0a"
)

func TestFormatMarker_往返一致(t *testing.T) {
	cases := []struct {
		name string
		m    Marker
	}{
		{"git 全字段", Marker{Version: 4, SrcKind: KindGit, SrcID: testSrcID, Cov: testCov, Model: "deepseek-flash", Prompt: "v2"}},
		{"svn", Marker{Version: 4, SrcKind: KindSVN, SrcID: "12345", Cov: testCov}},
		{"dir", Marker{Version: 4, SrcKind: KindDir, SrcID: testSrcID, Cov: testCov}},
		{"模型名含中文", Marker{Version: 4, SrcKind: KindGit, SrcID: testSrcID, Cov: testCov, Model: "本地-qwen3", Prompt: "v2"}},
		{"src_id 含 JSON 特殊字符", Marker{Version: 4, SrcKind: KindDir, SrcID: `a"b\c<d>e`, Cov: testCov}},
		{"src_id 试图闭合注释", Marker{Version: 4, SrcKind: KindDir, SrcID: "x --> y", Cov: testCov}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			line, err := FormatMarker(c.m)
			if err != nil {
				t.Fatalf("合法标记不该报错，得到: %v", err)
			}
			got, ok, err := ParseMarker([]byte(line))
			if err != nil || !ok {
				t.Fatalf("序列化结果必须能被解析回来，得到 ok=%v err=%v，line=%q", ok, err, line)
			}
			if got != c.m {
				t.Errorf("往返后不一致:\n 得到 %+v\n 期望 %+v", got, c.m)
			}
		})
	}
}

// 期望值来自**规格文本**（ARCHITECTURE §4.1 的示例），不是从实现反推。
// 这条把字段名与**字段顺序**钉死：顺序是格式契约的一部分，改动就是格式变更。
func TestFormatMarker_与规格示例逐字节一致(t *testing.T) {
	m := Marker{
		Version: 4,
		SrcKind: KindGit,
		SrcID:   testSrcID,
		Cov:     testCov,
		Model:   "deepseek-flash",
		Prompt:  "v2",
	}
	want := `<!-- idx-state: {"v":4,"src_kind":"git","src_id":"0123456789abcdef0123456789abcdef01234567","cov":"8f4b2c1d9e0a","model":"deepseek-flash","prompt":"v2"} -->`

	got, err := FormatMarker(m)
	if err != nil {
		t.Fatalf("合法标记不该报错，得到: %v", err)
	}
	if got != want {
		t.Errorf("格式与规格不符:\n 得到 %s\n 期望 %s", got, want)
	}
}

// 空 model / prompt 省略，而不是写成 ""——标记每个克隆者都要读，空值没有信息量。
// src_id / src_kind / cov 没有"空值"这一档：它们缺失就是损坏（见下面的拒绝测试）。
func TestFormatMarker_空字段被省略(t *testing.T) {
	m := Marker{Version: 4, SrcKind: KindGit, SrcID: "abc", Cov: testCov}
	want := `<!-- idx-state: {"v":4,"src_kind":"git","src_id":"abc","cov":"8f4b2c1d9e0a"} -->`

	got, err := FormatMarker(m)
	if err != nil {
		t.Fatalf("合法标记不该报错，得到: %v", err)
	}
	if got != want {
		t.Errorf("空字段应当省略:\n 得到 %s\n 期望 %s", got, want)
	}
}

// 写不出一个能断言的标记，就不该写。校验规则与 ParseMarker 共用同一份实现——
// 两处各写一遍必然会漂移，而漂移的后果是"写出去的标记自己读不回来"。
func TestFormatMarker_拒绝写不出断言的标记(t *testing.T) {
	cases := []struct {
		name string
		m    Marker
	}{
		{"版本不认识", Marker{Version: 3, SrcKind: KindGit, SrcID: "abc", Cov: testCov}},
		{"src_kind 未知", Marker{Version: 4, SrcKind: "hg", SrcID: "abc", Cov: testCov}},
		{"src_kind 缺失", Marker{Version: 4, SrcID: "abc", Cov: testCov}},
		{"src_id 缺失", Marker{Version: 4, SrcKind: KindGit, Cov: testCov}},
		{"cov 缺失", Marker{Version: 4, SrcKind: KindGit, SrcID: "abc"}},
		{"cov 大写", Marker{Version: 4, SrcKind: KindGit, SrcID: "abc", Cov: "8F4B2C1D9E0A"}},
		{"cov 长度不对", Marker{Version: 4, SrcKind: KindGit, SrcID: "abc", Cov: "8f4b2c1"}},
		{"cov 不是十六进制", Marker{Version: 4, SrcKind: KindGit, SrcID: "abc", Cov: "zzzzzzzzzzzz"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := FormatMarker(c.m)
			if err == nil {
				t.Fatalf("非法标记必须拒绝序列化，却写出了 %q", out)
			}
			if out != "" {
				t.Errorf("报错时不该返回任何字节，得到 %q", out)
			}
		})
	}
}

// 标记是"源的函数"：同一个提交重跑一百次必须字节相同。
// 反例是"生成于 <now>"那种时间戳——它让每次重跑都变字节，实测直接导致无限提交循环。
func TestFormatMarker_确定性(t *testing.T) {
	m := Marker{Version: 4, SrcKind: KindGit, SrcID: testSrcID, Cov: testCov, Model: "m", Prompt: "v2"}

	first, err := FormatMarker(m)
	if err != nil {
		t.Fatalf("合法标记不该报错，得到: %v", err)
	}
	for i := 0; i < 100; i++ {
		got, err := FormatMarker(m)
		if err != nil {
			t.Fatalf("第 %d 次序列化报错: %v", i, err)
		}
		if got != first {
			t.Fatalf("第 %d 次与首次不同:\n %s\n %s", i, first, got)
		}
	}
}

// src_id 里可能带任何字符（svn revision、被改坏的文件）。它若能闭合 HTML 注释，
// 后面整份 INDEX.md 的解析都会错位——那是"索引被改坏但看起来正常"的入口。
func TestFormatMarker_不能破坏注释边界(t *testing.T) {
	m := Marker{Version: 4, SrcKind: KindDir, SrcID: "x --> y", Cov: testCov}

	line, err := FormatMarker(m)
	if err != nil {
		t.Fatalf("cov/src_id 都合法，不该报错: %v", err)
	}
	if n := strings.Count(line, "-->"); n != 1 {
		t.Errorf("`-->` 出现 %d 次，必须恰好 1 次（结尾那个）:\n%s", n, line)
	}
	if strings.Contains(line, "\n") {
		t.Errorf("标记必须独占一行，却含换行:\n%s", line)
	}

	got, ok, err := ParseMarker([]byte(line))
	if err != nil || !ok {
		t.Fatalf("往返失败: ok=%v err=%v", ok, err)
	}
	if got != m {
		t.Errorf("往返不一致: %+v", got)
	}
}

// 真实用法是把它写进 INDEX.md 的开头，而不是孤立地解析一行。
func TestFormatMarker_放进文档仍能解析(t *testing.T) {
	m := Marker{Version: 4, SrcKind: KindGit, SrcID: testSrcID, Cov: testCov, Model: "deepseek-flash", Prompt: "v2"}

	line, err := FormatMarker(m)
	if err != nil {
		t.Fatalf("合法标记不该报错: %v", err)
	}
	doc := "# 代码索引\n\n" + line + "\n\n> 本文件是索引快照，不包含新鲜度信息。\n\n## src/a.go 8f4b2c1d9e0a\nF: 演示\n"

	got, ok, err := ParseMarker([]byte(doc))
	if err != nil || !ok {
		t.Fatalf("文档里的标记必须能解析: ok=%v err=%v", ok, err)
	}
	if got != m {
		t.Errorf("往返不一致:\n 得到 %+v\n 期望 %+v", got, m)
	}
}
