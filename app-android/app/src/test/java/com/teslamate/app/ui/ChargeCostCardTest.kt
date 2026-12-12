package com.teslamate.app.ui

import com.teslamate.app.ChargeCostBill
import com.teslamate.app.ChargeCostSession
import com.teslamate.app.ChargeCostWindow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/**
 * ⚠️ **v0.233.0**：「充电成本账单」那张卡（阶段③第 2 轮 · App 侧）。
 *
 * ## 这张卡只钉四件事
 *
 * ① **客户端不自己算钱**：行里的费用就是**服务端给的**那个数（不许度数 × 电价）；
 * ② **null 不许显示成 0**：没有度数记录的场次 ⇒ 「—」（不是「0.00 元」）；
 * ③ **最贵的一场由服务端指出来**（客户端不自己排序）；
 * ④ 服务端下发的 ⓘ 口径**逐行**不许超宽（NOTE_LINE_LIMIT = 96，与服务端同一个数）。
 */
class ChargeCostCardTest {

    private fun session(
        id: Int = 107,
        kwh: Double? = 64.46,
        cost: Double? = 64.46,
    ) = ChargeCostSession(
        session_id = id,
        start_date = Instant.parse("2026-12-06T04:09:01Z"),
        bill_kwh = kwh,
        cost_yuan = cost,
        energy_used_kwh = kwh,
        energy_added_kwh = kwh,
    )

    private fun bill(
        sessions: List<ChargeCostSession> = emptyList(),
        maxId: Int? = null,
        note: String = "",
    ) = ChargeCostBill(
        window_key = "month",
        window_label = "本月",
        sessions = sessions.size,
        billable_sessions = sessions.count { it.cost_yuan != null },
        unknown_sessions = sessions.count { it.cost_yuan == null },
        max_cost_session_id = maxId,
        windows = listOf(
            ChargeCostWindow("week", "本周"),
            ChargeCostWindow("last_week", "上周"),
            ChargeCostWindow("month", "本月"),
            ChargeCostWindow("last_month", "上月"),
        ),
        session_list = sessions,
        note = note,
    )

    /** ① 客户端**不自己算钱**：行里的费用就是服务端给的那个数。 */
    @Test
    fun rowsUseServerCostVerbatim() {
        val b = bill(sessions = listOf(session(id = 1, kwh = 10.0, cost = 99.99)))
        val rows = chargeCostSessionRows(b, 3)
        assertEquals(1, rows.size)
        assertTrue(rows[0].fact.contains("99.99"))
        assertFalse("客户端不许拿度数乘电价", rows[0].fact.contains("10.00 元"))
    }

    /** ② **null 不许显示成 0**：没度数记录的场次 ⇒ 「—」。 */
    @Test
    fun unknownCostShowsDashNotZero() {
        val b = bill(sessions = listOf(session(id = 2, kwh = null, cost = null)))
        val rows = chargeCostSessionRows(b, 3)
        assertEquals(1, rows.size)
        assertTrue(rows[0].fact.contains("—"))
        assertFalse("没度数记录不许显示 0 元", rows[0].fact.contains("0.00"))
        assertNull(rows[0].costYuan)
    }

    /** ③ **最贵的一场**由服务端指出来 ⇒ 排第一，且不重复出现。 */
    @Test
    fun maxSessionFirstAndDeduped() {
        val b = bill(
            sessions = listOf(session(id = 1), session(id = 2, cost = 62.44), session(id = 3)),
            maxId = 2,
        )
        val rows = chargeCostSessionRows(b, 3)
        assertEquals(2, rows[0].sessionId)
        assertTrue(rows[0].isMax)
        assertEquals(1, rows.count { it.sessionId == 2 })
    }

    /** ④ 窗口下标：认不出来 ⇒ 落在第一个（不默默跳到别的窗口）。 */
    @Test
    fun windowIndexFallsBackToFirst() {
        val b = bill()
        assertEquals(0, chargeCostWindowIndex(b, "week"))
        assertEquals(3, chargeCostWindowIndex(b, "last_month"))
        assertEquals(0, chargeCostWindowIndex(b, "unknown"))
    }

    /** ⑤ 服务端下发的 ⓘ 口径**逐行**不许超宽（NOTE_LINE_LIMIT = 96）。 */
    @Test
    fun serverNoteLinesWithinLimit() {
        val note = "窗口：2026-11-01 00:00 ~ 2026-12-01 00:00（Asia/Shanghai）" + NL +
            "电价：固定 1 元/度（不分峰谷；家充与公共充电同档）" + NL +
            "结算度数：桩的网侧送出（charge_energy_used）—— 电费按这个数算"
        for (line in note.split(NL)) {
            val w = noteVisualWidth(line)
            assertTrue("ⓘ 行宽 " + w + " > " + NOTE_LINE_LIMIT + "：" + line, w <= NOTE_LINE_LIMIT)
        }
    }

    /** ⑥ 常驻行**不许超宽**（44，与服务端文案同一个上限）。 */
    @Test
    fun rowTextWithinWidthLimit() {
        val b = bill(sessions = listOf(session(id = 1, kwh = 1234.56, cost = 1234.56)))
        val rows = chargeCostSessionRows(b, 3)
        for (r in rows) {
            val w = noteVisualWidth(r.fact)
            assertTrue("行宽 " + w + " > 44：" + r.fact, w <= 44)
        }
    }

    private companion object {
        const val NL = "\n"
    }
}
