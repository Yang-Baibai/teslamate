package com.teslamate.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.teslamate.app.TripEnergyRank
import com.teslamate.app.TripEnergyRankRow
import com.teslamate.app.fmt
import com.teslamate.app.fmtShort

/**
 * ⚠️ **v0.229.0**：「哪几趟比平时费电」—— 记录页那张卡 ＋ 排行页。
 *
 * ## 为什么要有它
 *
// v0.228.0 给了**单趟**的复盘（「这一趟为什么费电」）⇒ 但车主的真问题是
 * 「**最近哪几趟比我的常态费电？**」⇒ 一次看一趟，等于没有答案。
 *
 * ## 口径全在服务端
 *
 * · 摘要句（[TripEnergyRank.summary]）、结论句、归因句 **都是服务端原文**
 *   ⇒ 客户端一个字都不加（ADR #41）⇒ 飞书里也是同一句。
 * · 排行与差值**都在服务端算**（同一套基线与同一个渲染函数，ADR #38 / ADR #141）。
 */

/** 排行里的一行（纯数据 ⇒ 纯函数可单测）。 */
data class TripRankRow(
    /** 标题：时间 ＋ 路线（例：「11-14 20:15 · 家 → 桂园北街」）。 */
    val title: String,
    /** 事实行：实测与基线。 */
    val fact: String,
    /** 结论句（**服务端原文**）。 */
    val verdict: String,
    /** 归因句（**服务端原文**）。 */
    val effect: String,
)

/**
 * 把服务端的排行整理成显示用的行（纯函数，可单测）。
 *
 * ⚠️ **没名字的地点就不显示路线**（宁可少说，也不说「 → 」）。
 */
fun tripRankRows(rank: TripEnergyRank, limit: Int = 3): List<TripRankRow> =
    rank.trips.take(limit).map { r ->
        val route = listOf(r.start_place, r.end_place)
            .filter { it.isNotBlank() }
            .joinToString(" → ")
        val title = buildString {
            append(r.start_date.fmtShort())
            if (route.isNotBlank()) {
                append(" · ")
                append(route)
            }
        }
        TripRankRow(
            title = title,
            fact = "实测 ${r.wh_per_km.fmt(1)} Wh/km · 基线 ${r.baseline_wh_per_km.fmt(1)}",
            verdict = r.verdict,
            effect = r.effect_line,
        )
    }

/**
 * ⚠️ **v0.229.0**：记录页的「能耗排行」卡（摘要 ＋ 前 3 趟 ＋ 查看全部入口）。
 *
 * ⚠️ 事实用 [InlineMetric] 之外的两行小字 ⇒ 大字号下只会**变高**。
 */
@Composable
fun TripEnergyRankCard(
    rank: TripEnergyRank?,
    onOpenAll: () -> Unit,
    modifier: Modifier = Modifier,
) {
    if (rank == null || rank.trips.isEmpty()) return
    val rows = remember(rank) { tripRankRows(rank, 3) }
    SectionCard(title = "能耗排行", modifier = modifier) {
        if (rank.summary.isNotBlank()) {
            Text(
                rank.summary,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.SemiBold,
            )
        }
        rows.forEach { r ->
            Column(Modifier.padding(top = 8.dp)) {
                Text(
                    r.title,
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    r.fact,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (r.verdict.isNotBlank()) {
                    Text(
                        r.verdict,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (r.effect.isNotBlank()) {
                    Text(
                        r.effect,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
        Text(
            "查看全部",
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.primary,
            modifier = Modifier
                .clip(MaterialTheme.shapes.small)
                .pressable(onClick = onOpenAll)
                .padding(vertical = 6.dp),
        )
        // ⚠️ 口径说明折进 ⓘ（默认看不见）⇒ 不占首屏。
        if (rank.note.isNotBlank()) {
            InfoNote(
                text = rank.note,
                label = "这个数怎么算的",
                a11yLabel = "能耗排行的口径",
            )
        }
    }
}

/**
 * ⚠️ **v0.229.0**：能耗排行页（全部名次）。
 *
 * ⚠️ 点某一行 ⇒ 进那一趟的行程详情（那儿有「这趟为什么费电」那张卡）。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun TripEnergyRankPage(
    rank: TripEnergyRank?,
    onSelect: (TripEnergyRankRow) -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(modifier) {
        SecondaryTitleBar(title = "能耗排行", backLabel = "记录", onBack = onBack)
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 32.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (rank == null || rank.trips.isEmpty()) {
                item(key = "empty") {
                    SectionCard {
                        Text(
                            "还没有可比的行程（≥ 20 公里）",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                    }
                }
                return@LazyColumn
            }
            item(key = "summary") {
                SectionCard {
                    Text(
                        rank.summary,
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
            items(rank.trips, key = { it.drive_id }) { t ->
                TripRankItem(t) { onSelect(t) }
            }
        }
    }
}

/** 排行页的一行（可点 ⇒ 进那一趟的行程详情）。 */
@Composable
private fun TripRankItem(t: TripEnergyRankRow, onClick: () -> Unit) {
    val accents = LocalAccentColors.current
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .cardDepth()
            .pressable(onClick = onClick),
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = accents.cardSurface),
        elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.Top) {
                Text(
                    t.start_date.fmtShort() + " · " + listOf(t.start_place, t.end_place)
                        .filter { it.isNotBlank() }
                        .joinToString(" → "),
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.weight(1f),
                )
                Spacer(Modifier.width(6.dp))
                Icon(
                    Icons.AutoMirrored.Filled.KeyboardArrowRight,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.8f),
                    modifier = Modifier.size(18.dp),
                )
            }
            Text(
                "实测 ${t.wh_per_km.fmt(1)} Wh/km · 基线 ${t.baseline_wh_per_km.fmt(1)}",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (t.verdict.isNotBlank()) {
                Text(
                    t.verdict,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
