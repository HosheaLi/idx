#!/usr/bin/env python3
"""验证修复：把 F+S 合并成一次调用，并给 S 加硬性长度/锚点约束，看体积能否压到可用区间。

对照组 = 上一轮的两段式 prompt（S 中位 83 字、每文件块 478 字、无长度上限）。
"""
from __future__ import annotations

import json
import os
import re
import statistics as st
import sys

_HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, _HERE)
import bench  # noqa: E402

PROMPT = """为下面这个文件写索引条目。

【F 职责】一句话，中文，不超过 40 字，描述它在项目里承担什么角色。
不要以"这个文件/本文件/该文件"开头。

【S 约束】只写「靠读代码推不出来、但改错了会出事」的隐含前提，最多 2 条。
每条不超过 60 字，格式：S: <约束> @<标识符>
@ 后面**只能是一个标识符名**（如 reset、ALLOWED_CATEGORIES），不能是一段代码。
不要写"注意空指针""处理异常""注意边界"这类通用建议。
确实没有就写：S: NONE

严格按下面格式输出，不要任何多余文字：
F: <职责>
S: <约束> @<标识符>
S: <约束> @<标识符>

文件路径：{path}
```{lang}
{content}
```"""

FILES = [
    "RepoB/Services/<redacted-file>.swift",
    "RepoB/Services/<redacted-file>.swift",
    "RepoB/Views/<redacted-file>.swift",
    "RepoB/Views/<redacted-file>.swift",
    "tools/finetune/<redacted-symbol>.py",
    "RepoB/Tests/<redacted-file>.swift",
]

rows = []
for i, p in enumerate(FILES, 1):
    src = bench.read(p)
    r = bench.chat(PROMPT.format(path=p, lang=bench.lang_of(p), content=src), max_tokens=400)
    out = r["content"]
    f_line = next((l for l in out.splitlines() if l.strip().startswith("F:")), "")
    s_lines = [l for l in out.splitlines() if l.strip().startswith("S:")]
    f_text = f_line.partition(":")[2].strip()
    anchors_ok = 0
    for l in s_lines:
        if "NONE" in l.upper():
            continue
        a = l.partition("@")[2].strip().strip("`")
        if a and " " not in a and any(a in src for _ in [0]):
            anchors_ok += 1
    s_chars = sum(len(l) for l in s_lines if "NONE" not in l.upper())
    rows.append({"path": p, "wall": r["wall_s"], "in": r["prompt_n"], "out": r["pred_n"],
                 "f": f_text, "f_len": len(f_text), "s_lines": len(
                     [l for l in s_lines if "NONE" not in l.upper()]),
                 "s_chars": s_chars, "anchors_ok": anchors_ok,
                 "f_ok": 0 < len(f_text) <= 60 and not re.match(r"^(这个|本|该)?文件", f_text)})
    print(f"[{i}/{len(FILES)}] {p.split('/')[-1]}  [{r['wall_s']}s, in {r['prompt_n']}]")
    print(f"    {f_line.strip()}")
    for l in s_lines:
        print(f"    {l.strip()}")
    print()

print("=" * 74)
print("修复后 vs 上一轮（两段式、无长度限制）")
print("=" * 74)
print(f"  调用次数        每文件 1 次（上一轮 2 次）")
print(f"  单次墙钟        中位 {st.median(r['wall'] for r in rows):.1f}s")
print(f"  输入 token      中位 {st.median(r['in'] for r in rows)}")
print(f"  F 合规率        {sum(r['f_ok'] for r in rows)}/{len(rows)}")
print(f"  S 条数合计      {sum(r['s_lines'] for r in rows)}  （上一轮 41 条 / 12 文件）")
print(f"  F+S 字符/文件   中位 {st.median([r['f_len']+r['s_chars'] for r in rows]):.0f}"
      f"  （上一轮 511）")
print(f"  锚点为单一标识符 {sum(r['anchors_ok'] for r in rows)}/{sum(r['s_lines'] for r in rows)}")
tot = st.median([r['f_len'] + r['s_chars'] for r in rows]) + 90
print(f"\n  推估每文件总字符 ≈ {tot:.0f} → ≈ {tot/1.8:.0f} token")
print(f"    100 文件 ≈ {tot/1.8*100/1000:.0f}K token   500 文件 ≈ {tot/1.8*500/1000:.0f}K token")
print(f"    （aoci 实测 500 文件 ≈ 47K token）")
