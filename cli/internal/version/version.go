// Package version 是产品版本号的唯一来源。
//
// 它有两个出口：CLI 的 `idx --version` 与 MCP `initialize` 的 `serverInfo.version`。
// 写成一处是因为"两个出口各自维护一个字符串"必然会漂，而 MCP 客户端会把
// serverInfo 当成服务端身份的一部分。
//
// 版本只在**发版时**改（改它等于声明一个发布）；开发期的提交不动它。
// 每个版本的变更记录在 CHANGELOG.md。
package version

// Version 是当前发布版本，语义化版本号（SemVer）。
const Version = "0.0.1"
