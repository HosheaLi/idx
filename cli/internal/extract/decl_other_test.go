package extract

import (
	"reflect"
	"testing"
)

// 其余语言的样料与期望。每条注释写明判据来自哪里：
//   - Kotlin：默认可见性 public；`val` 只在显式可见性/const/override 时才抽
//     （函数内局部 `val` 与类属性行形态相同，见包注释）；
//   - Rust：Reference "Visibility"——只有 `pub` 才是导出的；
//   - Ruby：`private` 是运行时调用，正则不跟踪，所以私有方法也会被列出（已知误判）；
//   - C/C++：顶格 + 非 static + "返回类型 名字(" 才算声明；宏、typedef、
//     extern、函数指针、全局变量不在 A 里（已知误判）；
//   - JS：CommonJS 的 `exports.x =` / `module.exports =` 两种形态。
func TestExported_其余语言(t *testing.T) {
	cases := []struct {
		name string
		lang Lang
		src  string
		want []string
	}{
		{
			name: "Kotlin",
			lang: LangKotlin,
			src: `package app

import kotlinx.coroutines.launch

data class User(val id: String, val name: String)

sealed class Result

interface Handler {
    fun handle(event: Event)
}

class UserService(private val repo: Repo) {
    fun find(id: String): User? = repo.get(id)

    private fun normalize(u: User): User = u

    public val cache: MutableMap<String, User> = mutableMapOf()
}

fun main() {
    val x = 1
}
`,
			want: []string{
				"class UserService(private val repo: Repo)",
				"data class User(val id: String, val name: String)",
				"fun find(id: String): User?",
				"fun handle(event: Event)",
				"fun main()",
				"interface Handler",
				"public val cache: MutableMap<String, User>",
				"sealed class Result",
			},
		},
		{
			name: "Rust",
			lang: LangRust,
			src: `use std::collections::HashMap;

pub struct Store {
    items: HashMap<String, String>,
}

impl Store {
    pub fn new() -> Self {
        Store { items: HashMap::new() }
    }

    fn private_helper(&self) {}
}

pub enum Error {
    NotFound,
}

pub fn load(id: &str) -> Result<Store, Error> {
    Ok(Store::new())
}

fn internal() {}
`,
			want: []string{
				"pub enum Error",
				"pub fn load(id: &str) -> Result<Store, Error>",
				"pub fn new() -> Self",
				"pub struct Store",
			},
		},
		{
			name: "Ruby",
			lang: LangRuby,
			src: `require 'json'

module Billing
  class Invoice
    def total
      @items.sum
    end

    def self.build(id)
      new(id)
    end

    private

    def secret_token
      'x'
    end
  end
end
`,
			// `private` 之后的方法照列——已知误判，方向安全（多列而非漏列）。
			want: []string{
				"class Invoice",
				"def secret_token",
				"def self.build(id)",
				"def total",
				"module Billing",
			},
		},
		{
			name: "C",
			lang: LangC,
			src: `#include <stdio.h>

#define MAX 100

struct point {
    int x;
    int y;
};

static int helper(int x) {
    return x;
}

int add(int a, int b) {
    return a + b;
}

int main(void) {
    int local = add(1, 2);
    return 0;
}
`,
			want: []string{
				"int add(int a, int b)",
				"int main(void)",
				"struct point",
			},
		},
		{
			name: "C++",
			lang: LangCPP,
			src: `#include <vector>

namespace app {

class Engine {
public:
    Engine(int id);
    int run() const;
};

std::string name();

int compute(int a) {
    return a;
}
}
`,
			want: []string{
				"class Engine",
				"int compute(int a)",
				"namespace app",
				"std::string name()",
			},
		},
		{
			name: "JavaScript CommonJS",
			lang: LangJS,
			src: `const fs = require("fs");

exports.load = function (path) {
  return fs.readFileSync(path);
};

module.exports.parse = (text) => text;

module.exports = { load, parse };
`,
			want: []string{
				"exports.load = function (path)",
				"module.exports = { load, parse }",
				"module.exports.parse = (text) => text",
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Exported([]byte(c.src), c.lang)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("Exported\n got: %#v\nwant: %#v", got, c.want)
			}
		})
	}
}

// LangOther：无声明文件类型的三个函数都必须干脆地返回空（§3.2）。
func TestExported_LangOther为空(t *testing.T) {
	src := []byte("# 标题\n\nexport class Foo {}\npublic void bar() {}\nfunc baz() {}\n")
	if got := Exported(src, LangOther); len(got) != 0 {
		t.Errorf("LangOther 的 Exported = %v, want 空", got)
	}
	if got := Contract(src, LangOther); got != "" {
		t.Errorf("LangOther 的 Contract = %q, want \"\"", got)
	}
}

// 边界：空文件、只有注释的文件、非 UTF-8 字节都不能 panic（任务判据）。
func TestExported_边界(t *testing.T) {
	for _, lang := range []Lang{LangGo, LangPython, LangTS, LangSwift, LangJava, LangOther} {
		if got := Exported(nil, lang); len(got) != 0 {
			t.Errorf("%s：nil 输入 = %v, want 空", lang, got)
		}
		if got := Contract([]byte("// 只有注释\n"), lang); got != "" {
			t.Errorf("%s：只有注释 = %q, want \"\"", lang, got)
		}
		if got := Contract([]byte("/* a */\n"), lang); got != "" {
			t.Errorf("%s：只有块注释 = %q, want \"\"", lang, got)
		}
	}
	// 非 UTF-8：不 panic，且不产出声明（判不准 → Classify 走 C4）。
	bad := []byte{0xff, 0xfe, 'f', 'u', 'n', 'c', ' ', 0x80, '\n'}
	if got := Exported(bad, LangGo); len(got) != 0 {
		t.Errorf("非 UTF-8 的 Exported = %v, want 空", got)
	}
}

// 纯函数且稳定：同一输入连算多次字节相同，且 Exported 严格递增（已排序去重）。
func TestExported_其余语言稳定(t *testing.T) {
	cases := []struct {
		lang Lang
		src  string
	}{
		{LangKotlin, "class A\nfun b()\nval c = 1\nobject D\n"},
		{LangC, "int a(void) {}\nint b(void) {}\n"},
		{LangJava, "public class A {}\npublic void b() {}\n"},
	}
	for _, c := range cases {
		first := Exported([]byte(c.src), c.lang)
		for i := 0; i < 5; i++ {
			if got := Exported([]byte(c.src), c.lang); !reflect.DeepEqual(got, first) {
				t.Fatalf("%s 第 %d 次不稳定：%v != %v", c.lang, i, got, first)
			}
		}
		for i := 1; i < len(first); i++ {
			if first[i-1] >= first[i] {
				t.Fatalf("%s 未排序或未去重：%q 之后是 %q", c.lang, first[i-1], first[i])
			}
		}
	}
}
