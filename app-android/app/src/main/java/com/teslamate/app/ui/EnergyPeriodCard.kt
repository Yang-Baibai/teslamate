package com.teslamate.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.teslamate.app.EnergyPeriod
import com.teslamate.app.EnergyPeriodTrip
import com.teslamate.app.fmt
import com.teslamate.app.fmtShort

/**
 * ⚠️ **v0.230.0**：「这段时间开得费不费电」—— 记录页那张卡（本周 / 本月可切）。
 *
 * ## 为什么要有它
 *
 * v0.228.0 给了**单趟**复盘、v0.229.0 给了**排行** ⇒ 但车主真正会问的是
 * 「**这段时间我开得费不费电？**」⇒ 一次看一趟，回答不了「这段时间」。
 *
 * ## 口径全在服务端（客户端一个字都不加）
 *
 * · 结论句（[EnergyPeriod.verdict]）、摘要句（[EnergyPeriod.summary]）、
 *
 * 	归因句（[EnergyPeriod.effect_line]）、口径（[EnergyPeriod.note]）、
 *
 * 	空态说明（[EnergyPeriod.caveat]）、窗口标签（[EnergyPeriod.windows]）
 *
 * 	**都是服务端原文** ⇒ 飞书里也是同一句（ADR #41）。
 *
 * · 基线、差值、结论范围、短途与缺数的计数 **都在服务端算**
 *   ⇒ 客户端只渲染（ADR #38 / ADR #143）。
 *
 * ## 空窗口：显示服务端那句，**不显示成 0**
 *
 * ⚠️ 车停几天是常态（「本周还没开车」⇒ 空窗口）⇒ 显示「0 趟 0 公里」看起来像
 * **App 出故障** ⇒ 所以：**服务端给了 caveat 就印它，一个 0 都不显示**。
 */
data class EnergyPeriodTripRow(
    /** 这一趟的 id（点进去就是它的行程详情）。 */
    val driveId: Int,
    /** 标题：时间 ＋ 路线（例：「12-05 14:11 · 潭头路 → 星巴克」）。 */
    val title: String,
    /** 事实行：实测与基线。 */
    val fact: String,
    /** 结论句（**服务端原文**）。 */
    val verdict: String,
    /** 归因句（**服务端原文**）。 */
    val effect: String,
)

/**
 * 把服务端给的趟整理成显示用的行（纯函数，可单测）。
 *
 * ⚠️ **没名字的地点就不显示路线**（宁可少说，也不说「 → 」）—— 与排行卡同一套。
 */
fun energyPeriodTripRows(period: EnergyPeriod, limit: Int = 3): List<EnergyPeriodTripRow> =
    period.trips.take(limit).map { t ->
        val route = listOf(t.start_place, t.end_place)
            .filter { it.isNotBlank() }
            .joinToString(" → ")
        val title = buildString {
            append(t.start_date.fmtShort())
            if (route.isNotBlank()) {
                append(" · ")
                append(route)
            }
        }
        EnergyPeriodTripRow(
            driveId = t.drive_id,
            title = title,
            fact = "实测 " + t.wh_per_km.fmt(1) + " Wh/km · 基线 " + t.baseline_wh_per_km.fmt(1),
            verdict = t.verdict,
            effect = t.effect_line,
        )
    }

/**
 * 期内的事实行（实测 vs 基线）；**没数就不给这一行**（不给数，不编）。
 *
 * ⚠️ 数字只是**排版**（与服务端同一份字段），不算、不判（ADR #38）。
 */
fun energyPeriodFactLine(period: EnergyPeriod): String? {
    val w = period.wh_per_km ?: return null
    val b = period.baseline_wh_per_km ?: return null
    return "实测 " + w.fmt(1) + " Wh/km · 基线 " + b.fmt(1)
}

/**
 * 时段窗口切换里的当前下标。
 *
 * ⚠️ 认不出来时落在**第一个**（最保守：不默默跳到别的窗口）。
 */
fun energyPeriodWindowIndex(period: EnergyPeriod, key: String): Int {
    val i = period.windows.indexOfFirst { it.key == key }
    return if (i < 0) 0 else i
}

/**
 * ⚠️ **v0.230.0**：记录页的「这段时间开得费不费电」卡。
 *
 * @param period 服务端给的结论；null = 没拿到 ⇒ **整张卡不出现**（不编半句）。
 * @param selectedKey 当前选中的窗口键（week / month）。
 * @param onSelectWindow 切窗口（父层重新拉一次服务端结论）。
 * @param onSelectTrip 点某一趟 ⇒ 进那一趟的行程详情。
 */
@Composable
fun EnergyPeriodCard(
    period: EnergyPeriod?,
    selectedKey: String,
    onSelectWindow: (String) -> Unit,
    onSelectTrip: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    if (period == null) return
    val rows = remember(period) { energyPeriodTripRows(period, 3) }
    val fact = remember(period) { energyPeriodFactLine(period) }
    SectionCard(title = "这段时间开得费不费电", modifier = modifier) {
        // ⚠️ **窗口标签来自服务端**（[EnergyPeriod.windows]）⇒ App 不自己写「本周 / 本月」。
        if (period.windows.size > 1) {
            SegmentedTabs(
                labels = period.windows.map { it.label },
                selectedIndex = energyPeriodWindowIndex(period, selectedKey),
                onSelect = { onSelectWindow(period.windows[it].key) },
            )
            Spacer(Modifier.height(12.dp))
        }
        // ⚠️ **空窗口**：印服务端的说明，**一个 0 都不显示**。
        if (period.caveat.isNotBlank()) {
            Text(
                period.caveat,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurface,
            )
            return@SectionCard
        }
        if (period.total_trips == 0) return@SectionCard

        // 结论句（**服务端原文**）⇒ 说清「偏高还是偏低」。
        if (period.verdict.isNotBlank()) {
            Text(
                period.verdict,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.SemiBold,
                color = MaterialTheme.colorScheme.onSurface,
            )
        }
        // 事实摘要句（**服务端原文**）：这段时间跑了多少。
        if (period.summary.isNotBlank()) {
            Text(
                period.summary,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        // 结论覆盖了几趟（**服务端原文**）⇒ 免得把「窗口内 N 趟」当成「都进了结论」。
        if (period.scope_line.isNotBlank()) {
            Text(
                period.scope_line,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (fact != null) {
            Text(
                fact,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (period.effect_line.isNotBlank()) {
            Text(
                period.effect_line,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        // 哪些趟明显费电（**服务端给的、排序好的**那几趟）。
        rows.forEach { r ->
            Column(
                Modifier
                    .padding(top = 8.dp)
                    .clip(MaterialTheme.shapes.small)
                    .pressable(onClick = { onSelectTrip(r.driveId) }),
            ) {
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
        // ⚠️ 口径说明折进 ⓘ（默认看不见）⇒ 不占首屏，但**点得到**（不许默默不报）。
        if (period.note.isNotBlank()) {
            InfoNote(
                text = period.note,
                label = "这个数怎么算的",
                a11yLabel = "时段能耗的口径",
            )
        }
    }
}
