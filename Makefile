# 单仓双包的统一入口：本地与 CI 跑同一组命令。
#
#   make check          = 引擎的 make check（gofmt/vet/doc-check/test）+ 插件的 node --test
#   make release-check  = check 全绿 + `idx verify --release`（发布产物里 F! 截断必须为 0）
#   make install        = 把 idx / idx-mcp 装进 $(go env GOPATH)/bin（插件默认调那里）
#   make cli-check      = 只跑引擎
#   make plugin-test    = 只跑插件
#
# 其余目标（fmt/vet/test/doc-check/cover/build/perf/clean）转发给 cli/，保持原有用法。

GO ?= go
NPM ?= npm

.PHONY: all check release-check install cli-check plugin-test fmt vet test doc-check cover build perf clean

all: check

check: cli-check plugin-test

# 发布前的最后一道闸：先把代码测绿，再断言 INDEX.md 里没有 F! 残句。
# `GATE 丢弃` 的历史累计（rejected.tsv）不参与判定——那是历史事实，不是本次产物质量。
release-check: check
	$(MAKE) -C cli release-check

# 插件默认调 `$(go env GOPATH)/bin/idx`（见 plugin/dsh-idx/lib/idxcli.js 的 defaultBinPath）。
# 改了引擎不重装，插件就会继续用旧二进制写 INDEX.md——2026-12-10 那次 F! 截断事故
# 就是这么来的（旧口径 D22 的 40/55，把 F 切成半句）。
install:
	$(MAKE) -C cli install

cli-check:
	$(MAKE) -C cli check

plugin-test:
	cd plugin/dsh-idx && $(NPM) test

# 引擎的既有目标：在仓库根原样可用。
fmt vet test doc-check cover build perf clean:
	$(MAKE) -C cli $@
