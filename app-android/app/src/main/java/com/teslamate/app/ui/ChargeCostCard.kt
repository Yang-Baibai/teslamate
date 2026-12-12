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
import com.teslamate.app.ChargeCostBill
import com.teslamate.app.ChargeCostSession
import com.teslamate.app.fmt
import com.teslamate.app.fmtShort

/**
 * ⚠️ **v0.233.0**：「充电成本账单」卡（阶段③第 2 轮 · App 侧）。
 *
 * ## 口径全在服务端（客户端一个字都不算）
 *
 * · 电价（固定 1 元/度）、结算度数（桩的网侧送出）、每场费用、窗口标签
 *
 *   **都是服务端原文**（/charge_cost）⇒ 飞书里也是同一句（ADR #41）。
 *
 * · 客户端**只做排版**（把服务端给的数字摆成一行）
 *   ⇒ 不算钱、不判窗口、不自己写「本周 / 上月」（ADR #38 / #147）。
 *
 * ## 「不知道」必须显示成「不知道」
 *
 * ⚠️ 服务端给 null 的场次（没有度数记录）⇒ 客户端印「—」
 *
 * **绝不印 0 元**（那是假数字：用户会以为「这场充电免费」）。
 *
 * ## 「点进去看依据」要做实
 *
 * 点某一场 ⇒ 进那一场的**充电详情**（那儿有功率曲线 / 电量曲线）
 * ⇒ 依据看得到，而不是只给一个总数。
 */
data class ChargeCostSessionRow(
    /** 这一场的会话 id（点进去就是它）。 */
    val sessionId: Int,
    /** 标题：时间（最贵那一场前面加「最贵一场」）。 */
    val title: String,
    /** 事实行：度数与费用（**服务端给的**；null ⇒ 「—」）。 */
    val fact: String,
    /** 这一场的费用（null = 服务端说「不知道」）。 */
    val costYuan: Double?,
    /** 是不是服务端指出来的「最贵一场」。 */
    val isMax: Boolean,
)

/**
 * 把服务端的场次列表整理成显示用的行（**纯函数** ⇒ 可单测）。
 *
 * ⚠️ **顺序**：最贵的一场（**服务端指出来的**）先
 * ⇒ 然后是服务端给的**最近几场**（服务端已按时间倒序排好）
 * ⇒ 客户端**不自己排序、不自己挑**。
 */
fun chargeCostSessionRows(bill: ChargeCostBill, limit: Int = 3): List<ChargeCostSessionRow> {
    val out = ArrayList<ChargeCostSessionRow>()
    val seen = HashSet<Int>()
    val maxId = bill.max_cost_session_id
    if (maxId != null) {
        bill.session_list.firstOrNull { it.session_id == maxId }?.let { s ->
            out += chargeCostRow(s, isMax = true)
            seen += s.session_id
        }
    }
    for (s in bill.session_list) {
        if (out.size >= limit + 1) break
        if (!seen.add(s.session_id)) continue
        out += chargeCostRow(s, isMax = false)
    }
    return out
}

/** 一场充电的行（**纯函数**）。 */
private fun chargeCostRow(s: ChargeCostSession, isMax: Boolean): ChargeCostSessionRow =
    ChargeCostSessionRow(
        sessionId = s.session_id,
        title = if (isMax) "最贵一场 · " + s.start_date.fmtShort() else s.start_date.fmtShort(),
        // ⚠️ 度数与费用都是**服务端给的**（null ⇒ 「—」，**绝不显示成 0**）。
        fact = s.bill_kwh.fmt(2) + " 度 · " + s.cost_yuan.fmt(2) + " 元",
        costYuan = s.cost_yuan,
        isMax = isMax,
    )

/**
 * 当前窗口的下标。
 *
 * ⚠️ 认不出来时落在**第一个**（最保守：不默默跳到别的窗口）—— 与阶段①同款。
 */
fun chargeCostWindowIndex(bill: ChargeCostBill, key: String): Int {
    val i = bill.windows.indexOfFirst { it.key == key }
    return if (i < 0) 0 else i
}

/**
 * ⚠️ **v0.233.0**：记录页的「充电成本账单」卡。
 *
 * @param bill 服务端给的结论；null = 没拿到 ⇒ **整张卡不出现**（不编半句）。
 * @param selectedKey 当前选中的窗口键（week / last_week / month / last_month）。
 * @param onSelectWindow 切窗口（父层重新拉一次服务端结论）。
 * @param onSelectSession 点某一场 ⇒ 进那一场的充电详情（曲线）。
 */
@Composable
fun ChargeCostCard(
    bill: ChargeCostBill?,
    selectedKey: String,
    onSelectWindow: (String) -> Unit,
    onSelectSession: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    if (bill == null) return
    val rows = remember(bill) { chargeCostSessionRows(bill, 3) }
    SectionCard(title = "充电成本账单", modifier = modifier) {
        // ⚠️ **窗口标签来自服务端**（[ChargeCostBill.windows]）⇒ App 不自己写「本周 / 上月」。
        if (bill.windows.size > 1) {
            SegmentedTabs(
                labels = bill.windows.map { it.label },
                selectedIndex = chargeCostWindowIndex(bill, selectedKey),
                onSelect = { onSelectWindow(bill.windows[it].key) },
            )
            Spacer(Modifier.height(12.dp))
        }
        // 摘要句（**服务端原文**）⇒ 「这段时间充了多少度 · 花了多少钱」。
        if (bill.summary.isNotBlank()) {
            Text(
                bill.summary,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.SemiBold,
                color = MaterialTheme.colorScheme.onSurface,
            )
        }
        // ⚠️ **空窗口**：服务端说「本周没有充电记录」⇒ 一个 0 都不显示，也不列场次。
        if (bill.sessions == 0) {
            if (bill.note.isNotBlank()) {
                InfoNote(
                    text = bill.note,
                    label = "这个数怎么算的",
                    a11yLabel = "充电成本的口径",
                )
            }
            return@SectionCard
        }
        // caveat（**服务端原文**）：有多少场**算不出度数**（不许默默少算）。
        if (bill.caveat.isNotBlank()) {
            Text(
                bill.caveat,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        // 共几场（**服务端给的**场次数；下面只列几场 ⇒ 得说清一共多少场）。
        Text(
            "共 " + bill.sessions + " 场",
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        // 逐场：每次充电花了多少（**点进去看依据**）。
        rows.forEach { r ->
            Column(
                Modifier
                    .padding(top = 8.dp)
                    .clip(MaterialTheme.shapes.small)
                    .pressable(onClick = { onSelectSession(r.sessionId) }),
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
            }
        }
        // ⚠️ 口径说明折进 ⓘ（默认看不见）⇒ 不占首屏，但**点得到**（不许默默不报）。
        if (bill.note.isNotBlank()) {
            InfoNote(
                text = bill.note,
                label = "这个数怎么算的",
                a11yLabel = "充电成本的口径",
            )
        }
    }
}
