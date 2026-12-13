#!/usr/bin/env bash
# Hermes 链路闸门 —— **服务端 ↔ MCP ↔ 推送脚本** 之间的契约。
#
# ## 为什么单独一个脚本（而不是塞进 client-gates.sh）
#
# · client-gates.sh 管的是**界面文案与几何**（App 侧）；
# · 这条链路的三个端分别是**服务端 / MCP / 推送脚本**（**没有 App**）——
#   塞进 App 的闸门里既不搭，也会和并行的「UI交互迭代」会话抢同一个文件。
#
# ## 十三道闸门
#
#   1. **简报的文案只有服务端一份** ＋ 正文**必带窗口边界**
#      （同一句话写两遍 ⇒ 迟早漂：v0.76.0「完成后是这样」、v0.78.0「充电完成」）
#   2. **MCP 读的服务端键必须在服务端结构体里存在**
#      （防 v0.72.0 同款「工具能调通、返回 JSON，但全是 null」）
#   3. **推送脚本的简报必须节流**
#      （同一槽位不重复推 —— 告警风暴同款，v0.77.0 实测一轮推了 97 次）
#   4. **简报的能耗段与充电段共用同一窗口 / 同一聚合**
#      （一个简报里两个窗口 ⇒ 用户对不上账）
#   5. **简报的电池段与 /battery 同一份 SOH、趋势借同一窗口**
#      （两处各算一次 SOH ⇒ 飞书与 App 报不同的数）
#   6. **能耗/续航口径：客户端与服务端两份实现逐条一致**
#      （分档边界 + 样本过滤各写一遍，只靠注释维持 ⇒ 迟早漂）
#   7. **真实可达续航的常量：客户端与服务端逐条一致**
#      （分档边界 + 样本过滤各写一遍，只靠注释维持 ⇒ 迟早漂）
#   8. **简报的续航段必须复用端点那份算法（同一个数）**
#      （简报自己算一份 ⇒ 飞书里说 171 公里而 App 上是 165 ⇒ 用户以为数据在骗人；
#        且这一段是**当前值** ⇒ 文案必须写「当前」，不许暗示方向）
#   9. **「够不够到」的两端参数契约**（to_km）
#      （「还有 X 公里，够吗」必须由服务端判；MCP 只透传，不许自己减）
#   10. **契约自检函数必须都被调用**（定义 ≠ 生效）
#      （自检没跑 ⇒ 「0 项不合规」是假绿）
#   11. **App 能看到的，Hermes 也要能取**（能力对账）
#      （App 独有的端点要么给 MCP 补工具，要么在例外清单里写清理由）
#   13. **保养 / 轮胎提醒的判定与文案只在服务端一份**
#      （基准原先只在手机本地 ⇒ 飞书问不出「我轮胎还能跑多少」；
#        客户端那份只是**兜底**，两侧阈值必须一致）
#   14. **电池健康度的「测量时刻口径」只在服务端一份**
#      （「现在还能装 X 度」来自**最近一次充电**，不说何时测的 = 把旧值当现在讲）
#  10. **契约自检必须真的在跑**（定义了函数 ≠ 生效）
#      （注册条件写错 ⇒ 那条自检一次都没跑，而自检照样报「0 项不合规」⇒ 假绿）


#
# 用法：bash scripts/hermes-gates.sh      （在仓库根）
set -uo pipefail
cd "$(dirname "$0")/.."

PASS=0; FAIL=0
ok()   { PASS=$((PASS+1)); echo "  ✓ $1"; }
fail() { FAIL=$((FAIL+1)); echo "  ✗ $1"; }

PY=$(command -v python || command -v python3 || true)
export PYTHONIOENCODING=utf-8
if [ -z "$PY" ]; then
  echo "  ✗ 找不到 python，跳过 Hermes 闸门"
  exit 1
fi

echo "══ Hermes 链路闸门 ══"

# ── 闸门 1：简报文案只留一处 + 正文必带窗口边界 ──────────────────
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

GO  = pathlib.Path('api/charge_brief.go')
PS  = pathlib.Path('scripts/watch-car.ps1')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
for p in (GO, PS, MCP):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)

go  = GO.read_text(encoding='utf-8', errors='replace')
ps  = PS.read_text(encoding='utf-8', errors='replace')
mcp = MCP.read_text(encoding='utf-8', errors='replace')

problems = []


def strip_py_code(src):
    """去掉 docstring 与 # 注释行 —— 剩下的才是**会执行的**代码。

    ⚠️ 为什么必须剥掉：工具的 description 里本来就要写「充电简报」这几个字
    （那是给人看的说明，不是文案来源）⇒ 不剥必然假红。
    """
    src = re.sub(r'"""[\s\S]*?"""', '', src)
    src = re.sub(r"'''[\s\S]*?'''", '', src)
    return "\n".join(ln for ln in src.split("\n") if not ln.lstrip().startswith('#'))


def strip_ps_code(src):
    """去掉 # 注释行（PowerShell 的注释）。"""
    return "\n".join(ln for ln in src.split("\n") if not ln.lstrip().startswith('#'))


# ① 服务端必须真的渲染简报，且正文里带窗口两端 + 上次充满。
m = re.search(r'func\s+renderChargeBrief\s*\(', go)
if not m:
    problems.append('api/charge_brief.go 里找不到 renderChargeBrief（简报渲染器改名了？）')
else:
    i = go.find('\n}', m.end())
    body = go[m.end():i] if i > 0 else go[m.end():]
    # ⚠️ **关联检查**：窗口起点与终点必须**都**出现 ——
    #    只查「有没有出现过 WindowStart」会放过「只写了起点」的半截实现。
    for name, why in (('WindowStart', '窗口起点'), ('WindowEnd', '窗口终点'), ('LastFull', '上次充满')):
        if not re.search(name, body):
            problems.append('简报正文里没有%s ⇒ 用户没法核对「说的是哪段时间」' % why)

# ② 推送脚本：标题与正文**必须来自服务端响应**，且不许自己写简报文案。
ps_code = strip_ps_code(ps)
if 'charge_brief' not in ps_code:
    problems.append('watch-car.ps1 没有调用 charge_brief 端点 ⇒ 简报不是从服务端来的')
if not re.search(r"Get-Prop\s+\$brief\s+'title'", ps_code):
    problems.append('watch-car.ps1 没有从服务端响应里取 title ⇒ 标题可能自己写的')
if not re.search(r"Get-Prop\s+\$brief\s+'body'", ps_code):
    problems.append('watch-car.ps1 没有从服务端响应里取 body ⇒ 正文可能自己写的')
# ⚠️ 判据用**服务端独有的措辞标记**，不用「充电简报」这个词 ——
#    脚本的**日志**与 MCP 的**报错**里本来就会出现这几个字
#    （那是给人看的说明，不是简报文案）⇒ 用这个词会假红（第一版就这么翻车了）。
for marker, why in (('📊', '标题图标'), ('· 充入', '正文里的充入那一行'), ('（快充）', '直流那行的措辞')):
    if marker in ps_code:
        problems.append('watch-car.ps1 的可执行代码里出现了服务端简报的%s（%r）⇒ 文案必须只有服务端一份'
                        % (why, marker))

# ③ MCP：同样只转述。
mcp_code = strip_py_code(mcp)
if not re.search(r'\.get\("title"\)', mcp_code):
    problems.append('MCP 没有读服务端的 title ⇒ 简报标题可能自己写的')
if not re.search(r'\.get\("body"\)', mcp_code):
    problems.append('MCP 没有读服务端的 body ⇒ 简报正文可能自己写的')
# ⚠️ 同上：判据是**服务端独有的措辞标记**，不是「充电简报」这个词
#    （MCP 的报错文案「取不到充电简报」里就有它 ⇒ 用这个词必然假红）。
for marker, why in (('📊', '标题图标'), ('· 充入', '正文里的充入那一行'), ('（快充）', '直流那行的措辞')):
    if marker in mcp_code:
        problems.append('MCP 的可执行代码里出现了服务端简报的%s（%r）⇒ 文案必须只有服务端一份'
                        % (why, marker))

if problems:
    print('简报的文案/边界契约破了 %d 处 ——' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 文案与判定只在服务端一处；客户端只转述 title / body；正文必须带窗口边界')
    sys.exit(1)

print('简报：服务端渲染 + 客户端只转述 + 正文带窗口边界 ✔')
PYEOF
if [ $? -eq 0 ]; then ok "简报文案只留一处（且带窗口边界）"; else fail "简报的文案/边界契约"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 2：MCP 简报工具读的**服务端键**必须在服务端结构体里存在 ──────
#
# ⚠️ **精确键名比对**（不能用子串！）：
#    把「title」改成「title_removed」时子串照样命中 ⇒ 假绿。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

MCP    = pathlib.Path('mcp/teslamate_mcp.py')
MODELS = pathlib.Path('api/models.go')
for p in (MCP, MODELS):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)

mcp = MCP.read_text(encoding='utf-8', errors='replace')
models = MODELS.read_text(encoding='utf-8', errors='replace')


def go_struct_tags(src, name):
    m = re.search(r'type\s+' + name + r'\s+struct\s*\{(.*?)\n\}', src, re.S)
    if not m:
        return None
    # ⚠️ 只取**键名**：标签里可能带 ",omitempty" ⇒ 把选项吃进键会误报「键不存在」。
    return set(re.findall(r'json:"([^",]+)"', m.group(1)))


server_tags = set()
for name in ('ChargeBrief', 'ChargeBriefEnergy', 'ChargeBriefBattery', 'ChargeBriefRange', 'ChargeStatsRange', 'ChargeStatsLastFull'):
    t = go_struct_tags(models, name)
    if t is None:
        print('服务端找不到 type %s（api/models.go）' % name)
        sys.exit(1)
    server_tags |= t

# 取工具函数体：**先跳参数表**（默认参数里有 = {} 的坑），再取到下一个 @mcp.tool()。
m = re.search(r'def\s+teslamate_charge_brief\s*\(', mcp)
if not m:
    print('MCP 里找不到 teslamate_charge_brief（mcp/teslamate_mcp.py）')
    sys.exit(1)
i = m.end() - 1
depth = 0
while i < len(mcp):
    c = mcp[i]
    if c == '(':
        depth += 1
    elif c == ')':
        depth -= 1
        if depth == 0:
            break
    i += 1
colon = mcp.find(':', i)
rest = mcp[colon + 1:] if colon >= 0 else ''
# ⚠️ **v0.166.0 修正**：原来找的是 '\n@mcp.tool()'（**无参形式**）。
# 这一轮给工具加了注解 ⇒ 装饰器变成 '@mcp.tool(annotations=RO)'
# ⇒ 那个字符串**再也匹配不到** ⇒ body 一直取到文件末尾
# ⇒ 把**后面所有工具的键**都算进来 ⇒ 闸门假红（实测报了几百个不存在的键）。
# ⇒ 改成匹配「装饰器行」本身（**不限定有没有参数**）⇒ 两种写法都盖住。
_nxt = re.search(r'\n@mcp\.tool\s*\(', rest)
body = rest[:_nxt.start()] if _nxt else rest

read_keys = set(re.findall(r'\.get\("([^"]+)"\)', body))
missing = sorted(k for k in read_keys if k not in server_tags)
if missing:
    print('MCP 简报工具读了服务端的 %s，但服务端结构体里没有这些键 ⇒ 工具会静默返回 null'
          % '、'.join(missing))
    sys.exit(1)

# 返回里必须带：标题 / 正文 / 窗口两端（精确键名比对）。
om = re.search(r'\n    out\s*=\s*\{(.*?)\n    \}', body, re.S)
if not om:
    print('取不到 teslamate_charge_brief 的 out 字典 ⇒ 这道闸门要跟着改')
    sys.exit(1)
out_keys = set(re.findall(r'"([^"]+)"\s*:', om.group(1)))
for k in ('标题', '正文', '窗口起点', '窗口终点'):
    if k not in out_keys:
        print('MCP 简报的返回里没有「%s」' % k)
        sys.exit(1)

print('MCP 简报工具读的 %d 个服务端键都在结构体里，返回带标题/正文/窗口两端 ✔' % len(read_keys))
PYEOF
if [ $? -eq 0 ]; then ok "MCP 简报工具与服务端的键名对得上"; else fail "MCP 简报工具的键名契约"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 3：推送脚本的简报必须**节流** ──────────────────────────
#
# ⚠️ 这道闸门守的是**告警风暴**（v0.77.0 的洞 ①：旧版越过阈值后每一轮都推，
#    实测一轮推了 97 次 ⇒ 用户直接把通知静音了）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

PS = pathlib.Path('scripts/watch-car.ps1')
if not PS.exists():
    print('找不到 scripts/watch-car.ps1')
    sys.exit(1)
ps = PS.read_text(encoding='utf-8', errors='replace')
problems = []

# 节流三件套：读（状态文件里上次的槽位）/ 比（与本槽位比）/ 写（推成功后记下）。
if 'last_brief_slot' not in ps:
    problems.append('watch-car.ps1 没有 last_brief_slot ⇒ 每 5 分钟都会重推一遍')
if not re.search(r'ne\s+\$slotInfo\.Slot', ps):
    problems.append('watch-car.ps1 没有把「本槽位」与「上次的槽位」比较 ⇒ 没有节流')

saves = [m.start() for m in re.finditer(r'Save-State\s+@\s*\{\s*last_brief_slot', ps)]
i_push = ps.find('if ($pushed)')
if i_push < 0:
    problems.append('watch-car.ps1 里找不到推送成功判断（if ($pushed)）⇒ 失败与成功分不开')
elif not saves:
    problems.append('watch-car.ps1 推完没有记下槽位 ⇒ 下一轮还会再推一遍')
elif not any(s > i_push for s in saves):
    problems.append('watch-car.ps1 在推送成功之前就记了槽位 ⇒ 推送失败会被当成「已告知」（用户永远收不到）')

# ⚠️ **没数据 ⇒ 不推但记槽位**：那一行也必须在（否则每 5 分钟重试一次）。
if '窗口内没有充电记录' not in ps:
    problems.append('watch-car.ps1 没有「窗口内没有充电记录 ⇒ 不推送」的分支')

if problems:
    print('简报节流契约破了 %d 处 ——' % len(problems))
    for pr in problems:
        print('   ', pr)
    sys.exit(1)

print('推送脚本的简报带槽位节流 ✔（读 / 比 / 写三件套齐，且失败不记槽位）')
PYEOF
if [ $? -eq 0 ]; then ok "推送脚本的简报带槽位节流"; else fail "简报的节流契约"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 24：简报的**能耗段不许自己算窗口**（必须借充电段的区间）──────
#
# ⚠️ **v0.115.1**
#
# 简报现在同时讲**充电**与**能耗**。若两边各算一次窗口
# ⇒ 同一段话里两个口径（「充电是近 30 天、能耗是自然月」）
# ⇒ **用户对不上账**（ADR #38：一个事实只能有一个说法）。
#
# ⇒ 规矩：窗口**只能**在 `api/charge_stats.go` 里算一次
# （`dayWindowStart` / `monthStart`），简报**从区间借**；
# 聚合也只能用**用量页那个函数**（`statsBucketsForWindow`）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

BRIEF = pathlib.Path('api/charge_brief.go')
STATS = pathlib.Path('api/charge_stats.go')
for p in (BRIEF, STATS):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)

brief = BRIEF.read_text(encoding='utf-8', errors='replace')
stats = STATS.read_text(encoding='utf-8', errors='replace')
problems = []

# ⚠️ **先剥掉 Go 的行注释**再查关键字 ——
#    否则「注释里也写了 target.WindowStart」就会让闸门以为代码里还在用
#    ⇒ 探针把代码改坏时闸门照样绿（**假绿**）。
#    （本文件里没有带 "://" 的字符串，所以按行剥注释是安全的。）
brief_code = re.sub(r'(?m)//.*$', '', brief)
stats_code = re.sub(r'(?m)//.*$', '', stats)

# ① 简报里不许出现窗口计算函数（那两处只该在 charge_stats.go 里）。
for fn in ('dayWindowStart(', 'monthStart('):
    if fn in brief_code:
        problems.append('api/charge_brief.go 里出现了 %s ⇒ 简报自己算了一次窗口'
                        '（应当从充电区间借，否则同一段话里两个口径）' % fn)

# ② 简报必须**从区间借**窗口（查的是**代码**，不是注释）。
if 'target.WindowStart' not in brief_code:
    problems.append('api/charge_brief.go 没有用 target.WindowStart ⇒ 能耗段没有借用充电段的窗口')

# ③ 聚合必须走**用量页那个函数**（不许写第二份）。
if 'statsBucketsForWindow(' not in brief_code:
    problems.append('api/charge_brief.go 没有调 statsBucketsForWindow ⇒ 能耗段另算了一份聚合')

# ④ 窗口定义**确实**在 charge_stats.go 里（否则上面三条就都成了空检查）。
if 'dayWindowStart(' not in stats_code or 'monthStart(' not in stats_code:
    problems.append('api/charge_stats.go 里找不到 dayWindowStart / monthStart ⇒ 窗口定义搬家了？')

if problems:
    print('简报的能耗/窗口契约破了 %d 处 ——' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 窗口只在 charge_stats.go 算一次；简报从区间借；聚合走 statsBucketsForWindow')
    sys.exit(1)

print('简报的能耗段：窗口借自充电区间、聚合走用量页同一个函数 ✔')
PYEOF
if [ $? -eq 0 ]; then ok "简报能耗段与充电段共用同一窗口/同一聚合"; else fail "简报的能耗/窗口契约"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 25：简报的**电池段**不许自己算 SOH、不许自己算窗口 ───────
#
# ⚠️ **v0.116.0 补记**
#
# 简报现在还讲**电池健康**，而电池健康有两个坑：
#
#  ① **SOH% 必须走同一份计算**（computeBatteryHealth）
#     —— 不许在简报里另算一套（否则飞书里说 83%，App 上却是 78%）。
#  ② **「当前 SOH%」是窗口无关的**，「窗口内趋势」才是窗口相关的
#     ⇒ 趋势必须**借**充电段的窗口，不许自己再算一个。
#  ③ 趋势只取**严格档**（真的充到 100%）的点 —— 90~98% 的点外推会偏高 0.56%。
#  ④ 文案必须写「当前」 ⇒ 否则窗口无关的数被说成了窗口内的数。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

BRIEF = pathlib.Path('api/charge_brief.go')
if not BRIEF.exists():
    print('找不到 %s —— 这道闸门要跟着改' % BRIEF)
    sys.exit(1)

brief = BRIEF.read_text(encoding='utf-8', errors='replace')

# ⚠️ **先剥掉 Go 的行注释**再查关键字 ——
#    否则「注释里也写了 computeBatteryHealth」就会让闸门以为代码里还在用
#    ⇒ 探针把代码改坏时闸门照样绿（**假绿**）。
brief_code = re.sub(r'(?m)//.*$', '', brief)
problems = []

# ① SOH 必须来自 computeBatteryHealth（不许在简报里另算一套）。
if 'computeBatteryHealth(' not in brief_code:
    problems.append('api/charge_brief.go 没有调 computeBatteryHealth ⇒ 简报的 SOH 是另算的一套')

# ② 电池趋势必须**借**充电段的窗口（起点 + 终点都要）。
#    ⚠️ 匹配的是**调用处**：定义处的参数是 h *BatteryHealth，不会命中。
#    ⚠️ 「全部历史」那一档**故意**传 nil（那一档没有窗口）⇒
#       判据是「**至少有一个**调用借了窗口」，不是「每个调用都借」。
calls = re.findall(r'chargeBriefBatteryFromHealth\(health([^)]*)\)', brief_code)
if not calls:
    problems.append('api/charge_brief.go 里找不到 chargeBriefBatteryFromHealth 的调用 ⇒ 电池段是怎么算的？')
elif not any('target.WindowStart' in a and 'target.WindowEnd' in a for a in calls):
    problems.append('电池趋势段没有借充电段的窗口（要 target.WindowStart + target.WindowEnd）⇒ 同一段话里两个窗口')

# ③ 严格档判据 + 不许在这里另算 SOH。
m = re.search(r'func\s+chargeBriefBatteryFromHealth\s*\([^)]*\)\s*\*ChargeBriefBattery\s*\{(.*?)\n\}', brief_code, re.S)
if not m:
    problems.append('取不到 chargeBriefBatteryFromHealth 的函数体 ⇒ 这道闸门要跟着改')
else:
    fn = m.group(1)
    if 'EndSoc' not in fn or '100' not in fn:
        problems.append('电池趋势段没有「严格档」判据（EndSoc / 100）⇒ 混进了没充满的点')
    if 'NominalCapacityKwh' in fn:
        problems.append('chargeBriefBatteryFromHealth 里出现了 NominalCapacityKwh ⇒ 它在另算 SOH（口径要只有一处）')

# ④ 文案必须写「当前」（窗口无关的数不许被说成窗口内的）。
if '当前' not in brief_code:
    problems.append('简报里没有「当前」二字 ⇒ 窗口无关的 SOH 会被说成窗口内的数')

# ⑤ 电池段**不许用箭头**：箭头 = 趋势符号，而我们**没下趋势结论**
#    （严格档离散度 MAD/中位数 ≈ 0.59% ⇒ 窗口内首末差可能只是测量噪声）
#    ⇒ 正文只报**范围**（min ~ max）。
m3 = re.search(r'func\s+renderBatteryBriefLine\s*\([^)]*\)\s*string\s*\{(.*?)\n\}', brief_code, re.S)
if not m3:
    problems.append('取不到 renderBatteryBriefLine 的函数体 ⇒ 这道闸门要跟着改')
else:
    if '→' in m3.group(1):
        problems.append('电池段里用了箭头（→）⇒ 那会被读成「电池变好了/变差了」，而我们没下这个结论')

if problems:
    print('简报的电池段契约破了 %d 处 ——' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ SOH 走 computeBatteryHealth；趋势借充电段的窗口；只用严格档；文案写明「当前」')
    sys.exit(1)

print('简报的电池段：SOH 同一份计算 + 趋势借同一窗口 + 严格档 + 写明「当前」 ✔')
PYEOF
if [ $? -eq 0 ]; then ok "简报电池段与 /battery 同一份 SOH、趋势借同一窗口"; else fail "简报的电池段契约"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 6（v0.183.0 重写：原 6 + 7 合并）：能耗口径**只在服务端一份** ──
#
# ⚠️ **为什么重写**（v0.183.0）：原来这道闸门比的是「客户端的 ConsumptionModel.kt ↔
#   服务端 climb_calib.go」—— 因为那时候判定在**两个地方各写了一遍**。
#   ⚠️ **v0.183.0 判定搬到服务端了**（api/consumption_model.go ＋ GET /consumption_model）
#   ⇒ 客户端那份**已删** ⇒ 「两份逐条一致」这件事本身**不再成立**
#   ⇒ 旧判据必然报红（「客户端取不到 EDGES」）⇒ **判据要跟着搬家**。
#
# ⇒ 现在的判据（三条）：
#   ① **客户端不许再有算法副本**（EDGES / usable 过滤 / residuals）—— 一份判定只许有一处；
#   ② **服务端两份拟合的样本筛选必须逐字一致**（模型端点 ↔ 爬升系数拟合）
#      ⇒ 同一批样本 ⇒ 同一批行程；
#   ③ **服务端两份拟合的阈值与分桶边界必须一致**（4 / 100 / 10 / 2 ＋ 0/60/90/110/130）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

KT   = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/ConsumptionModel.kt')
GOM  = pathlib.Path('api/consumption_model.go')
GOQ  = pathlib.Path('api/queries.go')
GOR  = pathlib.Path('api/range_estimate.go')


def load(p):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)
    return p.read_text(encoding='utf-8')


def strip_comments(t):
    t = re.sub(r'(?s)/\*.*?\*/', '', t)
    t = re.sub(r'(?m)//.*$', '', t)
    return t


kt = strip_comments(load(KT))
gom = strip_comments(load(GOM))
goq = strip_comments(load(GOQ))
gor = strip_comments(load(GOR))

problems = []
ok_lines = []

# ① 客户端不许再有算法副本。
for token, why in (('EDGES', '车速分档边界'),
                   ('val usable', '可用样本过滤'),
                   ('residuals', '残差 P90 的样本体')):
    if token in kt:
        problems.append('客户端 ConsumptionModel.kt 里还有 %s（%s）⇒ 判定搬回客户端了一份' % (token, why))

# ② 服务端两份拟合的样本筛选必须逐字一致。
def where_of(sql):
    i = sql.find('WHERE d.car_id')
    if i < 0:
        return None
    return ' '.join(sql[i:].split())


m1 = re.search(r'const\s+sqlConsumptionModelRows\s*=\s*`(.*?)`', gom, re.S)
m2 = re.search(r'const\s+sqlClimbCalib\s*=\s*`(.*?)`', goq, re.S)
if not m1:
    problems.append('服务端取不到 sqlConsumptionModelRows（consumption_model.go）⇒ 规则搬走了？')
if not m2:
    problems.append('服务端取不到 sqlClimbCalib（queries.go）⇒ 规则搬走了？')
if m1 and m2:
    w1 = where_of(m1.group(1))
    w2 = where_of(m2.group(1))
    if w1 is None or w2 is None:
        problems.append('两份 SQL 的 WHERE 子句解析不出来 ⇒ 这道闸门要跟着改')
    elif w1 != w2:
        problems.append('两份拟合的样本筛选不一致：\n     模型 %s\n     爬升 %s' % (w1, w2))
    else:
        ok_lines.append('两份拟合的样本筛选逐字一致')

# ③ 阈值与分桶边界必须一致（模型端点 ↔ 真实可达续航）。
PAIRS = [
    ('可用样本门槛', r'consumptionMinUsableSamples\s*=\s*([0-9]+)', r'rangeMinUsableSamples\s*=\s*([0-9]+)'),
    ('每档样本门槛', r'consumptionMinBucketSamples\s*=\s*([0-9]+)', r'rangeBucketMinSamples\s*=\s*([0-9]+)'),
    ('残差样本的最短里程', r'consumptionMinResidualKm\s*=\s*([0-9.]+)', r'rangeResidualMinKm\s*=\s*([0-9.]+)'),
    ('残差样本条数门槛', r'consumptionMinResidualSamples\s*=\s*([0-9]+)', r'rangeResidualMinSamples\s*=\s*([0-9]+)'),
]


def one(pat, text):
    m = re.search(pat, text)
    return m.group(1) if m else None


for label, mpat, rpat in PAIRS:
    mv = one(mpat, gom)
    rv = one(rpat, gor)
    if mv is None or rv is None:
        problems.append('%s：取不到（服务端两份的写法变了？）' % label)
        continue
    if mv != rv:
        problems.append('%s 不一致：模型 %s ↔ 真实可达续航 %s' % (label, mv, rv))
    else:
        ok_lines.append('%s = %s' % (label, mv))

# 分桶边界（两边都是 Go 的 []int{…}，末档 0 = 开区间）。
def edges_of(t, var):
    m = re.search(var + r'\s*=\s*\[\]int\{([^}]*)\}', t)
    if not m:
        return None
    return [x.strip() for x in m.group(1).split(',') if x.strip()]


a = edges_of(gom, 'consumptionBucketEdges')
b = edges_of(gor, 'rangeSpeedEdges')
if a is None or b is None:
    problems.append('分桶边界取不到（服务端写法变了？）')
elif a != b:
    problems.append('分桶边界不一致：模型 %s ↔ 真实可达续航 %s' % ('/'.join(a), '/'.join(b)))
else:
    ok_lines.append('分桶边界 %s（两份一致）' % '/'.join(a))

if problems:
    print('能耗口径不在服务端一份 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 判定只许在 api/consumption_model.go；客户端只透传（ADR #38）')
    sys.exit(1)

for l in ok_lines:
    print('   ✓ %s' % l)
PYEOF
if [ $? -eq 0 ]; then ok "能耗口径只在服务端一份（服务端两份逐条一致 ＋ 客户端无副本）"; else fail "能耗口径的两份实现漂了"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 8：简报的续航段必须复用端点那份算法（同一个数）────────────
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

GO = pathlib.Path('api/charge_brief.go')
if not GO.exists():
    print('找不到 %s —— 这道闸门要跟着改' % GO)
    sys.exit(1)

go = GO.read_text(encoding='utf-8', errors='replace')
problems = []

# ① 简报**必须**复用 computeRangeEstimate（与 /range_estimate、App 首屏同一个数）
n = go.count('computeRangeEstimate(')
if n != 1:
    problems.append('api/charge_brief.go 里 computeRangeEstimate( 出现 %d 次（应为 1）—— 简报必须复用端点那份算法' % n)

# ② 简报**不许**自己建模型（建模型是端点那份的活）
if 'buildRangeModel(' in go:
    problems.append('api/charge_brief.go 里出现了 buildRangeModel( —— 简报不许自己建模型')

# ③ 续航段的文案：必须有「当前」，不许有箭头
if 'func renderRangeBriefLine' not in go:
    problems.append('api/charge_brief.go 里没有 renderRangeBriefLine —— 续航段的文案要有唯一一份')
else:
    body = go.split('func renderRangeBriefLine', 1)[1].split(chr(10) + 'func ', 1)[0]
    if '当前' not in body:
        problems.append('续航段的文案里没有「当前」二字 ⇒ 窗口无关的当前值会被读成窗口内的量')
    if '→' in body:
        problems.append('续航段的文案里出现了箭头「→」⇒ 那是趋势符号，而我们没下这个结论')

# ④ **接线**：这一段必须真的出现在**正文**与**响应**里
#
# ⚠️ v0.121.0 的教训：上一版只把段喂给渲染器，
#   · 响应字面量 writeJSON(w, &ChargeBrief{...}) 里**没有 Range 字段** ⇒ JSON 里是 null
#     （MCP 读 data["range"] 只能拿到空 ⇒ **静默退化**：用户看不到，也没人报错）；
#   · 正文里**只在「没有充电记录」那个分支**渲染 ⇒ 正常窗口的正文里根本没有这一段。
# ⇒ 下面两条判据就是为了抓住这两半接线。
if 'appendRangeBriefLines(' not in go:
    problems.append('api/charge_brief.go 里没有 appendRangeBriefLines( ⇒ 续航段的接线要跟着改')
else:
    n = go.count('appendRangeBriefLines(lines, seg)')
    if n != 2:
        problems.append('appendRangeBriefLines 只被调用 %d 次（应为 2：两个分支都要渲染）—— 只接一个分支 ⇒ 正常窗口的正文里没有续航段' % n)

wm = go.find('writeJSON(w, &ChargeBrief{')
if wm < 0:
    problems.append('api/charge_brief.go 里找不到 writeJSON(w, &ChargeBrief{...}) ⇒ 这道闸门要跟着改')
else:
    lit = go[wm:wm + 800]
    for field in ('Range:', 'RangeNote:'):
        # ⚠️ 必须**词边界**：'ChargeStatsRange:' 里也含 'Range:' ⇒ 不设边界会假绿
        if not re.search(r'(?<![A-Za-z])' + field, lit):
            problems.append('ChargeBrief 的响应字面量里没有 %s ⇒ JSON 里是 null，MCP 读到空（静默退化）' % field)

if problems:
    print('简报的续航段没复用端点那份算法 %d 处 ——' % len(problems))
    for pr in problems:
        print('   ', pr)
    sys.exit(1)
print('简报的续航段：复用 /range_estimate 的数 + 标明「当前」✔')
PYEOF
if [ $? -eq 0 ]; then ok "简报的续航段复用端点那份算法（同一个数）"; else fail "简报的续航段没复用端点那份算法"; cat "$TMP"; fi
rm -f "$TMP"
# ── 闸门 9：「够不够到」的两端参数契约 ───────────────────────────
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, sys

GO = pathlib.Path('api/range_estimate_http.go')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
for p in (GO, MCP):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)
go = GO.read_text(encoding='utf-8', errors='replace')
mcp = MCP.read_text(encoding='utf-8', errors='replace')
problems = []

# ① 服务端必须接受 to_km（否则飞书问「还有多远」没人判）
if 'to_km' not in go:
    problems.append('服务端的续航端点不接受 to_km ⇒ 「还有 X 公里够吗」没人判')
# ② MCP 必须有 to_km 参数
if 'to_km' not in mcp:
    problems.append('MCP 的续航工具没有 to_km ⇒ 判定到不了模型手上')
# ③ MCP 必须**读**服务端的判定，而不是自己减
if 'reach_ok' not in mcp:
    problems.append('MCP 没有读 reach_ok ⇒ 说明它在别处自己判「够不够到」')
# ④ 契约自检必须**被调用**（定义了函数 ≠ 生效 —— 「绿灯 ≠ 检查到东西」）
CHK = pathlib.Path('mcp/check_tool_fields.py')
chk = CHK.read_text(encoding='utf-8', errors='replace') if CHK.exists() else ''
if 'reach_bad = check_range_reach_contract()' not in chk:
    problems.append('契约自检 check_range_reach_contract 没被调用 ⇒ 那条契约等于没写')

if problems:
    print('「够不够到」的参数契约断了 %d 处 ——' % len(problems))
    for pr in problems:
        print('   ', pr)
    sys.exit(1)
print('「够不够到」：服务端与 MCP 两端都认 to_km，判定只在服务端 ✔')
PYEOF
if [ $? -eq 0 ]; then ok "「够不够到」：to_km 两端都认（判定只在服务端）"; else fail "「够不够到」的参数契约断了"; cat "$TMP"; fi
rm -f "$TMP"



# ── 闸门 10：契约自检**必须真的在跑**（定义了函数 ≠ 生效）────────────────────
#
# ⚠️ **v0.121.0（并行会话踩到的坑）**：它加了一条契约自检函数，
#   但 runner 里的**注册条件写错**（被另一条检查的名字误命中）
#   ⇒ 那条自检**一次都没跑**，而自检依然报「0 项不合规」
#   ⇒ 「MCP 字段自检 0 项不合规」这句话**本身**可能是假绿。
#
# ⇒ 这道闸门是**通用**的（不针对某一条）：
#   「mcp/check_tool_fields.py 里每个 check_* 函数都必须
#     ① 在 main() 里被调用；② 其结果被并进 bad（否则跑了也不改退出码）」。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

F = pathlib.Path('mcp/check_tool_fields.py')
if not F.exists():
    print('找不到 %s —— 这道闸门要跟着改' % F)
    sys.exit(1)

src = F.read_text(encoding='utf-8', errors='replace')
if 'def main(' not in src:
    print('mcp/check_tool_fields.py 里找不到 main() ⇒ 这道闸门要跟着改')
    sys.exit(1)
main = src.split('def main(', 1)[1]

defs = re.findall(r'^def\s+(check_[A-Za-z0-9_]+)\s*\(', src, re.M)
if not defs:
    print('mcp/check_tool_fields.py 里一个 check_* 函数都没有 ⇒ 这道闸门要跟着改')
    sys.exit(1)

problems = []
for name in defs:
    m = re.search(r'(\w+)\s*=\s*' + name + r'\s*\(', main)
    if not m:
        problems.append('契约自检 %s() 从没在 main() 里被调用 ⇒ 它一次都没跑过' % name)
        continue
    var = m.group(1)
    if not re.search(r'bad\.extend\(\s*' + var + r'\s*\)', main):
        problems.append('契约自检 %s() 的结果（%s）没有并进 bad ⇒ 就算它报了错，退出码仍是 0（假绿）' % (name, var))

if problems:
    print('契约自检形同虚设 %d 处 ——' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 每个 check_* 都要在 main() 里被调用，且结果并进 bad')
    sys.exit(1)

print('%d 个契约自检全部在 runner 里被调用，且结果并进 bad' % len(defs))
PYEOF
if [ $? -eq 0 ]; then ok "契约自检真的在跑（不是形同虚设）"; else fail "契约自检形同虚设（自检可能一次都没跑）"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 11：App 能看到的，Hermes 也要能取（能力对账）────────────────
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

KT = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/Api.kt')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
for p in (KT, MCP):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)

kt = KT.read_text(encoding='utf-8', errors='replace')
mcp = MCP.read_text(encoding='utf-8', errors='replace')


def norm(p):
    """端点归一化：抹掉查询串与变量段 ⇒ 只留**路径形状**。"""
    p = p.split('?')[0].rstrip('/')
    p = re.sub(r'\$\{?[A-Za-z_][A-Za-z0-9_]*\}?', '*', p)
    p = re.sub(r'\{[^}]*\}', '*', p)
    p = re.sub(r'%[a-z]', '*', p)
    # 尾部可能多出一个变量段（例：route_profile{q}）⇒ 两侧同规则去掉。
    p = p.rstrip('*')
    return p


def endpoints(text):
    """扫出文件里所有 **/api/v1/** 端点字面量（剥掉整行注释）。

    ⚠️ 为什么扫**全文件**而不是只扫 _get(...)：
    URL 常常先存进变量再拼查询串（例：url = f"/api/v1/cars/{CAR_ID}/range_estimate"）
    ⇒ 只扫调用点会**漏判成「Hermes 没有」** ⇒ 闸门假红（判据不精确）。
    """
    out = set()
    for line in text.split(chr(10)):
        s = line.strip()
        if s.startswith('#') or s.startswith('//'):
            continue
        for m in re.finditer(r'["\']([^"\']*/api/v1/[^"\']*)["\']', line):
            out.add(norm(m.group(1)))
    return out


app_eps = endpoints(kt)
mcp_eps = endpoints(mcp)

# 例外：App 专用 / 运维自检 / 图片 / 原始采样点 —— 每条**必须写理由**
EXCEPTIONS = {
    '/api/v1/cars': '单用户单车：Hermes 侧固定车号，车列表对模型没有意义',
    '/api/v1/app/latest': 'App 的更新自检，模型不需要',
    '/api/v1/app/staticmap': '地图图片（不是数据）；Hermes 侧给坐标与地点',
    '/api/v1/health': '运维自检，模型不需要',
    '/api/v1/feedback/*/image': 'App 上传截图；Hermes 侧不传图',
    '/api/v1/drives/*/track': '原始轨迹采样点（上百个）；Hermes 给可读结论（soc_profile / energy_profile）',
    # ⚠️ **v0.237.0（阶段④第 2 轮）登记**：告警阈值的读端点。
    #   App 设置页的「告警阈值」页现在读它（ADR #152）⇒ 触发了「App 能取、Hermes 取不到」这道闸门。
    #   ⇒ **读**：MCP 工具是**阶段④第 3 轮**的事（只透传阈值 ＋ 判定，不自己算）。
    #   ⇒ **写**（PUT / DELETE）：**故意不给模型** —— 阈值是**车主的策略**（多严），
    #      模型把「胎压下限」改错 ⇒ 告警全乱，而车主不会去核对飞书对话里的数字
    #      ⇒ 与「保养基准的写入口」同款理由。
    #   ⚠️ 这是**欠账登记**不是永久豁免 ⇒ 第 3 轮补上读的工具就必须撤（否则闸门是空壳）。
    '/api/v1/thresholds': '阶段④第 3 轮补 MCP 读工具（只透传）；写阈值**故意不给模型**（阈值是车主的策略，模型改错了没人核对）',
    # ⚠️ **v0.123.0 补**：保养 / 轮胎基准的**写**入口。
    # 这是**车主自己的线下行为**（换了机油、开了保养单）⇒ 由 App 的设置页填。
    # ⚠️ 不给模型写权限是故意的：模型把「上次保养时的里程」写错 ⇒ 提醒全乱，
    # 而车主不会去核对「飞书里那条对话」里的数字。
    '/api/v1/cars/*/maintenance/baseline': '写保养基准（车主的线下行为）⇒ 只给 App 设置页，不给模型写',
    # ✅ **v0.233.0（阶段③第 3 轮）撤掉**：'「这段时间充电花了多少钱」的充电成本账单端点
    #   已经有 MCP 工具（teslamate_charge_cost）⇒ 不再是例外。
    # ⚠️ 这是**欠账登记**不是永久豁免 ⇒ 补上工具就必须撤（否则闸门是空壳）。
    # ✅ **v0.230.0（阶段①第 3 轮）撤掉**：'「这段时间开得费不费电」的时段聚合端点
    #   已经有 MCP 工具（teslamate_energy_period）⇒ 不再是例外。
    #   ⚠️ 这是**欠账登记**不是永久豁免 ⇒ 补上工具就必须撤（否则闸门是空壳）。
}

missing = []
for ep in sorted(app_eps):
    if ep in mcp_eps:
        continue
    if ep in EXCEPTIONS:
        continue
    missing.append(ep)

if missing:
    print('App 能取、但 Hermes 侧没有对应入口的端点 %d 个 ——' % len(missing))
    for ep in missing:
        print('   ', ep)
    print('   ⇒ 使命 §2.1：App 能看到的，Hermes 也要能取')
    print('      （要么给 MCP 补一个工具，要么在 EXCEPTIONS 里写清理由）')
    sys.exit(1)
print('App ↔ Hermes 能力对账：%d 个端点全覆盖 ✔' % len(app_eps))
PYEOF
if [ $? -eq 0 ]; then ok "App 能看到的，Hermes 也能取（能力对账）"; else fail "App 能取、但 Hermes 取不到的端点"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 13：保养 / 轮胎提醒 —— 判定与文案**只在服务端一份** ────────────
#
# ⚠️ **v0.123.0**：保养基准原先只在手机本地 ⇒ 飞书问不出「我轮胎还能跑多少」
# ⇒ 基准与判定搬到了服务端（api/maintenance.go）。
#
# 这道闸门钉三件事：
#   ① **2000 公里那个阈值只在服务端有一份**
#      （客户端也有一份 —— 那是**兜底路径**；两侧必须一致，否则
#        App 说「快到了」而飞书说「还早」⇒ 用户以为两个渠道在打架）；
#   ② **MCP 只透传，不许自己算**（ADR #38：判定只在服务端做）；
#   ③ **App 不许自己判**（正常路径上必须读服务端结论）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

GO = pathlib.Path('api/maintenance.go')
KT = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/ui/Maintenance.kt')
MCP = pathlib.Path('mcp/teslamate_mcp.py')

for p in (GO, KT, MCP):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def strip_comments(src):
    src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    return re.sub(r'(?m)//.*$', '', src)


go = strip_comments(GO.read_text(encoding='utf-8', errors='replace'))
kt = strip_comments(KT.read_text(encoding='utf-8', errors='replace'))
mcp = MCP.read_text(encoding='utf-8', errors='replace')

problems = []

# ① 阈值：服务端有一个常量，客户端有一个常量，两边必须相等
m = re.search(r'maintenanceDueSoonKm\s*=\s*(\d+)', go)
if not m:
    problems.append('api/maintenance.go 里找不到 maintenanceDueSoonKm 常量 ⇒ 服务端的「快到了」阈值没有事实源')
else:
    go_val = int(m.group(1))
    # 客户端的阈值必须是一个**命名常量**（不是散在比较里的字面量）⇒
    # 这样两侧能逐条核对（散落的字面量只能靠正则猜 ⇒ 判据不精确）。
    km = re.search(r'MAINTENANCE_DUE_SOON_KM\s*(?::\s*Double)?\s*=\s*([\d.]+)', kt)
    if not km:
        problems.append('客户端找不到命名常量 MAINTENANCE_DUE_SOON_KM ⇒ 兜底路径的阈值没有事实源')
    else:
        kt_val = float(km.group(1))
        if abs(kt_val - go_val) > 0.001:
            problems.append('服务端的 maintenanceDueSoonKm = %d，客户端的 MAINTENANCE_DUE_SOON_KM = %s ⇒ 两侧阈值不一致'
                            % (go_val, kt_val))
    # 兜底路径必须真的用了那个常量（不许又散落一个字面量）
    if re.search(r'remainingKm\s*<=\s*[\d.]+f?\b', kt):
        problems.append('客户端的兜底路径里有一个**散落的阈值字面量** ⇒ 请用 MAINTENANCE_DUE_SOON_KM')

# ② MCP 不许自己算剩余公里（不许出现减法算 remaining）
mcp_tool = re.search(r'def teslamate_maintenance\s*\(.*?\n(?=\n\n|\Z)', mcp, re.S)
if not mcp_tool:
    problems.append('MCP 里找不到 teslamate_maintenance 工具')
else:
    body = mcp_tool.group(0)
    # 去掉注释后不许出现「a - b」这种自算（remaining_km / due_odo_km 相减）
    body_nc = re.sub(r'(?m)#.*$', '', body)
    if re.search(r'due_odo_km\s*-\s*', body_nc) or re.search(r'remaining_km\s*=\s*\S+\s*-', body_nc):
        problems.append('MCP 的保养工具里自己减出了剩余公里 ⇒ 判定跑到客户端了（ADR #38）')
    if 'remaining_km' not in body:
        problems.append('MCP 的保养工具没有透传服务端的 remaining_km ⇒ 它没读到服务端的判定')
    if 'text' not in body:
        problems.append('MCP 的保养工具没有透传服务端的中文原文 ⇒ 文案会有两份（ADR #41）')

# ③ App 的正常路径必须读服务端结论
if 'resolveMaintenanceItems' not in kt:
    problems.append('客户端找不到 resolveMaintenanceItems ⇒ App 没有走「服务端结论优先」那层')
if 'serverOverdue' not in kt or 'serverDueSoon' not in kt:
    problems.append('客户端的提醒模型没有服务端的判定标志 ⇒ App 仍在自己判超期 / 快到了')

if problems:
    print('保养 / 轮胎提醒的判定与文案没有收敛到服务端 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 判定与文案只在服务端一份（ADR #38 / #41）')
    print('      客户端那份只是**兜底**（服务器挂掉时用），两侧阈值必须一致')
    sys.exit(1)
print('保养 / 轮胎提醒：判定与文案只在服务端一份 ✔（客户端那份仅兜底，阈值一致）')
PYEOF
if [ $? -eq 0 ]; then ok "保养 / 轮胎提醒的判定与文案只在服务端一份"; else fail "保养 / 轮胎提醒的判定跑到了客户端"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 14：电池健康度的「测量时刻口径」只在服务端一份 ──────────────
#
# ⚠️ **v0.125.0**：「现在还能装 X 度」「当前 83.3%」这两个说法，
# 都没说**是哪一次充电测的** —— 而它其实来自**最近一次充到 90% 以上**的那场充电。
# ⇒ 停了一个多月时，那句话就在**把旧值当现在讲**（项目红线第 2 条）。
#
# 这道闸门钉四件事：
#   ① 服务端有 measurement 出口（时刻 + 口径文案）；
#   ② **新鲜期阈值只在服务端一份**（客户端不许自己判「旧不旧」）；
#   ③ App / MCP **只透传**服务端的短口径，**不许自己格式化日期**
#      （各端各拼一次 ⇒ 迟早漂：本项目吃过「60 分」抄第二份的亏）；
#   ④ **服务端文案不许被抄到客户端**（「数据偏旧」这种措辞只能服务端有）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

MODELS = pathlib.Path('api/models.go')
MEAS = pathlib.Path('api/battery_measurement.go')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
APIKT = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/Api.kt')
NOTEKT = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/ui/BatteryNote.kt')
KTDIR = pathlib.Path('app-android/app/src/main/java/com/teslamate/app')

for p in (MODELS, MEAS, MCP, APIKT, NOTEKT):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def strip_comments(src):
    src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    return re.sub(r'(?m)//.*$', '', src)


def literals(src):
    """逐行取字符串字面量（跳过行首注释行）。

    ⚠️ 先剥注释再提字面量 —— 否则**注释里**引用一句文案就会假红。
    """
    out = []
    for line in strip_comments(src).split(chr(10)):
        s = line.strip()
        if s.startswith('//') or s.startswith('*') or s.startswith('/*'):
            continue
        out.extend(re.findall(r'"((?:[^"\\]|\\.)*)"', line))
    return out


models = strip_comments(MODELS.read_text(encoding='utf-8', errors='replace'))
meas = strip_comments(MEAS.read_text(encoding='utf-8', errors='replace'))
mcp = strip_comments(MCP.read_text(encoding='utf-8', errors='replace'))
api_kt = strip_comments(APIKT.read_text(encoding='utf-8', errors='replace'))
note_raw = NOTEKT.read_text(encoding='utf-8', errors='replace')
note_kt = strip_comments(note_raw)

problems = []

# ① 服务端有 measurement 出口
if 'Measurement *BatteryMeasurement' not in models or 'json:"measurement"' not in models:
    problems.append('api/models.go 里 BatteryHealth 没有 measurement 字段 ⇒ 测量时刻没有出口')
for k in ('json:"at"', 'json:"note"', 'json:"note_short"', 'json:"age_days"'):
    if k not in models:
        problems.append('api/models.go 里 BatteryMeasurement 缺键 %s' % k)

# ② 新鲜期阈值只在服务端一份
for c in ('batteryMeasurementFreshDays', 'batteryMeasurementRefreshDays'):
    if not re.search(c + r'\s*=\s*\d+', meas):
        problems.append('api/battery_measurement.go 里找不到常量 %s ⇒ 新鲜期阈值没有事实源' % c)

# ③ MCP 只透传
if 'get("measurement")' not in mcp:
    problems.append('MCP 没有透传 measurement ⇒ 飞书里问不出「这个数是什么时候测的」')

# ④ App 读了服务端的字段
if 'measurement: BatteryMeasurement?' not in api_kt:
    problems.append('Api.kt 里 BatteryHealth 没有 measurement 字段 ⇒ App 拿不到测量时刻')

# ⑤ App 的副标题必须接上服务端的短口径
defs = re.findall(r'fun batteryCapacitySubtitle\b', note_kt)
if len(defs) != 1:
    problems.append('ui/BatteryNote.kt 里 batteryCapacitySubtitle 应恰好定义 1 次，实际 %d 次 ⇒ 判据不精确' % len(defs))
else:
    mm = re.search(r'fun batteryCapacitySubtitle\b', note_kt)
    rest = note_kt[mm.end():]
    nxt = re.search(r'(?m)^fun ', rest)
    body = rest[:nxt.start()] if nxt else rest
    if 'append(noteShort)' not in body:
        problems.append('batteryCapacitySubtitle 没把服务端的 noteShort 接进副标题 ⇒ App 只说「现在还能装」而不说何时测的')

# ⑥ 客户端不许自己格式化日期 / 自己判新鲜度
for bad_api in ('SimpleDateFormat', 'DateTimeFormatter', 'LocalDate', 'LocalDateTime', 'OffsetDateTime'):
    if bad_api in note_kt:
        problems.append('ui/BatteryNote.kt 里出现了 %s ⇒ 客户端自己在算日期（日期口径只能服务端算）' % bad_api)
if re.search(r'\.substring\(', note_kt):
    problems.append('ui/BatteryNote.kt 里用了 substring ⇒ 客户端自己在切日期')
for bad_const in ('FreshDays', 'RefreshDays', 'MEASUREMENT_FRESH', 'MEASUREMENT_REFRESH'):
    if bad_const in note_kt or bad_const in api_kt:
        problems.append('客户端出现了 %s ⇒ 新鲜期阈值跑到客户端了（只能服务端一份）' % bad_const)

# ⑦ 服务端文案不许被抄到客户端（全 App 扫字符串字面量）
for phrase in ('那次充电实测', '数据偏旧'):
    for kt in KTDIR.rglob('*.kt'):
        for lit in literals(kt.read_text(encoding='utf-8', errors='replace')):
            if phrase in lit:
                problems.append('客户端 %s 里出现了服务端文案 %r ⇒ 文案要只有一份（ADR #41）'
                                % (kt.name, phrase))

if problems:
    print('电池健康度的「测量时刻口径」没有收敛到服务端 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 时刻与口径文案只在服务端一份（ADR #38 / #41）')
    print('      客户端只透传，不许自己算日期、不许自己判新鲜度')
    sys.exit(1)
print('电池健康度：测量时刻与口径只在服务端一份 ✔（App / MCP 只透传）')
PYEOF
if [ $? -eq 0 ]; then ok "电池健康度的测量时刻口径只在服务端一份"; else fail "电池健康度的测量时刻口径跑到了客户端"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 15：车端里程表的「单位换算与来源口径」只在服务端一份 ─────────
#
# ⚠️ **v0.127.0**：官方 `vehicle_state.odometer` 与遥测 `Odometer` 给的是**英里**，
# 而本项目全链路用**公里** ⇒ v0.127.0 之前本项目把英里当公里用了十几个版本：
# App 显示「里程表 63,055 公里」（真值约 101,467 公里），
# **保养超期判定也跟着少算了 38,412 公里** ⇒ 该保养时不报（漏报方向）。
#
# 这道闸门钉五件事：
#   ① 换算常数**只在服务端一份**（客户端不许抄 1.609344）；
#   ② 服务端**在解析处**换算（不许把原始英里塞进缓存往下传）；
#   ③ 客户端**不许自己拼**里程表的限定语（来源口径只有服务端一份，ADR #41）；
#   ④ App **必须接上**服务端的限定语（`odometer_note`）；
#   ⑤ 服务端**必须有出口**（`odometer_vehicle_at` / `odometer_note`）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

UNIT = pathlib.Path('api/odometer_unit.go')
TESLA = pathlib.Path('api/tesla.go')
MODELS = pathlib.Path('api/models.go')
STATUS = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/ui/StatusScreen.kt')
APPSRC = pathlib.Path('app-android/app/src')
MAINDIR = pathlib.Path('app-android/app/src/main/java/com/teslamate/app')

for p in (UNIT, TESLA, MODELS, STATUS):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def strip_comments(src):
    src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    return re.sub(r'(?m)//.*$', '', src)


def literals(src):
    """逐行取字符串字面量（先剥注释 —— 否则注释里引用一句文案就会假红）。"""
    out = []
    for line in strip_comments(src).split(chr(10)):
        s = line.strip()
        if s.startswith('//') or s.startswith('*') or s.startswith('/*'):
            continue
        out.extend(re.findall(r'"((?:[^"\\]|\\.)*)"', line))
    return out


problems = []

unit = strip_comments(UNIT.read_text(encoding='utf-8', errors='replace'))
tesla = strip_comments(TESLA.read_text(encoding='utf-8', errors='replace'))
models = strip_comments(MODELS.read_text(encoding='utf-8', errors='replace'))

# ① 换算常数只在服务端一份
if not re.search(r'milesPerKm\s*=\s*1\.609344', unit):
    problems.append('api/odometer_unit.go 里没有 milesPerKm = 1.609344 ⇒ 换算没有事实源')

# ② 客户端不许抄换算常数
for kt in APPSRC.rglob('*.kt'):
    code = strip_comments(kt.read_text(encoding='utf-8', errors='replace'))
    for bad in ('1.609344', '1.6093', '0.621371'):
        if bad in code:
            problems.append('客户端 %s 里出现了换算常数 %s ⇒ 换算只能服务端做' % (kt.name, bad))

# ③ 服务端必须在解析处换算（不许把原始英里往下传）
if not re.search(r'Odometer:\s*odometerKmFromMiles\(v\.Odometer\)', tesla):
    problems.append('api/tesla.go 的 toState() 没有用 odometerKmFromMiles 换算 ⇒ 原始英里会流到下游')

# ④ 客户端不许自己拼里程表限定语（来源口径只有服务端一份，ADR #41）
for kt in MAINDIR.rglob('*.kt'):
    for lit in literals(kt.read_text(encoding='utf-8', errors='replace')):
        for phrase in ('（车端', '（GPS 估算'):
            if phrase in lit:
                problems.append('客户端 %s 里出现了服务端文案 %r ⇒ 限定语只能服务端给'
                                % (kt.name, phrase))

# ⑤ App 必须接上服务端的限定语
status = strip_comments(STATUS.read_text(encoding='utf-8', errors='replace'))
if 'odometer_note' not in status:
    problems.append('ui/StatusScreen.kt 没有用 st.odometer_note ⇒ 界面不会显示服务端的来源口径')

# ⑥ 服务端必须有出口
for k in ('json:"odometer_vehicle"', 'json:"odometer_vehicle_at"', 'json:"odometer_note"'):
    if k not in models:
        problems.append('api/models.go 里 CarStatus 缺键 %s' % k)

if problems:
    print('车端里程表的「单位」没有收敛到服务端 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 英里→公里的换算与来源口径只在服务端一份（ADR #38 / #41）')
    print('      客户端只透传公里数，不许自己乘、不许自己拼限定语')
    sys.exit(1)
print('车端里程表：单位换算与来源口径只在服务端一份 ✔（App / MCP 只透传）')
PYEOF
if [ $? -eq 0 ]; then ok "车端里程表的单位换算与来源口径只在服务端一份"; else fail "车端里程表的单位换算跑到了客户端"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 16：座舱闷热的**阈值与文案**只在服务端一份 ─────────────────
#
# ⚠️ **v0.129.0**：暴晒后这台车的座舱峰值到过 **62.4℃**（车外才 34.0℃），
# 71 天里 **17 天（24%）**座舱峰值 ≥ 45℃ ⇒ 闷热是**常态**，值得单独判一次。
#
# 这道闸门钉五件事：
#   ① 阈值**只在服务端一份**（客户端不许抄 45℃）；
#   ② 客户端**不许自己比温度**（自己判 ⇒ 两处各判一次、迟早漂）；
#   ③ 客户端**不许自己写**闷热文案（文案只有服务端一份，ADR #41）；
#   ④ App **必须接上**服务端的结论（`cabin_heat` / `ch.hot`）；
#   ⑤ MCP **只透传**（不自己解释、不自己判）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

HEAT = pathlib.Path('api/cabin_heat.go')
MODELS = pathlib.Path('api/models.go')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
APIKT = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/Api.kt')
STATUS = pathlib.Path('app-android/app/src/main/java/com/teslamate/app/ui/StatusScreen.kt')
MAINDIR = pathlib.Path('app-android/app/src/main/java/com/teslamate/app')

for p in (HEAT, MODELS, MCP, APIKT, STATUS):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def strip_comments(src):
    src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    return re.sub(r'(?m)//.*$', '', src)


def literals(src):
    """逐行取字符串字面量（先剥注释 —— 否则注释里引用一句文案就会假红）。"""
    out = []
    for line in strip_comments(src).split(chr(10)):
        s = line.strip()
        if s.startswith('//') or s.startswith('*') or s.startswith('/*'):
            continue
        out.extend(re.findall(r'"((?:[^"\\]|\\.)*)"', line))
    return out


problems = []

heat = strip_comments(HEAT.read_text(encoding='utf-8', errors='replace'))
models = strip_comments(MODELS.read_text(encoding='utf-8', errors='replace'))
mcp = strip_comments(MCP.read_text(encoding='utf-8', errors='replace'))
api_kt = strip_comments(APIKT.read_text(encoding='utf-8', errors='replace'))
status = strip_comments(STATUS.read_text(encoding='utf-8', errors='replace'))

# ① 阈值的事实源在服务端
if not re.search(r'cabinHotC\s*=\s*45(\.0)?', heat):
    problems.append('api/cabin_heat.go 里没有 cabinHotC = 45 ⇒ 阈值没有事实源')

# ② 客户端不许自己比温度（自己判 ⇒ 两处各判一次）
for kt in MAINDIR.rglob('*.kt'):
    code = strip_comments(kt.read_text(encoding='utf-8', errors='replace'))
    # ⚠️ 写法形态要**全盖**：`inside_temp >= 45` 与 `(inside_temp ?: 0.0) >= 45` 都是「自己判」，
    #    只认前一种 ⇒ 另一种写法**假绿**（2026-11-04 负向探针当场抓到）。
    for m in re.finditer(r'inside_temp[^\n]{0,40}[><]=?\s*[0-9]+(?:\.[0-9]+)?', code):
        problems.append('客户端 %s 里自己比车内温度（%s）⇒ 判定只能服务端做'
                        % (kt.name, m.group(0).strip()))

# ③ 客户端不许自己写闷热文案
for kt in MAINDIR.rglob('*.kt'):
    for lit in literals(kt.read_text(encoding='utf-8', errors='replace')):
        for phrase in ('闷热', '很闷', '开门窗', '上车前', '散热'):
            if phrase in lit:
                problems.append('客户端 %s 里出现了服务端文案 %r ⇒ 文案只能服务端有'
                                % (kt.name, phrase))

# ④ App 必须接上服务端的结论
if 'cabin_heat' not in api_kt:
    problems.append('Api.kt 里没有 cabin_heat 字段 ⇒ App 拿不到座舱闷热的结论')
if 'cabin_heat' not in status or 'ch.hot' not in status:
    problems.append('ui/StatusScreen.kt 没有用 st.cabin_heat / ch.hot ⇒ 座舱卡不会显示闷热提醒')

# ⑤ MCP 只透传
if 's.get("cabin_heat")' not in mcp:
    problems.append('MCP 没有透传 cabin_heat ⇒ 飞书里问不出「车里现在有多热」')
if 'json:"cabin_heat"' not in models:
    problems.append('api/models.go 里 CarStatus 缺键 json:"cabin_heat"')

if problems:
    print('座舱闷热的「阈值与文案」没有收敛到服务端 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 闷不闷热由服务端判、文案只有服务端一份（ADR #38 / #41）')
    print('      客户端只透传，不许自己比温度、不许自己写文案')
    sys.exit(1)
print('座舱闷热：阈值与文案只在服务端一份 ✔（App / MCP 只透传）')
PYEOF
if [ $? -eq 0 ]; then ok "座舱闷热的阈值与文案只在服务端一份"; else fail "座舱闷热的阈值或文案跑到了客户端"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 17：遥测「最后一条」的新鲜度口径只在服务端一份 ─────────────────
#
# ⚠️ **v0.136.0**（2026-11-09 实测打出来的）：
# broker 会把留着的旧消息在订阅者上线时**重发**（retained），
# 而 MQTT 载荷**不带车端采集时刻** ⇒ 「我们收到它的时刻」**不能**当
# 「车端上报的时刻」⇒ API 容器一重启，流级「最后一条」就被刷新成假的
# （实测：车端 19:40 就断连，流级却显示 23:01 —— 那是容器重启补落的时刻）。
#
# 这道闸门钉四件事：
#   ① 服务端必须给**结论**（last_message_stale）与**拆分**（车端新消息 / broker 重放）；
#   ② MCP 必须**透传**（不许自己解释、不许自己判陈旧）；
#   ③ 客户端（MCP / 推送脚本）**不许自己拿落地时刻当采集时刻**
#      ⇒ 判据写成「**标识符形态唯一**」：`received_at` 这个键名
#         只许出现在 api/ 里（服务端自己用它落库），客户端里出现就是错
#         ⇒ 所有写法形态（.received_at / ["received_at"] / 拼字符串）都盖住；
#   ④ 契约自检**必须真的在跑**（定义了函数 ≠ 生效 —— 闸门 10 的教训）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

SERVER = [pathlib.Path('api/telemetry.go'), pathlib.Path('api/telemetry_stream.go')]
MCP = pathlib.Path('mcp/teslamate_mcp.py')
CHK = pathlib.Path('mcp/check_tool_fields.py')
SCRIPTDIR = pathlib.Path('scripts')

problems = []

for p in SERVER + [MCP, CHK]:
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)

server_src = '\n'.join(p.read_text(encoding='utf-8', errors='replace') for p in SERVER)
mcp_src = MCP.read_text(encoding='utf-8', errors='replace')
chk_src = CHK.read_text(encoding='utf-8', errors='replace')

# ① 服务端必须给结论与拆分
for key in ('last_message_stale', 'car_messages', 'replayed_messages'):
    if key not in server_src:
        problems.append('服务端没给 %s ⇒ 飞书只能拿「我们收到它的时刻」冒充「车端上报的时刻」' % key)

# ② MCP 必须透传
for key in ('last_message_stale', 'car_messages', 'replayed_messages'):
    if key not in mcp_src:
        problems.append('MCP 没透传 %s ⇒ 飞书里看不到遥测数据到底有多旧' % key)
if 'data_stale' not in mcp_src:
    problems.append('MCP 没透传 data_stale ⇒ 陈旧阈值被漏到客户端（模型会自己拿小时数比阈值）')

# ③ 客户端不许自己拿落地时刻当采集时刻（标识符形态唯一 ⇒ 全盖）
clients = [MCP] + sorted(SCRIPTDIR.glob('*.ps1')) + sorted(SCRIPTDIR.glob('*.sh'))
for p in clients:
    if p.resolve() == pathlib.Path('scripts/hermes-gates.sh').resolve():
        continue  # 这道闸门自己要说这个名字，不算违规
    src = p.read_text(encoding='utf-8', errors='replace')
    for m in re.finditer(r'received_at', src):
        line = src[:m.start()].count('\n') + 1
        problems.append('%s:%d 里出现了 received_at（那是「我们收到它的时刻」，不是车端采集时刻）' % (p.name, line))

# ④ 契约自检必须真的在跑
for fn in ('check_telemetry_stream_freshness_contract', 'check_status_staleness_contract'):
    if ('def %s(' % fn) not in chk_src:
        problems.append('契约自检 %s 没定义 ⇒ 那条契约等于没写' % fn)
    # ⚠️ **别写成「源码里出现过这个名字」** —— `def xxx()` 那行本身就含它
    #    ⇒ 那种写法**假绿**（删掉调用也照样通过）。
    #    ⚠️ 也**别**只认「独立成行的调用」—— 真实写法是 `x = check_xxx()`
    #    ⇒ 那样会**误报**（本轮实测踩到）。
    #    ⇒ 这里认「**含调用、且不是 def 行**」的任何一行。
    elif not any((fn + '(') in line and not line.lstrip().startswith('def ')
                 for line in chk_src.split(chr(10))):
        problems.append('契约自检 %s 没被调用 ⇒ 定义了函数 ≠ 生效（闸门 10 的教训）' % fn)

if problems:
    print('遥测「最后一条」的新鲜度口径没有收敛到服务端 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 新鲜度的判定只能服务端做（ADR #38），客户端只透传')
    print('      落地时刻（received_at）不是采集时刻，客户端不许自己拿它当新鲜度')
    sys.exit(1)
print('遥测新鲜度：判定与拆分只在服务端一份 ✔（MCP 只透传）')
PYEOF
if [ $? -eq 0 ]; then ok "遥测「最后一条」的新鲜度口径只在服务端一份"; else fail "遥测的新鲜度口径跑到了客户端"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 18：座舱温度读数的「新鲜度」只在服务端一份 ───────────────────
#
# ⚠️ **v0.137.0**（2026-11-10 线上实测打出来的）：
# positions.inside_temp 是**车醒着时才更新**的稀疏列（实测非空率仅 3.5%）
# ⇒ 车睡着后它停在**停车那一刻**的值。
# 而服务端对「这个读数是不是现在的」有**两套口径**：
#   座舱闷热用 `s.DataStale`（**24 小时**门槛）
#   空调那一侧用 `pollSnapshotStale`（**车醒着才算当前**）
# ⇒ 同一个 handler 里、同一份 positions 数据，两个口径可能给出**相反**的答案。
# 实测：车停了 22 小时，App 仍显示停车时的「车内 25.8℃」⇒ **假新鲜度 / 假安全**
#（车实际在外面暴晒一整天时，界面反而说「不闷热」）。
#
# 这道闸门钉六件事：
#   ① 服务端必须给**当前读数**，并**保留上次读数 + 它的时刻**（信息不许丢）；
#   ② 座舱的陈旧判据必须走**车醒着没有**那条（cabinReadingCurrent）且**真的被调用**；
#   ③ MCP 必须**透传**（不许自己解释、不许自己判陈旧）；
#   ④ **阈值与判据函数不许漏到客户端**（标识符形态唯一 ⇒ 全盖写法）；
#   ⑤ `DataStale` 只许**算一次**（不许被复用成第二个判据 ⇒ 两个口径会相反）；
#   ⑥ 契约自检**必须真的在跑**（定义了函数 ≠ 生效 —— 闸门 10 的教训）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

ROOT = pathlib.Path('.')
API = ROOT / 'api'
MCP = ROOT / 'mcp' / 'teslamate_mcp.py'
CHK = ROOT / 'mcp' / 'check_tool_fields.py'
GATE = ROOT / 'scripts' / 'hermes-gates.sh'

problems = []

for p in [API, MCP, CHK, GATE]:
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def read(p):
    return p.read_text(encoding='utf-8', errors='replace')


def strip_comments(src, kinds):
    """粗剥离注释 —— 只为「标识符计数 / 存在性」用（ADR #47 的先例）。"""
    if 'block' in kinds:
        src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    if 'line' in kinds:
        src = re.sub(r'//[^\n]*', '', src)
    if 'hash' in kinds:
        src = re.sub(r'#[^\n]*', '', src)
    return src


go_files = [f for f in sorted(API.glob('*.go')) if not f.name.endswith('_test.go')]
api_src = '\n'.join(read(f) for f in sorted(API.glob('*.go')))
api_code = '\n'.join(strip_comments(read(f), ('block', 'line')) for f in go_files)
mcp_src = read(MCP)
mcp_code = strip_comments(mcp_src, ('hash',))
chk_src = read(CHK)
handlers_code = strip_comments(read(API / 'handlers.go'), ('block', 'line'))

# ① 服务端必须给当前读数、并保留上次读数 + 它的时刻
for key in ('inside_temp_last', 'inside_temp_at'):
    if key not in api_code:
        problems.append('服务端没有 %s ⇒ 读数不是当前的时候，「上次读到多少、什么时候」整段丢了' % key)
if not re.search(r'InsideTemp\s*=\s*nil', handlers_code):
    problems.append('api/handlers.go 里没有把 InsideTemp 置空 ⇒ 读数不是当前时，'
                    'App 仍会把停车那一刻的旧值当「现在的车内温度」显示（假新鲜度）')

# ② 座舱的陈旧判据必须走「车醒着没有」那条，且真的被调用
if 'func cabinReadingCurrent(' not in api_code:
    problems.append('api/ 里没有 cabinReadingCurrent ⇒ 座舱读数的陈旧判据没有唯一出处')
if not any('cabinReadingCurrent(' in ln and not ln.lstrip().startswith('func ')
           for ln in api_code.split('\n')):
    problems.append('cabinReadingCurrent 没有被调用 ⇒ 定义了函数 ≠ 生效（闸门 10 的教训）')

# ③ MCP 必须透传
for key in ('inside_temp_last', 'inside_temp_at'):
    if key not in mcp_code:
        problems.append('MCP 没透传 %s ⇒ 飞书里说不清这个读数有多旧' % key)

# ④ 阈值与判据函数不许漏到客户端
#    ⚠️ **标识符归一化后再匹配**（去掉非字母数字 + 转小写）⇒
#    `DataStaleHours` / `DATA_STALE_HOURS` / `dataStaleHours` **全都归到同一个**
#    ⇒ 不依赖写法形态（AGENTS.md：别把判据写成「某一种写法形态」）。
#    ⚠️ 客户端**代码**里不许有；**注释**里有没关系（App 的 Api.kt 注释里
#    提过 `DataStaleHours=24` 作为历史说明 ⇒ 那是给人看的，不是判定）。
def norm(s):
    return re.sub(r'[^0-9a-z]', '', s.lower())


CLIENT_TOKENS = ('datastalehours', 'datawarnhours', 'pollsnapshotstale', 'cabinreadingcurrent')
clients = [(MCP, mcp_code)]
for kt in sorted((ROOT / 'app-android').rglob('*.kt')):
    clients.append((kt, strip_comments(read(kt), ('block', 'line'))))
for sh in sorted((ROOT / 'scripts').glob('*.sh')):
    clients.append((sh, strip_comments(read(sh), ('hash',))))
for ps in sorted((ROOT / 'scripts').glob('*.ps1')):
    clients.append((ps, strip_comments(read(ps), ('hash',))))
for p, src in clients:
    if p.resolve() == GATE.resolve():
        continue  # 这道闸门自己要说这些名字，不算违规
    n_src = norm(src)
    for tok in CLIENT_TOKENS:
        if tok in n_src:
            problems.append('%s 里出现了 %s（标识符归一化后）⇒ 陈旧判据漏到客户端（ADR #38）'
                            % (p.name, tok))

# ⑤ DataStale 只许「算一次」（不许被复用成第二个判据 ⇒ 两个口径会相反）
n = len(re.findall(r'\bDataStale\b', handlers_code))
if n != 1:
    problems.append('api/handlers.go 里 DataStale 出现 %d 次（剥注释后）⇒ '
                    '它被复用成了第二个陈旧判据（实测踩过：座舱闷热用的就是它，'
                    '而空调那一侧用的是 pollSnapshotStale ⇒ 两个口径会相反）' % n)
for ln in handlers_code.split('\n'):
    if 'cabinHeat(' in ln and 'DataStale' in ln:
        problems.append('api/handlers.go 里 cabinHeat 的陈旧判据用的是 DataStale（24 小时门槛）'
                        '⇒ 车睡着 22 小时也会给「闷热」结论（假新鲜度）')
        break

# ⑥ 契约自检必须真的在跑
fn = 'check_cabin_temp_freshness_contract'
if ('def %s(' % fn) not in chk_src:
    problems.append('契约自检 %s 没定义 ⇒ 那条契约等于没写' % fn)
elif not any((fn + '(') in ln and not ln.lstrip().startswith('def ')
             for ln in chk_src.split('\n')):
    problems.append('契约自检 %s 没被调用 ⇒ 定义了函数 ≠ 生效（闸门 10 的教训）' % fn)

if problems:
    print('座舱温度读数的「新鲜度」没有收敛到服务端 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 读数是不是「当前的」只能服务端判（ADR #38）；客户端只透传')
    print('      停车那一刻的旧读数不许冒充「现在的车内温度」（假新鲜度 / 假安全）')
    sys.exit(1)
print('座舱温度新鲜度：判据与保留信息只在服务端一份 ✔（MCP 只透传）')
PYEOF
if [ $? -eq 0 ]; then ok "座舱温度读数的「新鲜度」只在服务端一份"; else fail "座舱温度的新鲜度口径跑到了客户端"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 19：车外温度读数的「新鲜度」只在服务端一份 ───────────────────
#
# ⚠️ **v0.142.0**（2026-11-10 线上实测打出来的）：
# positions.outside_temp 与 positions.inside_temp 是**同一批稀疏行**
# （实测非空数完全相同：61709 行，非空率同为 3.32%，最后一条读数时刻也相同）
# ⇒ 它们是**同一个读数问题的两个字段**。
# v0.137.0 只收口了车内温度 ⇒ 线上出现「车内温度 —」+「车外温度 22.5℃」
# **同屏自相矛盾**（实测车停了 28 小时，22.5℃ 是**停车那一刻**的气温）。
#
# 这道闸门钉九件事：
#   ① 服务端必须给**当前读数**，并**保留上次读数 + 它的时刻**（信息不许丢）；
#   ② 车外温度的新鲜度必须由**一个函数**产出（顶层与续航共用）；
#   ③ 那个函数必须用**车醒着没有**那条判据（与车内温度同一个）；
#   ④ 陈旧 ⇒ 当前值必须不给（不许拿旧气温冒充今天）；
#   ⑤ 顶层与续航**都**得调它（两个出口同源 ⇒ 不会各说各话）；
#   ⑥ MCP 必须**透传**（不许自己解释、不许自己判陈旧）；
#   ⑦ **判据与阈值不许漏到客户端**（标识符归一化 ⇒ 全盖写法形态）；
#   ⑧ 客户端不许自己按「数据年龄」判车外温度（同一行同现即报红）；
#   ⑨ 契约自检**必须真的在跑**（定义了函数 ≠ 生效 —— 闸门 10 的教训）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

ROOT = pathlib.Path('.')
API = ROOT / 'api'
MCP = ROOT / 'mcp' / 'teslamate_mcp.py'
CHK = ROOT / 'mcp' / 'check_tool_fields.py'
GATE = ROOT / 'scripts' / 'hermes-gates.sh'

problems = []

for p in [API, MCP, CHK, GATE]:
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def read(p):
    return p.read_text(encoding='utf-8', errors='replace')


def strip_comments(src, kinds):
    if 'block' in kinds:
        src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    if 'line' in kinds:
        src = re.sub(r'//[^\n]*', '', src)
    if 'hash' in kinds:
        src = re.sub(r'#[^\n]*', '', src)
    return src


def norm(s):
    return re.sub(r'[^0-9a-z]', '', s.lower())


go_files = [f for f in sorted(API.glob('*.go')) if not f.name.endswith('_test.go')]
api_src = '\n'.join(read(f) for f in sorted(API.glob('*.go')))
api_code = '\n'.join(strip_comments(read(f), ('block', 'line')) for f in go_files)
mcp_code = strip_comments(read(MCP), ('hash',))
chk_src = read(CHK)

# ① 服务端必须给当前读数、并保留上次读数 + 它的时刻
#    ⚠️ **按 CarStatus 结构体分段**判，不能在「整个 api 目录」里搜字符串
#    （RangeEstimate 里也有 outside_temp_last ⇒ 搜全目录会**假绿**）。
#    ⚠️ 这是探针 o5 实测抓出来的：先写完闸门以为能抓，跑探针才发现抓不到。
models_src = read(API / 'models.go')
m_cs = re.search(r'type\s+CarStatus\s+struct\s*\{([\s\S]*?)\n\}', models_src)
cs_body = m_cs.group(1) if m_cs else ''
if not cs_body:
    problems.append('api/models.go 里找不到 CarStatus 结构体 ⇒ 没法核对车外温度的字段')
else:
    for key in ('outside_temp_last', 'outside_temp_at'):
        if ('json:"%s"' % key) not in cs_body:
            problems.append('CarStatus 里没有 %s ⇒ 读数不是当前的时候，「上次读到多少、什么时候」整段丢了' % key)

# ② 车外温度的新鲜度必须由**一个函数**产出
if 'func rangeOutsideTemp(' not in api_code:
    problems.append('api/ 里没有 rangeOutsideTemp ⇒ 车外温度的新鲜度没有唯一出处')
else:
    m = re.search(r'func rangeOutsideTemp\([\s\S]*?\n\}', api_code)
    body = m.group(0) if m else ''
    # ③ 它内部必须用**同一个**判据（车醒着没有）⇒ 两个出口不会分裂
    if 'cabinReadingCurrent(' not in body:
        problems.append('rangeOutsideTemp 没有用 cabinReadingCurrent ⇒ 顶层 /status 与续航 '
                        '/range_estimate 对「现在的车外温度」可能给出相反的答案')
    # ④ 陈旧 ⇒ 当前值必须不给（写法形态：按 stale 分支）
    if not re.search(r'if\s+[^\n{]*stale[^\n{]*\{', body):
        problems.append('rangeOutsideTemp 里没有「按 stale 分支」的写法 ⇒ 陈旧读数仍可能被'
                        '当成「当前气温」（假新鲜度）')
    # ⑤ 顶层与续航**都**得调它（各一次 ⇒ 两个出口同源）
    calls = [ln for ln in api_code.split('\n')
             if 'rangeOutsideTemp(' in ln and not ln.lstrip().startswith('func ')]
    if len(calls) < 2:
        problems.append('rangeOutsideTemp 只被调用 %d 次（至少要两次：顶层 /status 与续航 '
                        '/range_estimate）⇒ 两个出口可能各算各的' % len(calls))

# ⑥ MCP 必须透传
#    ⚠️ **按工具分段**判，不能在「整个 MCP 文件」里搜字段名
#    （续航工具里也有 outside_temp_last ⇒ 搜全文件会**假绿** —— 探针 o2 实测抓到）。
def tool_body(src, name):
    m = re.search(r'def\s+%s\s*\(' % re.escape(name), src)
    if not m:
        return None
    rest = src[m.end():]
    nxt = re.search(r'\n@?mcp\.tool\(\)', rest)
    return rest[:nxt.start()] if nxt else rest

for fn_name in ('teslamate_status', 'teslamate_range_estimate'):
    body = tool_body(mcp_code, fn_name)
    if body is None:
        problems.append('MCP 里找不到工具 %s ⇒ 没法核对车外温度的年龄信息' % fn_name)
        continue
    for key in ('outside_temp_last', 'outside_temp_at'):
        if key not in body:
            problems.append('MCP 的 %s 没透传 %s ⇒ 飞书里说不清这个读数有多旧' % (fn_name, key))

# ⑦ 阈值与判据函数不许漏到客户端
#    ⚠️ **标识符归一化后再匹配**（去掉非字母数字 + 转小写）⇒
#    DataStaleHours / DATA_STALE_HOURS / dataStaleHours **全都归到同一个**
#    ⇒ 不依赖写法形态（AGENTS.md：别把判据写成「某一种写法形态」）。
CLIENT_TOKENS = ('datastalehours', 'datawarnhours', 'pollsnapshotstale',
                 'cabinreadingcurrent', 'rangeoutsidetemp')
clients = [(MCP, mcp_code)]
for kt in sorted((ROOT / 'app-android').rglob('*.kt')):
    clients.append((kt, strip_comments(read(kt), ('block', 'line'))))
for sh in sorted((ROOT / 'scripts').glob('*.sh')):
    clients.append((sh, strip_comments(read(sh), ('hash',))))
for ps in sorted((ROOT / 'scripts').glob('*.ps1')):
    clients.append((ps, strip_comments(read(ps), ('hash',))))
for p, src in clients:
    if p.resolve() == GATE.resolve():
        continue  # 这道闸门自己要说这些名字，不算违规
    n_src = norm(src)
    for tok in CLIENT_TOKENS:
        if tok in n_src:
            problems.append('%s 里出现了 %s（标识符归一化后）⇒ 陈旧判据漏到客户端（ADR #38）'
                            % (p.name, tok))

# ⑧ 客户端不许自己按「数据年龄」判车外温度
#    ⚠️ 写法形态：同一行里同时出现「车外温度」与「年龄类」标识即报红
#    （写成 > 24、> 3600、isStale、hoursAgo …… 全都盖住）。
AGE_TOKENS = ('agehours', 'dataage', 'staletemp', 'isstale', 'hoursago', 'minutesago')
for kt in sorted((ROOT / 'app-android').rglob('*.kt')):
    code = strip_comments(read(kt), ('block', 'line'))
    for ln in code.split('\n'):
        n = norm(ln)
        if 'outsidetemp' in n:
            for tok in AGE_TOKENS:
                if tok in n:
                    problems.append('客户端 %s 里自己判车外温度的年龄（%s）⇒ 判定只能服务端做'
                                    % (kt.name, ln.strip()[:80]))
                    break

# ⑨ 契约自检必须真的在跑
fn = 'check_outside_temp_freshness_contract'
if ('def %s(' % fn) not in chk_src:
    problems.append('契约自检里没有 %s' % fn)
else:
    called = False
    for ln in chk_src.split('\n'):
        if fn + '(' in ln and 'def ' not in ln:
            called = True
            break
    if not called:
        problems.append('契约自检 %s 没被调用 ⇒ 定义了函数 ≠ 生效（闸门 10 的教训）' % fn)

if problems:
    print('车外温度读数的「新鲜度」没有收敛到服务端 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 读数是不是「当前的」只能服务端判（ADR #38）；客户端只透传')
    print('      停车那一刻的旧读数不许冒充「现在的车外温度」（假新鲜度）')
    sys.exit(1)
print('车外温度新鲜度：判据与保留信息只在服务端一份 ✔（MCP 只透传）')
PYEOF
if [ $? -eq 0 ]; then ok "车外温度读数的「新鲜度」只在服务端一份"; else fail "车外温度的新鲜度口径跑到了客户端"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 26：服务端「常驻界面文案」也要过啰嗦棘轮（长度口径补到服务端）──
#
# ⚠️ **v0.144.0**：啰嗦棘轮的**长度**判据只咬客户端 .kt
#   （v0.90.0 只把「星号粗体漏到界面」那条补到了服务端 .go，**长度那条没有**）
#   ⇒ ADR #41 把文案搬到服务端之后 ⇒ **服务端文案的长度没人管**。
#   实证：v0.142.0 自己造的那条车外温度 caveat 视觉宽度 **78**
#   ⇒ App 常驻印成一整行琥珀字 ⇒ 用户看到一堵字墙，而闸门全绿。
#
# 判据（形态无关）：
#   ① **宽度上限只有一处真相**：api/app_copy.go 的 appCopyWidthLimit
#      必须 **等于客户端棘轮的阈值**（跨文件比对 ⇒ 谁放宽都要同时改两处）。
#   ② **api/app_copy.go 里的中文文案不许超宽**（它 = 服务端常驻界面文案的定义处）。
#   ③ **护栏不许是空壳**：api/app_copy_test.go 必须在 ＋ 断言了上限
#      ＋ app_copy.go 里每个带中文的常量都被单测引用。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

ROOT = pathlib.Path('.')
COPY = ROOT / 'api' / 'app_copy.go'
TEST = ROOT / 'api' / 'app_copy_test.go'
CLI = ROOT / 'scripts' / 'client-gates.sh'
problems = []


def vwidth(s):
    w = 0
    for ch in s:
        if ch.isspace():
            continue
        o = ord(ch)
        w += 2 if (0x2e80 <= o <= 0x9fff or 0xff00 <= o <= 0xffef) else 1
    return w


def has_cjk(s):
    return any(0x4e00 <= ord(c) <= 0x9fff for c in s)


def strip_go_comments(src):
    out = []
    for ln in src.splitlines():
        st = ln.strip()
        if st.startswith('//') or st.startswith('*') or st.startswith('/*'):
            continue
        out.append(ln)
    return chr(10).join(out)


if not COPY.exists():
    print('找不到 api/app_copy.go —— 服务端文案的宽度口径不见了？')
    sys.exit(1)

src = COPY.read_text(encoding='utf-8', errors='replace')
code = strip_go_comments(src)

# ⚠️ **v0.197.0**：服务端常驻文案现在有**两个**定义处：
#   · api/app_copy.go       —— 其余常驻界面文案（宽度上限 appCopyWidthLimit 也在这）；
#   · api/app_copy_temp.go  —— 车外温度那三条（**客户端有逐字副本**的那一份）。
# ⇒ 判据②③**两个文件一起扫**（拆文件是为了让客户端闸门 35 的「集合相等」精确，不是为了少扫）。
COPY_TEMP = COPY.parent / 'app_copy_temp.go'
if COPY_TEMP.exists():
    codes = [('api/app_copy.go', code),
             ('api/app_copy_temp.go', strip_go_comments(COPY_TEMP.read_text(encoding='utf-8', errors='replace')))]
else:
    problems.append('找不到 api/app_copy_temp.go —— 温度口径那一份不见了？')
    codes = [('api/app_copy.go', code)]

m = re.search('appCopyWidthLimit *= *([0-9]+)', code)
if not m:
    problems.append('api/app_copy.go 里找不到 appCopyWidthLimit 的数值')
    limit = 44
else:
    limit = int(m.group(1))

# ① 上限只有一处真相，且 == 客户端棘轮的阈值
if not CLI.exists():
    problems.append('找不到 scripts/client-gates.sh —— 客户端棘轮的阈值读不到')
else:
    gsrc = CLI.read_text(encoding='utf-8', errors='replace')
    i = gsrc.find('vwidth(plain) >=')
    if i < 0:
        problems.append('scripts/client-gates.sh 里找不到客户端棘轮的阈值（vwidth(plain) >= N）')
    else:
        dm = re.search('[0-9]+', gsrc[i:i + 40])
        cli = int(dm.group(0)) if dm else -1
        if cli != limit:
            problems.append('服务端文案上限 %d 不等于客户端棘轮阈值 %d ⇒ 两边不是一个数（谁放宽都要同时改两处）'
                            % (limit, cli))
        else:
            print('宽度上限 = %d（服务端与客户端棘轮同一个数）' % limit)

# ② **两个定义处**里的中文文案不许超宽
for fname, fcode in codes:
    for lit in re.findall('"([^"]*)"', fcode):
        if not has_cjk(lit):
            continue
        w = vwidth(lit)
        if w > limit:
            problems.append('%s 里有一条文案宽度 %d 超过 %d：%s' % (fname, w, limit, lit[:60]))

# ③ 护栏不许是空壳
if not TEST.exists():
    problems.append('找不到 api/app_copy_test.go —— 宽度护栏的单测不见了？')
else:
    tsrc = TEST.read_text(encoding='utf-8', errors='replace')
    if 'appCopyWidthLimit' not in tsrc:
        problems.append('api/app_copy_test.go 没有断言 appCopyWidthLimit ⇒ 护栏是空壳')
    for fname, fcode in codes:
        for name, lit in re.findall('const +([A-Za-z_][A-Za-z0-9_]*) *= *"([^"]*)"', fcode):
            if not has_cjk(lit):
                continue
            if name not in tsrc:
                problems.append('%s 里的文案常量 %s 没有出现在单测里（定义了但不测 ⇒ 空壳）' % (fname, name))

if problems:
    print('服务端「常驻界面文案」的长度没被管住 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 常驻文案宽度上限只有一个真相（api/app_copy.go），且必须等于客户端棘轮的阈值')
    sys.exit(1)

print('服务端常驻界面文案：上限唯一且与客户端棘轮一致、超宽 0 条、每条都被单测覆盖')
PYEOF
if [ $? -eq 0 ]; then ok "服务端常驻界面文案也过啰嗦棘轮（上限唯一 + 不超宽 + 有单测）"; else fail "服务端常驻界面文案的长度没被管住（或护栏是空壳）"; cat "$TMP"; fi
rm -f "$TMP"
# ── 闸门 27：「低电量」的阈值与判定只在服务端一份（Hermes 这一头）──────
#
# ⚠️ **v0.163.0**：上一轮（v0.162.0）把低电量的判定收归服务端（ADR #78）
#   ⇒ App 的角标与飞书那条「停着不动还低电量」提醒都读服务端的结论。
#   **Hermes 这一头原来漏了** —— 状态工具只给一个电量百分比，
#   飞书问「现在电量低吗」时模型只好自己跟阈值比
#   ⇒ 那正是「判定写在两处」的老病（ADR #38）。
#
# 这道闸门钉四件事：
#   ① 阈值与判定的事实源在服务端（api/alerts.go：三个常量 ＋ EvaluateLowBattery）；
#   ② /status 必须给这五个字段（CarStatus 的 json 键）；
#   ③ **MCP 只透传**（读这五个字段）且**不许自己算**（不许拿电量比阈值）；
#   ④ 契约自检必须**断言**这五个字段（护栏不许是空壳）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

ALERTS = pathlib.Path('api/alerts.go')
MODELS = pathlib.Path('api/models.go')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
CHK = pathlib.Path('mcp/check_tool_fields.py')

for p in (ALERTS, MODELS, MCP, CHK):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def strip_comments(src):
    src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    return re.sub(r'(?m)#.*$', '', src)


problems = []

alerts = ALERTS.read_text(encoding='utf-8', errors='replace')
models = strip_comments(MODELS.read_text(encoding='utf-8', errors='replace'))
mcp = strip_comments(MCP.read_text(encoding='utf-8', errors='replace'))
chk = CHK.read_text(encoding='utf-8', errors='replace')

# ① 阈值与判定的事实源在服务端（值也要钉死）
for name, want in (('LowBatterySoc', 20), ('LowBatterySevereSoc', 10), ('LowBatteryParkedAgeHours', 2)):
    m = re.search(name + r'\s*=\s*(\d+)', alerts)
    if not m:
        problems.append('api/alerts.go 里没有 %s ⇒ 阈值没有事实源' % name)
    elif int(m.group(1)) != want:
        problems.append('api/alerts.go 的 %s = %s，不是 %d ⇒ 阈值被悄悄改了'
                        % (name, m.group(1), want))
if 'func EvaluateLowBattery' not in alerts:
    problems.append('api/alerts.go 里没有 EvaluateLowBattery ⇒ 服务端没有那份判定')

# ② /status 必须给这五个字段（按 CarStatus 结构体分段判，不搜全目录）
m_cs = re.search(r'type\s+CarStatus\s+struct\s*\{([\s\S]*?)\n\}', models)
cs_body = m_cs.group(1) if m_cs else ''
if not cs_body:
    problems.append('api/models.go 里找不到 CarStatus 结构体 ⇒ 没法核对低电量字段')
else:
    for key in ('low_battery', 'low_battery_severe', 'low_battery_parked',
                'low_battery_soc', 'low_battery_severe_soc'):
        if ('json:"%s"' % key) not in cs_body:
            problems.append('CarStatus 里没有 %s ⇒ /status 不给这个结论' % key)

# ③ MCP 只透传，且不许自己算
for key in ('low_battery', 'low_battery_severe', 'low_battery_parked',
            'low_battery_soc', 'low_battery_severe_soc'):
    if ('s.get("%s")' % key) not in mcp:
        problems.append('MCP 没有透传 %s ⇒ 飞书里问不出「现在电量低吗」' % key)
# ⚠️ 自己算 = 第二份事实源：拿电量跟字面阈值比 ⇒ 报红。
#   写法要**全盖**：`battery_level < 20` 与 `20 > battery_level` 都要抓到。
for m in re.finditer(r'(battery_level|usable_battery_level)[^\n]{0,40}[<>]=?\s*(10|20)\b', mcp):
    problems.append('MCP 自己拿电量跟阈值比（%s）⇒ 判定只许在服务端' % m.group(0).strip())
for m in re.finditer(r'\b(10|20)\b[^\n]{0,40}[<>]=?\s*(battery_level|usable_battery_level)', mcp):
    problems.append('MCP 自己拿阈值跟电量比（%s）⇒ 判定只许在服务端' % m.group(0).strip())

# ④ 契约自检必须**在 SPEC 列表里**断言这五个字段（护栏不许是空壳）
#
# ⚠️ 判据要**精确**：只判「文件里出现过这个中文字符串」会被
#   check_low_battery_contract() 里的同名键**误命中** ⇒ 探针实测假绿。
#   ⇒ 这里判的是「**SPEC 列表里**有一条断言它的条目」（空白写法不限）。
m_spec = re.search(r'SPEC\s*=\s*\[(.*?)\n\]', chk, re.S)
spec_body = m_spec.group(1) if m_spec else ''
if not spec_body:
    problems.append('mcp/check_tool_fields.py 里找不到 SPEC 列表 ⇒ 没法核对断言')
else:
    for key in ('低电量', '电量严重偏低', '停着不动还低电量', '低电量阈值%', '严重偏低阈值%'):
        if not re.search(r'\(\s*"teslamate_status"\s*,\s*\{\}\s*,\s*"%s"' % re.escape(key), spec_body):
            problems.append('mcp/check_tool_fields.py 的 SPEC 里没有断言「%s」⇒ 护栏是空壳' % key)
if 'check_low_battery_contract' not in chk:
    problems.append('mcp/check_tool_fields.py 里没有 check_low_battery_contract ⇒ 没有「MCP 与服务端同一个结论」的核对')

if problems:
    print('「低电量」的判定没有收敛到服务端（Hermes 这一头）—— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 判定只许在 api/alerts.go；MCP 只透传，不许自己跟阈值比（ADR #38 / #78）')
    sys.exit(1)

print('「低电量」：阈值与判定只在服务端一份 ✔（MCP 只透传，自检有护栏）')
PYEOF
if [ $? -eq 0 ]; then ok "「低电量」的阈值与判定只在服务端一份（MCP 只透传）"; else fail "「低电量」的判定漏到 Hermes 这头了"; cat "$TMP"; fi
rm -f "$TMP"
# ── 闸门 28：天气的判定与阈值只在服务端一份 ────────────────────────────
#
# ⚠️ **v0.163.0 → v0.164.0**：mission §2.2 的「极寒/酷暑…主动备车提醒」一直缺着 ——
#   ① 高德天气接口**完全没接**（AMAP_KEY 只被静态图用）；
#   ② 「什么条件下才值得打扰」没人定 ⇒ 不敢推（推常态天气就是噪音）。
#
# 现在：判定（阈值 **40℃ / 0℃** ＋ 四档词表 ＋ 中文文案）**只在服务端**，
# 推送脚本与 MCP **都只读结论**（ADR #38 / #41 / #79）。
#
# 判据：
#   ① api/weather.go 必须有 EvaluateWeatherRisk（纯函数）与两个阈值（值钉死）；
#   ② /status 必须给 weather_risk；
#   ③ MCP 只透传（读它）且**不许自己出现天气词表**（自己判 = 第二份事实源）；
#   ④ 推送脚本必须**从车况里读** weather_risk（不许自己比温度）；
#   ⑤ 契约自检必须有天气的核对（护栏不许是空壳）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

WX = pathlib.Path('api/weather.go')
MODELS = pathlib.Path('api/models.go')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
CHK = pathlib.Path('mcp/check_tool_fields.py')
SCRIPT = pathlib.Path('scripts/watch-car.ps1')

for p in (WX, MODELS, MCP, CHK, SCRIPT):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def strip_comments(src):
    src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    return re.sub(r'(?m)#.*$', '', src)


problems = []

wx = strip_comments(WX.read_text(encoding='utf-8', errors='replace'))
models = strip_comments(MODELS.read_text(encoding='utf-8', errors='replace'))
mcp = strip_comments(MCP.read_text(encoding='utf-8', errors='replace'))
chk = CHK.read_text(encoding='utf-8', errors='replace')
script = strip_comments(SCRIPT.read_text(encoding='utf-8', errors='replace'))

# ① 阈值与判定的事实源在服务端（值也要钉死）
if 'func EvaluateWeatherRisk' not in wx:
    problems.append('api/weather.go 里没有 EvaluateLowBattery…EvaluateWeatherRisk ⇒ 判定没有事实源')
for name, want in (('WeatherHeatC', 40), ('WeatherIceC', 0)):
    m = re.search(name + r'\s*=\s*(\d+)', wx)
    if not m:
        problems.append('api/weather.go 里没有 %s ⇒ 阈值没有事实源' % name)
    elif int(m.group(1)) != want:
        problems.append('api/weather.go 的 %s = %s，不是 %d ⇒ 阈值被悄悄改了' % (name, m.group(1), want))

# ② /status 必须给 weather_risk
if 'json:"weather_risk"' not in models:
    problems.append('api/models.go 里 CarStatus 没有 weather_risk ⇒ /status 不给天气的结论')

# ③ MCP 只透传，且不许自己判（自己判 = 第二份事实源）
if 's.get("weather_risk")' not in mcp:
    problems.append('MCP 没有透传 weather_risk ⇒ 飞书里问不出天气有没有要留意')
for word in ('台风', '暴雨', '冰雹', '龙卷风'):
    if word in mcp:
        problems.append('MCP 里出现了天气词「%s」⇒ 天气词表只许在服务端一份' % word)

# ④ 推送脚本必须从车况里读 weather_risk（不许自己比温度）
reads = set(re.findall(r"Get-Prop\s+\$\w+\s+'([^']+)'", script))
reads |= set(re.findall(r'\$[A-Za-z_]\w*\.([A-Za-z_]\w*)', script))
if 'weather_risk' not in reads:
    problems.append('scripts/watch-car.ps1 没有从车况里读 weather_risk ⇒ 飞书那条天气提醒不是服务端的结论')
if re.search(r'\$?battery(_level)?\s*(?:-lt|-le|-gt|-ge|<=|>=|==|!=|<|>)\s*(10|20|40)\b', script):
    problems.append('scripts/watch-car.ps1 自己比了温度阈值 ⇒ 判定不许在脚本里')

# ⑤ 契约自检必须有天气的核对（护栏不许是空壳）
if 'check_weather_risk_contract' not in chk:
    problems.append('mcp/check_tool_fields.py 里没有 check_weather_risk_contract ⇒ 天气的口径没人核对')
if 'weather_risk' not in chk:
    problems.append('mcp/check_tool_fields.py 没有提到 weather_risk ⇒ 天气的护栏是空壳')

if problems:
    print('天气的判定没有收敛到服务端 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 判定与文案只在 api/weather.go；MCP 与推送脚本都只读结论（ADR #38 / #41 / #79）')
    sys.exit(1)

print('天气的判定与阈值只在服务端一份 ✔（MCP / 推送脚本只读结论，自检有护栏）')
PYEOF
if [ $? -eq 0 ]; then ok "天气的判定与阈值只在服务端一份（MCP / 脚本只读结论）"; else fail "天气的判定漏到 MCP / 脚本里了"; cat "$TMP"; fi
rm -f "$TMP"
# ── 闸门 29：保养 / 轮胎基准的**写入**只有一个入口，写工具不许进自检 ──────
#
# ⚠️ **v0.165.0**：服务端的写接口（POST /maintenance/baseline）**早就有**（App 在用），
#   但 Hermes 侧没有写工具 ⇒ 飞书只能答「还没设置基准」，
#   用户想设却只能去 App 翻设置页 ⇒ 这个缺口**反复卡了好几轮**。
#
# 判据：
#   ① 服务端的写接口必须在，且**写完要回读结论**（不是只写不报）；
#   ② MCP 必须有写工具（飞书里能设）；
#   ③ 工具必须**先读当前基准再写** —— 服务端是**整份 upsert**，
#      不合并就是把没说的一项清零；
#   ④ ⚠️ **写工具不许进自检的 SPEC**：自检**每轮都跑**（冒烟第 19 项）
#      ⇒ 它会一直写用户的基准；
#   ⑤ 契约自检必须有**合并逻辑**的核对（纯函数，不写库）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

ROUTES = pathlib.Path('api/main.go')
MAINT = pathlib.Path('api/maintenance.go')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
CHK = pathlib.Path('mcp/check_tool_fields.py')

for p in (ROUTES, MAINT, MCP, CHK):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)


def strip_comments(src):
    src = re.sub(r'/\*.*?\*/', '', src, flags=re.S)
    return re.sub(r'(?m)#.*$', '', src)


problems = []

routes = ROUTES.read_text(encoding='utf-8', errors='replace')
maint = strip_comments(MAINT.read_text(encoding='utf-8', errors='replace'))
mcp = strip_comments(MCP.read_text(encoding='utf-8', errors='replace'))
chk = CHK.read_text(encoding='utf-8', errors='replace')

# ① 服务端的写接口在，且写完**回读结论**
if 'POST /api/v1/cars/{id}/maintenance/baseline' not in routes:
    problems.append('api/main.go 里没有 POST /api/v1/cars/{id}/maintenance/baseline ⇒ 没有写基准的入口')
if 'func handleMaintenanceBaseline' not in maint:
    problems.append('api/maintenance.go 里没有 handleMaintenanceBaseline ⇒ 写基准的处理器不见了')
else:
    m = re.search(r'func handleMaintenanceBaseline.*?\n\}', maint, re.S)
    body = m.group(0) if m else ''
    if 'computeMaintenance' not in body:
        problems.append('handleMaintenanceBaseline 写完**没有回读结论** ⇒ 写完不知道还剩多少公里')

# ② MCP 必须有写工具
if 'def teslamate_set_maintenance_baseline' not in mcp:
    problems.append('MCP 没有写基准的工具 ⇒ 飞书里答不出「我轮胎还能跑多少」也设不了')

# ③ 工具必须先读当前基准再写（不许整份覆盖）
m = re.search(r'def teslamate_set_maintenance_baseline.*?\n(?=@mcp|def )', mcp, re.S)
tool = m.group(0) if m else ''
if tool and 'cur.get("baseline")' not in tool:
    problems.append('写基准的工具**没有读当前基准** ⇒ 服务端是整份 upsert ⇒ 没说的一项会被清零')
if tool and 'merge_maintenance_baseline' not in tool:
    problems.append('写基准的工具没有走合并（merge_maintenance_baseline）⇒ 没说的一项会被清零')

# ④ ⚠️ 写工具不许进自检的 SPEC（自检每轮都跑 ⇒ 会一直写用户的基准）
m_spec = re.search(r'SPEC\s*=\s*\[(.*?)\n\]', chk, re.S)
spec_body = m_spec.group(1) if m_spec else ''
if 'teslamate_set_maintenance_baseline' in spec_body:
    problems.append('写基准的工具进了自检的 SPEC ⇒ 自检每轮都会写用户的基准（绝不允许）')

# ⑤ 契约自检必须有合并逻辑的核对（纯函数，不写库）
# ⚠️ 判据要**精确**（函数名带括号）：只搜名字的话，改个名就照样绿（探针 D 实测假绿）。
if not re.search(r'def\s+check_baseline_merge_contract\s*\(', chk):
    problems.append('mcp/check_tool_fields.py 里没有 check_baseline_merge_contract() ⇒ 合并逻辑没人守')
if not re.search(r'check_baseline_merge_contract\s*\(\s*\)', chk.split('def main(', 1)[-1]):
    problems.append('check_baseline_merge_contract() 没在 main() 里被调用 ⇒ 它一次都没跑过')
if 'merge_maintenance_baseline' not in chk:
    problems.append('mcp/check_tool_fields.py 没有核对 merge_maintenance_baseline ⇒ 护栏是空壳')

if problems:
    print('保养 / 轮胎基准的写入没有收好 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 写入只有一个入口（服务端），写工具要合并、且绝不许进自检的 SPEC')
    sys.exit(1)

print('保养 / 轮胎基准的写入只有一个入口 ✔（MCP 会合并，写工具不在自检 SPEC 里）')
PYEOF
if [ $? -eq 0 ]; then ok "保养/轮胎基准的写入只有一个入口（写工具不进自检 SPEC）"; else fail "保养/轮胎基准的写入没收好"; cat "$TMP"; fi
rm -f "$TMP"
# ── 闸门 30：**活进程**注册的工具数 == 源码里定义的工具数 ───────────────────
#
# ⚠️ **v0.166.0（一次真实的假绿事故）**
#
# 原来 MCP 的「入口」块（`if __name__ == "__main__": mcp.run()`）在**文件中部**
# ⇒ `mcp.run()` 在 stdio 模式下**阻塞** ⇒ 后面定义的 4 个工具
#   （保养 / 轮胎基准 / 逐公里电量 / 爬升模型）**从来没被注册进服务**
# ⇒ 飞书里根本调不到它们（v0.165.0 声称「飞书能设保养基准」⇒ **不成立**）。
# ⇒ 而 `mcp/check_tool_fields.py` 是 `import teslamate_mcp` 直接调函数
#   （**走模块导入路径，不是 stdio 启动路径**）⇒ 那里全绿 ⇒ **假绿**。
#
# ⇒ 教训（与 v0.163.0「定义了自检函数 ≠ 它真跑了」同型）：
#   **「源码里有」不等于「活进程里有」** ⇒ 必须**起一个真的 stdio 服务**
#   并 `tools/list` 数一遍。
#
# ⚠️ **判据不依赖写法形态**：起真进程 + 数 tools/list ⇒
#   探针把入口块挪位置、改名、注释掉，都咬得住。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import json, os, subprocess, sys, time

HERE = os.path.dirname(os.path.abspath(__file__)) if '__file__' in dir() else os.getcwd()
ROOT = os.path.abspath(os.path.join(HERE, '..')) if not os.path.exists(os.path.join(HERE, 'mcp')) else HERE
SRV = os.path.join(ROOT, 'mcp', 'teslamate_mcp.py')
if not os.path.exists(SRV):
    print('找不到 %s' % SRV)
    sys.exit(1)

# 源码里定义的工具（模块导入路径）
sys.path.insert(0, os.path.join(ROOT, 'mcp'))
try:
    import teslamate_mcp as T
except Exception as e:
    print('import 失败：%r' % (e,))
    sys.exit(1)
defined = sorted(n for n in dir(T) if n.startswith('teslamate_') and callable(getattr(T, n, None)))

# 活进程里注册的工具（stdio 启动路径）—— 这才是客户端真正看到的
p = subprocess.Popen([sys.executable, SRV], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                     stderr=subprocess.PIPE, text=True, encoding='utf-8', bufsize=1)


def send(o):
    p.stdin.write(json.dumps(o, ensure_ascii=False) + '\n')
    p.stdin.flush()


def recv(timeout=30):
    t0 = time.time()
    while time.time() - t0 < timeout:
        line = p.stdout.readline()
        if not line:
            return None
        line = line.strip()
        if not line:
            continue
        try:
            return json.loads(line)
        except Exception:
            continue
    return None


try:
    send({'jsonrpc': '2.0', 'id': 1, 'method': 'initialize',
          'params': {'protocolVersion': '2025-06-18', 'capabilities': {},
                     'clientInfo': {'name': 'gate30', 'version': '1'}}})
    recv()
    send({'jsonrpc': '2.0', 'method': 'notifications/initialized', 'params': {}})
    send({'jsonrpc': '2.0', 'id': 2, 'method': 'tools/list', 'params': {}})
    resp = recv()
    live = sorted(t['name'] for t in (resp or {}).get('result', {}).get('tools', []))
finally:
    try:
        p.kill()
    except Exception:
        pass

if not live:
    print('活进程一个工具都没有 ⇒ MCP 服务起不来（或入口块位置错了）')
    sys.exit(1)

missing = [n for n in defined if n not in live]
extra = [n for n in live if n not in defined]
if missing or extra:
    print('活进程与源码的工具清单不一致：')
    if missing:
        print('   源码里有、活进程里没有（客户端调不到）：')
        for n in missing:
            print('      ', n)
    if extra:
        print('   活进程里有、源码里没有：')
        for n in extra:
            print('      ', n)
    print('   ⇒ 入口块必须在**文件最末**（v0.166.0 修过一次这个 bug）')
    sys.exit(1)

print('活进程注册 %d 个工具，与源码一致 ✔' % len(live))
PYEOF
if [ $? -eq 0 ]; then ok "活进程注册的工具 == 源码定义的（不是假绿）"; else fail "活进程与源码的工具清单不一致"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 31：每个 MCP 工具都必须带 annotations（协议 2025-06-18）──────────
#
# ⚠️ 规范里 tool 有 annotations 字段（readOnlyHint / destructiveHint /
#    idempotentHint / openWorldHint），客户端**靠它决定要不要弹确认框**
# ⇒ 不标 = 让客户端自己猜 ⇒ 车控这类不可逆动作可能被静默执行。
#
# ⚠️ 判据问的是 **SDK 里的工具对象**（不是扫源码字面量）
# ⇒ 探针把 @mcp.tool() 改成 @mcp.tool(annotations=RO) 或反过来都咬得住。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import asyncio, os, sys

HERE = os.path.dirname(os.path.abspath(__file__)) if '__file__' in dir() else os.getcwd()
ROOT = os.path.abspath(os.path.join(HERE, '..')) if not os.path.exists(os.path.join(HERE, 'mcp')) else HERE
sys.path.insert(0, os.path.join(ROOT, 'mcp'))
try:
    import teslamate_mcp as T
except Exception as e:
    print('import 失败：%r' % (e,))
    sys.exit(1)

try:
    tools = asyncio.run(T.mcp.list_tools())
except Exception as e:
    print('拿不到工具清单：%r' % (e,))
    sys.exit(1)

if not tools:
    print('工具清单为空 ⇒ 没有工具可查')
    sys.exit(1)

problems = []
for t in tools:
    ann = getattr(t, 'annotations', None)
    if ann is None:
        problems.append('%-34s 没有 annotations' % t.name)
        continue
    if t.name == 'teslamate_vehicle_command':
        if not getattr(ann, 'destructive_hint', False):
            problems.append('%-34s 不可逆动作 ⇒ 必须 destructiveHint=True' % t.name)
        if getattr(ann, 'read_only_hint', True):
            problems.append('%-34s 会下发命令 ⇒ readOnlyHint 必须 False' % t.name)
    elif t.name.startswith('teslamate_') and t.name not in (
            'teslamate_set_maintenance_baseline', 'teslamate_feedback_decision'):
        if not getattr(ann, 'read_only_hint', False):
            problems.append('%-34s 只读工具 ⇒ readOnlyHint 必须 True' % t.name)

if problems:
    print('工具注解不全 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    sys.exit(1)

print('%d 个工具都带注解 ✔' % len(tools))
PYEOF
if [ $? -eq 0 ]; then ok "每个 MCP 工具都带 annotations（客户端知道该不该弹确认）"; else fail "MCP 工具注解不全"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 32：HTTP 传输的安全三件套（鉴权 / Origin / 只绑回环）─────────────
#
# ⚠️ **v0.166.0 实测踩到**：一开始用 mcp.run(transport="streamable-http")，
#    但它**不接受** auth / token_verifier 参数 ⇒ 鉴权被**悄悄丢掉**
# ⇒ 实测「错令牌」与「无令牌」都返回 **200**（**假鉴权**）。
# ⇒ 一个能把车开走的接口不能没有认证 ⇒ 现在这条闸门钉住三件事：
#   ① 鉴权**必须在构造 MCPServer 时**传进去（不是 run() / streamable_http_app()）；
#   ② **默认只绑回环**；
#   ③ **绑非回环必须带口令**（fail closed）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

HERE = pathlib.Path('.').resolve()
MCP = HERE / 'mcp' / 'teslamate_mcp.py'
if not MCP.exists():
    print('找不到 %s' % MCP)
    sys.exit(1)

src = MCP.read_text(encoding='utf-8', errors='replace')

problems = []

# ① 默认只绑回环
if not re.search(r'MCP_HTTP_HOST"\s*,\s*"127\.0\.0\.1"', src):
    problems.append('HTTP 默认监听地址不是 127.0.0.1 ⇒ 同网段任何机器都能开车')

# ② 鉴权必须在**构造**时传（run / streamable_http_app 都不吃这个参数）
# ⚠️ **判据要精确**：不能只查「全文出现过 token_verifier」——
#    探针把它挪到别的上下文里也照样绿 ⇒ **假绿**。
# ⇒ 这里必须看到**同一个 _MCP(...) 调用里**同时有 auth 与 token_verifier。
_mcp_calls = re.findall(r'_MCP\((?:[^()]|\([^()]*\))*\)', src, re.S)
_ctor_ok = False
for _call in _mcp_calls:
    if 'token_verifier' in _call and 'auth=' in _call:
        _ctor_ok = True
        break
if not _ctor_ok:
    problems.append('带鉴权的 MCPServer 构造里没同时传 auth= 与 token_verifier ⇒ 鉴权没生效（假鉴权）')

# ③ 绑非回环必须带口令（fail closed）
if '需要 MCP_HTTP_TOKEN' not in src:
    problems.append('绑非回环时没有 fail closed 的拒绝启动逻辑')

# ④ Origin / Host 校验（规范要求，防 DNS rebinding）
if 'enable_dns_rebinding_protection=True' not in src:
    problems.append('没开 DNS rebinding 防护 ⇒ 恶意网页能借浏览器打本地服务')

if problems:
    print('HTTP 传输的安全项缺了 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    sys.exit(1)

print('HTTP 传输安全三件套齐 ✔（回环默认 + 构造期鉴权 + fail closed + Origin 校验）')
PYEOF
if [ $? -eq 0 ]; then ok "HTTP 传输的安全项齐（回环默认 / 构造期鉴权 / fail closed）"; else fail "HTTP 传输的安全项缺失"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 30：哨兵警报的判定只在服务端一份 ──────────────────────────────
#
# ⚠️ **v0.168.0**：mission §2.2 明列的「哨兵模式警报触发」——
#   哨兵状态是**官方枚举**（off / idle / armed / aware / **panic** / quiet），
#   其中 panic = 警报触发（有人在动车 / 车被撬）⇒ **安全事件**。
# ⇒ 判定只在服务端（api/alerts.go 的 EvaluateSentryAlert），
#   推送脚本与 MCP **都只读结论**（ADR #38 / #41）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

ALERTS = pathlib.Path('api/alerts.go')
MODELS = pathlib.Path('api/models.go')
MCP = pathlib.Path('mcp/teslamate_mcp.py')
CHK = pathlib.Path('mcp/check_tool_fields.py')
SCRIPT = pathlib.Path('scripts/watch-car.ps1')

for p in (ALERTS, MODELS, MCP, CHK, SCRIPT):
    if not p.exists():
        print('找不到 %s —— 这道闸门要跟着改' % p)
        sys.exit(1)

problems = []
alerts = ALERTS.read_text(encoding='utf-8', errors='replace')
models = MODELS.read_text(encoding='utf-8', errors='replace')
mcp = MCP.read_text(encoding='utf-8', errors='replace')
chk = CHK.read_text(encoding='utf-8', errors='replace')
script = SCRIPT.read_text(encoding='utf-8', errors='replace')

# ① 判定在服务端，且判据是官方枚举里的 panic
if 'func EvaluateSentryAlert' not in alerts:
    problems.append('api/alerts.go 里没有 EvaluateSentryAlert ⇒ 哨兵警报的判定没有事实源')
if not re.search(r'func\s+EvaluateSentryAlert\([^)]*\)\s*bool\s*\{[^}]*sentryStatePanic', alerts, re.S):
    problems.append('EvaluateSentryAlert 没有以 panic（官方枚举里的警报触发）为判据')

# ② /status 必须给这个结论
if 'json:"sentry_alarm"' not in models:
    problems.append('api/models.go 里 CarStatus 没有 sentry_alarm ⇒ /status 不给哨兵警报的结论')

# ③ MCP 只透传
if 'sentry_alarm' not in mcp:
    problems.append('MCP 没有透传 sentry_alarm ⇒ 飞书里问不出「哨兵是不是在报警」')

# ④ 推送脚本必须从车况里读它，且不许自己认状态词
reads = set(re.findall(r"Get-Prop\s+\$\w+\s+'([^']+)'", script))
reads |= set(re.findall(r'\$[A-Za-z_]\w*\.([A-Za-z_]\w*)', script))
if 'sentry_alarm' not in reads:
    problems.append('scripts/watch-car.ps1 没有从车况里读 sentry_alarm ⇒ 飞书那条哨兵提醒不是服务端的结论')
if re.search(r"sentry_state[^\n]{0,20}panic", script):
    problems.append('scripts/watch-car.ps1 自己认了 panic 状态词 ⇒ 判定必须只在服务端（ADR #38）')

# ⑤ 契约自检必须有核对（护栏不许是空壳）
if 'check_sentry_alarm_contract' not in chk:
    problems.append('mcp/check_tool_fields.py 里没有 check_sentry_alarm_contract ⇒ 护栏是空壳')

if problems:
    print('哨兵警报的判定没有收敛到服务端 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 判定只在 api/alerts.go；脚本与 MCP 都只读结论（ADR #38 / #41）')
    sys.exit(1)

print('哨兵警报的判定只在服务端一份 ✔（脚本 / MCP 只读结论，自检有护栏）')
PYEOF
if [ $? -eq 0 ]; then ok "哨兵警报的判定只在服务端一份（脚本 / MCP 只读结论）"; else fail "哨兵警报的判定漏到脚本 / MCP 了"; cat "$TMP"; fi
rm -f "$TMP"
# ── 闸门 33：App 界面上的「结论」清单必须完整（缺口要写理由，不许默默漏）──
#
# ⚠️ **v0.173.0**：mission §2.1「App 能看到的，Hermes 也要能取」这条对账
#   以前是**人工**的（闸门 11 只逐条对**端点**）⇒ 客户端**本地算**出来的结论
#   全从网眼里漏过去（v0.173.0 实测两个：实测满电续航 / 路线余量表）。
#
# ⇒ 现在有一份显式清单 `docs/app-conclusions.json` ＋ 这道闸门：
#   ① 每条结论都必须登记（缺字段 ⇒ 红）；
#   ② 标成 covered 的 ⇒ 它指向的 MCP 工具**必须真的存在**（工具改名了清单就烂 ⇒ 红）；
#   ③ 标成 gap / local-only 的 ⇒ **必须写理由**（不许默默漏）。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import json, pathlib, re, sys

MAN = pathlib.Path('docs/app-conclusions.json')
MCP = pathlib.Path('mcp/teslamate_mcp.py')

if not MAN.exists():
    print('找不到 docs/app-conclusions.json')
    sys.exit(1)
try:
    data = json.loads(MAN.read_text(encoding='utf-8'))
except Exception as e:
    print('清单不是合法 JSON：%s' % e)
    sys.exit(1)

items = data.get('结论清单') or []
if not items:
    print('清单是空的 —— 那等于没对账')
    sys.exit(1)

src = MCP.read_text(encoding='utf-8', errors='replace')
tools = set(re.findall(r'@mcp\.tool\([^)]*\)\s*\ndef\s+([A-Za-z0-9_]+)', src))
if not tools:
    print('没从 mcp/teslamate_mcp.py 解析出任何工具名 —— 判据本身坏了')
    sys.exit(1)

problems = []
for it in items:
    cid = it.get('id') or '(无 id)'
    for k in ('结论', '界面', '状态'):
        if not it.get(k):
            problems.append('%s 缺字段 %s' % (cid, k))
    st = it.get('状态')
    if st not in ('covered', 'gap', 'local-only'):
        problems.append('%s 的状态不合法：%r（只能是 covered / gap / local-only）' % (cid, st))
    mcp = it.get('mcp') or []
    if isinstance(mcp, str):
        mcp = [mcp]
    if st == 'covered':
        if not mcp:
            problems.append('%s 标成 covered 却没写 MCP 工具 ⇒ 默默漏掉了' % cid)
        for t in mcp:
            if t not in tools:
                problems.append('%s 指向的 MCP 工具 %s 不存在（工具改名了？清单烂了？）' % (cid, t))
    else:
        # ⚠️ v0.180.0：理由**可能是数组**（v0.173.0 写的几条就是）⇒
        #   原来 `(it.get('理由') or '').strip()` 遇到数组会抛 AttributeError
        #   ⇒ 闸门自己崩了（报「清单有遗漏」其实是崩在判据里）。
        reason = it.get('理由')
        has_reason = bool(reason) if isinstance(reason, str) else bool(reason)
        if not has_reason:
            problems.append('%s 是 %s ⇒ 必须写理由（不许默默漏）' % (cid, st))

covered = sum(1 for it in items if it.get('状态') == 'covered')
gap = sum(1 for it in items if it.get('状态') == 'gap')
local = sum(1 for it in items if it.get('状态') == 'local-only')
print('App 结论清单：%d 条（covered %d / gap %d / local-only %d）' % (len(items), covered, gap, local))
for it in items:
    if it.get('状态') == 'gap':
        print('   ⚠ 缺口：%s —— %s' % (it.get('结论'), (it.get('理由') or '')[:40]))
if problems:
    print('App↔Hermes 结论对账有问题 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 清单要么补齐，要么写清理由（不许默默漏）')
    sys.exit(1)
print('App 界面上每条结论都有明确归属（取得到 / 缺口且写明理由）✔')
PYEOF
if [ $? -eq 0 ]; then ok "App 界面结论清单完整（缺口都写了理由）"; else fail "App 界面结论清单有遗漏或理由缺失"; cat "$TMP"; fi
rm -f "$TMP"
#!/usr/bin/env bash
# ── 闸门 34：清单里的 covered 必须**名副其实**（客户端不许自己算） ──────────────
#
# ⚠️ **v0.180.0**：闸门 33 只查「清单里的条目对不对」，**查不出清单本身不实**。
#
#   实测（v0.180.0 回读客户端源码）：`charge_measured_80` 与 `charge_fold_80` 两条
#   写着「服务端 /charge_stats ch_measured」、状态 covered ——
#   **但客户端实际用的是本地 `StationStat`**（ui/ChargeStats.kt 的
#   `measuredMedianNear` / `minutesTo`，由 `buildStationStats` 从充电记录本地聚合）。
#   ⇒ 那是**假 covered**：飞书取到的是「每场实测耗时」，App 显示的是「按站聚合同起点中位」
#   ⇒ **两件事**，用户看到的两个数可能对不上。
#
# ⇒ 判据：**清单每条要写 client_source**（客户端这个数实际从哪来）；
#   写着「客户端本地」的 ⇒ **状态不许是 covered** ⇒ 报红。
#
# ⚠️ **判据是形态无关的**：它查的是「这个数是不是客户端自己算的」这个**事实**
#   （client_source 里写了「客户端本地」），不查任何代码写法 ⇒ 改名/换写法都盖得住。
#
# ⚠️ **v0.216.0 收紧**：client_source **不许再留空**。
#   v0.180.0 时是「只统计待补齐条数」（因为当时一次性补不完）
#   ⇒ v0.216.0 已把 36 条**逐条核过** ⇒ 空 = 没查 = 红。
#
# ⚠️ **v0.216.0 也把判据从「关键词」换成「受控形态」**：
#   原来只要 client_source 里**含有**「客户端本地」或「本地兜底」就红
#   ⇒ 但「**优先服务端 + 本地兜底**」也被误伤
#   ⇒ v0.216.0 实测有三条正是这种情况（range_estimate / range_floor / maintenance：
#   App 优先用服务端结论，服务端取不到才用本地兜底 —— ui/RangeModel.kt /
#   ui/Maintenance.kt）⇒ 那**不是** v0.180.0 那类「总是自己算」的两份口径。
#
# ⇒ 现在 client_source 是**受控写法**（清单「_字段」栏里有说明）：
#   ① 以「服务端 …」开头 ⇒ App 读服务端（可带兜底 ⇒ 必须写明兜底出处）；
#   ② 以「客户端本地 …」开头 ⇒ App **总是**自己算 ⇒ 状态不许是 covered（v0.180.0 那条不变）；
#   ③ 以「App 未读」开头 ⇒ App 根本不展示这条（「界面」栏必须写明「未在 App 展示」）。
#   形态不合规 ⇒ 红（不许靠换措辞绕过去）；兜底形态还必须给出**真实存在**的 .kt 出处。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import json, pathlib, re, sys

MAN = pathlib.Path('docs/app-conclusions.json')
PKG = pathlib.Path('app-android/app/src/main/java/com/teslamate/app')
if not MAN.exists():
    print('找不到 docs/app-conclusions.json')
    sys.exit(1)
try:
    data = json.loads(MAN.read_text(encoding='utf-8'))
except Exception as e:
    print('清单不是合法 JSON：%s' % e)
    sys.exit(1)

items = data.get('结论清单') or []
if not items:
    print('清单是空的 —— 那等于没查')
    sys.exit(1)

# App 源码里真实存在的 .kt（用来核对「兜底出处」不是编的）
kt_names = set()
if PKG.is_dir():
    for p in PKG.rglob('*.kt'):
        kt_names.add(p.name)
else:
    print('找不到 %s —— 这道闸门要跟着改' % PKG)
    sys.exit(1)

FORMS = ('服务端', '客户端本地', 'App 未读')
problems = []
covered_n = 0
for it in items:
    cid = it.get('id') or '(无 id)'
    state = it.get('状态')
    src = (it.get('client_source') or '').strip()
    if not src:
        problems.append('%s 的 client_source 是空的 ⇒ 「这个数实际从哪来」还没查' % cid)
        continue
    if not src.startswith(FORMS):
        problems.append(
            '%s 的 client_source 不是受控写法（%r）'
            ' ⇒ 必须以「服务端 …」/「客户端本地 …」/「App 未读 …」开头' % (cid, src))
        continue
    # ⚠️ 核心判据（v0.180.0 那条）：App **总是**自己算的 ⇒ 不许标 covered。
    if src.startswith('客户端本地') and state == 'covered':
        problems.append(
            '%s 标成 covered，但 client_source 写着「客户端本地算」（%s）'
            ' ⇒ 飞书取到的与 App 显示的不是同一份' % (cid, src))
    if src.startswith('App 未读'):
        ui = str(it.get('界面') or '')
        if not any(k in ui for k in ('未在 App', '未展示', '不在 App')):
            problems.append(
                '%s 的 client_source 说「App 未读」，但「界面」栏写的是「%s」'
                ' ⇒ 两栏自相矛盾' % (cid, ui))
    if '兜底' in src:
        files = re.findall(r'[A-Za-z0-9_./-]+\.kt', src)
        if not files:
            problems.append('%s 写了本地兜底，却没给出兜底出处（.kt 文件）⇒ 读者没法核对' % cid)
        else:
            for f in files:
                if f.split('/')[-1] not in kt_names:
                    problems.append('%s 的兜底出处 %s 在 App 源码里不存在 ⇒ 兜底声明是假的'
                                    % (cid, f))
    if state == 'covered':
        covered_n += 1
    if state == 'gap':
        reason = it.get('理由')
        has_reason = bool(reason) if isinstance(reason, str) else bool(reason)
        if not has_reason:
            problems.append('%s 是 gap ⇒ 必须写理由（不许默默漏）' % cid)

if problems:
    print('清单的 client_source 有问题 —— %d 处：' % len(problems))
    for pr in problems:
        print('   ', pr)
    print('   ⇒ client_source 必须写清「这个数实际从哪来」，且用受控写法；')
    print('     客户端自己算的结论不许标 covered；有本地兜底的必须给出真实存在的出处')
    sys.exit(1)

print('清单的 client_source 全部核过（%d 条，covered %d 条）：形态受控、'
      '客户端本地算的不许标 covered、兜底出处都真实存在' % (len(items), covered_n))
PYEOF
if [ $? -eq 0 ]; then ok "清单的 client_source 全部核过（客户端本地算的不许标 covered、兜底出处真实存在）"; else fail "清单的 client_source 有问题（留空 / 形态不合规 / 假 covered / 兜底出处不存在）"; cat "$TMP"; fi
rm -f "$TMP"
# ── 闸门 60：MCP 不许自己挑「满充点」（哪些点算数 = 口径）────────────────────
#
# ⚠️ **v0.201.0**：服务端已经给好了「最近一次满充点」（v0.200.0 的 latest_full_rated_km /
#   latest_full_at）⇒ MCP **直接用**。
#
# ⚠️ 实测（v0.201.0 改之前）：MCP 侧**自己**从 series 里挑
#   （按「结束电量 ≥ 100」过滤再取日期最新）⇒ 与服务端、与 App **各挑各的**
#   ⇒ 同一件事**两份口径**（本仓库的老账，ADR #38）。
#
# 判据（按**事实**判，与写法无关）：MCP 源码里不许出现
#   「结束电量 与 100 比较」—— 100 = 「充到 100%」= **满充的定义**
#   ⇒ 谁拿它比较，谁就在自己挑点。
#   ⚠️ 只咬 **100**：别处读「结束电量」是**显示**（某场充电充到多少），不是挑点。
TMP=$(mktemp)
"$PY" - > "$TMP" <<'PYEOF'
import pathlib, re, sys

# ⚠️ 反斜杠用 chr(92) 拼（源码里不写出来 ⇒ 任何一层转义都吃不掉它）。
BS = chr(92)

MCP = pathlib.Path('mcp/teslamate_mcp.py')
CMP100 = re.compile('end_soc[^' + BS + 'n]{0,80}>=[ ]*100|100[^' + BS + 'n]{0,80}>=[ ]*end_soc')

problems = []
if not MCP.exists():
    print('找不到 mcp/teslamate_mcp.py')
    sys.exit(1)
for i, line in enumerate(MCP.read_text(encoding='utf-8', errors='replace').splitlines(), 1):
    s = line.strip()
    if s.startswith('#'):
        continue
    if CMP100.search(line):
        problems.append('mcp/teslamate_mcp.py 第 %d 行拿「结束电量」与 100 比较 ⇒ 自己在挑满充点'
                        '（哪些点算数是口径，服务端给的是严格档那批）' % i)

if problems:
    print('MCP 自己挑满充点了 ——')
    for pr in problems:
        print('   ', pr)
    print('   ⇒ 满充点由服务端挑（latest_full_rated_km / latest_full_at），MCP 只透传')
    sys.exit(1)

print('MCP：满充点只用服务端那份（没有自己挑）')
PYEOF
if [ $? -eq 0 ]; then ok "MCP：满充点只透传服务端那份（不许自己挑）"; else fail "MCP 自己挑满充点了"; cat "$TMP"; fi
rm -f "$TMP"


# ── 闸门 35：清单里声称「在 App 界面展示」的结论，App 源码必须真的读得到它 ──────
#
# ⚠️ **v0.215.0（实测）**：闸门 33 / 34 查的是「清单里的条目对不对」，**查不出清单说谎**。
#   实测（2026-12-05 机械对账：36 条 × App 源码 114 万字符）：
#   `weather_risk` 写着「界面：车况页 / 服务端：/status weather_risk / 状态：covered」，
#   而 **App 源码里一个 weather 字样都没有**（只有飞书推送与 MCP 读它）
#   ⇒ 那条「界面」是**假的**（读者会以为 App 上有天气风险卡），而闸门 33 / 34 全绿。
#
# ⇒ 判据（**按事实判，与写法无关**；实现在 scripts/check_conclusions_app_refs.py）：
#   清单里凡是**声称在 App 界面展示**的条目，「服务端」栏写出的**每一个标识符**
#   （端点名或字段名）都必须在 App 源码里真的被引用。
#   · 归一化后比对（去掉 `_` `-` `/`、转小写）⇒ snake_case / camelCase / PascalCase /
#     「/status a / b」分栏写法**全都等价**，判据不依赖任何一种写法形态；
#   · **全称量化**（每一个都要命中）而不是「至少一个」—— 否则通用词会把假声明放过去
#     （v0.215.0 实测：weather_risk 唯一命中的就是 `status`，而它出现在 13 条里（2026-12-05 实测））；
#   · 「服务端」为 null = 客户端本地算 ⇒ 不归这道闸门管（闸门 34 管）；
#   · **不在 App 展示**的条目必须在「界面」栏明写（含「未在 App 展示」/「未展示」/
#     「不在 App」/「App 未」），否则一律按「声称在 App 展示」处理；
#   · 一条都不剩（全被声明成「未在 App 展示」）⇒ 报红（护栏不许是空壳）。
#
#   · **v0.216.0 加**：「服务端」栏的**首端点**必须是服务端真有的路由、**且 App 真调过**它
#     （拿 api/main.go 的路由表 × Api.kt 的请求路径对账）—— v0.216.0 实测：`fault_codes`
#     写 `/alerts`，而 App 读的是 `/status` 的 telemetry 块 ⇒ 端点名**真实存在**、
#     App 却**根本不调**它 ⇒ 端点判据能抓住这一类。
#
# ⚠️ 这道闸门**管不到**的（写清楚，别当它万能）：
#   ① 「服务端」栏写了**真实存在但用错**的字段（v0.215.0 实测：sentry_state 条目写成
#      `/status fleet_state`）—— 字段真实、App 也读得到 ⇒ 只能靠人读；
#   ② 「界面」栏写了**没渲染它**的页面 —— 页面与源文件的对应关系不是机械判据
#      （组件文件与常驻文案都在 ui/ 下）⇒ 也只能靠人读；
#      ⚠️ **v0.221.0 已订正**：② 现在**由闸门 36 机检**了（对应关系写进清单的
#      `_页面源文件`，由 scripts/check_conclusions_page_refs.py 核对）
#      ⇒ 这条不再是「只能靠人读」；但**闸门 36 只认界面层真正读到的标识符**
#      ⇒ 「服务端」栏只有端点名的条目仍然机检不了（闸门 36 会**显式列出来**）。
#   ③ 首端点换成 App **调过**的另一个端点（例：odometer 改成 /battery）——
#      端点判据只验「App 调过它」，**验不了**「这条结论真的从它取」⇒ 只能靠人读。
TMP=$(mktemp)
"$PY" scripts/check_conclusions_app_refs.py > "$TMP"
if [ $? -eq 0 ]; then ok "清单声称在 App 展示的结论，App 源码都读得到（不许写不存在的界面）"; else fail "清单里有 App 上根本不存在的结论（界面栏说谎）"; cat "$TMP"; fi
rm -f "$TMP"

# ── 闸门 36：清单的「界面」栏不许指向一个**没渲染它**的页面 ─────────────
#
# ⚠️ **v0.221.0**：闸门 35 只验「App 源码里读得到这条结论」，
#   **验不了「清单把它说在 A 页、其实它在 B 页」** ——
#   「页面 ↔ 源文件」的对应关系不是机械判据 ⇒ 那个洞从 v0.215.0 留到 v0.220.0。
#
# ⇒ 现在把对应关系**写进清单**（`_页面源文件`：页面 → ui/ 下的渲染文件），
#   再机检（scripts/check_conclusions_page_refs.py）：
#   · 清单说某条结论在「某页」⇒ 那页登记的源文件里必须**真的读得到**它；
#   · 登记的源文件必须真实存在、必须在 ui/ 下、**不许是 Api.kt**
#     （模型层里每个字段都声明过 ⇒ 放进去判据会永远绿）；
#   · 「服务端」栏**只有端点名**的条目**机检不了** ⇒ 必须**显式列出来**
#     （不许静默跳过，也不许把闸门说成覆盖全部条目）。
#
# ⚠️ 实测（v0.221.0 首次跑）：`charge_outcome` 写着「界面：充电详情」，
#   而 App 里只有 ui/StatusScreen.kt 读它 ⇒ 那张「上次充电」卡**在车况页**
#   ⇒ 清单那栏是假的 ⇒ 已就地订正。
#
# ⚠️ 闸门红时**不许靠给「服务端」栏补字段名来转绿** —— 那是编造清单事实。
#   正确改法：① 把真正渲染它的文件登记进那一页的文件集；② 或把「界面」栏改成实话。
TMP=$(mktemp)
"$PY" scripts/check_conclusions_page_refs.py > "$TMP"
if [ $? -eq 0 ]; then ok "清单的「界面」栏指向的页面确实渲染它（不许说在没渲染它的页上）"; else fail "清单的「界面」栏与 App 实际渲染对不上"; cat "$TMP"; fi
rm -f "$TMP"

echo "══ 结果：$PASS 过 / $FAIL 败 ══"
[ "$FAIL" -eq 0 ] && echo "✅ Hermes 链路闸门通过" || echo "❌ Hermes 链路闸门失败"
exit "$FAIL"
