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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.teslamate.app.Api
import com.teslamate.app.ChargePlace
import com.teslamate.app.ChargePlaceDetail
import com.teslamate.app.ChargePlaceSession
import com.teslamate.app.fmt
import com.teslamate.app.fmtShort
import com.teslamate.app.minutesFmt
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * ⚠️ **v0.227.0**：「常充地点」全量页 ＋ 地点下钻页。
 *
 * ## 为什么要有它
 *
 * 「常充地点」那张卡（充电记录页）只报**前 3 处** —— 而实测「全部历史」有
 * **61 处** ⇒ 以前**没有任何界面能看到全部**，更谈不上「点某个地方看看」。
 *
 * ⇒ 两个页面：
 *   · **全量页**：这一区间内**所有**地点（按场次倒序，服务端排好的序）；
 *   · **下钻页**：点某个地点 ⇒ 那儿**每一场**充电（时间 / 度数 / 时长 / 功率 / 电量）。
 *
 * ## 口径：全部来自服务端
 *
 * · 地点列表 = `/charge_stats` 的 `places`（**全量**，服务端已给）；
 * · 明细 = `/charge_places/{key}/sessions`（服务端查**全表**，不受 App
 *   那份「最近 300 条」列表限制 ⇒ 不会静默截断）；
 * · 聚合头与卡片**同一份聚合** ⇒ 卡片说 15 场，这里也是 15 场。
 */

/**
 * 全量页顶部那一行：「全部 · 共 61 处」。
 */
fun chargePlacesHeadline(total: Int, rangeLabel: String): String = "$rangeLabel · 共 $total 处"

/**
 * 一场充电的标题行（时间 ＋ 快慢类型）。
 *
 * ⚠️ **快慢类型是服务端的词**（客户端不自己造词，ADR #41）。
 */
fun chargePlaceSessionTitle(s: ChargePlaceSession): String {
    val t = s.at.fmtShort()
    return if (s.kind.isBlank()) t else "$t · ${s.kind}"
}

/**
 * 下钻页头部那一行：最早一次与最近一次。
 */
fun chargePlaceSpanLine(d: ChargePlaceDetail): String =
    "最早 ${d.first_at.fmtShort()} · 最近 ${d.last_at.fmtShort()}"

/**
 * ⚠️ **v0.227.0**：「常充地点」全量页。
 */
@Composable
fun ChargePlacesPage(
    places: List<ChargePlace>,
    rangeLabel: String,
    onSelect: (ChargePlace) -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Column(modifier) {
        SecondaryTitleBar(title = "常充地点", backLabel = "充电记录", onBack = onBack)
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 32.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            item(key = "head") {
                SectionCard(modifier = Modifier.animateItem()) {
                    Text(
                        chargePlacesHeadline(chargePlacesNamedCount(places), rangeLabel),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                }
            }
            itemsIndexed(places, key = { i, p -> p.place_key + "#" + i }) { _, p ->
                ChargePlaceRow(p) { onSelect(p) }
            }
        }
    }
}

/**
 * 一个地点的列表行（标题 ＋ 服务端事实行 ＋ 右侧 disclosure）。
 *
 * ⚠️ **右侧必须有 ›**：这行会 push 出下钻页 —— 按下之前用户得知道能点。
 */
@Composable
private fun ChargePlaceRow(p: ChargePlace, onClick: () -> Unit) {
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
                    p.label,
                    style = MaterialTheme.typography.bodyLarge,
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
            if (p.subtitle.isNotBlank()) {
                Text(
                    p.subtitle,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/**
 * ⚠️ **v0.227.0**：某个地点的**下钻页**（那儿每一场充电）。
 */
@Composable
fun ChargePlaceDetailPage(
    carId: Int,
    placeKey: String,
    placeLabel: String,
    rangeKey: String,
    api: Api?,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var detail by remember(placeKey, rangeKey) { mutableStateOf<ChargePlaceDetail?>(null) }
    var err by remember(placeKey, rangeKey) { mutableStateOf<String?>(null) }
    var loading by remember(placeKey, rangeKey) { mutableStateOf(true) }

    LaunchedEffect(placeKey, rangeKey) {
        if (api == null) {
            err = "拿不到服务器数据"
        } else {
            runCatching {
                withContext(Dispatchers.IO) { api.chargePlaceSessions(carId, placeKey, rangeKey) }
            }
                .onSuccess { detail = it }
                .onFailure { err = it.message }
        }
        loading = false
    }

    Column(modifier) {
        SecondaryTitleBar(
            title = placeLabel.ifBlank { "充电地点" },
            backLabel = "常充地点",
            onBack = onBack,
        )
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 32.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            err?.let { item(key = "err") { ErrorBanner(it) } }
            detail?.let { d ->
                item(key = "head") {
                    SectionCard(modifier = Modifier.animateItem()) {
                        BigStat(
                            d.kwh.fmt(1),
                            "度 · 共 ${d.sessions} 场充电",
                            hero = true,
                        )
                        // ⚠️ **事实行逐字透传服务端**（ADR #41：客户端不自己再拼一句）。
                        if (d.subtitle.isNotBlank()) {
                            Text(
                                d.subtitle,
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        Text(
                            chargePlaceSpanLine(d),
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                itemsIndexed(d.charge_sessions, key = { i, s -> s.at.toString() + "#" + i }) { _, s ->
                    ChargePlaceSessionRow(s)
                }
            }
            if (detail == null && !loading && err == null) {
                item(key = "empty") {
                    SectionCard {
                        Text(
                            "这个地点没有充电记录",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurface,
                        )
                    }
                }
            }
        }
    }
}

/**
 * 一场充电的行（标题 ＋ 四个事实）。
 *
 * ⚠️ 事实用 [InlineMetric]（标签 ＋ 数值），**长字号自动换行**、不横向挤爆。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ChargePlaceSessionRow(s: ChargePlaceSession) {
    val accents = LocalAccentColors.current
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .cardDepth(),
        shape = RoundedCornerShape(20.dp),
        colors = CardDefaults.cardColors(containerColor = accents.cardSurface),
        elevation = CardDefaults.cardElevation(defaultElevation = 0.dp),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                chargePlaceSessionTitle(s),
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.Medium,
            )
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(16.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                InlineMetric("充入", "${s.kwh.fmt(1)} 度")
                InlineMetric("时长", minutesFmt(s.minutes))
                InlineMetric("平均功率", s.power_kw?.let { "$it kW" } ?: "—")
                InlineMetric("电量", "${s.from_soc ?: "—"}→${s.to_soc ?: "—"}%")
            }
        }
    }
}
