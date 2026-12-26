#!/usr/bin/env pwsh
# 公网 HTTPS 入口：Tailscale Funnel 路径挂载（docs/29 §13）。
#
# 背景（2026-12-26）：
#   - 车主目标：手机**不装任何额外 App**，直接用现有车况 App 在外网访问数据；
#   - IPv6 直连还差电信网关超管口令放行 443/8443（未拿到）⇒ 先复用**已在运行的 Tailscale Funnel**；
#   - Funnel 是公网 HTTPS 入口（*.ts.net），外网访问者**不需要**安装 Tailscale 客户端；
#     TLS 证书由 Tailscale 自动签发/续期，serve 配置持久化在 tailscaled 状态里（重启保留）。
#
# 本脚本只做 Funnel 443 上的**路径挂载**（保留 `/` 公钥目录与 8443 遥测转发不动）：
#   /api     → http://127.0.0.1:8090/api      （App 全部 API，Bearer 鉴权）
#   /apk     → http://127.0.0.1:8090/apk      （APK 下载，短时效 HMAC 签名）
#   /healthz → http://127.0.0.1:8090/healthz  （最小健康检查，免鉴权）
#
# ⚠️ 在 Windows 上 `tailscale funnel --set-path ...` 需要**本地管理员**（Tailscale 的硬限制）。
# ⚠️ Tailscale Funnel 的路径挂载会**剥掉挂载前缀**再转发 ⇒ 目标必须带同样的前缀路径
#    （实测 2026-12-26：/probe → http://127.0.0.1:8090/api，请求 /probe/v1/health 命中 /api/v1/health）。
# ⚠️ 不要把 `/` 改成代理 8090（会顶掉 Tesla 公钥托管）；也不要 `tailscale funnel --https=443 off`
#    （会连根路径公钥一起关掉）。只加这三条挂载。
#
# 用法（管理员）：
#   pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/funnel-public-entry.ps1 -Action Apply
#   pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/funnel-public-entry.ps1 -Action Rollback
#   pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/funnel-public-entry.ps1 -Action Status
#   pwsh -NoProfile -ExecutionPolicy Bypass -File scripts/funnel-public-entry.ps1 -Action Verify
param(
    [ValidateSet('Status', 'Apply', 'Rollback', 'Verify')]
    [string]$Action = 'Status',
    [string]$HostName = '',
    [string]$RuntimeDir = '',
    [string]$EnvFile = ''
)

$ErrorActionPreference = 'Stop'

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole(
    [Security.Principal.WindowsBuiltInRole]::Administrator)

$RepoRoot = Split-Path -Parent $PSScriptRoot
if (-not $RuntimeDir) { $RuntimeDir = Join-Path $env:ProgramData 'TeslaMate-IPv6' }
if (-not $EnvFile) { $EnvFile = Join-Path $RepoRoot '.env' }

function Get-FunnelHost {
    if ($HostName) { return $HostName.Trim().TrimEnd('.') }
    $raw = tailscale status --json 2>$null | Out-String
    try {
        $j = $raw | ConvertFrom-Json
        $dns = [string]$j.Self.DNSName
        if ($dns) { return $dns.Trim().TrimEnd('.') }
    } catch { }
    return ''
}

$FunnelHost = Get-FunnelHost
if (-not $FunnelHost) {
    Write-Host '❌ 取不到 Tailscale 主机名（tailscale status --json 的 Self.DNSName 为空）。'
    Write-Host '   确认 Tailscale 服务在运行；或用 -HostName 指定。'
    exit 2
}
$BaseUrl = "https://$FunnelHost"

function Invoke-TailscaleFunnel {
    param([string[]]$CliArgs)
    $out = & tailscale funnel @CliArgs 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0) {
        Write-Host "❌ tailscale funnel $($CliArgs -join ' ') 失败："
        Write-Host $out
        exit 1
    }
    return $out
}

function Get-FunnelStatusJson {
    $raw = tailscale funnel status --json 2>&1 | Out-String
    if ($LASTEXITCODE -ne 0) {
        Write-Host '❌ tailscale funnel status --json 失败：'
        Write-Host $raw
        exit 1
    }
    return $raw
}

function Get-HttpCode {
    param([string]$Url, [string]$Token = '')
    $curlArgs = @('-sS', '-o', 'NUL', '-w', '%{http_code}', '--max-time', '25', $Url)
    if ($Token) { $curlArgs = @('-H', "Authorization: Bearer $Token") + $curlArgs }
    $code = & curl.exe @curlArgs 2>$null
    return ([string]$code).Trim()
}

switch ($Action) {
    'Status' {
        Write-Host "公网入口（Tailscale Funnel）：$BaseUrl"
        Write-Host (Get-FunnelStatusJson)
        exit 0
    }
    'Apply' {
        if (-not $isAdmin) {
            Write-Host '❌ Apply 需要管理员身份运行（Windows 上 tailscale funnel --set-path 要求本地管理员）。'
            Write-Host '   请以管理员身份打开 PowerShell 后重试。'
            exit 1
        }
        if (-not (Test-Path -LiteralPath $RuntimeDir)) {
            New-Item -ItemType Directory -Path $RuntimeDir -Force | Out-Null
        }
        $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
        $backup = Join-Path $RuntimeDir "funnel-backup-$stamp.json"
        Get-FunnelStatusJson | Set-Content -Encoding utf8 $backup
        Write-Host "已备份当前 Funnel 配置：$backup"

        Invoke-TailscaleFunnel @('--bg', '--set-path', '/api', 'http://127.0.0.1:8090/api') | Out-Null
        Invoke-TailscaleFunnel @('--bg', '--set-path', '/apk', 'http://127.0.0.1:8090/apk') | Out-Null
        Invoke-TailscaleFunnel @('--bg', '--set-path', '/healthz', 'http://127.0.0.1:8090/healthz') | Out-Null
        Write-Host '✅ 已挂载 /api、/apk、/healthz（保留 / 公钥目录与 8443 遥测转发）。'
        Write-Host (Get-FunnelStatusJson)
        exit 0
    }
    'Rollback' {
        if (-not $isAdmin) {
            Write-Host '❌ Rollback 需要管理员身份运行（Windows 上 tailscale funnel --set-path 要求本地管理员）。'
            exit 1
        }
        Invoke-TailscaleFunnel @('--set-path', '/api', 'off') | Out-Null
        Invoke-TailscaleFunnel @('--set-path', '/apk', 'off') | Out-Null
        Invoke-TailscaleFunnel @('--set-path', '/healthz', 'off') | Out-Null
        Write-Host '✅ 已移除 /api、/apk、/healthz 挂载；/ 公钥目录与 8443 遥测转发保持不变。'
        Write-Host (Get-FunnelStatusJson)
        exit 0
    }
    'Verify' {
        $checks = @()
        $checks += [pscustomobject]@{ Name = 'GET /healthz (免鉴权)'; Expect = '200'; Code = (Get-HttpCode "$BaseUrl/healthz") }
        $checks += [pscustomobject]@{ Name = 'GET /api/v1/cars (无令牌 → 401)'; Expect = '401'; Code = (Get-HttpCode "$BaseUrl/api/v1/cars") }
        $checks += [pscustomobject]@{ Name = 'GET /apk/teslamate-app.apk (无签名 → 403)'; Expect = '403'; Code = (Get-HttpCode "$BaseUrl/apk/teslamate-app.apk") }
        $checks += [pscustomobject]@{ Name = 'GET 公钥 (Tesla 托管)'; Expect = '200'; Code = (Get-HttpCode "$BaseUrl/.well-known/appspecific/com.tesla.3p.public-key.pem") }
        $checks += [pscustomobject]@{ Name = 'GET /grafana (不暴露)'; Expect = '404'; Code = (Get-HttpCode "$BaseUrl/grafana") }

        if (Test-Path -LiteralPath $EnvFile) {
            $tok = ((Get-Content -LiteralPath $EnvFile -Encoding utf8 | Where-Object { $_ -match '^API_TOKEN=' } | Select-Object -First 1) -split '=', 2)[1]
            if ($tok) {
                $tok = $tok.Trim()
                $latestRaw = & curl.exe -sS --max-time 25 -H "Authorization: Bearer $tok" "$BaseUrl/api/v1/app/latest" 2>$null
                try {
                    $latest = $latestRaw | ConvertFrom-Json
                    $apkBase = ([string]$latest.apk_url -split '\?')[0]
                    $ok = ($apkBase -eq "$BaseUrl/apk/teslamate-app.apk") -and ([string]$latest.apk_url -match 'exp=\d+') -and ([string]$latest.apk_url -match 'sig=[0-9a-f]+')
                    $checks += [pscustomobject]@{ Name = 'GET /api/v1/app/latest (带令牌 → apk_url 基址为 https://主机/apk/... + exp + sig)'; Expect = 'ok'; Code = $(if ($ok) { 'ok' } else { 'BAD: ' + $apkBase }) }
                } catch {
                    $checks += [pscustomobject]@{ Name = 'GET /api/v1/app/latest (带令牌)'; Expect = 'ok'; Code = '解析失败' }
                }
            }
        }

        $bad = 0
        foreach ($c in $checks) {
            $pass = ($c.Code -eq $c.Expect)
            if (-not $pass) { $bad++ }
            Write-Host ("{0} {1} → {2}（期望 {3}）" -f $(if ($pass) { '✅' } else { '❌' }), $c.Name, $c.Code, $c.Expect)
        }
        if ($bad -gt 0) {
            Write-Host "❌ 有 $bad 项不符合预期。"
            exit 1
        }
        Write-Host '✅ 公网入口全部检查通过。'
        exit 0
    }
}
