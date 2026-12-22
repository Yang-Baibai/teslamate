#!/usr/bin/env pwsh
# 更新 DuckDNS 的 AAAA 记录为当前稳定的全局 IPv6（docs/29 IPv6 直连）。
#
# 配置来源：<仓库根>/.env.ipv6（已被 .gitignore 的 .env.* 忽略；模板见 scripts/ipv6.env.example）
#   DUCKDNS_DOMAIN=<子域名，不含 .duckdns.org>
#   DUCKDNS_TOKEN=<DuckDNS 账号页的 token>
#   DDNS_INTERFACE=（可选，例如 WLAN；不填则自动选最稳定的全局 IPv6）
#
# 用法：
#   pwsh -NoProfile -File scripts/update-ddns.ps1            # 正常更新（地址未变则跳过 API 调用）
#   pwsh -NoProfile -File scripts/update-ddns.ps1 -Force     # 强制调用 API
#   pwsh -NoProfile -File scripts/update-ddns.ps1 -ResolveOnly  # 只打印选中的 IPv6（排障用）
param(
    [string]$EnvFile = '',
    [string]$StateFile = '',
    [switch]$Force,
    [switch]$ResolveOnly
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'ipv6-lib.ps1')

$RepoRoot = Split-Path -Parent $PSScriptRoot
if (-not $EnvFile) { $EnvFile = Join-Path $RepoRoot '.env.ipv6' }
if (-not $StateFile) { $StateFile = Join-Path $env:ProgramData 'TeslaMate-IPv6\ddns-last.txt' }

$envMap = Read-EnvFile -Path $EnvFile
$interfaceAlias = Get-EnvValue $envMap 'DDNS_INTERFACE'

$selected = Get-HostPublicIPv6 -InterfaceAlias $interfaceAlias
if (-not $selected) {
    Write-Host '未找到稳定的全局 IPv6 地址（已排除临时隐私地址与链路本地地址）。'
    exit 3
}
$ipv6 = $selected.IPAddress

if ($ResolveOnly) {
    Write-Host $ipv6
    exit 0
}

$domain = Get-EnvValue $envMap 'DUCKDNS_DOMAIN'
$token = Get-EnvValue $envMap 'DUCKDNS_TOKEN'
if (-not $domain -or -not $token) {
    Write-Host "缺少 DUCKDNS_DOMAIN / DUCKDNS_TOKEN（配置文件：$EnvFile）。"
    exit 2
}
$domain = $domain.Trim().TrimEnd('.').ToLowerInvariant()
if ($domain.EndsWith('.duckdns.org')) { $domain = $domain.Substring(0, $domain.Length - '.duckdns.org'.Length) }
if ($domain -notmatch '^[a-z0-9-]+$') {
    Write-Host 'DUCKDNS_DOMAIN 只填子域名（如 teslamate），不要带 https:// 或路径。'
    exit 2
}

$last = ''
if (Test-Path -LiteralPath $StateFile) {
    try { $last = ((Get-Content -LiteralPath $StateFile -Encoding UTF8 -TotalCount 1) -as [string]).Trim() } catch { $last = '' }
}
if (-not $Force -and $last -eq $ipv6) {
    Write-Host "IPv6 未变化，跳过 DuckDNS 更新：$ipv6"
    exit 0
}

# ⚠️ 只传 ipv6=，不传 ip=（否则 DuckDNS 会用请求来源自动覆盖 A 记录）。
# token 只在 HTTP 查询串里，不放进本机进程命令行；出错信息也会先抹掉 token。
$query = 'domains=' + [uri]::EscapeDataString($domain) +
         '&token=' + [uri]::EscapeDataString($token) +
         '&ipv6=' + [uri]::EscapeDataString($ipv6) +
         '&verbose=true'
$uri = 'https://www.duckdns.org/update?' + $query
try {
    $resp = Invoke-WebRequest -Uri $uri -Method Get -TimeoutSec 25 -UseBasicParsing
    # PowerShell 7：响应缺少 Content-Type 时 Content 是 byte[]，直接 [string] 会得到
    # "79 75 10 ..." 这样的字节数字串 ⇒ ^OK 判定失败（而 DuckDNS 其实已更新）⇒ 必须按 UTF-8 解码。
    if ($resp.Content -is [byte[]]) {
        $text = [System.Text.Encoding]::UTF8.GetString($resp.Content)
    } else {
        $text = [string]$resp.Content
    }
} catch {
    $msg = Protect-SecretText ([string]$_.Exception.Message) $token
    Write-Host "DuckDNS 请求失败：$msg"
    exit 4
}

$firstLine = (($text -split "`r?`n") | Select-Object -First 1).Trim()
if ($firstLine -notmatch '^OK') {
    Write-Host ('DuckDNS 返回异常：' + (Protect-SecretText $text.Trim() $token))
    exit 5
}

try {
    $stateDir = Split-Path -Parent $StateFile
    if ($stateDir -and -not (Test-Path -LiteralPath $stateDir)) {
        New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
    }
    Set-Content -LiteralPath $StateFile -Value $ipv6 -Encoding ASCII -Force
} catch {
    Write-Host "⚠️ 已更新 DuckDNS，但写状态文件失败：$($_.Exception.Message)"
}

Write-Host "DuckDNS 已更新：$domain.duckdns.org → $ipv6"
exit 0
