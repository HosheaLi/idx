package svnsrc_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HosheaLi/idx/internal/source"
	"github.com/HosheaLi/idx/internal/source/svnsrc"
)

// 性能实测（PRD §7.5 的 **D6**：`svn status -q` 的成本从未实测过）。
//
// 默认**跳过**：它要建一个几千文件、几十 MB 的真实形态仓库（几十秒），
// 不该拖慢 `go test ./...`。跑法：
//
//	IDX_SVN_PERF=1 go test ./internal/source/svnsrc/ -run TestPerf -v
//
// 它打印的每一行都对应一条**显式列出的子进程**（TESTING §5 的夹具纪律：
// 报端到端数字必须说清跑的是哪几个子进程），外加纯本地计算（内容 sha256）。
//
// **门槛**：本文件不写死阈值——数字与门槛由报告定（Lead 的要求）。
// 这里只有一条"回归哨兵"，比实测慢一个量级才会红。
func TestPerf(t *testing.T) {
	if os.Getenv("IDX_SVN_PERF") == "" {
		t.Skip("设置 IDX_SVN_PERF=1 才跑性能实测（会建 ~5k 文件的仓库，几十秒）")
	}
	svnAvailable(t)

	scale := 6600
	root, wantFiles := newSyntheticWorkingCopy(t, scale)
	src, err := svnsrc.Open(context.Background(), root)
	if err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	ctx := context.Background()

	println := func(format string, args ...any) {
		t.Logf(format, args...)
	}
	println("夹具：%d 个受版本控制文件（生成器自己数的），目录树形态见 newSyntheticWorkingCopy", wantFiles)
	println("子进程清单（每条都是 svn 1.14.5，路径 %s）：", root)

	bench := func(label string, f func() error) time.Duration {
		// 一次热身（页缓存/仓库缓存不该算进稳态），再取三次中位数。
		if err := f(); err != nil {
			t.Fatalf("%s 失败: %v", label, err)
		}
		var runs []time.Duration
		for i := 0; i < 3; i++ {
			start := time.Now()
			if err := f(); err != nil {
				t.Fatalf("%s 失败: %v", label, err)
			}
			runs = append(runs, time.Since(start))
		}
		med := median(runs)
		println("%-46s %8.1f ms   （三次：%v）", label, float64(med.Microseconds())/1000, runs)
		return med
	}

	bench("svn status -q <wc>  ← D6 的主角", func() error {
		return runSVNErr("", "status", "-q", "--non-interactive", root)
	})
	bench("svn status -v --xml --no-ignore  ← 本实现枚举用（Files/Changed）", func() error {
		return runSVNErr("", "status", "-v", "--xml", "--no-ignore", "--non-interactive", root)
	})

	id := identify(t, src)
	println("Identify() = %s", id)
	bench("svnversion <wc>              → Identify", func() error {
		_, err := src.Identify(ctx)
		return err
	})

	var lastFiles []source.FileMeta
	medFiles := bench("Files(\"\")  = status -v --xml + 逐文件 sha256", func() error {
		metas, err := src.Files(ctx, source.Current)
		lastFiles = metas
		return err
	})
	if len(lastFiles) != wantFiles {
		t.Errorf("Files 返回 %d 条，want %d（受版本控制文件数由夹具生成器独立数出）", len(lastFiles), wantFiles)
	}

	idx := source.Indexed{Kind: source.KindSVN, ID: id, Baselines: map[string]string{}}
	for _, m := range lastFiles {
		idx.Baselines[m.Path] = m.Digest
	}
	bench("Changed() = status -v --xml + 基线摘要比对", func() error {
		_, err := src.Changed(ctx, idx)
		return err
	})
	bench("CoveredBy() 快路径 = svnversion 比修订（不碰工作区）", func() error {
		_, err := src.CoveredBy(ctx, idx, []string{lastFiles[0].Path})
		return err
	})
	// 修订落后时走 scoped diff（门禁在"索引落后"时的路径）。
	behind := source.Indexed{Kind: source.KindSVN, ID: "1", Baselines: idx.Baselines}
	bench("CoveredBy() 慢路径 = svn diff --summarize --xml + 客户端求交", func() error {
		_, err := src.CoveredBy(ctx, behind, []string{lastFiles[0].Path})
		return err
	})
	bench("Read(rev=src_id, 单文件) = svn cat", func() error {
		_, err := src.Read(ctx, id, lastFiles[0].Path)
		return err
	})

	// 回归哨兵：不是门槛，只挡住"慢了一个量级"的退化（门槛由报告定）。
	if medFiles > 30*time.Second {
		t.Errorf("Files 中位耗时 %v 超过 30s 哨兵值：先查是不是把 svn cat 逐文件跑成了主路径", medFiles)
	}
}

func runSVNErr(dir string, args ...string) error {
	cmd := exec.Command("svn", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Run()
}

func median(ds []time.Duration) time.Duration {
	s := append([]time.Duration(nil), ds...)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s[len(s)/2]
}

// newSyntheticWorkingCopy 建一个"真实形态"的 svn 仓库：多语言、多目录深度、
// 混合体积（含一个 >256KB 的文件与一批 *.min.js），与 docs/research/08 的
// 真实工程形态同族（Java + Web 前端 + 资源文件）。
//
// ⚠️ 每个路径**只写一次**：早先用取模命名（`s{i%11}.css`）导致同一个路径被写多次，
// 于是"生成器数的文件数"（写入次数）与 `Files` 返回的集合（去重后的路径）对不上，
// 看起来像实现漏文件。返回值是**唯一路径数**，由生成器自己数（独立事实源）。
func newSyntheticWorkingCopy(t *testing.T, n int) (string, int) {
	t.Helper()
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	runSvnadmin(t, "create", repo)
	dst := filepath.Join(base, "wc")
	runSVN(t, "", "checkout", "-q", "--non-interactive", "file://"+repo, dst)

	seen := map[string]bool{}
	write := func(rel, content string) {
		if seen[rel] {
			t.Fatalf("夹具缺陷：路径 %s 被写了两次（生成器必须产出唯一路径）", rel)
		}
		seen[rel] = true
		abs := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	java := strings.Repeat("    // 方法说明与实现\n    public void m(int x) { int y = x + 1; }\n", 30)
	js := strings.Repeat("function f(a){var s=0;for(var i=0;i<a.length;i++){s+=a[i];}return s;}\n", 12)

	// 按真实工程的比例分配：Java 40% / 前端 JS 20% / CSS 10% / 压缩产物 5% /
	// 资源 XML 7% / 文档 5% / 配置 5% / 脚本 余下。
	cats := []struct {
		name  string
		share int // 千分比
		make  func(i int) (string, string)
	}{
		{"java", 400, func(i int) (string, string) {
			return fmt.Sprintf("src/main/java/com/example/app/mod%d/Cls%d.java", i%37, i),
				fmt.Sprintf("package com.example.app.mod%d;\n\npublic class Cls%d {\n%s}\n", i%37, i, java)
		}},
		{"js", 200, func(i int) (string, string) {
			return fmt.Sprintf("src/main/webapp/WEB-INF/static/js/mod%d/app%d.js", i%23, i), js
		}},
		{"css", 100, func(i int) (string, string) {
			return fmt.Sprintf("src/main/webapp/WEB-INF/static/css/theme%d/s%d.css", i%11, i),
				strings.Repeat("body{margin:0}\n", 30)
		}},
		{"minjs", 50, func(i int) (string, string) {
			return fmt.Sprintf("src/main/webapp/WEB-INF/static/js/vendor/lib%d.min.js", i),
				strings.Repeat("var x=1;", 200)
		}},
		{"xml", 70, func(i int) (string, string) {
			return fmt.Sprintf("src/main/resources/mapper/M%d.xml", i),
				"<mapper>\n" + strings.Repeat("<sql/>\n", 40) + "</mapper>\n"
		}},
		{"md", 50, func(i int) (string, string) {
			return fmt.Sprintf("docs/chapter%d/note%d.md", i%13, i),
				"# 说明\n\n" + strings.Repeat("中文内容。\n", 40)
		}},
		{"properties", 50, func(i int) (string, string) {
			return fmt.Sprintf("src/main/resources/conf%d.properties", i), strings.Repeat("k=v\n", 60)
		}},
		{"sh", 80, func(i int) (string, string) {
			return fmt.Sprintf("tools/script%d.sh", i), strings.Repeat("#!/bin/sh\necho hi\n", 20)
		}},
	}
	for _, c := range cats {
		count := n * c.share / 1000
		for i := 0; i < count; i++ {
			rel, content := c.make(i)
			write(rel, content)
		}
	}
	// 两个"体积超限"的文件（覆盖集合会排除它们，但 status 仍要遍历）。
	write("src/main/resources/big/FileUtils.java", "// big\n"+strings.Repeat("x", 757*1024))
	write("assets/logo.png", "\x89PNG\r\n\x1a\n"+strings.Repeat("0", 4096))

	runSVN(t, dst, "add", "-q", "--force", ".")
	start := time.Now()
	runSVN(t, dst, "commit", "-q", "-m", "init", "--non-interactive", dst)
	t.Logf("夹具提交耗时 %.1f s（svn add --force + svn commit，一次性建仓）", time.Since(start).Seconds())
	return dst, len(seen)
}
