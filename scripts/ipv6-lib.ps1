#!/usr/bin/env pwsh
# IPv6 直连（docs/29-独立远程访问方案.md）共享函数。
# 只在 PowerShell 7 下使用；被 update-ddns.ps1 / renew-ipv6-cert.ps1 / setup-ipv6-stack.ps1 点源加载。

function Read-EnvFile {
    param([Parameter(Mandatory = $true)][string]$Path)
    $map = @{}
    if (-not (Test-Path -LiteralPath $Path)) { return $map }
    foreach ($line in (Get-Content -LiteralPath $Path -Encoding UTF8)) {
        $t = ([string]$line).Trim()
        if ($t -eq '' -or $t.StartsWith('#')) { continue }
        $i = $t.IndexOf('=')
        if ($i -lt 1) { continue }
        $k = $t.Substring(0, $i).Trim()
        $v = $t.Substring($i + 1).Trim().Trim('"').Trim("'")
        $map[$k] = $v
    }
    return $map
}

function Get-EnvValue {
    param(
        [hashtable]$Map,
        [Parameter(Mandatory = $true)][string]$Key,
        [string]$Default = ''
    )
    if ($null -ne $Map -and $Map.ContainsKey($Key)) {
        $v = [string]$Map[$Key]
        if ($v -ne '') { return $v }
    }
    return $Default
}

# 判断是不是「公网可路由的全局单播 IPv6」：
# 排除链路本地 fe80::/10、站点本地、组播、回环、IPv4 映射地址、ULA fc00::/7。
function Test-GlobalIPv6Address {
    param([string]$Address)
    if ([string]::IsNullOrWhiteSpace($Address)) { return $false }
    $ip = $null
    if (-not [System.Net.IPAddress]::TryParse($Address, [ref]$ip)) { return $false }
    if ($ip.AddressFamily -ne [System.Net.Sockets.AddressFamily]::InterNetworkV6) { return $false }
    if ($ip.IsIPv6LinkLocal -or $ip.IsIPv6SiteLocal -or $ip.IsIPv6Multicast -or $ip.IsIPv6Loopback) { return $false }
    if ($ip.IsIPv4MappedToIPv6) { return $false }
    $s = $ip.ToString().ToLowerInvariant()
    if ($s.StartsWith('fc') -or $s.StartsWith('fd')) { return $false }
    return $true
}

# 从 Get-NetIPAddress 的结果里挑「稳定」的全局 IPv6。
# 为什么不选临时隐私地址：SuffixOrigin=Random 的地址约 1 小时轮换一次，
# 写进 AAAA 会让 DDNS 追着换（而且证书/Telemetry 域名指向的地址很快失效）。
# 优先选非 Random、Preferred、PreferredLifetime 最长的那个（通常是 RouterAdvertisement + Link 后缀）。
function Select-StableGlobalIPv6 {
    param(
        [Parameter(Mandatory = $true)][object[]]$Addresses,
        [string]$InterfaceAlias = ''
    )
    $candidates = @()
    foreach ($a in @($Addresses)) {
        if ($null -eq $a) { continue }
        $alias = [string]$a.InterfaceAlias
        if ($InterfaceAlias -and $alias -and $alias -ne $InterfaceAlias) { continue }
        $state = [string]$a.AddressState
        if ($state -and $state -ne 'Preferred') { continue }
        $prefixOrigin = [string]$a.PrefixOrigin
        if ($prefixOrigin -and $prefixOrigin -eq 'WellKnown') { continue }
        $suffixOrigin = [string]$a.SuffixOrigin
        if ($suffixOrigin -and $suffixOrigin -eq 'Random') { continue }
        $addr = [string]$a.IPAddress
        if (-not (Test-GlobalIPv6Address $addr)) { continue }
        $prefSec = 0.0
        if ($null -ne $a.PreferredLifetime) {
            try { $prefSec = ([TimeSpan]$a.PreferredLifetime).TotalSeconds } catch { $prefSec = 0.0 }
        }
        $candidates += [pscustomobject]@{
            IPAddress        = $addr
            InterfaceAlias   = $alias
            PrefixOrigin     = $prefixOrigin
            SuffixOrigin     = $suffixOrigin
            PreferredSeconds = $prefSec
        }
    }
    if ($candidates.Count -eq 0) { return $null }
    return ($candidates | Sort-Object -Property PreferredSeconds -Descending | Select-Object -First 1)
}

function Get-HostPublicIPv6 {
    param([string]$InterfaceAlias = '')
    $addrs = @(Get-NetIPAddress -AddressFamily IPv6 -ErrorAction Stop)
    return Select-StableGlobalIPv6 -Addresses $addrs -InterfaceAlias $InterfaceAlias
}

# 日志/错误信息里抹掉令牌：绝不把 token 打进控制台或日志。
function Protect-SecretText {
    param([string]$Text, [string]$Secret)
    if ([string]::IsNullOrEmpty($Text)) { return '' }
    if ([string]::IsNullOrEmpty($Secret)) { return $Text }
    return $Text.Replace($Secret, '***')
}
