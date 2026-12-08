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
import com.teslamate.app.fmt

/**
 * ⚠️ **v0.224.0**：「常充地点」卡（充电记录页）。
 *
 * ## 为什么要有它
 *
 * 充电记录页原来只说「充了多少度」—— **不说在哪儿充的** ⇒ 车主看不出
 * 自己的充电**习惯**（「我平时到底在哪儿充？那里快不快？」）。
 *
 * ⚠️ **数据全部来自服务端**（`/charge_stats` 的每个区间里的 `places`）：
 * 地点身份键、场次、度数、平均时长、快慢类型**都是服务端算的**
 * ⇒ 这里只做排版，一个数都不自己算（ADR #38 / #41）。
 *
 * ⚠️ **跟上面的区间切换同一个窗口** ⇒ 不会一个说「近 7 天」、
 * 一个说「全部历史」（同一屏两个口径是最容易让用户对不上账的）。
 */
data class ChargePlacesRow(
    /** 地点名（第一行）。 */
    val label: String,
    /** 场次。 */
    val sessions: Int,
    /** 度数文本（保留 1 位小数，与 App 其它地方一致）。 */
    val kwhText: String,
    /** 平均时长（分钟）；null = 没有带时长的场次 ⇒ **不写这一段**。 */
    val avgMinutes: Int?,
    /** 快慢类型（服务端这一份）；空串 = 不写。 */
    val kind: String,
) {
    /**
     * 第二行：「4 场 · 231.7 度 · 平均 112 分钟 · 直流」。
     *
     * ⚠️ 缺哪个就少说哪个（**不填占位**）—— 与其它卡片同一套规矩。
     */
    val subtitle: String
        get() = buildString {
            append(sessions)
            append(" 场 · ")
            append(kwhText)
            append(" 度")
            if (avgMinutes != null) {
                append(" · 平均 ")
                append(avgMinutes)
                append(" 分钟")
            }
            if (kind.isNotBlank()) {
                append(" · ")
                append(kind)
            }
        }
}

/**
 * 把服务端的地点列表整理成显示用的行（纯函数，可单测）。
 *
 * ⚠️ **最多三个**：再多就成清单了 ⇒ 啰嗦棘轮。
 * ⚠️ 没有名字的地点**不显示**（宁可少说，也不说「未知地点」）。
 */
fun chargePlacesRows(places: List<ChargePlace>, limit: Int = 3): List<ChargePlacesRow> =
    places.filter { it.label.isNotBlank() }
        .take(limit)
        .map { p ->
            ChargePlacesRow(
                label = p.label,
                sessions = p.sessions,
                kwhText = p.kwh.fmt(1),
                avgMinutes = p.avg_minutes,
                kind = p.kind,
            )
        }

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
                Text(
                    r.subtitle,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
