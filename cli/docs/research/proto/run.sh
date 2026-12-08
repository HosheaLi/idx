#!/bin/bash
# 实验驱动：验证 ①循环是否收敛 ②触发条件对收敛的决定作用 ③检测耗时
# 用法：bash proto/run.sh [可选：一个真实仓库路径，用于只读耗时实测]
set -u
IDX="$(cd "$(dirname "$0")" && pwd)/idx.py"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/idxproto.XXXXXX")"; LOG="$WORK/hook.log"
REAL_REPO="${1:-}"

banner() { echo; echo "=============== $* ==============="; }

mk_repo() {   # 回传物理路径；子 shell 里的 cd 不外溢，调用方自己 cd
  local d; d=$(mktemp -d "$WORK/repo.XXXXXX"); d=$(cd "$d" && pwd -P)
  ( cd "$d" || exit 1
    git init -q . && git config user.email t@t && git config user.name t
    mkdir -p src
    for i in 1 2 3 4 5; do
      printf 'package src\n\nfunc Fn%d() int { return %d }\n' "$i" "$i" > "src/f$i.go"
    done
    printf '# demo\n' > README.md
    git add -A && git commit -q -m "init" )
  echo "$d"
}

install_hook() {   # 朴素的「有提交就重算并提交索引」实现，但触发条件是内容漂移
  : > "$LOG"
  cat > .git/hooks/post-commit <<EOF
#!/bin/bash
cd "\$(git rev-parse --show-toplevel)"
echo "fire" >> $LOG
# 保护性上限：防止真的转死时把机器拖住
[ "\$(wc -l < $LOG)" -gt 12 ] && exit 0
if ! python3 $IDX status >/dev/null 2>&1; then
  python3 $IDX sync \${EXTRA:-} >/dev/null
  git add INDEX.md
  git commit -q -m "chore(idx): 同步索引"
fi
EOF
  chmod +x .git/hooks/post-commit
}

# ---------------------------------------------------------------- 实验 1
banner "实验 1：触发条件=内容漂移 —— 循环能否收敛"
R=$(mk_repo); cd "$R" || exit 1; install_hook
printf 'package src\n\nfunc Fn1() int { return 100 }\n' > src/f1.go
git add -A && git commit -q -m "feat: 改 f1"
sleep 0.3
echo "post-commit 触发次数: $(wc -l < "$LOG" | tr -d ' ')"
echo "INDEX.md 相关提交:"; git log --oneline -- INDEX.md | sed 's/^/   /'
echo "工作树残留改动: $(git status --porcelain | wc -l | tr -d ' ') 个"
echo "提交总数: $(git rev-list --count HEAD)"

# ---------------------------------------------------------------- 实验 2
banner "实验 2：产物含时间戳（不确定），但触发条件仍是内容漂移 —— 是否仍收敛"
R2=$(mk_repo); cd "$R2" || exit 1; install_hook
printf 'package src\n\nfunc Fn1() int { return 100 }\n' > src/f1.go
git add -A
EXTRA=--nondeterministic git commit -q -m "feat: 改 f1" >/dev/null 2>&1
sleep 0.5
echo "post-commit 触发次数: $(wc -l < "$LOG" 2>/dev/null | tr -d ' ')"
echo "提交总数: $(git rev-list --count HEAD 2>/dev/null)"
echo "残留改动: $(git status --porcelain | wc -l | tr -d ' ') 个"
echo "→ 判定收敛：触发次数有界即通过（真正的死循环见 proto/loop_sim.py 矩阵）"

# ---------------------------------------------------------------- 实验 3
banner "实验 3：纯检测路径的耗时（2000 文件合成仓库）"
BIG=$(mktemp -d "$WORK/big.XXXXXX"); BIG=$(cd "$BIG" && pwd -P)
( cd "$BIG" || exit 1
  git init -q . && git config user.email t@t && git config user.name t
  mkdir -p src
  for i in $(seq 1 2000); do printf 'package src\nfunc F%d() {}\n' "$i" > "src/f$i.go"; done
  git add -A && git commit -q -m init
  python3 "$IDX" sync >/dev/null
  echo "文件数: $(git ls-files | wc -l | tr -d ' ')"
  echo "-- ① 干净工作树（走 HEAD tree 快路径）--"
  python3 "$IDX" status
  echo "-- ② 改 1 个文件（脏工作树，需临时 index + write-tree）--"
  printf 'package src\nfunc F1() { println(1) }\n' > src/f1.go
  python3 "$IDX" status
  echo "-- ③ 再改 3 个文件 --"
  for i in 2 3 4; do printf 'package src\nfunc F%d() { println(%d) }\n' "$i" "$i" > "src/f$i.go"; done
  python3 "$IDX" status | head -2 )

if [ -n "$REAL_REPO" ] && [ -d "$REAL_REPO/.git" ]; then
  banner "实验 4：真实仓库只读检测：$REAL_REPO"
  ( cd "$REAL_REPO" && python3 "$IDX" status --json ) > "$WORK/real.json"
  python3 - "$WORK/real.json" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
na = [p for p in d['stale'] if not p.isascii()]
print("  列出 %d 个文件；检测耗时 %sms" % (len(d['stale']), d['detect_ms']))
print("  非 ASCII 路径示例:", na[:1] or "（无）")
PY
else
  echo; echo "（未传真实仓库路径，跳过实验 4：可执行 bash proto/run.sh /path/to/repo）"
fi

printf '\n本次实验目录：%s\n' "$WORK"
