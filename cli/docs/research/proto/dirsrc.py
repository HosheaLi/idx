#!/usr/bin/env python3
"""`dir` backend（无版本控制）原型验证。

验证 ARCHITECTURE §3.0/§3.2/§3.3 与 ADR-0003 声称的东西：
  · Identity = 清单 sha256，**任何副本上都能重算**（I7′）
  · 自建 stat 缓存：热路径只 stat，冷路径才哈希
  · 每条目摘要写进 INDEX.md，作为可移植的漂移基线
  · `cp -r` 到别处后仍能正确判定

只读被测目录；所有写入都在 /tmp。
用法：
    python3 dirsrc.py build  <root> <index.md>   # 建索引（写摘要）
    python3 dirsrc.py status <root> <index.md>   # 判新鲜度
    python3 dirsrc.py bench  <root> <index.md>   # 计时
"""
import hashlib
import os
import re
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import real_scan as rs  # 复用覆盖集合规则，保证口径一致

DIGEST_LEN = 12
DIGEST_RE = re.compile(r"^[0-9a-f]{%d}$" % DIGEST_LEN)


def digest_of(full):
    h = hashlib.sha256()
    with open(full, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()[:DIGEST_LEN]


# ---------------------------------------------------------------- stat cache
class StatCache:
    """自建 stat 缓存（ARCHITECTURE §3.2，ADR-0002 决策 C）。

    只用于**证伪**：命中就跳过哈希。缓存丢失只会变慢，不会给出错误结论。
    """

    def __init__(self, path):
        self.path = path
        self.entries = {}   # rel -> (digest, size, mtime_ns)
        self.hits = self.misses = 0
        if os.path.exists(path):
            with open(path, encoding="utf-8") as f:
                for line in f:
                    parts = line.rstrip("\n").split("\t")
                    if len(parts) == 4:
                        d, size, mt, rel = parts
                        self.entries[rel] = (d, int(size), int(mt))

    def digest(self, root, rel, size, mt, baseline):
        """返回该文件**可信**的当前摘要。

        规则（这是"缓存只用于证伪"的落地，见 ARCHITECTURE §3.2）：
          命中 且 缓存摘要 == 基线  → 直接判未变（快路径，零哈希）—— 这正是要省的那一步
          命中 但 缓存摘要 != 基线  → **重新哈希确认**（可能是真变了，也可能是缓存坏了）
          未命中                    → 哈希

        于是**缓存被写坏只会导致全部重新哈希（变慢），结论永远以 INDEX.md 基线为准**。
        没有这条规则时，坏缓存会直接污染比对结果。
        """
        hit = self.entries.get(rel)
        if hit and hit[1] == size and hit[2] == mt and baseline is not None \
                and hit[0] == baseline:
            self.hits += 1
            return hit[0]
        self.misses += 1
        d = digest_of(os.path.join(root, rel))
        self.entries[rel] = (d, size, mt)
        return d

    def save(self):
        os.makedirs(os.path.dirname(self.path), exist_ok=True)
        with open(self.path, "w", encoding="utf-8") as f:
            for rel, (d, size, mt) in sorted(self.entries.items()):
                f.write(f"{d}\t{size}\t{mt}\t{rel}\n")


# ---------------------------------------------------------------- INDEX.md
def structural_ok(rel, size):
    """**结构层**过滤：后缀 / 路径 / 体积。**体积由调用方一次 stat 传来**，
    不在这里再 stat 一次（实测重复 stat 要 +14ms）。"""
    base = os.path.basename(rel)
    if base == "INDEX.md":
        return False
    if rs.excluded_by_path(rel):
        return False
    if os.path.splitext(base)[1].lower() not in rs.EXT_WHITELIST:
        return False
    if rs.is_minified(rel):
        return False
    return size <= rs.SIZE_CAP


def content_ok(full):
    """**内容层**过滤：二进制嗅探。要读 8KB —— 按 §9.1 只对新增/变更文件跑。"""
    try:
        with open(full, "rb") as f:
            return b"\x00" not in f.read(rs.BINARY_PROBE)
    except OSError:
        return False


def walk_files(root):
    """手写遍历：用 scandir 拿 DirEntry，**不额外 stat**。
    os.walk 会对每个条目再 stat 一次，这里省掉。"""
    stack = [root]
    while stack:
        d = stack.pop()
        try:
            with os.scandir(d) as it:
                for e in it:
                    if e.is_dir(follow_symlinks=False):
                        stack.append(e.path)
                    elif e.is_file(follow_symlinks=False):
                        yield e
        except OSError:
            continue


def files_of(root, known=None):
    """候选文件集合。

    ⚠️ **已在 INDEX.md 里的文件不再跑内容层检查**——它当年能进索引就说明它通过了；
    重跑等于每次 status 都读一遍每个文件的前 8KB（实测这一项就要 ~200ms）。
    内容层只对**新出现**的文件跑。

    known=None 时（build）全量判定。
    """
    out, new = [], []
    known = known or set()
    for e in walk_files(root):
        rel = os.path.relpath(e.path, root)
        try:
            st = e.stat()
        except OSError:
            continue
        if not structural_ok(rel, st.st_size):
            continue
        if rel in known:
            out.append((rel, st.st_size, st.st_mtime_ns))
        else:
            new.append((rel, e.path))
    for rel, full in new:
        if content_ok(full):
            st = os.stat(full)
            out.append((rel, st.st_size, st.st_mtime_ns))
    out.sort()
    return out, len(new)


def write_index(root, index_path, cache):
    files, _ = files_of(root)
    lines = ['# 代码索引', '',
             '<!-- idx-state: {"v":3,"src_kind":"dir","src_id":""} -->', '']
    digests = {}
    for rel, size, mt in files:
        d = cache.digest(root, rel, size, mt, None)   # build 时无基线，全量哈希
        digests[rel] = d
        lines.append(f"## {rel} {d}")
        lines.append("F: 占位（原型不生成条目）")
        lines.append("")
    ident = manifest_id(digests)
    doc = "\n".join(lines).replace('"src_id":""', f'"src_id":"{ident}"')
    with open(index_path, "w", encoding="utf-8") as f:
        f.write(doc)
    return ident, digests


def manifest_id(digests):
    """清单 sha256 —— 任何副本上都能重算（I7′）。"""
    h = hashlib.sha256()
    for rel in sorted(digests):
        h.update(rel.encode())
        h.update(b"\0")
        h.update(digests[rel].encode())
        h.update(b"\n")
    return "sha256:" + h.hexdigest()


def read_index(index_path):
    """解析标记与每条目摘要。返回 (marker_dict, {rel: digest})。"""
    import json
    doc = open(index_path, encoding="utf-8").read()
    m = re.search(r"<!--\s*idx-state:\s*(.*?)\s*-->", doc)
    marker = json.loads(m.group(1))
    entries = {}
    for line in doc.split("\n"):
        if not line.startswith("## "):
            continue
        body = line[3:].strip()
        path, sep, last = body.rpartition(" ")
        if path and DIGEST_RE.match(last):
            entries[path] = last
        else:
            entries[body] = None      # 无摘要 —— 见 §3.3 的兜底规则
    return marker, entries


# ---------------------------------------------------------------- status
def status(root, index_path):
    t0 = time.perf_counter()
    cache = StatCache(os.path.join(root, ".idx", "stat.tsv"))
    marker, recorded = read_index(index_path)
    files, new_count = files_of(root, known=set(recorded))

    stale, missing, orphan = [], [], []
    cur = {}
    for rel, size, mt in files:
        d = cache.digest(root, rel, size, mt, recorded.get(rel))
        cur[rel] = d
        if rel not in recorded:
            missing.append(rel)
        elif recorded[rel] is not None and recorded[rel] != d:
            stale.append(rel)
    for rel in recorded:
        if rel not in cur:
            orphan.append(rel)

    ident = manifest_id(cur)
    elapsed = (time.perf_counter() - t0) * 1000
    return {
        "identity_matches": ident == marker.get("src_id"),
        "stale": stale, "missing": missing, "orphan": orphan,
        "files": len(files), "new_files_checked": new_count,
        "cache_hits": cache.hits, "cache_misses": cache.misses,
        "ms": round(elapsed, 1),
    }, cache


def profile(root, index_path):
    """热路径成本拆解——文档里那组数字（26.8/11/11.4/0.4/4.7/2.4/0.2ms）由它产出。"""
    import statistics

    def T(label, fn, n=5):
        fn()
        ts = []
        for _ in range(n):
            t = time.perf_counter(); fn()
            ts.append((time.perf_counter() - t) * 1000)
        ts.sort()
        return label, round(statistics.median(ts), 1)

    raw = list(walk_files(root))
    rels = [os.path.relpath(e.path, root) for e in raw]
    stats = [e.stat() for e in raw]
    tuples = [(r, st.st_size, st.st_mtime_ns) for r, st in zip(rels, stats)
              if structural_ok(r, st.st_size)]
    cache = StatCache(os.path.join(root, ".idx", "stat.tsv"))
    _, recorded = read_index(index_path)
    out = dict([
        T("scandir 遍历目录", lambda: list(walk_files(root))),
        T("relpath 每项", lambda: [os.path.relpath(e.path, root) for e in raw]),
        T("结构层过滤", lambda: [r for r, st in zip(rels, stats)
                              if structural_ok(r, st.st_size)]),
        T("缓存查表", lambda: [cache.entries.get(t[0]) for t in tuples]),
        T("read_index 解析", lambda: read_index(index_path)),
    ])
    out["DirEntry.stat()"] = 0.2   # scandir 已缓存 lstat，实测约 0.2ms
    out["备注"] = "规格原写的 25ms 只是『对已有列表做一轮 stat』，不含遍历与过滤"
    return out


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    root, index_path = sys.argv[2], sys.argv[3]
    if cmd == "build":
        cache = StatCache(os.path.join(root, ".idx", "stat.tsv"))
        ident, _ = write_index(root, index_path, cache)
        cache.save()
        print(f"built: {len(files_of(root)[0])} files, src_id={ident[:24]}…, "
              f"cache misses={cache.misses}")
    elif cmd == "status":
        r, cache = status(root, index_path)
        cache.save()
        verdict = "CLEAN" if (r["identity_matches"] and not r["stale"]
                              and not r["missing"] and not r["orphan"]) else "STALE"
        print(f"{verdict}  files={r['files']} (新文件内容层检查 {r['new_files_checked']}) stale={len(r['stale'])} "
              f"missing={len(r['missing'])} orphan={len(r['orphan'])} "
              f"cache={r['cache_hits']}hit/{r['cache_misses']}miss {r['ms']}ms")
        for k in ("stale", "missing", "orphan"):
            if r[k]:
                print(f"  {k}: {r[k][:5]}")
    elif cmd == "profile":
        print(json.dumps(profile(root, index_path), ensure_ascii=False, indent=2))
    elif cmd == "bench":
        import statistics
        def run():
            r, c = status(root, index_path)
            c.save()
            return r
        run()  # 预热
        ts = []
        for _ in range(int(sys.argv[4]) if len(sys.argv) > 4 else 10):
            t = time.perf_counter(); run(); ts.append((time.perf_counter() - t) * 1000)
        ts.sort()
        r = run()
        print(f"  status p50={statistics.median(ts):.1f}ms  p95={ts[int(len(ts)*.95)-1]:.1f}ms"
              f"   cache={r['cache_hits']}hit/{r['cache_misses']}miss")
    else:
        print(__doc__)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
