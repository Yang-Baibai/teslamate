package com.teslamate.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.teslamate.app.Api
import com.teslamate.app.ThresholdItem
import com.teslamate.app.ThresholdsResponse
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * ⚠️ **v0.237.0（阶段④第 2 轮 · ADR #152）：设置页的「告警阈值」二级页**。
 *
 * ## 这一页做什么
 *
 * 渲染**服务端给的元信息**（中文名 / 说明 / 单位 / 当前生效值 / 默认值 / 允许范围 /
 * 是否被覆盖），让车主改，并写回服务端。
 *
 * ## 这一页**不**做什么（ADR #38 / #150）
 *
 * ⚠️ **不自己判阈值**：越界不越界、两个阈值组不组合 ⇒ **只有服务端知道**
 * ⇒ App **原样提交**、**原样显示服务端给的原因**。
 * ⚠️ **不算告警**：这一页里没有任何一行「拿阈值比一下」的代码。
 * ⚠️ 客户端唯一的本地判断是「这段文字能不能解析成一个数」—— 那是**输入格式**，不是阈值判定。
 */
@Composable
fun SettingsThresholdsPage(
    /** 服务端连接（null = 还没填地址 / 令牌）。 */
    api: Api?,
    /** 去看「服务器」二级页填地址与令牌（401 / 没填时给个出口）。 */
    onOpenServer: () -> Unit,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val scope = rememberCoroutineScope()
    var view by remember { mutableStateOf<ThresholdsResponse?>(null) }
    var drafts by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    var loadError by remember { mutableStateOf<String?>(null) }
    var saveError by remember { mutableStateOf<String?>(null) }
    var saved by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var reloadTick by remember { mutableStateOf(0) }

    // ── 读一次（进页面 / 点「重试」）────────────────────────────
    LaunchedEffect(api, reloadTick) {
        if (api == null) {
            view = null
            loadError = "还没填服务器地址和访问令牌"
            return@LaunchedEffect
        }
        loadError = null
        runCatching { withContext(Dispatchers.IO) { api.thresholds() } }
            .onSuccess { v ->
                view = v
                // ⚠️ 草稿从**服务端给的生效值**起（不是从默认值起）⇒
                // 界面上看到的第一眼就是「现在真正生效的那个数」。
                drafts = v.items.associate { it.key to formatThresholdNumber(it.value) }
            }
            .onFailure { loadError = it.message ?: "读取失败" }
    }

    /**
     * 保存：**原样提交** ⇒ 服务端拒绝时**原样显示服务端给的原因**。
     */
    fun save() {
        val client = api ?: return
        val current = view ?: return
        val plan = planThresholdEdits(current.items, drafts)
        if (plan.invalid.isNotEmpty()) {
            saveError = plan.invalid.joinToString("；") { it.reason }
            saved = false
            return
        }
        if (plan.edits.isEmpty()) return
        busy = true
        saveError = null
        scope.launch {
            val result = withContext(Dispatchers.IO) {
                applyThresholdEdits(plan.edits) { edit ->
                    runCatching { client.setThreshold(edit.key, edit.value) }
                        .fold(
                            onSuccess = { ThresholdAttempt(applied = true) },
                            onFailure = { e ->
                                ThresholdAttempt(applied = false, reason = e.message ?: "保存失败")
                            },
                        )
                }
            }
            // ⚠️ 写完**重新读一次** ⇒ 界面上显示的是**服务端**的当前生效值
            // （不是我们「以为」写进去了的那个数）。
            val refreshed = runCatching { withContext(Dispatchers.IO) { client.thresholds() } }.getOrNull()
            if (refreshed != null) {
                val failedKeys = result.failures.map { it.key }.toSet()
                view = refreshed
                drafts = refreshed.items.associate { item ->
                    // 没写进去的那几项**保留用户的草稿**（别把人家填的抹掉）
                    item.key to if (item.key in failedKeys) {
                        drafts[item.key] ?: formatThresholdNumber(item.value)
                    } else {
                        formatThresholdNumber(item.value)
                    }
                }
            }
            busy = false
            if (result.allApplied) {
                saved = true
                saveError = null
            } else {
                saved = false
                // ⚠️ **逐字**用服务端给的原因（不改写、不自己另写一套）。
                saveError = result.failures.joinToString("；") { it.reason }
            }
        }
    }

    /** 把一项**恢复默认**（服务端的 DELETE）。 */
    fun reset(key: String) {
        val client = api ?: return
        busy = true
        saveError = null
        scope.launch {
            val updated = runCatching { withContext(Dispatchers.IO) { client.resetThreshold(key) } }
            busy = false
            updated
                .onSuccess { v ->
                    view = v
                    drafts = v.items.associate { it.key to formatThresholdNumber(it.value) }
                    saved = true
                }
                .onFailure { e ->
                    saved = false
                    saveError = e.message ?: "恢复默认失败"
                }
        }
    }

    val current = view
    val plan = planThresholdEdits(current?.items ?: emptyList(), drafts)
    val dirty = plan.edits.isNotEmpty() || plan.invalid.isNotEmpty()

    Column(modifier) {
        SecondaryTitleBar(title = "告警阈值", backLabel = "设置", onBack = onBack)
        LazyColumn(
            // ⚠️ 底部有固定的操作区 ⇒ 列表占**剩下的**高度（weight），别顶到按钮底下。
            Modifier.weight(1f),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item {
                // ⚠️ SectionCard 的第一个位置参数是 **title**（不是 modifier）⇒ 用具名参数。
                SectionCard(modifier = Modifier.animateItem()) {
                    // ⚠️ **v0.65.0（第 32 轮「减啰嗦」）**：操作指引折进 ⓘ。
                    InfoNote(
                        text = "这些阈值决定什么时候报警。改完立刻生效，不用重启服务器；" +
                            "服务器不接受的改动会说明原因。",
                        a11yLabel = "告警阈值怎么用",
                    )
                    val err = loadError
                    if (err != null) {
                        Text(
                            err,
                            color = MaterialTheme.colorScheme.error,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            OutlinedButton(onClick = { reloadTick++ }) { Text("重试") }
                            if (api == null) {
                                // ⚠️ 「没填地址 / 令牌」是个**死路** ⇒ 必须给出口
                                // （同「401 必须有出口」那条老规矩）。
                                OutlinedButton(onClick = onOpenServer) { Text("前往服务器设置") }
                            }
                        }
                    } else if (current == null) {
                        Text(
                            "正在读取阈值…",
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    } else {
                        current.items.forEach { item ->
                            ThresholdRow(
                                item = item,
                                draft = drafts[item.key] ?: formatThresholdNumber(item.value),
                                onDraftChange = { text ->
                                    drafts = drafts + (item.key to text)
                                    saved = false
                                    saveError = null
                                },
                                onReset = { reset(item.key) },
                            )
                        }
                    }
                }
            }
            val rejected = current?.rejected.orEmpty()
            if (rejected.isNotEmpty()) {
                // ⚠️ 服务端**不悄悄丢掉**被拒绝的覆盖 ⇒ 这一段也要显示出来。
                item {
                    SectionCard("服务器上被拒绝的配置", Modifier.animateItem()) {
                        rejected.forEach { r ->
                            Text(
                                r,
                                color = MaterialTheme.colorScheme.error,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }
            }
        }
        // ── 底部固定：保存 ＋ 反馈 ─────────────────────────────────
        //
        // ⚠️ **为什么固定在底部**：这一页有 **8 项**（每项 4~5 行）⇒ 按钮若放在卡片末尾，
        // 车主改完上面那项要**一路滚到底**才找得到「保存」⇒ 反馈必须落在**用户视线所在处**。
        Column(
            Modifier
                .fillMaxWidth()
                .padding(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 16.dp),
        ) {
            Button(
                onClick = { save() },
                enabled = dirty && !busy,
                shape = RoundedCornerShape(12.dp),
                // ⚠️ 同「保养与轮胎」页：红色在这个 App 里只表示**告警**，
                // 「保存阈值」是例行操作 ⇒ 用中性色，只有「有改动」才用主色。
                colors = ButtonDefaults.buttonColors(
                    containerColor = if (dirty) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surface,
                    contentColor = if (dirty) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface,
                    disabledContainerColor = MaterialTheme.colorScheme.surface,
                    disabledContentColor = MaterialTheme.colorScheme.onSurfaceVariant,
                ),
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 44.dp),
            ) {
                Text(
                    when {
                        busy -> "保存中…"
                        saved -> "已保存 ✓"
                        dirty -> "保存阈值"
                        else -> "没有改动"
                    },
                    fontWeight = FontWeight.SemiBold,
                )
            }
            val errText = saveError
            if (errText != null) {
                // ⚠️ **失败提示不自动消失**（同「反馈失败」那条老规矩）：
                // 用户得看得见**为什么**没写进去 ⇒ 它就在按钮旁边，**一直看得见**。
                Text(
                    errText,
                    color = MaterialTheme.colorScheme.error,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            if (saved && !dirty) {
                Text(
                    "已保存 ✓（告警判定立刻用新值）",
                    color = MaterialTheme.colorScheme.tertiary,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
    }
}

/**
 * 一个阈值的一行：名字 / 说明 / 可编辑的值 / 范围与默认值 / 恢复默认。
 *
 * ⚠️ **元信息全部来自服务端**（[ThresholdItem]）⇒ App 不自己写第二份。
 */
@Composable
private fun ThresholdRow(
    item: ThresholdItem,
    draft: String,
    onDraftChange: (String) -> Unit,
    onReset: () -> Unit,
) {
    Column(Modifier.fillMaxWidth()) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text(
                item.label,
                style = MaterialTheme.typography.bodyLarge,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.weight(1f),
            )
            if (item.overridden) {
                Text(
                    "已改",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.tertiary,
                )
            }
        }
        if (item.note.isNotBlank()) {
            Text(
                item.note,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        IosField(
            label = "当前值（" + item.unit + "）",
            value = draft,
            onValueChange = onDraftChange,
            keyboardType = KeyboardType.Decimal,
        )
        Text(
            thresholdRangeText(item) + " · " + thresholdDefaultText(item),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        // ⚠️ 草稿与服务端当前生效值不一样 ⇒ 把「当前生效」显出来
        // （否则用户会以为填了就生效了）。
        if (draft.trim().toDoubleOrNull() != item.value) {
            Text(
                thresholdEffectiveText(item),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (item.overridden) {
            TextButton(onClick = onReset) { Text("恢复默认") }
        }
    }
}