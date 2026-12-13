#!/usr/bin/env pwsh
# 主动通知引擎自测（v0.77.0）
#
# 为什么需要它：
#   这个脚本的价值全在「**什么时候推、什么时候不推**」上，
#   而这件事**在正常运行时几乎测不出来** ——
#   你得先让服务挂掉、再让它恢复、再让车解锁超过半小时…
#   这些都是「等一天也不一定遇到一次」的场景。
#
#   于是把它做成**桩驱动**：用 JSON 文件喂车况、用独立进程跑脚本、
#   从日志里数「推了几条」。每个洞一组断言，跑完几秒钟。
#
# 守的四个洞（对应 watch-car.ps1 顶部的说明）：
#   ① 告警风暴 —— 同一问题连着 5 轮，只该推 **1** 次
#   ② 状态丢失 —— 服务挂掉期间，别的状态不许被冲掉
#   ③ 没有闭环 —— 恢复时必须推一条「已恢复」
#   ④ 该提醒的不提醒 —— 未锁车 / 车窗未关 超时要提醒，且要能恢复
#   ⑤ 读不到 ≠ 关掉 —— 状态未知时计时器不许重置
#
# 用法：pwsh -NoProfile -File scripts/watch-car-selftest.ps1
# 退出码：0 = 全过，1 = 有失败

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$ScriptDir = $PSScriptRoot
$WatchCar  = Join-Path $ScriptDir 'watch-car.ps1'
if (-not (Test-Path -LiteralPath $WatchCar)) {
  Write-Output "❌ 找不到 watch-car.ps1（期望在 $ScriptDir）"
  exit 1
}

# 用当前 pwsh 的可执行文件跑子进程 ——
# 必须**独立进程**：watch-car.ps1 失败时会 `exit 2`，
# 同进程调用会把整个自测一起带走。
$Pwsh = (Get-Process -Id $PID).Path

$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("teslamate-watch-selftest-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $Tmp -Force | Out-Null

$StateFile  = Join-Path $Tmp 'state.json'
$StatusFile = Join-Path $Tmp 'status.json'
$LogFile    = Join-Path $Tmp 'watch.log'
$BriefFile  = Join-Path $Tmp 'brief.json'
# ⚠️ **v0.238.0（ADR #153）**：持续状态告警（未锁车 / 车窗未关）的**结论**罐头脑
#   （与服务端 JSON 同形）—— 判定搬回服务端 ⇒ 自测喂「服务端说什么」。
$AlertsFile = Join-Path $Tmp 'continuous-alerts.json'
# ⚠️ **v0.191.0**：电池体检报告的罐头（与服务端 JSON 同形）。
$BatteryBriefFile = Join-Path $Tmp 'battery-brief.json'
# ⚠️ **v0.230.0**：用车时段结论的罐头（与服务端 JSON 同形）。
$EnergyPeriodFile = Join-Path $Tmp 'energy-period.json'
# ⚠️ **v0.233.0**：充电成本账单的罐头（与服务端 JSON 同形）。
$ChargeCostFile = Join-Path $Tmp 'charge-cost.json'

# ⚠️ **默认关掉简报**（v0.111.0）：否则「今天是周一 12 点」时它会自己到点，
# 把下面 23 个场景的「只推了 N 条」断言全搅了
# ⇒ 简报的场景（24 起）自己再打开。
$env:WATCH_BRIEF_ENABLED = '0'
# ⚠️ **v0.191.0**：电池体检报告也是**默认关掉**（同上 ——
# 它默认「每月 1 号 09:00」，自测跑到那天就会自己到点 ⇒ 把下面的断言全搅了）。
$env:WATCH_BATTERY_BRIEF_ENABLED = '0'
# ⚠️ **v0.230.0**：用车时段结论也**默认关掉**（同上 —— 它默认「周一 10:00」，
#   自测跑到那天就会自己到点 ⇒ 把下面的断言全搅了）⇒ 它的场景自己再打开。
$env:WATCH_ENERGY_PERIOD_ENABLED = '0'
# ⚠️ **v0.233.0**：充电成本账单也**默认关掉**（同上 —— 它默认「周一 11:00」，
#   自测跑到那天就会自己到点 ⇒ 把下面的断言全搅了）⇒ 它的场景自己再打开。
$env:WATCH_CHARGE_COST_ENABLED = '0'

# 一个**必然连不上**的本地端口：模拟「家里那台电脑/服务挂了」。
$DeadApi = 'http://127.0.0.1:45999'

$script:Pass = 0
$script:Fail = 0

function Ok([string]$msg)   { $script:Pass++; Write-Host "  ✓ $msg" }
function No([string]$msg)   { $script:Fail++; Write-Host "  ✗ $msg" }

function Assert-True([bool]$cond, [string]$msg) {
  if ($cond) { Ok $msg } else { No $msg }
}

function Assert-Eq($expected, $actual, [string]$msg) {
  if ("$expected" -eq "$actual") { Ok "$msg（= $expected）" }
  else { No "$msg —— 期望 [$expected]，实际 [$actual]" }
}

# ── 喂一份车况 ────────────────────────────────────────────────────
function Set-Status([hashtable]$fields) {
  $base = @{
    car_id           = 1
    battery_level    = 55
    active_charge    = $null
    tpms_alert       = $false
    tpms_alert_wheels = @()
    tpms_alert_detail = ''
    data_stale       = $false
    data_age_hours   = 0
    fleet_state      = 'ok'
    locked           = $true
    open_windows     = @()
    # ⚠️ **v0.218.0**：默认「车停着」——「车窗未关」的计时只在停着时才起算
    #   （服务端给的 moving_now：true=在动 / false=停着 / 缺失或 null=不知道）。
    moving_now       = $false
  }
  foreach ($k in $fields.Keys) { $base[$k] = $fields[$k] }
  ($base | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $StatusFile -Encoding utf8
}

# ── 跑一轮 watch-car.ps1（独立进程）──────────────────────────────
#
# ⚠️ 这里**绝不能**删状态文件 ——
#    引擎的价值全在「跨轮记住什么」，删了状态就等于每次都是首轮，
#    测出来的东西毫无意义。要重置状态由各场景自己显式删。
function Invoke-Watch([switch]$UseHttp, [switch]$BriefFail, [switch]$BatteryFail, [switch]$EnergyFail, [switch]$ChargeCostFail) {
  $argv = @('-NoProfile', '-File', $WatchCar,
            '-StateFile', $StateFile, '-LogFile', $LogFile,
            # ⚠️ **v0.238.0（ADR #153）**：持续状态告警的结论来自**服务端**
            #   ⇒ 自测喂**罐头**（与服务端 JSON 同形）。
            '-ContinuousAlertsFile', $AlertsFile,
            '-DryRun', '-CarName', '测试车')
  if ($UseHttp) {
    # 走 HTTP，但指向一个连不上的端口 ⇒ 触发「取数失败」分支。
    $argv += @('-ApiBase', $DeadApi)
  } else {
    $argv += @('-StatusFile', $StatusFile)
  }
  # ⚠️ 简报喂**罐头的**（不连真服务器 ⇒ 断言不依赖真实数据，
  #    也不会真的推给用户 —— DryRun 只写日志）。
  # 文件不存在时脚本会记「取不到」⇒ 那正是场景 30 要测的。
  $argv += @('-BriefFile', $BriefFile)
  if ($BriefFail) {
    # 模拟 Hermes 推送失败（没送到 = 没告知 ⇒ 不该记槽位）。
    $argv += @('-BriefPushFail')
  }
  # ⚠️ **v0.191.0**：电池报告同理（罐头 + 失败钩子）。
  $argv += @('-BatteryBriefFile', $BatteryBriefFile)
  if ($BatteryFail) {
    $argv += @('-BatteryBriefPushFail')
  }
  # ⚠️ **v0.230.0**：用车时段结论同理（罐头 + 失败钩子）。
  $argv += @('-EnergyPeriodFile', $EnergyPeriodFile)
  if ($EnergyFail) {
    $argv += @('-EnergyPeriodPushFail')
  }
  # ⚠️ **v0.233.0**：充电成本账单同理（罐头 + 失败钩子）。
  $argv += @('-ChargeCostFile', $ChargeCostFile)
  if ($ChargeCostFail) {
    $argv += @('-ChargeCostPushFail')
  }
  # ⚠️ 子进程的 stderr 会被 2>&1 变成错误记录；ErrorActionPreference=Stop 下
  #    那可能被当成终止错误 —— 自测要的是「跑完」，不是「别出错」。
  $prevPref = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  try {
    $out = & $Pwsh @argv 2>&1
    $code = $LASTEXITCODE
  } finally {
    $ErrorActionPreference = $prevPref
  }
  return [pscustomobject]@{ code = $code; out = ($out | Out-String) }
}

# 安全取 JSON 字段：StrictMode 下访问不存在的属性会**抛错**，
# 而「字段不存在」在断言里是很正常的一种结果。
function Get-JsonProp($obj, [string]$name) {
  if ($null -eq $obj) { return $null }
  $p = $obj.PSObject.Properties[$name]
  if ($null -eq $p) { return $null }
  return $p.Value
}

# ── 数「推了几条」─────────────────────────────────────────────────
# ⚠️ 返回数组的函数在 PowerShell 里会被**解包** ——
#    空数组会变成 $null。调用处一律用 @() 包一层。
function Get-Pushes {
  $out = @()
  if (-not (Test-Path -LiteralPath $LogFile)) { return $out }
  foreach ($line in (Get-Content -LiteralPath $LogFile -Encoding utf8)) {
    if ($line -match '\[DryRun\] 标题: (.*)$') { $out += $Matches[1] }
  }
  return $out
}

function Count-Push([string[]]$pushes, [string]$pattern) {
  $n = 0
  foreach ($p in $pushes) { if ($p -match $pattern) { $n++ } }
  return $n
}

# 取推送**正文**。
#
# ⚠️ v0.78.0：结局判定在**服务端**，文案也由服务端给 ——
#    脚本只负责把结局翻译成标题。所以「说的是不是实话」要看正文，
#    光看标题不够。
function Get-Bodies {
  $out = @()
  if (-not (Test-Path -LiteralPath $LogFile)) { return $out }
  foreach ($line in (Get-Content -LiteralPath $LogFile -Encoding utf8)) {
    if ($line -match '\[DryRun\] 正文: (.*)$') { $out += $Matches[1] }
  }
  return $out
}

function Body-Contains([string[]]$bodies, [string]$pattern) {
  $n = 0
  foreach ($b in $bodies) { if ($b -match $pattern) { $n++ } }
  return $n
}

# 最后一条正文（= 结束那一轮说的）。
#
# ⚠️ 日志是**按行**写的，多行正文只有第一行带 "[DryRun] 正文:" 前缀 ——
#    所以断正文必须看**最后一条**，不能对全体做包含判断
#    （「开始充电」的正文里也有「当前电量」，会数成 2 条）。
function Get-LastBody {
  $all = @(Get-Bodies)
  if ($all.Count -eq 0) { return '' }
  return $all[-1]
}

# 喂一个充电结局（服务端算好的）。
function Set-ChargeOutcome([string]$kind, [string]$detail) {
  $oc = @{ outcome = $kind; detail = $detail; end_soc = 80; reached_limit = $false }
  Set-Status @{ charge_outcome = $oc }
}

# 走完一轮「正在充电 → 充电结束」的上升沿，返回这期间推过的所有标题。
#
# ⚠️ 需要**三轮**才走完一条完整的上升沿：
#   第 1 轮：正在充电（首轮不推，只记住 last_charging=true）
#   第 2 轮：还在充电（这时才知道「确实在充」⇒ 推「开始充电」）
#   第 3 轮：不充电了（true→false ⇒ 推「充电结束」）
#
# $kind 为空 ⇒ 模拟「老服务端 / 没数据」（status 里根本没有 charge_outcome）。
function Invoke-ChargeEnd([string]$kind, [string]$detail) {
  if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
  Reset-Log
  # 第 1 轮：正在充电（首轮不推）
  Set-Status @{ active_charge = @{ charge_id = 79; started_at = '2026-10-28T04:32:37Z'; energy_added_kwh = 12.5 } }
  Invoke-Watch | Out-Null
  # 第 2 轮：还在充电 ⇒ 推「开始充电」
  Invoke-Watch | Out-Null
  # 第 3 轮：充电结束 + 服务端算好的结局
  if ($kind) { Set-ChargeOutcome $kind $detail } else { Set-Status @{ active_charge = $null } }
  Invoke-Watch | Out-Null
  return @(Get-Pushes)
}

# 喂一份**罐头的**简报（与服务端 JSON 同形）。
#
# ⚠️ 窗口是「写死」的：断言要钉具体值（不钉「有没有 > N」）——
#    边界算错时那种断言会假绿（v0.98.0 的教训）。
function Set-Brief([int]$count) {
  $brief = @{
    car_name        = '测试车'
    period_label    = '近 7 天'
    server_timezone = 'Asia/Shanghai'
    key             = '7d'
    days            = 7
    window_start    = '2026-10-26T16:00:00Z'
    window_end      = '2026-11-02T06:26:00Z'
    count           = $count
    total_kwh       = 55.4
    dc_kwh          = 55.4
    dc_count        = 3
    dc_avg_min      = 34
    ac_kwh          = 0
    ac_count        = 0
    ac_avg_min      = $null
    last_full       = $null
    title           = '📊 测试车 · 近 7 天充电简报'
    body            = "窗口：2026-10-27 00:00 → 2026-11-02 06:26（服务器时区 Asia/Shanghai）`n充电 $count 次 · 充入 55.4 度"
  }
  ($brief | ConvertTo-Json -Depth 4) | Set-Content -LiteralPath $BriefFile -Encoding utf8
}

# ⚠️ **v0.191.0**：喂一份**罐头的**电池体检报告（与服务端 JSON 同形）。
#
# ⚠️ $hasData = $false ⇒ 正文说「这台车还没有满充记录」
#    ⇒ 脚本**不该推**（推了是噪音）⇒ 那一支要**记槽位**。
function Set-BatteryBrief([bool]$hasData) {
  $body = if ($hasData) {
    "电池健康：当前 83.1% · 11-21 实测" + [char]10 + "相对首测 98.8%"
  } else {
    "这台车还没有满充记录，电池健康给不出数。"
  }
  $brief = @{
    car_name        = '测试车'
    server_timezone = 'Asia/Shanghai'
    title           = '🔋 测试车 · 电池体检报告'
    body            = $body
    health_percent  = 83.14471301020407
  }
  ($brief | ConvertTo-Json -Depth 4) | Set-Content -LiteralPath $BatteryBriefFile -Encoding utf8
}

# 把状态文件里的**电池报告**槽位改成指定值（模拟「换了槽位」）。
function Set-BatteryBriefSlot([string]$slot) {
  $s = Read-StateJson
  if ($null -eq $s) { $s = [pscustomobject]@{} }
  $s | Add-Member -NotePropertyName 'last_battery_brief_slot' -NotePropertyValue $slot -Force
  ($s | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $StateFile -Encoding utf8
}

# 把状态文件里的简报槽位改成指定值（模拟「换了槽位」/「上次是别的周」）。
function Set-BriefSlot([string]$slot) {
  $s = Read-StateJson
  if ($null -eq $s) { $s = [pscustomobject]@{} }
  $s | Add-Member -NotePropertyName 'last_brief_slot' -NotePropertyValue $slot -Force
  ($s | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $StateFile -Encoding utf8
}

# ⚠️ **v0.230.0**：喂一份**罐头的**用车时段结论（与服务端 JSON 同形）。
#
# ⚠️ $hasConclusion = $false ⇒ 服务端给了 caveat（明说给不出结论）
#    ⇒ 脚本**不该推**（推了是噪音）⇒ 那一支要**记槽位**。
function Set-EnergyPeriod([bool]$hasConclusion, [int]$variant = 0) {
  # ⚠️ **v0.231.0**：$variant ≠ 0 ⇒ **换一份内容**（用来验「内容变了才推」）。
  $sum = if ($variant -eq 0) { '上周 23 趟 312 公里 · 58 度电' } else { "上周 23 趟 312 公里 · 58 度电（第 $variant 版）" }
  $body = if ($hasConclusion) {
    "窗口：2026-11-30 00:00 ~ 2026-12-07 00:00（Asia/Shanghai）" + [char]10 +
    "$sum" + [char]10 +
    "结论覆盖 4 趟（≥ 20 公里）" + [char]10 +
    "这段时间比同档基线低 3%"
  } else {
    "窗口：2026-11-30 00:00 ~ 2026-12-07 00:00（Asia/Shanghai）" + [char]10 +
    "这段时间还没有行程记录"
  }
  $ep = @{
    car_id           = 1
    window_key       = 'last_week'
    window_label     = '上周'
    window_start     = '2026-11-29T16:00:00Z'
    window_end       = '2026-12-06T16:00:00Z'
    server_timezone  = 'Asia/Shanghai'
    title            = '⚡ 测试车 · 上周用车能耗'
    body             = $body
    caveat           = if ($hasConclusion) { '' } else { '这段时间还没有行程记录' }
    summary          = $sum
    verdict          = if ($hasConclusion) { '这段时间比同档基线低 3%' } else { '' }
    # ⚠️ **v0.231.0**：服务端**总是**给趟数 ⇒ 脚本靠它区分 caveat 的两种（有没有行程）。
    total_trips      = if ($hasConclusion) { 23 } else { 0 }
  }
  ($ep | ConvertTo-Json -Depth 4) | Set-Content -LiteralPath $EnergyPeriodFile -Encoding utf8
}

# ⚠️ **v0.231.0**：第三档 —— **开了车，但没有任何一趟 ≥ 20 公里**
#   （服务端 caveat = 「没有可比行程」，但 total_trips > 0）
#   ⇒ 这种**必须推**（车确实开了 ⇒ 静默反而是信息缺失）。
function Set-EnergyPeriodShortTripsOnly {
  $body = "窗口：2026-11-30 00:00 ~ 2026-12-07 00:00（Asia/Shanghai）" + [char]10 +
    "上周 12 趟 45 公里 · 3 度电" + [char]10 +
    "这段时间没有 ≥ 20 公里的可比行程 ⇒ 不下结论"
  $ep = @{
    car_id           = 1
    window_key       = 'last_week'
    window_label     = '上周'
    window_start     = '2026-11-29T16:00:00Z'
    window_end       = '2026-12-06T16:00:00Z'
    server_timezone  = 'Asia/Shanghai'
    title            = '⚡ 测试车 · 上周用车能耗'
    body             = $body
    caveat           = '这段时间没有 ≥ 20 公里的可比行程 ⇒ 不下结论'
    summary          = '上周 12 趟 45 公里 · 3 度电'
    verdict          = ''
    total_trips      = 12
  }
  ($ep | ConvertTo-Json -Depth 4) | Set-Content -LiteralPath $EnergyPeriodFile -Encoding utf8
}

# 把状态文件里的**用车时段结论**槽位改成指定值（模拟「换了槽位」）。
function Set-EnergyPeriodSlot([string]$slot) {
  $s = Read-StateJson
  if ($null -eq $s) { $s = [pscustomobject]@{} }
  $s | Add-Member -NotePropertyName 'last_energy_period_slot' -NotePropertyValue $slot -Force
  ($s | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $StateFile -Encoding utf8
}

# ⚠️ **v0.233.0**：喂一份**罐头的**充电成本账单（与服务端 JSON 同形）。
#
# ⚠️ $hasBillable = $false ⇒ 窗口里没有算得出费用的充电（billable_sessions = 0）
#    ⇒ 脚本**不该推**（推了是噪音）⇒ 那一支要**记槽位**。
#
# ⚠️ $tag 不同 ⇒ 正文**逐字不同** ⇒ 用来测「换了槽位又推一条」与「内容级去重」。
function Set-ChargeCost([bool]$hasBillable, [string]$tag = '') {
  $lines = @()
  $lines += "窗口：2026-11-30 00:00 ~ 2026-12-07 00:00（Asia/Shanghai）"
  if ($hasBillable) {
    $lines += "上周 2 场 · 115.77 度 · 115.77 元"
    $lines += "· 12-06 12:09 充 62.00 度 · 62.00 元"
    $lines += "· 12-05 09:11 充 53.77 度 · 53.77 元"
  } else {
    $lines += "上周没有充电记录"
  }
  if ($tag) { $lines += "标记：$tag" }
  $cc = @{
    car_id             = 1
    window_key         = 'last_week'
    window_label       = '上周'
    window_start       = '2026-11-29T16:00:00Z'
    window_end         = '2026-12-06T16:00:00Z'
    server_timezone    = 'Asia/Shanghai'
    price_yuan_per_kwh = 1.0
    currency           = 'CNY'
    sessions           = if ($hasBillable) { 2 } else { 0 }
    billable_sessions  = if ($hasBillable) { 2 } else { 0 }
    unknown_sessions   = 0
    total_kwh          = if ($hasBillable) { 115.77 } else { $null }
    total_cost_yuan    = if ($hasBillable) { 115.77 } else { $null }
    summary            = if ($hasBillable) { '上周 2 场 · 115.77 度 · 115.77 元' } else { '上周没有充电记录' }
    caveat             = ''
    title              = '🔋 测试车 · 上周充电花费'
    body               = ($lines -join [char]10)
  }
  ($cc | ConvertTo-Json -Depth 4) | Set-Content -LiteralPath $ChargeCostFile -Encoding utf8
}

# 把状态文件里的**充电成本**槽位改成指定值（模拟「换了槽位」）。
function Set-ChargeCostSlot([string]$slot) {
  $s = Read-StateJson
  if ($null -eq $s) { $s = [pscustomobject]@{} }
  $s | Add-Member -NotePropertyName 'last_charge_cost_week_slot' -NotePropertyValue $slot -Force
  ($s | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $StateFile -Encoding utf8
}

# 喂一份**罐头的**持续状态告警结论（与服务端 JSON 同形）。
#
# ⚠️ **v0.238.0（ADR #153）**：判定搬回服务端了 ⇒ 计时规则（起算 / 清零 / 跳过）
#   与那两个阈值**不再由脚本算** ⇒ 自测改成「**服务端说什么，脚本就照做什么**」。
#   计时规则本身由**服务端的 Go 单测**钉住（api/continuous_alerts_test.go）。
#
# ⚠️ 这里**只喂结论**：脚本把事实报给服务端、服务端判完给结论，
#   中间那一段（观测 → 判定）由服务端单测守着（这里喂不到）。
function Set-Alerts([hashtable]$fields) {
  $c = @{
    unlock_timeout_minutes   = 30
    unlocked_timeout         = $false
    unlocked_since           = $null
    unlocked_minutes         = 0
    window_timeout_minutes   = 30
    window_open_timeout      = $false
    window_open_since        = $null
    window_open_minutes      = 0
    window_judgement_skipped = $false
    state_known              = $true
    observed_at              = (Get-Date).ToUniversalTime().ToString('o')
  }
  foreach ($k in $fields.Keys) { $c[$k] = $fields[$k] }
  $body = @{ car_id = 1; conclusions = $c }
  ($body | ConvertTo-Json -Depth 6) | Set-Content -LiteralPath $AlertsFile -Encoding utf8
}

function Reset-Log {
  if (Test-Path -LiteralPath $LogFile) { Remove-Item -LiteralPath $LogFile -Force }
}

function Read-StateJson {
  if (-not (Test-Path -LiteralPath $StateFile)) { return $null }
  return (Get-Content -LiteralPath $StateFile -Raw -Encoding utf8 | ConvertFrom-Json)
}

# ⚠️ **v0.238.0（ADR #153）**：Age-Timer 助手**删掉了** ——
#   计时器状态归**服务端**了 ⇒ 脚本的状态文件里不再有那两个起点
#   ⇒ 「把起点往前拨」这件事只能由**服务端**的表来拨（Go 单测守着）。

# 取最后一轮「本轮结束」里的某个计时器时长（分钟）。
#
# ⚠ 只看**最后一行**「本轮结束」—— 历史轮次会混进来。
# ⚠ v0.98.0：这条助手是为钉住「计时器被时区吃掉 8 小时」那个洞才加的
#    （旧断言只问「有没有超过 30 分钟」⇒ 31 分钟和 511 分钟**都算过** ⇒ 绿灯）。
function Get-LastElapsed([string]$label) {
  if (-not (Test-Path -LiteralPath $LogFile)) { return $null }
  $last = $null
  foreach ($line in (Get-Content -LiteralPath $LogFile -Encoding utf8)) {
    if ($line -match '本轮结束：') { $last = $line }
  }
  if ($null -eq $last) { return $null }
  $m = [regex]::Match($last, [regex]::Escape($label) + '=\w+\(持续([\d\.]+)分钟')
  if (-not $m.Success) { return $null }
  return [double]$m.Groups[1].Value
}
Write-Host "══ 推送引擎自测 ══"
# ⚠️ **v0.238.0（ADR #153）**：默认「服务端说：都还没到点」。
Set-Alerts @{}

# ═════════════════════════════════════════════════════════════════
# 场景 1：同一个问题连着 5 轮 —— 只该推 1 次（洞 ① 告警风暴）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 1：同一告警只推一次"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ tpms_alert = $true; tpms_alert_wheels = @('左后'); tpms_alert_detail = '左后 2.30 bar' }
1..5 | ForEach-Object { Invoke-Watch | Out-Null }
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '胎压异常') "连着 5 轮，胎压告警只推了 1 次"
Assert-Eq 1 $pushes.Count "本轮总共只推了 1 条（没有别的噪音）"

# ═════════════════════════════════════════════════════════════════
# 场景 2：问题恢复 —— 必须推一条「已恢复」（洞 ③ 没有闭环）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 2：恢复要闭环"
Set-Status @{ tpms_alert = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '胎压已恢复正常') "恢复后推了 1 条「已恢复」"
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '胎压已恢复正常') "恢复消息不会重复推"

# ═════════════════════════════════════════════════════════════════
# 场景 3：服务挂掉 —— 只推 1 次（洞 ①）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 3：服务挂掉只推一次"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
1..5 | ForEach-Object { Invoke-Watch -UseHttp | Out-Null }
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '车况服务取不到数据') "连挂 5 轮，只推了 1 次（旧版会推 5 次）"

# ═════════════════════════════════════════════════════════════════
# 场景 4：服务挂掉期间**不许冲掉别的状态**（洞 ② 状态丢失）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 4：失败不冲状态"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
# 先成功一轮：制造「胎压异常」这个已告知状态 + 未锁车计时
Set-Status @{ tpms_alert = $true; tpms_alert_wheels = @('左后'); tpms_alert_detail = '左后 2.30 bar'; locked = $false }
Invoke-Watch | Out-Null
$s = Read-StateJson
Assert-Eq $true (Get-JsonProp (Get-JsonProp $s 'alerted') 'tpms') "成功轮之后记住了「已告知胎压异常」"
Assert-Eq $null (Get-JsonProp $s 'unlocked_since') "成功轮之后**不记**未锁车计时（计时器归服务端了 · ADR #153）"

# 接着挂 3 轮
1..3 | ForEach-Object { Invoke-Watch -UseHttp | Out-Null }
$s = Read-StateJson
Assert-Eq $true (Get-JsonProp (Get-JsonProp $s 'alerted') 'tpms') "挂掉期间「已告知胎压异常」没被冲掉"
Assert-Eq $null (Get-JsonProp $s 'unlocked_since') "挂掉期间也不会冒出未锁车计时（那归服务端 · ADR #153）"
Assert-Eq 3 (Get-JsonProp $s 'fail_count') "失败计数被正确累加"

# ═════════════════════════════════════════════════════════════════
# 场景 5：服务恢复 —— 推「已恢复」，且**不重推**旧的胎压告警（洞 ② + ③）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 5：服务恢复的闭环"
Reset-Log
Set-Status @{ tpms_alert = $true; locked = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '车况服务已恢复') "服务恢复推了 1 条「已恢复」"
Assert-Eq 0 (Count-Push $pushes '胎压异常') "恢复后**没有**重推旧的胎压告警（状态没丢 ⇒ 不该重推）"

# ═════════════════════════════════════════════════════════════════
# 场景 6：未锁车超时（洞 ④）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 6：未锁车超时提醒（结论由服务端给 · ADR #153）"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ locked = $false }
Set-Alerts @{ unlocked_timeout = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '已解锁超过') "服务端说还没到点 —— 不该吵"

# 服务端说超时了（并给出起点与时长）
$sinceUtc = (Get-Date).ToUniversalTime().AddMinutes(-31).ToString('o')
Set-Alerts @{ unlocked_timeout = $true; unlocked_minutes = 31; unlocked_since = $sinceUtc }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '已解锁超过') "服务端说超时 —— 提醒 1 次"

Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '已解锁超过') "持续未锁 —— 不会重复提醒"

# ⚠️ 文案里的分钟数**必须来自服务端**（脚本不许自己写死一个数）
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Alerts @{ unlocked_timeout = $true; unlocked_minutes = 45; unlocked_since = $sinceUtc; unlock_timeout_minutes = 45 }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '已解锁超过 45 分钟') "阈值文案里的分钟数取自服务端（45，而不是脚本写死的 30）"

Set-Alerts @{ unlocked_timeout = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '车已锁好') "服务端说好了 —— 推「已恢复」"

# ═════════════════════════════════════════════════════════════════
# 场景 7：车窗未关超时（洞 ④）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 7：车窗未关超时提醒（结论由服务端给 · ADR #153）"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ open_windows = @('左前窗') }
Set-Alerts @{ window_open_timeout = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '车窗未关超过') "服务端说还没到点 —— 不该吵"

Set-Alerts @{ window_open_timeout = $true; window_open_minutes = 31; window_open_since = $sinceUtc }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '车窗未关超过') "服务端说超时 —— 提醒 1 次"

Set-Alerts @{ window_open_timeout = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '车窗已关好') "服务端说好了 —— 推「已恢复」"

# ═════════════════════════════════════════════════════════════════
# 场景 8：读不到 ≠ 关掉（计时器不许被重置）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 8：服务端给不出结论 ⇒ 两条都不判（也不推恢复）"
#
# ⚠️ **v0.238.0（ADR #153）**：这条规矩（读不到 ≠ 已经好了 ⇒ 计时保持不动）
#   现在是**服务端**的判定（api/continuous_alerts.go ＋ 它的 Go 单测钉住）。
#   脚本这边只剩一条：**服务端说给不出结论时，一条都不许推** ——
#   推「已恢复」就是**假成功**（条件翻转 ≠ 事实恢复，v0.78.0 修过的那类）。
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ locked = $false; open_windows = @('右前窗') }
Set-Alerts @{ unlocked_timeout = $true; window_open_timeout = $true }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '已解锁超过') "先按服务端的结论推一次未锁车"
Assert-Eq 1 (Count-Push $pushes '车窗未关超过') "先按服务端的结论推一次车窗未关"

# 现在服务端**给不出结论**（计时器状态读不到）⇒ 这两条**都不判**
Set-Alerts @{ unlocked_timeout = $true; window_open_timeout = $true; state_known = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '已解锁超过') "服务端没结论时**不许**再推未锁车告警"
Assert-Eq 0 (Count-Push $pushes '车已锁好') "服务端没结论时**不许**推「已锁好」（那是假成功）"
Assert-Eq 1 (Count-Push $pushes '车窗未关超过') "服务端没结论时**不许**再推车窗告警"
Assert-Eq 0 (Count-Push $pushes '车窗已关好') "服务端没结论时**不许**推「车窗已关好」（那是假成功）"

# ═════════════════════════════════════════════════════════════════
# 场景 9：首次运行不把「本来就在充电」当成「刚刚开始充电」
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 9：首轮不误报"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ active_charge = @{ charge_id = 66; started_at = '2026-10-27T01:00:00Z'; energy_added_kwh = 12.5 } }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '开始充电') "首轮不把「本来就在充电」说成「开始充电」"

# ═════════════════════════════════════════════════════════════════
# 场景 10~13：充电结局的四种说法（v0.78.0）
#
# 守的是通知通道里的**假成功**：
# 旧版不管充到哪儿，结束一律说「✅ 充电完成」。
# 实测本机最近一次（2026-10-28，Tesla 超充）只充到 **80%**，
# 旧版却说「完成」—— 用户看到「完成」就不会再看第二眼。
#
# ⚠️ **v0.79.0**：结局由服务端判（「结束电量 vs **当时**的上限」），
#    脚本只翻译标题 + 透传正文。
#    「没到充电上限」这句话**只有服务端在有当时的上限时才说**，
#    脚本这边只是原样透传，不自己判断。
# ═════════════════════════════════════════════════════════════════

Write-Host "── 场景 10：充到上限 ⇒ 说「充到上限」"
$pushes = @(Invoke-ChargeEnd 'complete' '充到上限了：充到 100%，充入 20.6 kWh，用了 51 分钟')
Assert-Eq 1 (Count-Push $pushes '充到上限') "真的充到上限 —— 说「充到上限」"
Assert-Eq 0 (Count-Push $pushes '充电中断') "充到上限不是「中断」"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '充入 20\.6 kWh') "正文透传了服务端给的结论"

Write-Host "── 场景 10b：充到上限**附近**（曲线降流但没有当时的上限）⇒ 不许说「充到上限」"
$pushes = @(Invoke-ChargeEnd 'tapered' '充到上限附近：充到 96%，充入 54.9 kWh，用了 83 分钟')
Assert-Eq 1 (Count-Push $pushes '充到上限附近') "曲线降流 ⇒ 说「充到上限附近」"
Assert-Eq 1 (Count-Push $pushes '附近') "标题带着「附近」（不是笃定的「充到上限」）"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '充到 96%') "正文带着事实「充到 96%」"

Write-Host "── 场景 11：没充到上限就结束了 ⇒ 说「充电提前结束」，绝不说「完成」"
$pushes = @(Invoke-ChargeEnd 'ended_early' '没充到上限就结束了：充到 80%，充入 17.6 kWh，用了 19 分钟')
Assert-Eq 1 (Count-Push $pushes '充电提前结束') "没充到上限 —— 说「充电提前结束」"
Assert-Eq 0 (Count-Push $pushes '充电完成') "**没有**说「充电完成」（这正是要消灭的假成功）"
Assert-Eq 0 (Count-Push $pushes '充电中断') "拔枪走人不算「中断」"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '没充到上限') "正文说明了「没充到上限」"
Assert-True ($lastBody -match '充到 80%') "正文带着事实「充到 80%」"
Assert-True ($lastBody -notmatch '完成') "正文里**没有**「完成」二字"

Write-Host "── 场景 12：枪还插着但停了 ⇒ 说「充电中断」"
$pushes = @(Invoke-ChargeEnd 'interrupted' '枪还插着，但充不了了：充到 80%，充入 12.4 kWh，用了 30 分钟')
Assert-Eq 1 (Count-Push $pushes '充电中断') "枪还插着却停了 —— 说「充电中断」"
Assert-Eq 0 (Count-Push $pushes '充电完成') "中断不是「完成」"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '枪还插着') "正文说明了「枪还插着」（这是要去看一眼的信号）"

Write-Host "── 场景 13：桩没供电 ⇒ 说「充电中断（充电桩没供电）」"
$pushes = @(Invoke-ChargeEnd 'no_power' '充电桩没有供电：充到 80%，充入 9.1 kWh，用了 26 分钟')
Assert-Eq 1 (Count-Push $pushes '充电中断') "桩没供电 —— 也归到「中断」"
Assert-Eq 1 (Count-Push $pushes '没供电') "标题点明了「充电桩没供电」"
Assert-Eq 0 (Count-Push $pushes '充电完成') "桩没供电不是「完成」"

Write-Host "── 场景 14：服务端没给结论 ⇒ 只报事实，**绝不说「完成」**"
$pushes = @(Invoke-ChargeEnd '' '')
Assert-Eq 0 (Count-Push $pushes '充电完成') "判不出来时**不能**说「完成」"
Assert-Eq 1 (Count-Push $pushes '充电结束') "判不出来时只说「充电结束」"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '当前电量') "判不出来时只报事实（当前电量）"
Assert-True ($lastBody -notmatch '完成|没到充电上限|已充到上限') "判不出来时**不编**任何结论"

Write-Host "── 场景 15：结束方式判断不了（unknown，但有事实）⇒ 说「充电结束」并把事实报出来"
$pushes = @(Invoke-ChargeEnd 'unknown' '结束方式判断不了：充到 80%，充入 17.6 kWh，用了 19 分钟')
Assert-Eq 0 (Count-Push $pushes '充电完成') "判不出来时**不能**说「完成」"
Assert-Eq 1 (Count-Push $pushes '充电结束') "判不出来时只说「充电结束」"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '充到 80%') "判不出来时**仍然报事实**「充到 80%」"
Assert-True ($lastBody -match '17\.6 kWh') "判不出来时**仍然报事实**「充入 17.6 kWh」"
Assert-True ($lastBody -notmatch '没到充电上限') "判不出来时**不编**「没到充电上限」"



# ═════════════════════════════════════════════════════════════════
# 场景 16~20：故障码（v0.79.0，Fleet Telemetry）
#
# 守的是**推送通道里的假安全**：
# 遥测没接上时脚本**不能**沉默 —— 沉默会被读成「车没故障」。
#
# ⚠️ 还守一个「布尔标记会漏」的场景：
# 「旧码没了、换了个新码」时，布尔仍是 true ⇒ 老实现不会推。
# 这里必须**再推一次**。
# ═════════════════════════════════════════════════════════════════
function Set-Telemetry([hashtable[]]$alerts, [bool]$ever = $true) {
  Set-Status @{ telemetry = @{ ever_connected = $ever; connected = $false; alerts = @($alerts); hint = '' } }
}

Write-Host "── 场景 16：有活跃故障码 ⇒ 推一次，正文带码与摘要"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Telemetry -alerts @(@{ code = 'BMS_a035'; summary = '电池管理系统 · 含义已收录'; active = $true })
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '故障码') "有活跃故障码 —— 推了 1 条「故障码」"
$lastBody = Get-LastBody
Assert-True ($lastBody -match 'BMS_a035') "正文带上了故障码本身"
Assert-True ($lastBody -match '含义已收录') "正文带上了服务端给的摘要"

Write-Host "── 场景 17：同一个码连着几轮 ⇒ 只推一次"
Invoke-Watch | Out-Null
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '故障码') "同一个码持续中 —— 不会重复推"

Write-Host "── 场景 18：换了个新码 ⇒ 必须再推一次（布尔标记会漏）"
Set-Telemetry -alerts @(@{ code = 'DI_a138'; summary = '驱动系统 · 含义未收录'; active = $true })
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 2 (Count-Push $pushes '故障码') "码变了 —— 又推了 1 条（老实现会漏）"
$lastBody = Get-LastBody
Assert-True ($lastBody -match 'DI_a138') "新正文带的是新码"

Write-Host "── 场景 19：故障码消失 ⇒ 推「已消除」"
Set-Telemetry -alerts @()
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '故障码已消除') "故障码没了 —— 推「已消除」"

Write-Host "── 场景 20：遥测从未接入 ⇒ 必须明说「拿不到」，绝不沉默"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Telemetry -alerts @() -ever $false
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '故障码还没接上') "遥测没接上 —— 明说了一次"
Assert-Eq 0 (Count-Push $pushes '故障码已消除') "**没有**把「没数据」说成「已消除」"

Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '故障码还没接上') "没接上的提示不会重复推"

Write-Host "── 场景 21：遥测接上后 ⇒ 推一次「已接入」，且不再说「还没接上」"
Set-Telemetry -alerts @() -ever $true
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '故障码已接入') "接上了 —— 推一次「已接入」"
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '故障码还没接上') "接上之后不再说「还没接上」"

# ═════════════════════════════════════════════════════════════════
# 场景 22：**没接遥测的老服务端** ⇒ 什么都不说（不是「没接上」，是「这功能还没有」）
# ═════════════════════════════════════════════════════════════════
Write-Host "── 场景 22：服务端没有遥测块 ⇒ 保持沉默"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ tpms_alert = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '故障码') "没有遥测块 —— 一条故障码相关的都不推"

# ═════════════════════════════════════════════════════════════════
# 场景 23：计时器不许被时区吃掉 8 小时（v0.98.0）
# ═════════════════════════════════════════════════════════════════
#
# ⚠ 这条守的是一个**已经真的推给用户过**的错：
#   2026-10-31 17:40 推送「⚠ 爱车 车窗未关超过 30 分钟」，
#   正文写「自 10-31 09:35 起」—— 真实起点是 17:35，真实时长只有 5 分钟。
#
#   真因：状态文件存的是 UTC 时间戳（带 Z），但 `ConvertFrom-Json` 把它变成
#   DateTime 对象后，旧代码 `[string]$iso` **字符串化**抹掉了时区，
#   再 `[datetimeoffset]::Parse` 就按本地时区解释 ⇒ 中国区整整差 8 小时
#   ⇒ 「5 分钟」被读成「5 + 480 = 485 分钟」。
#
# ⚠ 旧版为什么没被抓到：
#   旧断言只问「有没有超过 30 分钟」⇒ **31 分钟和 511 分钟都算过** ⇒ 绿灯。
#   ⇒ 这里必须断言**具体分钟数**，否则这个洞还会回来。
Write-Host "── 场景 23：服务端给的起点要按本地时间渲染（不被时区吃掉 8 小时）"
#
# ⚠️ **v0.238.0（ADR #153）**：起点与时长现在由**服务端**给（UTC 时间戳 ＋ 分钟数），
#   脚本只负责把起点**渲染成本地时间**⇒ 那个 8 小时的洞就在这一步（还在脚本里）。
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ locked = $false; open_windows = @('左前窗') }
$sinceUtc = (Get-Date).ToUniversalTime().AddMinutes(-31).ToString('o')
Set-Alerts @{ unlocked_timeout = $true; unlocked_minutes = 31; unlocked_since = $sinceUtc
              window_open_timeout = $true; window_open_minutes = 31; window_open_since = $sinceUtc }
Invoke-Watch | Out-Null
$winM = Get-LastElapsed '车窗'
$unlM = Get-LastElapsed '未锁'
Assert-True ($null -ne $winM -and $winM -ge 30 -and $winM -le 33) "服务端说持续 31 分钟 ⇒ 日志里应读出 31 分钟左右，实际 $winM 分钟（读成 511 就是那个 8 小时的时区错）"
Assert-True ($null -ne $unlM -and $unlM -ge 30 -and $unlM -le 33) "服务端说持续 31 分钟 ⇒ 日志里应读出 31 分钟左右，实际 $unlM 分钟"

# 正文里的起点必须是**真实起点**（本地时间），不能早 8 小时。
$winBody = ''
foreach ($b in @(Get-Bodies)) { if ($b -match '开着的是') { $winBody = $b } }
$m = [regex]::Match($winBody, '自 (\d\d-\d\d \d\d:\d\d) 起')
Assert-True $m.Success "告警正文必须带上起点（实际正文：$winBody）"
if ($m.Success) {
  $shown = [datetime]::ParseExact($m.Groups[1].Value, 'MM-dd HH:mm', [cultureinfo]::InvariantCulture)
  $want = (Get-Date).AddMinutes(-31)
  $diff = [math]::Abs(($shown - $want).TotalMinutes)
  Assert-True ($diff -le 2) "正文里的起点应≈$($want.ToString('MM-dd HH:mm'))（真实起点），实际 $($m.Groups[1].Value)—— 差 $diff 分钟"
}
# ═════════════════════════════════════════════════════════════════
# 场景 24~30：周期性充电简报（v0.111.0）
# ═════════════════════════════════════════════════════════════════
#
# 守的是**通知策略**那几条：
#   ① 到点只推一次（同一槽位不重复推）—— 告警风暴同款；
#   ② 窗口没数据就不推，但**要记槽位**（否则每 5 分钟重试一次）；
#   ③ 推送失败**不记槽位** ⇒ 下一轮重试（没送到 = 没告知）；
#   ④ 没到点不推；取不到简报也不推。
#
# ⚠️ 简报内容用罐头的（-BriefFile）⇒ 断言不依赖真实数据。
$isoToday  = ([int](Get-Date).DayOfWeek + 6) % 7 + 1
$todayStr  = (Get-Date).ToString('yyyy-MM-dd')

Write-Host "── 场景 24：简报到点 ⇒ 推 1 条"
Set-Brief 3
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
$env:WATCH_BRIEF_ENABLED  = '1'
$env:WATCH_BRIEF_WEEKDAY = "$isoToday"
$env:WATCH_BRIEF_HOUR    = '0'
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '充电简报') "到点了 ⇒ 推了 1 条简报"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '2026-10-27 00:00') "简报正文带上了窗口起点（钉具体值）"
$s = Read-StateJson
Assert-Eq $todayStr (Get-JsonProp $s 'last_brief_slot') "推完记住了槽位（同一周不再推）"

Write-Host "── 场景 25：同一槽位再跑一轮 ⇒ 不重复推"
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '充电简报') "同一槽位再跑 ⇒ 不会重复推（告警风暴同款）"

Write-Host "── 场景 26：换了槽位 ⇒ 又推 1 条"
Set-BriefSlot '2000-01-01'
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 2 (Count-Push $pushes '充电简报') "槽位变了 ⇒ 又推了 1 条"

Write-Host "── 场景 27：窗口内没有充电记录 ⇒ 不推，但记槽位"
Set-Brief 0
Set-BriefSlot '2000-01-01'
Reset-Log
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '充电简报') "没有充电记录 ⇒ 不推（推了是噪音）"
$s = Read-StateJson
Assert-Eq $todayStr (Get-JsonProp $s 'last_brief_slot') "没有记录也**记了槽位**（否则每 5 分钟重试一次）"

Write-Host "── 场景 28：推送失败 ⇒ 不记槽位 ⇒ 下一轮重试"
Set-Brief 3
Set-BriefSlot '2000-01-01'
Reset-Log
Invoke-Watch -BriefFail | Out-Null
$s = Read-StateJson
# ⚠️ 断言的是「槽位**没被更新**」（还是上一次那个），不是「字段不存在」——
#    失败时脚本压根不写这个键 ⇒ 它保留的是上一轮的值。
Assert-Eq '2000-01-01' (Get-JsonProp $s 'last_brief_slot') "推送失败 ⇒ 槽位没被更新（下一轮会重试）"

Write-Host "── 场景 29：还没到点 ⇒ 不推"
Set-Brief 3
Set-BriefSlot '2000-01-01'
Reset-Log
if ((Get-Date).Hour -lt 23) {
  $env:WATCH_BRIEF_HOUR = '23'
  Invoke-Watch | Out-Null
  $pushes = @(Get-Pushes)
  Assert-Eq 0 (Count-Push $pushes '充电简报') "还没到点 ⇒ 不推"
  $env:WATCH_BRIEF_HOUR = '0'
} else {
  Write-Host "  · 跳过（现在已过 23 点，到点判定构造不出来）"
}

Write-Host "── 场景 30：简报取不到 ⇒ 不推、不记槽位"
Set-BriefSlot '2000-01-01'
Reset-Log
if (Test-Path -LiteralPath $BriefFile) { Remove-Item -LiteralPath $BriefFile -Force }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '充电简报') "取不到简报 ⇒ 不推"
$s = Read-StateJson
Assert-Eq '2000-01-01' (Get-JsonProp $s 'last_brief_slot') "取不到 ⇒ 不记槽位（下一轮再试）"

# ═════════════════════════════════════════════════════════════════
# 场景 31~35：周期性电池体检报告（v0.191.0）
# ═════════════════════════════════════════════════════════════════
#
# 守的是**通知策略**那几条（与充电简报同款）：
#   ① 到点只推一次（**月度**槽位）—— 告警风暴同款；
#   ② 还没到点不推；
#   ③ 推送失败**不记槽位** ⇒ 下一轮重试（没送到 = 没告知）；
#   ④ 没有满充记录 ⇒ 不推，但**要记槽位**（否则每 5 分钟重试一次）。
#
# ⚠️ 电池报告内容用罐头的（-BatteryBriefFile）⇒ 断言不依赖真实数据。
$monthSlot = (Get-Date).ToString('yyyy-MM')
$todayDay  = (Get-Date).Day

Write-Host "── 场景 31：电池报告到点 ⇒ 推 1 条"
Set-BatteryBrief $true
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
$env:WATCH_BATTERY_BRIEF_ENABLED = '1'
$env:WATCH_BATTERY_BRIEF_DAY = "$todayDay"
$env:WATCH_BATTERY_BRIEF_HOUR = '0'
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '电池体检报告') "到点了 ⇒ 推了 1 条电池报告"
$lastBody = Get-LastBody
Assert-True ($lastBody -match '83.1%') "电池报告正文带上了服务端给的那个数（钉具体值）"
$s = Read-StateJson
Assert-Eq $monthSlot (Get-JsonProp $s 'last_battery_brief_slot') "推完记住了月度槽位（同一月不再推）"

Write-Host "── 场景 32：同一槽位再跑一轮 ⇒ 不重复推"
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '电池体检报告') "同一槽位再跑 ⇒ 不会重复推（告警风暴同款）"

Write-Host "── 场景 33：换了槽位 ⇒ 又推 1 条"
Set-BatteryBriefSlot '2000-01'
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 2 (Count-Push $pushes '电池体检报告') "槽位变了 ⇒ 又推了 1 条"

Write-Host "── 场景 34：推送失败 ⇒ 不记槽位 ⇒ 下一轮重试"
Set-BatteryBrief $true
Set-BatteryBriefSlot '2000-01'
Reset-Log
Invoke-Watch -BatteryFail | Out-Null
$s = Read-StateJson
Assert-Eq '2000-01' (Get-JsonProp $s 'last_battery_brief_slot') "推送失败 ⇒ 槽位没被更新（下一轮会重试）"

Write-Host "── 场景 35：没有满充记录 ⇒ 不推，但记槽位"
Set-BatteryBrief $false
Set-BatteryBriefSlot '2000-01'
Reset-Log
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '电池体检报告') "没有满充记录 ⇒ 不推（推了是噪音）"
$s = Read-StateJson
Assert-Eq $monthSlot (Get-JsonProp $s 'last_battery_brief_slot') "没有记录也**记了槽位**（否则每 5 分钟重试一次）"

# ═════════════════════════════════════════════════════════════════
# 场景 36~37：锁车状态 stale ⇒ 当作「读不到」（用户反馈 #226）
# ═════════════════════════════════════════════════════════════════
#
# ⚠ 守的是**那条假告警**的形状：
#   车其实已经锁好了，但服务端给的是「车断线前的最后已知值」（locked_stale=true）
#   ⇒ 脚本若把它当**事实** ⇒ 未锁车计时器持续走 ⇒ 30 分钟后必推一条假告警。
#   （实测：车已锁好，却收到「已解锁超过 30 分钟」。）
Write-Host "── 场景 36~37：stale ⇒ **服务端**不当它是事实（判定归服务端 · ADR #153）"
#
# ⚠️ 这两条规矩（stale ⇒ 当作「读不到」⇒ 计时器保持不动；读不到 ≠ 没锁）
#   现在由**服务端**判（api/continuous_alerts.go），并由**它的 Go 单测**钉住。
#   脚本这边要守的是另一半：**服务端说没超时 / 给不出结论 ⇒ 一条都不推**。
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ locked = $false; locked_stale = $true }
Set-Alerts @{ unlocked_timeout = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '已解锁超过') "服务端说没超时 ⇒ 不推未锁车告警"

# 服务端**给不出结论**（计时器状态读不到）⇒ 也不许推「已锁好」（那是假成功）
Set-Alerts @{ unlocked_timeout = $false; state_known = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '车已锁好') "服务端给不出结论 ⇒ **不许**推「已锁好」（那是假成功）"

# ═════════════════════════════════════════════════════════════════
# 场景 38：陈旧的车窗结论 ⇒ 当作「读不到」（用户反馈 #226 的同款风险）
# ═════════════════════════════════════════════════════════════════
#
# ⚠ 守的是**车窗版**的同一条假告警：
#   车离线时遥测给的是「断线前的最后已知值」（open_windows_stale=true）
#   ⇒ 脚本若把它当事实 ⇒ 「车窗未关」计时器持续走 ⇒ 30 分钟后必推假告警。
Write-Host "── 场景 38：陈旧的车窗结论 ⇒ **服务端**不当它是事实（判定归服务端 · ADR #153）"
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ open_windows = @('左前窗'); open_windows_stale = $true }
Set-Alerts @{ window_open_timeout = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '车窗未关超过') "服务端说没超时 ⇒ 不推车窗未关告警"

# ══════════════════════════════════════════════════════════════════
# ══════════════════════════════════════════════════════════════════
# 场景 39：行驶中开着窗 ⇒ 计时**打断**（清零），且行驶中不推任何车窗告警
# ══════════════════════════════════════════════════════════════════
#
# ⚠ 守的是一条**噪音告警**：行驶中开着窗是常态（热、开烟、透气）⇒
#   把行驶的那 30 分钟也算进「车窗未关超过 30 分钟」⇒ 推出来时车还在开
#   ⇒ 而那条提醒的建议写的是「**停在露天**的话记得关窗」。
# ⚠ 实测 2026-12-06：车 11:58 开出去、11:58:47 遥测报「左前窗/右前窗 PartiallyOpen」
#   ⇒ 12:01 计时器就启动了 ⇒ 那 30 分钟里大半是开车时间。
#
# ⚠ 还要守「**不推假的恢复**」：告警推过之后用户**没关窗直接开走」
#   ⇒ 若在行驶中把条件判成「好了」⇒ 下降沿推出「✅ 车窗已关好」⇒ 而窗其实还开着
#   ⇒ 那是 v0.78.0 修过的那类**假成功**（充电结束 ≠ 充电完成）。
Write-Host "── 场景 39：服务端说「跳过」⇒ 一条都不推（尤其不推假恢复）"
#
# ⚠️ **v0.238.0（ADR #153）**：「行驶中 / 不知道在不在动 ⇒ 整条判定跳过」
#   现在由**服务端**说（ADR #128 的规矩，判定搬回服务端）⇒ 脚本照做即可。
#   脚本这边要守的是**假成功**那条：告警推过之后用户**没关窗直接开走**，
#   服务端说「跳过」⇒ 脚本**不许**把条件判成「好了」⇒ 不许推「✅ 车窗已关好」。
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ open_windows = @('左前窗'); open_windows_stale = $false; moving_now = $true }

# ① 服务端说还没到点 ⇒ 不推
Set-Alerts @{ window_open_timeout = $false }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '车窗未关超过') "服务端说还没到点 ⇒ 不推"

# ② 服务端说超时 ⇒ 推一次
Set-Alerts @{ window_open_timeout = $true; window_open_minutes = 31; window_open_since = $sinceUtc }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '车窗未关超过') "服务端说超时 ⇒ 提醒 1 次"

# ③ 告警推过之后，用户没关窗直接开走 ⇒ 服务端说「跳过」⇒ **不推**假的「已关好」
Set-Alerts @{ window_open_timeout = $false; window_judgement_skipped = $true }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 0 (Count-Push $pushes '车窗已关好') "服务端说「跳过」⇒ 不推「车窗已关好」（那是一条假成功 —— 窗还开着）"
Assert-Eq 1 (Count-Push $pushes '车窗未关超过') "服务端说「跳过」⇒ 也不许再推告警"


# ═════════════════════════════════════════════════════════════════
# 场景：「充电停住了」（v0.222.0）
# ═════════════════════════════════════════════════════════════════
#
# ⚠️ **判定在服务端** ⇒ 这里只喂服务端给的 charge_stall 块；
#    脚本**不许**自己判「停没停」。
Write-Host "`n── 场景：充电停住了 ──"
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Reset-Log
$stallBlock = @{
  stalled  = $true
  outcome  = 'interrupted'
  verdict  = '充电停住了：枪还插着但车端停了'
  detail   = '车端已 12 分钟没在充 · 充到 62% · 已充入 18.4 度'
  advice   = '看一下充电桩是否断电，或换一根线再试'
  minutes  = 12
}
$stallCharging = @{ charge_id = 107; started_at = '2026-12-08T04:09:01Z'; energy_added_kwh = 18.4 }

# ① 停住了 ⇒ 推一条（标题 + 服务端给的事实行与下一步）
Set-Status @{ active_charge = $stallCharging; charge_stall = $stallBlock }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '充电停住了') "停住了 ⇒ 推一条「充电停住了」"
Assert-Eq 1 (Body-Contains @(Get-Bodies) '车端已 12 分钟没在充') "正文带服务端给的**事实行**"
# ⚠️ 「下一步」在正文的**第二行** ⇒ 日志里那行没有 "[DryRun] 正文:" 前缀
#   ⇒ 这里读**原始日志**（Get-Bodies 只收带前缀的那一行）。
Assert-True ((Get-Content -LiteralPath $LogFile -Raw -Encoding utf8) -match '看一下充电桩是否断电') "正文带服务端给的**下一步**"

# ② 同样的状态再来一轮 ⇒ **不许重复推**（告警风暴同款）
Set-Status @{ active_charge = $stallCharging; charge_stall = $stallBlock }
Invoke-Watch | Out-Null
Assert-Eq 1 (Count-Push @(Get-Pushes) '充电停住了') "同样状态 ⇒ 不许重复推"

# ③ 又开始充了 ⇒ 推一条「充电恢复」（闭环）
Set-Status @{ active_charge = $stallCharging }
Invoke-Watch | Out-Null
Assert-Eq 1 (Count-Push @(Get-Pushes) '充电恢复') "恢复 ⇒ 推一条「充电恢复」"

# ④ 服务端没给 charge_stall（老服务端 / 判不出来）⇒ **不推**
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Set-Status @{ active_charge = $stallCharging }
Invoke-Watch | Out-Null
Assert-Eq 0 (Count-Push @(Get-Pushes) '充电停住了') "服务端没给 charge_stall ⇒ 不推（不知道 ≠ 停住）"

# ═════════════════════════════════════════════════════════════════
# 场景：每周一条用车时段结论（v0.230.0）
#
# 守的是**通知策略**那几条（与充电简报同款）：
#   ① 到点只推一次（同一槽位不重复推）；
#   ② **没有结论 ⇒ 不推，但记槽位**（不许推成「0 趟 0 公里」）；
#   ③ 推送失败**不记槽位** ⇒ 下一轮重试。
#
# ⚠️ 内容用罐头的（-EnergyPeriodFile）⇒ 断言不依赖真实数据。
Write-Host "── 场景：每周用车时段结论 ──"
$env:WATCH_BRIEF_ENABLED = '0'
$env:WATCH_ENERGY_PERIOD_ENABLED  = '1'
$env:WATCH_ENERGY_PERIOD_WEEKDAY = "$isoToday"
$env:WATCH_ENERGY_PERIOD_HOUR    = '0'
Set-EnergyPeriod $true
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '用车能耗') "到点了 ⇒ 推了 1 条用车时段结论"
Assert-True ((Get-LastBody) -match '2026-11-30 00:00 ~ 2026-12-07 00:00') "正文带上了服务端给的窗口两端（钉具体值）"
# ⚠️ 多行正文只有**第一行**带 "[DryRun] 正文:" 前缀 ⇒ 结论句要去原始日志里找。
Assert-True ((Get-Content -LiteralPath $LogFile -Raw -Encoding utf8) -match '这段时间比同档基线低 3%') "正文里有服务端给的结论句（脚本不自己拼）"
$s = Read-StateJson
Assert-Eq $todayStr (Get-JsonProp $s 'last_energy_period_slot') "推完记住了槽位（同一周不再推）"

Write-Host "── 场景：同一槽位再跑一轮 ⇒ 不重复推"
Invoke-Watch | Out-Null
Assert-Eq 1 (Count-Push @(Get-Pushes) '用车能耗') "同一槽位再跑 ⇒ 不会重复推（告警风暴同款）"

Write-Host "── 场景：换了槽位 **且内容也变了** ⇒ 又推 1 条"
# ⚠️ **v0.231.0 就地订正**：原断言是「槽位变了 ⇒ 又推 1 条」；
#   现在多了一道**内容级去重** ⇒ 槽位变了但**内容逐字相同** ⇒ 不该重复推（2026-12-11 实测踩到过同内容两条）。
#   ⇒ 断言改成「槽位变了 **且内容也变了** ⇒ 又推 1 条」（原意图保留：换周要能推）。
Set-EnergyPeriod $true 1
Set-EnergyPeriodSlot '2000-01-01'
Invoke-Watch | Out-Null
Assert-Eq 2 (Count-Push @(Get-Pushes) '用车能耗') "槽位变了**且内容也变了** ⇒ 又推了 1 条"

Write-Host "── 场景：推送失败 ⇒ 不记槽位 ⇒ 下一轮重试"
# ⚠️ **v0.231.0 就地订正**：这里要**换内容**（variant=2）⇒ 否则会被内容级去重先拦掉，
#   根本走不到「推送失败」那条路（原断言就测不到它了）。
Set-EnergyPeriod $true 2
Set-EnergyPeriodSlot '2000-01-01'
Reset-Log
Invoke-Watch -EnergyFail | Out-Null
$s = Read-StateJson
Assert-Eq '2000-01-01' (Get-JsonProp $s 'last_energy_period_slot') "推送失败 ⇒ 槽位没被更新（下一轮会重试）"

Write-Host "── 场景：确实没有行程 ⇒ 不推，但记槽位（不许推成「0 趟 0 公里」）"
Set-EnergyPeriod $false
Set-EnergyPeriodSlot '2000-01-01'
Reset-Log
Invoke-Watch | Out-Null
Assert-Eq 0 (Count-Push @(Get-Pushes) '用车能耗') "确实没有行程 ⇒ 不推（推了是噪音）"
$s = Read-StateJson
Assert-Eq $todayStr (Get-JsonProp $s 'last_energy_period_slot') "没有行程也**记了槽位**（否则每 5 分钟重试一次）"

Write-Host "── 场景：开了车但没有可比长途 ⇒ 照推（车开了却静默 = 信息缺失）"
Set-EnergyPeriodShortTripsOnly
Set-EnergyPeriodSlot '2000-01-01'
Reset-Log
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '用车能耗') "开了车（12 趟）却给不出能耗对比 ⇒ **照推**（别让车主以为车没开）"
Assert-True ((Get-Content -LiteralPath $LogFile -Raw -Encoding utf8) -match '上周 12 趟 45 公里') "正文里有服务端给的摘要（让人知道开了多少趟）"

Write-Host "── 场景：内容逐字相同 ⇒ 不重复推（槽位变了也不推）"
Set-EnergyPeriodShortTripsOnly
Set-EnergyPeriodSlot '2000-01-01'
Reset-Log
Invoke-Watch | Out-Null
Assert-Eq 0 (Count-Push @(Get-Pushes) '用车能耗') "内容与上次推送逐字相同 ⇒ 不重复推（2026-12-11 实测踩到过同内容两条）"
$env:WATCH_ENERGY_PERIOD_ENABLED = '0'

# ═════════════════════════════════════════════════════════════════
# 场景：充电成本账单推送（v0.233.0 阶段③第 3 轮）
#
# 守的是**通知策略**那几条（与充电简报 / 用车时段结论同款）：
#   ① 到点只推一次（同一槽位不重复推）；
#   ② **窗口里没有算得出费用的充电 ⇒ 不推，但记槽位**（不许推成「0 元」）；
#   ③ **内容级去重**：换了槽位但内容逐字相同 ⇒ **不推**（重复打扰）；
#   ④ 推送失败**不记槽位** ⇒ 下一轮重试；
#   ⑤ **别和用车小结重复打扰**：同一轮里两条都到期 ⇒ 只推一条。
#
# ⚠️ 内容用罐头的（-ChargeCostFile）⇒ 断言不依赖真实数据。
Write-Host "── 场景：充电成本账单 ──"
$env:WATCH_BRIEF_ENABLED = '0'
$env:WATCH_ENERGY_PERIOD_ENABLED = '0'
$env:WATCH_CHARGE_COST_ENABLED  = '1'
$env:WATCH_CHARGE_COST_WEEKDAY = "$isoToday"
$env:WATCH_CHARGE_COST_HOUR    = '0'
Set-ChargeCost $true
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
Invoke-Watch | Out-Null
$pushes = @(Get-Pushes)
Assert-Eq 1 (Count-Push $pushes '充电花费') "到点了 ⇒ 推了 1 条充电成本账单"
Assert-True ((Get-LastBody) -match '2026-11-30 00:00 ~ 2026-12-07 00:00') "正文带上了服务端给的窗口两端（钉具体值）"
$s = Read-StateJson
Assert-Eq $todayStr (Get-JsonProp $s 'last_charge_cost_week_slot') "推完记住了槽位（同一周不再推）"

Write-Host "── 场景：同一槽位再跑一轮 ⇒ 不重复推"
Invoke-Watch | Out-Null
Assert-Eq 1 (Count-Push @(Get-Pushes) '充电花费') "同一槽位再跑 ⇒ 不会重复推（告警风暴同款）"

Write-Host "── 场景：换了槽位（内容也换了）⇒ 又推 1 条"
Set-ChargeCost $true '第二次'
Set-ChargeCostSlot '2000-01-01'
Invoke-Watch | Out-Null
Assert-Eq 2 (Count-Push @(Get-Pushes) '充电花费') "槽位变了 ⇒ 又推了 1 条"

Write-Host "── 场景：推送失败 ⇒ 不记槽位 ⇒ 下一轮重试"
Set-ChargeCost $true '第三次'
Set-ChargeCostSlot '2000-01-01'
Reset-Log
Invoke-Watch -ChargeCostFail | Out-Null
$s = Read-StateJson
Assert-Eq '2000-01-01' (Get-JsonProp $s 'last_charge_cost_week_slot') "推送失败 ⇒ 槽位没被更新（下一轮会重试）"

Write-Host "── 场景：窗口里没有算得出费用的充电 ⇒ 不推，但记槽位"
Set-ChargeCost $false
Set-ChargeCostSlot '2000-01-01'
Reset-Log
Invoke-Watch | Out-Null
Assert-Eq 0 (Count-Push @(Get-Pushes) '充电花费') "没有算得出费用的充电 ⇒ 不推（推了是噪音）"
$s = Read-StateJson
Assert-Eq $todayStr (Get-JsonProp $s 'last_charge_cost_week_slot') "没有内容也**记了槽位**（否则每 5 分钟重试一次）"

Write-Host "── 场景：内容级去重 ⇒ 换了槽位但内容逐字相同 ⇒ 不推"
Set-ChargeCost $true '第二次'
Set-ChargeCostSlot '2000-01-01'
Reset-Log
Invoke-Watch | Out-Null
Assert-Eq 0 (Count-Push @(Get-Pushes) '充电花费') "内容与之前推过的逐字相同 ⇒ 不推（重复打扰）"
$s = Read-StateJson
Assert-Eq $todayStr (Get-JsonProp $s 'last_charge_cost_week_slot') "内容重复也**记了槽位**（否则每 5 分钟重试一次）"

Write-Host "── 场景：别和用车小结重复打扰 ⇒ 同一轮里只推一条"
Set-ChargeCost $true '第四次'
Set-EnergyPeriod $true
Reset-Log
if (Test-Path -LiteralPath $StateFile) { Remove-Item -LiteralPath $StateFile -Force }
$env:WATCH_ENERGY_PERIOD_ENABLED  = '1'
$env:WATCH_ENERGY_PERIOD_WEEKDAY = "$isoToday"
$env:WATCH_ENERGY_PERIOD_HOUR    = '0'
Invoke-Watch | Out-Null
Assert-Eq 1 (Count-Push @(Get-Pushes) '充电花费') "两条都到期 ⇒ 推了充电成本那条"
Assert-Eq 0 (Count-Push @(Get-Pushes) '用车能耗') "两条都到期 ⇒ 用车时段那条让位（不连着来两条）"
$env:WATCH_ENERGY_PERIOD_ENABLED = '0'
$env:WATCH_CHARGE_COST_ENABLED = '0'

# ═════════════════════════════════════════════════════════════════
# 场景：脚本里**不许**再有自己的一份阈值判定（ADR #153 的护栏）
# ═════════════════════════════════════════════════════════════════
#
# ⚠️ 守的是「判定写在两处」那个老毛病（ADR #38）：
#   脚本里只要还留着一个「30 分钟」或一个自己的计时器，
#   改一边就打架 ⇒ 而车主看到的是**互相矛盾的两个渠道**。
#
# ⚠️ 判据是**源码级**的（不看写法形态）：只要脚本里还出现
#   「自己的阈值参数」「自己算时长」「自己记那两个起点」，就报红。
Write-Host "── 场景：脚本里没有自己的阈值判定"
$src = Get-Content -LiteralPath $WatchCar -Raw -Encoding utf8
Assert-True (-not $src.Contains('UnlockTimeoutMinutes')) "脚本里不该再有「未锁车阈值」参数（判定归服务端）"
Assert-True (-not $src.Contains('WindowTimeoutMinutes')) "脚本里不该再有「车窗阈值」参数（判定归服务端）"
# ⚠️ 查的是**函数定义**（不是名字出现）—— 脚本里那句「Get-SinceMinutes 删掉了」
#   的**注释**里当然还有这个名字 ⇒ 查名字会把正确的注释也判红。
Assert-True (-not $src.Contains('function Get-SinceMinutes')) "脚本里不该再自己算「持续了多久」（服务端给结论）"
Assert-True (-not $src.Contains("unlocked_since    = `$unlockedSince")) "脚本里不该再记未锁车计时起点（那是两份事实源）"
Assert-True (-not $src.Contains("window_open_since = `$windowSince")) "脚本里不该再记车窗计时起点（那是两份事实源）"
Assert-True ($src.Contains('continuous_alerts')) "脚本必须去**服务端**取持续状态告警的结论"

# ═════════════════════════════════════════════════════════════════
# 清理 + 汇总
# ═════════════════════════════════════════════════════════════════
try { Remove-Item -LiteralPath $Tmp -Recurse -Force -EA SilentlyContinue } catch { }

Write-Host "══ 结果：$script:Pass 过 / $script:Fail 败 ══"
if ($script:Fail -gt 0) { Write-Host "❌ 推送引擎自测未通过"; exit 1 }
Write-Host "✅ 推送引擎自测通过"
exit 0
