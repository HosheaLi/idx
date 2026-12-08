#!/usr/bin/env python3
"""按字段统计 INDEX.md 的 token 占用：改体积前后各跑一次做对比。

用法：
    pip install tokenizers                     # 一次（需要网络装包）
    python3 docs/research/proto/idx_tokens.py INDEX.md
    python3 docs/research/proto/idx_tokens.py ~/code/P01_quantitySmoke/INDEX.md

分词器取 DeepSeek-V3 的 `tokenizer.json`（首次运行下载到 `~/.cache/idx-tokenizer/`，
也可以预先放好或用 `IDX_TOKENIZER=<path>` 指定）。**用哪一版分词器会打印在输出第一行**
——token 数离开分词器就没有意义（同一个文件，word/字符/token 差 3 倍）。

为什么在 Python 里做：Go 侧是零依赖，而分词词表 7.5MB、只有做体积实验时才需要。
所以它进 `docs/research/proto/`（与本目录其它基准脚本同待遇），**不进 `make check`**。

字段口径与 `internal/indexfile` 的行首一致：`## `（条目头）、`F:`/`F!:`、`S:`/`S?:`、
`R:`、`A:`。显示宽度按 ARCHITECTURE §6（CJK 与全角标点算 2，其余算 1）在本地重算一份
——这里刻意不调 Go，脚本要能在没编译 idx 的机器上跑。
"""
from __future__ import annotations

import os
import re
import sys
import urllib.request
from pathlib import Path

TOKENIZER_URL = (
    "https://huggingface.co/deepseek-ai/DeepSeek-V3/resolve/main/tokenizer.json"
)
DEFAULT_CACHE = Path.home() / ".cache" / "idx-tokenizer" / "tokenizer.json"

# 行首 → 字段名。顺序有讲究：`F!:` 必须先于 `F:`、`S?:` 先于 `S:`（与 body.go 同一条判据）。
FIELD_RE = re.compile(r"^(## |F!:|F:|S\?:|S:|R:|A:)")


def load_tokenizer():
    """返回 (tokenizer, 人类可读的来源标签)。"""
    try:
        from tokenizers import Tokenizer  # type: ignore
    except ImportError:
        sys.exit("缺少 tokenizers：先跑 `pip install tokenizers`")

    path = Path(os.environ.get("IDX_TOKENIZER", DEFAULT_CACHE))
    if not path.exists():
        path.parent.mkdir(parents=True, exist_ok=True)
        print(f"下载分词器 → {path}", file=sys.stderr)
        urllib.request.urlretrieve(TOKENIZER_URL, path)
    return Tokenizer.from_file(str(path)), "DeepSeek-V3 tokenizer.json"


def width(s: str) -> int:
    """显示宽度：CJK 与全角标点算 2，其余算 1（ARCHITECTURE §6）。"""
    w = 0
    for ch in s:
        o = ord(ch)
        wide = (
            0x1100 <= o <= 0x115F
            or 0x2E80 <= o <= 0xA4CF
            or 0xAC00 <= o <= 0xD7A3
            or 0xF900 <= o <= 0xFAFF
            or 0xFE30 <= o <= 0xFE4F
            or 0xFF00 <= o <= 0xFF60
            or 0xFFE0 <= o <= 0xFFE6
            or 0x20000 <= o <= 0x3FFFD
        )
        w += 2 if wide else 1
    return w


def field_of(line: str) -> str:
    m = FIELD_RE.match(line)
    if not m:
        return "空行/其它"
    p = m.group(1)
    if p == "## ":
        return "条目头"
    return p[0]  # F / S / R / A


def value_of(line: str) -> str:
    """取字段**值**的文本（`F!: xxx` → `xxx`）。

    不能按固定长度切：行首前缀有 `F:`/`F!:`/`S?:` 三种长短，切错一个字符就会让
    宽度判据偏差 1（旧的 68% 就是这么算错的）。
    """
    return line.split(":", 1)[1].lstrip() if ":" in line else line


def main(argv: list[str]) -> int:
    if len(argv) != 2:
        sys.exit(__doc__)
    tok, label = load_tokenizer()
    text = Path(argv[1]).read_text(encoding="utf-8")
    lines = text.split("\n")

    def ntok(s: str) -> int:
        return len(tok.encode(s, add_special_tokens=False).ids)

    total = ntok(text)
    lines_per: dict[str, int] = {}
    tokens_per: dict[str, int] = {}
    for line in lines:
        key = field_of(line)
        lines_per[key] = lines_per.get(key, 0) + 1
        tokens_per[key] = tokens_per.get(key, 0) + ntok(line)

    print(f"tokenizer: {label}")
    print(f"file: {argv[1]}")
    print(
        f"字符 {len(text)}  字节 {len(text.encode())}  token {total}  "
        f"token/字符 {total / max(1, len(text)):.2f}"
    )
    print(f"{'字段':<10}{'行数':>6}{'token':>9}{'占比':>8}")
    for key in ["条目头", "A", "R", "S", "F", "空行/其它"]:
        t = tokens_per.get(key, 0)
        print(f"{key:<10}{lines_per.get(key, 0):>6}{t:>9}{100 * t / total:>7.1f}%")

    # F 的长度账。两个数必须分开报，混起来就没有意义：
    #   - `F!` 是**截断后**的产物，它的宽度既不是原值也不能当"超限"的判据；
    #   - 旧口径的"触发重写"= `F!`（全部触发过）+ 非 `F!` 里宽度 >40 的。
    f_all = [l for l in lines if l.startswith(("F:", "F!:"))]
    f_bang = [l for l in f_all if l.startswith("F!:")]
    f_ok = [l for l in f_all if l.startswith("F:")]
    now = [width(value_of(l)) for l in f_ok]
    cheap = [width(value_of(l)) for l in f_all]
    trigger = sum(1 for w in now if w > 40) + len(f_bang)
    print(
        f"F 条数 {len(f_all)}  F! {len(f_bang)}（{100 * len(f_bang) / max(1, len(f_all)):.0f}%）"
        f"  非 F! 宽度中位 {sorted(now)[len(now) // 2] if now else 0}"
        f"  全部 F 宽度中位 {sorted(cheap)[len(cheap) // 2] if cheap else 0}"
    )
    print(
        f"旧口径下会触发重写（F! 全部 + 非 F! 中宽度 >40）= {trigger}"
        f"（{100 * trigger / max(1, len(f_all)):.0f}%）"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
