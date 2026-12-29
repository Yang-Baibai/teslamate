package com.teslamate.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * ⚠️ **v0.255.0**：默认入口切换（Tailscale Funnel → SakuraFrp）的纯函数判据。
 *
 * 盯住：
 * - 只认旧 Funnel 的 `*.ts.net` 主机名；局域网 / 第三方地址不动；
 * - 一次性迁移：旧 Funnel → 新默认；已迁过 / 手动保存过（migrated=true）⇒ 保留已存（回退不被覆盖）；
 * - 构建时没注入默认地址（公开仓库自建）⇒ 行为与旧版一致。
 */
class DefaultServerEntryTest {

    private val def = "https://new.example:1234"

    @Test
    fun `识别旧 Funnel 主机名`() {
        assertTrue(isLegacyFunnelServerUrl("https://demo.ts.net"))
        assertTrue(isLegacyFunnelServerUrl("https://demo.ts.net:8443/path"))
        assertTrue(isLegacyFunnelServerUrl("https://DEMO.TS.NET/"))
        assertTrue(isLegacyFunnelServerUrl("  https://a.b.ts.net  "))
    }

    @Test
    fun `非 Funnel 地址不误判`() {
        assertFalse(isLegacyFunnelServerUrl(""))
        assertFalse(isLegacyFunnelServerUrl("not a url"))
        assertFalse(isLegacyFunnelServerUrl("https://ts.net.example.com"))
        assertFalse(isLegacyFunnelServerUrl("https://evil-ts.net"))
        assertFalse(isLegacyFunnelServerUrl("https://demo.ts.net:bad"))
        assertFalse(isLegacyFunnelServerUrl("http://192.168.1.5:8090"))
        assertFalse(isLegacyFunnelServerUrl("http://10.0.2.2:8090"))
        assertFalse(isLegacyFunnelServerUrl("https://new.example:1234"))
    }

    @Test
    fun `旧 Funnel 未迁过 —— 换成新默认`() {
        assertEquals(def, resolveServerUrl("https://demo.ts.net", false, def))
        assertEquals(def, resolveServerUrl("https://demo.ts.net:8443/", false, def))
    }

    @Test
    fun `已迁过或手动保存过 —— 保留已存（回退不被覆盖）`() {
        assertEquals("https://demo.ts.net", resolveServerUrl("https://demo.ts.net", true, def))
        assertEquals(def, resolveServerUrl(def, true, def))
    }

    @Test
    fun `非 Funnel 地址 —— 保留`() {
        assertEquals("http://192.168.1.5:8090", resolveServerUrl("http://192.168.1.5:8090", false, def))
        assertEquals("https://other.example", resolveServerUrl("https://other.example", false, def))
    }

    @Test
    fun `已存为空 —— 用默认地址`() {
        assertEquals(def, resolveServerUrl("", false, def))
        assertEquals(def, resolveServerUrl("   ", true, def))
    }

    @Test
    fun `未注入默认地址 —— 一律保留已存`() {
        assertEquals("https://demo.ts.net", resolveServerUrl("https://demo.ts.net", false, ""))
        assertEquals("", resolveServerUrl("", false, "  "))
        assertEquals("http://192.168.1.5:8090", resolveServerUrl("http://192.168.1.5:8090", false, ""))
    }
}
