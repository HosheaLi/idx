# idx 的检查入口：本地 `make check` 与 CI 跑的是同一组命令，
# 避免"本地绿、CI 红"（.github/workflows/ci.yml 逐条调用这些目标）。

GO ?= go

.PHONY: all check release-check install fmt vet test doc-check cover build perf clean

all: check

# release-check：发布前的索引产物检查（退出码由 idx verify --release 决定）。
# 必须在**仓库根**上跑：插件/CLI 在仓库根建索引，这里用 --repo 指过去。
release-check: build
	$(GO) run ./cmd/idx verify --release --repo "$(CURDIR)/.."

# install：装进 $(go env GOPATH)/bin，插件的 defaultBinPath 默认调那里。
# 改完引擎不装，插件仍会用旧二进制（F 截断口径可能过时）写 INDEX.md。
install:
	$(GO) install ./cmd/idx ./cmd/idx-mcp

# check 是提交前的最小闭环：格式 + 静态检查 + **文档事实一致性** + 全量测试。
check: fmt vet doc-check test

fmt:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
	    echo "gofmt 需要格式化："; echo "$$unformatted"; exit 1; \
	fi; \
	echo "gofmt 干净"

vet:
	$(GO) vet ./...

# doc-check：文档里的事实必须与代码一致——包清单（ARCHITECTURE 与 README 两份树）、
# 命令面、配置键、退出码、MCP 工具描述、数字的唯一来源 docs/METRICS.md 还在不在，
# 以及仓库内 md 的相对链接能不能解析。
# 它就是 internal/doccheck 里的测试，所以 `go test ./...`（CI 的 make cover）也会跑到它。
doc-check:
	$(GO) test ./internal/doccheck/ -v

test:
	$(GO) test ./...

# cover 与 test 同源，只是多打覆盖率：CI 用它（全绿 + 覆盖率可见）。
# 覆盖率**不设硬门槛**——TESTING §3 明确"不测覆盖率数字本身"，
# 纯函数包 ≥90% 是评审口径，不是 CI 断言。
cover:
	$(GO) test ./... -cover

build:
	$(GO) build ./...

# 性能验收：按 TESTING §5 的夹具纪律（真实形态目录树 + file:// 克隆态），
# 会建 6.8k 文件，所以**不在 check 里**，显式跑。
perf:
	IDX_PERF=1 $(GO) test ./internal/cmd/ -run TestStatusPerformance -v
	IDX_PERF=1 $(GO) test ./internal/cmd/ -run TestDirStatus -v

clean:
	rm -f idx idx-mcp
