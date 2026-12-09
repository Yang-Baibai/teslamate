package com.teslamate.app.ui

import com.teslamate.app.ChargePlace
import com.teslamate.app.ChargePlaceSession
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.Instant

/**
 * ⚠️ **v0.227.0**：「常充地点」全量页 ＋ 地点下钻页。
 *
 * 钉的是：① **总数是全量**（不是只报前 3 个 —— 以前全量 61 处没有任何界面能看到）；
 * ② 入口文案**短**（啰嗦棘轮）；③ 每场的**快慢类型是服务端的词**（客户端不自己造）。
 */
class ChargePlacesPageTest {

    private fun place(label: String, key: String = "a1") = ChargePlace(
        label = label,
        place_key = key,
        sessions = 1,
        kwh = 1.0,
        minutes = 1.0,
        with_duration = 1,
        dc_sessions = 1,
        kind = "直流",
        subtitle = "1 场 · 1.0 度",
    )

    /** 有名字的地点数 = **全量**（61），不是只报前 3 个。 */
    @Test
    fun namedCountCountsAllPlaces() {
        val places = List(61) { place(label = "地点" + it, key = "a" + it) }
        assertEquals(61, chargePlacesNamedCount(places))
    }

    /** 没名字的地点不计入总数（宁可少说）。 */
    @Test
    fun blankLabelIsNotCounted() {
        val places = listOf(place(label = "石化大道西", key = "a1"), place(label = "  ", key = "a2"))
        assertEquals(1, chargePlacesNamedCount(places))
    }

    /** 入口那一行：短，且带上真实总数。 */
    @Test
    fun allLineCarriesTotal() {
        assertEquals("共 61 处 · 查看全部", chargePlacesAllLine(61))
    }

    /** 全量页顶部那一行：区间 ＋ 总数。 */
    @Test
    fun headlineCarriesRangeAndTotal() {
        assertEquals("全部 · 共 61 处", chargePlacesHeadline(61, "全部"))
        assertEquals("7 天 · 共 3 处", chargePlacesHeadline(3, "7 天"))
    }

    /** 每场的标题行 = 时间 ＋ **服务端的**快慢类型。 */
    @Test
    fun sessionTitleHasTimeAndKind() {
        val s = ChargePlaceSession(
            at = Instant.parse("2026-12-06T04:00:00Z"),
            kwh = 61.98,
            minutes = 115,
            power_kw = 32,
            from_soc = 40,
            to_soc = 100,
            kind = "直流",
        )
        val title = chargePlaceSessionTitle(s)
        assertEquals(true, title.contains("直流"))
        assertEquals(true, title.length > 4)
    }

    /** 服务端没给快慢类型 ⇒ 只有时间（不自己造词）。 */
    @Test
    fun sessionTitleWithoutKindHasOnlyTime() {
        val s = ChargePlaceSession(
            at = Instant.parse("2026-12-06T04:00:00Z"),
            kwh = 61.98,
            minutes = 115,
            power_kw = 32,
            kind = "",
        )
        assertEquals(false, chargePlaceSessionTitle(s).contains("·"))
    }
}
