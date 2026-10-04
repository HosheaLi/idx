package indexfile

import "testing"

func TestParseMarker_边界情况(t *testing.T) {
	cases := []struct {
		name    string
		doc     string
		wantOK  bool
		wantErr bool
	}{
		{"空文档", "", false, false},
		{"只有标题", "# 索引\n", false, false},
		{"标记在文档中间", "前言\n<!-- idx-state: {\"v\":1,\"src_tree\":\"t\"} -->\n后记", true, false},
		{"src_commit 为 null", "<!-- idx-state: {\"v\":1,\"src_tree\":\"t\",\"src_commit\":null} -->", true, false},
		{"标记内容为空", "<!-- idx-state:  -->", false, true},
		{"标记是数组不是对象", "<!-- idx-state: [1,2] -->", false, true},
		{"缩进的标记仍能识别", "  <!-- idx-state: {\"v\":1,\"src_tree\":\"t\"} -->", true, false},
		{"标记行尾有空白", "<!-- idx-state: {\"v\":1,\"src_tree\":\"t\"} -->   ", true, false},
		{"标记不在行首（行内有前缀）", "正文 <!-- idx-state: {\"v\":1} -->", false, false},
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
