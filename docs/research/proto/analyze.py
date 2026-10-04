#!/usr/bin/env python3
"""汇总 M0 基准测试结果。"""
from __future__ import annotations

import json
import os
import statistics as st

d = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)),
                            "results.json"), encoding="utf-8"))
t1, t2, t3 = d["t1"], d["t2"], d["t3"]


def avg(xs):
    return sum(xs) / len(xs) if xs else 0


print("=" * 78)
print(f"模型 {d['model']}   仓库 {d['repo']}")
print(f"总墙钟 {d['total_wall_s']}s；语料 {len(t1)} 个文件，共 {2*len(t1)+len(t3)} 次调用")
print("=" * 78)

print("\n【效率】")
allc = t1 + t2 + t3
print(f"  单次调用墙钟      中位 {st.median(c['wall_s'] for c in allc):.1f}s  "
      f"均值 {avg([c['wall_s'] for c in allc]):.1f}s  "
      f"最大 {max(c['wall_s'] for c in allc):.1f}s")
print(f"  输入 token        中位 {st.median(c['prompt_n'] for c in allc):.0f}  "
      f"最大 {max(c['prompt_n'] for c in allc)}")
pre = [c['prompt_n'] / (c['prompt_ms'] / 1000) for c in allc if c['prompt_ms'] > 0]
gen = [c['pred_tps'] for c in allc if c['pred_tps'] > 0]
print(f"  预填吞吐          中位 {st.median(pre):.0f} tok/s")
print(f"  生成吞吐          中位 {st.median(gen):.1f} tok/s")
print(f"  输出 token        中位 {st.median(c['pred_n'] for c in allc):.0f}")

# 按文件规模看成本
print("\n  按文件规模（T1+T2 每个文件两次调用）：")
for r in t1:
    s = next(x for x in t2 if x["path"] == r["path"])
    print(f"    {r['lines']:>4} 行  {r['wall_s']+s['wall_s']:>6.1f}s  "
          f"in {r['prompt_n']+s['prompt_n']:>5} tok  {r['path'].split('/')[-1]}")

print("\n【T1 职责 F】")
print(f"  单行输出率        {sum(r['checks']['单行'] for r in t1)}/{len(t1)}")
print(f"  以“文件”开头率     {sum(r['checks']['以文件开头'] for r in t1)}/{len(t1)}")
print(f"  超过 60 字        {sum(r['checks']['过长'] for r in t1)}/{len(t1)}")
ment = sum(len(r['checks']['提到标识符']) for r in t1)
ghost = sum(len(r['checks']['源码中不存在']) for r in t1)
print(f"  标识符幻觉        {ghost}/{ment} = {ghost/ment*100:.0f}%" if ment else "  标识符幻觉  无")
print(f"  空输出            {sum(1 for r in t1 if not r['content'])}/{len(t1)}")
print("\n  —— 全部 F 输出 ——")
for r in t1:
    g = ("  ⚠️幻觉:" + ",".join(r['checks']['源码中不存在'])) if r['checks']['源码中不存在'] else ""
    print(f"  · {r['content']}{g}")

print("\n【T2 约束 S】")
rows = [r for r in t2 if r['checks']['条数']]
print(f"  产出条数          中位 {st.median([r['checks']['条数'] for r in t2])}  "
      f"合计 {sum(r['checks']['条数'] for r in t2)}")
print(f"  输出 NONE 的文件   {sum(1 for r in t2 if r['checks']['条数']==0)}/{len(t2)}")
ar = [r['checks']['锚点有效率'] for r in rows if r['checks']['锚点有效率'] is not None]
pr = [r['checks']['泛泛而谈率'] for r in rows if r['checks']['泛泛而谈率'] is not None]
print(f"  锚点有效率        均值 {avg(ar)*100:.0f}%   （锚点里的标识符确实出现在源码中）")
print(f"  泛泛而谈率        均值 {avg(pr)*100:.0f}%   （含“注意/异常/边界/性能”等空话）")
print(f"  格式合规文件      {sum(1 for r in t2 if r['checks']['条数'] or 'NONE' in r['content'].upper())}/{len(t2)}")
print("\n  —— 全部 S 输出 ——")
for r in t2:
    print(f"\n  ▶ {r['path'].split('/')[-1]}")
    if not r['checks']['条数']:
        print(f"    {r['content'][:120] or '(空)'}")
        continue
    for row in r['checks']['明细']:
        mark = []
        if not row['锚点有效']:
            mark.append("锚点无效")
        if row['泛泛而谈']:
            mark.append("泛泛而谈")
        print(f"    {row['text']}")
        print(f"      @{row['anchor']}   {'⚠️ ' + '/'.join(mark) if mark else '✓'}")

print("\n【T3 C1 的 KEEP/REPLACE】")
print(f"  判定为 KEEP 的     {sum(1 for r in t3 if r['verdict']=='KEEP')}/{len(t3)}")
for r in t3:
    print(f"  · {r['sha']} {r['path'].split('/')[-1]:<34} → {r['verdict']}")
    if r['verdict'] != 'KEEP':
        print(f"      {r['content'][:100]}")
