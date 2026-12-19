package com.teslamate.app.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 阶段⑦-A：位置卡「导航到车 / 复制坐标 / 复制地点」的纯逻辑回归测试。
 *
 * 钉住坐标系契约：`map_lat/map_lng` 是 GCJ-02（高德 dev=0；geo: 也优先它，与服务端地图同源），
 * `lat/lng` 是 WGS-84（只有缺 map 坐标时兜底，高德 dev=1）。
 */
class LocationActionsTest {

    private val wgsLat = 31.230416
    private val wgsLng = 121.473701
    private val gcjLat = 31.228846
    private val gcjLng = 121.478831

    @Test
    fun `高德优先用 GCJ-02 并标记 dev 0`() {
        val p = amapPoint(wgsLat, wgsLng, gcjLat, gcjLng)!!
        assertTrue(p.gcj02)
        assertEquals(gcjLat, p.lat, 0.0)
        assertEquals(gcjLng, p.lng, 0.0)
    }

    @Test
    fun `高德没有纠偏坐标时才退回 WGS-84`() {
        val p = amapPoint(wgsLat, wgsLng, null, null)!!
        assertFalse(p.gcj02)
        assertEquals(wgsLat, p.lat, 0.0)
        assertEquals(wgsLng, p.lng, 0.0)
        assertNull(amapPoint(null, null, null, null))
    }

    @Test
    fun `系统地图 geo 优先用 map 坐标 缺 map 时回退原始坐标`() {
        val pref = geoPoint(wgsLat, wgsLng, gcjLat, gcjLng)!!
        assertTrue(pref.gcj02)
        assertEquals(gcjLat, pref.lat, 0.0)
        val raw = geoPoint(wgsLat, wgsLng, null, null)!!
        assertFalse(raw.gcj02)
        assertEquals(wgsLat, raw.lat, 0.0)
        assertNull(geoPoint(null, null, null, null))
    }

    @Test
    fun `坐标字符串固定六位小数且用英文小数点`() {
        val p = LocationPoint(wgsLat, wgsLng, gcj02 = false)
        assertEquals("31.230416,121.473701", formatCoordinatePair(p))
        assertEquals("31.228846,121.478831", coordinateTextToCopy(wgsLat, wgsLng, gcjLat, gcjLng))
        assertEquals("31.230416,121.473701", coordinateTextToCopy(wgsLat, wgsLng, null, null))
        assertNull(coordinateTextToCopy(null, null, null, null))
    }

    @Test
    fun `复制地点为空时不提供内容`() {
        assertEquals("万柳中路", placeTextToCopy("  万柳中路  "))
        assertNull(placeTextToCopy("   "))
        assertNull(placeTextToCopy(null))
    }

    @Test
    fun `高德 URI 带 sourceApplication 目标坐标 坐标系与驾车模式`() {
        val gcj = LocationPoint(gcjLat, gcjLng, gcj02 = true)
        val uri = amapNavigationUri(gcj, "万柳中路")
        assertTrue(uri.startsWith("amapuri://route/plan/?"))
        assertTrue(uri.contains("sourceApplication=TeslaMate"))
        assertTrue(uri.contains("dlat=31.228846"))
        assertTrue(uri.contains("dlon=121.478831"))
        assertTrue(uri.contains("dname=%E4%B8%87%E6%9F%B3%E4%B8%AD%E8%B7%AF"))
        assertTrue(uri.contains("dev=0"))
        assertTrue(uri.contains("t=0"))

        val wgs = LocationPoint(wgsLat, wgsLng, gcj02 = false)
        val fallback = amapNavigationUri(wgs, "  ")
        assertTrue(fallback.contains("dev=1"))
        assertTrue(fallback.contains("dname=%E8%BD%A6%E8%BE%86%E4%BD%8D%E7%BD%AE"))
    }

    @Test
    fun `geo URI 与既有在地图里打开形态一致`() {
        val p = LocationPoint(gcjLat, gcjLng, gcj02 = true)
        assertEquals(
            "geo:31.228846,121.478831?q=31.228846,121.478831",
            geoNavigationUri(p),
        )
    }

    @Test
    fun `位置读数行写明来源且带相对时间`() {
        assertEquals("位置来自服务端读数", locationReadingLine(null))
        assertEquals("位置来自服务端读数 · 3 分钟前", locationReadingLine("3 分钟前"))
        assertTrue(noteVisualWidth(locationReadingLine("3 分钟前")) <= 44)
    }
}
