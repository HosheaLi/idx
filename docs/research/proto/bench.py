#!/usr/bin/env python3
"""M0 基准测试：Qwen3.5-9B-Q4_K_M 能否胜任索引条目的撰写。

三个测试对应 06 文档 §9 的三个未验证项：
  T1  F 生成     —— 职责描述质量（幻觉、粒度、是否"对项目意味着什么"）
  T2  S 生成     —— 约束质量（是否泛泛而谈、锚点是否真实存在）
  T3  C1 KEEP    —— 只改实现体时，会不会老实输出 KEEP（防抖动协议是否可行）

全部走 OpenAI-compatible endpoint，temperature=0，关闭思考链。
"""
from __future__ import annotations

import json
import os
import re
import subprocess
import sys
import time
import urllib.request

ENDPOINT = os.environ.get("IDXBENCH_ENDPOINT", "http://127.0.0.1:8899/v1/chat/completions")
REPO = os.environ.get("IDXBENCH_REPO", "~/code/RepoB")
OUT = os.environ.get("IDXBENCH_OUT", "/tmp/idxbench/results.json")
MAX_TOK = 512

CORPUS = [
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

# 泛泛而谈的约束：这类 S 对 agent 没有任何信息增量，是失败模式
PLATITUDE = [
    "空指针", "非空", "异常处理", "错误处理", "边界条件", "越界", "性能",
    "线程安全", "并发安全", "内存", "注意", "需要确保", "确保不", "应当注意",
    "考虑", "建议", "最佳实践", "可读性", "命名规范",
]


def chat(user: str, system: str = "", max_tokens: int = MAX_TOK) -> dict:
    msgs = ([{"role": "system", "content": system}] if system else []) + \
           [{"role": "user", "content": user}]
    body = {
        "messages": msgs, "temperature": 0, "top_p": 1, "max_tokens": max_tokens,
        "stream": False,
        # 这模型默认开思考链，实测开着会烧光 token 且不产出正文——必须关
        "chat_template_kwargs": {"enable_thinking": False},
    }
    req = urllib.request.Request(ENDPOINT, data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    t0 = time.time()
    d = json.load(urllib.request.urlopen(req, timeout=900))
    t = d.get("timings", {}) or {}
    msg = d["choices"][0]["message"]
    return {
        "content": (msg.get("content") or "").strip(),
        "reasoning": (msg.get("reasoning_content") or "").strip(),
        "wall_s": round(time.time() - t0, 2),
        "prompt_n": t.get("prompt_n", 0),
        "prompt_ms": round(t.get("prompt_ms", 0)),
        "pred_n": t.get("predicted_n", 0),
        "pred_ms": round(t.get("predicted_ms", 0)),
        "pred_tps": round(t.get("predicted_per_second", 0), 1),
    }


# ---------------------------------------------------------------- 三个测试

SYS_F = (
    "你是代码索引撰写器。你写的职责描述会交给 AI coding agent，"
    "用于判断\"这个文件值不值得读\"。"
)

PROMPT_F = """为下面这个文件写一条职责（F）。

硬性要求：
1. 一句话，中文，不超过 40 字
2. 描述它在项目里承担什么角色，不要罗列里面有什么
3. 不要以"这个文件""本文件""该文件"开头
4. 只输出这一句话本身，不要任何前缀、编号、引号或解释

文件路径：{path}
```{lang}
{content}
```"""

SYS_S = "你是代码索引撰写器。你写的约束会交给 AI coding agent，它会照着约束改代码。"

PROMPT_S = """找出下面这个文件里「从代码本身推不出、但改动时绝不能弄错的约束」（S）。

硬性要求：
1. 每条格式必须是：S: <约束描述> @<证据>
   <证据> 必须是该文件里真实存在的一个标识符名或一段真实出现的文本
2. 只写真正的隐含契约：与外部系统的耦合、版本兼容前提、隐含不变量、容易被误改的约定
3. **绝对不要写通用建议**（如"注意空指针""需要处理异常""注意边界条件""考虑性能"）——这类一律视为错误
4. 最多 3 条。确实没有就输出：S: NONE
5. 只输出 S 行本身，不要解释

文件路径：{path}
```{lang}
{content}
```"""

PROMPT_C1 = """下面是一个文件的改动，以及它改动前的职责描述。

判断：这次改动之后，这个文件的**职责描述是否还需要修改**？

只输出下面两种之一，不要任何其他内容：
KEEP
REPLACE: <新的职责描述>

改动前的职责描述：{old_f}

改动内容：
```diff
{diff}
```"""


def lang_of(path: str) -> str:
    return {"swift": "swift", "py": "python", "ts": "typescript",
            "kt": "kotlin", "java": "java"}.get(path.rsplit(".", 1)[-1], "")


def read(path: str) -> str:
    with open(os.path.join(REPO, path), encoding="utf-8", errors="replace") as fh:
        return fh.read()


def idents(text: str) -> set[str]:
    """F 里出现的、看起来像标识符的拉丁词。"""
    return {w for w in re.findall(r"[A-Za-z_][A-Za-z0-9_]{2,}", text)}


def check_f(f_text: str, src: str, path: str) -> dict:
    one_line = "\n" not in f_text.strip()
    bad_open = bool(re.match(r"^\s*(这个|本|该)?文件", f_text))
    over = len(f_text) > 60
    # 幻觉：F 提到的标识符，在源码里是否出现（忽略常见英文词）
    common = {"the", "and", "for", "with", "api", "ui", "id", "url", "http", "json"}
    mentioned = {w for w in idents(f_text) if w.lower() not in common}
    ghost = sorted(w for w in mentioned if w not in src)
    return {"单行": one_line, "以文件开头": bad_open, "过长": over,
            "提到标识符": sorted(mentioned), "源码中不存在": ghost,
            "幻觉率": len(ghost) / len(mentioned) if mentioned else 0.0}


def check_s(s_text: str, src: str) -> dict:
    lines = [l.strip() for l in s_text.splitlines() if l.strip().startswith("S:")]
    rows = []
    for l in lines:
        if l.upper().startswith("S: NONE"):
            continue
        body, _, anchor = l.partition("@")
        anchor = anchor.strip().strip("`").strip()
        # 锚点有效性：锚点里的标识符是否真的在源码里出现
        ok = bool(anchor) and any(w in src for w in idents(anchor)) if anchor else False
        rows.append({
            "text": body.strip(), "anchor": anchor, "锚点有效": ok,
            "泛泛而谈": any(k in body for k in PLATITUDE),
            "长度": len(body),
        })
    return {"条数": len(rows),
            "锚点有效率": (sum(r["锚点有效"] for r in rows) / len(rows)) if rows else None,
            "泛泛而谈率": (sum(r["泛泛而谈"] for r in rows) / len(rows)) if rows else None,
            "明细": rows}


def main() -> int:
    results = {"model": "Qwen3.5-9B-Q4_K_M", "repo": REPO, "t1": [], "t2": [], "t3": []}
    t_start = time.time()

    for i, path in enumerate(CORPUS, 1):
        src = read(path)
        print(f"[{i}/{len(CORPUS)}] {path}  ({len(src.splitlines())} 行)", flush=True)

        # ---- T1 ----
        r = chat(PROMPT_F.format(path=path, lang=lang_of(path), content=src), SYS_F)
        r["path"] = path
        r["lines"] = len(src.splitlines())
        r["checks"] = check_f(r["content"], src, path)
        results["t1"].append(r)
        print(f"    T1 F: {r['content'][:70]}  [{r['wall_s']}s]", flush=True)

        # ---- T2 ----
        r2 = chat(PROMPT_S.format(path=path, lang=lang_of(path), content=src), SYS_S)
        r2["path"] = path
        r2["checks"] = check_s(r2["content"], src)
        results["t2"].append(r2)
        print(f"    T2 S: {r2['checks']['条数']} 条, 锚点有效率 "
              f"{r2['checks']['锚点有效率']}, 泛泛而谈率 {r2['checks']['泛泛而谈率']}  "
              f"[{r2['wall_s']}s]", flush=True)

    # ---- T3：从真实历史里找 C1 改动 ----
    sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
    import churn  # noqa: E402  # 同目录

    os.chdir(REPO)
    log = churn.git("log", "-n400", "--no-merges", "--name-status", r"--format=%x00%H")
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
            if not p.endswith((".swift", ".py")):
                continue
            new = churn.git("show", f"{sha}:{p}")
            old = churn.git("show", f"{sha}^:{p}")
            if not new or not old or len(new) > 200_000:
                continue
            if churn.classify(old, new) == "C1":
                cases.append((sha, p))
        if len(cases) >= 6:
            break

    for sha, p in cases[:6]:
        diff = churn.git("show", "--format=", "--unified=3", sha, "--", p)
        if len(diff) > 12000:
            diff = diff[:12000] + "\n…（截断）"
        old_f = next((x["content"] for x in results["t1"] if x["path"] == p), None)
        if not old_f:
            # 该文件不在语料里，用一句中性占位，仍能测 KEEP 倾向
            old_f = "（该文件此前的职责描述）"
        r3 = chat(PROMPT_C1.format(old_f=old_f, diff=diff))
        r3.update({"sha": sha[:8], "path": p, "diff_lines": len(diff.splitlines())})
        r3["verdict"] = "KEEP" if r3["content"].strip().upper().startswith("KEEP") else "REPLACE"
        results["t3"].append(r3)
        print(f"    T3 {sha[:8]} {p.split('/')[-1]}: {r3['verdict']}  [{r3['wall_s']}s]", flush=True)

    results["total_wall_s"] = round(time.time() - t_start, 1)
    with open(OUT, "w", encoding="utf-8") as fh:
        json.dump(results, fh, ensure_ascii=False, indent=2)
    print(f"\n总耗时 {results['total_wall_s']}s → {OUT}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
