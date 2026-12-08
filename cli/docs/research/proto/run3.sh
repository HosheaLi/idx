#!/bin/bash
# 验证"读取包装"：新鲜度先于内容输出，使读到旧索引这件事无法悄悄发生
set -u
IDX="$(cd "$(dirname "$0")" && pwd)/idx.py"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/idxread.XXXXXX")"
R=$(mktemp -d "$WORK/repo.XXXXXX"); R=$(cd "$R" && pwd -P); cd "$R" || exit 1
git init -q -b main . && git config user.email t@t && git config user.name t
mkdir -p src/auth src/api
for i in 1 2 3; do printf 'package auth\nfunc A%d() {}\n' "$i" > src/auth/a$i.go; done
for i in 1 2; do printf 'package api\nfunc H%d() {}\n' "$i" > src/api/h$i.go; done
git add -A && git commit -q -m init
python3 "$IDX" sync >/dev/null
git add INDEX.md && git commit -q -m "chore(idx): 首次索引"

banner() { echo; echo "=============== $* ==============="; }

banner "① 新鲜：直接读条目"
python3 "$IDX" read src/auth/a1.go

banner "② 忘记触发（改了 2 个文件并提交，未重新索引）"
printf 'package auth\nfunc A1() int { return 1 }\n' > src/auth/a1.go
printf 'package auth\nfunc A2() int { return 2 }\n' > src/auth/a2.go
git add -A && git commit -q -m "feat: 改 a1/a2"
echo "\$ idx read src/auth/a1.go"
python3 "$IDX" read src/auth/a1.go

banner "③ 叠加未提交改动"
printf 'package api\nfunc H1() int { return 1 }\n' > src/api/h1.go
echo "\$ idx read src/auth/a1.go"
python3 "$IDX" read src/auth/a1.go

banner "④ 陈旧程度的量化输出（--json）"
python3 "$IDX" status --json

printf '\n实验仓库：%s\n' "$R"
