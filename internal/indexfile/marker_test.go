package indexfile

import "testing"

// 切片 1：从 INDEX.md 文本里解析机器标记。
// 标记是漂移检测的唯一依据（src_kind + src_id + cov），也是防线①的载体。

func TestParseMarker_有合法标记_返回全部字段(t *testing.T) {
	doc := []byte(`# 代码索引

<!-- idx-state: {"v":4,"src_kind":"git","src_id":"def456","cov":"8f4b2c1d9e0a","model":"deepseek-flash","prompt":"v2"} -->

## src/a.go
F: 演示文件
`)

	m, ok, err := ParseMarker(doc)
	if err != nil {
		t.Fatalf("合法标记不该报错，得到: %v", err)
	}
	if !ok {
		t.Fatal("应当找到标记，却报告不存在")
	}
	if m.Version != MarkerVersion {
		t.Errorf("Version = %d，期望 %d", m.Version, MarkerVersion)
	}
	if m.SrcKind != KindGit {
		t.Errorf("SrcKind = %q，期望 git", m.SrcKind)
	}
	if m.SrcID != "def456" {
		t.Errorf("SrcID = %q，期望 def456", m.SrcID)
	}
	if m.Cov != "8f4b2c1d9e0a" {
		t.Errorf("Cov = %q，期望 8f4b2c1d9e0a", m.Cov)
	}
	if m.Model != "deepseek-flash" {
		t.Errorf("Model = %q，期望 deepseek-flash", m.Model)
	}
	if m.Prompt != "v2" {
		t.Errorf("Prompt = %q，期望 v2", m.Prompt)
	}
}

func TestParseMarker_没有标记_报告不存在且不报错(t *testing.T) {
	// 从未建立过索引的仓库就是这个状态：INDEX.md 不存在或没有标记。
	// 这是正常状态，不是错误——调用方据此走"全量建索引"分支。
	doc := []byte(`# 代码索引

## src/a.go
F: 手写的索引，没有机器标记
`)

	_, ok, err := ParseMarker(doc)
	if err != nil {
		t.Fatalf("没有标记不是错误，却得到: %v", err)
	}
	if ok {
		t.Error("不该报告找到标记")
	}
}

func TestParseMarker_标记JSON损坏_返回错误(t *testing.T) {
	// 损坏的标记必须显式报错，不能静默当作"没有标记"——
	// 否则漂移检测会退化成全量重建，而用户不知道索引被人改坏了。
	doc := []byte(`# 代码索引

<!-- idx-state: {"v":4,"src_kind":"git","src_id": -->

## src/a.go
F: 演示
`)

	_, ok, err := ParseMarker(doc)
	if err == nil {
		t.Fatal("标记 JSON 损坏时应当报错，却返回 nil")
	}
	if ok {
		t.Error("报错时不该同时报告找到标记")
	}
}
