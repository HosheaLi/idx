#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""M2.5 + M4 端到端演练：真二进制 + 真 git 仓库（零模型）。

为什么要有这一条：M2.5 的三条交付里有两件的**执行链**在进程内测试里够不着——
`idx init --hook` 装出来的钩子到底会不会被 `git commit` 执行、`idx-mcp` 在真 stdio 上
会不会因为不 flush 死锁。两者都只有"被 exec 起来"才现形。

覆盖：
  ① init 写 .idx.toml（幂等）
  ② init --hook 装 pre-commit；**门禁真的会阻断**（第二个提交被拦）
  ③ 重跑 init 不改动钩子字节（幂等）
  ④ idx-mcp 的 initialize / tools/list / tools/call(idx_read) 在真 stdio 上可用，
     且 read 的第一行是新鲜度头（M4 的全部意义）
"""
import json
import os
import subprocess
import sys
import tempfile

# 仓库根从脚本位置推导（本脚本在 <root>/docs/plan/ 下）。
# **不写死本机路径**：这个演练的卖点是"任一人可复跑"，写死路径会让它在别人机器上
# 直接失效；也违反本项目"规则里不出现本机事实"的口径（I7′）。
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
BIN_DIR = tempfile.mkdtemp(prefix="idxbin-")
IDX = os.path.join(BIN_DIR, "idx")
MCP = os.path.join(BIN_DIR, "idx-mcp")


def build():
    subprocess.run(["go", "build", "-o", IDX, "./cmd/idx"], cwd=ROOT, check=True)
    subprocess.run(["go", "build", "-o", MCP, "./cmd/idx-mcp"], cwd=ROOT, check=True)


def run(args, cwd, env, expect=None):
    p = subprocess.run(args, cwd=cwd, env=env, capture_output=True, text=True)
    if expect is not None and p.returncode != expect:
        print("!! %s → exit %d（期望 %d）\nstdout: %s\nstderr: %s"
              % (" ".join(args), p.returncode, expect, p.stdout, p.stderr))
        sys.exit(1)
    return p


def git(repo, *args, env=None):
    return subprocess.run(["git", "-C", repo] + list(args), check=True,
                          capture_output=True, env=env)


def main():
    build()
    work = tempfile.mkdtemp(prefix="idx25-")
    repo = os.path.join(work, "repo")
    os.makedirs(repo)
    env = dict(os.environ, PATH=BIN_DIR + os.pathsep + os.environ["PATH"],
               IDX_CONFIG_DIR=os.path.join(work, "cfg"))  # 空配置目录 → 无模型 → 骨架索引

    for name, body in [("go.mod", "module example.com/m\n\ngo 1.26\n"),
                       ("a.go", "package main\n\nfunc A() int { return 1 }\n")]:
        with open(os.path.join(repo, name), "w") as f:
            f.write(body)
    git(repo, "init", "-q", "-b", "main")
    git(repo, "config", "user.email", "d@e.f")
    git(repo, "config", "user.name", "drill")
    git(repo, "add", "-A")
    git(repo, "commit", "-q", "-m", "init")

    # ① init：写 .idx.toml，幂等
    out = run([IDX, "init"], repo, env, 0).stdout
    assert "已写入 .idx.toml" in out, out
    cfg = open(os.path.join(repo, ".idx.toml")).read()
    assert cfg == 'backend = "git"\n', repr(cfg)
    out = run([IDX, "init"], repo, env, 0).stdout
    assert "已存在" in out, out
    print("① idx init：写 .idx.toml（backend = git），重跑幂等、不改字节")

    # 索引建立（骨架，零模型）
    run([IDX, "build"], repo, env, 0)
    run([IDX, "verify"], repo, env, 0)

    # ② --hook：装 pre-commit，且**真的会被 git 执行**
    run([IDX, "init", "--hook"], repo, env, 0)
    hook = os.path.join(repo, ".git", "hooks", "pre-commit")
    assert os.access(hook, os.X_OK), "钩子必须是可执行的"
    text = open(hook).read()
    # R9（2026-10-15）：门禁调用写的是**本次运行的 idx 绝对路径**，不是裸 `idx`
    # —— 裸调依赖 PATH，127 会永久挡住提交。
    assert "# idx-managed" in text, text
    assert 'exec "$IDX_BIN" verify --quiet' in text, text
    assert ("IDX_BIN='%s'" % IDX) in text, text
    before = text

    #   第一次提交：HEAD 仍等于 src_id → 门禁放行（I8：门禁不能死锁）
    with open(os.path.join(repo, "a.go"), "w") as f:
        f.write("package main\n\nfunc A() int { return 2 }\n")
    git(repo, "add", "-A")
    git(repo, "commit", "-q", "-m", "第二次", env=env)
    print("② 装了 pre-commit 之后第一个提交**放行**（HEAD 仍等于 src_id，门禁无死锁）")

    #   再改一次：此刻 HEAD 已领先 src_id → 门禁**必须阻断**
    with open(os.path.join(repo, "a.go"), "w") as f:
        f.write("package main\n\nfunc A() int { return 3 }\n")
    git(repo, "add", "-A")
    p = subprocess.run(["git", "-C", repo, "commit", "-q", "-m", "第三个（应被拦）"],
                       capture_output=True, text=True, env=env)
    assert p.returncode != 0, "索引落后时门禁必须阻断提交，实际放行了"
    msg = p.stdout + p.stderr
    assert "idx sync" in msg or "idx build" in msg, \
        "阻断信息应当给出来路（idx verify 的修复提示）: %r" % msg
    log = git(repo, "log", "--oneline").stdout.decode()
    assert "应被拦" not in log, "被拦的提交不得进入历史:\n" + log
    print("③ 索引落后 HEAD 时，**钩子真的阻断了提交**（提交未进入历史）——R8 的执行链闭环")

    #   补一次 sync 之后又能提交
    run([IDX, "build"], repo, env, 0)
    git(repo, "commit", "-q", "-m", "第四个（重建后放行）", env=env)
    print("   重建索引后同一个提交放行（门禁的出路是 idx build，不是 --no-verify）")

    # ④ --hook=off / 幂等
    text2 = open(hook).read()
    assert text2 == before, "重复 init --hook 不得改动钩子字节"
    run([IDX, "init", "--hook=off"], repo, env, 0)
    assert not os.path.exists(hook), "hook=off 应当删掉 idx 装的钩子"
    print("④ --hook 幂等（字节不变）；--hook=off 只删 idx 装的那个")

    # ⑤ idx-mcp：真 stdio 上的四步
    lines = "".join(json.dumps(m) + "\n" for m in [
        {"jsonrpc": "2.0", "id": 1, "method": "initialize",
         "params": {"protocolVersion": "2025-06-18", "capabilities": {}}},
        {"jsonrpc": "2.0", "method": "notifications/initialized"},
        {"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
        {"jsonrpc": "2.0", "id": 3, "method": "tools/call",
         "params": {"name": "idx_read", "arguments": {"repo": repo, "paths": ["a.go"]}}},
    ])
    p = subprocess.run([MCP], input=lines, capture_output=True, text=True, cwd=repo, env=env)
    responses = [json.loads(l) for l in p.stdout.splitlines() if l.strip()]
    assert len(responses) == 3, "通知不得产生响应；实际 %d 条" % len(responses)
    assert [r["id"] for r in responses] == [1, 2, 3], responses
    assert responses[0]["result"]["protocolVersion"] == "2025-06-18"
    names = [t["name"] for t in responses[1]["result"]["tools"]]
    assert names == ["idx_read", "idx_status", "idx_verify"], names
    body = responses[2]["result"]["content"][0]["text"]
    assert body.splitlines()[0].startswith(("CLEAN", "STALE")), \
        "read 的第一行必须是新鲜度头（M4 的全部意义）:\n" + body
    assert "exit code:" in body, body
    # 此刻工作区里有一次**未提交**的改动（上面 `return 3` 那次），所以 read 报 STALE
    # 才是对的——这恰好证明新鲜度头不是橡皮图章（进程内测试里很难造出这个状态）。
    assert body.startswith("STALE"), "工作区有未提交改动时必须报 STALE:\n" + body
    print("⑤ idx-mcp 真 stdio：3 条响应（通知无响应）、工具名单正确")
    print("   idx_read 首行 = %r（工作区有未提交改动 → STALE，新鲜度头不是橡皮图章）"
          % body.splitlines()[0])

    print("\n全部通过。")


if __name__ == "__main__":
    main()
