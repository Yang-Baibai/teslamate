package com.teslamate.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Info
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.teslamate.app.relTime
import java.time.Duration
import java.time.Instant

/**
 * 锁车状态**旧到什么程度**才算「旧值」（分钟）。
 *
 * ⚠️ **v0.75.0 定下的线**：5 分钟内 = 新鲜 ⇒ 不提「旧」（没脏就别提脏）。
 */
const val FLEET_LOCK_STALE_MINUTES = 5L

/**
 * ⚠️ **v0.232.0（阶段②减法）：车况页那条**运维横幅**拆成「表层一行」＋「详情」。
 *
 * ## 为什么拆
 *
 * 上一轮实测（模拟器 1440×3200）：「Fleet 授权过期」时那条横幅是 **4 行**（73dp），
 * 占掉首屏近 9% —— 而它**不是车况**（它说的是服务器的实时状态源）。
 * 但它**不能消失**（ADR #146）：它导致「锁车与实时胎压停更」
 * ⇒ 要么留一行、要么给一个入口。
 *
 * ⇒ 现在：**表层只有一行**（headline），详情走右侧的 **ⓘ**（detail）。
 *
 * ## 一处事实源
 *
 * 表层那一行与详情**由同一个纯函数产出** ⇒ 两处不会各说一套（ADR #38 / #143）。
 * 文案**逐字沿用** v0.171.0 那份（只把长句拆成「一句 ＋ 若干短句」）⇒ 一个字都没编。
 */
data class FleetNotice(
    /** 表层**一行**（短句）。 */
    val headline: String,
    /** 点开 ⓘ 才看的**详情**；每一行一个事实；null = 表层那一行已经说完了。 */
    val detail: String?,
)

/**
 * ⚠️ **v0.171.0**：车况页那条横幅不许再出现**自相矛盾**的话。
 *
 * 屏幕上真的出现过「—— 上面显示的是**刚刚**读到的**旧值**。」
 * ⇒ 既「刚刚」又「旧」⇒ 根因是**判断与措辞用了两个不同的时钟**：
 *   判断看 @BT@locked_at@BT@（这个值的采集时间），措辞印 @BT@fleet_last_ok@BT@（另一次成功获取的时间）。
 *
 * ⇒ 现在：判断与措辞**同源** ⇒ 这条不变量在结构上就成立；
 *   而 @BT@locked_at@BT@ **读不到**时**整句不说**（宁可不说，也不说半句 —— v0.85.0 的老规矩）。
 *
 * ## 指代锚点
 *
 * 横幅在**下方**，而它说的是**顶部**那行 ⇒ 只说「上面显示的是」⇒ 读者会以为指里程表
 * ⇒ 现在明说「顶部那行的锁车状态」（与用户反馈 #26「决策句要加指代锚点」同型）。
 *
 * ## ⚠️ **v0.232.0**：**运维状态优先**
 *
 * 「授权过期」「云端连不上」是**服务端判好的**运维状态（api/tesla.go 的 Fleet 四态）
 * ⇒ 客户端只把它映射成一句短话，**不自己判**。
 * ⇒ 而它们比「锁车状态旧不旧」更要紧 ⇒ 先判它们
 * （否则服务端保着上次已知的锁车状态时，表层只会说「旧值」而把授权过期藏进详情）。
 *
 * @param locked 当前锁车状态（null = 没读到）
 * @param lockedAt **这个值**的采集时间（判断与措辞的唯一时间源）
 * @param fleetError 服务端给的实时状态获取错误（可空；**逐字**转述）
 * @param fleetLastOk 最后一次成功获取实时状态的时间（**只在没读到锁车状态时**用）
 * @param fleetState 服务端的实时状态源状态（disabled / asleep / unauthorized / unreachable / …）
 */
fun fleetNotice(
    locked: Boolean?,
    lockedAt: Instant?,
    fleetError: String,
    fleetLastOk: Instant?,
    fleetState: String?,
    now: Instant = Instant.now(),
): FleetNotice? {
    val facts = mutableListOf<String>()
    var headline: String? = null
    // 服务端没给错误原文时，这一句是**兜底**（有原文就不用自己编）。
    var fallback: String? = null
    if (fleetState == "unauthorized") {
        headline = "Tesla 授权已过期"
        fallback = "需要在服务器上重新授权。"
    } else if (fleetState == "unreachable") {
        headline = "暂时连不上 Tesla 云端"
        fallback = "这是云端故障，稍后会自动恢复。"
    } else if (locked == null) {
        when (fleetState) {
            "disabled" -> {
                headline = "这台车没连实时状态源"
                facts.add("锁车与实时胎压拿不到 —— 不是车的问题。")
            }
            // ⚠️ **v0.75.0（模拟器真机复核）：不再重复「车在休眠」。**
            //
            // 页面顶部那行状态芯片已经写着「车在休眠 · 锁车状态等它醒来才更新」——
            // 横幅又说一遍 ⇒ 同一个事实说了两遍 ⇒ 两块灰横幅把电量环挤到第三屏。
            //
            // 上面那段注释写的分工是「**横幅 = 顶部那行没有的信息**」⇒ 那就照它做：
            // 顶部说了「车在休眠 + 锁车状态」，横幅只补**实时胎压**这一条。
            "asleep" -> {
                headline = "实时胎压要等它醒来才更新"
                facts.add("不是车的问题。")
            }
            else -> {
                headline = "没读到车机的锁车状态"
                facts.add("这不代表车没锁。")
            }
        }
        // 「最后一次成功获取」是**另一个事实**（服务端最近一次成功拉到实时状态）
        // ⇒ 只在「没读到锁车状态」这条路上有意义。
        fleetLastOk?.let { ok ->
            facts.add("（最后一次成功获取：" + ok.relTime(now) + "）")
        }
    } else {
        // ⚠️ **v0.171.0**：判断与措辞**同一个时间源**（lockedAt）⇒ 不可能自相矛盾。
        val ageMin = lockedAt?.let { Duration.between(it, now).toMinutes() }
        if (ageMin != null && ageMin >= FLEET_LOCK_STALE_MINUTES) {
            headline = "锁车状态是旧值"
            facts.add("顶部那行的锁车状态，是 " + lockedAt.relTime(now) + "读到的旧值。")
        }
    }
    // 服务端给的错误原文（含「锁车与胎压显示的是最后一次成功获取的数据」这句**口径**）
    // ⇒ **逐字**转进详情，不自己改写、不自己摘要。
    val err = fleetError.trim()
    if (err.isNotBlank()) facts.add(err) else fallback?.let { facts.add(it) }
    if (headline == null) {
        // 没读到锁车状态、也读不到时间（不能判「旧」）⇒ 只有服务端的错误原文时，
        // 那句原文**直接给用户看**（不藏、不摘要、也不自己编一句）。
        val only = facts.firstOrNull() ?: return null
        return FleetNotice(only, null)
    }
    val detail = facts.takeIf { it.isNotEmpty() }?.joinToString("\n")
    return FleetNotice(headline, detail)
}

/**
 * ⚠️ **v0.232.0**：车况页那条运维横幅。
 *
 * 表层**一行**（headline），详情走**右侧的 ⓘ**（detail）。
 *
 * ⚠️ 为什么不用 [NoticeBanner]：那个组件只能「即压一段长文字」⇒ 4 行横幅的元凶。
 */
@Composable
fun FleetNoticeBanner(
    notice: FleetNotice,
    modifier: Modifier = Modifier,
) {
    var expanded by remember { mutableStateOf(false) }
    Surface(
        color = MaterialTheme.colorScheme.tertiaryContainer,
        shape = RoundedCornerShape(16.dp),
        modifier = modifier.fillMaxWidth(),
    ) {
        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.Top) {
            Icon(
                Icons.Filled.Info,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onTertiaryContainer,
                // ⚠️ v0.20.0（a11y 评审 P1-7）：图标**顶端对齐** ——
                // 2 倍字号下居中对齐会把一句话拦腰截断。
                modifier = Modifier
                    .padding(top = 2.dp)
                    .size(18.dp),
            )
            Spacer(Modifier.width(8.dp))
            Column(Modifier.weight(1f)) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        notice.headline,
                        color = MaterialTheme.colorScheme.onTertiaryContainer,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.weight(1f),
                    )
                    if (notice.detail != null) {
                        Spacer(Modifier.width(4.dp))
                        InfoBadge(
                            expanded = expanded,
                            onToggle = { expanded = !expanded },
                            a11yLabel = "实时状态的说明",
                        )
                    }
                }
                if (notice.detail != null) {
                    NoteBody(
                        text = notice.detail,
                        visible = expanded,
                        color = MaterialTheme.colorScheme.onTertiaryContainer,
                    )
                }
            }
        }
    }
}
