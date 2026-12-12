<#
.SYNOPSIS
    Tesla Fleet API 一次性授权（中国区），换出 refresh_token 并写入 .env。

.DESCRIPTION
    Fleet API 的 client_credentials 令牌**没有 scope**，调任何端点都是
    403 Unauthorized missing scopes。必须走一次 authorization_code 流程，
    由车主的 Tesla 账号显式授权，才能拿到带 vehicle_device_data scope 的
    refresh_token。

    本脚本做三件事：
      1. 起一个本地 HTTP 监听，等 Tesla 回调把 code 送回来
      2. 用 code 换 access_token + refresh_token
      3. 把 refresh_token 写回 .env 的 TESLA_REFRESH_TOKEN=（原子写）

    ⚠️ **回调地址的事实源 = Tesla 开发者后台登记的那个值**（**逐字匹配**）：
       本机登记值是 http://localhost:8000/callback ⇒ 脚本的**默认值**就是它。
       ⇒ v0.230.0 之前的默认值是 http://localhost:8765/callback ⇒ 与后台登记值不一致
       ⇒ 授权页当场 400「We don't recognize this redirect_uri」（2026-12-12 重新授权时踩到）。

    ⚠️ **「发给 Tesla 的 redirect_uri」与「本机监听端口」是两件事，但必须一致**：
       · 监听端口默认**自动跟随** redirect_uri 的端口；
       · 显式给了 -Port 且与 redirect_uri 的端口不一致 ⇒ **直接报错退出**
         （绝不出现「回调打在一个没人监听的端口上」这种静默失败）。

    用法 A（默认：后台登记的就是本机 localhost，推荐）：
        pwsh -File scripts/tesla-authorize.ps1
        脚本会打印一个 URL，在浏览器里打开、同意授权，脚本自动收尾。
        ⇒ 若本地端口被占（或后台登记的不是本机），改用用法 B。

    用法 B（贴码模式：端口被占 / redirect_uri 指向非本机 / 后台登记的不是本机）：
        pwsh -File scripts/tesla-authorize.ps1 -PrintOnly
        只打印授权 URL 就退出（**不起监听、不占端口**）；
        授权后浏览器会跳到那个打不开的地址（正常），
        把那条**完整 URL**（或只取 ?code= 的值）贴回来，再跑：
            pwsh -File scripts/tesla-authorize.ps1 -Code '<code>'
        脚本会复用上一次的 PKCE verifier（存在 %TEMP%/tesla-pkce.json），
        所以 PKCE 校验能通过。

.PARAMETER RedirectUri
    必须是 Tesla 开发者后台为该 client 注册的回调地址（**精确匹配**）。
    默认值 = 本机登记值 http://localhost:8000/callback。

.PARAMETER Port
    本地监听端口。**默认 0 = 自动跟随 -RedirectUri 的端口**。
    显式给了一个与 -RedirectUri 端口不一致的值 ⇒ 脚本**直接报错退出**。

.PARAMETER Region
    cn（默认，中国区）| na | eu

.PARAMETER EnvFile
    读凭据的 .env 路径（默认 = 仓库根目录的 .env）。多工作树 / 自测时用得到。

.PARAMETER PrintOnly
    只打印授权 URL 就退出，不起监听（贴码模式用）。

.NOTES
    凭据只从 .env 读，**不会**写进任何被 git 跟踪的文件。
    refresh_token 是一次性、有效期 3 个月，服务端每次刷新会轮换并写回 .env。
    ⚠️ 车辆验证按**中国区实际响应结构**解包（{"response":[...]} 包裹对象），
       字段缺失时写「未知」而不是打印空值。
#>
[CmdletBinding()]
param(
    # ⚠️ 默认值 = **Tesla 后台登记的那个回调地址**（逐字匹配，多一个字符就 400）。
    #    本机登记值：http://localhost:8000/callback（2026-12-12 重新授权时核对过）。
    [string]$RedirectUri = 'http://localhost:8000/callback',
    # 本地监听端口。0 = **自动跟随** -RedirectUri 的端口。
    # 显式给了一个不一致的端口 ⇒ 脚本**直接报错退出**（不许静默地等一个没人听的端口）。
    [int]$Port = 0,
    [string]$Region = 'cn',
    [string]$Code = '',
    [int]$TimeoutSeconds = 1800,
    # 只打印授权 URL 不等待回调（配合 -Code 贴码模式用）。
    # 适用场景：端口被占 / redirect_uri 指向非本机 / 后台登记的不是本机 ——
    # 授权后浏览器会跳到那个打不开的地址，把地址栏里的 code 贴回来即可。
    [switch]$PrintOnly,
    # 读凭据的 .env 路径（默认 = 仓库根目录的 .env）。
    # 多工作树 / 自测时用得到；**不会**写进任何被 git 跟踪的文件。
    [string]$EnvFile = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
# 纯逻辑（回调计划 / 中国区车辆列表解包）拆在 lib 里 ⇒ 自测脚本调的是**同一份**实现。
. (Join-Path $PSScriptRoot 'tesla-authorize-lib.ps1')
# .env 路径可指定（多工作树 / 自测时用得到）。
$envFile = if ($EnvFile) { $EnvFile } else { Join-Path $root '.env' }

$authBase = switch ($Region) {
    'cn' { 'https://auth.tesla.cn' }
    'na' { 'https://auth.tesla.com' }
    'eu' { 'https://auth.tesla.eu' }
    default { throw "未知 region: $Region" }
}
$fleetBase = switch ($Region) {
    'cn' { 'https://fleet-api.prd.cn.vn.cloud.tesla.cn' }
    'na' { 'https://fleet-api.prd.na.vn.cloud.tesla.com' }
    'eu' { 'https://fleet-api.prd.eu.vn.cloud.tesla.com' }
    default { throw "未知 region: $Region" }
}

# ── 回调计划：redirect_uri（后台登记值）＋ 本机监听端口 ────────
# ⚠️ 两者是**两件事**，但必须一致：
#    · redirect_uri = 后台登记值（逐字匹配）⇒ 决定 Tesla 回调到哪个地址；
#    · 监听端口   = 本机接回调的端口 ⇒ 默认**自动跟随** redirect_uri；
#    · 显式给了 -Port 且不一致 ⇒ Resolve-TeslaCallbackPlan **直接抛错**（不许静默失败）。
$plan = Resolve-TeslaCallbackPlan -RedirectUri $RedirectUri -Port $Port -PortExplicit ($PSBoundParameters.ContainsKey('Port'))

# 「要不要起本地监听」：贴码模式（-Code / -PrintOnly）不起 ⇒ 不占任何端口。
$willListen = (-not $Code) -and (-not $PrintOnly)
if ($willListen) {
    if (-not $plan.IsLocal) {
        throw "redirect_uri 指向的是**非本机**主机（$($plan.Host)）⇒ 本机监听收不到它的回调。`n请改用贴码模式：pwsh -File scripts/tesla-authorize.ps1 -PrintOnly"
    }
    if ($plan.Scheme -eq 'https') {
        throw "redirect_uri 是 https（$($plan.RedirectUri)）⇒ 本脚本不起 https 监听（那需要本机证书）⇒ 请改用贴码模式：pwsh -File scripts/tesla-authorize.ps1 -PrintOnly"
    }
} elseif (-not $plan.IsLocal) {
    Write-Host "⚠ redirect_uri 指向非本机主机（$($plan.Host)）⇒ 贴码模式不监听，授权后把浏览器地址栏里的 code 贴回来即可。" -ForegroundColor Yellow
}

# ── 读凭据 ──────────────────────────────────────────────
if (-not (Test-Path $envFile)) { throw "找不到 .env：$envFile" }
$envLines = [System.IO.File]::ReadAllLines($envFile, (New-Object System.Text.UTF8Encoding($false)))
function Get-EnvValue($name) {
    foreach ($l in $envLines) { if ($l -match "^$name=(.*)$") { return $Matches[1].Trim() } }
    return $null
}
$clientId = Get-EnvValue 'TESLA_CLIENT_ID'
$clientSecret = Get-EnvValue 'TESLA_CLIENT_SECRET'
if (-not $clientId -or -not $clientSecret) {
    throw "请先在 .env 里设置 TESLA_CLIENT_ID 与 TESLA_CLIENT_SECRET"
}

# ── PKCE ────────────────────────────────────────────────
# ⚠️ verifier 必须与「用户在浏览器里授权时用的那个 URL」配对。
#    贴 code 回来的场景（-Code）必须复用上次生成的那一组，否则 PKCE 校验必然失败。
$pkceFile = Join-Path $env:TEMP 'tesla-pkce.json'
$reuse = $null
if ($Code -and (Test-Path $pkceFile)) {
    try {
        $cached = Get-Content $pkceFile -Raw | ConvertFrom-Json
        $age = (Get-Date) - [datetime]::Parse($cached.created_at)
        # 窗口 24 小时：授权码本身有效期很短（Tesla 侧约 10 分钟），
        # 但车主可能过几小时才把 code 贴回来 —— verifier 只要和授权时那一组
        # 相同就能通过 PKCE 校验，没有额外时效限制。
        if ($age.TotalHours -lt 24) { $reuse = $cached }
        else { Write-Host "⚠ 缓存的 PKCE 已超过 24 小时，请重新生成授权链接" -ForegroundColor Yellow }
    } catch {}
}
if ($reuse) {
    $verifier = $reuse.code_verifier
    $challenge = $reuse.code_challenge
    $state = $reuse.state
    Write-Host '✓ 复用上次生成的 PKCE（与浏览器里授权时用的同一组）' -ForegroundColor DarkGray
} else {
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    $b = New-Object byte[] 64; $rng.GetBytes($b)
    $verifier = [Convert]::ToBase64String($b).TrimEnd('=').Replace('+','-').Replace('/','_')
    $hash = [System.Security.Cryptography.SHA256]::Create().ComputeHash([System.Text.Encoding]::ASCII.GetBytes($verifier))
    $challenge = [Convert]::ToBase64String($hash).TrimEnd('=').Replace('+','-').Replace('/','_')
    $b2 = New-Object byte[] 24; $rng.GetBytes($b2)
    $state = [Convert]::ToBase64String($b2).TrimEnd('=').Replace('+','-').Replace('/','_')
    [System.IO.File]::WriteAllText($pkceFile, (@{
        client_id = $clientId; code_verifier = $verifier; code_challenge = $challenge
        state = $state; created_at = (Get-Date).ToString('o')
    } | ConvertTo-Json), (New-Object System.Text.UTF8Encoding($false)))
    Write-Host "✓ PKCE 已生成并保存到 $pkceFile" -ForegroundColor DarkGray
}

# scope 只要读车辆实时数据（含 lock_state）；不申请 vehicle_cmds（那是解锁/远程启动等写操作）
$scope = 'openid offline_access vehicle_device_data'

if (-not $Code) {
    # ── 打印授权 URL ──────────────────────────────────────
    $url = "$authBase/oauth2/v3/authorize?client_id=$clientId&code_challenge=$challenge&code_challenge_method=S256&redirect_uri=$([uri]::EscapeDataString($RedirectUri))&scope=$([uri]::EscapeDataString($scope))&state=$state&prompt=login&prompt_missing_scopes=true&response_type=code"
    Write-Host ''
    Write-Host '══════════════════════════════════════════════════════════' -ForegroundColor Cyan
    Write-Host ' 请在浏览器打开下面的 URL，登录并同意授权：' -ForegroundColor Cyan
    Write-Host '══════════════════════════════════════════════════════════' -ForegroundColor Cyan
    Write-Host $url -ForegroundColor Yellow
    Write-Host ''

    if ($PrintOnly) {
        Write-Host "  · redirect_uri（发给 Tesla，必须与后台登记值逐字一致）：$($plan.RedirectUri)" -ForegroundColor DarkGray
        Write-Host "  · 本机监听端口：$($plan.ListenPort)（$($plan.ListenSource)）" -ForegroundColor DarkGray
        Write-Host '（-PrintOnly：打印完就退出，不起监听）' -ForegroundColor DarkGray
        Write-Host '授权后浏览器会跳到 redirect_uri 指向的地址 —— 那个页面打不开是正常的。' -ForegroundColor DarkGray
        Write-Host '把地址栏里的整条 URL（或只取 ?code= 后面那段）贴回来即可：' -ForegroundColor DarkGray
        Write-Host "  pwsh -File scripts/tesla-authorize.ps1 -Code '<code或URL>' -RedirectUri '$RedirectUri'" -ForegroundColor DarkGray
        Write-Host '══════════════════════════════════════════════════════════' -ForegroundColor Cyan
        exit 0
    }

    # ── 监听回调 ──────────────────────────────────────────
    $listener = New-Object System.Net.HttpListener
    $listener.Prefixes.Add("http://localhost:$($plan.ListenPort)/")
    try {
        $listener.Start()
    } catch {
        throw "起监听失败（http://localhost:$($plan.ListenPort)/）：$($_.Exception.Message)`n⇒ 常见原因：端口被别的服务占着（或本机没有该端口的 URL 保留权限）。`n⇒ 改用贴码模式即可（不占任何端口）：pwsh -File scripts/tesla-authorize.ps1 -PrintOnly"
    }
    Write-Host " 正在等待回调（$($plan.RedirectUri)）… 授权后自动继续。" -ForegroundColor DarkGray
    Write-Host '══════════════════════════════════════════════════════════' -ForegroundColor Cyan
    Write-Host ''

    $ctx = $listener.GetContext()
    # 手动解析 query（不依赖 System.Web，PowerShell 7 上不可靠）
    $q = @{}
    $qs = $ctx.Request.Url.Query
    if ($qs) {
        foreach ($pair in ($qs.TrimStart('?') -split '&')) {
            if ($pair -match '^([^=]+)=(.*)$') { $q[$Matches[1]] = [System.Uri]::UnescapeDataString($Matches[2]) }
        }
    }
    $listener.Stop()
    $Code = $q['code']
    $err = $q['error']
    $gotState = $q['state']
    if ($err) { throw "授权失败：$err $($q['error_description'])" }
    if (-not $Code) { throw "回调里没有 code。实际收到：$($ctx.Request.Url)" }
    if ($gotState -ne $state) { throw "state 不匹配（可能是 CSRF），请重试" }
    Write-Host "✓ 收到授权码（$($Code.Length) 字符）" -ForegroundColor Green
}
else {
    # 贴码模式：允许直接粘一整条回调 URL
    if ($Code -match 'code=([^&\s]+)') { $Code = $Matches[1] }
    Write-Host "✓ 使用贴回的授权码（$($Code.Length) 字符）" -ForegroundColor DarkGray
}

# ── 换 token ─────────────────────────────────────────────
$formFile = Join-Path $env:TEMP "tesla-auth-form.txt"
$form = [ordered]@{
    grant_type    = 'authorization_code'
    client_id     = $clientId
    client_secret = $clientSecret
    code          = $Code
    # ⚠️ code_verifier 必须带上！漏了它 Tesla 会回
    #    {"error":"invalid_request","error_description":"Invalid code_verifier"} ——
    #    因为 authorize 阶段用 SHA256(verifier) 登记了 code_challenge，
    #    换 token 阶段必须交出原始 verifier 让它重算比对。
    code_verifier = $verifier
    audience      = $fleetBase
    redirect_uri  = $RedirectUri
}
$pairs = $form.GetEnumerator() | ForEach-Object { "$([uri]::EscapeDataString($_.Key))=$([uri]::EscapeDataString([string]$_.Value))" }
[System.IO.File]::WriteAllText($formFile, ($pairs -join '&'), (New-Object System.Text.UTF8Encoding($false)))

$resp = & curl.exe -s -X POST --data "@$formFile" "$authBase/oauth2/v3/token" 2>&1
$body = ($resp -join "`n")
try { $tok = $body | ConvertFrom-Json } catch { throw "换 token 失败：$body" }
if (-not $tok.access_token) { throw "换 token 失败：$body" }
Remove-Item -LiteralPath $formFile -Force -ErrorAction SilentlyContinue

Write-Host "✓ 拿到 access_token（scope: $($tok.scope)）" -ForegroundColor Green
if (-not $tok.refresh_token) { throw "响应里没有 refresh_token —— 确认授权时带了 offline_access scope" }

# ── 写回 .env（原子） ────────────────────────────────────
$newLines = New-Object System.Collections.Generic.List[string]
$replaced = $false
foreach ($l in $envLines) {
    if ($l -match '^TESLA_REFRESH_TOKEN=') {
        $newLines.Add("TESLA_REFRESH_TOKEN=$($tok.refresh_token)"); $replaced = $true
    } else { $newLines.Add($l) }
}
if (-not $replaced) {
    $newLines.Add("TESLA_REFRESH_TOKEN=$($tok.refresh_token)")
    $newLines.Add("TESLA_REGION=$Region")
}
$tmp = "$envFile.tmp"
[System.IO.File]::WriteAllLines($tmp, $newLines, (New-Object System.Text.UTF8Encoding($false)))
Move-Item -LiteralPath $tmp -Destination $envFile -Force
Write-Host "✓ refresh_token 已写入 .env（原子替换）" -ForegroundColor Green

# ── 立刻验证：列车辆 + 取 lock_state ──────────────────────
Write-Host ''
Write-Host '── 验证 Fleet API ──' -ForegroundColor Cyan
$vehResp = & curl.exe -s -H "Authorization: Bearer $($tok.access_token)" "$fleetBase/api/1/vehicles" 2>&1
$vehRaw = ($vehResp -join "`n")
$veh = Get-TeslaVehicleList -JsonText $vehRaw
# ⚠️ 中国区把车辆列表包在 {"response":[...],"pagination":{...},"count":N} 里
#    （北美 / 欧洲区直接是数组）⇒ 旧写法直接遍历顶层 ⇒ 遍历到的是**包装对象本身**
#    ⇒ 打印成 "id= name=''" 的空字段 ⇒ 极易被误判成「车没授权」（2026-12-12 踩到）。
#    ⇒ 必须先按形状解包，再统计、再打印。
if ($veh.List.Count -gt 0) {
    $cntTxt = if ($null -ne $veh.Count) { "（API 报告 count=$($veh.Count)）" } else { '' }
    Write-Host "  共 $($veh.List.Count) 辆$cntTxt" -ForegroundColor Green
    foreach ($v in $veh.List) {
        $vid = Get-TeslaField -Obj $v -Name 'id'
        $nm  = Get-TeslaField -Obj $v -Name 'display_name'
        Write-Host "  车辆: id=$vid name='$nm'" -ForegroundColor DarkGray
    }
    $vid0 = Get-TeslaField -Obj $veh.List[0] -Name 'id'
    if ($vid0 -ne '未知') {
        $vdResp = & curl.exe -s -H "Authorization: Bearer $($tok.access_token)" "$fleetBase/api/1/vehicles/$vid0/vehicle_data?endpoints=lock_state" 2>&1
        $vdRaw = ($vdResp -join "`n")
        try {
            $vd = $vdRaw | ConvertFrom-Json
            # 中国区 vehicle_data 同样包在 {"response":{...}} 里
            if ($vd -and ($vd.PSObject.Properties.Name -contains 'response') -and $vd.response) { $vd = $vd.response }
            $lock = '未知'
            if ($vd -and ($vd.PSObject.Properties.Name -contains 'data') -and $vd.data) {
                $lock = Get-TeslaField -Obj $vd.data -Name 'lock_state'
            }
            if ($lock -ne '未知') { Write-Host "  lock_state = $lock" -ForegroundColor Green }
            else { Write-Host '  lock_state = 未知（响应里没有这个字段）' -ForegroundColor Yellow }
        } catch {
            Write-Host "  vehicle_data 响应无法解析：$($vdRaw.Substring(0,[Math]::Min(200,$vdRaw.Length)))" -ForegroundColor DarkGray
        }
    }
} else {
    Write-Host "  ⚠ 没读到车辆列表（响应形状：$($veh.Shape)）。可能是该 client 还没被授权车辆。" -ForegroundColor Yellow
    Write-Host "  响应前 300 字：$($vehRaw.Substring(0,[Math]::Min(300,$vehRaw.Length)))" -ForegroundColor DarkGray
}
Write-Host ''
Write-Host '接下来：docker compose up -d api --build 让服务端加载新凭据。' -ForegroundColor Cyan
