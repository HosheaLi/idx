#!/usr/bin/env python3
"""云端模型基准：与本地 9B 在同一语料、同一 prompt 下对比。

对比维度：
  质量  —— F 合规率 / F 幻觉 / S 条数 / S 锚点精确率 / S 与注释的重复度
  判别力 —— 该说 NONE 时说不说
  稳定性 —— 同输入重复 3 次的逐字节一致性
  成本  —— 延迟与 token 用量

key 从环境变量 DEEPSEEK_API_KEY 读，绝不打印。
"""
from __future__ import annotations

import difflib
import json
import os
import re
import statistics as st
import sys
import time
import urllib.request

ENDPOINT = os.environ.get("IDXBENCH_ENDPOINT", "https://api.deepseek.com/v1/chat/completions")
MODEL = os.environ.get("IDXBENCH_MODEL", "deepseek-flash")
KEY = os.environ["DEEPSEEK_API_KEY"]
HERE = os.path.dirname(os.path.abspath(__file__))
MAX_F, MAX_S, MAX_S_N = 40, 60, 2

RepoA = "~/code/RepoA"
RepoB = "~/code/RepoB"
RepoA_FILES = [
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
RepoB_FILES = [
    "RepoB/Services/<redacted-file>.swift",
    "RepoB/Services/<redacted-file>.swift",
    "RepoB/Services/<redacted-file>.swift",
    "RepoB/Services/<redacted-file>.swift",
    "RepoB/Services/<redacted-file>.swift",
    "RepoB/Views/<redacted-file>.swift",
    "RepoB/Views/<redacted-file>.swift",
    "RepoB/Views/<redacted-file>.swift",
    "tools/finetune/<redacted-symbol>.py",
    "tools/finetune/evaluate.py",
    "RepoB/Tests/<redacted-file>.swift",
    "RepoB/Tests/<redacted-file>.swift",
]

# 与本地那轮「禁复述」实验完全相同的 prompt，保证可比
PROMPT = """为下面这个文件写索引条目。

【F 职责】一句话，中文，不超过 40 字，描述它在项目里承担什么角色。

【S 约束】只写这种约束：**改动时绝不能弄错、但文件里的注释没有写、光读代码也很难意识到**的隐含前提。
- 最多 2 条，每条不超过 60 字
- 格式：S: <约束> @<标识符>
- @ 后面只能是一个标识符名
- 文件注释里已经讲清楚的内容一律不要写（那是复述，没有增量价值）
- 只靠读代码就能直接看出来的，也不要写
- 如果确实没有这类约束，就写：S: NONE

严格按下面格式输出，不要任何多余文字：
F: <职责>
S: <约束> @<标识符>

文件路径：{path}
```{lang}
{content}
```"""

PLATITUDE = ["空指针", "非空", "异常处理", "错误处理", "边界条件", "越界", "性能",
             "线程安全", "并发安全", "内存", "注意", "需要确保", "应当注意",
             "考虑", "建议", "最佳实践", "可读性", "命名规范"]


def chat(user: str, max_tokens: int = 700, model: str = MODEL) -> dict:
    body = {"model": model, "messages": [{"role": "user", "content": user}],
            "temperature": 0, "max_tokens": max_tokens, "stream": False,
            # 实测有效：deepseek-flash / deepseek-v4-pro 均为思考模型，
            # 不关会把 token 全烧在推理链上且正文为空
            "reasoning_effort": os.environ.get("IDXBENCH_EFFORT", "none")}
    req = urllib.request.Request(
        ENDPOINT, data=json.dumps(body).encode(),
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {KEY}"})
    t0 = time.time()
    d = json.load(urllib.request.urlopen(req, timeout=300))
    m = d["choices"][0]["message"]
    return {"content": (m.get("content") or "").strip(),
            "reasoning": (m.get("reasoning_content") or "").strip(),
            "wall": round(time.time() - t0, 2),
            "usage": d.get("usage", {}),
            "reasoning_tokens": (d.get("usage", {}).get("completion_tokens_details") or {})
                                .get("reasoning_tokens", 0),
            "finish": d["choices"][0].get("finish_reason"),
            "model": d.get("model")}


def comments(src: str) -> list[str]:
    out = []
    for l in src.splitlines():
        t = l.strip()
        if t.startswith(("///", "//", "/*", "*")):
            c = re.sub(r"^[/\*\s]+", "", t).strip()
            if len(c) >= 8:
                out.append(c)
    return out


def evaluate(out: str, src: str) -> dict:
    f_line = next((l for l in out.splitlines() if l.strip().startswith("F:")), "")
    f = f_line.partition(":")[2].strip()
    rows = []
    for l in out.splitlines():
        t = l.strip()
        if not t.startswith("S:") or "NONE" in t.upper():
            continue
        body, _, anchor = t[3:].partition("@")
        anchor = anchor.strip().strip("`").strip()
        cnt = src.count(anchor) if anchor else 0
        rows.append({
            "text": body.strip(), "anchor": anchor,
            "存在": cnt > 0,
            "是声明符号": bool(re.search(rf"\b{re.escape(anchor)}\b\s*[{{(=:]", src)) if anchor else False,
            "特异": 0 < cnt <= 3,
            "泛泛而谈": any(k in body for k in PLATITUDE),
            "过长": len(body.strip()) > MAX_S,
        })
    cs = comments(src)
    sims = [max((difflib.SequenceMatcher(None, r["text"], c).ratio() for c in cs), default=0)
            for r in rows]
    mentioned = {w for w in re.findall(r"[A-Za-z_][A-Za-z0-9_]{2,}", f)
                 if w.lower() not in {"the", "and", "for", "api", "ui", "id"}}
    return {"f": f, "f_len": len(f),
            "f合规": 0 < len(f) <= MAX_F and not re.match(r"^\s*(这个|本|该)?文件", f),
            "f幻觉": sorted(w for w in mentioned if w not in src),
            "s": rows, "s条数": len(rows),
            "says_NONE": "NONE" in out.upper(),
            "注释相似度": (sum(sims) / len(sims)) if sims else None}


def main() -> int:
    res = {"model": MODEL, "endpoint": ENDPOINT, "repos": {}}
    t_all = time.time()
    for label, repo, files in (("RepoA", RepoA, RepoA_FILES), ("RepoB", RepoB, RepoB_FILES)):
        print("=" * 92)
        print(f"【{label}】{len(files)} 个文件")
        print("=" * 92)
        rows = []
        for i, path in enumerate(files, 1):
            src = open(os.path.join(repo, path), encoding="utf-8", errors="replace").read()
            lang = "swift" if path.endswith(".swift") else ("python" if path.endswith(".py") else "")
            r = chat(PROMPT.format(path=path, lang=lang, content=src))
            ev = evaluate(r["content"], src)
            ev.update({"path": path, **r})
            rows.append(ev)
            s_mark = " ".join(
                f"@{x['anchor']}{'' if (x['存在'] and x['是声明符号'] and x['特异']) else '⚠️'}"
                for x in ev["s"]) or "NONE"
            print(f"[{i:>2}/{len(files)}] {path.split('/')[-1][:38]:<40} "
                  f"{r['wall']:>5}s in/out {r['usage'].get('prompt_tokens',0)}/"
                  f"{r['usage'].get('completion_tokens',0)}  {'✅' if ev['f合规'] else '❌'}{ev['f_len']:>3}字")
            print(f"      F: {ev['f']}")
            print(f"      S: {s_mark}")
        res["repos"][label] = rows

    # —— 稳定性：同输入重复 3 次 ——
    print("\n" + "=" * 92)
    print("【稳定性】同输入重复 3 次（temperature=0）")
    print("=" * 92)
    src = open(os.path.join(RepoB, RepoB_FILES[0]), encoding="utf-8", errors="replace").read()
    runs = [chat(PROMPT.format(path=RepoB_FILES[0], lang="swift", content=src)) for _ in range(3)]
    cs = [r["content"] for r in runs]
    rs = [r["reasoning"] for r in runs]
    print(f"  正文：不同版本 {len(set(cs))}/3   完全一致：{len(set(cs))==1}")
    print(f"  推理链：{'有' if any(rs) else '无'}  长度 {[len(x) for x in rs]}")
    print(f"  墙钟：{[r['wall'] for r in runs]}   finish：{[r['finish'] for r in runs]}")
    res["stability"] = {"unique": len(set(cs)), "text": cs[0], "reasoning_lens": [len(x) for x in rs]}

    # —— 汇总 ——
    print("\n" + "=" * 92)
    print("【汇总】")
    print("=" * 92)
    allrows = res["repos"]["RepoA"] + res["repos"]["RepoB"]
    tot_s = sum(r["s条数"] for r in allrows)
    print(f"  调用 {len(allrows)} 次，总耗时 {time.time()-t_all:.0f}s，"
          f"延迟中位 {st.median(r['wall'] for r in allrows):.1f}s"
          f"（最快 {min(r['wall'] for r in allrows):.1f}s / 最慢 {max(r['wall'] for r in allrows):.1f}s）")
    pt = sum(r["usage"].get("prompt_tokens", 0) for r in allrows)
    ct = sum(r["usage"].get("completion_tokens", 0) for r in allrows)
    hit = sum(r["usage"].get("prompt_cache_hit_tokens", 0) for r in allrows)
    print(f"  token：输入 {pt}（缓存命中 {hit}）／输出 {ct}")
    for label in ("RepoA", "RepoB"):
        rows = res["repos"][label]
        sims = [r["注释相似度"] for r in rows if r["注释相似度"] is not None]
        print(f"\n  【{label}】")
        print(f"    F 合规       {sum(r['f合规'] for r in rows)}/{len(rows)}"
              f"   平均 {st.mean([r['f_len'] for r in rows]):.0f} 字")
        print(f"    F 幻觉       {sum(len(r['f幻觉']) for r in rows)} 处")
        print(f"    S 条数       {sum(r['s条数'] for r in rows)} / {len(rows)} 文件"
              f"   说 NONE {sum(r['says_NONE'] for r in rows)} 个文件")
        ar = [x for r in rows for x in r["s"]]
        if ar:
            print(f"    S 锚点       存在 {sum(x['存在'] for x in ar)}/{len(ar)}"
                  f"  声明符号 {sum(x['是声明符号'] for x in ar)}/{len(ar)}"
                  f"  特异(≤3次) {sum(x['特异'] for x in ar)}/{len(ar)}")
            print(f"    S 超长       {sum(x['过长'] for x in ar)}/{len(ar)}"
                  f"   泛泛而谈 {sum(x['泛泛而谈'] for x in ar)}/{len(ar)}")
        if sims:
            print(f"    S 与注释相似度 均值 {sum(sims)/len(sims):.2f}"
                  f"   ≥0.35 的条数占比 {sum(1 for r in rows for x in [r['注释相似度']] if x and x>=0.35)}/{len(sims)}")
    json.dump(res, open(os.path.join(HERE, "cloud_results.json"), "w"),
              ensure_ascii=False, indent=2)
    print(f"\n  → {os.path.join(HERE, 'cloud_results.json')}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
