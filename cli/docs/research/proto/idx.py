#!/usr/bin/env python3
"""idx 原型：验证「无守护进程 + git 树指纹」的漂移检测与幂等收敛。

只做三件事，全部是确定性计算：
  scan/status  工作树 tree 指纹 vs INDEX.md 标记里的 src_tree  → 漂移集合
  sync         为漂移文件生成条目（此处用假模型，纯确定性函数）→ 重写 INDEX.md
  verify       CI/门禁用，有漂移则 exit 1

刻意不引入：状态机、Ledger、CAS、基线版本链。
"""
from __future__ import annotations

import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
import time

INDEX = "INDEX.md"
# 索引自产物不参与漂移比对，否则自己写自己就是漂移
SELF_PATHS = (INDEX,)
MARKER = re.compile(r"^<!--\s*idx-state:\s*(\{.*?\})\s*-->\s*$", re.M)


def git(*args: str, env: dict | None = None) -> str:
    # core.quotepath=false：否则非 ASCII 路径会被 git 转义成 "\345\233..."
    r = subprocess.run(("git", "-c", "core.quotepath=false") + args,
                       capture_output=True, text=True, env=env)
    if r.returncode != 0:
        raise RuntimeError(f"git {' '.join(args)} 失败: {r.stderr.strip()}")
    return r.stdout


def worktree_tree() -> str:
    """当前工作树的 tree 指纹（含未提交改动）。用临时 index，不碰真实 index。"""
    tmp = tempfile.mktemp(prefix="idx-tmp-index-")
    env = dict(os.environ, GIT_INDEX_FILE=tmp)
    try:
        subprocess.run(("git", "add", "-A"), env=env, check=True, capture_output=True)
        return git("write-tree", env=env).strip()
    finally:
        if os.path.exists(tmp):
            os.unlink(tmp)


def current_tree() -> tuple[str, str, float]:
    t0 = time.perf_counter()
    if not git("status", "--porcelain", "--", ".", *[f":(exclude){p}" for p in SELF_PATHS]).strip():
        # 干净时直接复用 HEAD 的 tree，省掉一次全量哈希
        return git("rev-parse", "HEAD^{tree}").strip(), "head", time.perf_counter() - t0
    return worktree_tree(), "worktree", time.perf_counter() - t0


def read_marker() -> dict:
    if not os.path.exists(INDEX):
        return {}
    m = MARKER.search(open(INDEX, encoding="utf-8").read())
    return json.loads(m.group(1)) if m else {}


def drift() -> tuple[list[str], str, str, float]:
    """返回 (漂移文件, 当前tree, 记录tree, 检测耗时)。"""
    cur, src_kind, cost = current_tree()
    rec = read_marker().get("src_tree")
    if not rec:
        # 从未建立索引：全量
        files = [f for f in git("ls-files").splitlines() if f not in SELF_PATHS]
        return files, cur, "", cost
    out = git(
        "diff", "--name-only", rec, cur, "--", ".",
        *[f":(exclude){p}" for p in SELF_PATHS],
    )
    return [l for l in out.splitlines() if l], cur, rec, cost


def gen_entry(path: str, text: str, nondeterministic: bool = False) -> str:
    """假模型：确定性地从内容推导条目。真实实现里这里是 ≤7B 模型。"""
    lines = [l for l in text.splitlines() if l.strip()]
    ident = "?"
    for line in lines:
        m = re.search(r"(?:func|def|class|function|const)\s+([A-Za-z_]\w*)", line)
        if m:
            ident = m.group(1)
            break
    digest = hashlib.sha256(text.encode()).hexdigest()[:8]
    stamp = f" gen={time.time():.6f}" if nondeterministic else ""
    return f"F:文件 {path}，{len(lines)} 行有效内容，首个标识符 {ident} S:内容指纹 {digest}{stamp}"


def parse_index() -> dict[str, str]:
    if not os.path.exists(INDEX):
        return {}
    body = open(INDEX, encoding="utf-8").read()
    out: dict[str, str] = {}
    for block in re.split(r"^## ", body, flags=re.M)[1:]:
        head, _, rest = block.partition("\n")
        out[head.strip()] = rest.strip()
    return out


def quantify(drifted: list[str]) -> str:
    """把"陈旧"从一个布尔值变成一个度：多少文件、多少目录、多久、有没有未提交。

    布尔值只能告诉你"别信"，程度才能让读取方决定"还能不能凑合用"。
    """
    if not drifted:
        return ""
    dirs = {os.path.dirname(p) or "." for p in drifted}
    dirty = {l[3:].strip().strip('"') for l in git("status", "--porcelain").splitlines() if len(l) > 3}
    committed = [p for p in drifted if p not in dirty]
    parts = [f"{len(drifted)} 个文件变更", f"{len(dirs)} 个目录"]
    if committed:
        ts = git("log", "-1", "--format=%ct", "--", *committed).strip()
        if ts:
            parts.append("最近一次提交 %.1f 天前" % ((time.time() - int(ts)) / 86400))
    if len(drifted) > len(committed):
        parts.append(f"含 {len(drifted) - len(committed)} 个未提交改动")
    return " · ".join(parts)


def cmd_read(paths: list[str]) -> int:
    """读取包装：新鲜度先于内容输出，使"读到旧索引"这件事无法悄悄发生。"""
    files, _cur, _rec, cost = drift()
    if files:
        print(f"⚠️  索引陈旧 · {quantify(files)}")
        print("    → 以下条目可能已不准确；跑 `idx sync` 更新后重读")
    else:
        print(f"✅ 索引与当前代码一致（检测 {cost * 1000:.0f}ms）")
    print("---")
    entries = parse_index()
    for p in paths:
        print(f"## {p}")
        print(entries.get(p) or "（无条目：该文件未被索引，或路径不匹配）")
    return 0


def cmd_sync(nondeterministic: bool = False) -> int:
    files, cur, rec, cost = drift()
    entries = parse_index()
    # 全量重算一遍条目表（真实实现里靠内容寻址缓存命中，这里直接算）
    allfiles = [f for f in git("ls-files").splitlines() if f not in SELF_PATHS]
    fresh: dict[str, str] = {}
    for f in allfiles:
        if not os.path.exists(f):
            continue
        text = open(f, encoding="utf-8", errors="replace").read()
        cached = entries.get(f)
        # 缓存命中条件：文件内容哈希与上次一致（这里用条目里的指纹近似）
        digest = hashlib.sha256(text.encode()).hexdigest()[:8]
        if cached and f"内容指纹 {digest}" in cached and not nondeterministic:
            fresh[f] = cached
        else:
            fresh[f] = gen_entry(f, text, nondeterministic)
    marker = json.dumps(
        {"v": 1, "src_tree": cur, "model": "fake", "prompt": "v1"},
        ensure_ascii=False,
        separators=(",", ":"),
    )
    out = [f"# 代码索引\n\n<!-- idx-state: {marker} -->\n"]
    for f in sorted(fresh):
        out.append(f"\n## {f}\n{fresh[f]}\n")
    new = "".join(out)
    old = open(INDEX, encoding="utf-8").read() if os.path.exists(INDEX) else ""
    changed = new != old
    if changed:
        open(INDEX, "w", encoding="utf-8").write(new)
    print(f"sync: 漂移 {len(files)} 个 → 条目 {len(fresh)} 条；"
          f"文件{'已更新' if changed else '字节未变（幂等命中）'}；检测 {cost*1000:.0f}ms")
    return 0 if changed else 0


def cmd_status(json_out: bool = False) -> int:
    files, cur, rec, cost = drift()
    if json_out:
        print(json.dumps({"stale": files, "current_tree": cur, "indexed_tree": rec,
                          "detect_ms": round(cost * 1000, 1)}, ensure_ascii=False))
    else:
        print(f"{'STALE' if files else 'CLEAN'}  漂移 {len(files)} 个 / 检测 {cost*1000:.0f}ms")
        for f in files:
            print(f"  - {f}")
    return 1 if files else 0


if __name__ == "__main__":
    cmd = sys.argv[1] if len(sys.argv) > 1 else "status"
    nd = "--nondeterministic" in sys.argv
    if cmd == "sync":
        sys.exit(cmd_sync(nd))
    if cmd == "status":
        sys.exit(cmd_status("--json" in sys.argv))
    if cmd == "read":
        sys.exit(cmd_read([a for a in sys.argv[2:] if not a.startswith("--")]))
    sys.exit(f"未知命令 {cmd}")
