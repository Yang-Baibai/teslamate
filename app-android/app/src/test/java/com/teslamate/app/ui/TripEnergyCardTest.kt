package com.teslamate.app.ui

import com.teslamate.app.TripEnergyInsight
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * ⚠️ **v0.228.0**：「这趟为什么费电」卡。
 *
 * ## 这个文件为什么存在
 *
 * ⚠️ **客户端闸门 43** 要求：白名单里的文件**必须**有一个含 [NOTE_LINE_LIMIT] 的
 * JVM 单测覆盖 —— 否则「服务端下发的 ⓘ 文案」就**没人管宽度**了。
 * ⇒ ui/TripEnergyCard.kt 进了白名单 ⇒ 这个文件是它的宽度护栏。
 *
 * ## 夹具从哪来
 *
 * ⚠️ **与服务端 api/trip_energy_insight.go 的文案逐字一致**（服务端那侧由 Go 单测钉宽度）。
 */
class TripEnergyCardTest {

    private fun shaped(): TripEnergyInsight = TripEnergyInsight(
		drive_id = 725,
		distance_km = 77.7,
		duration_min = 84,
		avg_speed_kph = 55,
		wh_per_km = 147.8,
		kwh_used = 11.5,
		ascent_m = 473,
		outside_temp_avg = 26.3,
		climate_on_minutes = 84,
		climate_on_pct = 100,
		baseline_wh_per_km = 166.7,
		baseline_samples = 70,
		baseline_label = "0~60 km/h",
		delta_pct = -11.3,
		verdict = "这趟偏省电：比同档基线低 11%",
		note = serverNote(),
		caveat = serverCaveatShort(),
	)

    /** ⚠️ 与服务端 appCopyTripEnergyNoteBaseTmpl / NoteClimbTmpl 逐字一致。 */
    private fun serverNote(): String =
        "基线 = 本车同速度档（0~60 km/h）近 70 趟的标定法 Wh/km 中位数（已排除这一趟）\n" +
            "爬升影响 = 标定系数 6.117 Wh/米 × 与该档典型坡度之差（95% 区间 5.542~6.692）"

    /** ⚠️ 与服务端 appCopyTripEnergyNoteShortTmpl 逐字一致。 */
    private fun serverNoteShort(): String =
        "短途的每趟固定开销摊在几公里上 ⇒ 短途每公里本来就比长途高，不做对比"

    /** ⚠️ 与服务端 appCopyTripEnergyCaveatShortTrip 逐字一致。 */
    private fun serverCaveatShort(): String = "这一趟不到 20 公里 ⇒ 不跟长途基线比"

    /** 服务端下发的 ⓘ 文案：**每一行**都不许超宽。 */
    @Test
    fun `服务端下发的口径每一行都不许超宽`() {
        for (text in listOf(serverNote(), serverNoteShort())) {
            assertTrue("口径不该是空的", text.isNotBlank())
            for (line in text.split("\n")) {
                assertTrue(
                    "有一行宽 ${noteVisualWidth(line)} > $NOTE_LINE_LIMIT：$line",
                    noteVisualWidth(line) <= NOTE_LINE_LIMIT,
                )
            }
        }
    }

    /** 常驻的结论句与 caveat 也不许超宽（常驻 ⇒ 比 ⓘ 更严）。 */
    @Test
    fun `结论句与caveat都不许超宽`() {
        val i = shaped()
        for (s in listOf(i.verdict, i.caveat)) {
            assertTrue("不该是空的", s.isNotBlank())
            assertTrue("常驻文案宽 ${noteVisualWidth(s)} > $NOTE_LINE_LIMIT：$s", noteVisualWidth(s) <= NOTE_LINE_LIMIT)
        }
    }

    /** 事实行：该有的都有。 */
    @Test
    fun `事实行给出实测与基线`() {
        val facts = tripEnergyFacts(shaped())
        val labels = facts.map { it.label }
        assertTrue("应有实测", labels.contains("实测"))
        assertTrue("应有基线", labels.contains("基线"))
        assertTrue("应有空调", labels.contains("空调"))
        assertEquals("147.8 Wh/km", facts.first { it.label == "实测" }.value)
        assertEquals("84 分钟 · 100%", facts.first { it.label == "空调" }.value)
    }

    /** 没数据 ⇒ 不给那一行（不给数，不编）。 */
    @Test
    fun `缺数据就不给那一行`() {
        val facts = tripEnergyFacts(TripEnergyInsight(drive_id = 1))
        assertTrue("什么都没有时不该有事实行", facts.isEmpty())
    }
}
