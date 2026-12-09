package com.teslamate.app.ui

import com.teslamate.app.ChargePlace
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * ⚠️ **v0.226.0**：「常充地点」那张卡。
 *
 * 钉的是：① **事实行逐字透传服务端**（客户端不自己拼 —— ADR #41）；
 * ② 最多三个；③ 没名字的地点**不显示**。
 */
class ChargePlacesCardTest {

    private fun place(
        label: String = "西乡体育中心 D栋",
        subtitle: String = "3 场 · 84.2 度 · 平均 28 分钟 · 平均 59 kW（直流）",
    ) = ChargePlace(
        label = label,
        place_key = "a83",
        sessions = 3,
        kwh = 84.16,
        minutes = 85.0,
        with_duration = 3,
        dc_sessions = 3,
        kind = "直流",
        avg_minutes = 28,
        subtitle = subtitle,
    )

    /** 事实行**逐字**来自服务端（客户端一个字都不改）。 */
    @Test
    fun subtitleIsPassedThroughVerbatim() {
        val rows = chargePlacesRows(listOf(place()))
        assertEquals(1, rows.size)
        assertEquals("西乡体育中心 D栋", rows[0].label)
        assertEquals("3 场 · 84.2 度 · 平均 28 分钟 · 平均 59 kW（直流）", rows[0].subtitle)
    }

    /** 最多三个 ⇒ 再多就成清单了（啰嗦棘轮）。 */
    @Test
    fun atMostThreePlaces() {
        val rows = chargePlacesRows(List(6) { place(label = "地点" + it) })
        assertEquals(3, rows.size)
    }

    /** 没名字的地点**不显示**（宁可少说，也不说「未知地点」）。 */
    @Test
    fun blankLabelIsDropped() {
        assertTrue(chargePlacesRows(listOf(place(label = "   "))).isEmpty())
    }

    /** 服务端没给事实行 ⇒ 不显示那一行（不编）。 */
    @Test
    fun missingSubtitleIsKeptEmpty() {
        val rows = chargePlacesRows(listOf(place(subtitle = "")))
        assertEquals("", rows[0].subtitle)
    }
}
