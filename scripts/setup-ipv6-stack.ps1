#!/usr/bin/env pwsh
# 一次性配置「家庭 IPv6 直连」入口（docs/29）：防火墙 + 8443 端口转发 + Caddy + 计划任务。
#
# 前提（先由车主本人完成）：
#   1. <仓库根>/.env.ipv6 已填 IPV6_HOST / DUCKDNS_DOMAIN / DUCKDNS_TOKEN / ACME_EMAIL；
#   2. lego 与 caddy 已放在 C:\ProgramData\TeslaMate-IPv6\bin\（lego.exe / caddy.exe）；
#   3. 已运行 scripts/renew-ipv6-cert.ps1 取得 CERTS_DIR\server.crt|key；
#   4. 两级路由器（小米 + 光猫）已按 docs/29 §3 放行 IPv6 入站；
#   5. .env 已按 docs/29 §6 切到相对 APP_APK_URL（及迁移遥测时的 TELEMETRY_HOST）。
#
# 本脚本需要**管理员**（防火墙规则 / netsh portproxy / 注册计划任务）。
# 用法：
#   pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/setup-ipv6-stack.ps1
# 可加 -SkipFirewall / -SkipPortProxy / -SkipTasks / -SkipStart 做分步排查。
param(
    [string]$EnvFile = '',
    [string]$EnvIpv6File = '',
    [string]$RuntimeDir = '',
    [string]$CaddyPath = '',
    [string]$LegoPath = '',
    [string]$PublicKeyDir = '',
    [switch]$SkipFirewall,
    [switch]$SkipPortProxy,
    [switch]$SkipTasks,
    [switch]$SkipStart
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'ipv6-lib.ps1')

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole(
    [Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Host '❌ 需要管理员身份运行（防火墙规则 / netsh portproxy / 计划任务）。'
    Write-Host '   请右键 PowerShell → 以管理员身份运行后重试。'
    exit 1
}

$RepoRoot = Split-Path -Parent $PSScriptRoot
if (-not $EnvFile) { $EnvFile = Join-Path $RepoRoot '.env' }
if (-not $EnvIpv6File) { $EnvIpv6File = Join-Path $RepoRoot '.env.ipv6' }
if (-not $RuntimeDir) { $RuntimeDir = Join-Path $env:ProgramData 'TeslaMate-IPv6' }
if (-not $CaddyPath) { $CaddyPath = Join-Path $RuntimeDir 'bin\caddy.exe' }
if (-not $LegoPath) { $LegoPath = Join-Path $RuntimeDir 'bin\lego.exe' }

$mainEnv = Read-EnvFile -Path $EnvFile
$ipv6Env = Read-EnvFile -Path $EnvIpv6File
$HostName = Get-EnvValue $ipv6Env 'IPV6_HOST'
if (-not $HostName -or $HostName -like '*<*' -or $HostName -like '*>*') {
    Write-Host "缺少 IPV6_HOST（配置文件：$EnvIpv6File）。"
    exit 2
}
if ($HostName -notmatch '^[A-Za-z0-9.-]+$') {
    Write-Host "IPV6_HOST 格式不对：只填完整主机名（不要带 https:// 或路径）。"
    exit 2
}
$HostName = $HostName.ToLowerInvariant()

$CertDir = Get-EnvValue $mainEnv 'CERTS_DIR'
if (-not $CertDir) {
    Write-Host '缺少 CERTS_DIR（配置文件：.env）—— 无法定位 server.crt / server.key。'
    exit 2
}
if (-not $PublicKeyDir) {
    $PublicKeyDir = Get-EnvValue $ipv6Env 'PUBLIC_KEY_DIR' (Join-Path $env:USERPROFILE 'tesla-key')
}
$certCrt = Join-Path $CertDir 'server.crt'
$certKey = Join-Path $CertDir 'server.key'
$pubKeyFile = Join-Path $PublicKeyDir '.well-known\appspecific\com.tesla.3p.public-key.pem'

if (-not (Test-Path -LiteralPath $certCrt) -or -not (Test-Path -LiteralPath $certKey)) {
    Write-Host "❌ 找不到证书：$certCrt / $certKey"
    Write-Host '   先运行 scripts/renew-ipv6-cert.ps1 申请证书（需要 .env.ipv6 的 DuckDNS 令牌）。'
    exit 2
}
if (-not (Test-Path -LiteralPath $pubKeyFile)) {
    Write-Host "❌ 找不到应用公钥文件：$pubKeyFile"
    exit 2
}
if (-not (Test-Path -LiteralPath $CaddyPath)) {
    Write-Host "❌ 找不到 caddy.exe：$CaddyPath"
    Write-Host '   从 https://caddyserver.com/download 下载 Windows amd64 版，解压后放到该路径（或用 -CaddyPath 指定）。'
    exit 2
}
if (-not (Test-Path -LiteralPath $LegoPath)) {
    Write-Host "❌ 找不到 lego.exe：$LegoPath"
    Write-Host '   从 https://github.com/go-acme/lego/releases 下载 Windows amd64 版，解压后放到该路径（或用 -LegoPath 指定）。'
    exit 2
}

New-Item -ItemType Directory -Force -Path $RuntimeDir | Out-Null
New-Item -ItemType Directory -Force -Path (Join-Path $RuntimeDir 'bin') | Out-Null

# ── 1. 生成 Caddyfile ─────────────────────────────────────────
# Caddy 直接监听 443（Go 监听双栈），反代到本机 127.0.0.1:8090；
# 只放行 /api/*、/apk/*、/healthz 与 Tesla 公钥 .well-known 路径，其余 404。
# 8443 不走 Caddy：由 netsh portproxy 原样转发到 127.0.0.1:4443，
# 让 fleet-telemetry 自己终结 mTLS（中间不剥客户端证书）。
$fwd = { param($p) $p -replace '\\', '/' }
$caddyfilePath = Join-Path $RuntimeDir 'Caddyfile'
$caddyLog = Join-Path $RuntimeDir 'caddy.log'
$caddyfile = @"
{
    admin 127.0.0.1:2019
    auto_https off
    log {
        output file "$(& $fwd $caddyLog)" {
            roll_size 5mb
            roll_keep 5
        }
        level INFO
    }
}

${HostName}:443 {
    tls "$(& $fwd $certCrt)" "$(& $fwd $certKey)"
    header Strict-Transport-Security "max-age=31536000"

    @public_key path /.well-known/appspecific/com.tesla.3p.public-key.pem
    handle @public_key {
        root * "$(& $fwd $PublicKeyDir)"
        file_server
    }
    handle /api/* {
        reverse_proxy 127.0.0.1:8090
    }
    handle /apk/* {
        reverse_proxy 127.0.0.1:8090
    }
    handle /healthz {
        reverse_proxy 127.0.0.1:8090
    }
    respond 404
}
"@
[System.IO.File]::WriteAllText($caddyfilePath, $caddyfile, (New-Object System.Text.UTF8Encoding($false)))
Write-Host "✅ 已生成 $caddyfilePath"

& $CaddyPath validate --config $caddyfilePath --adapter caddyfile
if ($LASTEXITCODE -ne 0) {
    Write-Host '❌ Caddyfile 校验失败（见上方输出）。'
    exit 3
}
Write-Host '✅ Caddyfile 校验通过'

# ── 2. Windows 防火墙入站放行 443 / 8443 ────────────────────
if (-not $SkipFirewall) {
    foreach ($port in 443, 8443) {
        $ruleName = "TeslaMate-IPv6-TCP-$port"
        Get-NetFirewallRule -DisplayName $ruleName -ErrorAction SilentlyContinue | Remove-NetFirewallRule -ErrorAction SilentlyContinue
        New-NetFirewallRule -DisplayName $ruleName -Direction Inbound -Action Allow -Protocol TCP -LocalPort $port `
            -Profile Any -Description "TeslaMate IPv6 direct (docs/29): allow inbound TCP $port" | Out-Null
        Write-Host "✅ 防火墙入站放行 TCP $port（规则名：$ruleName）"
    }
}

# ── 3. 8443 → 127.0.0.1:4443（raw TCP，保留 mTLS 端到端）────
if (-not $SkipPortProxy) {
    $svc = Get-Service iphlpsvc -ErrorAction SilentlyContinue
    if ($svc -and $svc.Status -ne 'Running') { Start-Service iphlpsvc }
    & netsh interface portproxy delete v6tov4 listenaddress=:: listenport=8443 2>$null | Out-Null
    & netsh interface portproxy add v6tov4 listenaddress=:: listenport=8443 connectaddress=127.0.0.1 connectport=4443 | Out-Null
    if ($LASTEXITCODE -ne 0) {
        Write-Host '❌ netsh portproxy 添加失败。'
        exit 4
    }
    Write-Host '✅ netsh portproxy：IPv6 [::]:8443 → 127.0.0.1:4443'
}

# ── 4. 计划任务（隐藏窗口用 conhost --headless，见 install-watch-task.ps1）──
if (-not $SkipTasks) {
    $user = "$env:USERDOMAIN\$env:USERNAME"
    $conhost = "$env:SystemRoot\System32\conhost.exe"
    $pwsh = (Get-Command pwsh.exe -ErrorAction SilentlyContinue).Source
    if (-not $pwsh) { $pwsh = 'C:\Program Files\PowerShell\7\pwsh.exe' }
    if (-not (Test-Path -LiteralPath $conhost)) { Write-Host "❌ 找不到 conhost.exe：$conhost"; exit 5 }
    if (-not (Test-Path -LiteralPath $pwsh)) { Write-Host "❌ 找不到 pwsh.exe：$pwsh"; exit 5 }

    function Get-ScriptPath([string]$Name) {
        # 优先用 ASCII 联接 C:\tm-ws（中文路径在计划任务里可能出岔子，见 AGENTS.md）
        $preferred = Join-Path 'C:\tm-ws\scripts' $Name
        if (Test-Path -LiteralPath $preferred) { return $preferred }
        return (Join-Path $PSScriptRoot $Name)
    }
    function Esc([string]$s) { return [System.Security.SecurityElement]::Escape($s) }

    $ddnsScript = Get-ScriptPath 'update-ddns.ps1'
    $certScript = Get-ScriptPath 'renew-ipv6-cert.ps1'

    function Register-TeslaTask([string]$Name, [string]$Description, [string]$TriggersXml, [string]$Command, [string]$Arguments, [string]$WorkingDirectory = '') {
        $wdXml = ''
        if ($WorkingDirectory) { $wdXml = "<WorkingDirectory>$(Esc $WorkingDirectory)</WorkingDirectory>" }
        $xml = @"
<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Author>$(Esc $user)</Author>
    <Description>$(Esc $Description)</Description>
    <URI>\$Name</URI>
  </RegistrationInfo>
  <Principals>
    <Principal id="Author">
      <UserId>$(Esc $user)</UserId>
      <LogonType>InteractiveToken</LogonType>
    </Principal>
  </Principals>
  <Settings>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <Hidden>true</Hidden>
  </Settings>
  <Triggers>
$TriggersXml
  </Triggers>
  <Actions Context="Author">
    <Exec>
      <Command>$(Esc $Command)</Command>
      <Arguments>$(Esc $Arguments)</Arguments>
      $wdXml
    </Exec>
  </Actions>
</Task>
"@
        Unregister-ScheduledTask -TaskName $Name -Confirm:$false -ErrorAction SilentlyContinue
        Register-ScheduledTask -TaskName $Name -Xml $xml -Force | Out-Null
        Write-Host "✅ 已注册计划任务：$Name"
    }

    $now = Get-Date
    $ddnsTriggers = @"
    <TimeTrigger>
      <StartBoundary>$($now.ToString('yyyy-MM-ddTHH:mm:ss'))</StartBoundary>
      <Repetition>
        <Interval>PT5M</Interval>
      </Repetition>
    </TimeTrigger>
"@
    Register-TeslaTask -Name 'TeslaMate-IPv6-DDNS' `
        -Description 'TeslaMate IPv6 DDNS：每 5 分钟检查稳定全局 IPv6 并更新 DuckDNS AAAA（docs/29）' `
        -TriggersXml $ddnsTriggers -Command $conhost `
        -Arguments "--headless ""$pwsh"" -NoProfile -ExecutionPolicy Bypass -File ""$ddnsScript""" `
        -WorkingDirectory $RuntimeDir

    $certTriggers = @"
    <CalendarTrigger>
      <StartBoundary>$($now.ToString('yyyy-MM-dd'))T03:30:00</StartBoundary>
      <ScheduleByDay>
        <DaysInterval>1</DaysInterval>
      </ScheduleByDay>
    </CalendarTrigger>
"@
    Register-TeslaTask -Name 'TeslaMate-IPv6-CertRenew' `
        -Description 'TeslaMate IPv6 证书续期：每天 03:30 检查，剩 <=30 天用 lego DNS-01 续期并重启容器/重下发/重载 Caddy（docs/29）' `
        -TriggersXml $certTriggers -Command $conhost `
        -Arguments "--headless ""$pwsh"" -NoProfile -ExecutionPolicy Bypass -File ""$certScript""" `
        -WorkingDirectory $RuntimeDir

    $caddyTriggers = @"
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>$(Esc $user)</UserId>
    </LogonTrigger>
"@
    Register-TeslaTask -Name 'TeslaMate-Caddy' `
        -Description 'TeslaMate IPv6 HTTPS 入口：Caddy 监听 443 反代 API 并托管 Tesla 公钥（docs/29）' `
        -TriggersXml $caddyTriggers -Command $conhost `
        -Arguments "--headless ""$CaddyPath"" run --config ""$caddyfilePath"" --adapter caddyfile" `
        -WorkingDirectory $RuntimeDir

    if (-not $SkipStart) {
        Stop-ScheduledTask -TaskName 'TeslaMate-Caddy' -ErrorAction SilentlyContinue
        Start-Sleep -Seconds 1
        Start-ScheduledTask -TaskName 'TeslaMate-Caddy'
        Start-Sleep -Seconds 3
        $listen = Get-NetTCPConnection -LocalPort 443 -State Listen -ErrorAction SilentlyContinue
        if ($listen) {
            Write-Host '✅ 443 端口已监听'
        } else {
            Write-Host '⚠️ 443 端口未监听 —— 查看 Caddy 日志：'
            if (Test-Path -LiteralPath $caddyLog) {
                Get-Content -LiteralPath $caddyLog -Tail 10 | ForEach-Object { Write-Host "   $_" }
            } else {
                Write-Host "   （日志文件还不存在：$caddyLog）"
            }
        }
    }
}

# ── 5. 配置自检提示（只读，不改 .env / 容器）─────────────────
$appApk = Get-EnvValue $mainEnv 'APP_APK_URL'
$telemetryHost = Get-EnvValue $mainEnv 'TELEMETRY_HOST'
if ($appApk -notlike '/apk/*') {
    Write-Host "⚠️ .env 的 APP_APK_URL 还不是站内相对路径（当前：$appApk）；按 docs/29 §6 改成 /apk/teslamate-app.apk 并重建 api。"
}
if ($telemetryHost -ne $HostName) {
    Write-Host "ℹ️ .env 的 TELEMETRY_HOST=$telemetryHost ≠ IPV6_HOST=$HostName；切遥测前按 docs/29 §7 修改并重建 api。"
}
Write-Host '完成。下一步按 docs/29 §8 验收：外部 IPv6 443/8443 可达、App 用 https://<IPV6_HOST> 可用、公钥 URL 200。'
exit 0
