package com.teslamate.app.ui

import com.teslamate.app.TripEnergyRank
import com.teslamate.app.TripEnergyRankRow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/**
 * ⚠️ **v0.229.0**：「哪几趟比平时费电」那张卡与排行页。
 *
 * 钉的是：① 标题 = 时间 ＋ 路线；② 事实行给出实测与基线；
 * ③ **没名字的地点就不显示路线**（宁可少说，也不说「 → 」）；
 * ④ 结论句与归因句**逐字透传服务端**（客户端一个字都不加，ADR #41）。
 */
class TripEnergyRankTest {

    private fun row(
        id: Int = 721,
        start: String = "家",
        end: String = "桂园北街",
        wh: Double = 208.1,
        base: Double = 166.2,
        verdict: String = "这趟偏费电：比同档基线高 25%",
        effect: String = "下坡回充多约 0.3 度",
    ) = TripEnergyRankRow(
        drive_id = id,
        start_date = Instant.parse("2026-11-14T12:15:00Z"),
        start_place = start,
        end_place = end,
        distance_km = 85.0,
        duration_min = 62,
        avg_speed_kph = 82,
        wh_per_km = wh,
        baseline_wh_per_km = base,
        delta_pct = 25.2,
        verdict = verdict,
        effect_line = effect,
    )

    private fun rank(vararg rows: TripEnergyRankRow) = TripEnergyRank(
        car_id = 1,
        pool_size = 60,
        sample_size = 132,
        threshold_pct = 10,
        above_count = 8,
        below_count = 12,
        trips = rows.toList(),
        note = "排名池 = 最近 60 趟可比的行程（≥ 20 公里）\n「明显费电」= 比同档基线高 10% 以上",
        summary = "最近 60 趟里 8 趟明显费电、12 趟明显省电",
    )

    /** 标题 = 时间 ＋ 路线；事实行给出实测与基线。 */
    @Test
    fun `标题与事实行都对`() {
        val rows = tripRankRows(rank(row()), limit = 3)
        assertEquals(1, rows.size)
        assertTrue("标题应含路线", rows[0].title.contains("家 → 桂园北街"))
        assertTrue("事实行应含实测", rows[0].fact.contains("208.1 Wh/km"))
        assertTrue("事实行应含基线", rows[0].fact.contains("166.2"))
    }

    /** 没名字的地点 ⇒ 不显示路线（不留一个空的「 → 」）。 */
    @Test
    fun `没名字就不显示路线`() {
        val rows = tripRankRows(rank(row(start = "", end = "")), limit = 3)
        assertTrue("不该出现箭头", !rows[0].title.contains("→"))
    }

    /** 结论句与归因句**逐字透传**（客户端不加字）。 */
    @Test
    fun `结论句逐字透传`() {
        val rows = tripRankRows(rank(row()), limit = 3)
        assertEquals("这趟偏费电：比同档基线高 25%", rows[0].verdict)
        assertEquals("下坡回充多约 0.3 度", rows[0].effect)
    }

    /** 卡片预览只取前 3 趟（啰嗦棘轮）；全量在排行页。 */
    @Test
    fun `预览最多三趟`() {
        val many = rank(*Array(6) { row(id = it) })
        assertEquals(3, tripRankRows(many, limit = 3).size)
    }
}
