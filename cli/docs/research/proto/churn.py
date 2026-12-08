#!/usr/bin/env python3
"""变更分类器原型：真实 git 历史里，多少改动其实不需要模型参与。

对每个提交里每个被修改的文件分类（全部是确定性计算，零模型）：

  C0  纯格式/注释变化          → 四个字段全部保留，只更新指纹
  C1  只改实现体（接口未变）    → A/R 保留，F 复核（多数 KEEP），S 验锚点
  C2  导出接口变了             → A/R 机械重算 + F 复核 + S 验锚点
  C4  新增 / 删除 / 改名        → A/R 机械生成，F/S 必须重做

用途：回答"增量更新到底要调多少次模型"。若 C0 占比高、C2 占比低，
说明大部分提交可以做到零模型调用，这对"忘记同步"的风险是直接缓解。

已知局限（生产实现要替换）：接口提取用正则而非 tree-sitter，
对动态导出、宏、代码生成的文件会判错。此处只用来看量级。
"""
from __future__ import annotations

import re
import subprocess
import sys
from collections import Counter

MAX_COMMITS = int(sys.argv[1]) if len(sys.argv) > 1 else 400
MAX_BYTES = 200_000

# 只统计"会被索引"的文件——资源/二进制不写 FRAS 条目，算进去会淹没结论
INDEXABLE = {
    "swift", "dart", "ts", "tsx", "js", "jsx", "mjs", "cjs", "kt", "kts",
    "java", "py", "go", "rs", "c", "cc", "cpp", "h", "hpp", "cs", "rb",
    "php", "scala", "m", "mm", "sql", "sh", "bash", "zsh", "vue", "svelte",
    "gradle", "toml", "yml", "yaml", "json", "md",
}

# 声明行特征：出现这些关键字，或"缩进 0 且像函数声明"
DECL_KEYWORDS = re.compile(
    r"\b(?:fun|class|interface|object|enum|record|struct|trait|impl|def|func|"
    r"type|var|val|const|let|function|export|import|package|module|namespace|"
    r"public|private|protected|internal|abstract|sealed|data)\b"
)
CALL_LIKE = re.compile(r"^[A-Za-z_][\w<>\[\],.? ]*\s+[A-Za-z_]\w*\s*\(")


# 生成物 / 依赖目录：与 .gitignore 无关——实测发现仓库会把构建产物提交进去，
# 只靠 .gitignore 挡不住。这一层排除对索引是必需的，否则条目随构建抖动。
EXCLUDE = re.compile(
    r"(^|/)("
    r"build|dist|out|target|DerivedData|\.build|\.dart_tool|node_modules|"
    r"Pods|vendor|third_party|__pycache__|\.next|coverage|\.gradle|"
    r"xcodebuild-derived|[\w.-]+\.noindex|Snapshots|\.obsidian"
    r")(/|$)"
    r"|\.(g|freezed|pb|generated)\.(dart|go|ts|py)$"
    r"|\.min\.(js|css)$"
    r"|\.lock$",
    re.I,
)


def git(*args: str) -> str:
    # errors="replace"：仓库里有图片等二进制文件，解码失败不应中断统计
    r = subprocess.run(("git", "-c", "core.quotepath=false") + args,
                       capture_output=True, text=True, errors="replace")
    return r.stdout if r.returncode == 0 else ""


def strip_comments(text: str) -> str:
    """去掉行注释与块注释（不追求语言精确，够用即可）。"""
    out, i, n, in_block = [], 0, len(text), False
    for line in text.splitlines():
        s = line
        buf = ""
        while i < len(s):
            if in_block:
                j = s.find("*/", i)
                if j < 0:
                    i = len(s)
                    break
                in_block, i = False, j + 2
                continue
            k = s.find("/*", i)
            h = s.find("//", i)
            p = s.find("#", i)
            cands = [(x, t) for x, t in ((k, "b"), (h, "l"), (p, "p")) if x >= 0]
            if not cands:
                buf += s[i:]
                i = len(s)
                break
            pos, kind = min(cands)
            buf += s[i:pos]
            if kind == "b":
                in_block, i = True, pos + 2
            else:
                i = len(s)
        i = 0
        out.append(buf)
    return "\n".join(out)


def normalize(text: str) -> str:
    """归一化：去注释、压空白、删空行。用于判定 C0。"""
    lines = []
    for line in strip_comments(text).splitlines():
        line = re.sub(r"\s+", " ", line).strip()
        if line:
            lines.append(line)
    return "\n".join(lines)


def interface(text: str) -> frozenset[str]:
    """提取"接口面"：声明行集合（归一化后）。用于判定 C1 vs C2。"""
    sigs = set()
    for raw in strip_comments(text).splitlines():
        line = re.sub(r"\s+", " ", raw).strip()
        if not line:
            continue
        if DECL_KEYWORDS.search(line) or CALL_LIKE.match(line):
            sigs.add(line)
    return frozenset(sigs)


def classify(old: str | None, new: str | None) -> str:
    if old is None or new is None:
        return "C4"                      # 新增 / 删除
    if normalize(old) == normalize(new):
        return "C0"                      # 纯格式 / 注释
    if interface(old) == interface(new):
        return "C1"                      # 只改实现体
    return "C2"                          # 接口变了


def main() -> int:
    # 注意：必须让 git 自己解析 %x00，不能由 Python 传真实 NUL（argv 不允许）
    log = git("log", f"-n{MAX_COMMITS}", "--no-merges", "--name-status",
              r"--format=%x00%H")
    if not log.strip():
        print("取不到 git 历史（需在 git 仓库内运行）")
        return 2

    stat: Counter[str] = Counter()
    c4: Counter[str] = Counter()
    ext: Counter[str] = Counter()
    per_commit: list[int] = []
    skipped_noncode = skipped_generated = 0
    commits = 0

    cur: list[tuple[str, str]] = []
    for block in log.split("\x00"):
        if not block.strip():
            continue
        head, _, body = block.partition("\n")
        sha = head.strip()
        if not sha:
            continue
        cur = []
        for row in body.splitlines():
            parts = row.split("\t")
            if len(parts) >= 2:
                cur.append((parts[0][0], parts[-1]))
        if not cur:
            continue
        commits += 1
        need_model = 0
        for status, path in cur:
            e = path.rsplit(".", 1)[-1].lower() if "." in path else ""
            if e not in INDEXABLE:
                skipped_noncode += 1
                continue                                   # 不索引的资源文件
            if EXCLUDE.search(path):
                skipped_generated += 1
                continue                                   # 生成物 / 依赖
            ext[e] += 1
            if status in ("A", "D", "R"):
                kind = "C4"
                c4[status] += 1
            else:
                new = git("show", f"{sha}:{path}")
                old = git("show", f"{sha}^:{path}")
                if len(new) > MAX_BYTES or len(old) > MAX_BYTES:
                    kind = "C4"          # 超大文件不猜，保守归为重做
                else:
                    kind = classify(old, new)
            stat[kind] += 1
            if kind != "C0":
                need_model += 1
        per_commit.append(need_model)

    total = sum(stat.values())
    if not total:
        print("没有可分类的改动")
        return 0

    print(f"仓库：{git('rev-parse', '--show-toplevel').strip()}")
    print(f"扫描：最近 {commits} 个非 merge 提交，共 {total} 次可索引文件改动")
    print(f"      （另跳过 {skipped_noncode} 次非代码文件、{skipped_generated} 次生成物/依赖）\n")
    print(f"{'类别':<6}{'含义':<26}{'次数':>7}{'占比':>9}")
    print("-" * 52)
    label = {"C0": "纯格式/注释 → 零模型",
             "C1": "只改实现体 → F 复核",
             "C2": "接口变了 → A/R 重算",
             "C4": "增/删/改名 → 全部重做"}
    for k in ("C0", "C1", "C2", "C4"):
        n = stat.get(k, 0)
        print(f"{k:<6}{label[k]:<26}{n:>7}{n/total*100:>8.1f}%")
    if c4:
        print(f"      └ C4 拆分：新增 {c4.get('A',0)} / 删除 {c4.get('D',0)} / 改名 {c4.get('R',0)}")

    zero = stat.get("C0", 0)
    print(f"\n完全不需要模型的改动：{zero}/{total} = {zero/total*100:.1f}%")
    print(f"需要模型参与（F/S 复核）的改动：{total-zero}/{total} = {(total-zero)/total*100:.1f}%")

    touched = [c for c in per_commit if c]
    if touched:
        touched.sort()
        mid = touched[len(touched) // 2]
        print(f"\n按提交看（只统计有改动的提交，共 {len(touched)} 个）：")
        print(f"  中位数：每次提交 {mid} 个文件需要模型参与")
        print(f"  均值　：{sum(touched)/len(touched):.1f} 个")
        print(f"  最大　：{max(touched)} 个")

    print("\n改动最集中的文件类型：", ", ".join(f".{e}({n})" for e, n in ext.most_common(6)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
