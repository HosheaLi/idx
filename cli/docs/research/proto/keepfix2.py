#!/usr/bin/env python3
"""KEEP/REPLACE 的第二轮方案对比：判定式 vs 固定预算重写式。

上一轮的发现：三个"修复"把 Arm A 从 2/6 修到 6/6，却把 Arm B 从 6/6 打到 0/6。
根因不是判断力，是**输出模式**——模型只会"在旧描述后面追加"，从不重写；
而绝对长度上限在旧 F 已经 32–39 字时，任何追加都会被拒。

所以换判据：不看 KEEP/REPLACE 的对错（那依赖我的主观标注），改看两个客观量：
  ① 长度是否守得住（≤ MAX_F）
  ② 改动幅度（1 - 相似度）：
       Arm A（样式/重构，职责未变）→ 应当**小**
       Arm B（新增能力）           → 应当**大**
   一个好的协议必须两者兼顾；只会"一律追加"或"一律不动"都不合格。
"""
from __future__ import annotations

import difflib
import json
import os
import sys

_HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, _HERE)
import bench  # noqa: E402
import churn  # noqa: E402
import keepfix  # noqa: E402  复用用例定义与旧 F 生成

MAX_F = 40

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


def main() -> int:
    os.chdir(bench.REPO)
    cases = [("A", s, p, d) for s, p, d in keepfix.ARM_A] + \
            [("B", s, p, d) for s, p, d in keepfix.ARM_B]
    rows = []
    print(f"{'臂':<4}{'用例':<38}{'旧F':<5}{'判定式':<7}{'重写式':<7}{'幅度(判定)':<11}{'幅度(重写)'}")
    print("-" * 92)
    for arm, sha, path, desc in cases:
        old_c = churn.git("show", f"{sha}^:{path}")
        diff = churn.git("show", "--format=", "--unified=3", sha, "--", path)
        if len(diff) > 14000:
            diff = diff[:14000] + "\n…（截断）"
        g = bench.chat(keepfix.GEN_F.format(path=path, lang=bench.lang_of(path),
                                            content=old_c), max_tokens=200)
        old_f = g["content"].strip().splitlines()[0] if g["content"].strip() else ""

        # 判定式（基线）——沿用 keepfix 的 BASE，取它 REPLACE 出来的新文本
        rb = bench.chat(keepfix.BASE.format(old_f=old_f, diff=diff), max_tokens=300)
        vb, tb = keepfix.parse(rb["content"])
        base_text = tb if vb == "REPLACE" else old_f        # KEEP → 文本不变

        # 重写式
        rw = bench.chat(REWRITE.format(old_f=old_f, diff=diff, cap=MAX_F), max_tokens=200)
        new_f = rw["content"].strip().splitlines()[0] if rw["content"].strip() else ""

        def delta(a, b):
            return 1 - difflib.SequenceMatcher(None, a, b).ratio()

        rows.append({"arm": arm, "path": path, "desc": desc, "old_f": old_f,
                     "base": vb, "base_text": base_text, "base_len": len(base_text),
                     "base_delta": delta(old_f, base_text),
                     "new_f": new_f, "new_len": len(new_f),
                     "new_delta": delta(old_f, new_f), "over": len(new_f) > MAX_F})
        print(f"{arm:<4}{path.split('/')[-1][:20]+' '+desc[:15]:<38}{len(old_f):<5}"
              f"{vb:<7}{'✓' if not rows[-1]['over'] else '超限':<7}"
              f"{rows[-1]['base_delta']:<11.2f}{rows[-1]['new_delta']:.2f}")

    json.dump(rows, open(os.path.join(_HERE, "keepfix2.json"), "w"), ensure_ascii=False, indent=2)

    print("\n" + "=" * 92)
    for arm, name in (("A", "样式/重构（职责未变）"), ("B", "新增能力（职责变化）")):
        sub = [r for r in rows if r["arm"] == arm]
        bl = sum(r["base_len"] for r in sub) / len(sub)
        nl = sum(r["new_len"] for r in sub) / len(sub)
        bd = sum(r["base_delta"] for r in sub) / len(sub)
        nd = sum(r["new_delta"] for r in sub) / len(sub)
        ol = sum(r["old_len"] if False else len(r["old_f"]) for r in sub) / len(sub)
        print(f"  Arm {arm} {name}（旧 F 均长 {ol:.0f} 字）")
        print(f"     判定式：新 F 均长 {bl:5.1f}  平均改动幅度 {bd:.2f}"
              f"   超限 {sum(r['base_len']>MAX_F for r in sub)}/{len(sub)}")
        print(f"     重写式：新 F 均长 {nl:5.1f}  平均改动幅度 {nd:.2f}"
              f"   超限 {sum(r['over'] for r in sub)}/{len(sub)}")
    print("\n  合格标准：两臂长度都守得住，且 Arm A 幅度小、Arm B 幅度大（有区分度）")
    dA = sum(r["new_delta"] for r in rows if r["arm"] == "A") / 6
    dB = sum(r["new_delta"] for r in rows if r["arm"] == "B") / 6
    print(f"  重写式区分度：Arm B 幅度 {dB:.2f} − Arm A 幅度 {dA:.2f} = {dB-dA:+.2f}")
    bA = sum(r["base_delta"] for r in rows if r["arm"] == "A") / 6
    bB = sum(r["base_delta"] for r in rows if r["arm"] == "B") / 6
    print(f"  判定式区分度：Arm B 幅度 {bB:.2f} − Arm A 幅度 {bA:.2f} = {bB-bA:+.2f}")

    print("\n  重写式输出样例：")
    for r in rows:
        if r["arm"] == "B":
            print(f"    [{r['desc'][:22]}]")
            print(f"      旧: {r['old_f']}")
            print(f"      新: {r['new_f']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
