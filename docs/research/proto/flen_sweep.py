#!/usr/bin/env python3
"""F 的长度上限该定多少？—— 测「长度 → 信息量」曲线。

核心指标不是字数，而是 **F 里包含多少「读这一个文件推不出来」的信息**。
判据：F 中提到的、**不在本文件内、却存在于仓库其他文件**的标识符数量。
这类引用说明 F 在描述「架构位置/关系」，而不是复述本文件内容。

同时测：
  · 实际长度分布（各档是否顶到上限）
  · 顿号枚举密度（"删除/导入/找回"这类低密度罗列）
  · 幻觉（提到了仓库里根本不存在的标识符）
  · token 成本增量
"""
from __future__ import annotations

import json
import os
import re
import statistics as st
import subprocess
import sys
import time
import urllib.request

ENDPOINT = "https://api.deepseek.com/v1/chat/completions"
MODEL = os.environ.get("IDXBENCH_MODEL", "deepseek-flash")
KEY = os.environ["DEEPSEEK_API_KEY"]
HERE = os.path.dirname(os.path.abspath(__file__))
REPO = "~/code/RepoA"
CAPS = [30, 40, 50, 60, 80, 0]          # 0 = 不设上限（自然长度）

FILES = [
    "RepoA/Sources/RepoA/Data/Services/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Data/Services/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Domain/UseCases/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Domain/Entities/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Auth/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Statistics/Models/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Statistics/Models/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Features/Statistics/Widgets/<redacted-file>.swift",
    "RepoA/Sources/RepoA/UI/Components/<redacted-file>.swift",
    "RepoA/Sources/RepoA/Data/Database/Migrations/<redacted-file>.swift",
    "RepoA/Sources/Widgets/<redacted-file>.swift",
    "RepoA/Tests/ComponentTests/<redacted-file>.swift",
]

PROMPT = """为下面这个文件写一条职责（F），供 AI coding agent 判断"这个文件值不值得读"。

要求：
1. 一句话，中文，不超过 {cap} 字{unlimited}
2. 描述它在项目里承担什么角色——**优先写读这一个文件推不出来的信息**（它属于哪一层、是什么的唯一实现、跨了什么边界、被谁依赖）
3. 不要罗列内部函数名、枚举值、字段名（那是复述代码，读者自己会读）
4. 不要以"这个文件/本文件/该文件"开头
5. 只输出这一句话本身，不要任何前缀、引号或解释

文件路径：{path}
```swift
{content}
```"""


def chat(user: str, max_tokens: int = 300) -> dict:
    body = {"model": MODEL, "messages": [{"role": "user", "content": user}],
            "temperature": 0, "max_tokens": max_tokens, "reasoning_effort": "none"}
    req = urllib.request.Request(ENDPOINT, data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json",
                                          "Authorization": f"Bearer {KEY}"})
    t0 = time.time()
    d = json.load(urllib.request.urlopen(req, timeout=300))
    u = d.get("usage", {})
    return {"text": (d["choices"][0]["message"].get("content") or "").strip(),
            "wall": time.time() - t0,
            "in": u.get("prompt_tokens", 0), "out": u.get("completion_tokens", 0)}


def build_symbol_index() -> set[str]:
    """仓库内所有 Swift 标识符（用于判断 F 的引用是「内部的」还是「外部的」）。"""
    out = subprocess.run(["git", "ls-files", "*.swift"], cwd=REPO,
                         capture_output=True, text=True).stdout.split()
    idx: set[str] = set()
    for f in out:
        try:
            txt = open(os.path.join(REPO, f), encoding="utf-8", errors="replace").read()
        except OSError:
            continue
        idx |= set(re.findall(r"[A-Za-z_][A-Za-z0-9_]{3,}", txt))
    return idx


def measure(f_text: str, src: str, repo_syms: set[str]) -> dict:
    ids = set(re.findall(r"[A-Za-z_][A-Za-z0-9_]{3,}", f_text))
    local = {i for i in ids if i in src}
    external = {i for i in ids if i not in src and i in repo_syms}
    ghost = {i for i in ids if i not in src and i not in repo_syms}
    return {"len": len(f_text), "本地引用": len(local),
            "外部引用": len(external), "外部引用名单": sorted(external),
            "幻觉": sorted(ghost),
            "枚举顿号": f_text.count("、"), "分号": f_text.count("；")}


def main() -> int:
    t_all = time.time()
    print("构建仓库符号索引…", flush=True)
    repo_syms = build_symbol_index()
    print(f"  共 {len(repo_syms)} 个标识符\n", flush=True)

    rows: list[dict] = []
    for cap in CAPS:
        tag = "不限" if cap == 0 else f"≤{cap}"
        print("=" * 92)
        print(f"【上限 {tag}】")
        print("=" * 92)
        for i, path in enumerate(FILES, 1):
            src = open(os.path.join(REPO, path), encoding="utf-8", errors="replace").read()
            r = chat(PROMPT.format(cap=cap or 999, unlimited="（写清楚为止，但仍要一句话）" if cap == 0 else "",
                                   path=path, content=src))
            m = measure(r["text"], src, repo_syms)
            m.update({"cap": cap, "path": path, **r})
            rows.append(m)
            over = " ⚠️超限" if cap and m["len"] > cap else ""
            print(f"[{i:>2}/{len(FILES)}] {path.split('/')[-1][:34]:<36} "
                  f"{m['len']:>3}字{over:<6} 外部引用 {m['外部引用']}  顿号 {m['枚举顿号']}")
            print(f"      {r['text']}")

    # —— 汇总 ——
    print("\n" + "=" * 92)
    print("【长度 → 信息量曲线】")
    print("=" * 92)
    print(f"{'上限':<7}{'实际中位':<10}{'顶格率':<9}{'外部引用均':<11}{'顿号均':<9}"
          f"{'幻觉':<7}{'输出token均':<11}")
    print("-" * 92)
    curve = []
    for cap in CAPS:
        sub = [r for r in rows if r["cap"] == cap]
        med = st.median(r["len"] for r in sub)
        over = sum(r["len"] > cap for r in sub) / len(sub) if cap else 0
        ext = st.mean(r["外部引用"] for r in sub)
        dun = st.mean(r["枚举顿号"] for r in sub)
        gh = sum(len(r["幻觉"]) for r in sub)
        ot = st.mean(r["out"] for r in sub)
        # 外部引用占比：外部引用 / (本地+外部)
        ratio = st.mean(r["外部引用"] / max(r["外部引用"] + r["本地引用"], 1) for r in sub)
        curve.append({"cap": cap, "median": med, "external": ext, "ratio": ratio,
                      "dun": dun, "ghost": gh, "out_tok": ot})
        tag = "不限" if cap == 0 else str(cap)
        print(f"{tag:<7}{med:<10.0f}{over*100:<8.0f}%{ext:<11.2f}{dun:<9.1f}{gh:<7}{ot:<11.0f}")

    print(f"\n  外部引用占比（越高 = 越在讲架构关系而非复述内容）：")
    for c in curve:
        tag = "不限" if c["cap"] == 0 else f"≤{c['cap']}"
        bar = "█" * int(c["ratio"] * 50)
        print(f"    {tag:<6}{c['ratio']*100:>5.1f}%  {bar}")

    json.dump(rows, open(os.path.join(HERE, "flen_results.json"), "w"),
              ensure_ascii=False, indent=2)
    print(f"\n  总耗时 {time.time()-t_all:.0f}s → flen_results.json")
    return 0


if __name__ == "__main__":
    sys.exit(main())
