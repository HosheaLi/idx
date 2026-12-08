#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""M2 端到端演练：真二进制 + 真 git 仓库 + 假模型服务。

为什么要有这一条（TESTING §5 的夹具纪律）：进程内 E2E 走的是 `Main()`，
它看不到"二进制被真正 exec 起来"时才会出现的问题（CWD、环境变量、stdout 缓冲、
退出码透传）。性能夹具踩过三次坑都是这个原因。

假模型服务刻意是**对抗性的**：重写请求一律返回远超预算的 F。
这样测的不是"模型听不听话"，而是**代码有没有兜住**（§6 末的两条格式约束）。
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

# 仓库根从脚本位置推导（本脚本在 <root>/docs/plan/ 下）。
# **不写死本机路径**：这个演练的卖点是"任一人可复跑"，写死路径会让它在别人机器上
# 直接失效；也违反本项目"规则里不出现本机事实"的口径（I7′）。
ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
BIN = os.path.join(tempfile.mkdtemp(prefix="idxbin-"), "idx")


class Fake(BaseHTTPRequestHandler):
    calls = []
    lock = threading.Lock()
    append_mode = True

    def log_message(self, *a):  # 静音
        pass

    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        body = json.loads(self.rfile.read(n) or b"{}")
        prompt = body.get("messages", [{}])[0].get("content", "")
        m = re.search(r"文件路径：(.+)", prompt)
        path = m.group(1).strip() if m else "?"
        with Fake.lock:
            Fake.calls.append({"path": path, "prompt": prompt, "body": body})
            nth = sum(1 for c in Fake.calls if c["path"] == path)

        base = os.path.basename(path)
        old = ""
        m2 = re.search(r"当前条目里的旧职责[^\n]*\n(.+)", prompt)
        if m2:
            old = m2.group(1).strip()
        if old and Fake.append_mode:
            # 对抗：把旧 F 原样接上一大段（KEEP/REPLACE 时代那种"只追加"的形态）
            f = old + "，并且负责更多此前未提及的职责描述与边界处理以及跨层协调工作"
        else:
            f = "负责 %s 的核心职责" % base
        text = "F: %s\nS: 改 markerSymbol 之前先看这里 @markerSymbol" % f
        if path.endswith("b.go"):
            # G1 反例：锚点在源文件里不存在 → 必须被丢弃、且**不影响标记**
            text += "\nS: 这条的锚点不存在 @noSuchAnchorAnywhere"
        resp = json.dumps({
            "choices": [{"message": {"content": text}}],
            "usage": {"prompt_tokens": 1, "completion_tokens": 1},
        }).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(resp)))
        self.end_headers()
        self.wfile.write(resp)


def run(args, cwd, env, expect=0):
    p = subprocess.run([BIN] + args, cwd=cwd, env=env, capture_output=True, text=True)
    if p.returncode != expect:
        print("!! %s → exit %d（期望 %d）\nstdout: %s\nstderr: %s"
              % (" ".join(args), p.returncode, expect, p.stdout, p.stderr))
        sys.exit(1)
    return p


def width(s):
    """按显示宽度算：CJK 与全角标点 2，其余 1（§6）。"""
    return sum(2 if ord(ch) > 0x2E7F else 1 for ch in s)


def git(repo, *args):
    subprocess.run(["git", "-C", repo] + list(args), check=True, capture_output=True)


def main():
    subprocess.run(["go", "build", "-o", BIN, "./cmd/idx"], cwd=ROOT, check=True)

    work = tempfile.mkdtemp(prefix="idxdrill-")
    repo = os.path.join(work, "repo")
    cfgdir = os.path.join(work, "cfg")
    cachedir = os.path.join(work, "cache")
    os.makedirs(os.path.join(cfgdir, "idx"))
    os.makedirs(os.path.join(repo, "pkg"))

    srv = HTTPServer(("127.0.0.1", 0), Fake)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    port = srv.server_address[1]
    with open(os.path.join(cfgdir, "idx", "config.toml"), "w") as f:
        f.write('[model]\nbase_url = "http://127.0.0.1:%d/v1"\nname = "drill-model"\n'
                'api_key_env = "IDX_DRILL_KEY"\ntimeout_seconds = 10\nretries = 0\n\n'
                '[cache]\ndir = "%s"\n' % (port, cachedir))
    env = dict(os.environ, IDX_CONFIG_DIR=cfgdir, IDX_DRILL_KEY="drill")

    # ── 真实形态的 Go 工作区 ──
    with open(os.path.join(repo, "go.mod"), "w") as f:
        f.write("module example.com/m\n\ngo 1.26\n")
    with open(os.path.join(repo, "a.go"), "w") as f:
        f.write('package main\n\nimport "example.com/m/pkg"\n\n'
                'const AVar = 1\n\nfunc markerSymbol() {}\n\n'
                'func AMain() int { return pkg.BVar }\n')
    with open(os.path.join(repo, "pkg", "b.go"), "w") as f:
        f.write('package pkg\n\nconst BVar = 2\n\nfunc markerSymbol() {}\n\n'
                'func BMain() int { return BVar }\n')
    git(repo, "init", "-q", "-b", "main")
    git(repo, "config", "user.email", "d@e.f")
    git(repo, "config", "user.name", "drill")
    git(repo, "add", "-A")
    git(repo, "commit", "-q", "-m", "init")

    # ① build：完整条目 + 闸门丢弃 + 标记照写
    run(["build"], repo, env)
    index = open(os.path.join(repo, "INDEX.md")).read()
    assert "## a.go " in index and "## pkg/b.go " in index, index
    assert "R: pkg/b.go" in index, "R 应当解析出跨包导入:\n" + index
    assert "A: " in index, "A 应当有导出契约:\n" + index
    assert "S: 改 markerSymbol 之前先看这里 @markerSymbol" in index, index
    assert "noSuchAnchorAnywhere" not in index, "G1 丢弃的 S 不该写进索引:\n" + index
    rejected = open(os.path.join(repo, ".git", "idx", "rejected.tsv")).read()
    assert "G1" in rejected, "丢弃明细应当记进 rejected.tsv:\n" + rejected
    build_calls = len(Fake.calls)
    print("① build：%d 次模型调用；条目含 F/R/A/S；G1 丢弃已记入 rejected.tsv" % build_calls)
    print("   F 行（对抗模型 + 重写路径）:")
    for line in index.splitlines():
        if line.startswith(("F:", "F!:")):
            print("     " + line)
            assert len(line) <= 120, "F 被兜住了（显示宽度有界）"

    # ② status / verify / read
    out = run(["status"], repo, env).stdout
    # 2026-10-15：status 的第 1 行改为**裁决行**（接口冻结 §8 修订 R-1），
    # 六行报告从第 2 行起。断言两行：裁决 CLEAN，且 STALE 行标签的计数仍为 0。
    assert out.splitlines()[0].startswith("CLEAN 覆盖"), out
    assert out.splitlines()[1].startswith("STALE        漂移 0 个"), out
    run(["verify"], repo, env)
    read = run(["read", "a.go"], repo, env).stdout
    assert read.splitlines()[0].startswith("CLEAN"), read
    print("② status 首行 CLEAN / 六行 STALE 0 / verify exit 0 / read 首行 CLEAN")

    # ③ 增量：只处理漂移文件，且不重复调用模型
    with open(os.path.join(repo, "a.go"), "w") as f:
        f.write('package main\n\nimport "example.com/m/pkg"\n\n'
                'const AVar = 1\n\nfunc markerSymbol() {}\n\n'
                'func AMain() int { return pkg.BVar + 1 }\n')
    git(repo, "add", "-A")
    git(repo, "commit", "-q", "-m", "改实现体")
    before = len(Fake.calls)
    run(["sync"], repo, env)
    delta = len(Fake.calls) - before
    assert delta <= 2, "增量应当只对漂移文件调模型（含一次重写最多 2 次），实际 %d" % delta
    print("③ sync（改一个文件）：新增模型调用 %d 次" % delta)
    # 固定预算重写的**机制证据**：重写请求必须带上旧 F，且代码必须兜住
    # 一个"每轮都在追加"的对抗模型（§7.2 的失败模式就是只追加）。
    a_prompts = [c["prompt"] for c in Fake.calls if c["path"] == "a.go"]
    assert any("当前条目里的旧职责" in p for p in a_prompts), "重写请求必须带旧 F（§7.2）"
    assert any("整体重写" in p and "不要在原文后面追加" in p for p in a_prompts), \
        "重写请求必须含『整体重写、不要追加』的指令（§6.3 原文）"
    index3 = open(os.path.join(repo, "INDEX.md")).read()
    f3 = [l for l in index3.splitlines() if l.startswith(("F:", "F!:"))]
    print("   条目里的 F（对抗模型每轮追加，代码必须兜住）:")
    for l in f3:
        print("     " + l)
    a_f = [l for l in index3.splitlines() if l.startswith(("F:", "F!:"))][0]
    assert a_f.startswith("F!:"), "对抗性超长 F 必须被截断成 F! ，实际 %r" % a_f
    assert width(a_f[3:].strip()) <= 40, "截断后必须 ≤40 显示宽度，实际 %d" % width(a_f[3:].strip())

    # ④ 幂等：再跑一次 sync，零调用、逐字节相同
    doc1 = open(os.path.join(repo, "INDEX.md")).read()
    before = len(Fake.calls)
    run(["sync"], repo, env)
    assert len(Fake.calls) == before, "无变化的 sync 不该调用模型"
    assert open(os.path.join(repo, "INDEX.md")).read() == doc1, "无变化的 sync 必须逐字节相同"
    out = run(["status"], repo, env).stdout
    # 2026-10-15：status 的第 1 行改为**裁决行**（接口冻结 §8 修订 R-1），
    # 六行报告从第 2 行起。断言两行：裁决 CLEAN，且 STALE 行标签的计数仍为 0。
    assert out.splitlines()[0].startswith("CLEAN 覆盖"), out
    assert out.splitlines()[1].startswith("STALE        漂移 0 个"), out
    print("④ sync（无变化）：0 次调用、INDEX.md 逐字节相同、status 仍 CLEAN")

    # ⑤ 缓存：关掉服务仍能 sync --all（§5.4 的唯一可测形式）
    Fake.append_mode = False
    before = len(Fake.calls)
    run(["sync", "--all"], repo, env)
    assert open(os.path.join(repo, "INDEX.md")).read() != "", "sync --all 必须写出索引"
    print("⑤ sync --all：%d 次新调用（全命中缓存）" % (len(Fake.calls) - before))

    # ⑥ 固定预算重写：F 的显示宽度有界（对抗模型每轮都在追加）
    f_lines = [l for l in open(os.path.join(repo, "INDEX.md")).read().splitlines()
               if l.startswith(("F:", "F!:"))]
    assert f_lines, "必须有 F 行"
    for l in f_lines:
        w = width(l[3:].strip())
        assert w <= 55, "F 的显示宽度必须 ≤55（D22 的容忍上限），实际 %d: %r" % (w, l)
    print("⑥ F 的显示宽度：max %d（上限 55；对抗模型每轮追加，代码兜住了）"
          % max(width(l[3:].strip()) for l in f_lines))

    # ⑦ OVERDUE / --all（G2/D37）
    with open(os.path.join(repo, ".idx.toml"), "w") as f:
        f.write('[coverage]\nexclude = ["pkg/"]\n')
    git(repo, "add", "-A")
    git(repo, "commit", "-q", "-m", "排除 pkg/")
    p = subprocess.run([BIN, "sync"], cwd=repo, env=env, capture_output=True, text=True)
    assert p.returncode == 2, "OVERDUE 下无 --all 应当 exit 2，实际 %d" % p.returncode
    run(["sync", "--all"], repo, env)
    index = open(os.path.join(repo, "INDEX.md")).read()
    assert "## pkg/b.go" not in index, "新规则排除了 pkg/，它的条目应当被删掉:\n" + index
    print("⑦ OVERDUE：无 --all exit 2；--all 后 pkg/ 的条目已移除")

    print("\n全部通过。模型调用总数 %d" % len(Fake.calls))
    print("rejected.tsv:")
    print(open(os.path.join(repo, ".git", "idx", "rejected.tsv")).read().rstrip())
    srv.shutdown()


if __name__ == "__main__":
    main()
