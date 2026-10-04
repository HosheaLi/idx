#!/usr/bin/env python3
"""模拟朴素的「commit 触发 → 重算条目 → 提交索引」守护进程，看四种实现是否终止。

关键变量只有两个：
  filter_self : 触发范围是否排除索引自身产物（INDEX.md）
  skip_identical : 产物字节未变时是否跳过写入/提交
  nondeterministic : 模型产物是否带运行时间戳（模拟 temperature>0 / 带 run-id）
"""
from __future__ import annotations

import os
import subprocess
import tempfile
import time

INDEX = "INDEX.md"
CAP = 25


def git(*args: str, cwd: str) -> str:
    r = subprocess.run(("git",) + args, capture_output=True, text=True, cwd=cwd)
    if r.returncode != 0:
        raise RuntimeError(f"git {' '.join(args)}: {r.stderr.strip()}")
    return r.stdout.strip()


def fresh_repo() -> str:
    # realpath 解析 /tmp → /private/tmp，避免 macOS 路径别名（见 01 文档「坑 1」）
    d = os.path.realpath(tempfile.mkdtemp(prefix="loopsim-"))
    git("init", "-q", ".", cwd=d)
    git("config", "user.email", "t@t", cwd=d)
    git("config", "user.name", "t", cwd=d)
    for i in (1, 2, 3):
        with open(os.path.join(d, f"f{i}.go"), "w") as fh:
            fh.write(f"package p\nfunc F{i}() {{}}\n")
    git("add", "-A", cwd=d)
    git("commit", "-q", "-m", "init", cwd=d)
    return d


def render(repo: str, nondet: bool) -> str:
    """把当前工作树渲染成 INDEX.md（真实实现里这一步要调模型）。"""
    rows = []
    for name in sorted(os.listdir(repo)):
        if name.endswith(".go"):
            body = open(os.path.join(repo, name)).read()
            rows.append(f"## {name}\nF:{body.splitlines()[-1]}\n")
    stamp = f"<!-- run={time.time():.6f} -->\n" if nondet else ""
    return f"# 索引\n{stamp}" + "".join(rows)


def simulate(filter_self: bool, skip_identical: bool, nondet: bool) -> tuple[int, str]:
    repo = fresh_repo()
    ticks = 0
    changed = ["f1.go"]                      # 用户改了 f1.go 并提交
    last = git("rev-parse", "HEAD", cwd=repo)

    while ticks < CAP:
        # ---- 被一次 commit 唤醒 ----
        ticks += 1
        paths = [p for p in changed if not (filter_self and p == INDEX)]
        if filter_self and not paths:
            return ticks, "收敛（触发范围排除自身，无事可做）"
        text = render(repo, nondet)
        cur = open(os.path.join(repo, INDEX)).read() if os.path.exists(os.path.join(repo, INDEX)) else ""
        if skip_identical and text == cur:
            return ticks, "收敛（产物字节未变，跳过提交）"
        with open(os.path.join(repo, INDEX), "w") as fh:
            fh.write(text)
        git("add", INDEX, cwd=repo)
        if not git("diff", "--cached", "--name-only", cwd=repo):
            # 无条件重写但字节恰好没变 → git 拒绝空提交，循环被动终止
            return ticks, "收敛（无内容可提交，被 git 拒绝）"
        git("commit", "-q", "-m", "chore(idx): 同步索引", cwd=repo)
        # ---- 这次索引提交又唤醒下一轮，触发范围 = 本次提交改动的文件 ----
        new = git("rev-parse", "HEAD", cwd=repo)
        changed = git("diff", "--name-only", last, new, cwd=repo).splitlines()
        last = new
    return ticks, f"未收敛（{CAP} 次触发后仍在提交）"


if __name__ == "__main__":
    print(f"{'过滤自身':<8}{'字节未变跳过':<14}{'产物不确定':<12}{'触发次数':<10}结果")
    print("-" * 78)
    for fs in (False, True):
        for si in (False, True):
            for nd in (False, True):
                ticks, verdict = simulate(fs, si, nd)
                print(f"{str(fs):<10}{str(si):<16}{str(nd):<14}{ticks:<10}{verdict}")
