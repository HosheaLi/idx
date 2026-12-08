#!/usr/bin/env python3
"""思考模式可不可控？——同输入重复 5 次，比较输出的确定性。

用户担心：开思考模式后每次拿到的内容都不同。
本实验把「随机性」拆成可测的三层：
  ①  正文是否逐字节一致
  ②  思考链是否一致（长度 / 内容）
  ③  语义是否一致（正文两两相似度）
并对「非思考 / 思考」两种模式各跑 5 次对照。
"""
import json, os, re, sys, time, difflib, urllib.request

ENDPOINT = "http://127.0.0.1:8899/v1/chat/completions"
REPO = "~/code/RepoB"
PATH = "RepoB/Services/<redacted-file>.swift"   # 注释稀疏，S 更有含金量
N = 5

PROMPT = """为下面这个文件写索引条目。

【F 职责】一句话，中文，不超过 40 字，描述它在项目里承担什么角色。

【S 约束】只写这种约束：**改动时绝不能弄错、但文件里的注释没有写、光读代码也很难意识到**的隐含前提。
- 最多 2 条，每条不超过 60 字
- 格式：S: <约束> @<标识符>
- @ 后面只能是一个标识符名
- 文件注释里已经讲清楚的内容一律不要写
- 如果确实没有这类约束，就写：S: NONE

严格按下面格式输出：
F: <职责>
S: <约束> @<标识符>

文件路径：{path}
```swift
{content}
```"""

def chat(think: bool, max_tokens: int):
    src = open(os.path.join(REPO, PATH), encoding="utf-8", errors="replace").read()
    body = {"messages": [{"role": "user", "content": PROMPT.format(path=PATH, content=src)}],
            "temperature": 0, "top_p": 1, "max_tokens": max_tokens, "stream": False,
            "chat_template_kwargs": {"enable_thinking": think}}
    req = urllib.request.Request(ENDPOINT, data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    t0 = time.time()
    d = json.load(urllib.request.urlopen(req, timeout=1200))
    m = d["choices"][0]["message"]
    t = d.get("timings", {})
    return {"content": (m.get("content") or "").strip(),
            "reasoning": (m.get("reasoning_content") or "").strip(),
            "wall": round(time.time() - t0, 2),
            "pred_n": t.get("predicted_n", 0),
            "finish": d["choices"][0].get("finish_reason")}

for mode, think, mt in (("非思考", False, 400), ("思考", True, 2500)):
    print("=" * 88)
    print(f"【{mode}模式】temperature=0，同输入重复 {N} 次，max_tokens={mt}")
    print("=" * 88)
    runs = [chat(think, mt) for _ in range(N)]
    contents = [r["content"] for r in runs]
    reas = [r["reasoning"] for r in runs]
    uniq_c = len(set(contents))
    uniq_r = len(set(reas))
    # 两两相似度
    sims = [difflib.SequenceMatcher(None, contents[i], contents[j]).ratio()
            for i in range(N) for j in range(i+1, N)]
    rsims = [difflib.SequenceMatcher(None, reas[i], reas[j]).ratio()
             for i in range(N) for j in range(i+1, N)] if any(reas) else []
    print(f"  正文：不同版本 {uniq_c}/{N}   两两相似度 min={min(sims):.3f} 均值={sum(sims)/len(sims):.3f}")
    if any(reas):
        print(f"  思考链：不同版本 {uniq_r}/{N}   两两相似度 min={min(rsims):.3f} 均值={sum(rsims)/len(rsims):.3f}")
        print(f"  思考链字符数：{[len(r) for r in reas]}")
    print(f"  墙钟：{[r['wall'] for r in runs]}   中位 {sorted(r['wall'] for r in runs)[N//2]}s")
    print(f"  生成 token：{[r['pred_n'] for r in runs]}")
    print(f"  finish_reason：{[r['finish'] for r in runs]}")
    print(f"  正文为空：{sum(1 for c in contents if not c)}/{N}")
    print("  —— 第 1 次输出 ——")
    for l in contents[0].splitlines():
        print(f"    {l}")
    if uniq_c > 1:
        print("  —— 与其他版本的差异 ——")
        for k in range(1, N):
            if contents[k] != contents[0]:
                print(f"    #{k+1}: {contents[k][:150]}")
    print()
