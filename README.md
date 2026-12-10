# idx 单仓双包

[中文](README.md) | [English](README.en.md)

在项目根维护一份**能自证新鲜度**的代码索引（`INDEX.md`），让 AI coding agent
用最少 token 建立全局认知。本仓库同时维护**索引引擎**与 **DSH 插件**两个独立产物。

## 仓库结构

| 目录 | 产物 | 技术栈 | 入口 |
|---|---|---|---|
| [`cli/`](cli/README.md) | `idx` / `idx-mcp` | Go 1.26+ | [`cli/README.md`](cli/README.md)、[`cli/ARCHITECTURE.md`](cli/ARCHITECTURE.md) |
| [`plugin/dsh-idx/`](plugin/dsh-idx/README.md) | DSH 插件 `dsh-idx` | Node ESM（无构建链，Node ≥ 22） | [`plugin/dsh-idx/README.md`](plugin/dsh-idx/README.md) |

两个产物不是同一层代码：插件通过 `idx` 的命令行契约（退出码、`status --json` 字段、
汇总行）依赖引擎，**不 import 引擎源码**。

**为什么放在一个仓库**：两边经常成对改动（例如"删除工作区"同时涉及 CLI 的
`idx repos rm` 与面板的删除按钮/清理逻辑）。同仓能让契约与消费方在同一个 commit
里评审，避免只改一半。

## 快速开始

```bash
# 引擎：构建与全部检查；install 装进 $(go env GOPATH)/bin（插件的默认 IDX_BIN）
cd cli && make check && make install

# 插件：单测（Node ≥ 22，零第三方依赖）
cd plugin/dsh-idx && npm test
```

> 改了 `cli/` 的索引生成逻辑后**必须重装**（`make install`）：插件调的是
> `~/go/bin/idx`，不重装就会继续用旧二进制写 `INDEX.md`。插件会拦下能力过期的
> 二进制（见 [plugin/dsh-idx/README.md](plugin/dsh-idx/README.md#idx-二进制过期会被拒绝)）。

插件是本地目录安装：DSH profile 的 `node_modules/dsh-idx` 指向本仓库的
`plugin/dsh-idx`，并在 profile 的 `cordis.patch.yml` 里登记该绝对路径。
换目录后两处都要更新（或重新安装一次）。

## 验证

```bash
make check          # = cli 的 make check（gofmt/vet/doc-check/test）+ 插件 node --test
make release-check  # check + `idx verify --release`（发布产物里 F! 截断必须为 0）
make install        # 装 idx / idx-mcp 到 $(go env GOPATH)/bin
make cli-check      # 只跑引擎
make plugin-test    # 只跑插件
```

索引本身（`INDEX.md`）在**仓库根**，覆盖 `cli/` 与 `plugin/` 两个子项目；读条目用
`idx read <path>`，更新用 `idx sync`（花模型钱，按需）。

## 环境要求

- Go 1.26+（引擎与检查）
- Node ≥ 22（插件单测；插件运行时由 DSH 宿主提供）
- `git` ≥ 2.30 或 `svn` CLI（可选；没有版本控制的目录走 `dir` backend，零外部依赖）

## 许可

- `cli/`：Apache-2.0（见根目录 [`LICENSE`](LICENSE) 与 [`NOTICE`](NOTICE)）。
- `plugin/dsh-idx/`：MIT（见该目录 [`LICENSE`](plugin/dsh-idx/LICENSE) 与 `package.json` 的 `license` 字段）。
