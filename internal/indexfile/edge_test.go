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
		`<!-- idx-state: {"v":2} -->`,
		`<!-- idx-state: {"v":2,"model":"m","prompt":"p"} -->`,
		`<!-- idx-state: {"v":2,"src_commit":""} -->`,
	} {
		t.Run(doc, func(t *testing.T) {
			_, ok, err := ParseMarker([]byte(doc))
			if err == nil {
				t.Error("缺少 src_commit 时必须报错，却返回 nil")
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
		`<!-- idx-state: {"v":1,"src_commit":"abc"} -->`, // 旧格式：src_tree 时代
		`<!-- idx-state: {"src_commit":"abc"} -->`,       // 没有版本号
		`<!-- idx-state: {"v":3,"src_commit":"abc"} -->`, // 未来格式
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
	cases := []struct {
		name    string
		doc     string
		wantOK  bool
		wantErr bool
	}{
		{"空文档", "", false, false},
		{"只有标题", "# 索引\n", false, false},
		{"标记在文档中间", "前言\n<!-- idx-state: {\"v\":2,\"src_commit\":\"abc\"} -->\n后记", true, false},
		{"src_commit 为 null 视为缺失", "<!-- idx-state: {\"v\":2,\"src_commit\":null} -->", false, true},
		{"标记内容为空", "<!-- idx-state:  -->", false, true},
		{"标记是数组不是对象", "<!-- idx-state: [1,2] -->", false, true},
		{"缩进的标记仍能识别", "  <!-- idx-state: {\"v\":2,\"src_commit\":\"abc\"} -->", true, false},
		{"标记行尾有空白", "<!-- idx-state: {\"v\":2,\"src_commit\":\"abc\"} -->   ", true, false},
		{"标记不在行首（行内有前缀）", "正文 <!-- idx-state: {\"v\":2,\"src_commit\":\"abc\"} -->", false, false},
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
