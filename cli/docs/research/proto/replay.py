#!/usr/bin/env python3
"""决定性测试：连续回放真实提交，看 F 长度会不会累积膨胀。

这是判定式最致命的失败模式——每次提交追加一点，100 次后就成一段话。
直接拿 <redacted-file>.swift 最近 6 次改动按时间顺序回放，
两种协议各跑一遍，看 F 长度曲线。
"""
from __future__ import annotations

import os
import sys

_HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, _HERE)
import bench  # noqa: E402
import churn  # noqa: E402
import keepfix  # noqa: E402
import keepfix2  # noqa: E402

PATH = "RepoB/Views/<redacted-file>.swift"


def main() -> int:
    os.chdir(bench.REPO)
    # 该文件最近的改动，按时间正序
    log = churn.git("log", "-n60", "--no-merges", "--format=%H", "--", PATH).split()
    shas = list(reversed(log[:6]))
    print(f"回放 {PATH} 的最近 {len(shas)} 次改动（时间正序）\n")

    # 起点：第一次改动之前的版本
    first = shas[0]
    base_c = churn.git("show", f"{first}^:{PATH}")
    g = bench.chat(keepfix.GEN_F.format(path=PATH, lang="swift", content=base_c),
                   max_tokens=200)
    f_judge = f_rewrite = g["content"].strip().splitlines()[0]

    print(f"{'起点':<8} 判定式 {len(f_judge):>3} 字 | 重写式 {len(f_rewrite):>3} 字")
    print(f"{'':<8}   {f_judge}")
    rows = [("起点", len(f_judge), len(f_rewrite), f_judge, f_rewrite)]

    for i, sha in enumerate(shas, 1):
        subj = churn.git("log", "-1", "--format=%s", sha)[:34]
        diff = churn.git("show", "--format=", "--unified=3", sha, "--", PATH)
        if len(diff) > 14000:
            diff = diff[:14000] + "\n…（截断）"

        # —— 判定式：KEEP 则 F 不变，REPLACE 则替换 ——
        rb = bench.chat(keepfix.BASE.format(old_f=f_judge, diff=diff), max_tokens=300)
        vb, tb = keepfix.parse(rb["content"])
        if vb == "REPLACE" and tb:
            f_judge = tb

        # —— 重写式：每次都在固定预算内重新表述 ——
        rw = bench.chat(keepfix2.REWRITE.format(old_f=f_rewrite, diff=diff, cap=40),
                        max_tokens=200)
        nf = rw["content"].strip().splitlines()[0]
        if nf:
            f_rewrite = nf

        rows.append((f"{i}. {subj}", len(f_judge), len(f_rewrite), f_judge, f_rewrite))
        print(f"{i}. {subj:<34} 判定式 {len(f_judge):>3} 字 | 重写式 {len(f_rewrite):>3} 字")

    print("\n" + "=" * 78)
    print(f"{'':<38}{'判定式':>8}{'重写式':>9}")
    print("-" * 78)
    print(f"{'起点':<38}{rows[0][1]:>8}{rows[0][2]:>9}")
    print(f"{'6 次提交后':<38}{rows[-1][1]:>8}{rows[-1][2]:>9}")
    print(f"{'增长':<38}{rows[-1][1]-rows[0][1]:>+8}{rows[-1][2]-rows[0][2]:>+9}")
    print(f"{'倍数':<38}{rows[-1][1]/rows[0][1]:>7.2f}×{rows[-1][2]/rows[0][2]:>8.2f}×")

    print("\n判定式的 F 演化：")
    for r in rows:
        print(f"  {r[1]:>3} 字  {r[3]}")
    print("\n重写式的 F 演化：")
    for r in rows:
        print(f"  {r[2]:>3} 字  {r[4]}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
