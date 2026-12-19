package com.teslamate.app

import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import javax.net.ssl.SSLException

/**
 * 网络异常 → 可直接展示的中文提示（纯函数）。
 *
 * ⚠️ **v0.242.0（去 Tailscale）**：原来 Api.kt 里这几句话把失败原因钉死在
 * 「Tailscale 没连上」—— 那是旧部署（ADR #9 的 Tailscale 隧道）专属的措辞。
 * 现在的方向是 App 直连公网 https:// 地址（docs/29），
 * 所以这里只按**异常本身**给中性、可操作的提示，不再提任何特定组网工具。
 *
 * 函数名以 `hint` 开头：客户端闸门 6（孤儿长文字）要求独立文件里的可见文案
 * 挂在 `hint*` / `note*` 这类可审计的入口上，而不是裸常量。
 */
fun hintForNetworkFailure(e: IOException): String = when (e) {
    is UnknownHostException ->
        "连不上服务器（域名解析失败）。请检查设置里的服务器地址和手机网络。"
    is SocketTimeoutException -> {
        // ⚠️ 连接超时与读取超时是**两件事**，文案必须分开：
        //   连接超时 = 根本没连上（服务器没起 / 网络不通）
        //   读取超时 = 连上了但服务器算得太慢（OkHttp 的读取超时 message 带 "read"）
        val isRead = e.message?.contains("read", ignoreCase = true) == true
        if (isRead) "服务器响应太慢，请稍后重试"
        else "连接服务器超时。请检查服务器是否在运行，以及当前网络能否访问它。"
    }
    is SSLException ->
        "HTTPS 安全连接失败，请检查服务器地址与证书是否有效。"
    is ConnectException ->
        "连不上服务器。请确认服务器正在运行，且当前网络能访问该地址。"
    else -> "网络异常，请稍后重试"
}
