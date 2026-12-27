package com.teslamate.app.ui

import com.teslamate.app.BatteryAnalysis
import com.teslamate.app.BatteryAnalysisPending
import com.teslamate.app.BatteryAnalysisSection
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BatteryAnalysisTest {
    @Test
    fun rowsOnlyRenderServerTextAndSkipBlanks() {
        val a = BatteryAnalysis(
            car_name = "测试车",
            sections = listOf(
                BatteryAnalysisSection(key = "soh", title = " 容量与健康度 ", status = "low_confidence", summary = " 健康度约 83.9%（续航推算） ", meta = " 12-13 实测 ", details = listOf(" 依据一 ", " ", "依据二")),
                BatteryAnalysisSection(key = "empty", title = "空", status = "unknown", summary = " "),
            ),
            telemetry_pending = BatteryAnalysisPending(
                status = "collecting_unverified",
                fields_with_sample = 22,
                note = "已收到新遥测原始样本；单位与工况未实车验真，暂不纳入结论。",
            ),
        )
        val rows = batteryAnalysisRows(a)
        assertEquals(1, rows.size)
        val r = rows[0]
        assertEquals("soh", r.key)
        assertEquals("容量与健康度", r.title)
        assertEquals("健康度约 83.9%（续航推算）", r.summary)
        assertEquals("12-13 实测", r.meta)
        assertEquals(listOf("依据一", "依据二"), r.details)
        // 未验真的新遥测不进入任何界面行。
        assertTrue(rows.none { it.key == "collecting_unverified" })
    }
}
