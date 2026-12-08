package com.teslamate.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Bolt
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.teslamate.app.ActiveCharge
import com.teslamate.app.CarStatus
import com.teslamate.app.ChargeStall

/**
 * ⚠️ **v0.222.0**：「充电停住了」—— 车况页那张**琥珀**卡。
 *
 * ## 为什么要单独一张卡
 *
 * 「还在充吗」历来只看 **DB 里那条会话闭没闭合**
 * ⇒ 车端早就不充了（枪插着、桩没供电 / 车端说停了），
 * 车况页照样印绿色的「充电中 · 功率 0 kW」⇒ **假现状**。
 *
 * ⇒ 现在服务端给一条**唯一**的判定（charge_stall 那个块），
 * 客户端只透传（ADR #38 / ADR #41）⇒ 绿卡换成琥珀卡，一屏只有一句话。
 *
 * ## 结论词是服务端的
 *
 * verdict / detail / advice 全部**逐字**来自服务端
 * ⇒ App 不自己写「充电停住了」这种结论（否则三处各写一份、迟早漂）。
 */
data class ChargeStallCardData(
    /** 一句结论（服务端给的，App 不改写） */
    val verdict: String,
    /** 事实行（服务端给的；null = 服务端没给就不显示） */
    val detail: String?,
    /** 下一步（服务端给的；null = 服务端没给就不显示） */
    val advice: String?,
    /** 当前电量格（— = 没读到） */
    val soc: String,
    /** 已充入格（— = 没读到） */
    val energy: String,
)

/**
 * 「现在算不算在充电」—— **一个**答案，全 App 共用。
 *
 * ⚠️ 车端说停了（服务端判定的「充电停住了」）⇒ **不算在充**
 * ⇒ 电量环 / 能量条 / 低电量判定都不许再显示「正在充电」。
 */
fun CarStatus.chargingNow(): Boolean = active_charge != null && charge_stall?.stalled != true

/** 「停住了吗」—— 服务端判的，客户端只读（没有就不显示）。 */
fun CarStatus.chargeStallInfo(): ChargeStall? = charge_stall?.takeIf { it.stalled }

/**
 * 这张卡要显示的东西（纯函数，可单测）。
 *
 * ⚠️ 服务端没给结论 ⇒ 返回 null ⇒ **整张卡不出现**
 * （宁可不说，也不说半句 —— 与 batteryStateCardData 同一套规矩）。
 */
fun chargeStallCardData(stall: ChargeStall, active: ActiveCharge?): ChargeStallCardData? {
    val verdict = stall.verdict.trim()
    if (verdict.isEmpty()) return null
    return ChargeStallCardData(
        verdict = verdict,
        detail = stall.detail.takeIf { it.isNotBlank() },
        advice = stall.advice.takeIf { it.isNotBlank() },
        soc = active?.battery_level?.let { "$it%" } ?: "—",
        energy = infoTileKwhValue(active?.energy_added_kwh),
    )
}

/**
 * ⚠️ **v0.222.0**：车况页的「充电停住了」卡。
 *
 * ⚠️ 琥珀色（不是充电绿）：充电绿只表示「正在充电」，
 * 这张卡说的恰恰是「**没在充**」（与 ChargeOutcomeCard 同一套分色）。
 */
@Composable
fun ChargeStallCard(stall: ChargeStall, active: ActiveCharge?) {
    val accents = LocalAccentColors.current
    val d = chargeStallCardData(stall, active) ?: return
    Surface(
        color = accents.cardSurface,
        shape = RoundedCornerShape(20.dp),
        modifier = Modifier.fillMaxWidth().cardDepth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp))
                    .background(accents.warnAmber)
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    Icons.Filled.Bolt,
                    contentDescription = null,
                    tint = accents.warnAmberText,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    d.verdict,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                    color = accents.warnAmberText,
                )
            }
            // 事实行与「下一步」：**逐字透传**服务端那两句。
            d.detail?.let {
                Text(
                    it,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            InfoTileRow(listOf("当前电量" to d.soc, "已充入" to d.energy), gapDp = 10.dp)
            d.advice?.let {
                Text(
                    it,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
