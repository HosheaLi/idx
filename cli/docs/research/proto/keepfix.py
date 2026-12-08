#!/usr/bin/env python3
"""验证 KEEP/REPLACE 协议的三个修复方向。

方法学修正（吸取上一轮教训）：
  旧 F 不是拿语料里现成的（那是 HEAD 版本的描述，与历史 diff 不同源），
  而是**现场用模型对「改动前的文件内容」生成**。这样输入才同源。

两个测试臂，防止"一律输出 KEEP"也能拿高分：
  Arm A（6 个）：纯样式/重构类改动，职责未变  → 期望 KEEP
  Arm B（6 个）：新增命名能力 / 大改动        → 期望 REPLACE

三个修复：
  ① prompt 里明确列出"哪些不算职责变化"
  ② REPLACE 必须先给出理由（"原描述哪一部分不再成立"）
  ③ 后处理硬闸：REPLACE 的新描述超过 MAX_F 字直接判为拒绝 → 回退 KEEP
"""
from __future__ import annotations

import json
import os
import sys

_HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, _HERE)
import bench  # noqa: E402
import churn  # noqa: E402

MAX_F = 40

ARM_A = [  # 期望 KEEP：样式 / 重构，职责不变
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
]
ARM_B = [  # 期望 REPLACE：新增命名能力 / 大改动
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
    ("<redacted-sha>", "<redacted-path>", "<redacted>"),
]

GEN_F = """为下面这个文件写一条职责（F）。

硬性要求：
1. 一句话，中文，不超过 40 字
2. 描述它在项目里承担什么角色，不要罗列里面有什么
3. 不要以"这个文件""本文件""该文件"开头
4. 只输出这一句话本身

文件路径：{path}
```{lang}
{content}
```"""

BASE = """下面是一个文件的改动，以及它改动前的职责描述。

判断：这次改动之后，这个文件的**职责描述是否还需要修改**？

只输出下面两种之一，不要任何其他内容：
KEEP
REPLACE: <新的职责描述>

改动前的职责描述：{old_f}

改动内容：
```diff
{diff}
```"""

FIXED = """下面是一个文件的改动，以及它改动前已经写好的职责描述。

判断这次改动之后，职责描述是否还需要修改。

判定标准（严格遵守）：
- 只有「这个文件在项目里承担的角色」变化了，才输出 REPLACE
- 下面这些情况一律输出 KEEP：
  · 修 bug、调样式、改布局、调整颜色/字号/间距
  · 重构、拆分函数、重命名内部变量
  · 新增或修改枚举值、常量、配置项
  · 增加或删除某个具体分支、某个字段的处理
  · 补充实现细节、优化性能
- 若输出 REPLACE：新描述不超过 {cap} 字；必须先写一行理由，指出原描述中哪一部分不再成立

输出格式（只能是下面两种之一）：
KEEP
理由: <...>
REPLACE: <新描述>

改动前的职责描述：{old_f}

改动内容：
```diff
{diff}
```"""


def parse(out: str) -> tuple[str, str]:
    """返回 (verdict, text)"""
    up = out.strip()
    if up.upper().startswith("KEEP"):
        return "KEEP", ""
    for line in up.splitlines():
        if line.strip().upper().startswith("REPLACE"):
            return "REPLACE", line.partition(":")[2].strip()
    return "KEEP", ""          # 格式不合规 → 保守当作 KEEP


def main() -> int:
    os.chdir(bench.REPO)
    rows = []
    cases = [("A", s, p, d, "KEEP") for s, p, d in ARM_A] + \
            [("B", s, p, d, "REPLACE") for s, p, d in ARM_B]

    print(f"{'臂':<4}{'用例':<40}{'旧F':<6}{'基线':<9}{'修复后':<9}{'新F字数'}")
    print("-" * 84)
    for arm, sha, path, desc, expect in cases:
        new_c = churn.git("show", f"{sha}:{path}")
        old_c = churn.git("show", f"{sha}^:{path}")
        diff = churn.git("show", "--format=", "--unified=3", sha, "--", path)
        if len(diff) > 14000:
            diff = diff[:14000] + "\n…（截断）"

        # 旧 F 现场生成：对「改动前」的文件内容，保证与 diff 同源
        g = bench.chat(GEN_F.format(path=path, lang=bench.lang_of(path),
                                    content=old_c), max_tokens=200)
        old_f = g["content"].strip().splitlines()[0] if g["content"].strip() else ""

        rb = bench.chat(BASE.format(old_f=old_f, diff=diff), max_tokens=300)
        vb, tb = parse(rb["content"])

        rf = bench.chat(FIXED.format(old_f=old_f, diff=diff, cap=MAX_F), max_tokens=300)
        vf, tf = parse(rf["content"])
        rejected = vf == "REPLACE" and len(tf) > MAX_F
        if rejected:                      # 修复③：后处理硬闸
            vf = "KEEP"
        rows.append({"arm": arm, "path": path, "desc": desc, "expect": expect,
                     "old_f": old_f, "base": vb, "base_text": tb,
                     "fixed": vf, "fixed_text": tf, "rejected": rejected,
                     "old_len": len(old_f), "new_len": len(tf),
                     "base_out": rb["content"], "fixed_out": rf["content"]})
        mark = lambda v: ("✅" if v == expect else "❌") + v   # noqa: E731
        print(f"{arm:<4}{path.split('/')[-1][:24]+' '+desc[:14]:<40}"
              f"{len(old_f):<6}{mark(vb):<9}{mark(vf):<9}{len(tf)}"
              f"{'  (超限已回退)' if rejected else ''}")

    json.dump(rows, open(os.path.join(_HERE, "keepfix.json"), "w"), ensure_ascii=False, indent=2)

    print("\n" + "=" * 84)
    print("汇总")
    print("=" * 84)
    for arm in ("A", "B"):
        sub = [r for r in rows if r["arm"] == arm]
        exp = sub[0]["expect"]
        cb = sum(r["base"] == exp for r in sub)
        cf = sum(r["fixed"] == exp for r in sub)
        # 若期望 KEEP，则准确率 = KEEP 率；若期望 REPLACE，则准确率 = REPLACE 率
        print(f"  Arm {arm}（期望 {exp:<7}）：基线 {cb}/{len(sub)}  →  修复后 {cf}/{len(sub)}")
    ok_b = sum(r["base"] == r["expect"] for r in rows)
    ok_f = sum(r["fixed"] == r["expect"] for r in rows)
    print(f"\n  总准确率：基线 {ok_b}/{len(rows)} = {ok_b/len(rows)*100:.0f}%"
          f"  →  修复后 {ok_f}/{len(rows)} = {ok_f/len(rows)*100:.0f}%")

    print(f"\n  Arm A 的 KEEP 率：基线 {sum(r['base']=='KEEP' for r in rows if r['arm']=='A')}/6"
          f"  →  修复后 {sum(r['fixed']=='KEEP' for r in rows if r['arm']=='A')}/6")
    print(f"  Arm B 的 REPLACE 率：基线 {sum(r['base']=='REPLACE' for r in rows if r['arm']=='B')}/6"
          f"  →  修复后 {sum(r['fixed']=='REPLACE' for r in rows if r['arm']=='B')}/6")
    gr = [r for r in rows if r["fixed"] == "REPLACE"]
    if gr:
        print(f"  REPLACE 时的 F 长度：旧中位 "
              f"{sorted(r['old_len'] for r in gr)[len(gr)//2]}  →  新中位 "
              f"{sorted(r['new_len'] for r in gr)[len(gr)//2]}")
        print(f"  超限被回退的次数：{sum(r['rejected'] for r in rows)}")
    print("\n  基线的 REPLACE 输出（看膨胀模式）：")
    for r in rows:
        if r["base"] == "REPLACE":
            print(f"    旧({r['old_len']}): {r['old_f']}")
            print(f"    新({len(r['base_text'])}): {r['base_text'][:110]}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
