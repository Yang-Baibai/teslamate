#!/usr/bin/env bash
# ── 发版后验证：线上实际通告的版本号，必须等于 `.env` 里写的那个 ──────────
#
# ⚠️ **v0.207.0（补 v0.205.0 发版时踩到的那道缝）**
#
# v0.205.0 发版时，`.env` 里 `APP_RELEASE_NOTES=` 那行**漏了 `KEY=` 前缀**
# ⇒ docker compose 读 `.env` 直接拒绝解析 ⇒ **整个 compose 命令失败**
# ⇒ 容器**没重建** ⇒ 线上 `/api/v1/app/latest` 继续通告**旧版本号**
# ⇒ **发版静默失败**（不报错、不中断，只是「没生效」）。
#
# ⚠️ **为什么现有的检查全都抓不到**：
#   · 冒烟（smoke.sh 的「app/latest 元数据」那项）只断言 `version_code` **是个数字**
#     ⇒ 旧号也满足 ⇒ 绿；
#   · 客户端闸门 8 比的是**仓库里的 APK** 与 **`.env`** ⇒ 两边都写对、
#     容器没跟上 ⇒ 它照样绿；
#   · 服务端闸门 ⑧（v0.206.0）查的是 `.env` 的**格式** ⇒ 格式对、值没生效 ⇒ 它也绿。
# ⇒ 缺的正是这道：**「`.env` 说的」与「线上真的是」**。
#
# 用法：bash scripts/verify-release.sh
#   · release.sh 的第 6 步会**自动**跑它 ⇒ 发版流程自带这道护栏；
#   · 任何**手动**改 `.env`（改发布说明 / 预留版本号）之后也要跑它
#     ⇒ AGENTS.md 的纪律里写明了。
#
# 退出码：0 = 一致；1 = 不一致**或读不到**。
#   ⚠️ **读不到 ≠ 没问题** ⇒ 一律判失败（宁可挡住，不可静默放行）。
set -uo pipefail
cd "$(dirname "$0")/.."

B="${REMOTE_HOST:-http://localhost:8090}"
# ⚠️ 必须显式指定 python 的 IO 编码 = UTF-8（与 smoke.sh / client-gates.sh 一致）：
#    这台机器默认 GBK，而版本名可能是中文 ⇒ 乱码会让「名字对不上」误判。
export PYTHONIOENCODING=utf-8

if [ ! -f .env ]; then
  echo "❌ 找不到 .env —— 读不到「本来应该通告的版本号」，无法验证"
  exit 1
fi

# ⚠️ 用 python 读 .env（不用 grep|cut）：`.env` 在 Windows 上是 CRLF、可能带 BOM、
#    值可能带引号 ⇒ 手工切容易切出多余的回车或引号 ⇒ 比对必然不等（假红）。
env_get() {
  python - "$1" <<'PY'
import sys, pathlib
key = sys.argv[1]
try:
    for line in pathlib.Path('.env').read_text(encoding='utf-8-sig', errors='replace').splitlines():
        s = line.strip()
        if not s or s.startswith('#') or '=' not in s:
            continue
        k, v = s.split('=', 1)
        if k.strip() == key:
            print(v.strip().strip('"').strip("'"))
            break
except Exception:
    pass
PY
}

ENV_CODE=$(env_get APP_VERSION_CODE)
ENV_NAME=$(env_get APP_VERSION_NAME)
TOKEN=$(env_get API_TOKEN)

if [ -z "$ENV_CODE" ]; then
  echo "❌ .env 里没有 APP_VERSION_CODE —— 没有「期望的版本号」，无法验证"
  exit 1
fi
if [ -z "$TOKEN" ]; then
  echo "❌ .env 里没有 API_TOKEN —— 读不到线上版本号，无法验证"
  exit 1
fi

echo "── 验证线上版本号（.env 期望 $ENV_CODE / $ENV_NAME）──"

# ⚠️ 容器刚重建时可能还没起来 ⇒ 重试（最多约 20 秒）。
LIVE=""
LIVE_NAME=""
i=0
while [ "$i" -lt 10 ]; do
  RAW=$(curl -s -m 5 -H "Authorization: Bearer $TOKEN" "$B/api/v1/app/latest" 2>/dev/null)
  if [ -n "$RAW" ]; then
    PAIR=$(printf '%s' "$RAW" | python -c "
import json, sys
try:
    d = json.load(sys.stdin)
except Exception:
    sys.exit(0)
print('%s\t%s' % (d.get('version_code') or '', d.get('version_name') or ''))
" 2>/dev/null)
    LIVE=$(printf '%s' "$PAIR" | cut -f1)
    LIVE_NAME=$(printf '%s' "$PAIR" | cut -f2)
    [ -n "$LIVE" ] && break
  fi
  i=$((i+1))
  sleep 2
done

if [ -z "$LIVE" ]; then
  echo "❌ 读不到线上版本号（$B/api/v1/app/latest 连不上、或没返回 version_code）"
  echo "   ⇒ 查不到 ≠ 没问题 ⇒ 判失败"
  echo "   ⇒ 先看容器：docker compose ps（容器没起来 / 没重建都会这样）"
  exit 1
fi

if [ "$LIVE" != "$ENV_CODE" ]; then
  echo "❌ 线上版本号与 .env **不一致**"
  echo "   线上（$B/api/v1/app/latest） = $LIVE $LIVE_NAME"
  echo "   .env 的 APP_VERSION_CODE       = $ENV_CODE $ENV_NAME"
  echo "   ⇒ 容器大概率**没重建**（compose 读 .env 失败？容器还在跑旧的？）"
  echo "   ⇒ 修法：docker compose build api && docker compose up -d --force-recreate api"
  echo "   ⇒ 后果：App 每次启动都提示「有更新」，下载回来的还是同一个包 ⇒ 弹窗关不掉"
  exit 1
fi

echo "✅ 线上版本号 = .env 的版本号（$ENV_CODE / $ENV_NAME）"

# ── ⚠️ **v0.225.0**：再回读几个**关键端点** —— 版本号对，不等于接口没坏 ──────
#
# ⚠️ **本轮真的踩了**：v0.225.0 改了一条 SQL（充电地点的标签表达式）⇒
#   部署后 /charge_stats **直接 500**（operator does not exist: text ->> unknown）
#   ⇒ 车主的 App 上「充电统计」卡会退化成「充电统计没加载出来」
#   ⇒ 而**版本号那道护栏照样绿**（版本号确实对上了）⇒ 抓不到。
#
# ⇒ 这里补一道：**部署后把关键端点挨个打一遍**，返回体带 error / 非 JSON ⇒ 一律判失败。
#   （AGENTS.md 的纪律本来就是「改了 SQL ⇒ 必须回读线上接口」⇒ 这道把它**自动化**。）
echo "── 回读关键端点（部署完有没有把接口打坏？）──"
EP_OK=0
EP_BAD=""
for EP in "/api/v1/cars/1/status" "/api/v1/cars/1/charge_stats" "/api/v1/cars/1/charge_brief?period=30d"; do
  RAW=$(curl -s -m 15 -H "Authorization: Bearer $TOKEN" "$B$EP" 2>/dev/null)
  RES=$(printf '%s' "$RAW" | python -c "
import json, sys
raw = sys.stdin.read()
try:
    d = json.loads(raw)
except Exception:
    print('BAD\t不是 JSON（可能是 500 的纯文本 / 空响应）')
    raise SystemExit(0)
if isinstance(d, dict) and d.get('error'):
    print('BAD\t' + str(d.get('error'))[:160])
    raise SystemExit(0)
print('OK\t')
" 2>/dev/null)
  if [ "${RES%%	*}" = "OK" ]; then
    EP_OK=$((EP_OK+1))
    echo "  ✓ $EP"
  else
    EP_BAD="$EP_BAD
  ✗ $EP ⇒ ${RES#*	}"
  fi
done
if [ -n "$EP_BAD" ]; then
  echo "❌ 关键端点回读失败（版本号对，但接口坏了）：$EP_BAD"
  echo "   ⇒ 改 SQL 之后**必须回读线上接口**（AGENTS.md 的纪律）"
  echo "   ⇒ 修法：把 SQL 还原 / 改对 ⇒ docker compose build api && docker compose up -d --force-recreate api"
  exit 1
fi
echo "✅ 关键端点回读正常（$EP_OK 个）"
exit 0
