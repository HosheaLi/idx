# 单仓双包的统一入口：本地与 CI 跑同一组命令。
#
#   make check        = 引擎的 make check（gofmt/vet/doc-check/test）+ 插件的 node --test
#   make cli-check    = 只跑引擎
#   make plugin-test  = 只跑插件
#
# 其余目标（fmt/vet/test/doc-check/cover/build/perf/clean）转发给 cli/，保持原有用法。

GO ?= go
NPM ?= npm

.PHONY: all check cli-check plugin-test fmt vet test doc-check cover build perf clean

all: check

check: cli-check plugin-test

cli-check:
	$(MAKE) -C cli check

plugin-test:
	cd plugin/dsh-idx && $(NPM) test

# 引擎的既有目标：在仓库根原样可用。
fmt vet test doc-check cover build perf clean:
	$(MAKE) -C cli $@
