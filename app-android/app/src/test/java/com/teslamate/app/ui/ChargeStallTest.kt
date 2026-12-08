package com.teslamate.app.ui

import com.teslamate.app.ActiveCharge
import com.teslamate.app.CarStatus
import com.teslamate.app.ChargeStall
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/**
 * ⚠️ **v0.222.0**：「充电停住了」那张卡。
 *
 * ## 钉的是什么
 *
 * ① 「停住了」⇒ **不算在充**（绿环 / 能量条 / 低电量判定都不许再说在充）
 * ② 结论与事实**逐字**上屏（客户端一个字都不改）
 * ③ 服务端没给结论 ⇒ **整张卡不出现**（宁可不说，也不说半句）
 */
class ChargeStallTest {

    private fun status(stalled: Boolean?, active: Boolean): CarStatus = CarStatus(
        car_id = 1,
        updated_at = Instant.now(),
        active_charge = if (active) {
            ActiveCharge(
                charge_id = 107,
                started_at = Instant.now(),
                energy_added_kwh = 18.4,
                charger_power_kw = 0,
                battery_level = 62,
            )
        } else {
            null
        },
        charge_stall = if (stalled == null) {
            null
        } else {
            ChargeStall(
                stalled = stalled,
                outcome = "interrupted",
                verdict = "充电停住了：枪还插着但车端停了",
                detail = "车端已 12 分钟没在充 · 充到 62% · 已充入 18.4 度",
                advice = "看一下充电桩是否断电，或换一根线再试",
                minutes = 12,
            )
        },
    )

    /** 正常在充 ⇒ 算在充。 */
    @Test
    fun normalChargingCountsAsCharging() {
        assertTrue(status(stalled = null, active = true).chargingNow())
        assertNull(status(stalled = null, active = true).chargeStallInfo())
    }

    /** **停住了** ⇒ 不许再当「正在充电」。 */
    @Test
    fun stalledDoesNotCountAsCharging() {
        val st = status(stalled = true, active = true)
        assertFalse(st.chargingNow())
        assertNotNull(st.chargeStallInfo())
    }

    /** 没在充 ⇒ 当然不算在充（与停住无关）。 */
    @Test
    fun notChargingIsNotCharging() {
        assertFalse(status(stalled = null, active = false).chargingNow())
    }

    /** 结论与事实**逐字**上屏。 */
    @Test
    fun cardDataIsPassedThroughVerbatim() {
        val st = status(stalled = true, active = true)
        val d = chargeStallCardData(st.charge_stall!!, st.active_charge)
        assertNotNull(d)
        assertEquals("充电停住了：枪还插着但车端停了", d!!.verdict)
        assertEquals("车端已 12 分钟没在充 · 充到 62% · 已充入 18.4 度", d.detail)
        assertEquals("看一下充电桩是否断电，或换一根线再试", d.advice)
        assertEquals("62%", d.soc)
        assertEquals(infoTileKwhValue(18.4), d.energy)
    }

    /** 服务端没给结论 ⇒ 整张卡不出现。 */
    @Test
    fun noVerdictMeansNoCard() {
        val stall = ChargeStall(stalled = true, verdict = "   ")
        assertNull(chargeStallCardData(stall, null))
    }
}
