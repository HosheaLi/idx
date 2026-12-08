package mcpserver_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/HosheaLi/idx/internal/mcpserver"
)

// 本文件是 **Serve** 的测试：stdio 会话的帧与生命周期。
//
// MCP 的 stdio 传输是**行分隔**的：一条消息占一行，一行一个 JSON 对象
// （消息里不得含内嵌换行）。所以这里逐行解析输出——多打一个换行、
// 漏一个 id，客户端都会卡在等响应上。

// serve 跑一次会话，返回（输出, exit code）。
func serve(t *testing.T, input string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	code := mcpserver.Serve(strings.NewReader(input), &out)
	return out.String(), code
}

// lines 按行切开输出，并断言每一行都是**独立的合法 JSON 对象**。
func lines(t *testing.T, out string) []map[string]json.RawMessage {
	t.Helper()
	if out == "" {
		return nil
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("每条响应必须以换行结尾（行分隔传输），输出结尾是 %q", out[len(out)-1:])
	}
	var msgs []map[string]json.RawMessage
	for i, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			t.Errorf("第 %d 行是空行：帧里不该有空行（那是客户端解析失败）", i+1)
			continue
		}
		if strings.Contains(line, "\n") {
			t.Errorf("第 %d 行含内嵌换行：stdio 传输不允许", i+1)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Errorf("第 %d 行不是合法 JSON: %v\n%s", i+1, err, line)
			continue
		}
		if _, ok := m["id"]; !ok {
			t.Errorf("第 %d 行缺 id 字段：客户端按 id 配对，缺了就永远等下去\n%s", i+1, line)
		}
		if string(m["jsonrpc"]) != `"2.0"` {
			t.Errorf("第 %d 行的 jsonrpc 不是 \"2.0\": %s", i+1, line)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

// 一个完整的会话：initialize → initialized 通知 → tools/list → 空行 → 未知方法。
// 通知与空行**不产生响应**，所以三条输入对应三条输出（不是五条）。
func TestServe_多行会话(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		``,
		`   `,
		`{"jsonrpc":"2.0","id":3,"method":"nope"}`,
	}, "\n") + "\n"

	out, code := serve(t, input)
	if code != 0 {
		t.Errorf("正常 EOF 必须返回 0，得到 %d", code)
	}
	msgs := lines(t, out)
	if len(msgs) != 3 {
		t.Fatalf("通知与空行不该产生响应：期望 3 条输出，得到 %d 条\n%s", len(msgs), out)
	}
	for i, want := range []string{"1", "2", "3"} {
		if got := string(msgs[i]["id"]); got != want {
			t.Errorf("第 %d 条响应的 id = %s，期望 %s（必须一一配对）", i+1, got, want)
		}
	}
}

// CRLF 也是合法的行尾（Windows 客户端）：ScanLines 会吃掉 \r，
// 不能让 \r 混进 JSON 里把解析搞坏。
func TestServe_CRLF行尾(t *testing.T) {
	out, code := serve(t, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/list\"}\r\n")
	if code != 0 {
		t.Errorf("exit code 应为 0，得到 %d", code)
	}
	msgs := lines(t, out)
	if len(msgs) != 1 {
		t.Fatalf("期望 1 条响应，得到 %d 条: %s", len(msgs), out)
	}
}

// 空输入 = 客户端立刻关闭 → 干净退出 0，不写任何东西。
func TestServe_空输入立即返回(t *testing.T) {
	out, code := serve(t, "")
	if code != 0 {
		t.Errorf("EOF 必须返回 0，得到 %d", code)
	}
	if out != "" {
		t.Errorf("没有请求就不该有输出，得到 %q", out)
	}
}

// 读端出错（不是 EOF）→ 非 0，让宿主知道服务端没有正常结束。
func TestServe_读错误返回非零(t *testing.T) {
	var out bytes.Buffer
	code := mcpserver.Serve(iotest.ErrReader(errors.New("读失败")), &out)
	if code == 0 {
		t.Error("读端出错必须返回非 0：静默退出会让宿主以为会话正常结束")
	}
}

// 写端出错（客户端断开）→ 非 0，且**不能 panic**。
func TestServe_写错误返回非零(t *testing.T) {
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	code := mcpserver.Serve(in, failWriter{})
	if code == 0 {
		t.Error("写端出错必须返回非 0")
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("写失败") }

// 端到端（进程内）：一个真实会话把三个工具跑一遍。
// 这条测的是"帧 + 调用 + 结果"接起来以后仍然成立的东西——
// 尤其 read 的第一行仍然是新鲜度头。
func TestServe_端到端三个工具(t *testing.T) {
	root := driftedRepo(t)

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"idx_read","arguments":{"repo":"` + root + `","paths":["` + fileMain + `"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"idx_status","arguments":{"repo":"` + root + `"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"idx_verify","arguments":{"repo":"` + root + `"}}}`,
	}, "\n") + "\n"

	out, code := serve(t, input)
	if code != 0 {
		t.Fatalf("会话必须干净结束（exit 0），得到 %d\n%s", code, out)
	}
	msgs := lines(t, out)
	if len(msgs) != 5 {
		t.Fatalf("期望 5 条响应，得到 %d 条", len(msgs))
	}

	// 三条工具调用的文本：read 与 status 都以 STALE 开头，verify 给结论行。
	texts := map[string]string{}
	for _, m := range msgs {
		if id := string(m["id"]); id == "3" || id == "4" || id == "5" {
			var env struct {
				Result struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
					IsError bool `json:"isError"`
				} `json:"result"`
			}
			if err := json.Unmarshal(mustJSON(t, m), &env); err != nil {
				t.Fatal(err)
			}
			if env.Result.IsError {
				t.Errorf("id=%s：漂移是结论不是错误", m["id"])
			}
			texts[string(m["id"])] = env.Result.Content[0].Text
		}
	}
	if !strings.HasPrefix(texts["3"], "STALE ") {
		t.Errorf("read 的第一行必须是新鲜度头，得到:\n%s", texts["3"])
	}
	if !strings.HasPrefix(texts["4"], "STALE ") {
		// 夹具是**提交级**漂移（driftedRepo 提交了一次改动），所以这一行是裁决行，
		// 不是 STALE 行标签——两者都以 STALE 开头，靠"裁决行 + 六行"的行数才分得清。
		t.Errorf("status 的第 1 行必须是 STALE 裁决，得到:\n%s", texts["4"])
	}
	if !strings.HasPrefix(texts["5"], "索引未覆盖到 ") {
		t.Errorf("verify 要给出 §4.3 的结论行，得到:\n%s", texts["5"])
	}
	for id, body := range texts {
		if !strings.HasSuffix(body, "exit code: 1") {
			t.Errorf("id=%s 的漂移结论应带 exit code: 1，得到:\n%s", id, body)
		}
	}
}

func mustJSON(t *testing.T, m map[string]json.RawMessage) []byte {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 响应体超过 bufio 的缓冲（4KiB）时会**在写入过程中**触发一次真实写出：
// 对端断开（写失败）时必须立刻退出，而不是把错误吞掉继续读——
// 吞掉的表现是服务端"活着"但再也发不出去任何东西。
func TestServe_超长响应的写出错(t *testing.T) {
	id := strings.Repeat("x", 9000) // 回显后响应远超 4KiB
	in := strings.NewReader(`{"jsonrpc":"2.0","id":"` + id + `","method":"tools/list"}` + "\n")
	if code := mcpserver.Serve(in, failWriter{}); code == 0 {
		t.Error("写端出错必须返回非 0")
	}
}
