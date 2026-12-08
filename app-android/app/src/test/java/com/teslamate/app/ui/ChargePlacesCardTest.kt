package com.teslamate.app.ui

import com.teslamate.app.ChargePlace
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * ⚠️ **v0.224.0**：「常充地点」那张卡。
 *
 * 钉的是：① **只印服务端给的数**（不自己算）；② 最多三个；
 * ③ 没名字的地点**不显示**；④ 缺哪个数就少说哪个（不填占位）。
 */
class ChargePlacesCardTest {

    private fun place(
        label: String = "石化大道西",
        sessions: Int = 4,
        kwh: Double = 231.72,
        avgMinutes: Int? = 112,
        kind: String = "直流",
    ) = ChargePlace(
        label = label,
        place_key = "a10",
        sessions = sessions,
        kwh = kwh,
        minutes = 448.0,
        with_duration = 4,
        dc_sessions = 4,
        kind = kind,
        avg_minutes = avgMinutes,
    )

    /** 第二行：场次 · 度数 · 平均时长 · 快慢类型（**逐字来自服务端**）。 */
    @Test
    fun subtitleIsVerbatimFromServer() {
        val rows = chargePlacesRows(listOf(place()))
        assertEquals(1, rows.size)
        assertEquals("4 场 · 231.7 度 · 平均 112 分钟 · 直流", rows[0].subtitle)
        assertEquals("石化大道西", rows[0].label)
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

    /** 缺平均时长 ⇒ **不写那一段**（不填占位数字）。 */
    @Test
    fun missingAverageIsOmitted() {
        val rows = chargePlacesRows(listOf(place(avgMinutes = null)))
        assertEquals("4 场 · 231.7 度 · 直流", rows[0].subtitle)
    }

    /** 服务端没给快慢类型 ⇒ 也不写。 */
    @Test
    fun missingKindIsOmitted() {
        val rows = chargePlacesRows(listOf(place(kind = "")))
        assertEquals("4 场 · 231.7 度 · 平均 112 分钟", rows[0].subtitle)
    }
}
