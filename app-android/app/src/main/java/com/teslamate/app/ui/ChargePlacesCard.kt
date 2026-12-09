package com.teslamate.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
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
 *
 * ## ⚠️ **v0.227.0**：加「查看全部」入口
 *
 * 这张卡只报**前 3 处**（啰嗦棘轮）⇒ 而实测「全部历史」有 **61 处**
 * ⇒ 以前**没有任何界面能看到全部**。
 * ⇒ 现在卡底给一个入口 ⇒ 进「常充地点」全量页 ⇒ 再点某处能**下钻**看每一场。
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
 * ⚠️ **v0.227.0**：有名字的地点数（**全量**，不是只报前 3 个）。
 *
 * ⚠️ 卡上只印前 3 ⇒ 但「共 N 处」要报**真实总数** ⇒ 否则用户以为只有 3 处。
 */
fun chargePlacesNamedCount(places: List<ChargePlace>): Int =
    places.count { it.label.isNotBlank() }

/**
 * ⚠️ **v0.227.0**：「查看全部」那一行的文案（**短**，别写成一段话）。
 */
fun chargePlacesAllLine(total: Int): String = "共 $total 处 · 查看全部"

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
    /**
     * ⚠️ **v0.227.0**：「查看全部」的出口（进全量地点页）。
     *
     * null = 不给这个入口（例如那台 App 没有全量页）。
     */
    onOpenAll: (() -> Unit)? = null,
) {
    val rows = remember(places) { chargePlacesRows(places) }
    if (rows.isEmpty()) return
    val total = remember(places) { chargePlacesNamedCount(places) }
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
        // ⚠️ **v0.227.0**：全量入口（只在**确实还有更多**时才出现）。
        if (onOpenAll != null && total > rows.size) {
            Text(
                chargePlacesAllLine(total),
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.primary,
                modifier = Modifier
                    .clip(MaterialTheme.shapes.small)
                    .pressable(onClick = onOpenAll)
                    .padding(vertical = 6.dp),
            )
        }
    }
}
