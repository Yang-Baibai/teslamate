package com.teslamate.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.teslamate.app.TripEnergyInsight
import com.teslamate.app.fmt

/**
 * ⚠️ **v0.228.0**：「这趟为什么费电」卡（行程详情页）。
 *
 * ## 为什么要有它
 *
 * 行程详情页原来只给**数**（多远、多久、耗电几度）⇒ 车主看着「178 Wh/km」只会问一句**为什么**。
 * 而这一层（基线对比 ＋ 归因）**商业 App 基本没有**：它们给的是「这趟 vs 上趟」。
 *
 * ## 口径全在服务端
 *
 * · [TripEnergyInsight.verdict] / [TripEnergyInsight.effect_line] / [TripEnergyInsight.note]
 *   **都是服务端原文** ⇒ 客户端一个字都不加（ADR #41）⇒ 飞书里说的也是同一句。
 * · 基线（同速度档中位数）与爬升归因（标定系数 × 与该档典型坡度之差）**都在服务端算**
 *   ⇒ App 与飞书同一个数（ADR #38）。
 *
 * ⚠️ **这个文件进了客户端闸门 43 的白名单**（它读了服务端的 [TripEnergyInsight.caveat]）
 *   ⇒ 连带义务：必须有 JVM 单测钉住 [NOTE_LINE_LIMIT]（见 TripEnergyCardTest）。
 */

/** 一条事实（标签 ＋ 数值）。 */
data class TripEnergyFact(val label: String, val value: String)

/**
 * 这一趟的**事实行**（纯函数，可单测）。
 *
 * ⚠️ **没数据就不给那一行**（不给数，不编）：例如空调没采到 ⇒ 不显示空调行。
 */
fun tripEnergyFacts(i: TripEnergyInsight): List<TripEnergyFact> {
	val out = mutableListOf<TripEnergyFact>()
	i.wh_per_km?.let { out += TripEnergyFact("实测", "${it.fmt(1)} Wh/km") }
	i.baseline_wh_per_km?.let { out += TripEnergyFact("基线", "${it.fmt(1)} Wh/km") }
	i.distance_km?.let { out += TripEnergyFact("距离", "${it.fmt(1)} km") }
	i.avg_speed_kph?.let { out += TripEnergyFact("均速", "$it km/h") }
	i.ascent_m?.let { out += TripEnergyFact("爬升", "$it 米") }
	i.outside_temp_avg?.let { out += TripEnergyFact("车外", "${it.fmt(1)}℃") }
	i.climate_on_minutes?.let { m ->
		val p = i.climate_on_pct
		out += TripEnergyFact("空调", if (p != null) "$m 分钟 · $p%" else "$m 分钟")
	}
	return out
}

/**
 * ⚠️ **v0.228.0**：这张卡（结论 ＋ 归因 ＋ 事实 ＋ 口径）。
 *
 * ⚠️ 一行一个结论 ＋ 一组事实 ⇒ 大字号下只会**变高**，不会横向挤爆。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun TripEnergyCard(
	insight: TripEnergyInsight,
	modifier: Modifier = Modifier,
) {
	val facts = remember(insight) { tripEnergyFacts(insight) }
	// ⚠️ **什么都没有 ⇒ 不显示这张卡**（例如服务端还没算出来）。
	if (insight.verdict.isBlank() && insight.effect_line.isBlank() &&
		insight.caveat.isBlank() && facts.isEmpty()) return
	SectionCard(title = "这趟为什么费电", modifier = modifier) {
		if (insight.verdict.isNotBlank()) {
			Text(
				insight.verdict,
				style = MaterialTheme.typography.bodyMedium,
				fontWeight = FontWeight.SemiBold,
			)
		}
		if (insight.effect_line.isNotBlank()) {
			Text(
				insight.effect_line,
				style = MaterialTheme.typography.labelSmall,
				color = MaterialTheme.colorScheme.onSurfaceVariant,
			)
		}
		if (insight.caveat.isNotBlank()) {
			Text(
				insight.caveat,
				style = MaterialTheme.typography.labelSmall,
				color = MaterialTheme.colorScheme.onSurfaceVariant,
			)
		}
		if (facts.isNotEmpty()) {
			FlowRow(
				modifier = Modifier.fillMaxWidth(),
				horizontalArrangement = Arrangement.spacedBy(16.dp),
				verticalArrangement = Arrangement.spacedBy(4.dp),
			) {
				facts.forEach { InlineMetric(it.label, it.value) }
			}
		}
		// ⚠️ 口径说明折进 ⓘ（默认看不见）⇒ 不占首屏，也不摊在表层。
		if (insight.note.isNotBlank()) {
			InfoNote(
				text = insight.note,
				label = "这个数怎么算的",
				a11yLabel = "这一趟能耗对比的口径",
			)
		}
	}
}
