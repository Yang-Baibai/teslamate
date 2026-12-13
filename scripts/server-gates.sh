#!/usr/bin/env bash
# ⚠️ **v0.40.0：服务端回归闸门（Go 语法 + 密钥扫描）。**
#
# ## 为什么现在才有
#
# 这个项目的前 23 轮评审，服务端**从来没有过任何自动闸门** ——
# 改完 `api/` 只有「跑一次冒烟」这一个检查，而冒烟查的是**运行时行为**。
#
# 结果踩了两次同一类坑：
#   · **Go raw string 里出现反引号** —— 2026-10-25 这一轮连续踩了 4 次
#     （`placeKey` / `drives.distance` / `address.road` / `reach`），
#     每次的表现都是 `vet: expected ';', found X`；
#   · v0.40.0 又踩第 5 次（注释里写 `` `p1 || ' ' || p2` ``，把 raw string 提前截断），
#     容器构建失败才暴露 —— 而构建在流程末尾，前面的时间全白费。
#
# ## 这道闸门守什么
#
# ① **Go 语法**：`gofmt -e` 只**解析**不格式化 ⇒ 不需要网络、不需要模块依赖，
#    秒级返回。raw string 被反引号截断时它必然报解析错误。
#    （本项目已验证：反引号计数法、括号配平法**都漏**，只有真正的解析器抓得住。）
# ② **密钥扫描**：拿 `.env` 里**真实值**逐个比对工作区改动，
#    外加常见赋值模式 —— 真实密钥绝不能进仓库。
# ③ **Go 构建 ＋ vet**（见下面第 ⑩ 道）：类型错 / 死代码 / vet 规则 —— 
#    ⚠️ **光有 `gofmt` 抓不到**（它只解析、只查格式）⇒ 这类错曾一路漏到复核。
#
# ## 退出码
#   0 = 全部通过（或本机没有 docker → 语法闸门跳过）
#   1 = 有失败
set -uo pipefail
cd "$(dirname "$0")/.."

PASS=0; FAIL=0; SKIPPED=0
ok()   { PASS=$((PASS+1)); echo "  ✓ $1"; }
fail() { FAIL=$((FAIL+1)); echo "  ✗ $1"; }
# ⚠️ **跳过 ≠ 通过**：环境不具备（无 docker / 拉不到依赖）时如实说「没检查成」⇒ 单独计数，不混进「过」。
skip() { SKIPPED=$((SKIPPED+1)); echo "  ⏭ $1"; }

echo "══ 服务端闸门 ══"

# ── ① Go 语法 ────────────────────────────────────────────────
# ⚠️ 用 `pwd -W` 拿 Windows 路径 —— Git Bash 的 /c/... 形式 docker 不认。
# ⚠️ **必须设 MSYS_NO_PATHCONV=1** —— 否则 MSYS 会把容器内的 `/src`
#    当成宿主路径翻译成 `C:/Program Files/Git/src`（工作目录无效，容器起不来）。
#    本项目已实测踩过。
export MSYS_NO_PATHCONV=1
REPO_WIN="$(pwd -W 2>/dev/null || pwd)"
if command -v docker >/dev/null 2>&1; then
  if docker run --rm -v "${REPO_WIN}/api:/src" -w /src golang:1.23-alpine \
       sh -c 'gofmt -e . > /dev/null 2>/tmp/gofmt.err; echo "rc=$?"; cat /tmp/gofmt.err' \
       > /tmp/gofmt.out 2>&1; then
    RC=$(sed -n 's/^rc=\([0-9]*\)$/\1/p' /tmp/gofmt.out | head -1)
    if [ "${RC:-1}" = "0" ]; then
      ok "Go 语法（gofmt -e）"
    else
      fail "Go 语法（gofmt -e）—— raw string 可能被反引号截断"
      grep -v '^rc=' /tmp/gofmt.out | head -10 | sed 's/^/    /'
    fi
  else
    fail "Go 语法闸门（docker 执行失败）"
    head -10 /tmp/gofmt.out | sed 's/^/    /'
  fi
else
  ok "Go 语法闸门跳过（本机无 docker）"
fi

# ── ② 密钥扫描 ───────────────────────────────────────────────
# 两层：
# ① **全量 tracked 树**扫描**项目明令禁止入库的 5 个密钥**
#    （API_TOKEN / AMAP_KEY / ta-secret / TESLA_REFRESH_TOKEN / TESLA_CLIENT_SECRET）
#    —— ⚠️ 原来只扫 diff，**历史提交里的密钥永远扫不到**；
# ② **diff** 扫描 `.env` 里的**全部**真实值（任何新值都不能进仓库）。
#
# ⚠️ **2026-11-13 订正**：原先这里写着「三个弱默认口令（`ChangeMe_*`）**豁免**」——
#    那条豁免的前提是「它们是弱默认、且是**私有仓库**里的刻意记录」；
#    **公开到 GitHub 前这条前提没了** ⇒ 口令已轮换成随机值、字面值从仓库与历史里抹除、
#    并且这三个键**已加进**上面的 `FORBIDDEN_KEYS`（全量扫描保护）。
SEC=$(python - <<'PY' 2>/dev/null
import io, os, re, subprocess, sys
# ⚠️ stdout 必须转 UTF-8：Windows 控制台默认 GBK，
#    以后谁在这里加一句带「⇒」的中文输出就会 UnicodeEncodeError，
#    而扫描器一崩，闸门就会**静默跳过**（显示成通过）。
try:
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')
except Exception:
    pass
root = os.getcwd()
FORBIDDEN_KEYS = ("API_TOKEN", "AMAP_KEY", "ta-secret",
                  "TESLA_REFRESH_TOKEN", "TESLA_CLIENT_SECRET",
                  # ⚠️ **2026-11-13（开源前）**：这三个口令**已轮换成随机值**
                  # （不再是 `ChangeMe_*` 弱默认）⇒ 它们**必须**和上面几个一样
                  # 受**全量 tracked 树**扫描保护（谁把它们写进文件，闸门当场报红）。
                  "POSTGRES_PASSWORD", "TESLAMATE_DB_PASSWORD",
                  "GF_SECURITY_ADMIN_PASSWORD")
env = os.path.join(root, ".env")
if not os.path.exists(env):
    print("SKIP"); sys.exit(0)

secrets = []
for line in io.open(env, encoding="utf-8-sig", errors="replace"):
    line = line.strip()
    if not line or line.startswith("#") or "=" not in line:
        continue
    k, v = line.split("=", 1)
    v = v.strip().strip('"').strip("'")
    if len(v) >= 12:
        secrets.append((k.strip(), v))

def git(*a):
    return subprocess.run(["git", "-C", root, *a], capture_output=True).stdout

hits = []

# ① 全量 tracked 树：只看**明令禁止**的密钥
tracked = [f.decode("utf-8", "replace")
           for f in git("ls-files", "-z").split(b"\0") if f]
for rel in tracked:
    fp = os.path.join(root, rel.replace("/", os.sep))
    if not os.path.isfile(fp):
        continue
    try:
        s = io.open(fp, encoding="utf-8", errors="replace").read()
    except Exception:
        continue
    for k, v in secrets:
        if k in FORBIDDEN_KEYS and v in s:
            hits.append("全量扫描命中 %s（%s）" % (k, rel))

# ② diff：任何 .env 真实值都不能进
diff = (git("diff", "HEAD") + git("diff", "--cached")).decode("utf-8", "replace")
# ⚠️ **2026-11-13（开源前）**：只扫**新增行**（+）——
# 被删掉的行里出现 .env 的真实值，是**正在把它从仓库里拿掉**（安全动作）；
# 旧写法把整份 diff（含 - 行与上下文行）一起扫 ⇒ **删掉一个密钥也会报红**
# ⇒ 闸门反而挡住了正确的脱敏动作（本轮就撞上了：删掉主机名字面值被拦）。
added = "\n".join(l[1:] for l in diff.split("\n") if l.startswith("+") and not l.startswith("+++"))
for k, v in secrets:
    if v and v in added:
        hits.append("改动里命中真实值 %s" % k)
for pat, label in [
    (r"API_TOKEN\s*=\s*[\"']?[A-Za-z0-9_\-\.]{16,}", "API_TOKEN 赋值"),
    (r"AMAP_KEY\s*=\s*[\"']?[A-Za-z0-9_\-]{12,}", "AMAP_KEY 赋值"),
    (r"ta-secret\s*=\s*[\"']?[A-Za-z0-9_\-]{12,}", "ta-secret 赋值"),
    (r"TESLA_REFRESH_TOKEN\s*=\s*[\"']?[A-Za-z0-9_\-\.]{12,}", "TESLA_REFRESH_TOKEN 赋值"),
    (r"TESLA_CLIENT_SECRET\s*=\s*[\"']?[A-Za-z0-9_\-\.]{12,}", "TESLA_CLIENT_SECRET 赋值"),
]:
    if re.search(pat, added):
        hits.append("改动里命中赋值模式 %s" % label)

print("HITS:" + "; ".join(hits) if hits else "CLEAN")
PY
)
case "$SEC" in
  HITS:*) fail "密钥扫描 —— $(echo "$SEC" | sed 's/^HITS://')" ;;
  CLEAN) ok "密钥扫描（无真实密钥入库）" ;;
  SKIP)  ok "密钥扫描跳过（无 .env）" ;;
  # ⚠️ 扫描器崩了 ≠ 没发现问题 —— 必须报红，否则就是「亮绿灯的假通过」。
  *)     fail "密钥扫描自身出错（扫描器没有输出）—— 这次没检查成，不算通过" ;;
esac

# ── ③ 仓库卫生（二进制产物不得入库）──────────────────────────────
# ⚠️ **v0.72.0**：这个检查是被一次真实疏漏逼出来的 ——
# `mcp/__pycache__/teslamate_mcp.cpython-313.pyc` 在 v0.66.0 就被提交进去了
# （`git add -A` 把编译产物一起带上了），v0.72.0 又带进去两个。
#
# 字节码进库的后果：
#   · 仓库体积被无意义地撑大；
#   · **它可能含字符串常量** —— 哪天哪个脚本里写了密钥，字节码里就有副本，
#     而密钥扫描扫的是**文本文件**，扫不到 .pyc ⇒ **绕过密钥闸门**；
#   · 每次改源码都会产生一个「变了」的二进制 ⇒ diff 全是噪声。
HYG=$(python - <<'PY' 2>/dev/null
import subprocess, sys
try:
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')
except Exception:
    pass
root = __import__("os").getcwd()
out = subprocess.run(["git", "-C", root, "ls-files"], capture_output=True).stdout
bad = []
for raw in out.decode("utf-8", "replace").splitlines():
    rel = raw.strip()
    if not rel:
        continue
    low = rel.lower()
    if ("__pycache__/" in low or low.endswith((".pyc", ".pyo", ".class", ".jar"))
            or low.endswith((".apk", ".aab", ".so", ".dll", ".exe"))):
        bad.append(rel)
print("HITS:" + "; ".join(bad[:8]) if bad else "CLEAN")
PY
)
case "$HYG" in
  HITS:*) fail "仓库卫生 —— 有二进制产物被跟踪：$(echo "$HYG" | sed 's/^HITS://')"
          echo "    ⇒ git rm --cached <文件>  并在 .gitignore 里加规则" ;;
  CLEAN) ok "仓库卫生（无二进制产物入库）" ;;
  # ⚠️ 扫描器崩了 ≠ 仓库干净 —— 必须报红。
  *)     fail "仓库卫生闸门自身出错（扫描器没有输出）—— 这次没检查成，不算通过" ;;
esac

# ── ④ PowerShell 字符串里的「$变量中文」────────────────────────────
#
# ⚠️ **v0.77.0（一次真实的线上事故）**
#
# PowerShell 的变量名**可以含中文**（Unicode 字母都算标识符字符），
# 所以 `"$unlockedM分钟"` 会被解析成变量 `$unlockedM分钟` —— 一个不存在的变量。
#
# 后果不是「显示错」，而是**脚本在这一行直接抛异常、退出码非 0**：
# 定时任务里跑就是「每 5 分钟失败一次」，而状态文件在抛异常**之前**已经写完 ——
# 于是看起来「数据是对的、状态也对」，唯独任务一直报红。
#
# 这与 Kotlin 字符串模板的坑**同源**（`"$s.stopCount"` ⇒ `.stopCount` 是字面文本，
# 本项目已被它咬过两次）。同一个陷阱在两种语言里各埋一次 ⇒ 值得上闸门。
#
# 正确写法：`${unlockedM}分钟`。
PSG=$(python - <<'PY' 2>/dev/null
import pathlib, re, sys
# ⚠️ **必须**把 stdout 改成 UTF-8：Windows 控制台默认是 GBK，
#    而本闸门的输出里有「⇒」这种 GBK 编不了的字符 ——
#    不改就会 UnicodeEncodeError → 扫描器崩溃 → **闸门静默跳过**，
#    也就是「闸门自己坏了，界面却显示通过」。
#    （本项目已踩过同款坑：PowerShell 控制台打印「✓」会崩。）
try:
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')
except Exception:
    pass
root = pathlib.Path('scripts')
# `$标识符` 后面紧跟一个中日韩字符 ⇒ 会被吞进变量名
PAT = re.compile(r'\$([A-Za-z_][A-Za-z0-9_]*)([\u4e00-\u9fff])')
bad = []
for p in sorted(root.rglob('*.ps1')):
    src = p.read_text(encoding='utf-8', errors='replace')
    for i, ln in enumerate(src.splitlines(), 1):
        st = ln.strip()
        if st.startswith('#'):
            continue
        # 已经写成 ${var} 的不算（`$` 后面是 `{`）
        for m in PAT.finditer(ln):
            if m.start() > 0 and ln[m.start()-1] == '{':
                continue
            bad.append('%s:%d  $%s%s  ⇒ 写成 ${%s}%s' % (
                p.name, i, m.group(1), m.group(2), m.group(1), m.group(2)))
            break
if bad:
    print('HITS:' + '; '.join(bad[:8]))
else:
    print('CLEAN')
PY
)
case "$PSG" in
  HITS:*) fail "PowerShell 变量名吞中文（\$变量中文）—— $(echo "$PSG" | sed 's/^HITS://')"
          echo "    ⇒ PowerShell 会把中文当成变量名的一部分，那个变量不存在 ⇒ 运行时报错" ;;
  CLEAN) ok "PowerShell 字符串（没有 \$变量中文 这种吞字符写法）" ;;
  # ⚠️ 走到这里说明**扫描器自己崩了**（不是「没发现问题」）。
  #    闸门自己坏了必须报红 —— 否则就是「亮绿灯的假通过」。
  *)     fail "PowerShell 闸门自身出错（扫描器没有输出）—— 这次没检查成，不算通过" ;;
esac

# ── ⑤ Go 文件不得被「平台命名规则」静默排除 ───────────────────────
#
# ⚠️ **v0.83.0：一次真实的「闸门假通过」**
#
# Go 的隐式构建规则：文件名去掉 `.go`（再去掉 `_test`）之后，
# 如果以 `_` + 某个 GOOS/GOARCH 结尾，**那个文件只在该平台参与编译**。
#
# 本仓库的 `api/tesla_windows_test.go` 正好撞上：
# 去掉 `_test.go` 后是 `tesla_windows` ⇒ **只给 GOOS=windows 编译**。
# 而 CI/闸门跑在 `golang:1.23-alpine`（GOOS=linux）⇒
# **这个文件里的 5 条用例从 v0.77.0 起一次都没跑过**，
# 而 `go test ./...` 照样报 `ok` —— 闸门是绿的，测试是空的。
#
# ⇒ 这道闸门查三件事：
#   ① 有没有 .go 文件被隐式限制到某个平台（在本机 linux/amd64 上会被排除）；
#   ② 有没有 .go 文件带 `//go:build` 约束（同样可能整体不参与编译）；
#   ③ 每个 `_test.go` 文件里**至少要有一个 `func Test`**（防止文件被清空）。
#
# ⚠️ 纯静态检查，不跑容器、不需要网络 ⇒ 秒级返回。
GOFILE=$(python - <<'PY' 2>/dev/null
import io, os, pathlib, re, sys
try:
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')
except Exception:
    pass

GOOS = {"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos",
        "ios", "js", "linux", "nacl", "netbsd", "openbsd", "plan9", "solaris",
        "wasip1", "windows", "zos"}
GOARCH = {"386", "amd64", "amd64p32", "arm", "arm64", "arm64be", "armbe",
          "loong64", "mips", "mips64", "mips64le", "mips64p32", "mips64p32le",
          "mipsle", "ppc", "ppc64", "ppc64le", "riscv", "riscv64", "s390",
          "s390x", "sparc", "sparc64", "wasm"}
SKIP_DIRS = {".git", "node_modules", "build", ".gradle", "apk", "vendor"}

bad = []
root = pathlib.Path('.').resolve()
for p in sorted(root.rglob('*.go')):
    rel = p.relative_to(root).as_posix()
    if any(part in SKIP_DIRS for part in p.parts):
        continue
    stem = p.name[:-3]
    if stem.endswith('_test'):
        stem = stem[:-5]
    tail = stem.rsplit('_', 1)[-1] if '_' in stem else ''
    if tail in GOOS or tail in GOARCH:
        kind = 'GOOS' if tail in GOOS else 'GOARCH'
        bad.append('%s  文件名后缀 _%s ⇒ 只在 %s 上编译（本机 linux 上被排除）'
                   % (rel, tail, kind))
    head = p.read_bytes()[:2000].decode('utf-8', 'replace')
    for line in head.split('\n')[:12]:
        st = line.strip()
        if st.startswith('//go:build') or st.startswith('// +build'):
            bad.append('%s  带构建约束 %s ⇒ 可能整体不参与编译' % (rel, st))
            break
    if p.name.endswith('_test.go'):
        src = p.read_text(encoding='utf-8', errors='replace')
        if not re.search(r'^func Test', src, re.M):
            bad.append('%s  测试文件里一个 func Test 都没有（文件被清空？）' % rel)

print('HITS:' + ' || '.join(bad[:8]) if bad else 'CLEAN')
PY
)
case "$GOFILE" in
  HITS:*) fail "Go 文件被平台规则静默排除 —— $(echo "$GOFILE" | sed 's/^HITS://')"
          echo "    ⇒ 改文件名（别用 _windows/_linux/_amd64 这类后缀）⇒ 否则该文件的测试永远不跑，而 go test 照样报 ok" ;;
  CLEAN) ok "Go 文件没被平台规则静默排除（测试文件都真的参与编译）" ;;
  # ⚠️ 扫描器崩了 ≠ 没发现问题 —— 必须报红，否则就是「亮绿灯的假通过」。
  *)     fail "Go 文件名闸门自身出错（扫描器没有输出）—— 这次没检查成，不算通过" ;;
esac

# ── ⑥ Go 格式（gofmt -l 必须为空）─────────────────────────────
#
# ⚠️ **v0.107.1（并行会话独立复核时查出）**：闸门 ① 只跑 `gofmt -e` ——
#    **只解析、不查格式** ⇒ **格式漂移没人管**。
#    实测：v0.107.0 那一版的 `api/tesla_command.go` 手写的 map 对齐
#    与 gofmt 不一致（`gofmt -l` 会列出来），而**闸门全绿**
#    ⇒ 直到下一轮才被人偶然发现。
#
# ⇒ 这里跑 `gofmt -l .`：**列出所有没被格式化的文件** ⇒ 有输出就失败。
#    （只扫 `api/` —— 本仓库的 Go 代码都在那儿。）
if command -v docker >/dev/null 2>&1; then
  if docker run --rm -v "${REPO_WIN}/api:/src" -w /src golang:1.23-alpine \
       sh -c 'gofmt -l . 2>/dev/null' > /tmp/gofmt_l.out 2>&1; then
    UNFMT=$(grep -v '^[[:space:]]*$' /tmp/gofmt_l.out | head -10)
    if [ -z "$UNFMT" ]; then
      ok "Go 格式（gofmt -l 为空）"
    else
      fail "Go 格式 —— 这些文件不是 gofmt 干净的"
      echo "$UNFMT" | sed 's/^/    /'
      echo "    ⇒ 在容器里跑 gofmt -w . （或本地 gofmt -w），别让格式漂移溜过去"
    fi
  else
    fail "Go 格式闸门（docker 执行失败）"
    head -5 /tmp/gofmt_l.out | sed 's/^/    /'
  fi
else
  ok "Go 格式闸门跳过（本机无 docker）"
fi

# ── ⑦ CHANGELOG 版本段顺序（后来者「跳到最新段落」不许跳错）─────────
#
# ⚠️ **v0.169.0**：v0.167.0 / v0.168.0 两段被插到了**旧段落下面** ⇒
#   文件顶部那一段是 v0.166.0（**三个版本之前**）⇒
#   AGENTS.md 明写「后来者多半是**直接跳到最新段落**」⇒ 他们会跳错。
#
# ⚠️ 判据只盯**顶部**：
#   ① 顶部那一段必须是全文件里（日期, 版本号）**最大**的那个；
#   ② 从顶部起连续 3 段必须**严格倒序**（新版本不许被插到旧版本下面）。
#
# ⚠️ **历史深处还有 3 处旧乱序**（v0.131.0/v0.130.0、v0.9.0/v0.10.0、
#   v0.3.0/v0.5.2）—— 那是**历史区**，不影响「跳到最新段落」，
#   翻动 18000 行历史文本的**风险大于收益** ⇒ 本闸门**不查**它们（如实写明）。
CHG=$(python - <<'PY' 2>/dev/null
import pathlib, re, sys
try:
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')
except Exception:
    pass
CL = pathlib.Path('docs/CHANGELOG.md')
if not CL.exists():
    print('SKIP'); sys.exit(0)
HEAD = re.compile(r'^##\s+(\d{4}-\d{2}-\d{2})（\s*v(\d+)\.(\d+)\.(\d+)')
secs = []
for i, ln in enumerate(CL.read_text(encoding='utf-8-sig', errors='replace').splitlines(), 1):
    m = HEAD.match(ln)
    if m:
        secs.append((i, m.group(1), (int(m.group(2)), int(m.group(3)), int(m.group(4)))))
if not secs:
    print('SKIP'); sys.exit(0)
problems = []
top = secs[0]
best = max(secs, key=lambda s: (s[1], s[2]))
if (top[1], top[2]) != (best[1], best[2]):
    problems.append('顶部那一段（行%d %s v%d.%d.%d）不是最新的 —— 最新的是行%d %s v%d.%d.%d' % (
        top[0], top[1], *top[2], best[0], best[1], *best[2]))
for a, b in zip(secs[:3], secs[1:3]):
    if (b[1], b[2]) > (a[1], a[2]):
        problems.append('行%d v%d.%d.%d 后面跟的是**更新**的 行%d v%d.%d.%d ⇒ 插错位置' % (
            a[0], *a[2], b[0], *b[2]))
if problems:
    print('HITS:' + ' || '.join(problems))
else:
    print('CLEAN')
PY
)
case "$CHG" in
  HITS:*) fail "CHANGELOG 版本段顺序 —— $(echo "$CHG" | sed 's/^HITS://')"
          echo "    ⇒ 新版本段必须插在**顶部第一个二级标题之前**（CHANGELOG 规矩 ①）" ;;
  CLEAN) ok "CHANGELOG 版本段顺序（顶部那一段真的是最新的）" ;;
  SKIP)  ok "CHANGELOG 版本段顺序跳过（没有 CHANGELOG.md）" ;;
  *)     fail "CHANGELOG 顺序闸门自身出错（扫描器没有输出）—— 这次没检查成，不算通过" ;;
esac
# ── ⑧ .env 格式守卫（少写 KEY= ⇒ compose 拒绝解析 ⇒ 发版静默失败）────────
#
# ⚠️ **v0.205.0 实测踩到**：`.env` 里 `APP_RELEASE_NOTES=` 的 **KEY= 前缀被漏掉**，
#    那一行只剩说明文字 ⇒ docker compose 读 `.env` 直接报
#    `unexpected character "："` ⇒ **整个 compose 命令失败** ⇒ 容器没重建
#    ⇒ 线上版本号停在旧值（**发版静默失败**：不报错，只是「没生效」）。
#
# ⚠️ 这类坑静态检查抓不到、冒烟也抓不到（冒烟查的是**已经跑起来的**服务），
#    只有「compose 命令本身能不能解析 .env」这一层 ⇒ 才有这道闸门。
#
# 判据：`.env` 与 `teslamate.env` 里**每一行**（非空、非注释）都得形如 `KEY=VALUE`
#    ⇒ 少写 `KEY=` 就报红并指出**行号** ⇒ 不用再靠「发版后看线上版本号有没有变」
#    这种间接信号（v0.205.0 那一轮就是这么漏掉的）。
#
# ⚠️ 报错**不打印该行内容**（那可能是密钥）⇒ 只报「哪一行、属于哪种毛病」。
ENVFMT=$(python - <<'PY' 2>/dev/null
import pathlib, re, sys
try:
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')
except Exception:
    pass
# ⚠️ 允许 `export KEY=VALUE`（docker compose 的 .env 语法支持 export 前缀）。
KEY = re.compile(r'^(?:export +)?[A-Za-z_][A-Za-z0-9_]*=')
FILES = ['.env', 'teslamate.env']

def unbalanced(v):
    return (v.count('"') % 2 == 1) or (v.count("'") % 2 == 1)

found = False
problems = []
for name in FILES:
    p = pathlib.Path(name)
    if not p.exists():
        continue
    found = True
    in_quote = False
    for i, ln in enumerate(p.read_text(encoding='utf-8-sig', errors='replace').splitlines(), 1):
        s = ln.strip()
        if in_quote:
            # 多行引号值的续行 ⇒ 直到引号闭合才恢复检查
            if unbalanced(s):
                in_quote = False
            continue
        if not s or s.startswith('#'):
            continue
        if not KEY.match(s):
            if '=' not in s:
                why = '整行没有等号'
            else:
                why = '等号前的变量名不合法'
            problems.append('%s 第 %d 行不是 KEY=VALUE（%s）' % (name, i, why))
            continue
        if unbalanced(s.split('=', 1)[1]):
            in_quote = True
if not found:
    print('SKIP'); sys.exit(0)
if problems:
    print('HITS:' + ' || '.join(problems))
else:
    print('CLEAN')
PY
)
case "$ENVFMT" in
  HITS:*) fail ".env 格式 —— $(echo "$ENVFMT" | sed 's/^HITS://')"
          echo "    ⇒ 每行都得写成 KEY=VALUE；少写 KEY= ⇒ compose 直接拒绝解析 .env ⇒ 发版静默失败（线上版本号不更新）" ;;
  CLEAN) ok ".env 格式（每行都是 KEY=VALUE ⇒ compose 读得动）" ;;
  SKIP)  ok ".env 格式跳过（本机没有 .env / teslamate.env）" ;;
  *)     fail ".env 格式闸门自身出错（扫描器没有输出）—— 这次没检查成，不算通过" ;;
esac
# ── ⑨ ADR 索引表必须按号升序（新条目加在**表尾**）────────────────────
#
# ⚠️ **这个坑连踩三次**：2026-11-04（#58 插到 #57 之前、#60 插到 #59 之前），
#   **2026-12-13 又踩了一次**（#153 插到 #152 之前 ⇒ 当场纠正）
#   ⇒ 索引表乱序**没有任何报错**（要靠人眼或 grep 才看得出来）
#   ⇒ 这里补一道机检。
#
# ⚠️ **只查表尾 8 行**（不是全表）：历史深处有旧乱序（#41→#38、#82→#81、#142→#141）
#   与重复号（#23 / #81 各出现两次，表下已注明）⇒ 全表判会**假红**。
#   ⇒ 规矩是「**新条目加在表尾**」⇒ 查表尾就够（乱序都是从表尾那几行插进去的）。
ADRORD=$(python - <<'PY' 2>/dev/null
import pathlib, re, sys
try:
    sys.stdout.reconfigure(encoding='utf-8', errors='replace')
except Exception:
    pass
ADR = pathlib.Path('docs/adr.md')
if not ADR.exists():
    print('SKIP'); sys.exit(0)
nums = []
for i, ln in enumerate(ADR.read_text(encoding='utf-8-sig', errors='replace').splitlines(), 1):
    m = re.match(r'^\|\s*(\d+)\s*\|', ln)
    if m:
        nums.append((int(m.group(1)), i))
if not nums:
    print('SKIP'); sys.exit(0)
TAIL = 8
problems = []
tail = nums[-TAIL:]
for (a, ia), (b, ib) in zip(tail, tail[1:]):
    if b <= a:
        problems.append('行 %d 的 #%d 后面跟的是 #%d（行 %d）⇒ 索引表**不是升序**' % (ia, a, b, ib))
last = nums[-1]
mx = max(n for n, _ in nums)
if last[0] != mx:
    problems.append('索引表**最后一行**是 #%d（行 %d），而全表最大是 #%d ⇒ 新条目没加在表尾'
                    % (last[0], last[1], mx))
print('HITS:' + ' || '.join(problems) if problems else 'CLEAN')
PY
)
case "$ADRORD" in
  HITS:*) fail "ADR 索引表行序 —— $(echo "$ADRORD" | sed 's/^HITS://')"
          echo "    ⇒ 新条目要加在索引表的**最后一行**（docs/adr.md 的「决策变更规则」写明了这条）" ;;
  CLEAN) ok "ADR 索引表行序（表尾按号升序、新条目在表尾）" ;;
  SKIP)  ok "ADR 索引表行序跳过（本机没有 docs/adr.md）" ;;
  *)     fail "ADR 索引表闸门自身出错（扫描器没有输出）—— 这次没检查成，不算通过" ;;
esac
# ── ⑩ Go 构建 ＋ vet（编译期能抓到的错，别等复核才发现）────────────────
#
# ⚠️ **v0.240.0（独立复核查出的真问题）**：闸门 ① 只跑 `gofmt -e`（**只解析**），
#    闸门 ⑥ 只跑 `gofmt -l`（**只查格式**）⇒ **两者都不做类型检查**。
#    实测：`api/energy_period_test.go` 里留了一行 `p = p`（假扫描器的死代码），
#    `go vet ./...` 报 `self-assignment of p to p`（退出码 1），
#    而 `go test ./...` 的 vet 子集**不含 assign 分析器** ⇒ 闸门全绿、复核才发现。
#    ⇒ 这里补上 **build ＋ vet**（vet 连**测试文件**一起查）。
#
# ⚠️ **为什么不会假红**（三条）：
#    ① **不依赖本机装 Go**：跟闸门 ① / ⑥ 一样用 `golang:1.23-alpine` 容器跑；
#    ② **不污染仓库**：先把 `api/` 拷进容器自己的文件系统再编译
#       ⇒ 编译产物与 `go.sum` 的改动都落不进工作树；
#    ③ **拉不到依赖 ⇒ 跳过、不报红**：模块缓存放在**具名卷**里（跑过一次就离线可用）；
#       真拉不到时判成「本机拉不到依赖 ⇒ 这次没检查成」⇒ 明确**跳过**
#       （环境问题不许变成假红；但它**不是**「检查通过」⇒ 单独一行标出来，不计入「过」）。
if command -v docker >/dev/null 2>&1; then
  if docker run --rm -v "${REPO_WIN}/api:/src" \
       -v tm-go-modcache:/go/pkg/mod -v tm-go-buildcache:/root/.cache/go-build \
       -w /tmp golang:1.23-alpine \
       sh -c 'cp -a /src /tmp/src && cd /tmp/src && mkdir -p /tmp/gobuild && export GOPROXY=https://goproxy.cn,direct GOFLAGS=-mod=mod; go build -o /tmp/gobuild/ ./... > /tmp/build.log 2>&1; echo "build_rc=$?"; go vet ./... > /tmp/vet.log 2>&1; echo "vet_rc=$?"; echo "--- build ---"; cat /tmp/build.log; echo "--- vet ---"; cat /tmp/vet.log' \
       > /tmp/gobuild.out 2>&1; then
    BUILD_RC=$(sed -n 's/^build_rc=\([0-9]*\)$/\1/p' /tmp/gobuild.out | head -1)
    VET_RC=$(sed -n 's/^vet_rc=\([0-9]*\)$/\1/p' /tmp/gobuild.out | head -1)
    BUILD_LOG=$(sed -n '/^--- build ---$/,/^--- vet ---$/p' /tmp/gobuild.out)
    VET_LOG=$(sed -n '/^--- vet ---$/,$p' /tmp/gobuild.out)
    # 环境问题（网络不通 / 拉不到依赖）⇒ **跳过**，不许变成假红。
    NETPAT='dial tcp|connection refused|no such host|i/o timeout|TLS handshake timeout|proxyconnect|context deadline exceeded|temporary failure in name resolution|network is unreachable'
    if [ "${BUILD_RC:-1}" != "0" ]; then
      if printf '%s' "$BUILD_LOG" | grep -Eq "$NETPAT"; then
        skip "Go 构建/vet 跳过（本机拉不到依赖 ⇒ 这次没检查成）"
      else
        fail "Go 构建失败（go build ./...）"
        printf '%s\n' "$BUILD_LOG" | grep -v '^--- ' | head -10 | sed 's/^/    /'
        echo "    ⇒ 编译不过就别发版（线上跑的是旧二进制 ⇒ 看着像「代码没生效」）"
      fi
    elif [ "${VET_RC:-1}" != "0" ]; then
      if printf '%s' "$VET_LOG" | grep -Eq "$NETPAT"; then
        skip "Go 构建/vet 跳过（本机拉不到依赖 ⇒ 这次没检查成）"
      else
        fail "Go vet 报红（go vet ./...）"
        printf '%s\n' "$VET_LOG" | grep -v '^--- ' | head -10 | sed 's/^/    /'
        echo "    ⇒ vet 查的是**类型与写法**（含测试文件）⇒ 别等复核才发现"
      fi
    else
      ok "Go 构建 ＋ vet（go build ./... ＋ go vet ./...）"
    fi
  else
    # ⚠️ **拉不到镜像 ⇒ 跳过**（离线机器的常见情况）⇒ 环境问题不许变成假红。
    if grep -Eq 'Unable to find image|pull access denied|manifest unknown|net/http|TLS handshake timeout|i/o timeout|no such host|connection reset|network is unreachable|dial tcp' /tmp/gobuild.out; then
      skip "Go 构建/vet 跳过（本机拉不到 golang 镜像 ⇒ 这次没检查成）"
    else
      fail "Go 构建/vet 闸门（docker 执行失败）"
      head -10 /tmp/gobuild.out | sed 's/^/    /'
    fi
  fi
else
  skip "Go 构建/vet 闸门跳过（本机无 docker）"
fi

echo "══ 结果：$PASS 过 / $FAIL 败$( [ "$SKIPPED" -gt 0 ] && echo " / $SKIPPED 跳过") ══"
[ "$FAIL" -eq 0 ]
