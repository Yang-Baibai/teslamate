package com.teslamate.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.teslamate.app.StayPoint
import com.teslamate.app.StayPoints
import com.teslamate.app.firstSegment
import com.teslamate.app.fmtDate
import kotlin.math.roundToInt

/**
 * ⚠️ **v0.28.0（第 17 轮官方 App 对标评审 A-3）：常驻点卡片。**
 *
 * ## 官方 App 给不了的
 *
 * 官方 Tesla App 只告诉你「**车现在在哪**」；
 * 这个告诉你「它**平时**停在哪、停多久」——
 * 家、公司、常去的商场，全在库里。
 *
 * ## ⚠️ 语义必须是「推断停留」
 *
 * 车停下来之后 TeslaMate 会**停止记录位置**（`states` 里 asleep 44 / offline 123，
 * 空闲位置点只有 8846 个、采样间隔约 5 分钟）。
 * 所以停留时长只能从「上一趟结束 → 下一趟开始」的**间隙**推断 ——
 * 那不是实时停车时长，界面必须这么说。
 *
 * ## 排序按「停过几次」，不按「累计多少小时」
 *
 * 复审的发现很关键：按累计小时排，**一次 5 天长假**（116 小时 / 1 次）
 * 会排在**真家充点**（26 小时 / 4 次）前面 ——
 * 而「停过几次」才是「常驻」的真正证据。
 * 所以按次数排，副行再给累计时长与**最长一次**（把长假那个离群值显式露出来）。
 */
@Composable
fun StayPointsCard(
    points: StayPoints?,
    loading: Boolean,
    modifier: Modifier = Modifier,
) {
    SectionCard(title = "常驻点", modifier = modifier) {
        val list = points?.points.orEmpty()
        if (list.isEmpty()) {
            Text(
                if (loading) "正在算…" else "还没有足够的停留记录",
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            return@SectionCard
        }
        // ⚠️ 按**次数**倒序（常驻的证据），累计时长只作副行。
        val sorted = list.sortedByDescending { it.visits }
        val top = sorted.first()

        // ⚠️ **v0.29.0（HIG 评审 P1-2）：这张卡原来没有主角数字。**
        // 首行只是一句 13sp 的灰字，整张卡**没有锚点**。
        // 现在把「停得最多的一处停了 N 次」提为主角（不跟车况页的 44sp 抢）。
        //
        // ⚠️ **v0.35.0（第 21 轮视觉评审 P1-5）：从 34sp 降到 26sp。**
        // 原来它和「驾驶平顺分」都是 34sp，与 44sp 主角的层级差只有 **1.294×** ——
        // 缩略后这两个数字块**分不出主次**。现在层级比是 44 : 26 = **1.69×**。
        BigStat(
            "${top.visits}",
            "停得最多的一处 · 停了这么多次",
            mid = true,
        )
        Spacer(Modifier.height(2.dp))
        // ⚠️ **v0.29.0（复审 P1-3）：「常驻 N 处」要分清「常驻」与「临时停靠」。**
        //
        // 评审实测：本机 API 返回 11 处，但除了第 1 名（27 次 / 1311 小时），
        // 其余 10 处**全是川西/云南长途路上的一次性服务区**（各 1~2 次）。
        // 写成「常驻 11 处」是**名不副实** —— 用户会以为这车有 11 个常去的地方。
        //
        // 现在按**停过次数**分：≥3 次算常驻，其余是临时停靠。
        val regular = sorted.count { it.visits >= 3 }
        val temporary = sorted.size - regular
        Text(
            buildString {
                append("常驻 $regular 处")
                if (temporary > 0) append(" · 另有 $temporary 处临时停靠")
                append(" · 累计 ")
                append(sorted.sumOf { it.total_hours }.roundToInt())
                append(" 小时")
            },
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Spacer(Modifier.height(6.dp))

        // ⚠️ **v0.232.0（阶段②减法）**：表层**只留 3 处常驻**，其余地点**下沉**。
        //
        //   上一轮实测：表层列的是 `sorted.take(6)`（**6 个地点 × 3 行 = 18 行**），
        //   而这 6 个里除第 1 名外多是「停过 1~2 次」的一次性服务区（长途路上的）。
        // ⇒ 「常驻」的证据是**停过几次**（≥3 次），不是「排在前面」
        // ⇒ 表层只列**真常驻**的那几处（最多 3 个），剩下的地点折进「更多明细」。
        //
        //   ⚠️ **一个数不许说两遍**：每个地点**只出现一次**
        //   （表层 3 处 ＋ 明细里的其余地点）⇒ 没有重复的数。
        val surfaceIdx = sorted.withIndex()
            .filter { it.value.visits >= 3 }
            .take(3)
            .map { it.index }
            .toSet()
        val surface = sorted.filterIndexed { i, _ -> i in surfaceIdx }
        val rest = sorted.filterIndexed { i, _ -> i !in surfaceIdx }
        surface.forEachIndexed { idx, p ->
            StayPointRow(p, top.visits, bold = idx == 0)
        }
        if (rest.isNotEmpty()) {
            Spacer(Modifier.height(4.dp))
            CollapsibleSection(label = "更多明细") {
                // ⚠️ **折叠区的内容槽是单个槽位** ⇒ 多个子项**必须自己给 Column**
                //   （否则它们会**全部重叠**在同一个位置 —— 实测踩过）。
                Column {
                    rest.forEach { p ->
                        StayPointRow(p, top.visits, bold = false)
                    }
                }
            }
        }
        Spacer(Modifier.height(4.dp))
        // ⚠️ **v0.65.0（第 32 轮「减啰嗦」）**：这一段是**算法口径说明**
        // （停留时长怎么推出来的、车睡着后不记位置 ⇒ 不是实时停车时长、
        //   分不出「家」和「公司」）—— 是**补充说明**而不是数据，
        // 默认铺开会把卡片下半部压成一块字 ⇒ 折进 ⓘ，点开才看。
        // 折叠范围见 `InfoNote.kt` 的约定表：指标注释/口径说明折，告警与错误保持可见。
        InfoNote(
            text = "停留时长由相邻行程的时间间隙推断 —— 车睡着后 TeslaMate 不再记位置，" +
                "所以这不是实时停车时长。App 也分不出哪个是「家」、哪个是「公司」，" +
                "这里只按停过几次排。",
            label = "怎么算的",
            a11yLabel = "停留时长的说明",
        )
    }
}

/** 地点的短名（地址第一段，如「新湖路」）；没有就用完整名。 */
private fun StayPoint.shortName(): String =
    name.firstSegment()?.takeIf { it.isNotBlank() } ?: name.ifBlank { "未知地点" }

/**
 * 一个地点的一行：**名字 ＋ 停过几次 ＋ 累计多久 ＋ 最长一次 ＋ 上次** ＋ 相对占用条。
 *
 * ⚠️ **v0.232.0**：抽成独立组件 —— 表层（3 处常驻）与「更多明细」（其余地点）**用同一份渲染**
 * ⇒ 两处不会长得不一样（也不必维护两套文案）。
 */
@Composable
private fun StayPointRow(
    p: StayPoint,
    maxVisits: Int,
    bold: Boolean,
) {
    val accents = LocalAccentColors.current
    Row(
        Modifier.fillMaxWidth().padding(vertical = 4.dp),
        verticalAlignment = Alignment.Top,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                p.shortName(),
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = if (bold) FontWeight.SemiBold else FontWeight.Normal,
                color = MaterialTheme.colorScheme.onSurface,
            )
            // ⚠️ **v0.74.0（模拟器实测）：副行拆成两行。**
            //
            // 原来一行写完「停过 28 次 · 累计 1330 小时（最长一次 248 小时） · 上次 2026-10-25」，
            // 手机上**折行正好把括号拆开** —— 屏幕上是
            // 「（最长一次 248 小 / 时）」，读起来像断句错乱（模拟器截图实锤）。
            //
            // 拆两行后：第一行 = 次数 + 累计（主），第二行 = 离群值 + 最近一次（次）。
            // **一个字都没删**，但任何一行都不会折到括号里。
            Text(
                buildString {
                    append("停过 ")
                    append(p.visits)
                    append(" 次 · 累计 ")
                    append(p.total_hours.roundToInt())
                    append(" 小时")
                },
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            // ⚠️ 复审：**最长一次**要显式露出来 ——
            // 「一次停了 248 小时」是长假，不是「常驻」。
            val tail = buildString {
                if (p.max_hours >= 24) {
                    append("最长一次 ")
                    append(p.max_hours.roundToInt())
                    append(" 小时")
                    if (p.last_seen != null) append(" · ")
                }
                p.last_seen?.let { append("上次 ${it.fmtDate()}") }
            }
            if (tail.isNotEmpty()) {
                Spacer(Modifier.height(1.dp))
                Text(
                    tail,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        // 相对占用条：按**停过几次**占最多的那个点的比例。
        // ⚠️ **v0.29.0（HIG 评审 P2-2）：不用 energyBlue。**
        // 在本项目里 energyBlue 是**电量/功率/SOC** 的专属语义，
        // 借来画「停过几次」会稀释语义 —— 这里用中性灰。
        Box(
            Modifier
                .padding(top = 4.dp)
                .width(56.dp)
                .height(6.dp)
                .clip(RoundedCornerShape(3.dp))
                .background(accents.chartTrack)
        ) {
            Box(
                Modifier
                    .fillMaxWidth((p.visits.toFloat() / maxVisits.coerceAtLeast(1)).coerceIn(0.04f, 1f))
                    .height(6.dp)
                    .clip(RoundedCornerShape(3.dp))
                    // ⚠️ **v0.30.0（第 19 轮 HIG 评审 P1-4）：填充必须用**不透明**色。**
                    //
                    // 原来用 `onSurface.copy(alpha = 0.45f)`（合成后 #99999A），
                    // 对轨道 `chartTrack #77777D` 只有 **1.56:1** ——
                    // 而这条比例条要表达的是「停了多少次」，**读不出来**。
                    //
                    // 现在用不透明的 `onSurface`：
                    // 浅色 #1C1C1E vs 轨道 #77777D = **3.82:1** ✓
                    // 深色 #F2F2F7 vs 轨道 #6E6E76 = **4.53:1** ✓
                    .background(MaterialTheme.colorScheme.onSurface)
            )
        }
    }
}
