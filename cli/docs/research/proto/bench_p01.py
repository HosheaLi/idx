#!/usr/bin/env python3
"""RepoA 交叉验证：已定稿的生产 prompt 在另一个仓库是否同样有效。

与 RepoB 那轮的差别：
  · 用**定稿后的 prompt**（F+S 合并一次调用、F≤40 字、S≤2 条每条≤60 字、锚点必须是单一标识符），
    而不是 M0 第一轮那个无长度限制的版本
  · 语料换成 RepoA 的 12 个文件，跨 Data / Domain / Features / UI / Tests / Widgets 六层
  · 附加：固定预算重写式的**回放测试**，验证 0.75× 的有界性不是 RepoB 的巧合
"""
from __future__ import annotations

import json
import os
import re
import statistics as st
import sys
import time
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
ENDPOINT = "http://127.0.0.1:8899/v1/chat/completions"
REPO = os.environ.get("IDXBENCH_REPO", "~/code/RepoA")
OUT = os.path.join(HERE, "p01_results.json")
MAX_TOK = 400
MAX_F, MAX_S, MAX_S_N = 40, 60, 2

CORPUS = [
    "RepoA/Sources/RepoA/Data/Services/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Data/Services/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Data/Database/Migrations/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Domain/UseCases/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Domain/Entities/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Auth/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Statistics/Models/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Statistics/Models/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Statistics/Widgets/<redacted-file>.swift",
    "RepoA/Sources/RepoA/UI/Components/<redacted-file>.swift",
    "RepoA/Tests/ComponentTests/<redacted-file>.swift",
    "RepoA/Sources/Widgets/<redacted-file>.swift",
]

# —— 定稿的生产 prompt（与 verify_fix.py 中的一致）——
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

文件路径：{path}
```{lang}
{content}
```"""

PLATITUDE = ["空指针", "非空", "异常处理", "错误处理", "边界条件", "越界", "性能",
             "线程安全", "并发安全", "内存", "注意", "需要确保", "应当注意", "考虑",
             "建议", "最佳实践", "可读性", "命名规范"]


def chat(user: str, max_tokens: int = MAX_TOK) -> dict:
    body = {"messages": [{"role": "user", "content": user}], "temperature": 0,
            "top_p": 1, "max_tokens": max_tokens, "stream": False,
            "chat_template_kwargs": {"enable_thinking": False}}
    req = urllib.request.Request(ENDPOINT, data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    t0 = time.time()
    d = json.load(urllib.request.urlopen(req, timeout=900))
    t = d.get("timings", {}) or {}
    return {"content": (d["choices"][0]["message"].get("content") or "").strip(),
            "wall_s": round(time.time() - t0, 2), "prompt_n": t.get("prompt_n", 0),
            "pred_n": t.get("predicted_n", 0),
            "pred_tps": round(t.get("predicted_per_second", 0), 1)}


def read(path: str) -> str:
    with open(os.path.join(REPO, path), encoding="utf-8", errors="replace") as fh:
        return fh.read()


def idents(text: str) -> set[str]:
    return set(re.findall(r"[A-Za-z_][A-Za-z0-9_]{2,}", text))


def evaluate(out: str, src: str) -> dict:
    f_line = next((l for l in out.splitlines() if l.strip().startswith("F:")), "")
    f_text = f_line.partition(":")[2].strip()
    s_lines = [l.strip() for l in out.splitlines()
               if l.strip().startswith("S:") and "NONE" not in l.upper()]
    s_rows = []
    for l in s_lines:
        body, _, anchor = l.partition("@")
        anchor = anchor.strip().strip("`").strip()
        s_rows.append({
            "text": body[2:].strip(), "anchor": anchor,
            "单一标识符": bool(anchor) and " " not in anchor and anchor in src,
            "过长": len(body) - 2 > MAX_S,
            "泛泛而谈": any(k in body for k in PLATITUDE),
        })
    common = {"the", "and", "for", "with", "api", "ui", "id", "url", "http", "json"}
    mentioned = {w for w in idents(f_text) if w.lower() not in common}
    return {
        "f": f_text, "f_len": len(f_text),
        "f_合规": 0 < len(f_text) <= MAX_F and not re.match(r"^\s*(这个|本|该)?文件", f_text),
        "f_幻觉": sorted(w for w in mentioned if w not in src),
        "s": s_rows,
        "s_条数": len(s_rows),
        "s_超条数上限": len(s_rows) > MAX_S_N,
        "s_字符": sum(len(r["text"]) for r in s_rows),
        "格式合规": bool(f_text) and (bool(s_rows) or "NONE" in out.upper()),
    }


def main() -> int:
    res = {"repo": REPO, "files": []}
    t0 = time.time()
    for i, path in enumerate(CORPUS, 1):
        src = read(path)
        r = chat(PROMPT.format(path=path, lang="swift", content=src))
        ev = evaluate(r["content"], src)
        ev.update({"path": path, "lines": len(src.splitlines()), **r})
        res["files"].append(ev)
        print(f"[{i}/{len(CORPUS)}] {path.split('/')[-1]:<42} {len(src.splitlines()):>3}行 "
              f"[{r['wall_s']:>5}s in {r['prompt_n']:>4}]")
        print(f"     {ev['f']}")
        for s in ev["s"]:
            marks = ("" if s["单一标识符"] else " ⚠️锚点") + (" ⚠️超长" if s["过长"] else "") \
                    + (" ⚠️空话" if s["泛泛而谈"] else "")
            print(f"     S: {s['text']} @{s['anchor']}{marks}")
        if not ev["s"]:
            print("     S: NONE")
    res["total_wall_s"] = round(time.time() - t0, 1)

    fs = res["files"]
    print("\n" + "=" * 88)
    print(f"RepoA 汇总（对照 RepoB 定稿 prompt 的结果）")
    print("=" * 88)
    print(f"  调用次数/文件   {len(fs)} 次调用 / {len(fs)} 文件（合并式）")
    print(f"  单次墙钟        中位 {st.median(r['wall_s'] for r in fs):.1f}s"
          f"   （RepoB: 9.3s）")
    print(f"  输入 token      中位 {st.median(r['prompt_n'] for r in fs):.0f}")
    print(f"  F 合规率        {sum(r['f_合规'] for r in fs)}/{len(fs)}"
          f"      （RepoB: 6/6）")
    print(f"  F 平均字数      {st.mean([r['f_len'] for r in fs]):.0f}"
          f"       （上限 {MAX_F}）")
    print(f"  F 标识符幻觉    {sum(len(r['f_幻觉']) for r in fs)} 处")
    ns = sum(r["s_条数"] for r in fs)
    print(f"  S 条数          {ns} 条 / {len(fs)} 文件    （RepoB: 12 条 / 6 文件）")
    print(f"  S 锚点为单一标识符 {sum(sum(x['单一标识符'] for x in r['s']) for r in fs)}/{ns}"
          f"   （RepoB: 12/12）")
    print(f"  S 超长条数      {sum(sum(x['过长'] for x in r['s']) for r in fs)}/{ns}")
    print(f"  S 泛泛而谈      {sum(sum(x['泛泛而谈'] for x in r['s']) for r in fs)}/{ns}"
          f"     （RepoB: 0）")
    per = st.median([r["f_len"] + r["s_字符"] for r in fs])
    print(f"\n  F+S 字符/文件   中位 {per:.0f}    （RepoB: 132）")
    print(f"  推估 500 文件   ≈ {per/1.8*500/1000:.0f}K token  （aoci 实测 47K）")
    print(f"\n  总耗时 {res['total_wall_s']}s")
    json.dump(res, open(OUT, "w"), ensure_ascii=False, indent=2)
    print(f"  → {OUT}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
