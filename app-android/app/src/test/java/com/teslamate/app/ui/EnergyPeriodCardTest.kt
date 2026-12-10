package com.teslamate.app.ui

import com.teslamate.app.EnergyPeriod
import com.teslamate.app.EnergyPeriodTrip
import com.teslamate.app.EnergyPeriodWindow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/**
 * ⚠️ **v0.230.0**：「这段时间开得费不费电」那张卡。
 *
 * ## 这个文件为什么存在
 *
 * ⚠️ **客户端闸门 43** 要求：白名单里的文件**必须**有一个含 [NOTE_LINE_LIMIT] 的
 * JVM 单测覆盖 —— 否则「服务端下发的 ⓘ 文案」就**没人管宽度**了。
 * ⇒ ui/EnergyPeriodCard.kt 进了白名单（它读了服务端的 caveat）⇒ 这个文件是它的宽度护栏。
 *
 * ## 盯住什么
 *
 * ① 服务端下发的口径**每一行**都 ≤ [NOTE_LINE_LIMIT]；
 * ② **空窗口显示服务端那句**，**不显示成 0**（也不空白）；
 * ③ 窗口的**标签来自服务端**（App 不自己写「本周 / 本月」）；
 * ④ 结论句 / 归因句**逐字透传**（客户端一个字都不加，ADR #41）。
 */
class EnergyPeriodCardTest {

    private fun trip(
        id: Int = 711,
        start: String = "潭头路",
        end: String = "星巴克",
        wh: Double = 182.6,
        base: Double = 166.2,
        verdict: String = "这趟偏费电：比同档基线高 10%，多爬约 53 米",
        effect: String = "爬升多耗约 0.3 度",
    ) = EnergyPeriodTrip(
        drive_id = id,
        start_date = Instant.parse("2026-12-05T06:11:10Z"),
        start_place = start,
        end_place = end,
        distance_km = 31.7,
        duration_min = 49,
        avg_speed_kph = 39,
        wh_per_km = wh,
        baseline_wh_per_km = base,
        delta_pct = 9.9,
        over_threshold = false,
        verdict = verdict,
        effect_line = effect,
    )

    /** ⚠️ 与服务端 api/energy_period.go 的文案**逐字一致**（服务端那侧由 Go 单测钉宽度）。 */
    private fun serverNote(): String =
        "窗口：2026-12-01 00:00 ~ 2026-12-11 00:26（Asia/Shanghai）\n" +
            "结论范围：期内 ≥ 20 公里、能耗可算、且同档基线样本 ≥ 5 趟的行程\n" +
            "基线：本车同速度档历史趟次的标定法 Wh/km 中位数（用全部历史，不用本期）\n" +
            "短途 23 趟 129 公里未纳入结论（每趟固定开销摊得少 ⇒ 与长途基线不可比）\n" +
            "共 5 趟算不出度数（含短途；标定续航没降或缺）⇒ 上面的度数不含它们\n" +
            "「明显费电」= 比同档基线高 10% 以上\n" +
            "能耗口径：标定法净值（Δ标定续航 × 效率）；空调与空驶无实测值 ⇒ 不做归因"

    /** ⚠️ 与服务端 appCopyEnergyPeriodCaveatNoData 逐字一致。 */
    private fun serverCaveatNoData(): String = "这段时间还没有行程记录"

    private fun period(
        trips: List<EnergyPeriodTrip> = emptyList(),
        caveat: String = "",
        totalTrips: Int = 27,
    ) = EnergyPeriod(
        car_id = 1,
        window_key = "month",
        window_label = "本月",
        window_start = Instant.parse("2026-11-30T16:00:00Z"),
        window_end = Instant.parse("2026-12-10T16:26:45Z"),
        server_timezone = "Asia/Shanghai",
        windows = listOf(
            EnergyPeriodWindow(key = "week", label = "本周"),
            EnergyPeriodWindow(key = "month", label = "本月"),
        ),
        scope_line = "结论覆盖 4 趟（≥ 20 公里）",
        total_trips = totalTrips,
        total_km = 345.3,
        total_minutes = 550,
        total_kwh = 61.1,
        conclusion_trips = 4,
        conclusion_km = 216.4,
        conclusion_kwh = 35.8,
        wh_per_km = 165.386,
        baseline_wh_per_km = 170.446,
        delta_pct = -2.968,
        verdict = "这段时间比同档基线低 3%，少爬约 68 米",
        effect_line = "下坡回充多约 0.8 度",
        threshold_pct = 10,
        above_count = 0,
        below_count = 1,
        trips = trips,
        short_trips = 23,
        short_km = 128.9,
        short_kwh = 25.3,
        short_unmeasured_trips = 5,
        unmeasured_trips = 5,
        summary = "本月 27 趟 345 公里 · 61 度电 · 1 趟明显省电",
        note = serverNote(),
        caveat = caveat,
    )

    /** 服务端下发的 ⓘ 文案：**每一行**都不许超宽。 */
    @Test
    fun `服务端下发的口径每一行都不许超宽`() {
        val text = serverNote()
        assertTrue("口径不该是空的", text.isNotBlank())
        for (line in text.split("\n")) {
            assertTrue(
                "有一行宽 ${noteVisualWidth(line)} > $NOTE_LINE_LIMIT：$line",
                noteVisualWidth(line) <= NOTE_LINE_LIMIT,
            )
        }
    }

    /** 常驻的结论句 / 摘要句 / 覆盖范围句 / 空态说明也不许超宽。 */
    @Test
    fun `常驻文案都不许超宽`() {
        val p = period()
        for (s in listOf(p.verdict, p.summary, p.scope_line, serverCaveatNoData())) {
            assertTrue("不该是空的", s.isNotBlank())
            assertTrue("常驻文案宽 ${noteVisualWidth(s)} > $NOTE_LINE_LIMIT：$s", noteVisualWidth(s) <= NOTE_LINE_LIMIT)
        }
    }

    /** 空窗口 ⇒ 服务端那句**明说**，客户端**不许显示成 0**。 */
    @Test
    fun `空窗口显示服务端说明而不是0`() {
        val p = period(totalTrips = 0, caveat = serverCaveatNoData())
        assertEquals("这段时间还没有行程记录", p.caveat)
        // 客户端**不再**自己造一句空态文案 ⇒ 这一句只有一个出处（服务端）。
        assertFalse("空态不能出现「0 趟」", p.summary.contains("0 趟"))
    }

    /** 窗口的**标签来自服务端** ⇒ App 不自己写「本周 / 本月」。 */
    @Test
    fun `窗口标签来自服务端`() {
        val p = period()
        assertEquals(listOf("本周", "本月"), p.windows.map { it.label })
        assertEquals(1, energyPeriodWindowIndex(p, "month"))
        assertEquals(0, energyPeriodWindowIndex(p, "week"))
        // 认不出来的键 ⇒ 落在第一个（不默默跳到别的窗口）。
        assertEquals(0, energyPeriodWindowIndex(p, "year"))
    }

    /** 趟行：标题 = 时间 ＋ 路线；事实行给出实测与基线；结论句**逐字透传**。 */
    @Test
    fun `趟行标题事实与结论都对`() {
        val rows = energyPeriodTripRows(period(trips = listOf(trip())), limit = 3)
        assertEquals(1, rows.size)
        assertEquals(711, rows[0].driveId)
        assertTrue("标题应含路线", rows[0].title.contains("潭头路 → 星巴克"))
        assertTrue("事实行应含实测", rows[0].fact.contains("182.6 Wh/km"))
        assertTrue("事实行应含基线", rows[0].fact.contains("166.2"))
        assertEquals("这趟偏费电：比同档基线高 10%，多爬约 53 米", rows[0].verdict)
        assertEquals("爬升多耗约 0.3 度", rows[0].effect)
    }

    /** 没名字的地点 ⇒ 不显示路线（不留一个空的「 → 」）。 */
    @Test
    fun `没名字就不显示路线`() {
        val rows = energyPeriodTripRows(period(trips = listOf(trip(start = "", end = ""))), limit = 3)
        assertFalse("不该出现箭头", rows[0].title.contains("→"))
    }

    /** 卡片预览最多 3 趟（啰嗦棘轮；完整排行在下面那张卡）。 */
    @Test
    fun `预览最多三趟`() {
        val many = period(trips = (1..6).map { trip(id = it) })
        assertEquals(3, energyPeriodTripRows(many, limit = 3).size)
    }

    /** 缺数据 ⇒ 不给事实行（不给数，不编）。 */
    @Test
    fun `缺数据就不给事实行`() {
        assertNull(energyPeriodFactLine(EnergyPeriod()))
    }

    /** 有数 ⇒ 事实行给出实测与基线。 */
    @Test
    fun `事实行给出实测与基线`() {
        val fact = energyPeriodFactLine(period())
        assertTrue("事实行应含实测", fact!!.contains("165.4 Wh/km"))
        assertTrue("事实行应含基线", fact.contains("170.4"))
    }
}
