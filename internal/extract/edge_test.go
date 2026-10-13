package extract

import (
	"reflect"
	"strings"
	"testing"
)

// 成组声明的抽出（Go 的 `const (` / `var (` / `type (`）。
//
// 判据是 Go 语言规范：成组声明块里的每一行仍是一条独立的 ConstSpec/VarSpec/
// TypeSpec；导出的成员首字母大写。
//
// 期望里**没有** `minDelay`/`errInternal`/`hidden`（未导出），也**没有**
// `ID`/`Name`（它们是 `User struct` 的字段，不是顶层声明）——后者是这份实现
// 最容易出的错：不判花括号深度就会把字段抄成一条凭空出现的 `ID string`。
func TestExported_Go成组声明(t *testing.T) {
	src := `package a

const (
	MaxRetries = 3
	minDelay   = 100
)

var (
	ErrNotFound = errors.New("not found")
	errInternal = errors.New("internal")
)

type (
	User struct {
		ID   string
		Name string
	}
	Visitor interface {
		Visit(u User)
	}
	hidden int
)
`
	want := []string{
		`ErrNotFound = errors.New("not found")`,
		"MaxRetries = 3",
		"User struct",
		"Visitor interface",
	}
	if got := Exported([]byte(src), LangGo); !reflect.DeepEqual(got, want) {
		t.Errorf("Exported\n got: %#v\nwant: %#v", got, want)
	}

	// 成组声明的块没有闭合 → 判不准 → 交给 Classify 降级 C4。
	unclosed := "package a\n\nconst (\n\tMaxRetries = 3\n"
	if got := Classify([]byte("package a\n\nconst MaxRetries = 3\n"), []byte(unclosed), LangGo, 'M'); got != C4 {
		t.Errorf("未闭合的成组声明：Classify = %s, want C4", got)
	}
}

// Go 的接收者形态：指针、值、带类型参数（Go 规范 Receivers）。
func TestExported_Go接收者(t *testing.T) {
	src := `package a

func (s *Server) Start() error { return nil }

func (s Server) Stop() {}

func (s *Stack[T]) Push(v T) {}

func (s *Server) unexported() {}

func Exported(a, b int) (int, error) { return 0, nil }
`
	want := []string{
		"Exported(a, b int) (int, error)",
		"Server.Start() error",
		"Server.Stop()",
		"Stack.Push(v T)",
	}
	if got := Exported([]byte(src), LangGo); !reflect.DeepEqual(got, want) {
		t.Errorf("Exported\n got: %#v\nwant: %#v", got, want)
	}
}

// C# 的可见性关键字：public / protected / internal 都算，private 与默认（无关键字）不算。
func TestExported_CSharp(t *testing.T) {
	src := `using System;

namespace App
{
    public class OrderService
    {
        public int Count { get; set; }

        internal void Reset() { }

        protected virtual bool CanDelete(string id) => true;

        private void Audit() { }

        void Defaulted() { }
    }
}
`
	want := []string{
		"internal void Reset()",
		"protected virtual bool CanDelete(string id)",
		"public class OrderService",
		"public int Count",
	}
	if got := Exported([]byte(src), LangCSharp); !reflect.DeepEqual(got, want) {
		t.Errorf("Exported\n got: %#v\nwant: %#v", got, want)
	}
}

// TypeScript 的修饰符前缀：`export default` / `export abstract` / `export declare`
// 都不是声明关键字本身，识别器必须跳过它们再取关键字。
func TestExported_TS修饰符(t *testing.T) {
	src := `export declare const VERSION: string;

export abstract class Base {
  abstract run(): void;
}

export default class Config {
  load(): void {}
}
`
	want := []string{
		"export abstract class Base",
		"export declare const VERSION: string",
		"export default class Config",
	}
	if got := Exported([]byte(src), LangTS); !reflect.DeepEqual(got, want) {
		t.Errorf("Exported\n got: %#v\nwant: %#v", got, want)
	}
}

// 转义与未闭合的字符串定界符——两处都是"少剥一处注释"与"吞掉整个文件"的分界。
func TestNormalize_字符串边界(t *testing.T) {
	cases := []struct {
		name string
		lang Lang
		in   string
		want string
	}{
		{
			// Go 规范：`\"` 是转义，字符串在最后一个 `"` 才结束；
			// 里面的 `//` 不是注释。
			name: "Go 转义引号之后的 // 仍在字符串里",
			lang: LangGo,
			in:   "var s = \"a \\\" // b\" // 真注释\n",
			want: "var s = \"a \\\" // b\"",
		},
		{
			// 单行引号在行尾仍未闭合 → 不当作字符串起点（否则会一路吞到下一个引号）。
			name: "Python 未闭合的单行引号不吞掉后续行",
			lang: LangPython,
			in:   "s = \"abc\nx = 1  # 注释\n",
			want: "s = \"abc\nx = 1",
		},
		{
			// 反引号原始字符串可以跨行：未闭合时吃到文件尾，内容原样保留。
			name: "Go 未闭合的反引号原始字符串吃到文件尾",
			lang: LangGo,
			in:   "const q = `abc\n// 不是注释\n",
			want: "const q = `abc\n// 不是注释",
		},
		{
			// 行尾的反斜杠不能把单行引号接到下一行去（那会吞掉后面几行）。
			name: "Python 单行引号后的行尾反斜杠不吃掉下一行",
			lang: LangPython,
			in:   "s = \"abc\\\nx = 1  # 注释\n",
			want: "s = \"abc\\\nx = 1",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Normalize([]byte(c.in), c.lang); got != c.want {
				t.Errorf("Normalize\n got: %q\nwant: %q", got, c.want)
			}
		})
	}
}

// 畸形声明（多一个右括号）→ 括号永不配平 → 判不准 → C4，而不是猜 C1/C2。
func TestClassify_畸形声明降级C4(t *testing.T) {
	oldSrc := "package a\n\nfunc F() int {\n\treturn 1\n}\n"
	newSrc := "package a\n\nfunc F() int) {\n\treturn 1\n}\n"
	if got := Classify([]byte(oldSrc), []byte(newSrc), LangGo, 'M'); got != C4 {
		t.Errorf("Classify = %s, want C4", got)
	}
}

// LangOther 的 Normalize 只去行尾空白：不能顺手把空行或行首缩进也吃掉，
// 否则 `.md`/`.json` 的格式变更会被误判成 C0。
func TestNormalize_LangOther保留结构(t *testing.T) {
	in := "a\r\n  b\t\r\n\r\nc"
	want := "a\n  b\n\nc"
	if got := Normalize([]byte(in), LangOther); got != want {
		t.Errorf("Normalize = %q, want %q", got, want)
	}
	if strings.Contains(Normalize([]byte(in), LangOther), "\r") {
		t.Error("行尾的 \\r 没被去掉：CRLF 与 LF 的同一份内容会归一化成两串")
	}
}

// 跨行字符串（Go 的反引号、TS 的模板字符串）里逐行的代码文本**不是声明**。
//
// 判据：Go 语言规范里原始字符串字面量是**一个 token**，其中的 `func Fake() {}`
// 是数据；ECMA-262 的模板字面量同理。按行扫的正则若不做屏蔽，就会把代码生成器
// 里的模板当成真声明——A 里凭空多出一条符号，而且它的内容一变就报 C2。
func TestExported_跨行字符串里没有声明(t *testing.T) {
	goSrc := "package a\n\nconst template = `\nfunc Fake() {}\n`\n\nfunc Real() {}\n"
	if got := Exported([]byte(goSrc), LangGo); !reflect.DeepEqual(got, []string{"Real()"}) {
		t.Errorf("Go: Exported = %#v, want [Real()]", got)
	}

	tsSrc := "const tpl = `\nexport function fake(): void {}\n`;\n\nexport function real(): void {}\n"
	if got := Exported([]byte(tsSrc), LangTS); !reflect.DeepEqual(got, []string{"export function real(): void"}) {
		t.Errorf("TS: Exported = %#v, want [export function real(): void]", got)
	}

	// 但 Normalize 必须**看得见**字符串内容：原始字符串是数据，数据变了不是 C0。
	if Normalize([]byte("const q = `\nA\n`\n"), LangGo) == Normalize([]byte("const q = `\nB\n`\n"), LangGo) {
		t.Error("跨行字符串内容变了，Normalize 却判成相同——那是假 C0")
	}
}
