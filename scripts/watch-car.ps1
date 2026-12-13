#!/usr/bin/env pwsh
# 车况监听 → Hermes 推送（**主动通知引擎**）
#
# 职责：轮询本机 API 的 /cars/{id}/status，判断「此刻有哪些问题成立」，
#       把**新成立**的问题推给用户，恢复时再推一条「已恢复」把通道闭上。
#
# 为什么放在服务端（而不是 App 里）：
#   这台电脑 7×24 开着，是 TeslaMate 的宿主，手机可能连不上它（外出/Tailscale 卡住）。
#   判定口径也统一在 API 层（api/alerts.go），App 和本脚本读同一份结果，不会自相矛盾。
#
# ⚠️ **v0.77.0：这一版重写了通知引擎本身。**
#
# 旧版有四个洞，每一个都是「用户会把通知关掉」级别的：
#
#   ① **告警风暴** —— 取数失败时用 `failCount -ge 3` 判定，
#      于是**越过阈值后每一轮都推**。实测 2026-10-27 01:10→11:05 推了 **97 次**
#      「⚠️ 车况服务取不到数据」。99 条里 97 条是噪音 ⇒ 用户直接静音 ⇒ 通道作废。
#      现在改成「**首次越过阈值才推**」，之后保持安静。
#
#   ② **状态丢失** —— 失败路径写状态文件时**只写** `{fail_count, last_check_at}`，
#      把 `last_charging` / `last_tpms_alert` / `last_stale` / `last_fleet_*` 全冲掉。
#      于是服务一恢复，第一轮会把「开始充电」「胎压异常」「数据过期」**全部重推一遍**。
#      现在改成**合并写**：只更新本轮真的变的字段，其余原样保留。
#
#   ③ **没有闭环** —— 恢复时一条消息都不推。
#      用户收到「服务挂了」之后，永远不知道它好了没有 —— 通道张着口不闭合。
#      现在恢复时推一条「已恢复」。
#
#   ④ **该提醒的不提醒** —— 「车一直没锁」「车窗一直开着」这类**最要紧**的事没有提醒。
#      现在补上（带超时，避免「刚开门拿东西」就吵）。
#
# ## 引擎的三个不变量（改这个脚本时不要破坏它们）
#
#   · **上升沿**：一条问题「本轮成立且上轮不成立」才推。恢复时推一条「已恢复」。
#   · **合并写**：任何一轮都只更新本轮真的变的字段，绝不覆盖别人的字段。
#   · **不确定 ≠ 否定**：读不到锁车状态（null）**不等于**「车没锁」——
#     计时器在「读不到」时保持不动，而不是重置。
#
# 用法：
#   pwsh -File scripts/watch-car.ps1            # 正常跑一轮
#   pwsh -File scripts/watch-car.ps1 -DryRun    # 只记日志不发送（首次部署用）
#   pwsh -File scripts/watch-car-selftest.ps1   # 引擎自测（不需要车）

param(
  [switch]$DryRun,
  # ── 测试钩子（自测用，正常跑不要传）──
  [string]$StateFile = '',    # 覆盖状态文件路径
  [string]$StatusFile = '',   # 从 JSON 文件读车况（不给就走 HTTP）
  [string]$LogFile = '',      # 覆盖日志路径
  [string]$ApiBase = '',      # 覆盖 API 地址
  [string]$CarName = '',      # 覆盖车名（省一次 /cars 请求）
  [int]$FailThreshold = 3,            # 连续失败几轮才推「服务挂了」
  # ⚠️ **v0.238.0（ADR #153）**：持续状态告警（未锁车 / 车窗未关）的**结论**从服务端取。
  #   自测用罐头文件（不给就走 HTTP ⇒ 读服务端那个端点）。
  [string]$ContinuousAlertsFile = '',   # 从 JSON 文件读「未锁车 / 车窗未关」的结论（自测用；不给就走 HTTP）
  [string]$BriefFile = '',   # 从 JSON 文件读充电简报（自测用；不给就走 HTTP）
  [switch]$BriefPushFail,    # 测试钩子：模拟 Hermes 推送失败（自测用）
  [string]$BatteryBriefFile = '',   # 从 JSON 文件读电池体检报告（自测用；不给就走 HTTP）
  [switch]$BatteryBriefPushFail,   # 测试钩子：模拟电池报告推送失败（自测用）
  [string]$EnergyPeriodFile = '',   # 从 JSON 文件读用车时段结论（自测用；不给就走 HTTP）
  [switch]$EnergyPeriodPushFail,   # 测试钩子：模拟用车时段结论推送失败（自测用）
  [string]$ChargeCostFile = '',    # 从 JSON 文件读充电成本账单（自测用；不给就走 HTTP）
  [switch]$ChargeCostPushFail      # 测试钩子：模拟充电成本推送失败（自测用）
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$Root       = Split-Path -Parent $PSScriptRoot
$EnvFile    = Join-Path $Root '.env'
if (-not $StateFile) { $StateFile = Join-Path $Root 'scripts/.watch-car-state.json' }
if (-not $LogFile)   { $LogFile   = Join-Path $Root 'scripts/.watch-car.log' }

# ── 读配置：真实环境变量优先于 .env ────────────────────────────────
# 环境变量优先的好处：临时改配置不用动 .env（测试、临时换通道都用它）。
function Get-EnvValue([string]$key, [string]$default = '') {
  $fromEnv = [Environment]::GetEnvironmentVariable($key, 'Process')
  if ($fromEnv) { return $fromEnv }
  if (-not (Test-Path $EnvFile)) { return $default }
  $line = Select-String -Path $EnvFile -Pattern "^$([regex]::Escape($key))=(.*)$" -EA SilentlyContinue |
    Select-Object -First 1
  if (-not $line) { return $default }
  $v = ($line.Matches[0].Groups[1].Value).Trim()
  if ($v) { return $v } else { return $default }
}

if (-not $ApiBase) { $ApiBase = Get-EnvValue 'WATCH_API_BASE' 'http://127.0.0.1:8090' }
$ApiToken   = Get-EnvValue 'API_TOKEN'
$CarId      = Get-EnvValue 'WATCH_CAR_ID' '1'
$HermesTo   = Get-EnvValue 'WATCH_HERMES_TARGET' 'feishu'
$HermesBin  = Get-EnvValue 'HERMES_BIN' (Join-Path $env:LOCALAPPDATA 'hermes\bin\hermes.exe')

# ── 周期性充电简报（v0.111.0）────────────────────────────────────
#
# ⚠️ **分工**：这里管「**什么时候发**」（通知策略，与「开着多久才提醒」同类），
# 服务端管「**这个区间的数是多少、正文怎么写**」（判定 + 文案）。
# ⇒ 脚本**只转述**服务端的 title / body，不自己拼任何数字（ADR #41）。
$BriefEnabled = Get-EnvValue 'WATCH_BRIEF_ENABLED' '1'
$BriefPeriod  = Get-EnvValue 'WATCH_BRIEF_PERIOD' '7d'
if ($BriefPeriod -notin @('7d', '30d', 'month', 'all')) { $BriefPeriod = '7d' }
$BriefWeekday = 1
$BriefHour    = 9
$briefWdRaw = Get-EnvValue 'WATCH_BRIEF_WEEKDAY' '1'
if ($briefWdRaw -match '^\d+$') { $BriefWeekday = [int]$briefWdRaw }
if ($BriefWeekday -lt 1 -or $BriefWeekday -gt 7) { $BriefWeekday = 1 }
$briefHourRaw = Get-EnvValue 'WATCH_BRIEF_HOUR' '9'
if ($briefHourRaw -match '^\d+$') { $BriefHour = [int]$briefHourRaw }
if ($BriefHour -lt 0 -or $BriefHour -gt 23) { $BriefHour = 9 }

# ── 周期性电池体检报告（v0.191.0）────────────────────────────────
#
# ⚠️ **月度**，不是周度：电池健康**一个月才动一点** ⇒ 每周推是噪音
# （告警风暴同款：用户会直接静音 ⇒ 通道作废）。
#
# ⚠️ **分工**与充电简报同款（ADR #41）：这里管「**什么时候发**」，
#   服务端管「**正文怎么写**」（`/battery_report`）⇒ 脚本**只转述**。
$BatteryBriefEnabled = Get-EnvValue 'WATCH_BATTERY_BRIEF_ENABLED' '1'
$BatteryBriefDay = 1
$batBriefDayRaw = Get-EnvValue 'WATCH_BATTERY_BRIEF_DAY' '1'
if ($batBriefDayRaw -match '^\d+$') { $BatteryBriefDay = [int]$batBriefDayRaw }
# ⚠️ 几号**钳到 1~28** ⇒ 每个月都有一天（29/30/31 号的月份会缺一天 ⇒ 少推一次）。
if ($BatteryBriefDay -lt 1 -or $BatteryBriefDay -gt 28) { $BatteryBriefDay = 1 }
$BatteryBriefHour = 9
$batBriefHourRaw = Get-EnvValue 'WATCH_BATTERY_BRIEF_HOUR' '9'
if ($batBriefHourRaw -match '^\d+$') { $BatteryBriefHour = [int]$batBriefHourRaw }
if ($BatteryBriefHour -lt 0 -or $BatteryBriefHour -gt 23) { $BatteryBriefHour = 9 }

# ── 每周一条用车时段结论（v0.230.0）────────────────────────────────
#
# ⚠️ **分工**与充电简报同款（ADR #41）：这里管「**什么时候发**」，
#   服务端管「**正文怎么写**」（/energy_period 的 title / body）⇒ 脚本**只转述**。
#
# ⚠️ **为什么默认报「上周」**：周一上午「本周」才过了几个小时 ⇒ 报它多半是
#   「没有可比行程」⇒ 等于没推 ⇒ 所以窗口固定 last_week（上周一 → 本周一）。
#
# ⚠️ 默认 **周一 10:00**（充电简报是 09:00）⇒ 同一分钟不连着来两条。
$EnergyPeriodEnabled = Get-EnvValue 'WATCH_ENERGY_PERIOD_ENABLED' '1'
$EnergyPeriodWindow  = Get-EnvValue 'WATCH_ENERGY_PERIOD_WINDOW' 'last_week'
if ($EnergyPeriodWindow -notin @('week', 'last_week', 'month')) { $EnergyPeriodWindow = 'last_week' }
$EnergyPeriodWeekday = 1
$epWdRaw = Get-EnvValue 'WATCH_ENERGY_PERIOD_WEEKDAY' '1'
if ($epWdRaw -match '^\d+$') { $EnergyPeriodWeekday = [int]$epWdRaw }
if ($EnergyPeriodWeekday -lt 1 -or $EnergyPeriodWeekday -gt 7) { $EnergyPeriodWeekday = 1 }
$EnergyPeriodHour = 10
$epHourRaw = Get-EnvValue 'WATCH_ENERGY_PERIOD_HOUR' '10'
if ($epHourRaw -match '^\d+$') { $EnergyPeriodHour = [int]$epHourRaw }
if ($EnergyPeriodHour -lt 0 -or $EnergyPeriodHour -gt 23) { $EnergyPeriodHour = 10 }

# ── 充电成本账单（v0.233.0 阶段③第 3 轮）──────────────────────────────
#
# ⚠️ **分工**与充电简报同款（ADR #41）：这里管「**什么时候发**」，
#   服务端管「**正文怎么写**」（/charge_cost 的 title / body）⇒ 脚本**只转述**。
#
# ⚠️ **只报「已经走完」的那一段** ⇒ 周报 = 上周、月报 = 上月；
#   **进行中的 week / month 不推**（数字会变、且与用车小结讲的是同一段时间 ⇒ 等于半张报表）。
#
# ⚠️ 默认 **周一 11:00**（充电简报 09:00、用电时段结论 10:00）⇒ 同一周里三条各占一个钟点，
#   不会在同一分钟连着来。
$ChargeCostEnabled = Get-EnvValue 'WATCH_CHARGE_COST_ENABLED' '1'
$ChargeCostWeekday = 1
$ccWdRaw = Get-EnvValue 'WATCH_CHARGE_COST_WEEKDAY' '1'
if ($ccWdRaw -match '^\d+$') { $ChargeCostWeekday = [int]$ccWdRaw }
if ($ChargeCostWeekday -lt 1 -or $ChargeCostWeekday -gt 7) { $ChargeCostWeekday = 1 }
$ChargeCostHour = 11
$ccHourRaw = Get-EnvValue 'WATCH_CHARGE_COST_HOUR' '11'
if ($ccHourRaw -match '^\d+$') { $ChargeCostHour = [int]$ccHourRaw }
if ($ChargeCostHour -lt 0 -or $ChargeCostHour -gt 23) { $ChargeCostHour = 11 }
$ChargeCostMonthDay = 1
$ccDayRaw = Get-EnvValue 'WATCH_CHARGE_COST_MONTH_DAY' '1'
if ($ccDayRaw -match '^\d+$') { $ChargeCostMonthDay = [int]$ccDayRaw }
# ⚠️ 几号**钳到 1~28** ⇒ 每个月都有一天（29/30/31 号的月份会缺一天 ⇒ 少推一次）。
if ($ChargeCostMonthDay -lt 1 -or $ChargeCostMonthDay -gt 28) { $ChargeCostMonthDay = 1 }
$ChargeCostMonthHour = 12
$ccmHourRaw = Get-EnvValue 'WATCH_CHARGE_COST_MONTH_HOUR' '12'
if ($ccmHourRaw -match '^\d+$') { $ChargeCostMonthHour = [int]$ccmHourRaw }
if ($ChargeCostMonthHour -lt 0 -or $ChargeCostMonthHour -gt 23) { $ChargeCostMonthHour = 12 }

# ⚠️ DryRun / 自测模式**不要求**令牌与 Hermes 可执行文件存在 ——
# 自测就是要能在没有 Hermes 的机器上跑。
if (-not $DryRun -and -not $StatusFile -and -not $ApiToken) {
  Write-Output "❌ .env 里没有 API_TOKEN，退出"; exit 1
}
if (-not $DryRun -and -not (Test-Path $HermesBin)) {
  Write-Output "❌ 找不到 Hermes 可执行文件: $HermesBin（可用环境变量 HERMES_BIN 指定）"
  exit 1
}

# ── 日志 ──────────────────────────────────────────────────────────
#
# ⚠️ **两个日志函数，不是一个** —— 这是 PowerShell 的一个真陷阱：
# 函数里 `Write-Output` 的内容会混进**返回值**。
# 如果 Send-Hermes 顺手把日志也 Write-Output 出去，
# 那么 `if (Send-Hermes ...)` 拿到的是「日志行 + true」的**数组**，
# 而非空数组在 `if` 里恒为真 ⇒ **推送失败也会被当成成功**，
# 于是告警被标记成「已告知」，用户永远收不到。
# 所以：会返回值的函数一律用 Write-LogQuiet（只写文件）。
function Format-LogLine([string]$msg) {
  "[{0}] {1}" -f (Get-Date -Format 'yyyy-MM-dd HH:mm:ss'), $msg
}

function Write-LogQuiet([string]$msg) {
  $line = Format-LogLine $msg
  try { Add-Content -LiteralPath $LogFile -Value $line -Encoding utf8 } catch { }
}

function Write-Log([string]$msg) {
  Write-Output (Format-LogLine $msg)
  Write-LogQuiet $msg
}

# ── 发送消息 ──────────────────────────────────────────────────────
# 用 --file 传正文：中文消息里有引号/括号，走命令行参数容易被 PowerShell 拆碎。
$MsgTmp = Join-Path ([System.IO.Path]::GetTempPath()) ("teslamate-msg-" + [guid]::NewGuid().ToString('N') + ".txt")

# 返回 $true = 送达（调用方据此决定要不要重试）。
function Send-Hermes([string]$subject, [string]$body) {
  if ($DryRun) {
    Write-LogQuiet "[DryRun] 标题: $subject"
    Write-LogQuiet "[DryRun] 正文: $body"
    Write-Host "[DryRun] $subject"
    return $true
  }
  try {
    Set-Content -LiteralPath $MsgTmp -Value $body -Encoding utf8
    # & 调 .exe；--quiet 只看退出码，成功时 stdout 无噪音
    & $HermesBin send --to $HermesTo --subject $subject --file $MsgTmp --quiet 2>&1 |
      ForEach-Object { if ($_ -match '\S') { Write-LogQuiet "  hermes: $_" } }
    if ($LASTEXITCODE -eq 0) {
      Write-LogQuiet "✅ 已推送[$HermesTo] $subject"
      return $true
    } else {
      Write-LogQuiet "❌ 推送失败[$HermesTo] 退出码=$LASTEXITCODE"
      return $false
    }
  } catch {
    Write-LogQuiet "❌ 推送异常: $($_.Exception.Message)"
    return $false
  } finally {
    Remove-Item -LiteralPath $MsgTmp -Force -EA SilentlyContinue
  }
}

# ── 安全取属性 ────────────────────────────────────────────────────
# API 对空值字段用了 omitempty（如没充电时就不返回 active_charge），
# 而 Set-StrictMode 下访问不存在的属性会直接报错，所以统一走这个取。
#
# ⚠️ 必须同时支持 **hashtable** 与 **PSCustomObject**：
# hashtable 的键**不在** `PSObject.Properties` 里（那是 Hashtable 自己的成员表），
# 只按 PSCustomObject 取会永远取不到 —— 状态文件读回来正是 hashtable。
function Get-Prop($obj, [string]$name, $default = $null) {
  if ($null -eq $obj) { return $default }
  if ($obj -is [System.Collections.IDictionary]) {
    if (-not $obj.Contains($name)) { return $default }
    $v = $obj[$name]
    if ($null -eq $v) { return $default }
    return $v
  }
  $p = $obj.PSObject.Properties[$name]
  if ($null -eq $p) { return $default }
  if ($null -eq $p.Value) { return $default }
  return $p.Value
}

# ── 状态文件：读 / 合并写 ─────────────────────────────────────────
#
# ⚠️ **合并写是这一版的核心修复**（旧版的第二个洞）。
#
# 旧版失败路径直接 `Set-Content` 一个只含两三个键的新对象，
# 把 `last_charging` / `last_tpms_alert` / `last_stale` / `last_fleet_*` 全冲掉 ——
# 于是服务恢复后第一轮会把这些**全部重推一遍**（用户看到「充电开始」紧接着「充电完成」）。
#
# 现在：读出旧状态 → 只覆盖本轮真的变的键 → 写回。
# 任何一个**没被本轮提到**的键都原样保留。
function ConvertTo-Hashtable($obj) {
  $h = @{}
  if ($null -eq $obj) { return $h }
  if ($obj -is [System.Collections.IDictionary]) {
    foreach ($k in $obj.Keys) { $h[[string]$k] = $obj[$k] }
    return $h
  }
  foreach ($p in $obj.PSObject.Properties) { $h[$p.Name] = $p.Value }
  return $h
}

function Read-State {
  if (-not (Test-Path -LiteralPath $StateFile)) { return @{} }
  try {
    $raw = Get-Content -LiteralPath $StateFile -Raw -Encoding utf8
    if (-not $raw) { return @{} }
    return ConvertTo-Hashtable ($raw | ConvertFrom-Json)
  } catch {
    Write-LogQuiet "⚠️ 状态文件读不了（当空处理）: $($_.Exception.Message)"
    return @{}
  }
}

function Save-State([hashtable]$patch) {
  $cur = Read-State
  foreach ($k in $patch.Keys) { $cur[$k] = $patch[$k] }
  try {
    ($cur | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $StateFile -Encoding utf8
  } catch {
    Write-LogQuiet "❌ 状态文件写失败: $($_.Exception.Message)"
  }
}

# 状态里的 `alerted` 是「已经告诉过用户」的条件集合（code → bool）。
function Get-Alerted($state) {
  $v = Get-Prop $state 'alerted' $null
  if ($null -eq $v) { return @{} }
  return ConvertTo-Hashtable $v
}

# ── 时间工具 ──────────────────────────────────────────────────────
# ⚠️ **v0.98.0：这里原先埋着一个整整 8 小时的时区 bug（已经真车发出过）。**
#
# 现象（2026-10-31 17:40 推送）：
#   「⚠ 爱车 车窗未关超过 30 分钟 …… 开着的是：左前窗、右前窗（自 10-31 09:35 起）」
#   —— 真实情况是 17:35 车刚停回家、17:40 推送，只开了 5 分钟。
#
# 真因（PowerShell 的一个真陷阱，三步错）：
#   ① 状态文件里存的是 **UTC** 时间戳（$nowIso = $nowUtc.ToString('o')，带 Z）。
#   ② `ConvertFrom-Json` 会把这种 ISO 串**变成 DateTime 对象**
#      （Kind=Utc，墙上时钟仍是 UTC 那 9:35）。
#   ③ 旧代码 `[string]$iso` **把它字符串化** ⇒ 时区信息在这一步被抹掉，
#      只剩 "10/31/2026 09:35:00" 这样的**墙上时钟**；
#      紧接着 `[datetimeoffset]::Parse(那个串)` **按本地时区**解释它
#      ⇒ 中国区（UTC+8）就整整差 **8 小时**。
#
#   ⇒ 计时器读回来的起点永远比真实起点早 8 小时
#   ⇒ 「持续 5 分钟」被算成「持续 5 + 480 = **485** 分钟」
#   ⇒ 「超过 30 分钟」这个阈值**从第一轮起就成立** ⇒ 阈值形同虚设
#   ⇒ 文案里的「自 XX 起」也是错的（真实 17:35 被说成 09:35）。
#
#   ⚠️ **受影响的不止车窗**：未锁车计时器走的是同一个函数
#      ⇒「🔓 已解锁超过 30 分钟」同样虚报 8 小时（10-31 16:45 那条也是假的）。
#
# 解法：**不再把时间戳字符串化**。
#   · DateTime 对象 ⇒ 直接用它的 Kind（Utc 按 UTC、Local 按本地）；
#   · 纯字符串（手改过的状态文件）⇒ 按 **UTC** 解释（我们写出去的就是 UTC）。
function ConvertTo-UtcInstant($value) {
  if ($null -eq $value) { return $null }
  if ($value -is [datetimeoffset]) { return ([datetimeoffset]$value).UtcDateTime }
  if ($value -is [datetime]) {
    $dt = [datetime]$value
    if ($dt.Kind -eq [System.DateTimeKind]::Unspecified) {
      # 没有时区信息的串：按 UTC 解释（脚本写出去的就是 UTC）
      return [datetime]::SpecifyKind($dt, [System.DateTimeKind]::Utc)
    }
    return $dt.ToUniversalTime()
  }
  try {
    $dto = [datetimeoffset]::Parse(
      [string]$value, [cultureinfo]::InvariantCulture,
      [System.Globalization.DateTimeStyles]::AssumeUniversal -bor
      [System.Globalization.DateTimeStyles]::AdjustToUniversal)
    return $dto.UtcDateTime
  } catch {
    return $null
  }
}

# ⚠️ **v0.238.0（ADR #153）**：Get-SinceMinutes **删掉了** ——
#   「持续了多久」现在由**服务端**算（脚本只读结论）⇒ 脚本里不该再有一份时长计算。

# 把状态里的起点转成**本地时间**文本（给推送文案用）。
#
# ⚠️ 必须走 ConvertTo-UtcInstant —— 直接 [string] + Parse 会再犯 8 小时那个错。
function Get-SinceLocalText($iso) {
  if ($null -eq $iso) { return '' }
  try {
    $utc = ConvertTo-UtcInstant $iso
    if ($null -eq $utc) { return '' }
    $local = ([datetimeoffset]::new([datetime]::SpecifyKind($utc, [System.DateTimeKind]::Utc))).ToLocalTime()
    return $local.ToString('MM-dd HH:mm')
  } catch {
    return ''
  }
}

# 本槽位的「计划时刻」与槽位号（周期性简报用）。
#
# 槽位 = 计划时刻那天的日期（yyyy-MM-dd）⇒ 一周一个槽位，
# 同一周里跑多少轮都撞同一个槽位 ⇒ 只推一次
# （防告警风暴 —— v0.77.0 的洞 ①：旧版越过阈值后每一轮都推，实测推了 97 次）。
#
# ⚠️ 计划时刻算的是**本周**里的那一天（周一为一周之始）：
#    没到点 ⇒ 不推；错过了点（机器当时关着）⇒ 补推一次
#    （漏报比晚报好 —— 正文里带着窗口边界，晚一点也能核对）。
function Get-BriefSlot([datetime]$now, [int]$weekday, [int]$hour) {
  $dow = [int]$now.DayOfWeek        # .NET：周日=0 … 周六=6
  $delta = ($dow + 6) % 7            # 距周一的天数（周一=0 … 周日=6）
  $weekStart = $now.Date.AddDays(-$delta)
  $dueAt = $weekStart.AddDays($weekday - 1).AddHours($hour)
  return [pscustomobject]@{ DueAt = $dueAt; Slot = $dueAt.ToString('yyyy-MM-dd') }
}

# 本槽位的「计划时刻」与槽位号（**周期性电池报告**用，月度）。
#
# 槽位 = 计划时刻那天的**年月**（yyyy-MM）⇒ 同一月里跑多少轮都撞同一个槽位
# ⇒ 只推一次（告警风暴同款 —— v0.77.0 的洞 ①：旧版每轮都推，实测推了 97 次）。
#
# ⚠️ 计划时刻算的是**本月**里的那一天：
#   没到点 ⇒ 不推；错过了点（机器当时关着）⇒ 补推一次
#   （漏报比晚报好 —— 正文里带着测量时刻，晚一点也能核对）。
function Get-MonthlySlot([datetime]$now, [int]$dayOfMonth, [int]$hour) {
  # ⚠️ **必须先回到「本月 1 号」** ——
  #    $now.Date 是**今天**（不是 1 号）⇒ 直接 AddDays(N-1) 会算成「今天 + N-1 天」
  #    ⇒ 本月 26 号配「26 号」会算成**下个月 21 号** ⇒ 永远不到点（本轮实测踩到）。
  $monthStart = $now.Date.AddDays(1 - $now.Day)
  $dueAt = $monthStart.AddDays($dayOfMonth - 1).AddHours($hour)
  return [pscustomobject]@{ DueAt = $dueAt; Slot = $dueAt.ToString('yyyy-MM') }
}

# ── 内容指纹（**内容级去重**用）────────────────────────────────────
#
# ⚠️ **为什么要有它**：槽位只能挡住「同一周推两次」；
#    挡不住「**换了槽位、内容却逐字相同**」——
#    例：连续两个上周都没充电 ⇒ 服务端渲染出的正文**一模一样**
#    ⇒ 车主会收到两条一模一样的消息（这就是「重复打扰」）。
#
# ⇒ 指纹进台账（状态文件里的 pushed_digests）⇒ 逐字相同就只推一次。
function Get-ContentDigest([string]$text) {
  $sha = [System.Security.Cryptography.SHA256]::Create()
  try {
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($text)
    return ([System.BitConverter]::ToString($sha.ComputeHash($bytes))).Replace('-', '').ToLower()
  } finally {
    $sha.Dispose()
  }
}

# 状态里「已经推过的内容指纹」台账（**所有周期性推送共用** ⇒ 跨主题也能判重复）。
function Get-PushedDigests($state) {
  $v = Get-Prop $state 'pushed_digests' $null
  if ($null -eq $v) { return @() }
  return @($v)
}

# 这份内容**是不是已经推过**（与之前推过的逐字相同）？
function Test-PushDigest([string]$digest) {
  if (-not $digest) { return $false }
  foreach ($d in (Get-PushedDigests (Read-State))) {
    if ([string]$d -eq $digest) { return $true }
  }
  return $false
}

# 登记一个刚推出去的指纹（台账只留最近 16 条 ⇒ 旧的自动过期）。
function Add-PushDigest([string]$digest, [string]$topic) {
  if (-not $digest) { return }
  $list = @(Get-PushedDigests (Read-State))
  $list = @($list | Where-Object { [string]$_ -ne $digest })
  $list += $digest
  if ($list.Count -gt 16) { $list = @($list[($list.Count - 16)..($list.Count - 1)]) }
  $patch = @{}
  $patch['pushed_digests'] = $list
  $patch["last_push_$topic"] = $digest
  Save-State $patch
}

# 推一条**充电成本账单**（周报 / 月报共用）。
#
# ⚠️ 返回 $true = **真的推了**（⇒ 用车时段那条让位）；$false = 没推。
function Push-ChargeCost([string]$windowKey, [string]$slot, [string]$slotKey, [string]$topic, [string]$file, [bool]$failHook) {
  $cc = $null
  if ($file) {
    try { $cc = Get-Content -LiteralPath $file -Raw -Encoding utf8 | ConvertFrom-Json } catch { $cc = $null }
  } else {
    try {
      $cc = Invoke-RestMethod -Uri "$ApiBase/api/v1/cars/$CarId/charge_cost?window=$windowKey" -Headers @{ Authorization = "Bearer $ApiToken" } -TimeoutSec 20
    } catch { $cc = $null }
  }
  if ($null -eq $cc) {
    # 取不到 ⇒ **不推、也不记槽位** ⇒ 下一轮再试（没拿到就没告知）。
    Write-LogQuiet "⏳ 充电成本账单取不到（下一轮再试）"
    return $false
  }
  # ⚠️ **有没有内容**（服务端给的 billable_sessions ⇒ 不是脚本自己算的）：
  #    窗口里没有算得出费用的充电 ⇒ **不推**（推了是噪音），但**要记槽位**。
  $billable = 0
  $b = Get-Prop $cc 'billable_sessions' $null
  if ($null -ne $b) { $billable = [int]$b }
  if ($billable -le 0) {
    $ccPatch = @{}
    $ccPatch[$slotKey] = $slot
    Save-State $ccPatch
    Write-LogQuiet "ℹ️ 充电成本账单：窗口里没有算得出费用的充电 ⇒ 不推送（已记槽位）"
    return $false
  }
  $ccTitle = [string](Get-Prop $cc 'title' '')
  $ccBody  = [string](Get-Prop $cc 'body' '')
  if (-not $ccTitle -or -not $ccBody) {
    # 服务端返回不完整 ⇒ 重试也不会变 ⇒ 不推、**记槽位**（否则每 5 分钟刷一行日志）。
    $ccPatch = @{}
    $ccPatch[$slotKey] = $slot
    Save-State $ccPatch
    Write-LogQuiet "⚠️ 充电成本账单缺标题或正文（服务端返回不完整）⇒ 不推送（已记槽位）"
    return $false
  }
  # ⚠️ **内容级去重**：正文与**之前推过的**逐字相同 ⇒ 重复打扰 ⇒ 不推（但记槽位）。
  $ccDigest = Get-ContentDigest ($ccTitle + [char]10 + $ccBody)
  if (Test-PushDigest $ccDigest) {
    $ccPatch = @{}
    $ccPatch[$slotKey] = $slot
    Save-State $ccPatch
    Write-LogQuiet "ℹ️ 充电成本账单：内容与之前推过的逐字相同 ⇒ 不推送（已记槽位）"
    return $false
  }
  $ccPushed = $false
  if ($failHook) {
    Write-LogQuiet "⚠️ [测试钩子] 模拟充电成本推送失败"
  } else {
    $ccPushed = Send-Hermes $ccTitle $ccBody
  }
  if ($ccPushed) {
    $ccPatch = @{}
    $ccPatch[$slotKey] = $slot
    Save-State $ccPatch
    Add-PushDigest $ccDigest $topic
    Write-LogQuiet "✅ 充电成本账单已推送（$slot，窗口 $windowKey）"
    return $true
  }
  # ⚠️ 推失败 ⇒ **不记槽位** ⇒ 下一轮重试（没送到 = 没告知）
  return $false
}

# ── 告警判定与推送（统一上升沿）──────────────────────────────────
#
# $Alerted 是 hashtable（引用类型），这里直接改它。
#
# 规则：
#   成立且没告诉过 → 推告警，标记为「已告知」
#   不成立且告诉过 → 推「已恢复」，取消标记
#   其它           → 什么都不做（**不重复推**）
#
# 推失败时**不**改标记 ⇒ 下一轮会重试（通知没送到用户就等于没告知）。
function Update-Alert(
  [hashtable]$Alerted, [string]$Code, [bool]$Active,
  [string]$Title, [string]$Body, [string]$RTitle, [string]$RBody
) {
  $was = $false
  if ($Alerted.ContainsKey($Code)) { $was = [bool]$Alerted[$Code] }
  if ($Active -and -not $was) {
    if (Send-Hermes $Title $Body) { $Alerted[$Code] = $true }
  } elseif ((-not $Active) -and $was) {
    if (Send-Hermes $RTitle $RBody) { $Alerted[$Code] = $false }
  }
}

# ── 故障码告警（按**码集合**判定，不只是「有没有」）─────────────────
#
# ⚠️ **v0.79.0：为什么不能直接用 Update-Alert 的布尔标记**：
#
#	布尔只能表达「有 / 没有」。而真实情况是
#	「旧码消失了、换了个新码」—— 布尔仍然是 true ⇒ **不会推**，
#	用户就错过了新故障码。
#	⇒ 这里把**码集合本身**存进状态，集合变了就推。
#
# ⚠️ 推的内容是**服务端给的原话**（摘要 + 指引）——
#    脚本不解释码的含义（那是反幻觉铁律）。
function Update-FaultCodeAlert(
  [hashtable]$Alerted, [string[]]$Codes,
  [string]$Title, [string]$Body, [string]$RTitle, [string]$RBody
) {
  $now = (($Codes | Sort-Object) -join '|')
  $was = ''
  if ($Alerted.ContainsKey('fault_code')) { $was = [string]$Alerted['fault_code'] }
  if ($now -ne '' -and $now -ne $was) {
    if (Send-Hermes $Title $Body) { $Alerted['fault_code'] = $now }
  } elseif ($now -eq '' -and $was -ne '') {
    if (Send-Hermes $RTitle $RBody) { $Alerted['fault_code'] = '' }
  }
}

# ═════════════════════════════════════════════════════════════════
# 一、拉车况
# ═════════════════════════════════════════════════════════════════
$st = $null
$fetchError = $null
if ($StatusFile) {
  try {
    $st = Get-Content -LiteralPath $StatusFile -Raw -Encoding utf8 | ConvertFrom-Json
  } catch {
    $fetchError = "读状态文件失败: $($_.Exception.Message)"
  }
} else {
  try {
    $hdr = @{ Authorization = "Bearer $ApiToken" }
    $st  = Invoke-RestMethod -Uri "$ApiBase/api/v1/cars/$CarId/status" -Headers $hdr -TimeoutSec 15
  } catch {
    $fetchError = $_.Exception.Message
  }
}

$prev      = Read-State
$alerted   = Get-Alerted $prev
$nowUtc    = (Get-Date).ToUniversalTime()
$nowIso    = $nowUtc.ToString('o')

# ═════════════════════════════════════════════════════════════════
# 二、取不到数据 —— 只推一次，**合并写**，不冲掉任何状态
# ═════════════════════════════════════════════════════════════════
if ($null -ne $fetchError) {
  Write-Log "❌ 取状态失败: $fetchError"

  $failCount = 1
  if ($prev.ContainsKey('fail_count')) { $failCount = [int]$prev['fail_count'] + 1 }

  # ⚠️ **只推一次**（旧版的第一个洞：`failCount -ge 3` 越过阈值后每轮都推 ⇒ 实测 97 次）。
  #    阈值只用来决定「什么时候第一次说」，不决定「说几次」。
  Update-Alert $alerted 'service_unreachable' ($failCount -ge $FailThreshold) `
    "⚠️ 车况服务取不到数据" `
    "已连续 $failCount 轮无法从服务器读取车况。`n请确认家里那台电脑开着、服务器在跑，以及手机上的 Tailscale 已连接。" `
    "✅ 车况服务已恢复" `
    "已重新读到车况数据，接下来继续盯着。"

  # ⚠️ **合并写**（旧版的第二个洞）：只更新失败计数与告警集合，
  #    `last_charging` / `unlocked_since` / `alerted` 里其它条件的标记**一个都不动**。
  Save-State @{
    fail_count    = $failCount
    alerted       = $alerted
    last_check_at = $nowIso
  }
  exit 2
}

# ═════════════════════════════════════════════════════════════════
# 三、读车况事实
# ═════════════════════════════════════════════════════════════════
$chargeInfo = Get-Prop $st 'active_charge'
$charging   = $null -ne $chargeInfo

# ── 车在动吗 ──────────────────────────────────────────────────────
# ⚠️ **v0.218.0**：「车窗未关」的提醒**只从「车停着开着」那一刻起算**。
#
# 行驶中开着窗是**常态**（热、开烟、透气）⇒ 把行驶的那 30 分钟也算进
# 「车窗未关超过 30 分钟」⇒ 推出来的是一条**噪音**
# （实测 2026-12-06：车 11:58 开出去，11:58:47 遥测报「左前窗/右前窗 PartiallyOpen」
#  ⇒ 12:01 计时器就启动了 ⇒ 而那条提醒的建议写的是「**停在露天**的话记得关窗」）。
#
# ⚠️ 这个事实由**服务端**给（/status 的 moving_now）⇒ 本脚本**不自己判**：
#   true = 在动；false = 停着；**没有这个字段 / null = 不知道**。
#
# ⚠️ 为什么**不能**用「有没有进行中的行程」（active_drive）当这个判据：
#   行程是「车**睡着才闭合**」的 ⇒ 车停着也可能「有进行中的行程」
#   （实测 2026-12-06：车 12:07:49 停下，那一趟直到采集器收工才闭合）
#   ⇒ 用它判「在动」⇒ 停着的车一直被当成在开 ⇒ 车窗提醒**永远不响**。
$movingRaw = Get-Prop $st 'moving_now' $null
$isMoving  = ($null -ne $movingRaw) -and ([bool]$movingRaw)
$isUnknown = $null -eq $movingRaw
$battery    = Get-Prop $st 'battery_level'
$addedKwh   = if ($charging) { Get-Prop $chargeInfo 'energy_added_kwh' } else { $null }
$tpmsAlert  = [bool](Get-Prop $st 'tpms_alert')
$dataStale  = [bool](Get-Prop $st 'data_stale')

# ⚠️ v0.22.0：Fleet 实时状态（四态）。
#
# 为什么推送脚本必须读它：
# 中国区的 refresh_token 是**一次性**的，授权过期后 Fleet **永远不会自己恢复** ——
# 锁车与实时胎压会**静默停更**，而这个脚本原本完全不读 Fleet 状态，
# 于是「锁没锁」这个车主第一诉求，可能一周都没人发现。
#
# unauthorized  → 不会自愈，要人工在服务器上重新授权
# unreachable  → 会自愈（退避重试中），但还是值得说一声
$fleetState = [string](Get-Prop $st 'fleet_state' 'ok')

if (-not $CarName) {
  $CarName = try {
    (Invoke-RestMethod -Uri "$ApiBase/api/v1/cars" -Headers @{ Authorization = "Bearer $ApiToken" } -TimeoutSec 10 |
      Where-Object { $_.id -eq [int]$CarId } | Select-Object -First 1).name
  } catch { "车辆" }
}
if (-not $CarName) { $CarName = "车辆" }

# ── 锁车状态：三态 ────────────────────────────────────────────────
# $null = **不知道**（没配凭据 / 拉取失败），**不等于**「没锁」。
$lockedRaw = Get-Prop $st 'locked' $null

# ⚠️ **v0.193.0（用户反馈 #226）**：**stale 的锁车状态当作「读不到」**。
#
# 服务端给 stale=true ⇒ 这个值是「车断线前的最后已知值」⇒ 可能早就锁好了
# ⇒ 拿它当**事实**会让「未锁车」计时器持续走 ⇒ 30 分钟后必推一条**假告警**
# （实测：车已锁好，却收到「已解锁超过 30 分钟」）。
#
# ⇒ stale 时**既不启动、也不清零**计时器（读不到 ≠ 已经好了 —— 这条规矩
#    原本就写在下面「三态处理」里，只是**锁车**这一项漏了）。
$lockedStale = [bool](Get-Prop $st 'locked_stale' $false)

# ── 车窗状态：三态 ────────────────────────────────────────────────
# ⚠️ 数组要显式 @() 包一层：PowerShell 函数返回空数组会被**解包成 $null**，
#    「全关」会被误判成「不知道」—— 那样计时器永远不结束。
$openWindows = $null
$owProp = $st.PSObject.Properties['open_windows']
if ($null -ne $owProp -and $null -ne $owProp.Value) {
  $openWindows = @($owProp.Value)
}

# ⚠️ **v0.194.0**：**陈旧的车窗结论当作「读不到」**。
#
# 车离线时，遥测给的是「车断线前的最后已知值」⇒ 用户后来关了窗，
# 而服务端还拿着断线前的「开着」当事实 ⇒ 拿它当事实 ⇒
# 「车窗未关」计时器持续走 ⇒ 30 分钟后必推一条**假告警**
# （与锁车同型 —— 用户反馈 #226 的同款风险）。
$windowsStale = [bool](Get-Prop $st 'open_windows_stale' $false)
# ⚠️ **v0.238.0（ADR #153）**：报给服务端的观测是**原值** ＋ stale 标志
#   （服务端自己判「读不到 / 旧值」⇒ 计时器保持不动 —— 判定不在这边）。
$openWindowsRaw = $openWindows
if ($windowsStale) {
  $openWindows = $null          # ⇒ 文案上当作「不知道」
}

# ═════════════════════════════════════════════════════════════════
# 四、持续状态告警（未锁车 / 车窗未关）：**结论由服务端给**（v0.238.0 · ADR #153）
# ═════════════════════════════════════════════════════════════════
#
# ⚠️ **判定只在服务端一处**（ADR #38）：
#   「开着多久了才该提醒」这条规则（什么时候起算 / 什么时候清零 / 什么时候跳过）
#   与那两个阈值（各 30 分钟）**现在全在服务端**（api/continuous_alerts.go）。
#   本脚本**只报观测、只读结论** —— 不再自己比任何阈值。
#
# ⚠️ 为什么观测由脚本报、而不是服务端自己取：
#   服务端也能自己取，但那就得把 /status 里「锁车 / 车窗 / 在不在动」的装配逻辑
#   **再抄一份**（连续状态是遥测 ＋ 轮询双源）⇒ 两份装配迟早漂
#   ⇒ 那正是本项目反复吃亏的病。脚本报的是**它这一轮读到的事实**（事实不是判定）。
#
# ⚠️ 计时器状态现在落在**服务端自己的表**里（tm_continuous_alert_state）
#   ⇒ 本脚本的状态文件里**不再有** unlocked_since / window_open_since
#   （留着就是两份事实源 ⇒ 迟早打架）。
$caRaw = $null
if ($ContinuousAlertsFile) {
  try {
    $caRaw = Get-Content -LiteralPath $ContinuousAlertsFile -Raw -Encoding utf8 | ConvertFrom-Json
  } catch { $caRaw = $null }
} else {
  try {
    $observe = @{
      locked             = $lockedRaw
      locked_stale       = $lockedStale
      open_windows       = $openWindowsRaw
      open_windows_stale = $windowsStale
      moving_now         = $movingRaw
    } | ConvertTo-Json -Depth 5
    $caRaw = Invoke-RestMethod -Uri "$ApiBase/api/v1/cars/$CarId/continuous_alerts" `
      -Method Post -Body $observe -ContentType 'application/json; charset=utf-8' `
      -Headers @{ Authorization = "Bearer $ApiToken" } -TimeoutSec 15
  } catch { $caRaw = $null }
}

# ── 服务端的结论（脚本只读它，不自己判）─────────────────────────
$ca = Get-Prop $caRaw 'conclusions' $null
$unlockedTimeout      = $false
$unlockedSince        = $null
$unlockedMinutes      = 0
$unlockTimeoutMinutes = 30
$windowOpenTimeout    = $false
$windowSince          = $null
$windowMinutes        = 0
$windowTimeoutMinutes = 30
$windowSkipped        = $false
$caProblem = ''
$caJudgeable = $false
if ($null -eq $ca) {
  # ⚠️ 服务端没给结论 ⇒ 这两条**不判**（也不推恢复）——
  #   推恢复就是**假成功**（条件翻转 ≠ 事实恢复，v0.78.0 修过的那类）。
  $caProblem = '服务端没给结论（这两条告警这轮不判）'
} else {
  $unlockedTimeout      = [bool](Get-Prop $ca 'unlocked_timeout' $false)
  $unlockedSince        = Get-Prop $ca 'unlocked_since' $null
  $unlockedMinutes      = [double](Get-Prop $ca 'unlocked_minutes' 0)
  $unlockTimeoutMinutes = [int](Get-Prop $ca 'unlock_timeout_minutes' 30)
  $windowOpenTimeout    = [bool](Get-Prop $ca 'window_open_timeout' $false)
  $windowSince          = Get-Prop $ca 'window_open_since' $null
  $windowMinutes        = [double](Get-Prop $ca 'window_open_minutes' 0)
  $windowTimeoutMinutes = [int](Get-Prop $ca 'window_timeout_minutes' 30)
  $windowSkipped        = [bool](Get-Prop $ca 'window_judgement_skipped' $false)
  if (-not [bool](Get-Prop $ca 'state_known' $true)) {
    # ⚠️ 服务端说「计时器状态读不到」⇒ 它**给不出结论** ⇒ 这两条**不判**
    #   （不许拿它给的布尔当真 —— 那是「不知道」，不是「没问题」）。
    $caProblem = '服务端的计时器状态读不到（这两条告警这轮不判）'
  } else {
    $caJudgeable = $true
  }
}

# ═════════════════════════════════════════════════════════════════
# 五、逐条判定（上升沿 + 恢复闭环）
# ═════════════════════════════════════════════════════════════════

# ── 充电 ──
# 「开始充电 / 充电结束」也是一对**上升沿**：false→true 推开始，true→false 推结束。
# 首轮不推（车在你装脚本时就在充电，不等于「刚刚开始充电」）。
$chargingKnown = $prev.ContainsKey('last_charging')
$socNow = if ($null -ne $battery) { "$battery%" } else { "未知" }
$prevBat = Get-Prop $prev 'last_battery'
$socPrev = if ($null -ne $prevBat) { "$prevBat%" } else { "未知" }
$prevAdded = Get-Prop $prev 'last_added_kwh'
$extra = if ($null -ne $prevAdded) { "`n充入 $([math]::Round([double]$prevAdded,1)) kWh" } else { "" }

# ⚠️ **v0.78.0：充电结束 ≠ 充电完成**。
#
# 旧版不管充到哪儿，结束一律说「✅ 充电完成」。
# 实测本机最近一次（2026-10-28，Tesla 超充）：54% → 80%，充电上限 100% ——
# **根本没充满**，旧版却说「完成」。
#
# 这和 v0.76.0 修掉的「车端拒绝过的事被报成已下发」是同一类错：**假成功**。
# 用户看到「完成」就不会再看第二眼，而真正需要知道「为什么没充满」的时刻被错过了。
#
# 结局由**服务端**判定（当时的上限 + 收尾曲线），文案也由服务端给 ——
# 这里只把结局翻译成标题，**不自己编结论**（三处各写一份文案，迟早漂移）。
$outcome     = Get-Prop $st 'charge_outcome' $null
$outcomeKind = [string](Get-Prop $outcome 'outcome' '')
$outcomeText = [string](Get-Prop $outcome 'detail' '')

$endTitle = switch ($outcomeKind) {
  'complete'    { "✅ $CarName 充到上限" }
  # ⚠️ v0.79.0：「充到上限**附近**」—— 收尾时电流降下来了，
  #    但没有那场会话**当时**的上限，不能说「充到上限了」。
  'tapered'     { "✅ $CarName 充到上限附近" }
  'ended_early' { "🔌 $CarName 充电提前结束" }
  'interrupted' { "⚠️ $CarName 充电中断" }
  'no_power'    { "⚠️ $CarName 充电中断（充电桩没供电）" }
  # ⚠️ 「结束」而不是「完成」—— 没有依据就不能说「完成」。
  default       { "🔌 $CarName 充电结束" }
}
# 服务端没给结论（老服务端 / 没数据）⇒ 只报事实，**绝不说「完成」**。
$endBody = if ($outcomeText) { $outcomeText } else { "当前电量 $socPrev$extra" }

Update-Alert $alerted 'charging' ($charging -and $chargingKnown) `
  "🔌 $CarName 开始充电" `
  "当前电量 $socNow`n充电结束会通知你。" `
  $endTitle `
  $endBody

# ── 充电停住了（v0.222.0）───────────────────────────────────────────
#
# ⚠️ **分工**：判定与文案都在**服务端**（api/charge_stall.go）⇒
#   这里只读 charge_stall 这块（stalled / outcome / detail / advice）
#   ⇒ 脚本**不自己判**「停没停」（ADR #38 / ADR #41）。
#
# ⚠️ 「上升沿 + 恢复闭环」：停住时推一次；又开始充了推一条「充电恢复」。
#   （与「充电开始 / 充电结束」那对一样，不许重复推。）
$stall       = Get-Prop $st 'charge_stall' $null
$stalled     = ($null -ne $stall) -and ([bool](Get-Prop $stall 'stalled' $false))
$stallKind   = [string](Get-Prop $stall 'outcome' '')
$stallDetail = [string](Get-Prop $stall 'detail' '')
$stallAdvice = [string](Get-Prop $stall 'advice' '')
# 正文 = 服务端给的**事实行** ＋ 服务端给的**下一步**（客户端一个字都不自己拼）。
$stallBody = if ($stallDetail) { $stallDetail } else { [string](Get-Prop $stall 'verdict' '') }
if ($stallAdvice) { $stallBody = "$stallBody`n$stallAdvice" }
$stallTitle = switch ($stallKind) {
  'no_power' { "⚠️ $CarName 充电停住了（桩没供电）" }
  default    { "⚠️ $CarName 充电停住了" }
}
Update-Alert $alerted 'charge_stall' $stalled `
  $stallTitle `
  $stallBody `
  "✅ $CarName 充电恢复" `
  "车端又开始充电了。"

# ── 胎压 ──
$tpmsDetail = Get-Prop $st 'tpms_alert_detail' ''
$wheels = @(Get-Prop $st 'tpms_alert_wheels' @())
$wheelsText = if ($wheels.Count -gt 0) { $wheels -join '、' } else { "未知" }
Update-Alert $alerted 'tpms' $tpmsAlert `
  "⚠️ $CarName 胎压异常 · 建议检查" `
  "$tpmsDetail`n异常轮胎：$wheelsText`n可能是漏气或胎压异常，建议尽快检查。" `
  "✅ $CarName 胎压已恢复正常" `
  "胎压已回到正常范围，检查过就好。"

# ── 故障码（v0.79.0，Fleet Telemetry）─────────────────────────────
#
# ⚠️ **反幻觉**：码的含义由**服务端**给（摘要 + 指引），脚本**原样转述**，
#    不自己解释、不按字母猜。
$tel = Get-Prop $st 'telemetry' $null
$telEver = $false
$activeCodes = @()
$codeLines = @()
$telHint = ''
if ($null -ne $tel) {
  $telEver = [bool](Get-Prop $tel 'ever_connected' $false)
  $telHint = [string](Get-Prop $tel 'hint' '')
  $allAlerts = @(Get-Prop $tel 'alerts' @())
  foreach ($a in ($allAlerts | Where-Object { [bool](Get-Prop $_ 'active' $false) })) {
    $code = [string](Get-Prop $a 'code' '')
    if (-not $code) { continue }
    $activeCodes += $code
    $summary = [string](Get-Prop $a 'summary' '')
    $codeLines += "- $code　$summary"
  }
}
$codeBody = if ($codeLines.Count -gt 0) { ($codeLines -join "`n") } else { "" }
if ($telHint) { $codeBody = "$codeBody`n$telHint" }
Update-FaultCodeAlert $alerted $activeCodes `
  "⚠️ $CarName 故障码 · 需要检查" `
  "$codeBody" `
  "✅ $CarName 故障码已消除" `
  "车已经不再报故障码了。"

# ⚠️ 遥测**从来没接上**时，必须**明说**「拿不到故障码」——
#    默默不推 = 用户以为车没故障 = **假安全**。
#
# ⚠️ 只在服务端**给得出**遥测块时才判断；
#    老服务端没有这个块 ⇒ 什么都不说（不是「没接上」，是「这个功能还没有」）。
if ($null -ne $tel) {
  Update-Alert $alerted 'telemetry_never' (-not $telEver) `
    "ℹ️ $CarName 故障码还没接上" `
    "遥测（Fleet Telemetry）还没接入，车况页会显示「故障码暂无数据」。`n接入之后，有故障码会主动推给你。" `
    "✅ $CarName 故障码已接入" `
    "遥测已接入，之后车报故障码会主动告诉你。"
}

# ── 数据过期 ──
$ageH = Get-Prop $st 'data_age_hours' 0
Update-Alert $alerted 'data_stale' $dataStale `
  "ⓘ $CarName 数据已 $ageH 小时未更新" `
  "车辆长时间没有上报数据。`n车停着不动属正常；若你人在外地，也可能是网络不通，请留意。" `
  "✅ $CarName 车况数据已恢复更新" `
  "车辆又开始上报数据了。"

# ── 停着不动还低电量（v0.162.0）────────────────────────────────────────
#
# ⚠️ **判定在服务端**：/status 的 low_battery_parked 才是结论
#   （api/alerts.go 的 EvaluateLowBattery：低电量 ＋ 不在充电 ＋ 没有正在跑的行程
#     ＋ 车况数据 ≥2 小时没更新 ⇒ 车在停着）。
#   ⇒ 这个脚本**不自己比阈值** ⇒ App 的角标与这条飞书提醒**同一个口径**（ADR #38）。
#
# ⚠️ 为什么值得单独推一条：App 的角标要用户自己打开才看得到，
#   而「车停着不动 ＋ 电量只剩 10%」这种状态**放着不管会亏电**。
$lowParked = [bool](Get-Prop $st 'low_battery_parked' $false)
$lowSocLimit = Get-Prop $st 'low_battery_soc' 0
$socText = if ($null -ne $battery) { "$battery%" } else { "电量未知" }
$limitText = if ($lowSocLimit -gt 0) { "（低于 $lowSocLimit% 的警戒线）" } else { "" }
Update-Alert $alerted 'low_battery_parked' $lowParked `
  "🔋 $CarName 停着不动，$socText" `
  "车已经 $ageH 小时没有上报数据，$socText$limitText。`n如果暂时不用车，找个地方插上充电桩，免得亏电。" `
  "✅ $CarName 不再是「停着不动还低电量」" `
  "车已经动起来，或电量已经补上来了。"

# ── 天气提醒（v0.164.0）─────────────────────────────────────────────────
#
# ⚠️ **判定在服务端**：/status 的 weather_risk 才是结论
#   （api/weather.go：未来两天里有「值得打扰」的天气才给结论 —— 常态天气一律不推）。
#   ⇒ 这个脚本**不自己比温度、不自己翻译天气词**
#   ⇒ 与 App / Hermes 同一口径（ADR #38 / #41 / #79）。
$wr = Get-Prop $st 'weather_risk' $null
$weatherAlert = ($null -ne $wr) -and [bool](Get-Prop $wr 'alert' $false)
Update-Alert $alerted 'weather_risk' $weatherAlert `
  "🌧 $CarName $((Get-Prop $wr 'what' ''))" `
  "$((Get-Prop $wr 'advice' ''))`n（$((Get-Prop $wr 'city' '')) · 未来两天预报）" `
  "✅ $CarName 天气提醒已解除" `
  "未来两天没有需要特别留意的天气了。"

# ── 哨兵警报（v0.168.0）────────────────────────────────────────────────
#
# ⚠️ **判定在服务端**：/status 的 sentry_alarm 才是结论
#   （api/alerts.go 的 EvaluateSentryAlert：官方枚举里的 panic = 警报触发）。
#   ⇒ 这个脚本**不自己认状态词** ⇒ 与 App / Hermes 同一口径（ADR #38 / #41）。
$sentryAlarm = [bool](Get-Prop $st 'sentry_alarm' $false)
Update-Alert $alerted 'sentry_alarm' $sentryAlarm `
  "🚨 $CarName 哨兵警报触发了" `
  "车上的哨兵模式触发了警报（有人在动车 / 车被撬）。`n请尽快去看一眼。" `
  "✅ $CarName 哨兵警报已解除" `
  "哨兵状态已回到正常。"

# ── Fleet 授权失效 ──
Update-Alert $alerted 'fleet_unauthorized' ($fleetState -eq 'unauthorized') `
  "🔑 $CarName Tesla 授权已失效 · 锁车状态已停更" `
  "实时状态拿不到了（一次性令牌过期，重试也不会成功）。`n请在服务器上重新授权：scripts/tesla-authorize.ps1`n在此之前，App 里的锁车状态与实时胎压都不可信。" `
  "✅ $CarName Tesla 授权已恢复" `
  "实时状态重新开始更新，锁车与胎压都可信了。"

# ── Fleet 连不上 ──
Update-Alert $alerted 'fleet_unreachable' ($fleetState -eq 'unreachable') `
  "📡 $CarName 暂时连不上 Tesla 云端" `
  "实时状态暂时取不到（会自己恢复）。`n锁车与实时胎压显示的是最后一次成功获取的数据。" `
  "✅ $CarName 已重新连上 Tesla 云端" `
  "实时状态已恢复更新。"

# ── 服务恢复（取数失败那条的闭环）──
Update-Alert $alerted 'service_unreachable' $false `
  "⚠️ 车况服务取不到数据" `
  "已连续多轮无法从服务器读取车况。" `
  "✅ 车况服务已恢复" `
  "已重新读到车况数据，接下来继续盯着。"

# ── 未锁车超时 / 车窗未关超时（**结论由服务端给** · ADR #153）──
#
# ⚠️ 服务端**没给结论**时，这两条**一条都不推**（连「已恢复」也不推）——
#   推恢复就是**假成功**（条件翻转 ≠ 事实恢复，v0.78.0 修过的那类）。
if (-not $caJudgeable) {
  Write-LogQuiet "ℹ️ 未锁车 / 车窗未关这两条判定跳过（服务端没给结论 ⇒ 不推、也不推恢复）"
} else {
  # ── 未锁车超时 ──
  $unlockedSinceText = Get-SinceLocalText $unlockedSince
  Update-Alert $alerted 'unlocked_timeout' $unlockedTimeout `
    "🔓 $CarName 已解锁超过 $unlockTimeoutMinutes 分钟" `
    "从 $unlockedSinceText 起一直没上锁。`n如果已经停好了，回 App 点一下「锁车」就行。" `
    "✅ $CarName 车已锁好" `
    "锁车状态恢复正常。"

  # ── 车窗未关超时 ──
  $windowText = if ($openWindows -and $openWindows.Count -gt 0) { $openWindows -join '、' } else { "未知" }
  $windowSinceText = Get-SinceLocalText $windowSince
  # ⚠️ **v0.238.0（ADR #153）**：**「该不该判」这件事现在由服务端说**
  #   （车在动 / 不知道在不在动 ⇒ 整条跳过 · ADR #128）
  #   ⇒ 脚本不再自己判「在不在动」（那也是判定）。
  #   跳过时既不推告警、**也不推「已关好」** ⇒ 不会在行驶中推出一条假的恢复。
  if ($windowSkipped) {
    Write-LogQuiet "ℹ️ 车窗告警判定跳过（服务端说：车在动 / 不知道在不在动）"
  } else {
    Update-Alert $alerted 'window_open_timeout' $windowOpenTimeout `
      "⚠️ $CarName 车窗未关超过 $windowTimeoutMinutes 分钟" `
      "开着的是：$windowText（自 $windowSinceText 起）。`n停在露天的话记得关窗。" `
      "✅ $CarName 车窗已关好" `
      "车窗状态恢复正常。"
  }
}

# ═════════════════════════════════════════════════════════════════
# 五之二、周期性充电简报（v0.111.0）
# ═════════════════════════════════════════════════════════════════
#
# 定时任务使命里有一格是「周期性健康报告」——
# 这里把它落地：**到点就把一段充电简报推给用户**。
#
# ⚠️ **脚本只转述**：标题与正文都是服务端给的（api/charge_brief.go），
#    这里**不自己拼**任何数字或文案（同一句话只能有一份，ADR #41）。
try {
  $briefOn = ($BriefEnabled -eq '1' -or $BriefEnabled -eq 'true' -or $BriefEnabled -eq 'yes')
  if ($briefOn) {
    $nowLocal = Get-Date
    $slotInfo = Get-BriefSlot $nowLocal $BriefWeekday $BriefHour
    $lastSlot = [string](Get-Prop $prev 'last_brief_slot' '')
    if ($nowLocal -ge $slotInfo.DueAt -and $lastSlot -ne $slotInfo.Slot) {
      $brief = $null
      if ($BriefFile) {
        try { $brief = Get-Content -LiteralPath $BriefFile -Raw -Encoding utf8 | ConvertFrom-Json }
        catch { $brief = $null }
      } else {
        try {
          $brief = Invoke-RestMethod -Uri "$ApiBase/api/v1/cars/$CarId/charge_brief?period=$BriefPeriod" `
            -Headers @{ Authorization = "Bearer $ApiToken" } -TimeoutSec 15
        } catch { $brief = $null }
      }
      if ($null -eq $brief) {
        # 取不到 ⇒ **不推、也不记槽位** ⇒ 下一轮再试（没拿到就没告知）。
        Write-LogQuiet "⏳ 充电简报取不到（下一轮再试）"
      } else {
        $bCount = 0
        $c = Get-Prop $brief 'count' $null
        if ($null -ne $c) { $bCount = [int]$c }
        if ($bCount -le 0) {
          # 窗口里没有充电记录 ⇒ **不推**（推了是噪音），
          # 但**要记槽位** —— 否则每 5 分钟重试一次（告警风暴同款）。
          Save-State @{ last_brief_slot = $slotInfo.Slot }
          Write-LogQuiet "ℹ️ 充电简报：窗口内没有充电记录 ⇒ 不推送（已记槽位）"
        } else {
          $bTitle = [string](Get-Prop $brief 'title' '')
          $bBody  = [string](Get-Prop $brief 'body' '')
          if ($bTitle -and $bBody) {
            $pushed = $false
            if ($BriefPushFail) {
              # 测试钩子：模拟 Hermes 推送失败（自测用）。
              Write-LogQuiet "⚠️ [测试钩子] 模拟推送失败"
            } else {
              $pushed = Send-Hermes $bTitle $bBody
            }
            if ($pushed) {
              Save-State @{ last_brief_slot = $slotInfo.Slot }
              Write-LogQuiet "✅ 充电简报已推送（区间 $BriefPeriod，$bCount 次）"
            }
            # ⚠️ 推失败 ⇒ **不记槽位** ⇒ 下一轮重试（没送到 = 没告知）
          } else {
            Write-LogQuiet "⚠️ 充电简报缺标题或正文（服务端返回不完整）⇒ 不推送"
          }
        }
      }
    }
  }
} catch {
  Write-LogQuiet "⚠️ 充电简报分支异常: $($_.Exception.Message)"
}

# ═════════════════════════════════════════════════════════════════
# 五之三、周期性电池体检报告（v0.191.0）
# ═════════════════════════════════════════════════════════════════
#
# 定时任务使命 §2.2 的另一半（「周期性健康报告：电池健康度（SOH）变化趋势」）：
# 这里把它落地 —— **每月**到点就把一段电池体检报告推给用户。
#
# ⚠️ **脚本只转述**：标题与正文都是服务端给的（api/battery_report.go），
#    这里**不自己拼**任何数字或文案（ADR #41）。
try {
  $batBriefOn = ($BatteryBriefEnabled -eq '1' -or $BatteryBriefEnabled -eq 'true' -or $BatteryBriefEnabled -eq 'yes')
  if ($batBriefOn) {
    $nowLocal = Get-Date
    $slotInfo = Get-MonthlySlot $nowLocal $BatteryBriefDay $BatteryBriefHour
    $lastSlot = [string](Get-Prop $prev 'last_battery_brief_slot' '')
    if ($nowLocal -ge $slotInfo.DueAt -and $lastSlot -ne $slotInfo.Slot) {
      $bat = $null
      if ($BatteryBriefFile) {
        try { $bat = Get-Content -LiteralPath $BatteryBriefFile -Raw -Encoding utf8 | ConvertFrom-Json }
        catch { $bat = $null }
      } else {
        try {
          $bat = Invoke-RestMethod -Uri "$ApiBase/api/v1/cars/$CarId/battery_report" `
            -Headers @{ Authorization = "Bearer $ApiToken" } -TimeoutSec 20
        } catch { $bat = $null }
      }
      if ($null -eq $bat) {
        # 取不到 ⇒ **不推、也不记槽位** ⇒ 下一轮再试（没拿到就没告知）。
        Write-LogQuiet "⏳ 电池体检报告取不到（下一轮再试）"
      } else {
        $bTitle = [string](Get-Prop $bat 'title' '')
        $bBody  = [string](Get-Prop $bat 'body' '')
        if ($bTitle -and $bBody) {
          # ⚠️ **这台车还没有满充记录 ⇒ 不推**（推了是噪音）
          #    ⇒ 但**要记槽位** —— 否则每 5 分钟重试一次（告警风暴同款）。
          if ($bBody -match '还没有满充记录') {
            Save-State @{ last_battery_brief_slot = $slotInfo.Slot }
            Write-LogQuiet "ℹ️ 电池体检报告：这台车还没有满充记录 ⇒ 不推送（已记槽位）"
          } else {
            $pushed = $false
            if ($BatteryBriefPushFail) {
              # 测试钩子：模拟 Hermes 推送失败（自测用）。
              Write-LogQuiet "⚠️ [测试钩子] 模拟电池报告推送失败"
            } else {
              $pushed = Send-Hermes $bTitle $bBody
            }
            if ($pushed) {
              Save-State @{ last_battery_brief_slot = $slotInfo.Slot }
              Write-LogQuiet "✅ 电池体检报告已推送（$($slotInfo.Slot)）"
            }
            # ⚠️ 推失败 ⇒ **不记槽位** ⇒ 下一轮重试（没送到 = 没告知）
          }
        } else {
          Write-LogQuiet "⚠️ 电池体检报告缺标题或正文（服务端返回不完整）⇒ 不推送"
        }
      }
    }
  }
} catch {
  Write-LogQuiet "⚠️ 电池体检报告分支异常: $($_.Exception.Message)"
}

# ═════════════════════════════════════════════════════════════════
# 五之四、充电成本账单（v0.233.0 阶段③第 3 轮）：周报（上周）＋ 月报（上月）
# ═════════════════════════════════════════════════════════════════
#
# 「这段时间充电花了多少钱」⇒ **只报「已经走完」的那一段**：
#   · week / month 是**进行中**的窗口（数字会变、且与用车小结讲的是同一段时间）
#     ⇒ **不推**（推了是半张报表 ⇒ 噪音）；
#   · last_week / last_month 才是**已经走完**的 ⇒ 周报 / 月报各一条。
#
# ⚠️ **脚本只转述**：标题与正文都是服务端给的（api/charge_cost.go 的 title / body）
#    ⇒ 这里**不自己拼**任何句子、任何数字（ADR #41）。
#
# ⚠️ **推不推由四件事一起决定**（ADR #149）：
#    ① **槽位**：同一周 / 同一月只推一次（与充电简报、电池报告、用电时段同款机制）；
#    ② **有没有内容**：窗口里没有算得出费用的充电 ⇒ **不推**（推了是噪音），但**记槽位**；
#    ③ **内容级去重**：正文与**之前推过的**逐字相同 ⇒ **不推**（重复打扰），但**记槽位**；
#    ④ **别和用车小结重复打扰**：同一轮里两条都到期 ⇒ **只推一条**（充电成本优先）。
#
# ⚠️ **推失败 ⇒ 不记槽位** ⇒ 下一轮重试（没送到 = 没告知）。
#
# ⚠️ 这一段**排在用电时段结论之前** —— 因为「让位」要靠它先把 $ccWeekPushed 立起来。
$ccWeekPushed = $false
try {
  $ccOn = ($ChargeCostEnabled -eq '1' -or $ChargeCostEnabled -eq 'true' -or $ChargeCostEnabled -eq 'yes')
  if ($ccOn) {
    $nowLocal = Get-Date
    # 周报：**每周一次**的槽位（与用电时段结论同一套槽位函数 ⇒ 一周一个槽位 ⇒ 同一周不重复推）。
    $ccWeekSlot = Get-BriefSlot $nowLocal $ChargeCostWeekday $ChargeCostHour
    # 月报：**月度**的槽位（与电池报告同一套 ⇒ 一月一个槽位）。
    $ccMonthSlot = Get-MonthlySlot $nowLocal $ChargeCostMonthDay $ChargeCostMonthHour
    $lastCcWeek  = [string](Get-Prop $prev 'last_charge_cost_week_slot' '')
    $lastCcMonth = [string](Get-Prop $prev 'last_charge_cost_month_slot' '')
    $ccWeekDue  = ($nowLocal -ge $ccWeekSlot.DueAt  -and $lastCcWeek  -ne $ccWeekSlot.Slot)
    $ccMonthDue = ($nowLocal -ge $ccMonthSlot.DueAt -and $lastCcMonth -ne $ccMonthSlot.Slot)
    if ($ccWeekDue) {
      $ccWeekPushed = Push-ChargeCost 'last_week' $ccWeekSlot.Slot 'last_charge_cost_week_slot' 'charge_cost_week' $ChargeCostFile $ChargeCostPushFail
      if ($ccMonthDue) {
        if ($ccWeekPushed) {
          # 周报推过了 ⇒ **月报让位**（记槽位、不补推）—— 否则同一轮里连着来两条。
          $ccPatch = @{}
          $ccPatch['last_charge_cost_month_slot'] = $ccMonthSlot.Slot
          Save-State $ccPatch
          Write-LogQuiet "ℹ️ 充电成本月报：本轮已推周报 ⇒ 让位（已记槽位，不补推）"
        } else {
          # ⚠️ 周报这一轮**没推成**（取不到 / 没内容 / 推失败）⇒ 月报照常推
          #    （这一轮只发出了一条消息 ⇒ 不算打扰）。
          Push-ChargeCost 'last_month' $ccMonthSlot.Slot 'last_charge_cost_month_slot' 'charge_cost_month' $ChargeCostFile $ChargeCostPushFail | Out-Null
        }
      }
    } elseif ($ccMonthDue) {
      Push-ChargeCost 'last_month' $ccMonthSlot.Slot 'last_charge_cost_month_slot' 'charge_cost_month' $ChargeCostFile $ChargeCostPushFail | Out-Null
    }
  }
} catch {
  Write-LogQuiet "⚠️ 充电成本账单分支异常: $($_.Exception.Message)"
}

# ═════════════════════════════════════════════════════════════════
# 五之五、每周一条用车时段结论（v0.230.0）
# ═════════════════════════════════════════════════════════════════
#
# 「这段时间开得费不费电」⇒ **每周一条**（周一上午，报**上周**那一周）。
#
# ⚠️ **脚本只转述**：标题与正文都是服务端给的（api/energy_period.go 的 title / body）
#    ⇒ 这里**不自己拼**任何句子（ADR #41）。
#
# ⚠️ **没有结论 ⇒ 不推**（推了是噪音），但**要记槽位**
#    —— 否则每 5 分钟重试一次（告警风暴同款）。
try {
  $epOn = ($EnergyPeriodEnabled -eq '1' -or $EnergyPeriodEnabled -eq 'true' -or $EnergyPeriodEnabled -eq 'yes')
  if ($epOn) {
    $nowLocal = Get-Date
    # 复用**每周一次**的槽位函数（周一为一周之始 ⇒ 一周一个槽位 ⇒ 同一周不重复推）。
    $epSlot = Get-BriefSlot $nowLocal $EnergyPeriodWeekday $EnergyPeriodHour
    $lastEpSlot = [string](Get-Prop $prev 'last_energy_period_slot' '')
    if ($ccWeekPushed -and $nowLocal -ge $epSlot.DueAt -and $lastEpSlot -ne $epSlot.Slot) {
      # ⚠️ **同一轮里两条「上周」的消息会连着来** ⇒ 只推一条：
      #    **充电成本优先**（车主的直接问题）⇒ 用车时段**让位**（记槽位、不补推；
      #    App 记录页那张卡仍然看得到这一周的结论）。
      Save-State @{ last_energy_period_slot = $epSlot.Slot }
      Write-LogQuiet "ℹ️ 用车时段结论：本轮已推充电成本账单 ⇒ 让位（已记槽位，不补推）"
    } elseif ($nowLocal -ge $epSlot.DueAt -and $lastEpSlot -ne $epSlot.Slot) {
      $ep = $null
      if ($EnergyPeriodFile) {
        try { $ep = Get-Content -LiteralPath $EnergyPeriodFile -Raw -Encoding utf8 | ConvertFrom-Json }
        catch { $ep = $null }
      } else {
        try {
          $ep = Invoke-RestMethod -Uri "$ApiBase/api/v1/cars/$CarId/energy_period?window=$EnergyPeriodWindow" `
            -Headers @{ Authorization = "Bearer $ApiToken" } -TimeoutSec 20
        } catch { $ep = $null }
      }
      if ($null -eq $ep) {
        # 取不到 ⇒ **不推、也不记槽位** ⇒ 下一轮再试（没拿到就没告知）。
        Write-LogQuiet "⏳ 用车时段结论取不到（下一轮再试）"
      } else {
        # ⚠️ **v0.231.0（实测修正）**：服务端的 caveat 有**两种**，含义完全不同：
        #   ① 这一段**确实没有行程**（total_trips = 0）⇒ 「这段时间还没有行程记录」；
        #   ② **开了车，但没有任何一趟 ≥ 20 公里**（total_trips > 0）⇒
        #      「这段时间没有 ≥ 20 公里的可比行程 ⇒ 不下结论」。
        # 原来只判「caveat 非空」⇒ **两种都不推** ⇒ 第 ② 种会**永久静默**：
        # 车明明开了（App 里能看到「上周 12 趟」），飞书却一周都不提 ⇒ 通道信息缺失。
        # ⇒ 现在按**服务端给的趟数**区分：只有「确实没有行程」才不推（推了是噪音）；
        #   「开了车但没有可比长途」⇒ **照推**（正文是服务端原文，明说为什么给不出结论）。
        # ⚠️ 脚本只读服务端的**趟数**与**原文**，不自己判定语义、不改一个字（ADR #41）。
        $epCaveat = [string](Get-Prop $ep 'caveat' '')
        $epTrips = 0
        $epTripsRaw = Get-Prop $ep 'total_trips' $null
        if ($null -ne $epTripsRaw) { $epTrips = [int]$epTripsRaw }
        if ($epCaveat -and $epTrips -le 0) {
          # 这一段**确实没有行程** ⇒ **不推**（推了是噪音），
          # 但**要记槽位** —— 否则每 5 分钟重试一次。
          Save-State @{ last_energy_period_slot = $epSlot.Slot }
          Write-LogQuiet "ℹ️ 用车时段结论：这段时间确实没有行程 ⇒ 不推送（已记槽位）"
        } else {
          $epTitle = [string](Get-Prop $ep 'title' '')
          $epBody  = [string](Get-Prop $ep 'body' '')
          if ($epTitle -and $epBody) {
            # ⚠️ **v0.231.0（实测修正）**：槽位去重之外再加一道**内容级去重**。
            #   2026-12-11 实测踩到：改 WEEKDAY/HOUR ⇒ 槽位变了 ⇒ **同一周被推了两次同内容**。
            #   指纹 = 窗口 key ＋ 摘要（**服务端原文**）⇒ 同一窗口的内容稳定 ⇒ 指纹稳定。
            #   ⇒ 内容逐字相同 ⇒ 不重复推（但**记新槽位**，免得下一轮又来比）。
            $epFp = ([string](Get-Prop $ep 'window_key' '')) + '|' + ([string](Get-Prop $ep 'summary' ''))
            $lastEpFp = [string](Get-Prop $prev 'last_energy_period_fingerprint' '')
            if ($epFp -eq $lastEpFp) {
              Save-State @{ last_energy_period_slot = $epSlot.Slot }
              Write-LogQuiet "ℹ️ 用车时段结论：内容与上次推送逐字相同 ⇒ 不重复推送（已记槽位）"
            } else {
              $epPushed = $false
              if ($EnergyPeriodPushFail) {
                # 测试钩子：模拟 Hermes 推送失败（自测用）。
                Write-LogQuiet "⚠️ [测试钩子] 模拟用车时段结论推送失败"
              } else {
                $epPushed = Send-Hermes $epTitle $epBody
              }
              if ($epPushed) {
                Save-State @{ last_energy_period_slot = $epSlot.Slot; last_energy_period_fingerprint = $epFp }
                # ⚠️ **v0.233.0（合并阶段③时补）**：内容指纹**同时**进共用台账（`pushed_digests`）
                #    ⇒ **充电成本那条**若与本条**逐字相同** ⇒ 它不推（重复打扰）⇒ 两边的去重口径合流。
                #    （阶段②那条「窗口 key ＋ 摘要」指纹保留 ⇒ 同一窗口的重复推送照样被挡。）
                Add-PushDigest (Get-ContentDigest ($epTitle + [char]10 + $epBody)) 'energy_period'
                Write-LogQuiet "✅ 用车时段结论已推送（$($epSlot.Slot)，窗口 $EnergyPeriodWindow）"
              }
              # ⚠️ 推失败 ⇒ **不记槽位** ⇒ 下一轮重试（没送到 = 没告知）
            }
          } else {
            Write-LogQuiet "⚠️ 用车时段结论缺标题或正文（服务端返回不完整）⇒ 不推送"
          }
        }
      }
    }
  }
} catch {
  Write-LogQuiet "⚠️ 用车时段结论分支异常: $($_.Exception.Message)"
}

# ═════════════════════════════════════════════════════════════════
# 六、存新状态（合并写）
# ═════════════════════════════════════════════════════════════════
Save-State @{
  last_charging     = $charging
  last_battery      = $battery
  last_added_kwh    = if ($charging) { $addedKwh } else { Get-Prop $prev 'last_added_kwh' }
  # ⚠️ **v0.238.0（ADR #153）**：计时器状态**归服务端**了 ⇒ 这两项**不再由脚本记**
  #   （留着就是两份事实源 ⇒ 迟早打架）。写成 null ⇒ 把老状态文件里的残留清掉。
  unlocked_since    = $null
  window_open_since = $null
  alerted           = $alerted
  fail_count        = 0
  last_check_at     = $nowIso
}

$unlockedM = 0; if ($null -ne $unlockedMinutes) { $unlockedM = [math]::Round([double]$unlockedMinutes, 1) }
$windowM = 0;    if ($null -ne $windowMinutes)    { $windowM = [math]::Round([double]$windowMinutes, 1) }
# ⚠️ **v0.217.0**：锁车 / 车窗的值**可能是旧值**（车睡着 ⇒ Fleet 拉不到 ⇒ 缓存冻结
#    ⇒ 服务端把它标 stale）⇒ 日志里要标出来
#    ⇒ 否则「未锁=False(持续0分钟)」会被读成「车锁好了」—— 其实是**不知道**。
$lockedTag = if ($lockedStale) { '[旧值]' } else { '' }
$windowTag = if ($windowsStale) { '[旧值]' } else { '' }
# ⚠️ **v0.218.0**：把「车在动吗」这个判定也印出来 ——
#   「车窗未关」的计时**只在停着时起算** ⇒ 日志里看不到它 ⇒ 事后无法复盘。
$movingTag = if ($isUnknown) { '不知道' } elseif ($isMoving) { '在动' } else { '停着' }
$mark = (($alerted.Keys | Sort-Object) -join ',')
# ⚠️ 这里**必须**用 ${}：PowerShell 的变量名可以含中文，
#    写成 "$unlockedM分钟" 会被解析成变量 `$unlockedM分钟`（不存在）⇒ 直接报错。
#    同款陷阱在 Kotlin 模板里也咬过两次（"$s.stopCount"）。
$caTag = if ($caProblem) { "[$caProblem]" } else { '' }
Write-Log "本轮结束：充电=$charging 电量=$battery 胎压告警=$tpmsAlert 数据过期=$dataStale fleet=$fleetState 未锁=$unlockedTimeout(持续${unlockedM}分钟)$lockedTag 车窗=$windowOpenTimeout(持续${windowM}分钟)$windowTag 车在动=$movingTag 故障码=$($activeCodes.Count) 遥测接入=$telEver 判定=$caTag 已告知=[$mark]"
