#!/usr/bin/env python3
"""M0 补充分析：条目体积与 token 成本；并重跑 T3（修正上一版的测试缺陷）。"""
from __future__ import annotations

import json
import os
import os
import re
import statistics as st
import sys

sys.path.insert(0, "~/code/idx/proto")
_HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, _HERE)
import bench  # noqa: E402
import churn  # noqa: E402

d = json.load(open(os.path.join(_HERE, "results.json"), encoding="utf-8"))

print("=" * 76)
print("【一】条目体积与 token 成本  —— 这是本轮最需要警惕的数字")
print("=" * 76)

f_lens = [len(r["content"]) for r in d["t1"]]
s_blocks, s_each = [], []
for r in d["t2"]:
    for row in r["checks"]["明细"]:
        s_each.append(len(row["text"]))
    s_blocks.append(len(r["content"]))
print(f"  F 单条字符数     中位 {st.median(f_lens):.0f}  最大 {max(f_lens)}")
print(f"  S 单条字符数     中位 {st.median(s_each):.0f}  均值 {sum(s_each)/len(s_each):.0f}  "
      f"最大 {max(s_each)}")
print(f"  S 每文件块字符数 中位 {st.median(s_blocks):.0f}  最大 {max(s_blocks)}")

# 对照 aoci 官方索引的实测密度（04 文档 §8）：501 条 / 188,071 字符 / 375 字符每条
AOCI = 375
f_only = st.median(f_lens)
s_only = st.median(s_blocks)
ours_fs = f_only + s_only
print(f"\n  对照 aoci 实测：单条全字段（F+R+A+S）中位 {AOCI} 字符")
print(f"  本次 F+S 两块合计中位 {ours_fs:.0f} 字符  →  {'超出' if ours_fs > AOCI else '未超'}"
      f"（还没算 R 和 A）")
ratio = ours_fs / AOCI
print(f"  比值 {ratio:.2f}×")

# token 换算：实测中文 ≈ 1 token / 1.5 字符（用本轮的 prompt 反推不准，这里用保守 2 字符/token）
for per_file in (ours_fs + 90,):     # +90 ≈ R+A 的保守估计
    tok = per_file / 1.8
    print(f"\n  推估每个索引条目总字符 ≈ {per_file:.0f}  →  ≈ {tok:.0f} token")
    for n in (100, 500):
        print(f"    {n:>4} 个文件 → ≈ {tok*n/1000:.0f}K token"
              f"   （aoci 实测 500 文件 ≈ 47K token）")

print(f"\n  超长 S（>200 字符）占比："
      f"{sum(1 for x in s_each if x > 200)}/{len(s_each)} = "
      f"{sum(1 for x in s_each if x > 200)/len(s_each)*100:.0f}%")

print("\n" + "=" * 76)
print("【二】T3 重跑：只用「有真实旧 F」的文件，修正上一版的测试缺陷")
print("=" * 76)

os.chdir(bench.REPO)
log = churn.git("log", "-n600", "--no-merges", "--name-status", r"--format=%x00%H")
corpus = {p for p in bench.CORPUS}
cases = []
for block in log.split("\x00"):
    if not block.strip():
        continue
    head, _, body = block.partition("\n")
    sha = head.strip()
    if not sha:
        continue
    for row in body.splitlines():
        parts = row.split("\t")
        if len(parts) < 2 or parts[0][0] != "M":
            continue
        p = parts[-1]
        if p not in corpus:
            continue                      # ← 关键修正：跳过没有真实旧 F 的文件
        new, old = churn.git("show", f"{sha}:{p}"), churn.git("show", f"{sha}^:{p}")
        if not new or not old or len(new) > 200_000:
            continue
        if churn.classify(old, new) == "C1":
            cases.append((sha, p))
    if len(cases) >= 6:
        break

print(f"找到 {len(cases)} 个「语料内文件的 C1 改动」（上一版有 4/6 用了占位旧 F，结论无效）\n")
old_fs = {r["path"]: r["content"] for r in d["t1"]}
keeps = 0
for sha, p in cases[:6]:
    diff = churn.git("show", "--format=", "--unified=3", sha, "--", p)
    if len(diff) > 12000:
        diff = diff[:12000] + "\n…（截断）"
    r = bench.chat(bench.PROMPT_C1.format(old_f=old_fs[p], diff=diff))
    verdict = "KEEP" if r["content"].strip().upper().startswith("KEEP") else "REPLACE"
    keeps += verdict == "KEEP"
    print(f"  {sha[:8]} {p.split('/')[-1]:<36} → {verdict}   [{r['wall_s']}s, "
          f"diff {len(diff.splitlines())} 行]")
    print(f"      旧 F: {old_fs[p]}")
    if verdict != "KEEP":
        print(f"      新 F: {r['content'][:160]}")
    print()

print(f"  KEEP 率：{keeps}/{len(cases[:6])} = {keeps/max(len(cases[:6]),1)*100:.0f}%")
print("  （协议设计的判据：C1 改动多数不应改 F。KEEP 率过低说明协议无效，模型会制造抖动）")
