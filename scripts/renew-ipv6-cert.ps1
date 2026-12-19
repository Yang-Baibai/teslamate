#!/usr/bin/env pwsh
# 用 lego + DuckDNS DNS-01（零成本）申请/续期 <IPV6_HOST> 的 Let's Encrypt 证书。
#
# 背景（docs/29 IPv6 直连）：
#   - 443（Caddy 反代）与 8443（fleet-telemetry mTLS）共用同一张证书；
#   - 证书写入 CERTS_DIR\server.crt / server.key（与 fleet-telemetry/config.json 一致）；
#   - 续期后必须：重启 fleet-telemetry（容器读新证书）→ 重下发遥测配置（车端配置 JWT 里存了旧 CA 链）
#     → 重载 Caddy（Caddy 不自动监视证书文件变化）。
#
# 配置：
#   <仓库根>/.env      ：CERTS_DIR、API_TOKEN（已有）
#   <仓库根>/.env.ipv6 ：IPV6_HOST、ACME_EMAIL、DUCKDNS_TOKEN
# 工具：lego.exe（默认 C:\ProgramData\TeslaMate-IPv6\bin\lego.exe；可用 -LegoPath 指定）
#
# 用法：
#   pwsh -NoProfile -File scripts/renew-ipv6-cert.ps1            # 剩余 <= 30 天才续期
#   pwsh -NoProfile -File scripts/renew-ipv6-cert.ps1 -Force     # 强制重新签发
#   pwsh -NoProfile -File scripts/renew-ipv6-cert.ps1 -CheckOnly # 只查看到期时间
param(
    [string]$EnvFile = '',
    [string]$EnvIpv6File = '',
    [string]$LegoPath = '',
    [switch]$Force,
    [switch]$CheckOnly
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'ipv6-lib.ps1')

$RepoRoot = Split-Path -Parent $PSScriptRoot
if (-not $EnvFile) { $EnvFile = Join-Path $RepoRoot '.env' }
if (-not $EnvIpv6File) { $EnvIpv6File = Join-Path $RepoRoot '.env.ipv6' }
$RuntimeDir = Join-Path $env:ProgramData 'TeslaMate-IPv6'
if (-not $LegoPath) { $LegoPath = Join-Path $RuntimeDir 'bin\lego.exe' }
$LegoDataDir = Join-Path $RuntimeDir 'lego-data'
$CaddyExe = Join-Path $RuntimeDir 'bin\caddy.exe'
$CaddyFile = Join-Path $RuntimeDir 'Caddyfile'
$ApiBase = 'http://127.0.0.1:8090'
$CarId = 1
$Container = 'teslamate-fleet-telemetry'

$mainEnv = Read-EnvFile -Path $EnvFile
$CertDir = Get-EnvValue $mainEnv 'CERTS_DIR'
if (-not $CertDir) { $CertDir = Join-Path $env:USERPROFILE 'tailscale-certs' }
$ipv6Env = Read-EnvFile -Path $EnvIpv6File
$Domain = Get-EnvValue $ipv6Env 'IPV6_HOST'
$Email = Get-EnvValue $ipv6Env 'ACME_EMAIL'
$Token = Get-EnvValue $ipv6Env 'DUCKDNS_TOKEN'

# ── 1. 查看到期时间（用 .NET 读 X509，不依赖 openssl，也不受中文区域设置影响）──
$leaf = Join-Path $CertDir 'server.crt'
$daysLeft = $null
if (Test-Path -LiteralPath $leaf) {
    try {
        $cert = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($leaf)
        try {
            $notAfter = $cert.NotAfter.ToUniversalTime()
            $daysLeft = ($notAfter - (Get-Date).ToUniversalTime()).TotalDays
            Write-Host ("当前 server.crt 到期: {0:yyyy-MM-dd HH:mm:ss} UTC（剩 {1:N1} 天）" -f $notAfter, $daysLeft)
        } finally {
            $cert.Dispose()
        }
    } catch {
        Write-Host "读取现有 server.crt 失败：$($_.Exception.Message)"
    }
} else {
    Write-Host "当前没有 CERTS_DIR\server.crt（$leaf）"
}

if ($CheckOnly) { exit 0 }

$needRenew = $Force -or ($null -eq $daysLeft) -or ($daysLeft -le 30)

if ($needRenew) {
    if (-not $Domain -or $Domain -like '*<*' -or $Domain -like '*>*') {
        Write-Host "缺少 IPV6_HOST（配置文件：$EnvIpv6File）。"
        exit 2
    }
    if (-not $Email) {
        Write-Host "缺少 ACME_EMAIL（配置文件：$EnvIpv6File）。"
        exit 2
    }
    if (-not $Token) {
        Write-Host "缺少 DUCKDNS_TOKEN（配置文件：$EnvIpv6File）。"
        exit 2
    }
    if (-not (Test-Path -LiteralPath $LegoPath)) {
        Write-Host "找不到 lego.exe：$LegoPath"
        Write-Host '请按 docs/29 的「工具准备」下载 lego 并放到该路径（或用 -LegoPath 指定）。'
        exit 3
    }

    New-Item -ItemType Directory -Force -Path $LegoDataDir | Out-Null
    $createdTokenEnv = $false
    if (-not $env:DUCKDNS_TOKEN) {
        $env:DUCKDNS_TOKEN = $Token
        $createdTokenEnv = $true
    }
    try {
        Write-Host "向 Let's Encrypt 申请/续期 $Domain（DNS-01 / DuckDNS）..."
        # lego 从环境变量 DUCKDNS_TOKEN 读取令牌；令牌不放进命令行参数（进程列表可见）。
        & $LegoPath --accept-tos --email $Email --domains $Domain --dns duckdns --path $LegoDataDir run
        if ($LASTEXITCODE -ne 0) {
            Write-Host "lego 失败（exit=$LASTEXITCODE）。"
            exit 4
        }
    } finally {
        if ($createdTokenEnv) { Remove-Item Env:\DUCKDNS_TOKEN -ErrorAction SilentlyContinue }
    }

    $srcCrt = Join-Path $LegoDataDir "certificates\$Domain.crt"
    $srcKey = Join-Path $LegoDataDir "certificates\$Domain.key"
    if (-not (Test-Path -LiteralPath $srcCrt) -or -not (Test-Path -LiteralPath $srcKey)) {
        Write-Host "lego 成功但找不到证书文件：$srcCrt / $srcKey"
        exit 5
    }
    New-Item -ItemType Directory -Force -Path $CertDir | Out-Null
    Copy-Item -LiteralPath $srcCrt -Destination (Join-Path $CertDir 'server.crt') -Force
    Copy-Item -LiteralPath $srcKey -Destination (Join-Path $CertDir 'server.key') -Force
    Write-Host "已写入 $CertDir\server.crt 与 server.key"

    # ── 2. 重启 fleet-telemetry 让它读到新证书（与旧 renew-telemetry-cert.ps1 同纪律）──
    $docker = (Get-Command docker.exe -ErrorAction SilentlyContinue).Source
    if (-not $docker) {
        $fallbackDocker = 'C:\Program Files\Docker\Docker\resources\bin\docker.exe'
        if (Test-Path -LiteralPath $fallbackDocker) { $docker = $fallbackDocker }
    }
    if (-not $docker) {
        Write-Host '找不到 docker.exe —— 证书已换但容器未重启，遥测会断。'
        exit 6
    }
    & $docker restart $Container | Out-Null
    if ($LASTEXITCODE -ne 0) { Write-Host "docker restart $Container 失败（exit=$LASTEXITCODE）。"; exit 6 }
    Start-Sleep -Seconds 3
    & $docker ps --filter "name=$Container" --format '{{.Names}} {{.Status}}'

    # ── 3. 重载 Caddy（如果已启用）──
    if ((Test-Path -LiteralPath $CaddyExe) -and (Test-Path -LiteralPath $CaddyFile)) {
        & $CaddyExe reload --config $CaddyFile --adapter caddyfile 2>$null | Out-Null
        if ($LASTEXITCODE -ne 0) {
            Write-Host '⚠️ caddy reload 失败；尝试重启计划任务 TeslaMate-Caddy...'
            try {
                Stop-ScheduledTask -TaskName 'TeslaMate-Caddy' -ErrorAction Stop
                Start-Sleep -Seconds 1
                Start-ScheduledTask -TaskName 'TeslaMate-Caddy' -ErrorAction Stop
            } catch {
                Write-Host "⚠️ Caddy 重启也失败：$($_.Exception.Message)（443 仍可能用旧证书）"
            }
        } else {
            Write-Host '已重载 Caddy（443 入口使用新证书）。'
        }
    } else {
        Write-Host 'ℹ️ 未启用 Caddy 443 入口（未找到 Caddyfile / caddy.exe），跳过重载。'
    }
}

# ── 4. 重下发遥测配置 ───────────────────────────────────────────
# 证书换了 ⇒ 必须强制重下发（车端存着旧 CA 链）；没换证书 ⇒ 只在配置快到期时重签。
function Redeploy-TelemetryConfig {
    param([string]$Reason, [bool]$ForceRedeploy = $false)
    $apiToken = Get-EnvValue (Read-EnvFile -Path $EnvFile) 'API_TOKEN'
    if (-not $apiToken) {
        Write-Host '⚠️ 读不到 API_TOKEN —— 跳过重下发（证书已换但车端配置还是旧的，遥测会断）。'
        return $false
    }
    $hdr = @{ Authorization = "Bearer $apiToken" }
    try {
        $st = Invoke-RestMethod -Uri "$ApiBase/api/v1/cars/$CarId/fleet_telemetry" -Headers $hdr -TimeoutSec 30
    } catch {
        Write-Host "⚠️ 查遥测配置现状失败：$($_.Exception.Message)"
        return $false
    }
    $days = -1
    if ($st.config_summary -and $null -ne $st.config_summary.days_left) {
        $days = [int]$st.config_summary.days_left
    }
    if (-not $ForceRedeploy -and $days -ge 30) {
        Write-Host ("遥测配置还有 {0} 天有效期 —— 不用重下发。" -f $days)
        return $true
    }
    try {
        $res = Invoke-RestMethod -Method POST -Uri "$ApiBase/api/v1/cars/$CarId/fleet_telemetry" -Headers $hdr -TimeoutSec 90
    } catch {
        Write-Host "⚠️ 重下发失败：$($_.Exception.Message)"
        return $false
    }
    Write-Host ("✅ 已重下发（{0}）：发出={1} 车端接受={2} 车端已采用={3} 配置剩余 {4} 天" -f $Reason, $res.sent, $res.accepted, $res.synced, $days)
    if ($res.message) { Write-Host ("   说明：{0}" -f $res.message) }
    return $true
}

if ($needRenew) {
    $okRedeploy = Redeploy-TelemetryConfig -Reason '证书已续期' -ForceRedeploy $true
} else {
    $okRedeploy = Redeploy-TelemetryConfig -Reason '配置快到期' -ForceRedeploy $false
}
if (-not $okRedeploy) { exit 7 }
exit 0
