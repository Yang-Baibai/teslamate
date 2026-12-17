package com.teslamate.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import javax.net.ssl.SSLException

/**
 * ⚠️ **v0.242.0（去 Tailscale）**：网络错误文案的回归测试。
 *
 * 钉住两件事：
 *   1. 异常类型 → 提示是分得开的（DNS / 连不上 / 读超时 / 连接超时 / TLS / 其它）；
 *   2. **任何一条都不许再提 Tailscale** —— 去 Tailscale 后它不再是前提。
 */
class NetworkHintsTest {

    @Test
    fun unknownHostSaysDnsFailure() {
        val msg = hintForNetworkFailure(UnknownHostException("x"))
        assertTrue(msg, msg.contains("域名解析失败"))
    }

    @Test
    fun connectExceptionSaysCannotReachServer() {
        val msg = hintForNetworkFailure(ConnectException("x"))
        assertTrue(msg, msg.contains("连不上服务器"))
    }

    @Test
    fun readTimeoutSaysServerTooSlow() {
        val msg = hintForNetworkFailure(SocketTimeoutException("read timed out"))
        assertEquals("服务器响应太慢，请稍后重试", msg)
    }

    @Test
    fun connectTimeoutIsDistinguishedFromReadTimeout() {
        val msg = hintForNetworkFailure(SocketTimeoutException("timeout"))
        assertTrue(msg, msg.contains("超时"))
        assertFalse(msg, msg.contains("响应太慢"))
    }

    @Test
    fun sslExceptionMentionsHttpsAndCertificate() {
        val msg = hintForNetworkFailure(SSLException("handshake failed"))
        assertTrue(msg, msg.contains("HTTPS"))
        assertTrue(msg, msg.contains("证书"))
    }

    @Test
    fun otherIoExceptionIsGeneric() {
        assertEquals("网络异常，请稍后重试", hintForNetworkFailure(IOException("boom")))
    }

    @Test
    fun noneOfTheHintsMentionTailscale() {
        val all = listOf(
            UnknownHostException("x"),
            ConnectException("x"),
            SocketTimeoutException("timeout"),
            SocketTimeoutException("read timed out"),
            SSLException("x"),
            IOException("x"),
        ).map { hintForNetworkFailure(it) }
        for (msg in all) {
            assertFalse("不应再提 Tailscale：$msg", msg.contains("Tailscale", ignoreCase = true))
        }
    }
}
