package extract

import (
	"reflect"
	"testing"
)

// Imports 的期望值逐条来自对应语言的**导入语法本身**，不是从实现里抄的：
//
//   - Go：Go 语言规范 Import declarations（`import "p"`、别名 `_`/`.`、`import (…)` 块）；
//   - Python：Language Reference "The import statement"
//     （`import a.b`、`import a.b as c`、`from a.b import c`、`from . import c`）；
//   - TS/JS：ECMA-262 Modules（静态 `import`/`export … from`）与 Node 的 CommonJS
//     `require()`，外加动态 `import()`；
//   - Java：JLS §7.5（单类型导入、按需导入 `.*`、静态导入，静态导入的依赖落在类上）；
//   - Kotlin：`import a.b.C`、`import a.b.*`、`import … as`；
//   - Rust：Reference "Use declarations"（`use a::b::c;`、`use a::b::{c, d};`）与 `mod x;`；
//   - Swift：`import [kind] Module[.Sub]`（kind 是 class/struct/enum/…）；
//   - Ruby：`require` / `require_relative` / `load`；
//   - C/C++：`#include <x>` 与 `#include "x"`；
//   - C#：`using`、`global using`、`using static`、`using A = B.C;`（依赖落在 B.C 上）。

func TestImports_Go(t *testing.T) {
	src := `package a

import "fmt"

import (
	f "fmt"          // 别名
	_ "net/http/pprof" // 副作用导入
	. "strings"      // 点导入

	"github.com/x/y"
)
`
	want := []string{"fmt", "github.com/x/y", "net/http/pprof", "strings"}
	// 去重：`fmt` 出现两次（单条 + 块里），集合里只有一个。
	if got := Imports([]byte(src), LangGo); !reflect.DeepEqual(got, want) {
		t.Errorf("Imports = %v, want %v", got, want)
	}
}

func TestImports_Python(t *testing.T) {
	src := `import os
import os.path
import numpy as np
import a.b, c.d
from collections import OrderedDict
from . import sibling
from ..pkg import helper
from .mod import thing
`
	want := []string{".", "..pkg", ".mod", "a.b", "c.d", "collections", "numpy", "os", "os.path"}
	if got := Imports([]byte(src), LangPython); !reflect.DeepEqual(got, want) {
		t.Errorf("Imports = %v, want %v", got, want)
	}
}

func TestImports_TS(t *testing.T) {
	src := "import fs from \"node:fs\";\n" +
		"import \"./side-effect\";\n" +
		"import * as path from 'node:path';\n" +
		"import { A, B } from \"./a\";\n" +
		"import type { T } from \"./types\";\n" +
		"export { C } from \"./c\";\n" +
		"export * from \"./star\";\n" +
		"const m = require(\"./legacy\");\n" +
		"const dyn = import(\"./lazy\");\n"
	want := []string{"./a", "./c", "./lazy", "./legacy", "./side-effect", "./star", "./types", "node:fs", "node:path"}
	if got := Imports([]byte(src), LangTS); !reflect.DeepEqual(got, want) {
		t.Errorf("Imports = %v, want %v", got, want)
	}
}

func TestImports_Java(t *testing.T) {
	src := `package com.example;

import java.util.List;
import java.util.*;
import static java.lang.Math.max;
import static com.example.Const.*;

public class A {}
`
	// 静态导入 `java.lang.Math.max` 的**依赖是那个类**（JLS §7.5.3），
	// 所以去掉最后一个成员段；按需导入 `.*` 去掉通配符（依赖是那个包）。
	want := []string{"com.example.Const", "java.lang.Math", "java.util", "java.util.List"}
	if got := Imports([]byte(src), LangJava); !reflect.DeepEqual(got, want) {
		t.Errorf("Imports = %v, want %v", got, want)
	}
}

func TestImports_其他语言(t *testing.T) {
	cases := []struct {
		name string
		lang Lang
		src  string
		want []string
	}{
		{
			name: "Kotlin",
			lang: LangKotlin,
			src:  "package app\n\nimport kotlinx.coroutines.launch\nimport kotlin.math.*\nimport app.Foo as Bar\n",
			want: []string{"app.Foo", "kotlin.math", "kotlinx.coroutines.launch"},
		},
		{
			name: "Rust",
			lang: LangRust,
			src:  "use std::collections::HashMap;\nuse std::io::{Read, Write};\nuse crate::store;\nmod cache;\nextern crate serde;\n",
			// `mod cache;` 也要算：它就是"本文件依赖 cache.rs"（Reference: Modules）。
			want: []string{"cache", "crate::store", "serde", "std::collections::HashMap", "std::io"},
		},
		{
			name: "Swift",
			lang: LangSwift,
			src:  "import Foundation\nimport UIKit.UIColor\n@_exported import class AppKit.NSView\n",
			want: []string{"AppKit.NSView", "Foundation", "UIKit.UIColor"},
		},
		{
			name: "Ruby",
			lang: LangRuby,
			src:  "require 'json'\nrequire_relative './helper'\nload(\"tasks.rake\")\n",
			want: []string{"./helper", "json", "tasks.rake"},
		},
		{
			name: "C",
			lang: LangC,
			src:  "#include <stdio.h>\n#include \"local.h\"\n#include <sys/types.h>\n",
			want: []string{"local.h", "stdio.h", "sys/types.h"},
		},
		{
			name: "C++",
			lang: LangCPP,
			src:  "#include <vector>\n#include \"app.h\"\n",
			want: []string{"app.h", "vector"},
		},
		{
			name: "C#",
			lang: LangCSharp,
			src:  "using System;\nusing System.Text;\nglobal using System.Linq;\nusing static System.Math;\nusing SB = System.Text.StringBuilder;\n",
			want: []string{"System", "System.Linq", "System.Math", "System.Text", "System.Text.StringBuilder"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Imports([]byte(c.src), c.lang); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Imports = %v, want %v", got, c.want)
			}
		})
	}
}

// 注释里的 import 不是 import；字符串里的 import 也不是（两者都会被 codeOnly 处理，
// 前者被剥掉，后者被原样保留但启动于行首之外）。
func TestImports_注释与字符串不误报(t *testing.T) {
	goSrc := "package a\n\n// import \"ghost\"\nvar s = \"import \\\"ghost2\\\"\"\n\nimport \"real\"\n"
	want := []string{"real"}
	if got := Imports([]byte(goSrc), LangGo); !reflect.DeepEqual(got, want) {
		t.Errorf("Go: Imports = %v, want %v", got, want)
	}

	pySrc := "# import ghost\ns = \"import ghost2\"\nimport real\n"
	wantPy := []string{"real"}
	if got := Imports([]byte(pySrc), LangPython); !reflect.DeepEqual(got, wantPy) {
		t.Errorf("Python: Imports = %v, want %v", got, wantPy)
	}
}

// LangOther：无声明文件类型不做任何猜测，导入集合为空（§3.2）。
func TestImports_LangOther为空(t *testing.T) {
	src := "import \"x\"\n#include <y>\nrequire 'z'\n"
	if got := Imports([]byte(src), LangOther); len(got) != 0 {
		t.Errorf("LangOther 的 Imports = %v, want 空", got)
	}
}

// 纯函数且稳定：同一输入连算多次字节相同，且结果**排序**（§3.2）。
func TestImports_稳定且有序(t *testing.T) {
	src := []byte("import \"b\"\nimport \"a\"\nimport \"c\"\n")
	first := Imports(src, LangGo)
	for i := 0; i < 5; i++ {
		if got := Imports(src, LangGo); !reflect.DeepEqual(got, first) {
			t.Fatalf("第 %d 次不稳定：%v != %v", i, got, first)
		}
	}
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(first, want) {
		t.Errorf("Imports = %v, want %v", first, want)
	}
}
