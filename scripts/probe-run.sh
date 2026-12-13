#!/usr/bin/env bash
#
# 在**隔离副本**里跑闸门 —— 用来跑「负向探针」（故意改坏 ⇒ 必须精确报红）。
#
# ⚠️ **为什么要有这个脚本**（AGENTS.md「交付前」区的规矩：新建闸门 ⇒ 先跑负向探针，再提交）：
#   ① 探针要**改坏源码** ⇒ 直接改共享工作树的话，两个并行会话会同时看到改坏的状态
#      （后写的直接覆盖先写的，**不报错**）；
#   ② 跑完要**还原** ⇒ 手工还原容易漏 ⇒ 而副本是**重建**出来的，天然干净。
#
# 用法（**共享工作树全程不动**）：
#   1) 写一个探针脚本 probe.py：它在**副本根目录**下改坏源码（路径写相对路径即可）；
#   2) bash scripts/probe-run.sh client-gates.sh /path/to/probe.py
#      ⇒ 先重建副本 → 在副本里跑探针 → 在副本里跑闸门；
#      ⇒ 输出里哪些闸门变红，就是这次探针要咬住的那几道；
#   3) 不用还原（副本是重建的，共享工作树没被碰过）。
#
# 参数：闸门脚本名（默认 client-gates.sh，可传 hermes-gates.sh）[可选：探针脚本]
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# ⚠️ **v0.238.0 修**：**worktree 里 `.git` 是一个文件**（不是目录）⇒ 建不了 $ROOT/.git/probe_repo
#   ⇒ 探针脚本以前**只在主仓库能用** ⇒ 而现在每轮迭代都在 worktree 里做
#   ⇒ 「新建闸门 ⇒ 先跑负向探针」这条纪律**没法执行**（2026-12-13 实测踩到）。
# ⇒ 副本改放**系统临时目录**（可用 PROBE_DIR 覆盖）；主仓库仍用 .git/probe_repo（老位置不变）。
if [ -n "${PROBE_DIR:-}" ]; then
  PROBE="$PROBE_DIR"
elif [ -d "$ROOT/.git" ]; then
  PROBE="$ROOT/.git/probe_repo"
else
  PROBE="${TMPDIR:-/tmp}/teslamate-probe_repo"
fi
GATE="${1:-client-gates.sh}"
PROBE_SCRIPT="${2:-}"

rm -rf -- "$PROBE"
mkdir -p "$PROBE/app-android/app"
cp -r "$ROOT/api" "$ROOT/docs" "$ROOT/scripts" "$ROOT/mcp" "$PROBE/"
cp -r "$ROOT/app-android/app/src" "$PROBE/app-android/app/src"
cp "$ROOT/app-android/app/build.gradle.kts" "$PROBE/app-android/app/"
[ -f "$ROOT/.env" ] && [ -f "$ROOT/.env" ] && cp "$ROOT/.env" "$PROBE/"
# AGENTS.md 也要带进去（有些闸门会扫它，比如闸门 34 的交接位判据）
[ -f "$ROOT/AGENTS.md" ] && cp "$ROOT/AGENTS.md" "$PROBE/"

# 探针脚本路径先转成绝对（后面会 cd 进副本，相对路径就失效了）
if [ -n "$PROBE_SCRIPT" ]; then
  PROBE_SCRIPT="$(cd "$(dirname "$PROBE_SCRIPT")" && pwd)/$(basename "$PROBE_SCRIPT")"
fi

cd "$PROBE" || exit 1
if [ ! -f "scripts/$GATE" ]; then
  echo "找不到 scripts/$GATE"
  exit 1
fi
if [ -n "$PROBE_SCRIPT" ]; then
  echo "（先在副本里跑探针：$PROBE_SCRIPT）"
  python "$PROBE_SCRIPT" || { echo "探针脚本自己报错了"; exit 1; }
fi
echo "（隔离副本：$PROBE —— 共享工作树没被动过）"
bash "scripts/$GATE"