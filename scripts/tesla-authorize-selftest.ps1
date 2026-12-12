#!/usr/bin/env pwsh
# Tesla 授权脚本自测（回调计划 ＋ 中国区车辆列表解包）
#
# 为什么需要它：
#   授权脚本本身**走不完整** —— 最后那一步要车主本人登录（属于认证）⇒
#   「回调地址算得对不对」「中国区的车辆列表解包对不对」平时**测不到**⇒
#   2026-12-12 重新授权就因此踩了三处坑（400 redirect_uri / 回调端口对不上 / 车辆列表空字段）。
#
# 于是把这两件事抽成**纯函数**（scripts/tesla-authorize-lib.ps1）⇒ 这里用样本数据就能自测。
# ⚠️ 本自测**不读 .env、不发网络请求** ⇒ 不碰任何凭据。
#
# 用法：pwsh -NoProfile -File scripts/tesla-authorize-selftest.ps1
# 退出码：0 = 全过，1 = 有失败

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$ScriptDir = $PSScriptRoot
$AuthScript = Join-Path $ScriptDir 'tesla-authorize.ps1'
$Lib        = Join-Path $ScriptDir 'tesla-authorize-lib.ps1'
if (-not (Test-Path -LiteralPath $AuthScript)) {
  Write-Output "❌ 找不到 tesla-authorize.ps1（期望在 $ScriptDir）"
  exit 1
}
if (-not (Test-Path -LiteralPath $Lib)) {
  Write-Output "❌ 找不到 tesla-authorize-lib.ps1（期望在 $ScriptDir）"
  exit 1
}

. $Lib

$script:Pass = 0
$script:Fail = 0

function Ok([string]$name, [bool]$cond, [string]$detail = '') {
  if ($cond) {
    $script:Pass++
    Write-Output "  ✓ $name"
  } else {
    $script:Fail++
    Write-Output "  ✗ $name$([string]::IsNullOrEmpty($detail) ? '' : "  ← $detail")"
  }
}

# ═══ 一、回调计划：redirect_uri 与监听端口 ═══════════════════
Write-Output '── 一、回调计划 ──'

$plan8000 = Resolve-TeslaCallbackPlan -RedirectUri 'http://localhost:8000/callback' -Port 0 -PortExplicit $false
Ok '默认 redirect_uri 的端口被识别为 8000' ($plan8000.Port -eq 8000) "实际 $($plan8000.Port)"
Ok '默认 redirect_uri 判定为本机' ($plan8000.IsLocal)
Ok '没显式给 -Port 时监听端口自动跟随 redirect_uri' ($plan8000.ListenPort -eq 8000) "实际 $($plan8000.ListenPort)"

$plan8765 = Resolve-TeslaCallbackPlan -RedirectUri 'http://localhost:8765/callback' -Port 0 -PortExplicit $false
Ok '换了 redirect_uri 端口 ⇒ 监听端口跟着换（解耦但一致）' ($plan8765.ListenPort -eq 8765) "实际 $($plan8765.ListenPort)"

$planSame = Resolve-TeslaCallbackPlan -RedirectUri 'http://localhost:8000/callback' -Port 8000 -PortExplicit $true
Ok '显式 -Port 与 redirect_uri 端口一致 ⇒ 放行' ($planSame.ListenPort -eq 8000)
$planZero = Resolve-TeslaCallbackPlan -RedirectUri 'http://localhost:8000/callback' -Port 0 -PortExplicit $true
Ok '显式 -Port 0 ⇒ 仍按「自动跟随」处理（不报错）' ($planZero.ListenPort -eq 8000) "实际 $($planZero.ListenPort)"

$threw = $false
$msg = ''
try {
  Resolve-TeslaCallbackPlan -RedirectUri 'http://localhost:8000/callback' -Port 8765 -PortExplicit $true | Out-Null
} catch {
  $threw = $true
  $msg = $_.Exception.Message
}
Ok '显式 -Port 与 redirect_uri 端口不一致 ⇒ **报错退出**（不许静默失败）' $threw
Ok '报错信息里写明了两个端口（可自查）' (($msg -like '*8000*') -and ($msg -like '*8765*')) $msg

$threw = $false
try {
  Resolve-TeslaCallbackPlan -RedirectUri 'not a url' -Port 0 -PortExplicit $false | Out-Null
} catch { $threw = $true }
Ok 'RedirectUri 不是完整地址 ⇒ 报错' $threw

$planRemote = Resolve-TeslaCallbackPlan -RedirectUri 'https://example.ts.net/callback' -Port 0 -PortExplicit $false
Ok '非本机主机被识别出来（⇒ 只能走贴码模式）' (-not $planRemote.IsLocal)

# ═══ 二、中国区车辆列表解包 ═══════════════════════════════
Write-Output '── 二、中国区车辆列表解包 ──'

# 中国区实测形状：{"response":[...],"pagination":{...},"count":N}
$cnText = @'
{"response":[{"id":12345678901234567,"display_name":"测试车","vin":"5YJ3E1EA7KF000001"},{"id":22345678901234567,"display_name":"测试车2","vin":"5YJ3E1EA7KF000002"}],"pagination":{"count":2,"next":null},"count":2}
'@
$cn = Get-TeslaVehicleList -JsonText $cnText
Ok '中国区包裹结构被认出来' ($cn.Shape -eq 'wrapped') "实际 $($cn.Shape)"
Ok '中国区解出 2 辆（不是 1 个包装对象）' ($cn.List.Count -eq 2) "实际 $($cn.List.Count)"
Ok '中国区读到 API 报的 count' ($cn.Count -eq 2) "实际 $($cn.Count)"
Ok '第一辆的 id 取对' ((Get-TeslaField -Obj $cn.List[0] -Name 'id') -eq 12345678901234567)
Ok '第一辆的 name 取对' ((Get-TeslaField -Obj $cn.List[0] -Name 'display_name') -eq '测试车')

# 裸数组形状（北美 / 欧洲区）
$naText = '[{"id":1,"display_name":"测试车"}]'
$na = Get-TeslaVehicleList -JsonText $naText
Ok '裸数组结构被认出来' ($na.Shape -eq 'array') "实际 $($na.Shape)"
Ok '裸数组解出 1 辆' ($na.List.Count -eq 1) "实际 $($na.List.Count)"
$na2 = Get-TeslaVehicleList -JsonText '[{"id":1,"display_name":"测试车"},{"id":2,"display_name":"测试车2"}]'
Ok '裸数组有两辆时也解出 2 辆（顶层数组被摊平过）' ($na2.List.Count -eq 2) "实际 $($na2.List.Count)"

# 字段缺失 ⇒ 「未知」，不打印空值
$missing = Get-TeslaField -Obj ([pscustomobject]@{ id = 7 }) -Name 'display_name'
Ok '字段缺失 ⇒ 写「未知」而不是空值' ($missing -eq '未知') "实际 '$missing'"
$nullField = Get-TeslaField -Obj ([pscustomobject]@{ id = 7; display_name = $null }) -Name 'display_name'
Ok '字段为 null ⇒ 写「未知」' ($nullField -eq '未知') "实际 '$nullField'"
$emptyField = Get-TeslaField -Obj ([pscustomobject]@{ id = 7; display_name = '  ' }) -Name 'display_name'
Ok '字段是空串 ⇒ 写「未知」' ($emptyField -eq '未知') "实际 '$emptyField'"

$empty = Get-TeslaVehicleList -JsonText '{"response":[],"pagination":{},"count":0}'
Ok '空 response ⇒ 0 辆（不是 1 个包装对象）' ($empty.List.Count -eq 0) "实际 $($empty.List.Count)"
$none = Get-TeslaVehicleList -JsonText $null
Ok '解析失败（null）⇒ 0 辆且形状=none' (($none.List.Count -eq 0) -and ($none.Shape -eq 'none'))
$single = Get-TeslaVehicleList -JsonText '{"id":9,"display_name":"测试车"}'
Ok '单辆车的对象形状 ⇒ 当成 1 辆（不是 0 辆）' (($single.Shape -eq 'single') -and ($single.List.Count -eq 1)) "实际 $($single.Shape) / $($single.List.Count)"

# ═══ 三、授权脚本本体的源码级钉住 ═════════════════════════
Write-Output '── 三、授权脚本源码 ──'
$src = Get-Content -LiteralPath $AuthScript -Raw
Ok '脚本默认 redirect_uri = 后台登记值 http://localhost:8000/callback' ($src -match [regex]::Escape("[string]`$RedirectUri = 'http://localhost:8000/callback'"))
Ok '脚本默认监听端口是 0（= 自动跟随）' ($src -match [regex]::Escape('[int]$Port = 0'))
Ok '脚本用的是 lib 里的解包函数' ($src -match 'Get-TeslaVehicleList')
Ok '旧的坏判据（遍历顶层包装对象）已不在脚本里' (-not ($src -match [regex]::Escape('$veh.Count -gt 0')))

Write-Output ''
if ($script:Fail -eq 0) {
  Write-Output "✅ 全过：$($script:Pass) 条"
  exit 0
} else {
  Write-Output "❌ 有失败：$($script:Pass) 过 / $($script:Fail) 败"
  exit 1
}
