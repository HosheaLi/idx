#!/usr/bin/env python3
"""RepoA 补充：① 定位 F 合规失败的具体原因；② 在 RepoA 上回放固定预算重写，验证有界性。"""
from __future__ import annotations

import difflib
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import bench_p01 as B  # noqa: E402

import subprocess  # noqa: E402


def git(*a: str) -> str:
    r = subprocess.run(("git", "-c", "core.quotepath=false") + a, capture_output=True,
                       text=True, errors="replace", cwd=B.REPO)
    return r.stdout if r.returncode == 0 else ""


print("=" * 84)
print("① F 合规失败定位")
print("=" * 84)
d = json.load(open(os.path.join(HERE, "p01_results.json"), encoding="utf-8"))
for r in d["files"]:
    if not r["f_合规"]:
        why = "超过 40 字" if r["f_len"] > B.MAX_F else "以「文件」开头"
        print(f"  ❌ {r['path'].split('/')[-1]}  ({r['f_len']} 字，{why})")
        print(f"     {r['f']}")
        cjk = sum(1 for c in r["f"] if "\u4e00" <= c <= "\u9fff")
        print(f"     其中汉字 {cjk} 个、拉丁字符 {r['f_len']-cjk} 个 → 混合语言导致字数膨胀")
print("\n  合规的 F 字数分布：",
      sorted(r["f_len"] for r in d["files"] if r["f_合规"]))

# ---------------------------------------------------------------- 回放
REWRITE = """下面是一个文件的当前职责描述，以及它刚刚发生的一次改动。

请在 **不超过 {cap} 个汉字**的预算内，重新表述这个文件的职责。

规则：
- 只描述「它在项目里承担什么角色」，不描述实现细节、样式、枚举值、某个分支的处理
- 如果职责没有变化，就尽量沿用原描述（可以原样输出）
- 如果需要更新，请**整体重写**，不要在原文后面追加；把非核心内容挤掉，而不是越写越长
- 不要分号堆砌；一句话
- 只输出这一句话，不要任何前缀、引号或解释

当前职责描述：{old_f}

改动内容：
```diff
{diff}
```"""

JUDGE = """下面是一个文件的改动，以及它改动前的职责描述。

判断：这次改动之后，这个文件的**职责描述是否还需要修改**？

只输出下面两种之一，不要任何其他内容：
KEEP
REPLACE: <新的职责描述>

改动前的职责描述：{old_f}

改动内容：
```diff
{diff}
```"""

os.chdir(B.REPO)
# 找语料里历史最多的文件
best, best_n = None, 0
for p in B.CORPUS:
    n = len(git("log", "-n60", "--no-merges", "--format=%H", "--", p).split())
    if n > best_n:
        best, best_n = p, n
print("\n" + "=" * 84)
print(f"② 回放测试：{best}（历史 {best_n} 次改动，取最近 6 次）")
print("=" * 84)

shas = list(reversed(git("log", "-n6", "--no-merges", "--format=%H", "--", best).split()))
base_c = git("show", f"{shas[0]}^:{best}")
g = B.chat(B.PROMPT.format(path=best, lang="swift", content=base_c), max_tokens=300)
f_line = next((l for l in g["content"].splitlines() if l.strip().startswith("F:")), "F: ")
f_j = f_r = f_line.partition(":")[2].strip()
start_len = len(f_j)
print(f"{'起点':<40} 判定式 {len(f_j):>3} 字 | 重写式 {len(f_r):>3} 字")
print(f"   {f_j}\n")

rows = [(start_len, len(f_r), f_j, f_r)]
for i, sha in enumerate(shas, 1):
    subj = git("log", "-1", "--format=%s", sha)[:32].strip()
    diff = git("show", "--format=", "--unified=3", sha, "--", best)
    if len(diff) > 14000:
        diff = diff[:14000] + "\n…（截断）"

    rb = B.chat(JUDGE.format(old_f=f_j, diff=diff), max_tokens=300)
    out = rb["content"].strip()
    if not out.upper().startswith("KEEP"):
        for l in out.splitlines():
            if l.strip().upper().startswith("REPLACE"):
                t = l.partition(":")[2].strip()
                if t:
                    f_j = t
                break

    rw = B.chat(REWRITE.format(old_f=f_r, diff=diff, cap=B.MAX_F), max_tokens=200)
    nf = rw["content"].strip().splitlines()[0] if rw["content"].strip() else ""
    if nf:
        f_r = nf

    rows.append((len(f_j), len(f_r), f_j, f_r))
    print(f"{i}. {subj:<37} 判定式 {len(f_j):>3} 字 | 重写式 {len(f_r):>3} 字")

print("\n" + "-" * 84)
print(f"{'':<40}{'判定式':>8}{'重写式':>9}")
print(f"{'起点':<40}{rows[0][0]:>8}{rows[0][1]:>9}")
print(f"{'6 次提交后':<40}{rows[-1][0]:>8}{rows[-1][1]:>9}")
print(f"{'倍数':<40}{rows[-1][0]/rows[0][0]:>7.2f}×{rows[-1][1]/rows[0][1]:>8.2f}×")

print("\n判定式的 F 演化：")
for r in rows:
    print(f"  {r[0]:>3} 字  {r[2]}")
print("\n重写式的 F 演化：")
for r in rows:
    print(f"  {r[1]:>3} 字  {r[3]}")
