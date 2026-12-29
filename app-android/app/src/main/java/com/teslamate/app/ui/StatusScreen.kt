@file:OptIn(ExperimentalMaterial3Api::class)

package com.teslamate.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.LinearEasing
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Bolt
import androidx.compose.material.icons.filled.DirectionsCar
import androidx.compose.material.icons.filled.ErrorOutline
import androidx.compose.material.icons.filled.HelpOutline
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.LockOpen
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.WarningAmber
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.repeatOnLifecycle
import com.teslamate.app.ActiveCharge
import com.teslamate.app.AppSettings
import com.teslamate.app.CarStatus
import com.teslamate.app.ConsumptionModel
import com.teslamate.app.toConsumptionModel
import com.teslamate.app.Haptics
import com.teslamate.app.TelemetryAlert
import com.teslamate.app.TelemetryStatus
import com.teslamate.app.districtCity
import com.teslamate.app.fmt
import com.teslamate.app.fmtDate
import com.teslamate.app.fmtKwh100
import com.teslamate.app.fmtShort
import com.teslamate.app.fmtThousands
import com.teslamate.app.odometerParts
import com.teslamate.app.relTime
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** 车况首页：大标题折叠栏 + 下拉刷新 + 15 秒自动刷新 */
@Composable
fun StatusScreen(
    settings: AppSettings,
    modifier: Modifier,
    store: StatusStore = remember { StatusStore() },
    /**
     * 「前往设置」的出口（v0.9.0）。
     *
     * 令牌失效时错误横幅上会挂一个「前往设置」按钮 —— 「设置」在第 4 个 Tab，
     * 光在文案里写「请到「设置」页重新填写」等于没给路。
     */
    onOpenSettings: () -> Unit = {},
    /** ⚠️ v0.157.0：顶栏齿轮 ⇒ 打开设置页（根）。 */
    onOpenSettingsRoot: () -> Unit = {},
    /**
     * ⚠️ v0.20.0（iOS IA 评审 P1-3）：**保养卡的出口要落到具体二级页**。
     *
     * 原来保养卡与 401 横幅共用同一个 `onOpenSettings`，都只是跳到设置页**顶部** ——
     * 而保养基准在设置页的**最下面**，用户跳过去还要滚一屏半才看到。
     * 箭头承诺的落点与实际落点不符，等于没有落点。
     */
    onOpenMaintenance: () -> Unit = {},
    /** ⚠️ v0.16.0：车辆列表（顶栏车切换芯片，仅多车时出现）。 */
    cars: List<com.teslamate.app.Car> = emptyList(),
    /** ⚠️ v0.16.0：切换当前车辆。 */
    onCarChange: (Int) -> Unit = {},
    // ⚠️ **v0.156.0**：原来这个页面带一个 `snackbarHostState`（v0.76.0：车控命令的结果
    // 要落在屏幕底部）—— 车控独立成页后，那个宿主跟着车控走（见 ControlScreen.kt）。
    // 阶段⑦-A：位置卡的复制/外跳反馈也走同一个全局宿主（未传时退回卡片内提示）。
    snackbarHostState: SnackbarHostState? = null,
    /** 2026-12-28：页脚（里程表 · 今日）⇒ 进记录页。 */
    onOpenRecords: () -> Unit = {},
) {
    val api = remember(settings) { settings.api() }
    val scope = rememberCoroutineScope()
    // ⚠️ v0.9.2：LocalContext.current 要在 @Composable 作用域取一次，
    // 不能写在 onClick lambda 里（那不是 composable 上下文）。
    val ctx = LocalContext.current
    // 数据存在 App 级 store 里：切 Tab 回来时旧数据还在，
    // 直接显示并后台刷新 —— 不再闪一次骨架屏。
    // store 内部用 mutableStateOf 持有，所以在 @Composable 里直接读就会订阅变化。
    val status = store.status
    val error = store.error
    val loading = store.loading
    val snapshotState = snapshotUiState(
        hasStatus = status != null,
        fromCache = store.cachedAt != null,
        loading = loading,
        hasError = error != null,
    )
    var refreshing by remember { mutableStateOf(false) }
    var showMap by remember { mutableStateOf(false) }
    // 2026-12-28：胎压格点开后的明细展开态。
    var showTpms by remember { mutableStateOf(false) }
    // ⚠️ 2026-12-28（docs/38）：电池深度分析详情页（从车况页电池卡进入）。
    var showBatteryDetail by remember { mutableStateOf(false) }
    // ⚠️ **v0.156.0**：原来这里有个 `controlRefresh`（车控清单的刷新信号，v0.74.0 加的）——
    // 车控搬去自己的页之后，清单的刷新归「车控」页管（见 ControlScreen.kt）⇒ 这里删掉。

    LaunchedEffect(api, settings.carId) {
        // ⚠️ 2026-12-27：按 (车, 服务器) 只拉一次（原来每次切回本页都重拉 drives(500) ≈ 440 KB）。
        // 停车后 / 后台跑完一段会自动补拉一次（判定在 StatusStore.loadAux，读服务端 moving_now）。
        store.loadAux(api, settings.carId, store.status)
    }

    // ⚠️ **v0.189.0：电池健康**（服务端算的结论 ⇒ 车况页直接可见）。
    //
    // ⚠️ **慢变量 ⇒ 单独拉一次，不跟 15 秒轮询**：
    // 车况页每 15 秒刷一次（换挡、里程、续航都要跟着变）⇒
    // 而电池健康**一个月也不变一次** ⇒ 每次都重扫充电历史纯属白费
    // （线上实测 /battery 173 ms ⇒ 每 15 秒白扫一次，一年就是几百万次无效计算）。
    // ⇒ 按车缓存（切 Tab 回来不重拉），跟「驾驶画像 / 常驻点」同一个套路。
    LaunchedEffect(api, settings.carId) {
        if (api == null) return@LaunchedEffect
        if (store.batteryHealthLoadedFor == settings.carId) return@LaunchedEffect
        runCatching {
            withContext(Dispatchers.IO) { api.battery(settings.carId) }
        }.onSuccess { store.updateBatteryHealth(it, settings.carId) }
        // ⚠️ 取不到**不报错**：服务器挂掉不是车的问题 ⇒ 车况页不该弹红条；
        //    这张卡不出现即可（宁可不说，也不说半句）。
        //    ⚠️ 失败时**不写** loadedFor ⇒ 下次进页面会重试（可重试）。
    }
    val drives = store.drives
    val drivesLoaded = store.drivesLoaded
    // ⚠️ v0.9.0：能耗模型改从 store 取（App 级 + **已落盘**），
    // 不用页面里的 `remember(drives) { ConsumptionModel.from(drives) }` ——
    // 那样服务器挂掉时模型为 null，续航会退化成「官方标称」（乐观 50%）。
    val consumption = store.consumption
    // ⚠️ **v0.119.0**：服务端算的「真实可达续航」结论（null = 还没取到 / 取不到）。
    val serverRange = store.serverRange
    // ⚠️ **v0.123.0**：服务端的保养 / 轮胎结论（null = 还没取到 / 取不到）。
    val serverMaintenance = store.serverMaintenance
    val recentAscent = store.recentAscentM
    val fallbackSpeed = store.drives.firstOrNull()?.avg_speed_kph?.toDouble()

    // ⚠️ 修正：地图展开时按返回键原本会直接退出 App（没有 BackHandler）。
    BackHandler(enabled = showMap) { showMap = false }
    BackHandler(enabled = showBatteryDetail) { showBatteryDetail = false }

    suspend fun load(auxForce: Boolean = false) {
        // 单飞：自动 15 秒循环与手动刷新不叠加发重复请求（弱网下超时可能较长）。
        if (store.loading) return
        val gen = store.generation
        val carId = settings.carId
        store.beginLoad()
        try {
        if (api == null) {
            if (store.isCurrent(gen, carId)) store.fail(
                if (settings.configured) "服务器地址或令牌无效，请到「设置」页检查"
                else "尚未配置服务器，请到「设置」页填写地址与令牌"
            )
            return
        }
        // ⚠️ **v0.158.0**：用 `statusWithRaw` ⇒ **原始 JSON** 一路带到落盘
        //（否则服务端给了、客户端还没声明的字段在写盘时就丢了）。
        val statusResult = runCatching { withContext(Dispatchers.IO) { api.statusWithRaw(carId) } }
        statusResult
            .onSuccess {
                if (store.isCurrent(gen, carId)) {
                    store.update(it.value, it.raw)
                    // ⚠️ 2026-12-27：新 /status 到手后按需补拉辅助数据（行驶中不重拉，停车后才补一次）
                    scope.launch { store.loadAux(api, carId, it.value, force = auxForce) }
                }
            }
            .onFailure { e ->
                if (!store.isCurrent(gen, carId)) return@onFailure
                // ⚠️ v0.9.0：保留**分级**，界面才能给出不同的反应
                // （令牌问题 → 跳设置；网络问题 → 重试）。
                // 注意这里**不清空** store.status —— 服务器挂掉时用户还能看到上次已知。
                store.fail(
                    e as? com.teslamate.app.UserFacingException
                        ?: com.teslamate.app.UserFacingException(e.message ?: "出错了")
                )
            }
        // /status 都失败了 ⇒ 后续 range / 保养打的是同一个不可达服务器。
        // 立刻结束本轮（而不是继续串行等超时）：离线态要马上成立、「重试」要可用。
        if (statusResult.isFailure) return

        // ⚠️ **v0.119.0**：服务端算的「真实可达续航」结论。
        //
        // ⚠️ 与 status **一起**刷：结论依赖**当次**的电量 / 标定续航 / 车外温度 / 车速
        // ⇒ 必须跟着 15 秒刷新走，否则行驶中换档（市区 ↔ 高速）时主角数字不跟着变。
        // 服务端把「模型」缓存住（5 分钟）⇒ 这条请求很便宜。
        if (!store.isCurrent(gen, carId)) return
        runCatching { withContext(Dispatchers.IO) { api.rangeEstimate(carId) } }
            .onSuccess { if (store.isCurrent(gen, carId)) store.updateServerRange(it) }
            // ⚠️ 取不到**不报错**：界面要退回本地模型兜底，
            //    而不是弹一条「续航算不出来」（服务器挂掉时那不是车的问题）。
            .onFailure { /* 保留旧值 / 用本地模型兜底 */ }

        // ⚠️ **v0.123.0**：服务端的保养 / 轮胎结论（基准与判定都在服务端）。
        //
        // ⚠️ 与 status 一起刷：结论依赖**当次**的车端里程表
        // ⇒ 必须跟着 15 秒刷新走，否则里程一变提醒就不跟着变。
        // ⚠️ **v0.123.0：服务端的保养 / 轮胎结论 ＋ 一次性基准迁移。**
        //
        // ⚠️ 与 status 一起刷：结论依赖**当次**的车端里程表
        // ⇒ 必须跟着 15 秒刷新走，否则里程一变提醒就不跟着变。
        //
        // ⚠️ **迁移**：升级前基准只存在手机本地 ⇒ 服务端一开始是空的
        // ⇒ 若不迁移，用户**不手动去设置页点一次保存**，飞书就一直问不出来
        // （这一轮的目标就落空了）。
        // ⇒ 服务端**还没配置**、而本机**有**基准 ⇒ 把本机那份推上去。
        //    推成功之后服务端 configured=true ⇒ **不会重复推**（幂等）。
        val mreport = runCatching {
            withContext(Dispatchers.IO) { api.maintenance(carId) }
        }.getOrNull()
        if (mreport != null && store.isCurrent(gen, carId)) {
            store.updateServerMaintenance(mreport)
            if (!mreport.configured) {
                val b = settings.currentBaselines
                if (b.serviceOdoKm > 0 || b.tireOdoKm > 0) {
                    val synced = runCatching {
                        withContext(Dispatchers.IO) {
                            api.saveMaintenanceBaseline(
                                carId = carId,
                                serviceOdoKm = b.serviceOdoKm,
                                serviceIntervalKm = b.serviceIntervalKm,
                                tireOdoKm = b.tireOdoKm,
                                tireIntervalKm = b.tireIntervalKm,
                            )
                        }
                    }.getOrNull()
                    if (synced != null && store.isCurrent(gen, carId)) store.updateServerMaintenance(synced)
                    // ⚠️ 推失败**不报错**：本机那份还在（App 照旧用本地兜底显示），
                    // 下次刷新会再试 ⇒ 静默失败不该变成一条红条。
                }
            }
        }
        // ⚠️ 取不到**不报错**：退回本地兜底（服务器挂掉时保养提醒不该整块消失）。
        } finally {
            store.endLoad()
        }
    }

    fun refresh() {
        scope.launch {
            refreshing = true
            load(auxForce = true)
            refreshing = false
            // ⚠️ **v0.156.0**：原来这里还有 `controlRefresh++`（v0.74.0：车况页刷新要刷新
            // 屏幕上的一切，包括车控清单）—— 车控独立成页后，那件事归「车控」页管了。
        }
    }

    // 15 秒自动刷新，但必须跟随界面生命周期：
    // 原写法 `while (isActive)` 在 Activity onStop 时并不会被取消（Compose 树仍存活），
    // 于是 App 一旦退到后台就继续每 15 秒打一次 API，白耗电白耗流量。
    // repeatOnLifecycle(STARTED) 保证：前台跑、后台停、回来再跑，且首次进入立刻刷一次。
    val lifecycleOwner = LocalLifecycleOwner.current
    LaunchedEffect(lifecycleOwner, settings) {
        lifecycleOwner.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (isActive) {
                load()
                delay(15_000)
            }
        }
    }


    if (showBatteryDetail) {
        BatteryDetailScreen(
            settings = settings,
            onBack = { showBatteryDetail = false },
            modifier = modifier,
        )
        return
    }

    Column(modifier) {
        TopAppBar(
            title = { ScreenTitle("车况") },
            // ⚠️ v0.7.1：顶部栏原来用 M3 默认容器色（深色下是一块不透明 #1C1C1E），
            // 底部导航栏却是真毛玻璃 —— 同一个 App 里两套材质语言。
            // 现在顶部栏透明，与底部玻璃统一为「内容在上、材质在下」的一套语言。
            colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent),
            actions = {
                // ⚠️ v0.16.0：顶栏车切换芯片（仅多车时出现）
                CarChip(
                    cars = cars,
                    currentId = settings.carId,
                    onSelect = onCarChange,
                )
                Spacer(Modifier.width(4.dp))
                // ⚠️ v0.157.0：设置在**顶栏**（和刷新并排）⇒ 底栏只剩 4 项，不挤了。
                SettingsIconButton(onClick = onOpenSettingsRoot)
            },
        )
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = { refresh() },
            modifier = Modifier.fillMaxSize(),
        ) {
            Column(
                Modifier
                    .fillMaxSize()
                    .verticalScroll(rememberScrollState())
                    .padding(
                        start = 16.dp,
                        end = 16.dp,
                        top = 16.dp,
                        // ⚠️ v0.256.0（反馈 #322）：原来是 `16.dp + navBarBottom()` ——
                        // Scaffold 的 `padding` 已经含底栏高度（外层 AnimatedContent 已
                        // `.padding(padding)`）⇒ 再留一次导航栏高度 = 底部白多一截。
                        bottom = 16.dp,
                    ),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                error?.let { err ->
                    // ⚠️ v0.9.0：错误横幅**带出口**。
                    //   令牌问题 → 「前往设置」（直达第 4 个 Tab）
                    //   其它     → 「重试」（不用干等 15 秒自动轮询）
                    // 而「这台车还没数据」是**正常状态**，不该用红条报错 ——
                    // 走一个中性的引导块。
                    //
                    // ⚠️ v0.14.0：抽成公共的 [ApiErrorBanner]，
                    // 四个页面共用同一套分级逻辑（原来只有这一页有出口）。
                    ApiErrorBanner(
                        err,
                        onOpenSettings = onOpenSettings,
                        onRetry = { refresh() },
                    )
                }

                val st = status
                when {
                    st == null && showSnapshotSkeleton(snapshotState) ->
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            SkeletonBox(Modifier.fillMaxWidth().height(180.dp))
                            SkeletonBox(Modifier.fillMaxWidth().height(96.dp))
                            SkeletonBox(Modifier.fillMaxWidth().height(96.dp))
                        }

                    st == null -> hintEmptySnapshot(error?.kind)?.let { hint ->
                        NoticeBanner(hint)
                    }

                    else -> {
                        // ── 页首：一行状态 ＋ ⓘ（久未上报与陈旧项统一收在这里）──
                        val snapshotAt = store.cachedAt ?: if (error != null) store.lastSuccessAt else null
                        val snapshotAgo = snapshotAt?.relTime()
                        val staleHours = st.data_age_hours
                        val topNote = buildString {
                            val days = staleHours / 24
                            if (st.data_stale == true) {
                                if (days >= 1) {
                                    append("车已经 $days 天没上报数据了 —— 停着不动时属正常。")
                                    append("若你人在外地，也可能是网络不通。\n")
                                } else {
                                    append("车已经 $staleHours 小时没上报数据了 —— 停着不动时属正常。\n")
                                }
                            } else if (st.data_warn == true) {
                                append("车 $staleHours 小时没上报数据了 —— 停着不动时属正常。\n")
                            }
                            val staleItems = buildList {
                                if (st.locked_stale == true) add("锁车")
                                if (st.open_windows_stale == true || st.open_doors_stale == true) add("车窗车门")
                                if (st.sentry_stale == true) add("哨兵")
                            }
                            if (staleItems.isNotEmpty()) {
                                append("上次已知：${staleItems.joinToString("、")}。\n")
                            }
                            lastReadNote(
                                label = "车内温度",
                                current = st.inside_temp,
                                last = st.inside_temp_last,
                                atText = st.inside_temp_at?.fmtDate(),
                            )?.let { append(it + "\n") }
                            lastReadNote(
                                label = "车外温度",
                                current = st.outside_temp,
                                last = st.outside_temp_last,
                                atText = st.outside_temp_at?.fmtDate(),
                            )?.let { append(it + "\n") }
                            odometerParts(st.odometer, st.odometer_vehicle, st.odometer_note)
                                .second.takeIf { it.isNotBlank() }?.let { append("里程表$it") }
                        }.trim()
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            TopStatusLine(
                                st = st,
                                cachedAgo = snapshotAgo,
                                note = topNote,
                            )
                            updatePendingHeadline(st.update_pending == true, st.software_update_version)?.let { line ->
                                TextWithNote(
                                    text = line,
                                    note = updatePendingNote(st.car_version, st.software_update_version),
                                    a11yLabel = "软件更新怎么安装",
                                )
                            }
                        }

                        // 保养 / 换胎提醒（只有需要行动时才挂横幅）
                        val reminders = remember(st.odometer, st.odometer_vehicle, settings, serverMaintenance) {
                            // ⚠️ **v0.123.0：判定与文案都在服务端**（ADR #38 / #41）——
                            // 服务端有结论就用它（飞书与 App 必然同一个数、同一句话）；
                            // 取不到才退回本地兜底。
                            //
                            // ⚠️ v0.21.0：**优先用车端里程表** ——
                            // 车主填的保养基准是他**仪表盘上看到的数**（车端），
                            // TeslaMate 那份带采样噪声，不能当基准。
                            //
                            // ⚠️ **v0.75.0 的教训仍然成立**：那份带采样噪声
                            // （实测单日跨度可达 1,143 公里）⇒ 拿它当基准会报出
                            // 「保养超期一大截」——**误报的方向最危险**（让人以为车立刻要保养，白花钱）。
                            //
                            // ⚠️ **v0.127.0 订正**：当年写的「偏 38,422 公里」是**单位错误**
                            // （官方那个字段是**英里**，被当成了公里）⇒ 两者其实是同一个数。
                            // 理由从「偏了三万多公里」换成了「带噪声」。
                            //
                            // ⇒ **车端读不到就不报**（宁可不报，也不误报）。
                            // 车醒着时 Fleet API 会给出仪表里程表，提醒照常出现。
                            resolveMaintenanceItems(
                                server = serverMaintenance,
                                vehicleOdometerKm = st.odometer_vehicle,
                                settings = settings,
                            )
                        }
                        reminders.firstOrNull { it.needsAction }?.let { r ->
                            NoticeBanner(
                                r.bannerText(st.odometer),
                                onClick = onOpenMaintenance,
                            )
                        }

                        // 缓存 / 离线横幅（服务器连不上时仍要诚实说明）
                        noteSnapshotBanner(snapshotState, snapshotAgo ?: "—")?.let { text ->
                            NoticeBanner(text)
                        }

                        // 运维类横幅（授权过期 / 云端连不上）仍然置顶；
                        // 「锁车状态是旧值」已并入页首的「上次已知」＋ ⓘ，不再重复整条横幅。
                        val notice = remember(
                            st.locked,
                            st.locked_at,
                            st.fleet_error,
                            st.fleet_last_ok,
                            st.fleet_state,
                        ) {
                            fleetNotice(
                                locked = st.locked,
                                lockedAt = st.locked_at,
                                fleetError = st.fleet_error,
                                fleetLastOk = st.fleet_last_ok,
                                fleetState = st.fleet_state,
                            )
                        }
                        notice?.takeUnless { it.headline == "锁车状态是旧值" }?.let {
                            FleetNoticeBanner(it)
                        }

                        val fontScale = LocalDensity.current.fontScale
                        val rangeModel = buildRangeModel(
                            resolveRangeFacts(
                                serverRange = serverRange,
                                st = st,
                                consumption = consumption,
                                recentAscent = recentAscent,
                                fallbackSpeedKph = fallbackSpeed,
                            )
                        )
                        val lowBattery = resolveLowBattery(
                            soc = st.battery_level,
                            charging = st.chargingNow(),
                            serverLow = st.low_battery,
                            serverSevere = st.low_battery_severe,
                        )

                        // ── 主角卡：电量环 ＋ 续航 ＋ 保底；口径细节收进 ⓘ ──
                        var heroNoteOpen by remember { mutableStateOf(false) }
                        val heroAccents = LocalAccentColors.current
                        val heroCaveat = rangeModel.tempCaveat != null
                        SectionCard {
                            BoxWithConstraints(Modifier.fillMaxWidth()) {
                                val arrangement = heroArrangement(
                                    contentDp = maxWidth.value,
                                    ringDp = socRingDiameterDp(SOC_RING_MIN_DP, fontScale),
                                    heroText = rangeHeroValue(rangeModel),
                                    heroLabel = rangeHeroLabel(rangeModel),
                                    fontScale = fontScale,
                                )
                                when (arrangement) {
                                    HeroArrangement.STACKED -> Column(
                                        Modifier
                                            .fillMaxWidth()
                                            .padding(vertical = 4.dp),
                                        horizontalAlignment = Alignment.CenterHorizontally,
                                    ) {
                                        heroBlockOrder().forEach { block ->
                                            when (block) {
                                                HeroBlock.RING -> {
                                                    SocRing(
                                                        st.battery_level,
                                                        charging = st.chargingNow(),
                                                        lowBattery = lowBattery,
                                                        baseSizeDp = SOC_RING_MIN_DP,
                                                    )
                                                    Spacer(Modifier.height(10.dp))
                                                }
                                                HeroBlock.HERO -> RangeHero(
                                                    rangeModel,
                                                    Modifier.fillMaxWidth(),
                                                    approximate = heroCaveat,
                                                )
                                                HeroBlock.CONCLUSIONS -> Unit
                                            }
                                        }
                                    }
                                    HeroArrangement.SIDE_BY_SIDE -> Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(vertical = 4.dp),
                                    ) {
                                        SocRing(
                                            st.battery_level,
                                            charging = st.chargingNow(),
                                            lowBattery = lowBattery,
                                            baseSizeDp = SOC_RING_MIN_DP,
                                        )
                                        Spacer(Modifier.width(HERO_RING_GAP_DP.dp))
                                        RangeHero(
                                            rangeModel,
                                            Modifier.weight(1f),
                                            approximate = heroCaveat,
                                        )
                                    }
                                }
                            }
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                if (rangeModel.floorKm != null && rangeModel.trueRange != null) {
                                    RangeFloorLine(rangeModel, Modifier.weight(1f))
                                } else {
                                    Spacer(Modifier.weight(1f))
                                }
                                InfoBadge(
                                    expanded = heroNoteOpen,
                                    onToggle = { heroNoteOpen = !heroNoteOpen },
                                    tint = if (heroCaveat) heroAccents.warnAmberText else null,
                                    a11yLabel = "续航口径与估算方法",
                                )
                            }
                            AnimatedVisibility(
                                visible = heroNoteOpen,
                                enter = fadeIn(Motion.FadeIn) + expandVertically(Motion.ExpandSize),
                                exit = fadeOut(tween(Motion.ExpandFadeOut)) + shrinkVertically(Motion.ExpandSize),
                            ) {
                                RangeConclusions(rangeModel)
                            }
                            st.charge_status?.let { cs -> ChargeStateLine(cs) }
                        }

                        // ── 异常 / 进行中的状态卡（平时不出现）──
                        TelemetrySection(st.telemetry)
                        st.chargeStallInfo()?.let { stall ->
                            ChargeStallCard(stall, st.active_charge)
                        } ?: st.active_charge?.let { ChargeNowCard(it) }
                        st.charge_outcome?.takeIf { it.worthShowing() }?.let { ChargeOutcomeCard(it) }
                        st.active_drive?.let { DriveNowCard(it, st) }

                        // ── 当下车况：一张白卡 + 0.5dp 十字线 ──
                        val tpms = remember(st) { tpmsSummary(st) }
                        val hasLoc = (st.map_lat ?: st.lat) != null && (st.map_lng ?: st.lng) != null
                        val climateText = when (st.is_climate_on) {
                            true -> "开启"
                            false -> "关闭"
                            null -> "未知"
                        }
                        val batteryData = store.batteryHealth?.let { batteryHealthCardData(it) }
                        val accents = LocalAccentColors.current
                        SectionCard {
                            Column(Modifier.fillMaxWidth()) {
                                Row(Modifier.height(IntrinsicSize.Min)) {
                                    HomeTile(
                                        label = "位置",
                                        value = if (hasLoc) locationShortPlace(st) else "暂无位置数据",
                                        modifier = Modifier.weight(1f),
                                        onClick = if (hasLoc) ({ showMap = !showMap }) else null,
                                    )
                                    Box(
                                        Modifier
                                            .width(0.5.dp)
                                            .fillMaxHeight()
                                            .background(MaterialTheme.colorScheme.outlineVariant),
                                    )
                                    HomeTile(
                                        label = "空调",
                                        value = climateText,
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                Box(
                                    Modifier
                                        .fillMaxWidth()
                                        .height(0.5.dp)
                                        .background(MaterialTheme.colorScheme.outlineVariant),
                                )
                                Row(Modifier.height(IntrinsicSize.Min)) {
                                    HomeTile(
                                        label = "胎压",
                                        value = tpms?.tileValue?.removePrefix("胎压") ?: "暂无数据",
                                        accent = when {
                                            tpms?.alerting == true -> MaterialTheme.colorScheme.error
                                            tpms?.warning == true -> accents.warnAmber
                                            else -> null
                                        },
                                        modifier = Modifier.weight(1f),
                                        onClick = if (tpms != null) ({ showTpms = !showTpms }) else null,
                                    )
                                    Box(
                                        Modifier
                                            .width(0.5.dp)
                                            .fillMaxHeight()
                                            .background(MaterialTheme.colorScheme.outlineVariant),
                                    )
                                    HomeTile(
                                        label = "电池健康",
                                        value = batteryData?.healthPercent?.let { "${it.fmt(1)}%" }
                                            ?: batteryData?.capacityKwh?.let { "${it.fmt(1)} 度" }
                                            ?: "—",
                                        modifier = Modifier.weight(1f),
                                        onClick = if (batteryData != null) ({ showBatteryDetail = true }) else null,
                                    )
                                }
                            }
                        }
                        // 座舱闷热（服务端结论，只有闷热才出现）
                        st.cabin_heat?.let { ch ->
                            if (ch.hot) {
                                Text(
                                    ch.text,
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.error,
                                )
                            }
                        }
                        // 位置操作胶囊与地图（点开位置格才出现）
                        AnimatedVisibility(
                            visible = showMap && hasLoc,
                            enter = fadeIn(Motion.FadeIn) + expandVertically(Motion.ExpandSize),
                            exit = fadeOut(tween(Motion.ExpandFadeOut)) + shrinkVertically(Motion.ExpandSize),
                        ) {
                            Column {
                                LocationDetails(st, settings, snackbarHostState)
                            }
                        }
                        if (tpms != null && (tpms.alerting || tpms.warning || showTpms)) {
                            TpmsDetailCard(tpms)
                        }

                        // ── 最近动态：最近一次行程 / 最近一次充电（v0.256.0 · 反馈 #322）──
                        //
                        // ⚠️ 数据都是**已经在手上的服务端字段**（行程来自 loadAux 的 drives,
                        //    充电来自 /status 的 charge_outcome）⇒ 不新增请求、不新增判定。
                        // ⚠️ charge_outcome 若正被 [ChargeOutcomeCard] 展示（24 小时内且值得说），
                        //    这里不再重复一行；正在充电时由 [ChargeNowCard] 管，也不重复。
                        val lastDrive = drives.firstOrNull()
                        val lastCharge = st.charge_outcome?.takeIf {
                            !it.worthShowing() && st.active_charge == null
                        }
                        if (lastDrive != null || lastCharge != null) {
                            SectionCard(title = "最近动态") {
                                lastDrive?.let { d ->
                                    RecentRow(
                                        title = "最近行程",
                                        sub = listOfNotNull(
                                            d.start_date.fmtShort(),
                                            d.duration_min?.let { "$it${NBSP}分钟" },
                                        ).joinToString(" · "),
                                        value = d.distance_km?.let { "${it.fmt(1)}${NBSP}公里" } ?: "—",
                                        valueSub = d.wh_per_km?.let { "${it.fmt(0)}${NBSP}Wh/km" },
                                        onClick = onOpenRecords,
                                    )
                                }
                                if (lastDrive != null && lastCharge != null) {
                                    Box(
                                        Modifier
                                            .fillMaxWidth()
                                            .height(0.5.dp)
                                            .background(MaterialTheme.colorScheme.outlineVariant),
                                    )
                                }
                                lastCharge?.let { c ->
                                    RecentRow(
                                        title = "最近充电",
                                        sub = listOfNotNull(
                                            c.ended_at.fmtShort(),
                                            c.duration_min?.let { "$it${NBSP}分钟" },
                                        ).joinToString(" · "),
                                        value = c.energy_added_kwh?.let { "${it.fmt(1)}${NBSP}kWh" } ?: "—",
                                        valueSub = c.end_soc?.let { "充到 $it%" },
                                        onClick = onOpenRecords,
                                    )
                                }
                            }
                        }
                        // ── 最近 30 天（v0.256.0 · 反馈 #322）：复用「记录」页那张卡 ──
                        // ⚠️ 同一份服务端口径（`/stats?period=month` 的 summary），
                        //    不另算一套数。
                        RecentSummaryCard(settings = settings, fallback = {})

                        if (reminders.isNotEmpty()) {
                            MaintenanceCard(
                                reminders = reminders,
                                carName = cars.firstOrNull { it.id == settings.carId }?.name,
                                onOpenSettings = onOpenMaintenance,
                            )
                        }

                        // ── 页脚：里程表（轻量一行，点按进记录页）──
                        val odoNum = odometerParts(
                            st.odometer,
                            st.odometer_vehicle,
                            st.odometer_note,
                        ).first
                        Text(
                            odoNum,
                            style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier
                                .fillMaxWidth()
                                .pressable(onClick = onOpenRecords)
                                .padding(vertical = 8.dp),
                        )

                    }
                }
            }
        }
    }
}

/**
 * 续航**主角**（电量环右侧窄栏里只有它）。
 *
 * ⚠️ **v0.95.0**：这一块原来叫 `RangeBlock`，它同时渲染主角**和**结论区 ——
 * 于是结论区被挤进电量环右侧的**窄栏**（真机实测约 171dp），
 * 而结论行需要约 152dp、加上 ⓘ 徽标那一行的 20dp ⇒ **放不下** ⇒
 * 贪心折行把「88 条实测」劈成「88 条实」+「测」（真机实测）。
 *
 * 现在窄栏只负责**主角**（一屏一焦点），结论区由 [RangeConclusions] 整宽渲染。
 */
@Composable
private fun RangeHero(model: RangeModel, modifier: Modifier = Modifier, approximate: Boolean = false) {
    Column(modifier) {
        BigStat(
            rangeHeroValue(model),
            "公里",
            hero = true,
            prefix = if (approximate) "约" else null,
        )
    }
}

/**
 * 续航**结论区**：区间 / 保底 / 「怎么算的」折叠入口。
 *
 * ⚠️ **v0.95.0（本轮手术点）**：它原来渲染在电量环右侧的**窄栏**里
 * （真机实测约 171dp），而结论行「约 191 ~ 249 公里 · 88 条实测」需要约 152dp，
 * 加上 ⓘ 徽标那一行的 20dp ⇒ **放不下** ⇒ 贪心折行把「88 条实测」劈成
 * 「88 条实」+「测」（v0.92.0 真机实测记下，v0.93.0 / v0.94.0 顺延到本轮修掉）。
 *
 * ## 为什么不能靠「改文案」救
 *
 * CJK 允许在**任意两个汉字之间**断行 ⇒ 只要结论行和 ⓘ 徽标还在同一个窄栏里，
 * 它就随时可能被劈开；而且窄栏宽度**随机型与字号变化**（360dp 屏更窄、
 * 放大字号更窄）⇒ 任何「刚好放得下」的写法都是**运气**，不是结构。
 *
 * ⇒ 唯一的结构性解法：**结论区整宽渲染**（与 v0.94.0 的里程表同一手法）。
 *
 * ## 窄栏的职责只有一个：主角
 *
 * 主角 + 3 行灰字挤在 171dp 里 = v0.86.0 抱怨过的「同权重的灰字墙」。
 * 整宽之后这三行各自**一行就够**（区间 ≈152dp、保底 ≈240dp，整宽 361dp 放得下）
 * ⇒ 视觉行数从 5 行降到 3 行。
 *
 * ⚠️ 这个函数**故意不接 modifier** —— 结构上就不可能再把结论区塞回窄栏。
 */
@Composable
private fun RangeFloorLine(model: RangeModel, modifier: Modifier = Modifier) {
    if (model.floorKm != null && model.trueRange != null) {
        Text(
            "留 20% 保底还能开 ${model.floorKm.fmt(0)} 公里" +
                (model.floorBand?.let { (lo, hi) -> "（约 $lo ~ $hi 公里）" } ?: ""),
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.SemiBold,
            color = MaterialTheme.colorScheme.onSurface,
            modifier = modifier,
        )
    }
}

@Composable
private fun RangeConclusions(
    model: RangeModel,
    /**
     * ⚠️ **v0.148.0**：口径警告是否**提到结论区最前**（紧跟主角数字）。
     *
     * - 竖排（大字号）时**必须** true：数字在首屏而口径掉到折线以下
     *   ⇒ 用户看到的是**没有口径的数字**（假安全）；
     * - 并排（正常字号）时保持 false ⇒ **100% 版面一个字不动**。
     */
    leadWithCaveat: Boolean = false,
) {
    Column(Modifier.fillMaxWidth()) {
        // ⚠️ **v0.148.0**：大字号（竖排）时**口径先说** —— 它限定的是上面那个数字；
        // 掉到折线以下 ⇒ 等于「给了一个没有口径的数字」（假安全）。
        if (leadWithCaveat) {
            RangeTempCaveat(model)
        }
        // ⚠️ **v0.86.0（真机复核 · 第二次迭代）**：**恢复 v0.43.0 的「区间紧跟主角」**。
        //
        // 第一版把「保底结论」提到区间前面（想强调「我能到哪」），
        // 但那**违反了 v0.43.0 的防误读约束**：区间是**主角 217 的**区间，
        // 排在保底行下面 ⇒ 读者会把「约 192 ~ 251 公里」读成 **167 公里**的区间，
        // 而 192 > 167 ⇒ 看起来像 App 自相矛盾。
        //
        // ⇒ **顺序不动**（主角 → 区间 → 保底），要减的是**行数**不是**顺序**。
        //
        // ⚠️ 现在这一块一共 **3 行**小字（原 5 行）：
        //   ①「约 192 ~ 251 公里 · 88 条实测」= 主角的区间 + 来源自曝（**1 行**）
        //   ②「留 20% 保底还能开 167 公里（约 148 ~ 193 公里）」= 保底结论（**1 行**，自带区间）
        //   ③「怎么算的 ⌄」= 入口
        if (model.trueRange != null) {
            // ⚠️ **v0.86.0（真机复核 · 用户原话「小字太多」）**：主角下面原来有 **4~5 行**小字
            // （区间 / 保底 / 来源 / 怎么算的）⇒ 视觉上是一堵**同权重的灰字墙**。
            //
            // 现在：**「区间」与「来源」并成一行**（日期区间已折进 ⓘ），
            // 整个区从 **5 行 → 3 行**。
            //
            // ⚠️ 这两样**都不能删** ——
            //    区间是 v0.65.0（车主点名要「一眼看得见」）、
            //    来源是 v0.26.0（新手分不清「实测」与「标称」）——
            //    但它们可以**并成一行**，**数据一点没丢**。
            model.band?.let { (txt, note) ->
                rangeConclusionText(txt, model.scopeLine)?.let { conclusion ->
                    // ⚠️ **v0.114.0**：判定要用**生效**的字号
                    //（`labelMedium` 的字号 × 系统字体倍率）⇒ 宽度预算才是真的。
                    val fontSizeSp = MaterialTheme.typography.labelMedium.fontSize.value *
                        LocalDensity.current.fontScale
                    if (rangeConclusionNeedsSplit(conclusion, fontSizeSp)) {
                        // 放不下 ⇒ **拆成完整短语各占一行**（ADR #42）：
                        // 每块独立成 Text 节点 ⇒ 独立段落 ⇒ **没有内部断点**
                        // ⇒ 「88 条实测」永远不会被劈成「88 条实」+「测」。
                        TextWithNote(
                            text = conclusion.parts[0],
                            note = listOfNotNull(note, model.scopeNote).joinToString("；"),
                            a11yLabel = "续航区间与实测样本的说明",
                        )
                        Text(
                            conclusion.parts[1],
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    } else {
                        TextWithNote(
                            text = conclusion.joined,
                            note = listOfNotNull(note, model.scopeNote).joinToString("；"),
                            a11yLabel = "续航区间与实测样本的说明",
                        )
                    }
                }
            }
        }
        // v0.254.0：保底行由主角卡表头常驻（RangeFloorLine）⇒ 这里不再重复。
        // ⚠️ **v0.26.0（第 17 轮新手车主 P0-2）：来源与温度可信度常驻显示。**
        // ⚠️ v0.86.0：「来源」已并进上面的区间脚注 ⇒ 这里只在**没有区间**时单独出现。
        if (model.scopeLine != null && model.band == null) {
            if (model.scopeNote != null) {
                // ⚠️ **v0.65.0（第 32 轮「减啰嗦」）**：温度口径折进 ⓘ，
                // 「N 条实测」这半句仍然常驻（来源自曝是 v0.26.0 P0-2 的硬要求）。
                TextWithNote(
                    text = model.scopeLine,
                    note = model.scopeNote,
                    style = MaterialTheme.typography.labelSmall,
                    a11yLabel = "续航实测样本的说明",
                )
            } else {
                Text(
                    model.scopeLine,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        // ⚠️ v0.148.0：并排（正常字号）时口径留在**末尾**（100% 版面一个字不动）；
        // 竖排时它已经在结论区**最前**了（见函数头的 `leadWithCaveat`）。
        if (!leadWithCaveat) {
            RangeTempCaveat(model)
        }
        Spacer(Modifier.height(4.dp))
        CollapsibleSection("怎么算的") {
            Text(
                model.explainText.ifBlank { "暂无足够数据估算" },
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/**
 * 续航的**口径警告**（琥珀色一行，如「未按气温修正 · 可能偏乐观」）。
 *
 * ⚠️ **v0.148.0（本轮手术点）**：它原来只在结论区**末尾**内联渲染
 * ⇒ 竖排（200% 字号）时，主角数字还在首屏、**这条口径却掉到折线以下**
 * ⇒ 用户看到的是**没有口径的数字**（假安全）。
 *
 * ⇒ 抽成独立节点：两个分支各调一次，**文案仍然只有一处**。
 */
@Composable
private fun RangeTempCaveat(model: RangeModel) {
    val accents = LocalAccentColors.current
    model.tempCaveat?.let {
        Text(
            it,
            style = MaterialTheme.typography.labelSmall,
            color = accents.warnAmberText,
        )
    }
}

/**
 * 锁车状态标签。
 *
 * 三态，且**不靠颜色单独表达**（WCAG 1.4.1）：
 * - `true`  → 锁形图标 + 「已上锁」+ 中性灰
 * - `false` → 开锁图标 + 「未上锁」+ 琥珀（图标和文字同时变化，色觉障碍用户也读得出）
 * - `null`  → 问号图标 + 「锁车状态未知」+ 中性灰
 *
 * ⚠️ 未知**绝不能显示成「已上锁」或「未上锁」** —— 那是在编造一个安全相关的状态。
 * 未取到数据就说没取到。
 *
 * ⚠️ v0.8.5 三处修正（效率型车主复核）：
 *
 * 1. **`null` 不再退回「在线/休眠/离线」胶囊**。
 *    车主原话：「锁是我第一诉求，null 就该直说『锁：未知』」。
 *    之前把 null 悄悄换成状态胶囊，等于**把「没取到」伪装成「没这功能」**。
 *    现在三态都显式呈现。
 * 2. **锁车状态带自己的时间戳**。
 *    右边那个「更新于 3 分钟前」是 **TeslaMate 车端上报**的时间，
 *    锁车来自 **Fleet API 自己的 `locked_at`** —— 两个数据源、两个时钟。
 *    并排放会让人以为锁车也是 3 分钟前的。所以锁车后面跟**它自己**的时间。
 *    ⚠️ **v0.92.0**：这条**取消了** —— 整行现在**只留一个时间戳**
 *    （见 [TopStatusLine]），v0.8.5 要避开的「两个时间戳并排被当成同一个」
 *    这个冲突**已经不存在**了 ⇒ 再挂一个只会重新制造「已上锁 11 小时前」
 *    （读成「锁车发生在 11 小时前」）这种歧义。
 * 3. **删掉「· 离线」后缀**。车停着不动时 TeslaMate 天天报 offline（这是常态，
 *    不是异常），挂着它只会让人以为锁车状态有问题。
 *
 * ⚠️ **v0.92.0**：四种「未知」里的分隔符从「·」改成「，」——
 * 这一行上「·」是**词条之间**的分隔符，句子内部再用「·」会分不清层级
 * （「锁车状态 · 授权已失效 · 车窗车门已关」）。
 */
@Composable
// ⚠️ **v0.170.0**：`Icons.Filled.HelpOutline` 在 material-icons-extended 1.7.6 里
// **没有** AutoMirrored 变体（废弃提示指向的那个符号**不存在**）⇒ 只能继续用它。
@Suppress("DEPRECATION")
private fun LockStateChip(locked: Boolean?, stale: Boolean? = null, fleetState: String? = null, showStalePrefix: Boolean = true) {
    val accents = LocalAccentColors.current
    val icon: androidx.compose.ui.graphics.vector.ImageVector
    val text: String
    val tint: androidx.compose.ui.graphics.Color
    // ⚠️ v0.22.0（自托管运维评审 P1-4）：**「未知」拆成四种**。
    //
    // 「没取到」其实是四种完全不同的情况，不分开就会误导：
    //   disabled     这台服务器**没配 Fleet 凭据** → 永远不会有值（不是故障）
    //   asleep       车在休眠 → **正常状态**，等它醒来就更新（不是故障）
    //   unauthorized 授权失效 → 一次性 token 过期，**不会自愈**，要人工重新授权
    //   unreachable  云端故障 → 会自愈（退避重试中）
    //
    // 原来一律说「锁车状态未知」—— 车主读到「未知」会焦虑
    // （原话：「到底锁没锁？？能锁吗？」），
    // 而现在能直接告诉他**这是哪一种**，以及**要不要动手**。
    when {
        // ⚠️ **v0.193.0（用户反馈 #226）**：**陈旧的值不能说成现在的状态**。
        //
        // stale=true ⇒ 这个值是「车断线前的最后已知值」⇒ 车可能早就锁好了
        // ⇒ 印成「未上锁」（还带琥珀色告警）＝ **一个安全相关的假事实**。
        // ⇒ 改成「上次已知：…」+ 中性色 ⇒ 不当现状、也不当告警。
        // ⚠️ **v0.205.0**：这三个分支的措辞**只有一份**（[lockedPhrase]）
        // ⇒ 车况页与车控页说**同一句话**（以前两页各写各的 ⇒ 同一事实两个说法）。
        locked != null -> {
            icon = if (locked) Icons.Filled.Lock else Icons.Filled.LockOpen
            text = lockedPhrase(locked, stale == true && showStalePrefix) ?: ""
            // ⚠️ 陈旧的值**不当现状、也不当告警**（v0.193.0 的规矩）；
            //   当前状态是「未锁」⇒ 琥珀（提醒该锁上）。
            tint = if (stale == true) {
                MaterialTheme.colorScheme.onSurfaceVariant
            } else if (locked) {
                MaterialTheme.colorScheme.onSurfaceVariant
            } else {
                accents.warnAmber
            }
        }
        fleetState == "disabled" -> {
            icon = Icons.Filled.HelpOutline
            text = "锁车状态，未接入"
            tint = MaterialTheme.colorScheme.onSurfaceVariant
        }
        fleetState == "asleep" -> {
            icon = Icons.Filled.HelpOutline
            text = "车在休眠，锁车状态等它醒来才更新"
            tint = MaterialTheme.colorScheme.onSurfaceVariant
        }
        fleetState == "unauthorized" -> {
            icon = Icons.Filled.ErrorOutline
            text = "锁车状态，授权已失效"
            tint = accents.danger
        }
        fleetState == "unreachable" -> {
            icon = Icons.Filled.ErrorOutline
            text = "锁车状态，暂时连不上"
            tint = accents.warnAmber
        }
        else -> {
            icon = Icons.Filled.HelpOutline
            text = "锁车状态未知"
            tint = MaterialTheme.colorScheme.onSurfaceVariant
        }
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Icon(
            icon,
            contentDescription = null,
            tint = tint,
            // ⚠️ v0.13.0：15dp → 18dp。
            // 「锁车状态未知」那行的 HelpOutline 是个**细线圆圈**，
            // 15dp 下画出来只有 ~10dp，和 App 内其他 18~20dp 的实心图标不同类，
            // 看起来像一个小小的问号噪点。
            modifier = Modifier.size(18.dp),
        )
        Spacer(Modifier.width(5.dp))
        Text(
            text,
            style = MaterialTheme.typography.labelMedium,
            color = tint,
        )
    }
}

/**
 * 页首状态区 —— **一行**。
 *
 * ⚠️ **v0.92.0**。
 *
 * ## 原来是什么
 *
 * 页首原本是**两行**（外加一行固件更新）：
 *
 *   ① `🔒 已上锁 11 小时前`                      `车况 · 11 小时前`
 *   ② `车窗 全关 · 车门 全关 · 哨兵 未开启 · 11 小时前`
 *
 * 三个问题：
 *
 * 1. **同一个「11 小时前」出现了三次** —— 车主原话（v0.9.0）：
 *    「两个时间戳挨着，我以为是同一个」。
 * 2. **第二行报的三项全是「没事」** ——「全关」「未开启」不是事件，
 *    却和「已上锁」挤在同一个视觉层级里。
 * 3. **「已上锁 11 小时前」有歧义** —— 读成「锁车发生在 11 小时前」。
 *
 * ## 现在是什么
 *
 * * **一行**：锁车 + 窗门结论 + 哨兵结论 + **一个**时间戳。
 * * **只报值得报的**（详见 [topStatusFacts]）。
 * * **时间戳只留一个**，取这行上**最旧**那份数据的时刻 ——
 *   宁可显得更旧，不可显得更新。
 *
 * ## 「已关」这句话只在真知道时才能说
 *
 * 车窗 / 车门各是三态（`null`=没读到 / `[]`=全关 / 列表=开着这些）。
 * **两扇都读到且都关着**才说「车窗车门已关」；
 * 只读到一项就说那**一项**（「车窗已关」）；
 * 「没读到」的那项**不声称已关** —— 沉默可以，冒充不行。
 */
@Composable
@OptIn(ExperimentalLayoutApi::class)
private fun TopStatusLine(
    st: CarStatus,
    cachedAgo: String?,
    note: String? = null,
) {
    // ⚠️ **时间诚实**：这行上**最旧**的那份数据有多旧？
    //
    // 只取 `locked_at`（锁车结论的时刻）与 `vehicle_safety_at`
    // （车窗 / 车门 / 哨兵三项里最旧的那个）—— 这行上就这两类数据。
    //
    // ⚠️ **不取 `updated_at`**：那是「整页车况」的新鲜度，不在这一行上；
    // 混进来会让一句**新鲜**的话旁边挂一个很旧的时间
    // （车醒着、锁车是新的，但车况整体很旧 ⇒ 平白显得这条状态很旧）。
    val lineAge = remember(st.locked_at, st.vehicle_safety_at) {
        listOfNotNull(st.locked_at, st.vehicle_safety_at).minOrNull()
    }

    val facts = remember(
        st.open_windows, st.open_windows_source,
        st.open_doors, st.doors_source,
        st.sentry_state, st.sentry_text,
    ) {
        topStatusFacts(st)
    }

    // ⚠️ **v0.9.0**：显示的这份数据如果是**落盘缓存**里的，必须说清楚
    // 「这是上次读到的」—— 一个会撒谎的缓存比没有缓存更糟。
    val timeText = when {
        cachedAgo != null -> "上次读到 · $cachedAgo"
        lineAge != null -> lineAge.relTime()
        else -> null
    }

    // ⚠️ **顶对齐**：左边的词条多到要换行时，时间戳要跟**第一行**齐 ——
    // 居中的话它会浮在两行中间，两行都对不齐（实测看着像飘着的）。
    var noteOpen by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.Top) {
            FlowRow(
                modifier = Modifier.weight(1f),
                horizontalArrangement = Arrangement.spacedBy(7.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    LockStateChip(
                        st.locked,
                        st.locked_stale,
                        st.fleet_state,
                        showStalePrefix = false,
                    )
                    if (facts.isNotEmpty()) {
                        Spacer(Modifier.width(6.dp))
                        Text(
                            "·",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                facts.forEachIndexed { idx, f ->
                    StatusFactRow(
                        text = f.text,
                        tone = f.tone,
                        withSeparator = idx < facts.size - 1,
                    )
                }
            }
            val rightText = timeText.orEmpty()
            if (rightText.isNotBlank()) {
                Spacer(Modifier.width(10.dp))
                Text(
                    rightText,
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (!note.isNullOrBlank()) {
                Spacer(Modifier.width(2.dp))
                InfoBadge(
                    expanded = noteOpen,
                    onToggle = { noteOpen = !noteOpen },
                    a11yLabel = "上次已知与数据新鲜度的说明",
                )
            }
        }
        if (!note.isNullOrBlank()) {
            NoteBody(text = note, visible = noteOpen)
        }
    }
}

/**
 * 页首状态区的一个**词条**（文案 + 语气）。
 *
 * ⚠️ 分隔符「·」**后置**且**属于这一条** ——
 * 换行时它跟着上一条走，不会让第二行开头凭空多一个点。
 */
@Composable
private fun StatusFactRow(text: String, tone: SafetyTone, withSeparator: Boolean) {
    val accents = LocalAccentColors.current
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text,
            style = MaterialTheme.typography.labelMedium,
            color = when (tone) {
                SafetyTone.WARN -> accents.warnAmber
                SafetyTone.DANGER -> accents.danger
                else -> MaterialTheme.colorScheme.onSurfaceVariant
            },
        )
        if (withSeparator) {
            Spacer(Modifier.width(6.dp))
            Text(
                "·",
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/**
 * 页首状态区要说的**安全结论**。
 *
 * ⚠️ **v0.92.0**：只报值得报的。
 *
 * - **开着** ⇒ 点名（琥珀）—— 这是要动手的事。
 * - **都没开** ⇒ 才说一句「已关」，而且**只在真知道全关时**。
 * - **哨兵**：只有「警报触发」（红）与「在守护」才出现；
 *   待命 / 静默 / 未开启 / 不支持 / 不知道 **一律不出现** ——
 *   常态不是事件，报了就是噪音。
 *
 * ⚠️ 哨兵的中文**只从服务端拿**（`sentry_text`），
 * App 不自己翻译状态词 —— 两边各写一份，迟早漂移。
 */
private fun topStatusFacts(st: CarStatus): List<StatusFact> {
    val facts = mutableListOf<StatusFact>()
    val win = openState(st.open_windows, st.open_windows_source)
    val door = openState(st.open_doors, st.doors_source)

    // ⚠️ **v0.194.0**：**陈旧的车窗结论不当现状** ——
    // 车离线时遥测给的是「断线前的最后已知值」⇒ 用户后来关了窗，
    // 而我们还拿着旧的「开着」当事实 ⇒ 印成琥珀色告警 = 一个**假的安全提示**。
    // ⇒ 改成「上次已知：…」+ 中性色（与锁车 v0.193.0 同一套说法）。
    val winStale = st.open_windows_stale == true
    if (win == OpenState.OPEN) {
        val text = openPhrase(st.open_windows!!, "扇", "窗")
        facts += StatusFact(
            text,
            if (winStale) SafetyTone.NORMAL else SafetyTone.WARN,
        )
    }
    // ⚠️ **v0.195.0**：**陈旧的车门结论不当现状**（与车窗 / 锁车同一族规矩）。
    val doorStale = st.open_doors_stale == true
    if (door == OpenState.OPEN) {
        val text = openPhrase(st.open_doors!!, "个", "门")
        facts += StatusFact(
            text,
            if (doorStale) SafetyTone.NORMAL else SafetyTone.WARN,
        )
    }
    // ⚠️ 哨兵：只看**归一化状态词**（服务端给的），不猜。
    // ⚠️ **v0.195.0**：**陈旧的哨兵结论不当现状**（与锁车 / 车窗 / 车门同一族规矩）。
    //
    // ⚠️ 「警报触发」即使陈旧**也要报**（它发生过 ⇒ 用户该知道）⇒ 只是标明是旧值。
    val sentryStale = st.sentry_stale == true
    val sentryPrefix = ""
    when (st.sentry_state) {
        "panic" -> facts += StatusFact(
            sentryPrefix + "哨兵" + st.sentry_text.ifBlank { "警报触发" },
            SafetyTone.DANGER,
        )
    }
    return facts
}

/**
 * 页首状态区里的一句结论（文案 + 语气）。
 */
private class StatusFact(val text: String, val tone: SafetyTone)

/**
 * 状态的语气 —— 决定颜色。
 */
private enum class SafetyTone { NORMAL, WARN, DANGER }

/**
 * 窗 / 门 的三态。
 */
private enum class OpenState { UNKNOWN, CLOSED, OPEN }

/**
 * 「开着没」的三态判定 —— **服务端给什么就是什么**，App 不自己猜。
 *
 * - 来源为空 / 值为 null ⇒ **没读到**（不是「都关着」）
 * - 空数组 ⇒ **确定全关**
 * - 有内容 ⇒ 开着这些
 */
private fun openState(open: List<String>?, source: String): OpenState = when {
    source.isBlank() -> OpenState.UNKNOWN
    open == null -> OpenState.UNKNOWN
    open.isEmpty() -> OpenState.CLOSED
    else -> OpenState.OPEN
}

/**
 * 点名开着的那几个 —— 「左前窗开着」比「车窗有开着的」有用得多
 * （你要关的就是它）。
 *
 * ⚠️ **v0.92.0**：模板里的 `$noun` **必须带花括号** ——
 * Kotlin 的标识符**允许 CJK 字符**，「开」「着」都能进标识符，
 * 所以 `$noun开着` 会被解析成一个叫「noun开着」的标识符 ⇒ 编译报错。
 */
private fun openPhrase(names: List<String>, unit: String, noun: String): String =
    if (names.size == 1) "${names[0]}开着" else "${names.size} $unit${noun}开着"

/** 位置格要显示的短地名（地址第一段）。 */
private fun locationShortPlace(st: CarStatus): String {
    val fullPlace = st.location_name ?: "未命名地点"
    return fullPlace
        .substringBefore('，')
        .substringBefore(',')
        .trim()
        .ifBlank { fullPlace }
}

/**
 * 首页 2×2 状态格里的一个格子：小标签 + 一个核心值 + 可选副行。
 */
@Composable
private fun HomeTile(
    label: String,
    value: String,
    modifier: Modifier = Modifier,
    accent: Color? = null,
    onClick: (() -> Unit)? = null,
) {
    val clickable = if (onClick != null) {
        Modifier.pressable(onClick = onClick, scaleDown = 0.98f)
    } else {
        Modifier
    }
    Column(
        modifier
            .then(clickable)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Text(
            label,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Text(
            value,
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.SemiBold,
            color = accent ?: MaterialTheme.colorScheme.onSurface,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * 「最近动态」里的一行：左边是什么 + 什么时候，右边是多少 + 次要口径。
 *
 * ⚠️ v0.256.0（反馈 #322）：首页补回「近期行程 / 充电」这两项高频信息。
 * 数值全是服务端原文（/drives、/status 的 charge_outcome），客户端只排版；
 * 点按进「记录」页。
 */
@Composable
private fun RecentRow(
    title: String,
    sub: String,
    value: String,
    valueSub: String?,
    onClick: () -> Unit,
) {
    Row(
        Modifier
            .fillMaxWidth()
            .pressable(onClick = onClick, scaleDown = 0.98f)
            .padding(vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                title,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.SemiBold,
                color = MaterialTheme.colorScheme.onSurface,
            )
            if (sub.isNotBlank()) {
                Text(
                    sub,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        Spacer(Modifier.width(8.dp))
        Column(
            horizontalAlignment = Alignment.End,
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                value,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
                color = MaterialTheme.colorScheme.onSurface,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!valueSub.isNullOrBlank()) {
                Text(
                    valueSub,
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

/** 主角卡里的一行电池状态结论（可读时保留，读不到时由页首「上次已知」说明）。 */
@Composable
private fun ChargeStateLine(cs: com.teslamate.app.ChargeStatus) {
    val d = batteryStateCardData(cs) ?: return
    if (!d.available && !d.stale) return
    Text(
        if (d.stale) "上次已知：" + d.conclusion else d.conclusion,
        style = MaterialTheme.typography.labelMedium,
        color = if (d.stale) {
            MaterialTheme.colorScheme.onSurfaceVariant
        } else {
            MaterialTheme.colorScheme.onSurface
        },
    )
    if (d.available && d.detail != null) {
        Text(
            d.detail,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/**
 * 位置操作区：导航 / 复制坐标 / 复制地点 ＋ 地图。
 * 默认收起；点开首页「位置」格后才出现（首屏不再常驻三个胶囊）。
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LocationDetails(
    st: CarStatus,
    settings: AppSettings,
    snackbarHostState: SnackbarHostState? = null,
) {
    val lat = st.map_lat ?: st.lat
    val lng = st.map_lng ?: st.lng
    if (lat == null || lng == null) return
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var inlineMsg by remember { mutableStateOf<String?>(null) }
    var inlineBad by remember { mutableStateOf(false) }
    fun announce(text: String, bad: Boolean = false, retry: (() -> Unit)? = null) {
        val host = snackbarHostState
        if (host == null) {
            inlineMsg = text
            inlineBad = bad
            return
        }
        inlineMsg = null
        scope.launch {
            val r = host.showSnackbar(
                message = text,
                actionLabel = if (bad && retry != null) "重试" else null,
                duration = if (bad) SnackbarDuration.Indefinite else SnackbarDuration.Short,
            )
            if (r == SnackbarResult.ActionPerformed && retry != null) retry()
        }
    }
    val shortPlace = locationShortPlace(st)
    val coordText = coordinateTextToCopy(st.lat, st.lng, st.map_lat, st.map_lng)
    val placeText = placeTextToCopy(st.location_name)
    val amapTarget = amapPoint(st.lat, st.lng, st.map_lat, st.map_lng)
    val geoTarget = geoPoint(st.lat, st.lng, st.map_lat, st.map_lng)
    val amapUri = amapTarget?.let { amapNavigationUri(it, shortPlace) }
    val geoUri = geoTarget?.let(::geoNavigationUri)
    fun startNavigation() {
        if (amapUri == null || geoUri == null) return
        if (!launchCarNavigation(ctx, amapUri, geoUri)) {
            announce("没有可用的地图应用", true) { startNavigation() }
        }
    }
    fun copyText(label: String, text: String, okMsg: String, failMsg: String) {
        if (copyLocationText(ctx, label, text)) {
            announce(okMsg)
        } else {
            announce(failMsg, true) { copyText(label, text, okMsg, failMsg) }
        }
    }
    SectionCard(title = "位置与操作") {
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (amapUri != null && geoUri != null) {
                LocationActionChip("导航到车", primary = true, onClick = { startNavigation() })
            }
            if (coordText != null) {
                LocationActionChip("复制坐标", onClick = {
                    copyText("车辆坐标", coordText, "已复制坐标", "复制坐标失败")
                })
            }
            if (placeText != null) {
                LocationActionChip("复制地点", onClick = {
                    copyText("车辆地点", placeText, "已复制地点", "复制地点失败")
                })
            }
        }
        if (snackbarHostState == null) {
            inlineMsg?.let { msg ->
                Text(
                    msg,
                    style = MaterialTheme.typography.labelSmall,
                    color = if (inlineBad) MaterialTheme.colorScheme.error
                    else MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        TrackMap(
            points = listOf(GeoPt(lat, lng)),
            drawLine = false,
            pointTitle = "车辆位置：$shortPlace",
            settings = settings,
            modifier = Modifier
                .fillMaxWidth()
                .height(220.dp),
        )
    }
}

@Composable
private fun LocationActionChip(
    label: String,
    onClick: () -> Unit,
    primary: Boolean = false,
) {
    val container = if (primary) MaterialTheme.colorScheme.primary
    else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.55f)
    val content = if (primary) MaterialTheme.colorScheme.onPrimary
    else MaterialTheme.colorScheme.onSurface
    Surface(
        shape = RoundedCornerShape(22.dp),
        color = container,
        modifier = Modifier
            .height(44.dp)
            .semantics { contentDescription = label }
            .pressable(onClick = onClick, scaleDown = 0.96f),
    ) {
        Box(
            Modifier.padding(horizontal = 14.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(label, style = MaterialTheme.typography.labelMedium, color = content, maxLines = 1)
        }
    }
}

private class TpmsSummary(
    val fl: Double?,
    val fr: Double?,
    val rl: Double?,
    val rr: Double?,
    val reading: TpmsReadingUi,
    val alerting: Boolean,
    val warning: Boolean,
    val alertText: String,
    val warnText: String,
    val rangeLabel: String,
    val rangeHint: String,
) {
    val tileValue: String
        get() = when {
            alerting -> "胎压异常"
            warning -> "接近阈值"
            else -> "胎压正常"
        }

    val tileSub: String
        get() = when {
            alerting -> alertText
            warning -> warnText
            else -> rangeLabel
        }
}

/** 胎压读数摘要（纯逻辑，读不到返回 null）。 */
private fun tpmsSummary(st: CarStatus): TpmsSummary? {
    val fl = st.tpms_live_fl ?: st.tpms_fl
    val fr = st.tpms_live_fr ?: st.tpms_fr
    val rl = st.tpms_live_rl ?: st.tpms_rl
    val rr = st.tpms_live_rr ?: st.tpms_rr
    if (fl == null && fr == null && rl == null && rr == null) return null
    val alertWheels = (st.tpms_live_alert_wheels + st.tpms_alert_wheels).toSet()
    val warnWheels = st.tpms_live_warn_wheels.toSet()
    val reading = TpmsReadingUi(
        fl, fr, rl, rr, st.tpms_min_bar, st.tpms_max_bar,
        alertWheels = alertWheels,
        warnWheels = warnWheels,
    )
    val wheels = listOf("左前" to fl, "右前" to fr, "左后" to rl, "右后" to rr)
    val badWheels = wheels.filter { (label, v) -> reading.isAlerting(v, label) }
    val nearWheels = wheels.filter { (label, v) -> reading.isNear(v, label) }
    val alerting = badWheels.isNotEmpty()
    val warning = !alerting && nearWheels.isNotEmpty()
    val alertText = st.tpms_live_alert_detail.takeIf { it.isNotBlank() }
        ?: st.tpms_alert_detail.takeIf { it.isNotBlank() }
        ?: badWheels.joinToString("  ") { (label, v) -> "$label ${v.fmt(2)} bar" }
    val warnText = nearWheels.joinToString("  ") { (label, v) -> "$label ${v.fmt(2)} bar" }
    val measured = wheels.mapNotNull { (_, v) -> v }
    val loS = measured.minOrNull()?.fmt(2).orEmpty()
    val hiS = measured.maxOrNull()?.fmt(2).orEmpty()
    val rangeText = if (loS == hiS) "$loS bar" else "$loS–$hiS bar"
    val rangeLabel = when {
        measured.size == 4 -> "四轮 $rangeText"
        else -> "仅测到 ${measured.size} 轮 · $rangeText"
    }
    val rangeHint = "冷胎标准 ${st.tpms_min_bar}–${st.tpms_max_bar} bar · 超出这个范围需要检查"
    return TpmsSummary(
        fl, fr, rl, rr, reading, alerting, warning, alertText, warnText, rangeLabel, rangeHint,
    )
}

/** 胎压展开区：异常时带结论与四轮读数，正常时只给明细与阈值。 */
@Composable
private fun TpmsDetailCard(t: TpmsSummary) {
    val accents = LocalAccentColors.current
    val title = when {
        t.alerting -> "轮胎胎压 · 建议检查"
        t.warning -> "轮胎胎压 · 接近阈值"
        else -> "轮胎胎压"
    }
    SectionCard(title = title) {
        if (t.alerting || t.warning) {
            val noticeColor = if (t.alerting) MaterialTheme.colorScheme.error else accents.warnAmber
            val noticeText = if (t.alerting) t.alertText else t.warnText
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    Icons.Filled.WarningAmber,
                    contentDescription = null,
                    tint = noticeColor,
                    modifier = Modifier.size(16.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    noticeText,
                    fontSize = 20.sp,
                    fontWeight = FontWeight.Bold,
                    color = noticeColor,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Text(
                t.rangeLabel,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        TpmsDetailGrid(t.fl, t.fr, t.rl, t.rr, t.reading)
        Text(
            t.rangeHint,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/**
 * 四轮读数（**两列**排布：左轮一列、右轮一列 —— 与俯视图的左右一致，
 * 不用读者再把「左前」对到图上的左上角）。
 */
@Composable
private fun TpmsDetailGrid(
    fl: Double?,
    fr: Double?,
    rl: Double?,
    rr: Double?,
    reading: TpmsReadingUi,
) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            TpmsValue("左前", fl, reading.isAlerting(fl, "左前"))
            TpmsValue("左后", rl, reading.isAlerting(rl, "左后"))
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            TpmsValue("右前", fr, reading.isAlerting(fr, "右前"))
            TpmsValue("右后", rr, reading.isAlerting(rr, "右后"))
        }
    }
}

/**
 * 保养与轮胎卡片。
 *
 * ⚠️ v0.9.0（新手车主复核）：「上次保养是什么时候 / 什么时候该换胎」——
 * 之前全项目 0 命中，是车主清单里的第一条。
 *
 * 放在页面**末尾**（胎压卡下面）而不是顶部：
 * 它是**参考信息**而不是「现在要动手」的信息 ——
 * 真的要动手时，顶部会另挂一条横幅（见 StatusScreen）。
 */
@Composable
private fun MaintenanceCard(
    reminders: List<MaintenanceReminder>,
    /** ⚠️ v0.16.0：当前车名（基准是按车隔离的，得说清是哪台车）。 */
    carName: String?,
    /** ⚠️ v0.16.0：点这行去「设置」页改基准。 */
    onOpenSettings: () -> Unit,
) {
    val accents = LocalAccentColors.current
    val ctx = LocalContext.current
    SectionCard(title = "保养与轮胎") {
        reminders.forEach { r ->
            val color = when {
                r.overdue -> MaterialTheme.colorScheme.error
                r.dueSoon -> accents.warnAmber
                else -> MaterialTheme.colorScheme.onSurface
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (r.overdue) {
                    Icon(
                        Icons.Filled.WarningAmber,
                        // ⚠️ **v0.47.0（第 28 轮 a11y P1-1）**：`null` ——
                        // 文字（`r.describe()` = 「已超期 2455 公里」）已经说了同一件事，
                        // 图标再念一遍就是**重复朗读**；
                        // 而且这一行**不是** clickable、也没开 mergeDescendants ⇒
                        // 图标 / 标签 / 描述是**三个独立焦点停靠点**，
                        // 线性滑动会听到「已超期」→「保养」→「已超期 2455 公里」。
                        // 状态由文字承担（WCAG 1.3.1 已满足），图标退化为纯装饰。
                        contentDescription = null,
                        tint = color,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(Modifier.width(6.dp))
                }
                Text(
                    r.label,
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    // ⚠️ **v0.47.0（第 28 轮 a11y P1-2）**：**不要固定宽** ——
                    // 「保养」两个汉字在 fs=2.0 时是 52dp > 44dp
                    // ⇒ Compose 在汉字间断行，折成「保」/「养」两行，整行高度突变。
                    // 临界 fontScale = 44 / (2 × 13) = **1.69**。
                    // 同文件 `TpmsValue` 早就为同一个理由改成了 `widthIn(min = 34.dp)`，
                    // 这里照抄那个写法。
                    modifier = Modifier.widthIn(min = 44.dp),
                )
                Text(
                    r.describe(),
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = color,
                )
            }
        }
        // ⚠️ v0.16.0（车队运营评审 P0-3 + IA 评审 P1-3）：
        // **整行可点**，并说清是哪台车的基准。
        //
        // 原来这是一行纯文字 —— 用户看不出它可点，
        // 而且多车之后「基准」是**按车隔离**的，不说是哪台车就会张冠李戴。
        Row(
            Modifier
                .fillMaxWidth()
                .clickable {
                    Haptics.selection(ctx)
                    onOpenSettings()
                }
                .padding(vertical = 8.dp),
            // ⚠️ **v0.30.0（第 19 轮 HIG 评审 P1-5）：触控目标补到 24dp 以上。**
            // 原来 `padding(vertical = 4.dp)` → 命中区 = 行高 15dp + 8dp = **23dp**，
            // 差 1dp 不达 WCAG 2.5.8 的 24dp。现在 15 + 16 = **31dp**。
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                // ⚠️ **v0.121.0（本轮手术点）**：文案由 maintenanceBaselineLabel 唯一给出 ——
                // 去掉「· 点这里修改」这个**教学语**（可点性由右边的箭头图标承担）
                // 与「（车名）」的括号 ⇒ 这一行只剩**事实**。
                maintenanceBaselineLabel(carName),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                // ⚠️ **不许把右边的箭头挤出屏幕**：车名再长也不许溢出
                // （宽度预算见 ui/Maintenance.kt 的 BASELINE_ROW_TEXT_DP）。
                modifier = Modifier.weight(1f),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.width(3.dp))
            Icon(
                Icons.AutoMirrored.Filled.KeyboardArrowRight,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(14.dp),
            )
        }
    }
}

@Composable
private fun TpmsValue(label: String, value: Double?, alert: Boolean) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            label,
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            // ⚠️ v0.9.0：用 widthIn 而不是固定 width ——
            // 固定 34dp 在 fontScale 2.0 下会把「左前」挤成竖排（「左」/「前」两行）。
            // 四个标签都是两个字，宽度自然一致，数值列照样对齐。
            modifier = Modifier.widthIn(min = 34.dp),
        )
        // ⚠️ v0.9.0：宽度改成自适应后，标签与数值之间必须自己留间距
        // （原来靠 34dp 的固定宽度顺带提供了间隔）。
        Spacer(Modifier.width(10.dp))
        Text(
            value?.let { "${it.fmt(2)} bar" } ?: "—",
            style = MaterialTheme.typography.bodyMedium,
            fontWeight = FontWeight.SemiBold,
            color = if (alert) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
        )
        if (alert) {
            Spacer(Modifier.width(4.dp))
            // ⚠️ v0.7.1：emoji ⚠ → 矢量图标。emoji 在 Android 是彩色字形，
            // 与矢量图标混排时基线和字重都对不齐，TalkBack 朗读也不稳定。
            Icon(
                Icons.Filled.WarningAmber,
                contentDescription = "异常",
                tint = MaterialTheme.colorScheme.error,
                modifier = Modifier.size(14.dp),
            )
        }
    }
}

@Composable
private fun TpmsCell(label: String, value: Double?, alert: Boolean, modifier: Modifier = Modifier) {
    Surface(
        shape = RoundedCornerShape(14.dp),
        color = if (alert) MaterialTheme.colorScheme.errorContainer
        else MaterialTheme.colorScheme.surfaceContainer,
        modifier = modifier,
    ) {
        Row(
            Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                label,
                style = MaterialTheme.typography.labelMedium,
                color = if (alert) MaterialTheme.colorScheme.onErrorContainer
                else MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.weight(1f))
            Text(
                value?.let { "${it.fmt(2)} bar" } ?: "—",
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                color = if (alert) MaterialTheme.colorScheme.onErrorContainer
                else MaterialTheme.colorScheme.onSurface,
            )
        }
    }
}

/**
 * ⚠️ **v0.78.0：上次充电的结局卡**。
 *
 * ## 为什么只在「有话可说」的时候出现
 *
 * 充到上限（`complete`）是**常态**，说一声等于没说话 ——
 * 按「装饰宁删勿留」，那种情况下整张卡**不出现**。
 *
 * 只有下面三种「用户需要知道」的情况才出现：
 * - `ended_early` 没到上限就结束了（多半是拔枪走了）
 * - `interrupted` 停了但枪还插着（桩可能有问题）
 * - `no_power` 桩没供电
 *
 * ## 为什么过了 24 小时就不出现
 *
 * 「上次充电没充满」三天后是**噪音**（信息过时，还让人困惑）。
 * 它的价值窗口就是「刚充完、还没开远」。
 */
@Composable
private fun ChargeOutcomeCard(oc: com.teslamate.app.ChargeOutcome) {
    val accents = LocalAccentColors.current
    Surface(
        // 同 ChargeNowCard：状态卡与其余卡片同材质，只用顶部色条区分状态。
        // ⚠️ 这里用**琥珀**而不是充电绿 —— 充电绿只表示「正在充电」，
        //    这张卡说的恰恰是「**没在充**」。
        color = accents.cardSurface,
        shape = RoundedCornerShape(20.dp),
        modifier = Modifier.fillMaxWidth().cardDepth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp))
                    .background(accents.warnAmber)
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    Icons.Filled.Bolt,
                    contentDescription = null,
                    tint = accents.warnAmberText,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    "上次充电",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.weight(1f))
                Text(
                    oc.ended_at.relTime(),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            // ⚠️ 结论词是**服务端给的**（`verdict`）—— App 不自己写，
            //    否则三处各写一份、迟早漂移（通知 / Hermes / App 口径必须一致）。
            Text(
                oc.verdict.ifBlank { oc.detail },
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.Bold,
                color = accents.warnAmberText,
            )
            // ⚠️ **v0.118.0**：这一行原来**三格并排**（充到 / 当时上限 / 充入），
            // 每格文字区只有 **64dp**（卡片内容区 296dp ÷ 3 − 内边距 28dp）
            // ⇒ 而「充入」的值是**度数**（「12.9 度」= 63.07dp /「100.0 度」= **73.61dp**）
            // ⇒ 一次充得多（≥ 100 度）就**放不下** ⇒ 整行塌成三行单列
            // ⇒ 那张卡比预期高 3 倍（与「充电中」那一行同源 ⇒ ADR #45 的模式）。
            //
            // ⇒ 现在：「充到」与「当时上限」（有则）并排一行（每格 **115dp**）
            //   ＋「充入」独占一行整宽（**268dp**）
            // ⇒ 100% 与 200% 都放得下（充入在 200% 下要 147.22dp ≤ 268dp）
            // ⇒ **卡片高度不再随数据跳**（充入 12.9 度还是 100.0 度都是两行）。
            val outcomeTiles = mutableListOf(
                "充到" to (oc.end_soc?.let { "$it%" } ?: "—"),
            )
            // ⚠️ **v0.79.0**：这里读的是**那场会话当时**的上限
            //    （`session_limit_soc`），**不是**现在的上限（`limit_soc`）。
            //
            // 拿现在的上限跟那次的结束电量并排显示，等于在暗示
            // 「当时差了多少」—— 而我们并不知道「当时的上限是多少」
            // （上限会变，方向还不确定）。读不到就整格不出现，
            // 按「宁删勿留」：两个有数的格子比三个里有一个是空的更好看。
            oc.session_limit_soc?.let { lim ->
                outcomeTiles += "当时上限" to "$lim%"
            }
            // 「充到」与「当时上限」并排：两个都是百分比（值 ≤ 41dp、标签 ≤ 52dp）
            // ⇒ 115dp 绰绰有余 ⇒ 这一行**永远**并排（200% 下标签要 104dp，仍放得下）。
            InfoTileRow(outcomeTiles, gapDp = 10.dp)
            Spacer(Modifier.height(8.dp))
            // ⚠️ **v0.118.0**：「充入」**独占一行整宽** —— 它是这一行最宽的一格（度数）
            // ⇒ 整宽（268dp）才装得下「100.0 度」⇒ 数字永远不会被折行/裁切。
            InfoTileRow(listOf("充入" to infoTileKwhValue(oc.energy_added_kwh)))
        }
    }
}

/**
 * ⚠️ **v0.78.0 / v0.79.0**：这次充电结局**值不值得占一格屏幕**。
 *
 * - `complete`（充到上限了）与 `tapered`（充到上限附近）是**常态** ⇒ 不出现
 * - `ended_early` / `interrupted` / `no_power` ⇒ 要说（有问题或需要留意）⇒ 出现
 * - `unknown`（结束方式判断不了）⇒ **只要有事实就出现** ——
 *   用户至少该知道「上次充到多少、充了多少度」，
 *   只是「怎么结束的」还说不准。v0.79.0：v0.78.0 这里直接不显示，
 *   等于把一堆已知事实一起藏起来了。
 * - 且只在这场充电结束后的 24 小时内出现（更早 = 过期信息 = 噪音）
 */
private fun com.teslamate.app.ChargeOutcome.worthShowing(): Boolean {
    val interesting = when (outcome) {
        "ended_early", "interrupted", "no_power" -> true
        "unknown" -> end_soc != null || energy_added_kwh != null || duration_min != null
        else -> false
    }
    if (!interesting) return false
    val ended = ended_at ?: return false
    val hours = java.time.Duration.between(ended, java.time.Instant.now()).toHours()
    return hours < 24
}

/**
 * ⚠️ **v0.79.0：故障码（Fleet Telemetry）**。
 *
 * ## 故障码只有一条路能拿到
 *
 * `vehicle_data` 端点里**没有**故障码（`BMS_*` / `DI_*` / `VCFRONT_*` / `CP_*`）——
 * 只有 Fleet Telemetry（车主动把数据推给我们）才有。
 *
 * ## 三种状态，只有两种会出现在屏幕上
 *
 * - **有正在持续的故障码** ⇒ 显示故障码卡（红色）
 * - **遥测正常、确实没有故障** ⇒ **不显示**（装饰宁删勿留）
 * - **遥测从来没接上 / 读不到** ⇒ 显示一张安静的提示卡（琥珀，不是红）
 *
 * ⚠️ 第三种**绝不能**渲染成第二种 —— 那是**假安全**：
 * 用户以为车没事，真出事时根本不会去看。
 *
 * ## 措辞
 *
 * 码的含义由**服务端**给（`summary`），App 一个字都不多编 ——
 * 没收录的码服务端会明说「含义未收录」，并让车机 Service Mode 去查。
 */
@Composable
private fun TelemetrySection(tel: TelemetryStatus?) {
    if (tel == null) return
    val active = tel.alerts.filter { it.active }
    when {
        // 有正在持续的故障码 ⇒ 说清楚有几个、是哪几个
        active.isNotEmpty() -> TelemetryAlertCard(tel, active)
        // ⚠️ 遥测没接上 / 读不到 ⇒ **明说没数据**，不能装作「一切正常」
        !tel.ever_connected || tel.error.isNotBlank() -> TelemetryNoDataNotice(tel)
        else -> Unit
    }
}

/**
 * ⚠️ **v0.79.0：故障码卡**（有正在持续的故障码时才出现）。
 *
 * ⚠️ 只列**仍在持续**的 —— 已经结束的故障码是历史，
 *    常驻在车况页只是噪音（要看历史走 `teslamate_alerts` 工具）。
 */
@Composable
private fun TelemetryAlertCard(tel: TelemetryStatus, active: List<TelemetryAlert>) {
    val accents = LocalAccentColors.current
    Surface(
        // 与 ChargeNowCard / ChargeOutcomeCard 同材质：
        // 状态卡只靠**顶部一条色条**区分，层级才正确。
        color = accents.cardSurface,
        shape = RoundedCornerShape(20.dp),
        modifier = Modifier.fillMaxWidth().cardDepth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp))
                    .background(accents.danger)
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    Icons.Filled.WarningAmber,
                    contentDescription = null,
                    tint = accents.danger,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    "故障码",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.weight(1f))
                Text(
                    "${active.size} 条在持续",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            active.forEach { a -> TelemetryAlertRow(a) }
            // ⚠️ 服务端只在**有没收录的码**时才给指引；
            //    这里原样转述，不自己补解释。
            if (tel.hint.isNotBlank()) {
                Text(
                    tel.hint,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/** 一条故障码：码本身 + 服务端给的一句话摘要。 */
@Composable
private fun TelemetryAlertRow(a: TelemetryAlert) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(
            a.code,
            style = MaterialTheme.typography.titleSmall,
            fontWeight = FontWeight.Bold,
        )
        Text(
            // ⚠️ `summary` 是服务端算好的三档摘要
            //    （「子系统 · 含义」/「子系统 · 含义未收录」/「未收录的子系统 · 含义未收录」）。
            //    App 不用 meaning/subsystem 自己拼 —— 拼出来必然跟服务端漂移。
            a.summary.ifBlank { a.code },
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

/**
 * ⚠️ **v0.79.0：故障码「暂无数据」提示**。
 *
 * ⚠️ 用**琥珀**而不是红 —— 这不是车的故障，是我们**没拿到数据**。
 *    红是给「车出问题」用的；这里用红会让用户以为车坏了。
 */
@Composable
// ⚠️ **v0.170.0**：`Icons.Filled.HelpOutline` 在 material-icons-extended 1.7.6 里
// **没有** AutoMirrored 变体（废弃提示指向的那个符号**不存在**）⇒ 只能继续用它。
@Suppress("DEPRECATION")
private fun TelemetryNoDataNotice(tel: TelemetryStatus) {
    val accents = LocalAccentColors.current
    Surface(
        color = accents.cardSurface,
        shape = RoundedCornerShape(20.dp),
        modifier = Modifier.fillMaxWidth().cardDepth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp))
                    .background(accents.warnAmber)
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    Icons.Filled.HelpOutline,
                    contentDescription = null,
                    tint = accents.warnAmber,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    "故障码",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
            }
            // ⚠️ **v0.79.0**：两种「拿不到」是**两回事**，分开说 ——
            //    用户需要知道是「还没接上」还是「服务端读挂了」。
            //    两句各自都在啰嗦棘轮的阈值下（视觉宽度 < 44），
            //    所以是两条独立说明，不是「一段长文字」。
            if (tel.error.isNotBlank()) {
                Text(
                    "服务端读取遥测数据出错，故障码暂时拿不到。",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            } else {
                Text(
                    "遥测还没接上，暂时拿不到故障码。",
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun ChargeNowCard(c: ActiveCharge) {
    val accents = LocalAccentColors.current
    Surface(
        // ⚠️ v0.7.1：原来整块用 `tertiaryContainer`（深色下是一整片浅蓝灰 #243039）。
        // 那样一来，里面的 InfoTile（cardInset = #0B0B0D 深色块）就成了
        // **深色块嵌在浅色块里** —— 层级倒置，正好是 v0.7.0 想消灭的那个问题。
        // 现在状态卡与其余卡片同材质（cardSurface），只用**顶部一条状态色**区分，
        // 内嵌块的层级关系就正确了。
        color = accents.cardSurface,
        shape = RoundedCornerShape(20.dp),
        modifier = Modifier.fillMaxWidth().cardDepth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp))
                    .background(accents.chargeGreen)
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                // ⚠️ v0.7.1：emoji ⚡ → 矢量图标（Android 把 emoji 渲染成彩色字形，
                // 与矢量图标混排时基线/字重都对不齐，TalkBack 朗读也不稳定）。
                Icon(
                    Icons.Filled.Bolt,
                    contentDescription = null,
                    tint = accents.chargeGreen,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    // ⚠️ **v0.47.0（第 28 轮 a11y P1-3）**：「 · 」换成「，」——
                    // TTS 会把「点」逐字念出来。
                    "充电中${if (c.fast_charger_present == true) "，直流快充" else ""}",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                Spacer(Modifier.weight(1f))
                Text(
                    "自 ${c.started_at.fmtShort()}",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            // ⚠️ **v0.117.0**：这一行原来**三格并排**（每格文字区只有 **64dp**），
            // 而 `charger_power_kw` 是 **Double** ⇒ 值**恒带小数**（「120.0 kW」）
            // ⇒ 按估算器要 **4.65em × 17sp = 79.05dp** > 64dp
            // ⇒ `infoTileColumns` **永远**判「放不下」⇒ **整行永远塌成三行单列**
            // ⇒ 那张卡比预期高 3 倍（v0.115.0 改列数判定时引进的副作用）。
            //
            // ⇒ 现在：「功率 | 已充入」两格并排（每格 **115dp**）+「当前电量」独占一行整宽
            //   （同 ADR #45 的模式）⇒ 100% 与 200% 都放得下，
            //   而且**版面不再随数据跳**（功率是 120 还是 79.5 都是两格）。
            InfoTileRow(
                listOf(
                    "功率" to infoTileKwValue(c.charger_power_kw),
                    "已充入" to infoTileKwhValue(c.energy_added_kwh),
                ),
                gapDp = 10.dp,
            )
            Spacer(Modifier.height(8.dp))
            InfoTileRow(listOf("当前电量" to "${c.battery_level ?: "—"}%"))
        }
    }
}

@Composable
private fun DriveNowCard(d: com.teslamate.app.ActiveDrive, st: CarStatus) {
    val accents = LocalAccentColors.current
    Surface(
        // 同 ChargeNowCard：状态卡与其余卡片同材质，只用顶部色条区分状态。
        color = accents.cardSurface,
        shape = RoundedCornerShape(20.dp),
        modifier = Modifier.fillMaxWidth().cardDepth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(3.dp)
                    .clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp))
                    .background(accents.energyBlue)
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    Icons.Filled.DirectionsCar,
                    contentDescription = null,
                    tint = accents.energyBlue,
                    modifier = Modifier.size(20.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text("行驶中", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                Spacer(Modifier.weight(1f))
                Text(
                    "自 ${d.started_at.fmtShort()}",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            // ⚠️ **v0.116.0：这一行改成「车速 | 功率」两格并排 + 「电量」另起一行整宽。**
            //
            // **上一轮记错了数**：当时写「42 km/h 真实宽度 ≈ 63.6dp，每格 64dp ⇒ 只剩 0.4dp」
            // —— 那是**手算**（把拉丁字母按 0.55em 算）；App 自己的估算器
            // （`estimateTextWidthDpWithNbsp`）给的是 **4.07em × 17sp = 69.19dp**
            // ⇒ **100% 就已经放不下 64dp** ⇒ 值会被折成「42」/「km/h」（**数与单位分离**，ADR #42）
            // ⇒ 那不是「运气」，是**活的 bug**。
            //
            // 算术：三格并排时每格文字区 = (296 − 2×10) ÷ 3 − 28 = **64dp**；
            // 「42 km/h」= 0.62+0.62+0.30+0.66+0.66+0.55+0.66 = 4.07em × 17sp = **69.19dp**。
            //
            // ⇒ 现在「车速 / 功率」两格并排：每格文字区 = (296 − 10) ÷ 2 − 28 = **115dp**
            // ⇒ 余量 **45.8dp**（结构性放得下）；「电量」另起一行**整宽**（268dp）
            // ⇒ 电量**不是重复信息**：页面下方的续航区虽然也写着电量，
            //   但滚到这张卡时它已经出屏幕了。
            // ⇒ 大字号下两格**自动单列**（`InfoTileRow`）⇒ 200% 也放得下。
            // ⇒ 布局先改、**再上 NBSP**（顺序不能反：布局没改就上 NBSP ⇒ 放不下时整段被裁）。
            InfoTileRow(
                listOf(
                    "车速" to infoTileSpeedValue(st.speed),
                    "功率" to infoTileKwValue(st.power),
                ),
                gapDp = 10.dp,
            )
            Spacer(Modifier.height(8.dp))
            InfoTileRow(listOf("电量" to "${st.battery_level ?: "—"}%"))
        }
    }
}
