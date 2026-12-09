package com.teslamate.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.teslamate.app.ChargePlace

/**
 * ⚠️ **v0.224.0 / v0.226.0**：「常充地点」卡（充电记录页）。
 *
 * ## 为什么要有它
 *
 * 充电记录页原来只说「充了多少度」—— **不说在哪儿充的** ⇒ 车主看不出
 * 自己的充电**习惯**（「我平时到底在哪儿充？那里快不快？」）。
 *
 * ## 事实行是**服务端的原文**（v0.226.0）
 *
 * 「15 场 · 607.8 度 · 平均 70 分钟 · 平均 35 kW（直流）」这一句
 * **由服务端渲染**（`chargePlaceSubtitle`）⇒ 这里**逐字透传**，
 * 不在客户端再拼一次（两处各拼一次迟早漂 —— ADR #41）。
 *
 * ⚠️ **跟上面的区间切换同一个窗口** ⇒ 不会一个说「近 7 天」、一个说「全部历史」。
 */
data class ChargePlacesRow(
    /** 地点名（第一行）。 */
    val label: String,
    /** 事实行（**服务端渲染好的原文** ⇒ 逐字透传；空 = 服务端没给就不显示）。 */
    val subtitle: String,
)

/**
 * 把服务端的地点列表整理成显示用的行（纯函数，可单测）。
 *
 * ⚠️ **最多三个**：再多就成清单了 ⇒ 啰嗦棘轮。
 * ⚠️ 没有名字的地点**不显示**（宁可少说，也不说「未知地点」）。
 */
fun chargePlacesRows(places: List<ChargePlace>, limit: Int = 3): List<ChargePlacesRow> =
    places.filter { it.label.isNotBlank() }
        .take(limit)
        .map { ChargePlacesRow(label = it.label, subtitle = it.subtitle) }

/**
 * ⚠️ **v0.224.0**：车况页之外的「常充地点」卡。
 *
 * ⚠️ 一行一个地点（标题 ＋ 一行事实）⇒ 大字号下只会**变高**，不会横向挤爆。
 */
@Composable
fun ChargePlacesCard(
    places: List<ChargePlace>,
    rangeLabel: String,
    modifier: Modifier = Modifier,
) {
    val rows = remember(places) { chargePlacesRows(places) }
    if (rows.isEmpty()) return
    SectionCard(title = "常充地点 · " + rangeLabel, modifier = modifier) {
        rows.forEach { r ->
            Column(Modifier.padding(bottom = 8.dp)) {
                Text(
                    r.label,
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.SemiBold,
                )
                if (r.subtitle.isNotBlank()) {
                    Text(
                        r.subtitle,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}
