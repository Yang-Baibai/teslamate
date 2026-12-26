package com.teslamate.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class StatusCacheV3Test {

    @Test
    fun `ownerKey 规范化地址_尾部斜杠与大小写不改变归属`() {
        val a = StatusCacheCodec.ownerKey(" http://Example.COM:8090/ ", "tok")
        val b = StatusCacheCodec.ownerKey("http://example.com:8090", "tok")
        assertEquals(a, b)
        assertEquals(64, a.length)
        assertEquals(3, StatusCacheCodec.CACHE_SCHEMA)
    }

    @Test
    fun `ownerKey 换服务器或换令牌_归属不同`() {
        val a = StatusCacheCodec.ownerKey("http://a.example:8090", "tok")
        val b = StatusCacheCodec.ownerKey("http://b.example:8090", "tok")
        val c = StatusCacheCodec.ownerKey("http://a.example:8090", "tok2")
        assertFalse(a == b)
        assertFalse(a == c)
    }

    @Test
    fun `ownerKey 不含明文令牌或主机名`() {
        val tok = "secret-token-value"
        val k = StatusCacheCodec.ownerKey("https://my-host.example", tok)
        assertFalse(k.contains(tok))
        assertFalse(k.contains("my-host"))
    }

    @Test
    fun `缓存归属校验_旧版本与不匹配一律拒绝`() {
        val key = StatusCacheCodec.ownerKey("http://a:8090", "t")
        assertTrue(StatusCacheCodec.accepts(StatusCacheCodec.CACHE_SCHEMA, key, key))
        assertFalse(StatusCacheCodec.accepts(2, key, key))
        assertFalse(StatusCacheCodec.accepts(StatusCacheCodec.CACHE_SCHEMA, null, key))
        assertFalse(StatusCacheCodec.accepts(StatusCacheCodec.CACHE_SCHEMA, key, "other"))
    }

    @Test
    fun `缓存里的 null 字段必须保持 null_不能变成 0 或 false`() {
        val raw = """{"car_id":1,"updated_at":"2026-11-14T00:00:00Z","battery_level":null,"locked":null,"is_climate_on":null,"open_windows":null,"open_doors":null,"tpms_alert":null,"data_stale":null,"data_warn":null,"update_pending":null}"""
        val st = StatusCacheCodec.parse(raw)!!
        assertNull(st.battery_level)
        assertNull(st.locked)
        assertNull(st.is_climate_on)
        assertNull(st.open_windows)
        assertNull(st.open_doors)
        assertNull(st.tpms_alert)
        assertNull(st.data_stale)
        assertNull(st.data_warn)
        assertNull(st.update_pending)
    }
}
