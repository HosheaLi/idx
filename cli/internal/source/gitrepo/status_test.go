package gitrepo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/HosheaLi/idx/internal/source"
)

// TestStatusBetween_五种状态位与命名改动的两段路径 钉住 git 的输出契约。
//
// 期望值来自**手工实测**（Apple Git 2.54，本机，夹具与下面逐条对应）：
//
//	$ git diff --name-status -M -z HEAD~1 HEAD | od -c
//	D \0 b.go \0 M \0 d/c.go \0 A \0 new.go \0 R100 \0 a.go \0 renamed.go \0
//
// 也就是说：状态 token 与路径交替，改名多带一段旧路径，分数是 `R100` 而不是 `R`。
// 解析器必须只取首字母——否则上层的 `switch status` 永远匹配不上 `'R'`。
func TestStatusBetween_五种状态位与命名改动的两段路径(t *testing.T) {
	root := newTestRepo(t)
	ctx := context.Background()

	mustWrite(t, root, "a.go", "package a\n")
	mustWrite(t, root, "b.go", "package b\n")
	mustWrite(t, root, filepath.Join("d", "c.go"), "package d\n")
	runGit(t, root, "add", "-A")
	commit(t, root, "one")
	from := head(t, root)

	runGit(t, root, "mv", "a.go", "renamed.go")
	if err := os.Remove(filepath.Join(root, "b.go")); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, root, "new.go", "package new\n")
	mustWrite(t, root, filepath.Join("d", "c.go"), "package d // changed\n")
	runGit(t, root, "add", "-A")
	commit(t, root, "two")
	to := head(t, root)

	repo := openRepo(t, root)
	got, err := repo.StatusBetween(ctx, from, to)
	if err != nil {
		t.Fatalf("StatusBetween: %v", err)
	}

	want := []source.FileChange{
		{Path: "b.go", Status: 'D'},
		{Path: "d/c.go", Status: 'M'},
		{Path: "new.go", Status: 'A'},
		{Path: "renamed.go", Status: 'R', OldPath: "a.go"},
	}
	if len(got) != len(want) {
		t.Fatalf("变化条数 = %d，期望 %d：%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条 = %+v，期望 %+v", i+1, got[i], want[i])
		}
	}
}

// TestStatusBetween_同一提交无变化 断言 from==to 时是空清单而不是错误。
//
// 依据：`git diff <x> <x>` 的权威行为是空输出、exit 0。
// 这条承重——sync 用"变化集为空"表示"无事可做"，把它变成错误就会让
// 一次无改动的 sync 直接失败。
func TestStatusBetween_同一提交无变化(t *testing.T) {
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "one")
	rev := head(t, root)

	got, err := openRepo(t, root).StatusBetween(context.Background(), rev, rev)
	if err != nil {
		t.Fatalf("StatusBetween: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("同一提交之间应为空，实际 %+v", got)
	}
}

// TestStatusBetween_参数缺失或提交不存在时报错 与 ChangedBetween 同一条纪律。
//
// 依据：ARCHITECTURE §3.4 与 gitrepo.ChangedBetween 的既有注释——
// "空清单"在上游的意思是「没有变化」，而这里的真实意思是「无法比对」；
// 把后者静默成前者就是一次 CLEAN 假阳性。空 rev 尤其危险：`git diff <from>`
// 只给一个 rev 时比的是 from↔工作区，那正是被禁用的工作区谓词。
func TestStatusBetween_参数缺失或提交不存在时报错(t *testing.T) {
	root := newTestRepo(t)
	writeFixture(t, root)
	runGit(t, root, "add", "-A")
	commit(t, root, "one")
	rev := head(t, root)
	repo := openRepo(t, root)
	ctx := context.Background()

	for _, tc := range []struct {
		name     string
		from, to string
	}{
		{"from 为空", "", rev},
		{"to 为空", rev, ""},
		{"两个都为空", "", ""},
		{"from 不存在", "0000000000000000000000000000000000000000", rev},
		{"to 不存在", rev, "0000000000000000000000000000000000000000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.StatusBetween(ctx, tc.from, tc.to)
			if err == nil {
				t.Fatalf("期望报错，实际返回 %+v", got)
			}
			if got != nil {
				t.Errorf("报错时不得返回清单，实际 %+v", got)
			}
		})
	}
}

// TestStatusBetween_特殊路径原样输出 是 `-z` 的承重面。
//
// 依据：包注释里实测过——不带 `-z` 时 `中文.go` 输出成 `"\344\270\255\346\226\207.go"`、
// `qu"ote.go` 输出成 `"qu\"ote.go"`。状态位命令同样要带 `-z`，否则改名/删除的路径
// 会变成假路径，上层 `Read` 必定失败。
func TestStatusBetween_特殊路径原样输出(t *testing.T) {
	root := newTestRepo(t)
	mustWrite(t, root, "中文.go", "package a\n")
	mustWrite(t, root, `qu"ote.go`, "package b\n")
	mustWrite(t, root, "name with space.go", "package c\n")
	runGit(t, root, "add", "-A")
	commit(t, root, "one")
	from := head(t, root)

	for _, p := range []string{"中文.go", `qu"ote.go`, "name with space.go"} {
		if err := os.Remove(filepath.Join(root, p)); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, root, "add", "-A")
	commit(t, root, "two")
	to := head(t, root)

	got, err := openRepo(t, root).StatusBetween(context.Background(), from, to)
	if err != nil {
		t.Fatalf("StatusBetween: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("变化条数 = %d，期望 3：%+v", len(got), got)
	}
	seen := map[string]bool{}
	for _, c := range got {
		if c.Status != 'D' {
			t.Errorf("%q 的状态位 = %q，期望 'D'", c.Path, string(c.Status))
		}
		seen[c.Path] = true
	}
	for _, p := range []string{"中文.go", `qu"ote.go`, "name with space.go"} {
		if !seen[p] {
			t.Errorf("路径 %q 没有被原样报出，实际 %+v", p, got)
		}
	}
}

// TestStatusBetween_实现了可选接缝 让"签名写错"在编译期现形。
//
// 依据：source.ChangeDetail 的文档——它不进 Source 接口，所以没有这行断言时，
// 签名漂移只会表现为上层类型断言失败后静默退化成"保守按 C4 处理"。
func TestStatusBetween_实现了可选接缝(t *testing.T) {
	var src source.Source = openRepo(t, newTestRepo(t))
	if _, ok := src.(source.ChangeDetail); !ok {
		t.Fatal("*gitrepo.Repo 应当实现 source.ChangeDetail")
	}
}

func mustWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
