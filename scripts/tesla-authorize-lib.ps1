# ─────────────────────────────────────────────────────────────
# Tesla 授权脚本的**纯逻辑**部分（回调计划 / 中国区车辆列表解包）
#
# 为什么拆出来：
#   授权脚本要**车主本人登录**才能走完（那属于认证，不在本轮范围）⇒
#   平时**没法**验证「回调计划算得对不对」「中国区车辆列表解包对不对」⇒
#   这两件事抽成纯函数 ⇒ scripts/tesla-authorize-selftest.ps1 用样本数据就能自测。
#
# ⚠️ 本文件**不读 .env、不发网络请求** ⇒ 自测不碰任何凭据。
# ⚠️ 纯逻辑住在**一个**文件里 ⇒ 授权脚本与自测脚本用的是同一份实现，不会漂。
# ─────────────────────────────────────────────────────────────

function Resolve-TeslaCallbackPlan {
    <#
      .SYNOPSIS
        算出「发给 Tesla 的 redirect_uri」与「本机要监听的端口」这一对**必须一致**的东西。

      .DESCRIPTION
        这是**两件事**：
          · redirect_uri = Tesla 后台登记的那个值（**逐字匹配**，多一个字符就 400
            「We don't recognize this redirect_uri」）；
          · 监听端口   = 本机接收回调的端口。

        但两者**必须一致** ⇒
          · 默认（没显式给 -Port）⇒ 监听端口**自动跟随** redirect_uri 的端口；
          · 显式给了 -Port 且不一致 ⇒ **直接抛错退出**
            （绝不出现「回调打在一个没人监听的端口上」这种静默失败）。

      .PARAMETER RedirectUri
        发给 Tesla 的回调地址（完整 http/https URL）。

      .PARAMETER Port
        本地监听端口。0 = 自动跟随 redirect_uri 的端口。

      .PARAMETER PortExplicit
        调用方是不是**显式**给了 -Port（用来区分「没给」与「给了 0」）。

      .OUTPUTS
        PSCustomObject：RedirectUri / Scheme / Host / Port / Path / IsLocal /
                        ListenPort / ListenSource
    #>
    param(
        [Parameter(Mandatory = $true)][string]$RedirectUri,
        [int]$Port = 0,
        [bool]$PortExplicit = $false
    )

    $uri = $null
    try { $uri = [System.Uri]$RedirectUri } catch { $uri = $null }
    if (-not $uri -or -not $uri.IsAbsoluteUri -or ($uri.Scheme -ne 'http' -and $uri.Scheme -ne 'https')) {
        throw "RedirectUri 不是完整的 http/https 地址（解析失败）：$RedirectUri"
    }

    $hostName  = $uri.Host
    $uriPort   = $uri.Port
    $isLocal   = @('localhost', '127.0.0.1', '::1', '[::1]') -contains $hostName.ToLowerInvariant()
    $listen    = $uriPort
    $source    = '自动跟随 redirect_uri'

    # ⚠️ 显式给了 -Port **且不是 0** 才算「指定了端口」⇒ -Port 0 一律当「自动跟随」。
    if ($PortExplicit -and $Port -ne 0) {
        if ($Port -ne $uriPort) {
            throw ("监听端口与 redirect_uri 的端口不一致 —— 这会让回调**静默收不到**：" + [Environment]::NewLine +
                   "  · 发给 Tesla 的 redirect_uri ：$RedirectUri  ⇒ Tesla 会回调到端口 $uriPort" + [Environment]::NewLine +
                   "  · 本机要监听的端口         ：$Port" + [Environment]::NewLine +
                   "两者不一致 ⇒ 浏览器跳过去时没人接 ⇒ 永远等不到 code。" + [Environment]::NewLine +
                   "修法二选一：" + [Environment]::NewLine +
                   "  · 去掉 -Port（默认**自动跟随** redirect_uri 的端口 $uriPort）" + [Environment]::NewLine +
                   "  · 把 -Port 改成 $uriPort")
        }
        $listen = $Port
        $source = '显式 -Port'
    }

    return [pscustomobject]@{
        RedirectUri  = $RedirectUri
        Scheme       = $uri.Scheme
        Host         = $hostName
        Port         = $uriPort
        Path         = $uri.AbsolutePath
        IsLocal      = $isLocal
        ListenPort   = $listen
        ListenSource = $source
    }
}

function Get-TeslaVehicleList {
    <#
      .SYNOPSIS
        按**实际响应形状**把车辆列表解包出来（中国区是包裹对象，其它区是裸数组）。

      .DESCRIPTION
        中国区 /api/1/vehicles 的响应是：
            {"response":[ {...}, {...} ], "pagination":{...}, "count":2}
        北美 / 欧洲区直接是数组。
        ⇒ 直接遍历顶层会把**包装对象本身**当成一辆车 ⇒ 打印成 "id= name=''" 的空字段
        ⇒ 很容易被误判成「车没授权」（2026-12-12 重新授权时踩到）。
        ⇒ 两种形状都要认；字段缺失一律写「未知」，**不打印空值**。
    #>
    param([AllowNull()][string]$JsonText)

    $list  = @()
    $count = $null
    $shape = 'none'

    if ([string]::IsNullOrWhiteSpace($JsonText)) {
        return [pscustomobject]@{ List = $list; Count = $count; Shape = $shape }
    }

    # ⚠️ 必须用 -NoEnumerate：否则 ConvertFrom-Json 会把**顶层数组摊平**到管道里
    #    ⇒ 只有一辆车时拿到的是「那辆车」而不是「数组」⇒ 形状判断会失准。
    try { $json = $JsonText | ConvertFrom-Json -NoEnumerate } catch { $json = $null }
    if ($null -eq $json) {
        return [pscustomobject]@{ List = $list; Count = $count; Shape = $shape }
    }

    if ($json -is [System.Array]) {
        $shape = 'array'
        $list  = @($json)
    } elseif ($json.PSObject.Properties.Name -contains 'response') {
        $shape = 'wrapped'
        if ($null -ne $json.response) { $list = @($json.response) }
        if ($json.PSObject.Properties.Name -contains 'count') { $count = $json.count }
    } elseif (@('id', 'vin', 'display_name') | Where-Object { $json.PSObject.Properties.Name -contains $_ }) {
        # 兜底：有人把**单辆车**的对象直接喂进来 ⇒ 当成一辆车（不是包装对象）
        $shape = 'single'
        $list  = @($json)
    } else {
        $shape = 'unknown'
    }

    return [pscustomobject]@{ List = $list; Count = $count; Shape = $shape }
}

function Get-TeslaField {
    <#
      .SYNOPSIS
        取一个字段；**缺失 / 空串 / null 一律返回「未知」**，绝不返回空值。

      .DESCRIPTION
        打印 "id= name=''" 这种空字段，等于把「读不到」说成「没有」⇒
        与 ADR #46「宁可说不知道」同型 ⇒ 缺字段时写「未知」。
    #>
    param(
        [Parameter(Mandatory = $true)][AllowNull()]$Obj,
        [Parameter(Mandatory = $true)][string]$Name,
        [string]$Fallback = '未知'
    )

    if ($null -eq $Obj) { return $Fallback }
    if (-not ($Obj.PSObject.Properties.Name -contains $Name)) { return $Fallback }
    $v = $Obj.$Name
    if ($null -eq $v) { return $Fallback }
    if ($v -is [string] -and $v.Trim() -eq '') { return $Fallback }
    return $v
}
