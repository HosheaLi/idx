package indexfile

import (
	"strings"
	"testing"
)

// 对抗性审查发现的缺陷：`{"v":1}` 这种"形状合法但缺必填字段"的标记
// 曾返回 ok=true、SrcCommit=""。下游拿它去跑 `git diff "" HEAD` 会得到
// `fatal: bad revision ”`——漂移检测崩掉，而调用方以为一切正常。
// 标记是**断言**，不能断言的标记必须报错，不能静默降级。
func TestParseMarker_缺必填字段_必须报错(t *testing.T) {
	for _, doc := range []string{
		`<!-- idx-state: {"v":4} -->`,
		`<!-- idx-state: {"v":4,"model":"m","prompt":"p"} -->`,
		`<!-- idx-state: {"v":4,"src_kind":"git"} -->`,
		`<!-- idx-state: {"v":4,"src_kind":"git","src_id":""} -->`,
		`<!-- idx-state: {"v":4,"src_kind":"git","src_id":"abc"} -->`, // 缺 cov（v4 新增的必填项）
		`<!-- idx-state: {"v":4,"src_kind":"git","src_id":"abc","cov":""} -->`,
	} {
		t.Run(doc, func(t *testing.T) {
			_, ok, err := ParseMarker([]byte(doc))
			if err == nil {
				t.Error("缺少必填字段时必须报错，却返回 nil")
			}
			if ok {
				t.Error("报错时不该同时报告找到标记")
			}
		})
	}
}

// 版本号不认识时必须报错：不同版本的标记语义可能不同，
// 猜着读会让漂移检测给出错误结论。让用户显式重建，而不是我们替它猜。
func TestParseMarker_版本不认识_必须报错(t *testing.T) {
	for _, doc := range []string{
		`<!-- idx-state: {"v":1,"src_commit":"abc"} -->`,                                   // 旧格式：src_tree 时代
		`<!-- idx-state: {"src_id":"abc"} -->`,                                             // 没有版本号
		`<!-- idx-state: {"v":2,"src_commit":"abc"} -->`,                                   // v2：src_commit 时代
		`<!-- idx-state: {"v":3,"src_kind":"git","src_id":"abc"} -->`,                      // v3：缺 cov，覆盖规则变更不可检出
		`<!-- idx-state: {"v":5,"src_kind":"git","src_id":"abc","cov":"8f4b2c1d9e0a"} -->`, // 未来格式
	} {
		t.Run(doc, func(t *testing.T) {
			_, _, err := ParseMarker([]byte(doc))
			if err == nil {
				t.Fatal("无法识别的版本必须报错，却返回 nil")
			}
			if !strings.Contains(err.Error(), "版本") {
				t.Errorf("错误信息应点明是版本问题，得到: %v", err)
			}
		})
	}
}

func TestParseMarker_边界情况(t *testing.T) {
	const full = `"v":4,"src_kind":"git","src_id":"abc","cov":"8f4b2c1d9e0a"`
	cases := []struct {
		name    string
		doc     string
		wantOK  bool
		wantErr bool
	}{
		{"空文档", "", false, false},
		{"只有标题", "# 索引\n", false, false},
		{"标记在文档中间", "前言\n<!-- idx-state: {" + full + "} -->\n后记", true, false},
		{"src_id 为 null 视为缺失", "<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\":null,\"cov\":\"8f4b2c1d9e0a\"} -->", false, true},
		{"标记内容为空", "<!-- idx-state:  -->", false, true},
		{"标记是数组不是对象", "<!-- idx-state: [1,2] -->", false, true},
		{"缩进的标记仍能识别", "  <!-- idx-state: {" + full + "} -->", true, false},
		{"标记行尾有空白", "<!-- idx-state: {" + full + "} -->   ", true, false},
		{"标记不在行首（行内有前缀）", "正文 <!-- idx-state: {" + full + "} -->", false, false},
		{"cov 大写不合法", "<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\":\"abc\",\"cov\":\"8F4B2C1D9E0A\"} -->", false, true},
		{"cov 长度不对", "<!-- idx-state: {\"v\":4,\"src_kind\":\"git\",\"src_id\":\"abc\",\"cov\":\"8f4b2c1\"} -->", false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, ok, err := ParseMarker([]byte(c.doc))
			if ok != c.wantOK {
				t.Errorf("ok = %v，期望 %v", ok, c.wantOK)
			}
			if (err != nil) != c.wantErr {
				t.Errorf("err = %v，期望有错=%v", err, c.wantErr)
			}
		})
	}
}

// 标记 v4：src_kind + src_id + cov（ADR-0003 数据源无关化 + ARCHITECTURE §2.2 规则指纹）。
// v2 的 src_commit 只在 git 下有意义——svn 和无版本控制时没有"commit"可言。
func TestParseMarker_v4_接受三种backend(t *testing.T) {
	for _, c := range []struct{ kind, id string }{
		{"git", "0123456789abcdef0123456789abcdef01234567"},
		{"svn", "12345"},
		{"dir", "sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef01234567"},
	} {
		doc := `<!-- idx-state: {"v":4,"src_kind":"` + c.kind + `","src_id":"` + c.id + `","cov":"8f4b2c1d9e0a"} -->`
		m, ok, err := ParseMarker([]byte(doc))
		if err != nil || !ok {
			t.Fatalf("kind=%s 应被接受，得到 ok=%v err=%v", c.kind, ok, err)
		}
		if m.SrcKind != Kind(c.kind) || m.SrcID != c.id {
			t.Errorf("kind=%s 解析结果 = %q/%q", c.kind, m.SrcKind, m.SrcID)
		}
	}
}

// src_kind 必须是已知的三种之一。不认识就报错——
// 猜着读会让漂移检测给出错误结论。
func TestParseMarker_v4_未知backend必须报错(t *testing.T) {
	for _, kind := range []string{"hg", "", "GIT", "git "} {
		doc := `<!-- idx-state: {"v":4,"src_kind":"` + kind + `","src_id":"x","cov":"8f4b2c1d9e0a"} -->`
		if _, _, err := ParseMarker([]byte(doc)); err == nil {
			t.Errorf("kind=%q 必须报错，却通过了", kind)
		}
	}
}

// v2 标记（src_commit）判为"无法识别"并要求重建，不猜着读。
func TestParseMarker_v2标记必须报错(t *testing.T) {
	doc := `<!-- idx-state: {"v":2,"src_commit":"abc123"} -->`
	if _, _, err := ParseMarker([]byte(doc)); err == nil {
		t.Fatal("v2 标记必须报错（要求重建）")
	}
}
