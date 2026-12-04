#!/usr/bin/env bash
# 一键发版：构建 App → 部署 APK → 升版本号 → 重启 API → 冒烟验证。
# 前置：代码已改完并构建过一次（本脚本不负责写代码）。
# 用法：bash scripts/release.sh "更新说明一句话"
set -euo pipefail
# ⚠️ **v0.214.0（实测踩到）**：`$0` 可能是**相对路径**（文档写的就是 `bash scripts/release.sh`），
#    而第 1 步会 `cd` 到构建目录 ⇒ 之后 `dirname "$0"` 就失效了
#    ⇒ 第 2 步报「cd: scripts/..: No such file or directory」⇒ 发版在第 2 步崩。
#    ⇒ 开头就把脚本自己解析成**绝对路径**，ROOT 只在这里算一次（后面不再重算）。
SELF_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT="${TESLAMATE_ROOT:-$(cd "$SELF_DIR/.." && pwd)}"
cd "$ROOT"
MSG="${1:-}"
[ -z "$MSG" ] && { echo "用法: bash scripts/release.sh \"更新说明\""; exit 1; }

# ══ 前置：用户反馈闸门 ══
# ⚠️ **v0.101.0**：发版前**必须**先读未处理（待评估）的用户反馈并逐条评估。
#    反馈通道长进产品之后，它就是**发版的输入** ⇒ 不能「想起来才看」。
#    `set -e` ⇒ 闸门返回非 0 时本脚本直接停在这里（不会发出一个没评估过的版本）。
echo "══ 前置：用户反馈闸门 ══"
bash scripts/release-feedback-gate.sh

APP_DIR=/c/tm-app/teslamate-app   # ASCII 构建目录（Gradle 拒绝中文路径；原因见 README）
echo "══ 1/7 构建 App ══"
# ⚠️ **v0.131.0**：构建前**先从仓库同步**到构建目录 ——
#    构建目录只是一份**会被写旧的副本**（2026-11-04 实测：仓库 v0.130.0，副本还停在 v0.103.0）。
#    不同步 ⇒ 构建的就是 17 个版本前的源码。
bash scripts/sync-app-build-dir.sh
cd "$APP_DIR"
# ⚠️ **v0.214.0（实测踩到）**：原来这里是 `/c/Users/$USER/...`，而**非交互的 Git Bash 里没有 USER**
#    ⇒ 撞上本脚本的 `set -u` ⇒ 发版流程在**第 1 步**就退出（`.env` / apk / 容器都还没动，
#    但整轮发版白跑，且**没有任何一步报错给用户看**）。
#    ⇒ 现在与 unit-tests.sh 一样**优先用 LOCALAPPDATA**（Windows 原生、一定有），
#      再退到 USER / USERNAME，且都带 `:-` 兜底 ⇒ 任何环境都不会再因未定义变量崩掉。
export JAVA_HOME='C:\Program Files\Eclipse Adoptium\jdk-17.0.20.101-hotspot' \
       ANDROID_HOME="${ANDROID_HOME:-${LOCALAPPDATA:-/c/Users/${USER:-${USERNAME:-}}/AppData/Local}/Android/Sdk}" \
       GRADLE_USER_HOME='C:\gradle\gradle-home'
cmd //c "C:\gradle\gradle-8.10.2\bin\gradle.bat assembleDebug --console=plain" | tail -2

NEW_CODE=$(grep versionCode app/build.gradle.kts | grep -oE '[0-9]+')
NEW_NAME=$(grep versionName app/build.gradle.kts | grep -oE '"[^"]+"' | tr -d '"')
echo "   构建产物：v$NEW_NAME (code $NEW_CODE)"

echo "══ 2/7 部署 APK（先放包再改元数据，顺序不能反）══"
# ⚠️ ROOT 已在开头算好（**绝对路径**）—— 这里**不许**再用 `dirname "$0"` 重算（见开头注释）。
cp app/build/outputs/apk/debug/app-debug.apk "$ROOT/apk/teslamate-app.apk"
echo "   APK 已就位 $(stat -c%s "$ROOT/apk/teslamate-app.apk") bytes"

echo "══ 3/7 确认构建目录与仓库一致 ══"
# ⚠️ **v0.131.0：这一步原来是「把构建目录 robocopy 回仓库」** ——
#    那正是把**旧副本覆盖回仓库**的那一刀（17 个版本的改动会凭空消失，且不报错）。
#    ⇒ 现在**只保留一个方向**：仓库 → 构建目录（第 1 步前已同步过）。
#    源码的真相始终在仓库里（`app-android/`），构建目录只是暂存。
cd "$ROOT"
diff -q "$APP_DIR/app/build.gradle.kts" app-android/app/build.gradle.kts >/dev/null 2>&1 \
  && echo "   ✓ 构建目录与仓库的版本配置一致（$(grep -oE 'versionCode = [0-9]+' app-android/app/build.gradle.kts | grep -oE '[0-9]+')）" \
  || { echo "   ❌ 构建目录与仓库不一致 —— 请先跑 scripts/sync-app-build-dir.sh"; exit 1; }

echo "══ 4/7 升 .env 元数据 ══"
# ⚠️ **v0.91.0**：原来用 `sed "s/.../.../"` 改这三行 ——
# **更新说明里只要出现一个 `/`（太常见了：「标题/告警文案/轮子颜色」），
# sed 就把替换文本里的 `/` 当成自己的分隔符** ⇒ `unknown option to 's'`，
# 而脚本是 `set -e` ⇒ **发版流程在第 4 步直接中断**，
# 后面的「重建镜像 + 冒烟验证」一步都没跑 ——
# 又一次「以为发出去了，其实没发」（本轮真的踩到了）。
#
# 现在改成**逐行整行重写**：任何字符（`/` `&` `|` `\` 空格）都安全。
# ⚠️ 用 `cat >` 而不是 `mv`：`mv` 会把 .env 的权限换成 mktemp 文件的 600。
ENV_TMP="$(mktemp)"
while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
        APP_VERSION_CODE=*)  printf 'APP_VERSION_CODE=%s\n'  "$NEW_CODE" >> "$ENV_TMP" ;;
        APP_VERSION_NAME=*)  printf 'APP_VERSION_NAME=%s\n'  "$NEW_NAME" >> "$ENV_TMP" ;;
        APP_RELEASE_NOTES=*) printf 'APP_RELEASE_NOTES=%s\n' "$MSG"     >> "$ENV_TMP" ;;
        *)                   printf '%s\n' "$line" >> "$ENV_TMP" ;;
    esac
done < .env
cat "$ENV_TMP" > .env
rm -f "$ENV_TMP"
grep "^APP_VERSION" .env

echo "══ 5/7 重启 API（先重建镜像）══"
# ⚠️ **v0.90.0**：`docker compose up -d api` **不会**重建已存在的镜像 ——
# 它只是拿旧镜像重新起一个容器。本机实测：改了 api/*.go 跑完整个发版流程，
# 线上**仍然**在返回旧文案（容器是新的，镜像还是 6 小时前那版）——
# 于是「以为发出去了，其实没发」。
#
# 所以必须显式 `build`；源码没变时命中 Docker 层缓存，几秒就完。
#
# ⚠️ **v0.102.0**：还得显式 `--force-recreate` ——
# 容器持有的是**创建那一刻**的 `.env` 快照，
# 而这一步之前刚把 `APP_VERSION_CODE` 写进 `.env`（第 4 步）。
# `up -d api` 若判定「镜像没变、容器还在」，就**不重建** ⇒
# 容器里的环境变量还是**旧的** ⇒ `/api/v1/app/latest` 继续通告上一个版本号。
# （v0.100.0 发版时真踩过：`.env` 已是 110，线上仍通告 109。）
docker compose build api 2>&1 | tail -1
docker compose up -d --force-recreate api 2>&1 | tail -1
sleep 3

echo "══ 6/7 验证线上版本号（.env 说的 = 线上真的是）══"
# ⚠️ **v0.207.0**：v0.205.0 发版时踩到过 —— `.env` 里少写一个 `KEY=`
#    ⇒ docker compose 直接拒绝解析 `.env` ⇒ **整个 compose 命令失败** ⇒ 容器没重建
#    ⇒ 线上版本号停在旧值 ⇒ **发版静默失败**（不报错、不中断，只是「没生效」）。
#    ⇒ 冒烟抓不到（它只断言 version_code 是个数字）⇒ 这里补上那道缝。
bash scripts/verify-release.sh
echo "══ 7/7 冒烟验证 ══"
bash scripts/smoke.sh

echo
echo "🎉 v$NEW_NAME 发版完成。手机端杀掉 App 重开即会收到更新弹窗。"
echo "   别忘了 git add -A && git commit 记录本次变更。"
