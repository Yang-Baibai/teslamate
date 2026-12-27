package com.teslamate.app.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.CircularProgressIndicator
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
import androidx.compose.ui.unit.dp
import com.teslamate.app.AppSettings
import com.teslamate.app.BatteryAnalysis
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * 电池深度分析 v1 详情页（docs/38）。
 *
 * ⚠️ 所有数值、口径、状态、结论文案都来自服务端 /battery_analysis；
 * 客户端只做排版 —— 不自己算任何电池指标、不判断阈值（ADR #38 / #41）。
 * ⚠️ telemetry_pending（未验真的新遥测）不在界面展示无单位裸数。
 */
data class BatteryAnalysisRow(
    val key: String,
    val title: String,
    val summary: String,
    val meta: String,
    val details: List<String>,
)

/** 把服务端分节转成界面行（纯函数，可单测）：空标题或空结论不展示。 */
fun batteryAnalysisRows(a: BatteryAnalysis): List<BatteryAnalysisRow> =
    a.sections
        .filter { it.title.isNotBlank() && it.summary.isNotBlank() }
        .map { s ->
            BatteryAnalysisRow(
                key = s.key,
                title = s.title.trim(),
                summary = s.summary.trim(),
                meta = s.meta.trim(),
                details = s.details.map { it.trim() }.filter { it.isNotEmpty() },
            )
        }

@Composable
fun BatteryDetailScreen(
    settings: AppSettings,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val api = remember(settings) { settings.api() }
    var data by remember { mutableStateOf<BatteryAnalysis?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var loading by remember { mutableStateOf(true) }
    LaunchedEffect(api, settings.carId) {
        loading = true
        error = null
        if (api == null) {
            error = "尚未配置服务器"
            loading = false
            return@LaunchedEffect
        }
        runCatching { withContext(Dispatchers.IO) { api.batteryAnalysis(settings.carId) } }
            .onSuccess { data = it; error = null }
            .onFailure { error = it.message ?: "出错了" }
        loading = false
    }
    Column(modifier) {
        SecondaryTitleBar(title = "电池深度分析", backLabel = "车况", onBack = onBack)
        when {
            data == null && loading -> Column(
                Modifier.fillMaxSize(),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                CircularProgressIndicator(Modifier.padding(top = 32.dp))
            }
            data == null -> Column(Modifier.fillMaxWidth().padding(16.dp)) {
                Text(
                    error ?: "取不到电池分析",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            else -> {
                val rows = remember(data) { batteryAnalysisRows(data!!) }
                LazyColumn(
                    Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 32.dp),
                ) {
                    items(rows, key = { it.key }) { row ->
                        SectionCard(title = row.title) {
                            Column {
                                Text(
                                    row.summary,
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurface,
                                )
                                if (row.meta.isNotBlank()) {
                                    Text(
                                        row.meta,
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                                if (row.details.isNotEmpty()) {
                                    CollapsibleSection(label = "怎么算的") {
                                        Column {
                                            row.details.forEach { line ->
                                                Text(
                                                    line,
                                                    style = MaterialTheme.typography.labelSmall,
                                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
