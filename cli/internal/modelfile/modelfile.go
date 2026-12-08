// Package modelfile 是模型层：OpenAI 兼容客户端 + 内容寻址缓存 + prompt v1。
//
// 三块拼在一起只为一件事——**把模型产物冻结在首次生成上**（ARCHITECTURE §5.4）。
// 实测云端 `temperature=0` 跑 5 次，`S` 得到 4 个不同版本；没有缓存，"同一提交重跑"
// 会得到不同的索引字节，`sync` 的最小性（I4）与 I5′ 的续做都成立不了。
// 所以缓存**不是优化，是正确性必需**。
//
// 包边界（M2 冻结文档 §3.5 末）：
//
//   - **不 import internal/entry**：`entry` 是纯函数包（三条闸门），本包是 IO 包，
//     依赖方向应当指向纯函数而不是反过来。两者唯一的耦合面是 GenInput。
//   - **不 import internal/localcfg**：一个是"文件形状"，一个是"运行时形状"，
//     映射只有五行，放在 internal/cmd。
//   - **不做配置判定**：没有 Configured()、没有 ErrNoKey。"该不该降级为骨架索引"
//     由 cmd 决定（它同时看得见 localcfg 与 os.Getenv），本包只负责"发请求"（D21）。
//
// 零第三方依赖：只用 net/http / encoding/json / crypto/sha256。
package modelfile
