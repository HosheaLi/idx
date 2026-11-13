/**
 * 每 agent 的提示段文本。
 *
 * 只写**稳定事实**：段文本一变，system prompt 就要重写，整段前缀缓存作废。
 * 所以这里刻意不写 CLEAN/STALE、不写覆盖文件数——那些每次同步都可能变，
 * 让模型用 `idx_status` 去拿（约 80ms，零模型调用）。
 *
 * @module dsh-idx/prompt
 */

/** 段名：作用域内唯一，重绑时按它去重。 */
export const SECTION_NAME = 'idx:index';

/**
 * 外部贡献的段排序号。
 *
 * 官方把内建段集中在 −1000…10200 区间里稀疏分配；外部贡献「可用任意有限 order」。
 * 这里取 300：落在内建 guidance 之后、运行时环境段（10000+）之前，语义上属于
 * "工具使用纪律"，不该盖过身份与环境描述。
 */
export const SECTION_ORDER = 300;

/**
 * 生成段文本。
 *
 * @param params - 上下文。
 * @param params.root - 项目根（绝对路径）；只作为定位信息出现在句尾。
 * @returns 提示段正文（约 100 token）。
 */
export function buildSectionText({ root }) {
  return [
    '本工作区已启用 idx 索引（只读工具：idx_status / idx_read / idx_verify）。',
    '读代码前先调用 idx_status 拿新鲜度；要知道一个文件"干什么、有什么隐含约束"时用 idx_read，',
    '它比通读原文便宜一个数量级，而且第一行就是新鲜度裁决。',
    '同一文件在本会话里已读过时优先复用已有内容；确定要改的那个文件再 read 原文。',
    `索引根：${root}`,
  ].join('');
}
