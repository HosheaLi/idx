#!/usr/bin/env python3
"""在真实大型工程上实测 R10 覆盖集合与 §3 漂移谓词。

只读：不修改被测目录的任何文件。
用法：
    python3 real_scan.py scan <root>          # 覆盖集合实测（只读）
    python3 real_scan.py build <root> <dest>  # 按覆盖集合把文件复制成 git 仓库
"""
import json
import os
import re
import subprocess
import sys
import time

# ARCHITECTURE §9.1 的默认白名单（必须与规格保持同步——口径不一致会让所有百分比失真）
EXT_WHITELIST = {
    ".go", ".py", ".ts", ".tsx", ".js", ".jsx", ".java", ".kt", ".rs", ".rb",
    ".c", ".h", ".cpp", ".swift", ".md", ".toml", ".yaml", ".yml", ".json",
    ".xml", ".properties", ".html", ".css", ".scss", ".sql", ".jsp", ".ftl",
}
SIZE_CAP = 256 * 1024          # 单文件 ≤256 KB
BINARY_PROBE = 8 * 1024        # 前 8 KB 含 NUL 视为二进制
# VCS 元数据目录：不属于"代码"，且体量巨大
VCS_DIRS = {".git", ".svn", ".hg", ".bzr", "CVS"}
# L0 零争议默认排除（ARCHITECTURE §9.1.1）
CONVENTIONAL_EXTERNAL = {"node_modules", "vendor", "bower_components", "third_party"}
AGENT_DIRS = {".claude", ".qoder", ".cursor", ".aider"}
# L1 启发式：路径里出现已知库名目录（可选预设 preset="vendor-libs"，默认不开）
LIB_DIR_RE = re.compile(
    r"/(jquery|codemirror|webuploader|spreadjs|bootstrap|layui|echarts|moment|"
    r"ztree|ueditor|kindeditor|highcharts|font-?awesome|tinymce|ckeditor|"
    r"third-party)[^/]*/", re.I)
MINIFIED_RE = re.compile(r"\.min\.(js|css)$", re.I)


def is_minified(rel):
    """压缩产物：大小写不敏感（`.MIN.JS` 必须也被挡掉）。"""
    return bool(MINIFIED_RE.search(rel))


def excluded_by_path(rel):
    """L0 路径排除：只放零争议规则。返回命中的规则名或 None。"""
    parts = set(rel.split(os.sep))
    if parts & VCS_DIRS:
        return "vcs"
    if parts & CONVENTIONAL_EXTERNAL:
        return "conventional-external"
    if parts & AGENT_DIRS:
        return "agent-dir"
    return None


def classify_vendor(rel):
    """把覆盖集合内的文件分成 L0 / L1 / L2（见 ARCHITECTURE §9.1.1）。

    这是一份**可被质疑的启发式**——它的价值不在于判得准，而在于口径固定、
    可复现、可替换。任何"vendor 比例"的结论都必须注明用的是哪一版规则。
    """
    if is_minified(rel):
        return "L0"
    if excluded_by_path(rel):
        return "L0"
    if LIB_DIR_RE.search(rel):
        return "L1"
    base = os.path.basename(rel)
    if re.search(r"jquery|codemirror|spread|moment|axios|video\.js|viewer\.js",
                 base, re.I):
        return "L2"
    return "own"


def classify(rel, full):
    """返回 (是否进覆盖集合, 排除原因)。

    rel 用于路径规则（VCS 目录判定），full 用于 IO——
    两者必须分开：拿相对路径去 open 会全部失败，
    而失败会被静默归入"读取失败"，表现为"覆盖集合为空"这种假结论。
    """
    base = os.path.basename(rel)
    if base == "INDEX.md":
        return False, "自产物"
    why = excluded_by_path(rel)
    if why:
        return False, why
    ext = os.path.splitext(base)[1].lower()   # 必须 lower()，否则 Foo.JS 漏网
    if ext not in EXT_WHITELIST:
        return False, "后缀不在白名单"
    if is_minified(rel):
        return False, "压缩产物"
    try:
        size = os.path.getsize(full)
    except OSError:
        return False, "读取失败"
    if size > SIZE_CAP:
        return False, "超过体积上限"
    try:
        with open(full, "rb") as f:
            head = f.read(BINARY_PROBE)
    except OSError:
        return False, "读取失败"
    if b"\x00" in head:
        return False, "二进制"
    return True, ""


def scan(root):
    t0 = time.perf_counter()
    total = kept = 0
    reasons = {}
    kept_bytes = 0
    kept_by_ext = {}
    for dirpath, dirnames, filenames in os.walk(root):
        for name in filenames:
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, root)
            total += 1
            ok, why = classify(rel, full)
            if ok:
                kept += 1
                kept_bytes += os.path.getsize(full)
                e = os.path.splitext(name)[1].lower()
                kept_by_ext[e] = kept_by_ext.get(e, 0) + 1
            else:
                reasons[why] = reasons.get(why, 0) + 1
    elapsed = time.perf_counter() - t0
    return {
        "root": root,
        "walk_seconds": round(elapsed, 3),
        "total_files": total,
        "coverage_files": kept,
        "coverage_bytes": kept_bytes,
        "excluded": reasons,
        "kept_by_ext": dict(sorted(kept_by_ext.items(), key=lambda kv: -kv[1])),
    }


def build(root, dest):
    """按覆盖集合把文件复制到 dest（保留相对路径），用于建临时 git 仓库。"""
    import shutil
    if os.path.exists(dest):
        shutil.rmtree(dest)
    copied = 0
    for dirpath, dirnames, filenames in os.walk(root):
        for name in filenames:
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, root)
            ok, _ = classify(rel, full)
            if not ok:
                continue
            out = os.path.join(dest, rel)
            os.makedirs(os.path.dirname(out), exist_ok=True)
            shutil.copyfile(full, out)
            copied += 1
    return copied


def sh(cwd, *args, check=True):
    p = subprocess.run(args, cwd=cwd, capture_output=True, text=True, errors="replace")
    if check and p.returncode != 0:
        raise RuntimeError(f"{' '.join(args)} → rc={p.returncode}\n{p.stderr[:400]}")
    return p


def timeit(fn, repeat=5):
    """返回 (结果, 毫秒中位数)。"""
    ts = []
    out = None
    for _ in range(repeat):
        t = time.perf_counter()
        out = fn()
        ts.append((time.perf_counter() - t) * 1000)
    ts.sort()
    return out, round(ts[len(ts) // 2], 1)


def gitbench(repo):
    """在真实规模的仓库上实测 §3 的两个谓词与克隆/gc 行为。可重复执行。"""
    import shutil
    res = {"repo": repo}
    git = lambda *a, **k: sh(repo, "git", "-c", "core.quotepath=false", *a, **k)
    # `git diff --quiet` 有差异时返回 1——那是**期望结果**，不能当异常
    quiet = lambda *a: sh(repo, "git", "-c", "core.quotepath=false",
                          "diff", "--quiet", *a, check=False).returncode

    # 清理上次运行的产物，让脚本幂等
    for stale in (repo + "_clone", repo + "_wt"):
        if os.path.isdir(stale):
            sh(repo, "git", "worktree", "remove", "--force", stale, check=False)
            shutil.rmtree(stale, ignore_errors=True)
    sh(repo, "git", "worktree", "prune", check=False)
    sh(repo, "git", "branch", "-D", "advtest", check=False)
    sh(repo, "git", "reset", "-q", check=False)
    sh(repo, "git", "checkout", "-q", "--", ".", check=False)

    base = git("rev-parse", "HEAD").stdout.strip()
    res["commit"] = base
    res["tracked_files"] = len(git("ls-files").stdout.splitlines())

    # 谓词耗时（干净工作树）
    _, ms = timeit(lambda: git("diff", "--name-only", base, "--", ":/",
                               ":(exclude)INDEX.md").stdout)
    res["worktree_predicate_ms_clean"] = ms
    _, ms = timeit(lambda: quiet(base, "HEAD", "--", ":/", ":(exclude)INDEX.md"))
    res["coverage_predicate_ms_clean"] = ms

    # ---- 死锁复现：改一个文件 ----
    victim = git("ls-files").stdout.splitlines()[0]
    p = os.path.join(repo, victim)
    orig = open(p, "rb").read()
    with open(p, "a") as f:
        f.write("\n// drift probe\n")
    dirty_wt = git("diff", "--name-only", base, "--", ":/", ":(exclude)INDEX.md").stdout.split()
    dirty_cov = git("diff", "--quiet", base, "HEAD", "--", ":/", ":(exclude)INDEX.md").returncode
    res["dirty_worktree_predicate_nonempty"] = len(dirty_wt)
    res["dirty_coverage_predicate_rc"] = dirty_cov  # 0 = 放行
    # 覆盖谓词的全部意义在"新提交产生后才变非空"——必须真的提交一次才算验证
    sh(repo, "git", "add", "-A")
    sh(repo, "git", "commit", "-q", "-m", "adv-probe: 覆盖谓词转非空验证")
    new_head = git("rev-parse", "HEAD").stdout.strip()
    res["coverage_predicate_rc_after_commit"] = quiet(
        base, new_head, "--", ":/", ":(exclude)INDEX.md")
    res["coverage_changed_after_commit"] = git(
        "diff", "--name-only", base, new_head, "--", ":/").stdout.split()
    sh(repo, "git", "reset", "-q", "--hard", base)
    res["deadlock_demo"] = (
        "工作区谓词非空(会拦住) 而覆盖谓词 rc=0(放行)。"
        "若把工作区谓词接到门禁上：改代码→必然非空→拦住→sync 只能索引已存在的提交"
        "→标记不变→谓词仍非空→永久死锁")

    # 未跟踪文件：只在 worktree 谓词里出现，不进覆盖谓词
    untracked = os.path.join(repo, "NEW_UNTRACKED.java")
    open(untracked, "w").write("class NewUntracked {}\n")
    # 这一行必须**排除那个被改的已跟踪 victim**，否则会把 victim 误当未跟踪证据
    res["untracked_paths_seen_by_diff"] = [
        p for p in git("diff", "--name-only", base, "--", ":/").stdout.split()
        if p == "NEW_UNTRACKED.java"]
    res["untracked_via_ls_files"] = git("ls-files", "--others", "--exclude-standard").stdout.split()
    res["untracked_coverage_rc"] = quiet(base, "HEAD", "--", ":/")
    os.remove(untracked)

    # 净零回退
    with open(p, "wb") as f:
        f.write(orig)
    res["net_zero_clean"] = git("diff", "--name-only", base, "--", ":/",
                                ":(exclude)INDEX.md").stdout.strip() == ""

    # 已脏场景的谓词耗时
    with open(p, "a") as f:
        f.write("\n// drift probe 2\n")
    _, res["worktree_predicate_ms_dirty"] = timeit(
        lambda: git("diff", "--name-only", base, "--", ":/").stdout)
    with open(p, "wb") as f:
        f.write(orig)

    # 从子目录调用：. vs :/
    sub = os.path.dirname(victim) or "."
    with open(p, "a") as f:
        f.write("\n// pathspec probe\n")
    sh(repo, "git", "add", "-A")
    res["pathspec_dot_from_root"] = len(
        sh(repo, "git", "diff", "--cached", "--name-only", "HEAD", "--", ".").stdout.split())
    res["pathspec_dot_from_subdir"] = len(
        sh(os.path.join(repo, sub), "git", "diff", "--cached", "--name-only", "HEAD", "--", ".").stdout.split())
    res["pathspec_colon_from_subdir"] = len(
        sh(os.path.join(repo, sub), "git", "diff", "--cached", "--name-only", "HEAD", "--", ":/").stdout.split())
    sh(repo, "git", "reset", "-q")
    with open(p, "wb") as f:
        f.write(orig)

    # ---- 可达性：file:// 克隆 与 gc ----
    cl = repo + "_clone"
    shutil.rmtree(cl, ignore_errors=True)
    sh("/tmp", "git", "clone", "-q", "file://" + repo, cl)
    # 注意：这里只有"能不能跑通"（正确性），**耗时另测**——clone 后 git 处于
    # racy 状态，工作区谓词会慢数倍，必须单独计时（见 status_bench 的 clone 参数）
    res["clone_files"] = len(sh(cl, "git", "ls-files").stdout.splitlines())
    res["clone_predicate_rc"] = sh(cl, "git", "diff", "--quiet", base, "HEAD", "--", ":/",
                                   check=False).returncode
    sh(repo, "git", "gc", "-q", "--prune=now")
    res["status_after_gc_rc"] = quiet(base, "HEAD", "--", ":/")

    # worktree
    wt = repo + "_wt"
    sh(repo, "git", "worktree", "add", "-q", "-f", wt, "-b", "advtest")
    res["worktree_git_is_file"] = os.path.isfile(os.path.join(wt, ".git"))
    res["worktree_git_dir"] = sh(wt, "git", "rev-parse", "--git-dir").stdout.strip()
    res["worktree_common_dir"] = sh(wt, "git", "rev-parse", "--git-common-dir").stdout.strip()
    return res


def vendor_layers(root):
    """对**通过后缀白名单的候选集**做 L0/L1/L2/own 分层（§9.1.1）。

    ⚠️ 分母必须是"候选集"（后缀通过），**不能是最终覆盖集合**——
    因为 L0（`*.min.*`、约定外部目录）本来就被默认规则排除掉了，
    在最终集合里统计 L0 恒为 0，那是口径错误，不是结论。
    """
    import collections
    layers = collections.Counter()
    samples = collections.defaultdict(list)
    candidates = final = 0
    for dirpath, _, filenames in os.walk(root):
        for name in filenames:
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, root)
            base = os.path.basename(rel)
            if base == "INDEX.md":
                continue
            if os.path.splitext(base)[1].lower() not in EXT_WHITELIST:
                continue
            if set(rel.split(os.sep)) & VCS_DIRS:
                continue
            candidates += 1
            layer = classify_vendor(rel)
            layers[layer] += 1
            if len(samples[layer]) < 5:
                samples[layer].append(rel)
            if classify(rel, full)[0]:
                final += 1
    out = {"candidates_ext_only": candidates, "coverage_final": final,
           "layers": dict(layers), "samples": dict(samples)}
    pct = (lambda n: round(n / candidates * 100, 1) if candidates else 0.0)
    for k in ("L0", "L1", "L2", "own"):
        out[f"{k}_pct"] = pct(layers.get(k, 0))
    out["L0_L1_total"] = layers.get("L0", 0) + layers.get("L1", 0)
    out["L0_L1_pct"] = pct(out["L0_L1_total"])
    return out


def status_bench(repo, repeat=30, clone=None):
    """端到端 `idx status` 计时。

    **必须显式列出跑的是哪几个子进程**——否则数字无法被复核。
    status 的完整子进程集合（ARCHITECTURE §3.1 / TESTING 切片 5）：
      ① git ls-tree -r -l <src_commit>            覆盖集合
      ② git diff --name-only <src_commit> -- :/    工作区谓词
      ③ git ls-files --others --exclude-standard   未跟踪 → MISSING
    """
    repo = clone or repo
    git = lambda *a: sh(repo, "git", "-c", "core.quotepath=false", *a)
    base = git("rev-parse", "HEAD").stdout.strip()

    def once():
        git("ls-tree", "-r", "-l", base)
        git("diff", "--name-only", base, "--", ":/", ":(exclude)INDEX.md")
        git("ls-files", "--others", "--exclude-standard")

    def timeit_n(fn, n=repeat):
        fn()
        ts = []
        for _ in range(n):
            t = time.perf_counter()
            fn()
            ts.append((time.perf_counter() - t) * 1000)
        ts.sort()
        return round(ts[len(ts) // 2], 1), round(ts[int(n * 0.95) - 1], 1)

    def spawn_only():
        sh(repo, "git", "--version")

    res = {"repo": repo, "tracked": len(git("ls-files").stdout.splitlines()),
           "subprocesses": ["ls-tree -r -l", "diff --name-only", "ls-files --others"],
           "note": "clone/checkout 后 git 处于 racy 态，工作区谓词会慢数倍；"
                   "本函数不做 update-index --refresh，测的就是原始态"}
    res["status_p50_ms"], res["status_p95_ms"] = timeit_n(once)
    res["baseline_git_version_p50_ms"], _ = timeit_n(spawn_only)
    # 各单项，便于对照
    res["ls_tree_p50_ms"], _ = timeit_n(lambda: git("ls-tree", "-r", "-l", base))
    res["worktree_pred_p50_ms"], _ = timeit_n(
        lambda: git("diff", "--name-only", base, "--", ":/", ":(exclude)INDEX.md"))
    res["ls_files_others_p50_ms"], _ = timeit_n(
        lambda: git("ls-files", "--others", "--exclude-standard"))
    return res


def vendor_legacy(root):
    """复现**已被推翻的**第一版 vendor 判定（路径模式），供后人看清它错在哪。

    第一版用 `webapp/external/` + `WEB-INF/static/` 两个路径模式，
    数出"30.3% 是 vendor"。逐个打开看才发现：命中的绝大多数是**工程自有的业务 JS**。

    保留这个模式是为了让那个错误**可复现、可对照**——不是因为它有用。
    """
    PAT = ("webapp/external/", "WEB-INF/static/")
    lib_re = re.compile(
        r"jquery|codemirror|webuploader|spread|bootstrap|layui|echarts|moment|"
        r"ztree|ueditor|kindeditor|highcharts|font-?awesome|pdf\.js|viewer\.js", re.I)
    hits = own = lib = 0
    samples_own = []
    for dp, _, fns in os.walk(root):
        for n in fns:
            full = os.path.join(dp, n)
            rel = os.path.relpath(full, root)
            if not classify(rel, full)[0]:
                continue
            if not any(p in rel for p in PAT):
                continue
            hits += 1
            if lib_re.search(rel) or is_minified(rel):
                lib += 1
            else:
                own += 1
                if len(samples_own) < 5:
                    samples_own.append(rel)
    return {"路径模式命中": hits, "其中确属第三方库或压缩产物": lib,
            "误杀_工程自有代码": own,
            "误杀样本": samples_own,
            "结论": "第一版据此断言『30.3% 是 vendor』——错得危险"}


def main():
    if len(sys.argv) < 3:
        print(__doc__)
        return 2
    if sys.argv[1] == "scan":
        print(json.dumps(scan(sys.argv[2]), ensure_ascii=False, indent=2))
        return 0
    if sys.argv[1] == "vendor-legacy" and len(sys.argv) >= 3:
        print(json.dumps(vendor_legacy(sys.argv[2]), ensure_ascii=False, indent=2))
        return 0
    if sys.argv[1] == "vendor" and len(sys.argv) >= 4:
        print(json.dumps(vendor_layers(sys.argv[2]), ensure_ascii=False, indent=2))
        return 0
    if sys.argv[1] == "status" and len(sys.argv) >= 3:
        repeat = int(sys.argv[3]) if len(sys.argv) >= 4 else 30
        clone = sys.argv[4] if len(sys.argv) >= 5 else None
        print(json.dumps(status_bench(sys.argv[2], repeat, clone), ensure_ascii=False, indent=2))
        return 0
    if sys.argv[1] == "build" and len(sys.argv) >= 4:
        n = build(sys.argv[2], sys.argv[3])
        print(json.dumps({"copied": n, "dest": sys.argv[3]}, ensure_ascii=False))
        return 0
    if sys.argv[1] == "gitbench":
        print(json.dumps(gitbench(sys.argv[2]), ensure_ascii=False, indent=2))
        return 0
    return 2


if __name__ == "__main__":
    sys.exit(main())
