#!/bin/bash
# 日常流程验证：克隆 / 切分支 / 改了又改回 / 真实仓库耗时
set -u
IDX="$(cd "$(dirname "$0")" && pwd)/idx.py"
banner() { echo; echo "=== $* ==="; }

WORK="$(mktemp -d "${TMPDIR:-/tmp}/idxproto.XXXXXX")"
REAL_REPO="${1:-~/code/RepoD}"
SRC=$(mktemp -d "$WORK/src.XXXXXX"); SRC=$(cd "$SRC" && pwd -P)
( cd "$SRC" || exit 1
  git init -q -b main . && git config user.email t@t && git config user.name t
  mkdir -p src
  for i in 1 2 3 4 5 6; do printf 'package src\nfunc Fn%d() int { return %d }\n' "$i" "$i" > "src/f$i.go"; done
  git add -A && git commit -q -m init
  python3 "$IDX" sync >/dev/null
  git add INDEX.md && git commit -q -m "chore(idx): 首次索引" )

banner "E4：全新克隆 —— 索引是否天然一致（理想情况零模型调用）"
CL="$WORK/clone"; rm -rf "$CL"
git clone -q "$SRC" "$CL"; CL=$(cd "$CL" && pwd -P); cd "$CL" || exit 1
python3 "$IDX" status
echo "INDEX.md 是否随克隆带过来: $([ -f INDEX.md ] && echo 是 || echo 否)"

banner "E5：切分支改 2 个文件并提交 —— 漂移列表是否精确"
git checkout -q -b feature
printf 'package src\nfunc Fn2() int { return 999 }\n' > src/f2.go
printf 'package src\nfunc Fn5() int { return 555 }\n' > src/f5.go
git add -A && git commit -q -m "feat: 改 f2/f5"
python3 "$IDX" status

banner "E6：改了又改回（净变化为零）—— 是否误报"
printf 'package src\nfunc Fn2() int { return 2 }\n' > src/f2.go      # 精确还原为 main 上的内容
printf 'package src\nfunc Fn5() int { return 5 }\n' > src/f5.go
python3 "$IDX" status
echo "（净差异为零，故应 CLEAN；这正是用 tree 比对而非「提交列表」比对的原因）"

banner "E7：未提交的工作树改动 —— 是否也能被发现"
git checkout -qf main
printf 'package src\n// 手工加一行\nfunc Fn3() int { return 3 }\n' > src/f3.go
python3 "$IDX" status

banner "E8：真实仓库只读检测耗时：$REAL_REPO"
for i in 1 2 3; do
  ( cd "$REAL_REPO" && python3 "$IDX" status --json ) \
    | python3 -c 'import json,sys; d=json.load(sys.stdin); print("  第%s次 检测 %sms，未建索引故列出 %d 个文件" % (sys.argv[1], d["detect_ms"], len(d["stale"])))' "$i"
done
echo "  （该仓库无 INDEX.md，走的是全量列举分支；建索引后走 tree 比对分支）"

banner "E9：本地 7B 模型冷启动成本（若已安装 llama.cpp）"
if [ -x "$(command -v llama-cli 2>/dev/null)" ]; then
  ls -la ~/.cache/llama.cpp/*.gguf 2>/dev/null | head -5 || echo "  无已下载模型"
else
  echo "  llama-cli 未安装，跳过（此项需下载模型后实测）"
fi

printf '\n源码仓库：%s\n克隆仓库：%s\n' "$SRC" "$CL"
