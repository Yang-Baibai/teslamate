package com.teslamate.app.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Bolt
import androidx.compose.material.icons.filled.DirectionsCar
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp
import com.teslamate.app.AppSettings
import com.teslamate.app.Charge
import com.teslamate.app.FullChargeRange
import com.teslamate.app.Drive
import com.teslamate.app.firstSegment
import com.teslamate.app.fmtMonth
import com.teslamate.app.minutesFmt
import com.teslamate.app.fmt
import com.teslamate.app.fmtShort
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant

/**
 * 「记录」页 —— 充电与行程**按时间排成一条线**。
 *
 * ## 为什么不再用段控件（充电 | 行程）
 *
 * v0.8.5 把两个 Tab 合并成一页，用段控件切换。IA 复核当时认可这个方向，
 * 但**长途自驾党最反对段控件**，理由是：
 *
 * > 「一次跨零点的长途，行程落在 10 月、充电落在 11 月，
 * > 分成两页就再也看不出'这趟是接着那次充电来的'。
 * > 我要的是一条交替的时间轴：drive → charge → drive → charge。」
 *
 * 他是对的，而且理由不是「个人偏好」，是**数据本身的时间结构**：
 * 充电**永远发生在两次行程之间**。真实的车主故事天然就是交替的：
 *
 * ```
 *   10-31 23:10  开出去
 *   11-01 02:40  到了服务区
 *   11-01 02:55  充上
 *   11-01 03:40  开回来
 * ```
 *
 * 段控件把这条线**剪成两半**：行程在「行程」页、充电在「充电」页，
 * 而「这趟是接着那次充电来的」这个上下文**在界面上根本拼不回来**。
 *
 * 现在：一条**连续的时间轴**，充电与行程交替出现，左侧一根竖线串起来。
 * 跨月也**不断线**（月份标题只是分组，竖线贯穿整列）。
 */
sealed interface RecordItem {
    /** 列表 key */
    val key: String

    /** 发生时刻（用于排序与月份分组） */
    val at: Instant

    data class DriveItem(val drive: Drive) : RecordItem {
        override val key: String = "d-${drive.id}"
        override val at: Instant = drive.start_date
    }

    data class ChargeItem(val charge: Charge) : RecordItem {
        override val key: String = "c-${charge.id}"
        override val at: Instant = charge.start_date
    }
}

/**
 * 把充电与行程合并成一条**按时间倒序**的流水。
 *
 * 充电排在**同一时刻的行程之前**：两者时间戳相同时，
 * 先充电后开车更符合因果（刚充完电就出发）。
 */
fun mergeRecords(drives: List<Drive>, charges: List<Charge>): List<RecordItem> {
    val out = ArrayList<RecordItem>(drives.size + charges.size)
    drives.forEach { out += RecordItem.DriveItem(it) }
    charges.forEach { out += RecordItem.ChargeItem(it) }
    // 同刻时充电在前（先充后开）
    out.sortWith(compareByDescending<RecordItem> { it.at }.thenBy { if (it is RecordItem.ChargeItem) 0 else 1 })
    return out
}

/**
 * 记录页选中项（充电或行程，二选一）。
 *
 * ⚠️ v0.13.0：从 `private` 提到**公开** —— 选中态要提升到 App 级，
 * 这样「点当前 Tab 回到根」（iOS 惯例）才有地方可复位，
 * 而且**切 Tab 时详情页不会凭空消失**。
 */
sealed interface RecordSelection {
    data class Dr(val drive: Drive) : RecordSelection
    data class Ch(val charge: Charge) : RecordSelection

    /**
     * ⚠️ v0.22.0（第 13 轮充电专家 P1-1）：**充电记录列表页**。
     *
     * 之前 App 里**看不到任何充电记录的列表** ——
     * 充电只作为时间轴里的一个节点出现，
     * 而「我一共充过多少次、都在哪充的、这个桩快不快」无处可答。
     *
     * 做成 `RecordSelection` 的一个变体（而不是在记录页里再嵌一层
     * `AnimatedContent`）是刻意的：这样全 App **只有一层**转场动画，
     * 从架构上绕开了「嵌套 AnimatedContent」那个坑。
     *
     * 数据不用重新拉 —— 记录页本来就已经拉了 `api.charges(carId, 300)`。
     */
    data object ChList : RecordSelection

    /**
     * ⚠️ **v0.227.0**：「常充地点」**全量页**。
     *
     * 那张卡只报前 3 处，而实测「全部历史」有 **61 处**
     * ⇒ 以前**没有任何界面能看到全部** ⇒ 现在给一个入口。
     *
     * ⚠️ 只带**区间键** —— 地点列表从 [store.chargeStats] 取（同一份数据，
     * 不另拉、不另算）。
     */
    data class ChPlaces(val rangeKey: String) : RecordSelection

    /**
     * ⚠️ **v0.227.0**：某个地点的**下钻页**（那儿每一场充电）。
     */
    data class ChPlace(
        val placeKey: String,
        val label: String,
        val rangeKey: String,
    ) : RecordSelection

    /**
     * ⚠️ **v0.229.0**：「能耗排行」页（哪几趟比平时费电）。
     */
    data object ChRank : RecordSelection
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RecordsScreen(
    settings: AppSettings,
    modifier: Modifier,
    /**
     * 当前选中的记录（详情页）。
     *
     * ⚠️ v0.13.0（iOS 交互评审 P0-1 / P0-2）：**由 App 级持有**，不放在页面里。
     *
     * 原来 `selected` 是页面局部状态，而 Tab 切换用 `AnimatedContent(targetState = tab)` ——
     * 切走的页面在淡出结束后**被 dispose**。于是：
     *   1. 在行程详情页点「用量」→ 再点回「记录」→ **详情页凭空消失**，
     *      没有任何反向 push 动画；
     *   2. 列表滚动位置也一起丢了。
     *
     * iOS 惯例：每个 Tab 持有自己的 `UINavigationController` 栈，
     * 切 Tab 再回来，**栈和滚动位置必须原样保留**。
     */
    selection: RecordSelection? = null,
    onSelectionChange: (RecordSelection?) -> Unit = {},
    /** ⚠️ v0.14.0：令牌失效时错误横幅的「前往设置」出口。 */
    onOpenSettings: () -> Unit = {},
    /** ⚠️ v0.157.0：顶栏齿轮 ⇒ 打开设置页（根）。 */
    onOpenSettingsRoot: () -> Unit = {},
    /** ⚠️ v0.16.0：车辆列表（顶栏车切换芯片，仅多车时出现）。 */
    cars: List<com.teslamate.app.Car> = emptyList(),
    /** ⚠️ v0.16.0：切换当前车辆。 */
    onCarChange: (Int) -> Unit = {},
    /**
     * ⚠️ **v0.28.0：各趟行程的驾驶平顺分**（drive id -> 分数）。
     *
     * 来自车况页算好的「驾驶画像」（服务端一次算 30 趟，App 级 store 缓存）。
     * 这里只是**查表**，不再请求。
     */
    driveScores: Map<Int, Double> = emptyMap(),
    /**
     * ⚠️ v0.24.0：**App 级数据仓库**（性能评审 P0-2 / P1-1）。
     *
     * 数据原本放在页面级 `remember` 里 —— 而 `AnimatedContent` 切走的页面会被 dispose，
     * `SaveableStateHolder` 只保 `rememberSaveable` 不保普通 `remember`，
     * 于是每次切到记录页都重拉 367 KB 并全量重算（实测单帧停顿 430 ms）。
     */
    store: RecordsStore = remember { RecordsStore() },
    /**
     * ⚠️ v0.25.0：本车**实测**能耗模型（用于「到下一站剩多少电」）。
     * 来自 [StatusStore] —— 官方标称比实测乐观 50%，不能用标称算。
     */
    consumption: com.teslamate.app.ConsumptionModel? = null,
    /** 2026-12-28：驾驶画像 / 常驻点从车况页迁到记录页，复用 App 级 store。 */
    statusStore: StatusStore? = null,
) {
    val api = remember(settings) { settings.api() }
    val scope = rememberCoroutineScope()
    // ⚠️ v0.24.0（性能评审 P0-2 / P1-1）：**数据在 App 级 store 里**。
    //
    // 原来这些是页面级 `remember` —— 而 `AnimatedContent` 切走的页面会被 dispose，
    // `SaveableStateHolder` 只保 `rememberSaveable` 不保普通 `remember`，
    // 于是每次切到记录页都**重拉 367 KB** 并全量重算 5 份派生数据，
    // 实测单帧主线程停顿 **430 ms**（切 Tab 是 App 最常用的动作，却最卡）。
    val drives = store.drives
    val charges = store.charges
    val error = store.error
    // ⚠️ v0.22.0：充电记录的**独立错误** —— 它失败不该让整个记录页不可用。
    val chargeError = store.chargeError
    val loading = store.loading
    val selected = selection

    val records = remember(drives, charges) { mergeRecords(drives, charges) }
    // 该站历史统计（⚠️ **v0.182.0：服务端算的**，客户端只透传）
    val stationStats = store.stationStats
    // ⚠️ **v0.25.0：本车可用电池容量（度）** ——
    // 「到下一站剩多少电」要把度数换算成电量百分点，需要本车的**可用**容量。
    //
    // 它从站点统计里反推（充入 kWh ÷ ΔSOC% × 100）—— 那是**本车**的容量，
    // 与站点无关；官方标称（76.8 度）比实测**乐观**，不能拿来算。
    // ⚠️ **v0.182.0**：容量现在由**服务端**给（原来在客户端从站点统计反推 ⇒ 第二个口径）。
    val batteryCapacityKwh = store.stationStatsCapacity
    // ⚠️ v0.11.0（长途自驾党 P0-1）：**线路余量表** ——
    // 出发前 5 分钟真正要看的那张表：这条线路历史上真实发生过哪些充电、
    // 每次到站时剩多少、充到多少、在第几公里。
    // 数据全部来自**已经发生的**记录（行程 + 充电），不编。
    // ⚠️ v0.18.0（长途自驾党 P0-1）：**线路可选择**。
    //
    // 原来只取 `templates.firstOrNull()` —— 卡片永远显示「上次开的长途」，
    // 不是「我这次要开的那条」。出发前 5 分钟，App 替你猜线路是没用的。
    // ⚠️ **v0.26.0（第 17 轮长途自驾党 P0-1）：「线路」改用 journey。**
    //
    // 原来按「起止地名」分组、取最近那一趟 —— 但**充电必然打断行程**，
    // 一趟 drive 内部永远不会充电，于是「沿途充电站」列的其实是**上一趟的起点站**。
    // 现在由**服务端**按连续性 + 「回家了」切出完整的一次出门（api/route_plans.go）。
    // ⚠️ **v0.181.0**：App **不再自己算**这段判定（原来在 ui/RouteJourney.kt）。
    val routeTemplates = store.routeTemplates
    var selectedRouteKey by rememberSaveable { mutableStateOf<String?>(null) }
    val pickedTemplate = remember(routeTemplates, selectedRouteKey) {
        pickRouteTemplate(routeTemplates, selectedRouteKey)
    }
    // ⚠️ **v0.26.0：剖面改成「整条路线」而不是「最后一趟」。**
    //
    // 原来剖面只有 2~6 个点，中间是直线插值 —— 山区长途误差达 13 公里，
    // 会让人按错误的公里数规划补电（真实跌破 20% 在 244 km，插值算成 231 km）。
    //
    // 而 `/drives/{id}/soc_profile` 只能给**单趟**的剖面：
    // 一次长途被充电切成很多趟（实测一次 3551 公里的出门切成 118 段），
    // 以前只取**最后一段** —— 于是坐标轴是整条路线、曲线却只有最后 1/118，
    // 图看起来是对的，实际上**绝大部分里程没有数据**。
    //
    // 现在用服务端新端点 `/cars/{id}/route_profile?drive_ids=…` 一次拼好
    // （实测 12 段 32~80 ms、200 段 321~377 ms，走 BRIN 索引无全表扫描）。
    var socProfile by remember { mutableStateOf<List<com.teslamate.app.SocProfilePoint>?>(null) }
    val profileLegIds = pickedTemplate?.legIds ?: emptyList()
    LaunchedEffect(profileLegIds, api, settings.carId) {
        val ids = profileLegIds
        socProfile = null
        if (ids.isEmpty() || api == null) return@LaunchedEffect
        runCatching {
            withContext(Dispatchers.IO) { api.routeProfile(settings.carId, ids) }
        }.onSuccess { rp ->
            socProfile = rp.points.map { com.teslamate.app.SocProfilePoint(it.km, it.soc) }
        }
            .onFailure { socProfile = null }
    }
    // ⚠️ **v0.188.0**：爬升能耗系数**不用客户端拉了** —— 余量表的爬升修正在**服务端**算
    // （api/route_margin.go）⇒ 这里那次「扫 162 万 positions」的请求也省掉了。
    // ⚠️ **v0.181.0（模拟器复核当场抓到）：`pickedTemplate` 必须在 remember 的键里。**
    //
    // 原来键是 (drives, charges, stationStats, selectedRouteKey, socProfile, consumption,
    // batteryCapacityKwh, climbModel) —— 里面**没有线路模板**。
    // 那时模板是**客户端同步算**的（drives/charges 一到就有）⇒ 不在键里也没事。
    // ⚠️ **v0.181.0 模板改成服务端异步给**（store.routeTemplates，晚一拍到）
    // ⇒ 这个 remember **不会重算** ⇒ routePlan 永远是 null
    // ⇒ **线路余量卡整张不出现**（模拟器实测：记录页第一张卡直接是「最近一趟」，
    // 线路那条完全不见 —— 而且**编译、单测、闸门全绿**，只有版面才暴露）。
    //
    // ⇒ 现在把 `pickedTemplate` 加进键里：模板一变，余量表跟着重算。
    // ⚠️ **v0.188.0：余量表改成**服务端算的结论**（App 只渲染）⇒ 拉 /route_margin。
    //
    // ⚠️ **键里必须有 `marginTemplateKey`**（v0.181.0 的教训）：模板换了 ⇒ 余量表跟着换，
    // 否则 remember 不会重算 ⇒ 卡片显示的还是上一条线。
    var routeMargin by remember { mutableStateOf<com.teslamate.app.RouteMarginDto?>(null) }
    val marginTemplateKey = pickedTemplate?.key
    LaunchedEffect(marginTemplateKey, api, settings.carId) {
        val key = marginTemplateKey
        routeMargin = null
        if (key == null || api == null) return@LaunchedEffect
        runCatching {
            withContext(Dispatchers.IO) { api.routeMargin(settings.carId, key) }
        }.onSuccess {
            routeMargin = it
        }
            .onFailure { routeMargin = null }
    }
    // ⚠️ **v0.188.0（模拟器复核当场抓到）：「余量卡在不在」必须在 LazyColumn 的**内容里**读 state。**
    //
    // 原来把 `routePlan` 当成**被内容 lambda 捕获的 val** 传下去 ⇒ 内容 lambda 何时被重建，
    // 卡片才何时出现；而 `/route_margin` 要 2.5 秒才回来 ⇒ **卡片整个不出现**
    // （实测：编译、单测、闸门全绿，只有模拟器版面才暴露 —— 与 v0.181.0 那次同一个坑的另一个面）。
    //
    // 现在：结论放进一个**身份不变**的 state holder，由内容 lambda **在 provider 构建时读它**
    // ⇒ derivedStateOf 依赖它 ⇒ 值一变，provider 重建 ⇒ 卡片出现。
    val routePlanState = remember { mutableStateOf<RoutePlan?>(null) }
    LaunchedEffect(routeMargin, pickedTemplate, charges, stationStats, socProfile, consumption, batteryCapacityKwh) {
        val tpl = pickedTemplate
        val m = routeMargin
        val r = if (tpl == null || m == null) null else routePlanFromServer(m, tpl, charges, stationStats, socProfile, consumption, batteryCapacityKwh)
        routePlanState.value = r
    }
    // ⚠️ v0.17.0（车队运营评审 P0-1）：**按线路分组的历史** ——
    // 「这趟比上趟好吗」的分组信息本来就该有（`buildRouteTemplates` 已经在按起止分组），
    // 这里用**同一份分组**做对比，避免两处口径不一致。
    val routeHistoryMap = remember(drives) { buildRouteHistory(drives) }

    // ⚠️ **v0.229.0**：「哪几趟比平时费电」的排行（**服务端算** ⇒ 客户端只渲染）。
    var rankState by remember { mutableStateOf<com.teslamate.app.TripEnergyRank?>(null) }
    LaunchedEffect(settings.carId, api) {
        if (api != null) {
            runCatching {
                withContext(Dispatchers.IO) { api.tripEnergyRank(settings.carId) }
            }
                .onSuccess { rankState = it }
                .onFailure { rankState = null }
        }
    }

    // ⚠️ **v0.230.0**：「这段时间开得费不费电」（本周 / 本月聚合）。
    //
    // ⚠️ 判定、差值、结论句、口径**都在服务端**（/energy_period）
    //   ⇒ 客户端只渲染，**不自己算、不自己判**（ADR #38 / ADR #41 / ADR #143）。
    //
    // ⚠️ 切窗口 ⇒ 重新拉一次（服务端按窗口切，客户端不缓存别的窗口的数）。
    var periodWindow by rememberSaveable { mutableStateOf("week") }
    var periodState by remember { mutableStateOf<com.teslamate.app.EnergyPeriod?>(null) }
    LaunchedEffect(settings.carId, api, periodWindow) {
        if (api != null) {
            runCatching {
                // ⚠️ 只取 3 趟（卡片就展示 3 趟 ⇒ 啰嗦棘轮；完整排行在下面那张卡）。
                withContext(Dispatchers.IO) { api.energyPeriod(settings.carId, periodWindow, 3) }
            }
                .onSuccess { periodState = it }
                .onFailure { periodState = null }
        }
    }
    // ⚠️ **v0.233.0**：「这段时间充电花了多少钱」（阶段③ · 充电成本账单）。
    //
    // ⚠️ 电价、结算度数、每场费用**都在服务端**（/charge_cost）
    //   ⇒ 客户端只渲染，**不自己算钱、不自己判窗口**（ADR #38 / #147）。
    //
    // ⚠️ 切窗口 ⇒ 重新拉一次（服务端按窗口切，客户端不缓存别的窗口的数）。
    var chargeCostWindow by rememberSaveable { mutableStateOf("week") }
    var chargeCostState by remember { mutableStateOf<com.teslamate.app.ChargeCostBill?>(null) }
    LaunchedEffect(settings.carId, api, chargeCostWindow) {
        if (api != null) {
            runCatching {
                withContext(Dispatchers.IO) { api.chargeCost(settings.carId, chargeCostWindow) }
            }
                .onSuccess { chargeCostState = it }
                .onFailure { chargeCostState = null }
        }
    }
    // ⚠️ **v0.233.0**：「点进去看依据」—— 点账单里的某一场 ⇒ 进那一场的**充电详情**
    //   （那儿有功率曲线 / 电量曲线）。
    //
    // ⚠️ 优先用**充电记录列表里那一份**（地点、起止电量等更全）；
    //   列表里没有（超出 300 条上限）⇒ 用服务端账单里这一场的字段凑一个**最小**的。
    val openChargeCostSession: (Int) -> Unit = { id ->
        val session = chargeCostState?.session_list?.firstOrNull { it.session_id == id }
        val c = charges.firstOrNull { it.id == id }
            ?: session?.start_date?.let { sd ->
                com.teslamate.app.Charge(
                    id = id,
                    start_date = sd,
                    duration_min = session.duration_min,
                    energy_added_kwh = session.energy_added_kwh,
                    energy_used_kwh = session.energy_used_kwh,
                    start_soc = session.start_soc,
                    end_soc = session.end_soc,
                    is_dc = session.is_dc,
                )
            }
        if (c != null) onSelectionChange(RecordSelection.Ch(c))
    }

    // ⚠️ v0.24.0（性能评审 P0-2 / P1-1）：**拉取交给 App 级 store**。
    //
    // 原来这里是页面级的一次性 `LaunchedEffect(settings) { load() }` ——
    // 切 Tab 回来必然重拉 367 KB 并重算 5 份派生数据（实测单帧停顿 430 ms）。
    // 现在 store 自己判断「这个 (车, 服务器) 拉过了没」→ 切回来直接用现成数据。
    //
    // ⚠️ key 用 **carId + api 地址**，不是整个 settings ——
    // 否则改任何一个设置项（比如令牌）都会重拉 367 KB。
    LaunchedEffect(settings.carId, api) {
        store.load(api, settings.carId)
    }

    // 2026-12-28：驾驶画像 / 常驻点从车况页迁到记录页 ⇒ 由记录页触发加载（同一份 App 级 store）。
    LaunchedEffect(api, settings.carId, statusStore) {
        val ss = statusStore ?: return@LaunchedEffect
        if (api == null) return@LaunchedEffect
        if (ss.driveProfileLoadedFor != settings.carId) {
            ss.startDriveProfile()
            runCatching {
                withContext(Dispatchers.IO) { api.drivingProfile(settings.carId, 30) }
            }.onSuccess { ss.updateDriveProfile(it, settings.carId) }
                .onFailure { ss.failDriveProfile() }
        }
        if (ss.stayPointsLoadedFor != settings.carId) {
            ss.startStayPoints()
            runCatching {
                withContext(Dispatchers.IO) { api.stayPoints(settings.carId, 3.0) }
            }.onSuccess { ss.updateStayPoints(it, settings.carId) }
                .onFailure { ss.failStayPoints() }
        }
    }

    // ⚠️ **v0.71.0（苹果设计总监复审）**：边缘投影**只在转场期间**出现。
    //
    // 原来它是 `AnimatedContent` 内容里的**常驻**节点 ⇒ 转场结束后那条
    // 16dp 宽的黑灰渐变**永久钉在屏幕左缘**，用户读作「渲染 bug」。
    // 现在由父层持有「转场进行中」的信号，转场一结束投影就没了。
    val edgeActive = rememberPushTransitionActive(selected)

    // 列表 ⇄ 详情：iOS 式 push（新页推入，旧页 30% 视差退让 + 左缘投影）
    //
    // ⚠️ 列表与详情在**同一个** AnimatedContent 里 ——
    // 之前把 AnimatedContent 放在外面的话，详情层的透明 Box 会盖住列表并吃掉触摸事件。
    AnimatedContent(
        targetState = selected,
        modifier = modifier,
        transitionSpec = { pushDetailTransition(this) },
        label = "recordDetail",
    ) { sel ->
        Box(Modifier.fillMaxSize()) {
            when (sel) {
                null -> Column(Modifier.fillMaxSize()) {
                    TopAppBar(
                        title = { ScreenTitle("记录") },
                        // ⚠️ v0.16.0：顶栏车切换芯片（仅多车时出现）。
                        // 原来这里只有「记录」两个字 —— 看不出数据属于哪台车。
                        actions = {
                            CarChip(
                                cars = cars,
                                currentId = settings.carId,
                                onSelect = onCarChange,
                            )
                            // ⚠️ **v0.73.0（苹果设计总监复审）**：入口从**纯图标**改成**带文字的按钮**。
                            //
                            // 原来是一个 24dp 的 ⚡ 图标。放在顶栏这个位置本身没错
                            // （iOS 惯例：顶栏 = 进入另一个维度，不占滚动空间）——
                            // 但**纯图标**有个硬伤：用户得先「认出闪电」才知道那是什么，
                            // 而「记录」页里一个闪电很容易被读成「正在快充」。
                            //
                            // 而这不是个次要动作 —— 后面是 **69 次充电、1737 度电、真实电费**。
                            // 一级内容不该藏在无标签的图标后面。
                            //
                            // 现在按钮**带文字**：认不认图标都能进。
                            // （方向与 Apple 近年的做法一致：减少纯图标按钮、补文字标签。）
                            Text(
                                "充电记录",
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier
                                    .clip(MaterialTheme.shapes.small)
                                    .pressable(
                                        onClick = { onSelectionChange(RecordSelection.ChList) },
                                        scaleDown = 0.96f,
                                    )
                                    .padding(horizontal = 8.dp, vertical = 6.dp),
                            )
                            // ⚠️ v0.157.0：设置在**顶栏**（和刷新并排）⇒ 底栏只剩 4 项，不挤了。
                            SettingsIconButton(onClick = onOpenSettingsRoot)
                        },
                    )
                    // ⚠️ v0.9.0：加下拉刷新（原来只有一次性加载，网络一断就再也不请求）
                    PullToRefreshBox(
                        isRefreshing = store.refreshing,
                        onRefresh = {
                            scope.launch { store.load(api, settings.carId, force = true) }
                        },
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        when {
                            // ⚠️ v0.9.2（iOS 交互评审 P0-4）：错误**不再替换整列列表**。
                            // 原来 `error != null -> ErrorBanner` 把 200 条历史记录全换成了
                            // 一条横幅 —— 用户原本有数据，断网后一条都看不到，
                            // 而且横幅**没有任何出口**（车况页有「重试」，这里没有）。
                            // 现在：横幅叠在列表**上面**，列表照常显示。
                            error != null -> Column(Modifier.fillMaxSize()) {
                                // ⚠️ v0.14.0：改用公共的 [ApiErrorBanner] ——
                                // 原来这里**一律**只给「重试」，令牌失效时用户会无限次点重试，
                                // 永远走不到能修的地方。现在 AUTH 会给「前往设置」。
                                ApiErrorBanner(
                                    error!!,
                                    modifier = Modifier.padding(16.dp),
                                    onOpenSettings = onOpenSettings,
                                    onRetry = {
                                        scope.launch { store.load(api, settings.carId, force = true) }
                                    },
                                )
                                RecordTimeline(
                    records, stationStats, routePlanState, routeHistoryMap,
                    driveProfile = statusStore?.driveProfile,
                    driveProfileLoading = statusStore?.driveProfileLoading == true,
                    stayPoints = statusStore?.stayPoints,
                    stayPointsLoading = statusStore?.stayPointsLoading == true,
                    routeTemplates = routeTemplates,
                    selectedRouteKey = selectedRouteKey,
                    onSelectRouteKey = { selectedRouteKey = it },
                    rankState = rankState,
                    onOpenRank = { onSelectionChange(RecordSelection.ChRank) },
                    periodState = periodState,
                    periodWindow = periodWindow,
                    onSelectPeriodWindow = { periodWindow = it },
                    onSelectPeriodTrip = { id ->
                        // ⚠️ 点时段里的某一趟 ⇒ 进那一趟的行程详情（那儿有「这趟为什么费电」卡）。
                        val d = drives.firstOrNull { it.id == id }
                        if (d != null) onSelectionChange(RecordSelection.Dr(d))
                    },
                    chargeCostState = chargeCostState,
                    chargeCostWindow = chargeCostWindow,
                    onSelectChargeCostWindow = { chargeCostWindow = it },
                    onSelectChargeCostSession = openChargeCostSession,
                    onSelect = { item ->
                                    onSelectionChange(
                                        when (item) {
                                            is RecordItem.DriveItem -> RecordSelection.Dr(item.drive)
                                            is RecordItem.ChargeItem -> RecordSelection.Ch(item.charge)
                                        }
                                    )
                                })
                            }
                            loading -> Column(Modifier.fillMaxSize()) {
                                Text(
                                    "正在加载记录…",
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                                )
                                ListSkeleton(items = 7)
                            }
                            records.isEmpty() -> Column(Modifier.padding(16.dp)) {
                                SectionCard { Text("暂无充电或行程记录") }
                            }
                            else -> RecordTimeline(
                                records, stationStats, routePlanState, routeHistoryMap,
                                driveProfile = statusStore?.driveProfile,
                                driveProfileLoading = statusStore?.driveProfileLoading == true,
                                stayPoints = statusStore?.stayPoints,
                                stayPointsLoading = statusStore?.stayPointsLoading == true,
                                fullChargeRange = store.fullChargeRange,
                                routeTemplates = routeTemplates,
                                selectedRouteKey = selectedRouteKey,
                                onSelectRouteKey = { selectedRouteKey = it },
                                rankState = rankState,
                                onOpenRank = { onSelectionChange(RecordSelection.ChRank) },
                    periodState = periodState,
                    periodWindow = periodWindow,
                    onSelectPeriodWindow = { periodWindow = it },
                    onSelectPeriodTrip = { id ->
                        // ⚠️ 点时段里的某一趟 ⇒ 进那一趟的行程详情（那儿有「这趟为什么费电」卡）。
                        val d = drives.firstOrNull { it.id == id }
                        if (d != null) onSelectionChange(RecordSelection.Dr(d))
                    },
                    chargeCostState = chargeCostState,
                    chargeCostWindow = chargeCostWindow,
                    onSelectChargeCostWindow = { chargeCostWindow = it },
                    onSelectChargeCostSession = openChargeCostSession,
                                onSelect = { item ->
                                onSelectionChange(
                                    when (item) {
                                        is RecordItem.DriveItem -> RecordSelection.Dr(item.drive)
                                        is RecordItem.ChargeItem -> RecordSelection.Ch(item.charge)
                                    }
                                )
                            })
                        }
                    }
                }
                is RecordSelection.Dr -> DriveDetail(
                    sel.drive,
                    api,
                    settings,
                    // ⚠️ v0.17.0：同线路的历史行程（对比用）
                    routeHistory = routeKeyOf(sel.drive)?.let { routeHistoryMap[it] }.orEmpty(),
                    // ⚠️ v0.28.0：这一趟的驾驶平顺分（车况页算好的，按 drive id 索引）。
                    driveScore = driveScores[sel.drive.id],
                ) { onSelectionChange(null) }
                is RecordSelection.Ch -> ChargeDetail(sel.charge, api, stationStats) { onSelectionChange(null) }
                // ⚠️ v0.22.0：**充电记录列表页** ——
                // 数据直接用记录页已经拉好的 `charges`（不重复请求），
                // 站点统计也用同一份 `stationStats` —— 同一份数据、同一套口径。
                is RecordSelection.ChList -> ChargeListPage(
                    charges = charges,
                    stats = stationStats,
                    onSelect = { onSelectionChange(RecordSelection.Ch(it)) },
                    onBack = { onSelectionChange(null) },
                    // ⚠️ v0.25.0：电价（按车隔离）—— 有就显示每场充电的估算费用。
                    rates = settings.currentRates,
                    // ⚠️ **v0.108.0（用户反馈 #27）**：统计的三个区间（服务端算）。
                    chargeStats = store.chargeStats,
                    onRetryStats = {
                        scope.launch { store.load(api, settings.carId, force = true) }
                    },
                    // ⚠️ **v0.227.0**：「查看全部」⇒ 进全量地点页（同一份数据）。
                    onOpenPlaces = { rk -> onSelectionChange(RecordSelection.ChPlaces(rk)) },
                )
                // ⚠️ **v0.227.0**：「常充地点」全量页 —— 地点列表用**服务端那份**
                //   （`store.chargeStats`）⇒ 与卡片、飞书同一个数。
                is RecordSelection.ChPlaces -> ChargePlacesPage(
                    places = store.chargeStats?.ranges
                        ?.firstOrNull { it.key == sel.rangeKey }?.places.orEmpty(),
                    rangeLabel = chargeRangeLabels[chargeRangeIndex(sel.rangeKey)],
                    onSelect = { p ->
                        onSelectionChange(RecordSelection.ChPlace(p.place_key, p.label, sel.rangeKey))
                    },
                    onBack = { onSelectionChange(null) },
                )
                // ⚠️ **v0.227.0**：地点下钻页（明细由服务端查**全表**）。
                is RecordSelection.ChPlace -> ChargePlaceDetailPage(
                    carId = settings.carId,
                    placeKey = sel.placeKey,
                    placeLabel = sel.label,
                    rangeKey = sel.rangeKey,
                    api = api,
                    onBack = { onSelectionChange(null) },
                )
                // ⚠️ **v0.229.0**：能耗排行页 ⇒ 点某行进那一趟的行程详情。
                is RecordSelection.ChRank -> TripEnergyRankPage(
                    rank = rankState,
                    onSelect = { r ->
                        val d = drives.firstOrNull { it.id == r.drive_id }
                        if (d != null) onSelectionChange(RecordSelection.Dr(d))
                    },
                    onBack = { onSelectionChange(null) },
                )
            }
            // ⚠️ v0.71.0：`edgeActive` 把投影限制在**转场期间**。
            if (sel != null && edgeActive) PushEdgeShadow(Modifier.align(Alignment.CenterStart))
        }
    }
}

@Composable
private fun RecordTimeline(
    records: List<RecordItem>,
    stationStats: Map<String, StationStat>,
    /** ⚠️ v0.188.0：余量结论的**state holder**（内容里读它 ⇒ 卡片随数据出现）。 */
    routePlanState: MutableState<RoutePlan?> = mutableStateOf(null),
    routeHistory: Map<RouteKey, List<Drive>> = emptyMap(),
    routeTemplates: List<RouteTemplate> = emptyList(),
    selectedRouteKey: String? = null,
    onSelectRouteKey: (String) -> Unit = {},
    /** ⚠️ v0.25.0：电价（按车隔离）—— 充电行用它算估算费用。 */
    rates: com.teslamate.app.ChargeRates? = null,
    onSelect: (RecordItem) -> Unit,
    /**
     * ⚠️ **v0.174.0：实测满电续航 —— 服务端算好的结论。**
     *
     * ⚠️ 必须放在**最后** —— 这个函数的调用点是**位置参数**调用
     * （`RecordTimeline(records, stationStats, routePlanState, routeHistoryMap, …`），
     * 插在中间会让后面所有位置参数**整体错位**。
     */
    fullChargeRange: FullChargeRange? = null,
    /** ⚠️ **v0.229.0**：「能耗排行」那份数据（服务端算的）。 */
    rankState: com.teslamate.app.TripEnergyRank? = null,
    /** ⚠️ **v0.229.0**：进排行页的出口。 */
    onOpenRank: () -> Unit = {},
    /** ⚠️ **v0.230.0**：「这段时间开得费不费电」那份数据（服务端算的）。 */
    periodState: com.teslamate.app.EnergyPeriod? = null,
    /** ⚠️ **v0.230.0**：当前选中的时间窗（week / month）。 */
    periodWindow: String = "week",
    /** ⚠️ **v0.230.0**：切时间窗（父层重新拉一次服务端结论）。 */
    onSelectPeriodWindow: (String) -> Unit = {},
    /** ⚠️ **v0.230.0**：点时段里的某一趟 ⇒ 进那一趟的行程详情。 */
    onSelectPeriodTrip: (Int) -> Unit = {},
    /** ⚠️ **v0.233.0**：「充电成本账单」那份数据（服务端算的）。 */
    chargeCostState: com.teslamate.app.ChargeCostBill? = null,
    /** ⚠️ **v0.233.0**：当前选中的时间窗（week / last_week / month / last_month）。 */
    chargeCostWindow: String = "week",
    /** ⚠️ **v0.233.0**：切时间窗（父层重新拉一次服务端结论）。 */
    onSelectChargeCostWindow: (String) -> Unit = {},
    /** ⚠️ **v0.233.0**：点账单里的某一场 ⇒ 进那一场的充电详情（曲线）。 */
    onSelectChargeCostSession: (Int) -> Unit = {},
    /** 2026-12-28：驾驶画像 / 常驻点（从车况页迁来）。 */
    driveProfile: com.teslamate.app.DrivingProfile? = null,
    driveProfileLoading: Boolean = false,
    stayPoints: com.teslamate.app.StayPoints? = null,
    stayPointsLoading: Boolean = false,
) {
    TimelineList(
        records = records,
        stationStats = stationStats,
        fullChargeRange = fullChargeRange,
        routePlanState = routePlanState,
        routeHistory = routeHistory,
        routeTemplates = routeTemplates,
        selectedRouteKey = selectedRouteKey,
        onSelectRouteKey = onSelectRouteKey,
        rankState = rankState,
        onOpenRank = onOpenRank,
        periodState = periodState,
        periodWindow = periodWindow,
        onSelectPeriodWindow = onSelectPeriodWindow,
        onSelectPeriodTrip = onSelectPeriodTrip,
        chargeCostState = chargeCostState,
        chargeCostWindow = chargeCostWindow,
        onSelectChargeCostWindow = onSelectChargeCostWindow,
        onSelectChargeCostSession = onSelectChargeCostSession,
        driveProfile = driveProfile,
        driveProfileLoading = driveProfileLoading,
        stayPoints = stayPoints,
        stayPointsLoading = stayPointsLoading,
        onSelect = onSelect,
    )
}

/**
 * ⚠️ **v0.50.0（第 28 轮通勤车主评审 P1-2）**：「最近一趟」卡片。
 *
 * 逐字文案：
 * ```
 * 最近一趟
 * 10-25 16:47 · 4.4 公里 · 14 分钟
 * 家 → 宝安区体育中心停车场
 * ```
 *
 * ⚠️ 地点只取**第一段**（`firstSegment()`）——
 * 全地址是「宝安区体育中心停车场, 裕安一路, 深圳市」这种三段式，
 * 整段塞进一行会挤成两行三行；第一段就是可读的地名。
 */
@Composable
private fun RecentDriveCard(drive: Drive, modifier: Modifier = Modifier) {
    SectionCard("最近一趟", modifier) {
        Text(
            // ⚠️ 第 28 轮 a11y P1-3：「 · 」会被 TTS 念成「点」，改成「，」。
            drive.start_date.fmtShort() + "，" +
                (drive.distance_km?.fmt(1) ?: "—") + " 公里，" +
                minutesFmt(drive.duration_min),
            style = MaterialTheme.typography.bodyMedium,
            fontWeight = FontWeight.SemiBold,
            color = MaterialTheme.colorScheme.onSurface,
        )
        val from = drive.start_place?.firstSegment()?.trim()?.takeIf { it.isNotBlank() }
        val to = drive.end_place?.firstSegment()?.trim()?.takeIf { it.isNotBlank() }
        if (from != null || to != null) {
            Text(
                (from ?: "未知地点") + " → " + (to ?: "未知地点"),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/**
 * 时间轴列表。
 *
 * 竖线**贯穿整列**（包括月份标题），不随分组断开 ——
 * 一断就又变成「两段历史」，正是这个页面要解决的问题。
 */
@Composable
private fun TimelineList(
    records: List<RecordItem>,
    stationStats: Map<String, StationStat>,
    /**
     * ⚠️ **v0.174.0：实测满电续航 —— 服务端算好的结论（客户端只渲染）。**
     *
     * ⚠️ 原来这里传的是 `charges`（充电记录）⇒ 卡片**自己在客户端折算**。
     * 现在传服务端那份结论 ⇒ ① 飞书里也问得到；② 两端不会各算一套阈值。
     */
    fullChargeRange: FullChargeRange? = null,
    /** ⚠️ v0.188.0：余量结论的**state holder**（内容里读它 ⇒ 卡片随数据出现）。 */
    routePlanState: MutableState<RoutePlan?> = mutableStateOf(null),
    routeHistory: Map<RouteKey, List<Drive>> = emptyMap(),
    routeTemplates: List<RouteTemplate> = emptyList(),
    selectedRouteKey: String? = null,
    onSelectRouteKey: (String) -> Unit = {},
    /** ⚠️ v0.25.0：电价（按车隔离）—— 充电行用它算估算费用。 */
    rates: com.teslamate.app.ChargeRates? = null,
    /** ⚠️ **v0.229.0**：「能耗排行」那份数据（服务端算的）。 */
    rankState: com.teslamate.app.TripEnergyRank? = null,
    /** ⚠️ **v0.229.0**：进排行页的出口。 */
    onOpenRank: () -> Unit = {},
    /** ⚠️ **v0.230.0**：「这段时间开得费不费电」那份数据（服务端算的）。 */
    periodState: com.teslamate.app.EnergyPeriod? = null,
    /** ⚠️ **v0.230.0**：当前选中的时间窗（week / month）。 */
    periodWindow: String = "week",
    /** ⚠️ **v0.230.0**：切时间窗（父层重新拉一次服务端结论）。 */
    onSelectPeriodWindow: (String) -> Unit = {},
    /** ⚠️ **v0.230.0**：点时段里的某一趟 ⇒ 进那一趟的行程详情。 */
    onSelectPeriodTrip: (Int) -> Unit = {},
    /** ⚠️ **v0.233.0**：「充电成本账单」那份数据（服务端算的）。 */
    chargeCostState: com.teslamate.app.ChargeCostBill? = null,
    /** ⚠️ **v0.233.0**：当前选中的时间窗（week / last_week / month / last_month）。 */
    chargeCostWindow: String = "week",
    /** ⚠️ **v0.233.0**：切时间窗（父层重新拉一次服务端结论）。 */
    onSelectChargeCostWindow: (String) -> Unit = {},
    /** ⚠️ **v0.233.0**：点账单里的某一场 ⇒ 进那一场的充电详情（曲线）。 */
    onSelectChargeCostSession: (Int) -> Unit = {},
    /** 2026-12-28：驾驶画像 / 常驻点（从车况页迁来）。 */
    driveProfile: com.teslamate.app.DrivingProfile? = null,
    driveProfileLoading: Boolean = false,
    stayPoints: com.teslamate.app.StayPoints? = null,
    stayPointsLoading: Boolean = false,
    onSelect: (RecordItem) -> Unit,
) {
    // 按月份分组，但保持整体的时间倒序
    val groups = remember(records) { records.groupBy { it.at.fmtMonth() } }
    // ⚠️ 行程表（记录页「最近一趟」用）。
    // 记录本身就是行程 + 充电的合并列表，这里把行程挑出来，
    // 不额外拉一次接口 —— 同一份数据、同一套口径。
    //
    // ⚠️ **v0.174.0**：它**不再**给「实测满电续航」核对了 ——
    // 那张卡的判定已收归服务端（官方标称拿得到时用物理可行性判据，
    // 覆盖率那条退化路径在本机走不到）。
    val driveList = remember(records) {
        records.filterIsInstance<RecordItem.DriveItem>().map { it.drive }
    }
    // ⚠️ **v0.50.0（第 28 轮通勤车主评审 P1-2）**：最近的一趟。
    //
    // ⚠️ 必须算在 **LazyColumn 之外** ——
    // `LazyListScope` 的 content lambda **不是 @Composable**，
    // 在里面调 `remember` 会编译失败
    // （「@Composable invocations can only happen from the context of a @Composable function」）。
    val latestDrive = remember(driveList) {
        driveList.maxByOrNull { it.start_date }
    }

    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 32.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        // ⚠️ v0.11.0：路线余量表放在时间轴**上方** ——
        // 它回答的是「下一次跑这条线会怎样」，是出发前 5 分钟要看的东西；
        // 时间轴回答的是「我过去干了什么」。
        //
        // ⚠️ v0.14.0（苹果 HIG P1 + 新手车主 P1-2）：**默认折叠成一行**。
        //
        // 原来整张卡展开放在首屏 —— 252 公里那张卡连图带站点行吃掉整整一屏，
        // 2.0 倍字号下更是一张卡就顶满全屏，「记录」页第一条真实行程
        // 根本看不到（车主原话：「我今天开的是龙翔大道回家，不是 252 公里的长途」）。
        //
        // 现在：默认只显示**一行摘要 + 结论句**（「广昆高速 → 城东路 · 到达最低 16% ▸」），
        // 点一下才展开。既有「出发前要用的工具」的入口，又不抢历史记录的位置。
        // ⚠️ **v0.188.0**：在**内容里**读 state —— provider 构建时就建立依赖 ⇒ 数据到了卡片就出现。
        val rp = routePlanState.value
        if (rp != null) {
            item(key = "route-plan") {
                var expanded by rememberSaveable { mutableStateOf(false) }
                // ⚠️ **v0.44.0（第 25 轮车主复审 C2/D1）：「从哪一站出发」。**
                //
                // -1 = 整条线（默认）；≥0 = 从第 N 站起算。
                // ⚠️ 状态放在**这里**（折叠/展开两态共用）——
                // 否则折叠态显示的是「整条线的最长一跳」、
                // 展开态显示的是「我选中那一站的最长一跳」，**同屏两个主角数字**。
                var startFromIndex by rememberSaveable { mutableStateOf(-1) }
                if (expanded) {
                    RoutePlanCard(
                        rp,
                        Modifier.animateItem(),
                        onCollapse = { expanded = false },
                        startFromIndex = startFromIndex,
                        onSelectStartIndex = { startFromIndex = it },
                    )
                } else {
                    RoutePlanSummaryRow(
                        plan = rp,
                        onClick = { expanded = true },
                        modifier = Modifier.animateItem(),
                        templates = routeTemplates,
                        selectedKey = selectedRouteKey,
                        onSelectKey = onSelectRouteKey,
                        startFromIndex = startFromIndex,
                    )
                }
            }
        }
        // ⚠️ **v0.27.0（第 17 轮官方 App 对标评审 A-4）：实测满电续航。**
        //
        // 放在「线路余量表」**之后** —— 那张卡回答「这条线怎么走」，
        // 这张卡回答「这台车满电到底能跑多远」，是它的**前提**。
        //
        // ⚠️ **v0.174.0**：判定与文案都在**服务端**（/full_charge_range）——
        // 客户端只渲染（ADR #38 / ADR #41）。
        //
        // ⚠️ 服务端没给数（服务器挂掉 / 老服务端 / 官方标称缺失）⇒
        // **整张卡不出现**（宁可不说，也不说半句）。
        if (fullChargeRange != null && fullChargeRange.median_km != null) {
            item(key = "range-segments") {
                RangeSegmentsCard(
                    data = fullChargeRange,
                    modifier = Modifier.animateItem(),
                )
            }
        }
        // ⚠️ **v0.230.0**：「这段时间开得费不费电」卡（本周 / 本月可切）——
        //   放在「实测满电续航」之后、「能耗排行」之前 ⇒ 从**面**（这段时间）到**点**（哪几趟）。
        //
        // ⚠️ 服务端没给数（服务器挂掉 / 老服务端）⇒ **整张卡不出现**（不编半句）。
        periodState?.let { pd ->
            item(key = "energy-period") {
                EnergyPeriodCard(
                    period = pd,
                    selectedKey = periodWindow,
                    onSelectWindow = onSelectPeriodWindow,
                    onSelectTrip = onSelectPeriodTrip,
                    modifier = Modifier.animateItem(),
                )
            }
        }
        // ⚠️ **v0.233.0**：「充电成本账单」卡（阶段③）——
        //   放在「这段时间开得费不费电」**之后** ⇒ 先看能耗、再看花了多少钱；
        //   都在时间轴**上方** ⇒ 从**面**（这段时间）到**点**（哪一场）。
        //
        // ⚠️ 服务端没给数（服务器挂掉 / 老服务端）⇒ **整张卡不出现**（不编半句）。
        chargeCostState?.let { bill ->
            item(key = "charge-cost") {
                ChargeCostCard(
                    bill = bill,
                    selectedKey = chargeCostWindow,
                    onSelectWindow = onSelectChargeCostWindow,
                    onSelectSession = onSelectChargeCostSession,
                    modifier = Modifier.animateItem(),
                )
            }
        }
        // ⚠️ **v0.229.0**：「能耗排行」卡（哪几趟比平时费电）——
        //   放在「实测满电续航」之后 ⇒ 两个都是「这台车的常态」类结论，连着读。
        rankState?.let { rk ->
            item(key = "energy-rank") {
                TripEnergyRankCard(
                    rank = rk,
                    onOpenAll = onOpenRank,
                    modifier = Modifier.animateItem(),
                )
            }
        }
        // ⚠️ **v0.50.0（第 28 轮通勤车主评审 P1-2）：「最近一趟」。**
        //
        // 通勤者的「昨天走了哪趟」在**第三屏**（首屏是线路余量表那张长途工具卡，
        // 第二屏是实测满电续航），而他每天最想知道的恰恰是「我最近开了哪趟」。
        //
        // 放在**线路余量表之后、时间轴之前** ——
        // 不删线路余量表（长途用户仍然需要它），只是把「最近的这一趟」提前给出来。
        //
        // 数据来自**同一份**行程列表（`driveList`，不额外拉接口）。

        if (latestDrive != null) {
            item(key = "recent-drive") {
                RecentDriveCard(latestDrive, Modifier.animateItem())
            }
        }
        // 2026-12-28：驾驶画像 / 常驻点从车况页迁来（回顾型数据归记录页）。
        if (driveProfile != null || driveProfileLoading) {
            item(key = "drive-profile") {
                DriveScoreCard(driveProfile, driveProfileLoading, Modifier.animateItem())
            }
        }
        if (stayPoints != null || stayPointsLoading) {
            item(key = "stay-points") {
                StayPointsCard(stayPoints, stayPointsLoading, Modifier.animateItem())
            }
        }
        groups.forEach { (month, itemsInMonth) ->
            item(key = "h-$month") {
                Text(
                    month,
                    style = MaterialTheme.typography.titleSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 8.dp, bottom = 2.dp),
                )
            }
            itemsIndexed(
                items = itemsInMonth,
                key = { _, it -> it.key },
            ) { index, item ->
                // ⚠️ v0.17.0：同线路对比的**摘要**（列表行只给一行灰字）。
                val cmp = (item as? RecordItem.DriveItem)?.let { di ->
                    routeKeyOf(di.drive)
                        ?.let { k -> routeHistory[k] }
                        ?.takeIf { it.size >= 2 }
                        ?.let { compareWithRouteHistory(di.drive, it) }
                }
                TimelineRow(
                    item = item,
                    stationStats = stationStats,
                    isLast = index == itemsInMonth.lastIndex,
                    comparison = cmp,
                    // animateItem() 是 LazyItemScope 的扩展，必须在列表作用域里取
                    modifier = Modifier.animateItem(),
                    onClick = { onSelect(item) },
                )
            }
        }
    }
}

/**
 * 时间轴上的一行：左侧竖线 + 节点图标，右侧是内容卡。
 */
@Composable
private fun TimelineRow(
    item: RecordItem,
    stationStats: Map<String, StationStat>,
    isLast: Boolean,
    /** ⚠️ v0.25.0：电价（按车隔离）。 */
    rates: com.teslamate.app.ChargeRates? = null,
    /**
     * ⚠️ v0.17.0（车队运营评审 P0-1）：**同线路对比的摘要**。
     *
     * 次位展示：详情页给完整结论，这里只给一行灰字
     * 「同线路第 3 次 · 比常跑水平省 8%」——
     * 列表是**扫读位**，一行就够；完整口径留给详情页。
     */
    comparison: RouteComparison? = null,
    modifier: Modifier = Modifier,
    onClick: () -> Unit,
) {
    val accents = LocalAccentColors.current
    val railColor = MaterialTheme.colorScheme.outlineVariant
    val icon: ImageVector
    val nodeBg: androidx.compose.ui.graphics.Color
    val nodeTint: androidx.compose.ui.graphics.Color
    when (item) {
        is RecordItem.DriveItem -> {
            icon = Icons.Filled.DirectionsCar
            nodeBg = accents.energyBlue.copy(alpha = 0.16f)
            nodeTint = accents.energyBlue
        }
        is RecordItem.ChargeItem -> {
            icon = Icons.Filled.Bolt
            // ⚠️ **v0.26.0（第 17 轮 HIG 评审 P0-2）：充电节点图标对比度 2.55:1 → 4.8:1。**
            //
            // 原来用 [accents.chargeGreen] #1E9E62 画图标，底色是它自己 18% 透明度
            // 叠在卡片上（≈ #CCE3DC）→ 实测 **2.55:1**，低于 WCAG 非文字图形 3:1 的线。
            // 现在改用 [accents.chargeGreenText] #0F6B41（本来就是为**文字**准备的深绿），
            // 底色也换成同一个绿的 16% 透明度 → 实测 **4.81:1**。
            nodeBg = accents.chargeGreenText.copy(alpha = 0.16f)
            nodeTint = accents.chargeGreenText
        }
    }

    // ⚠️ v0.17.0（渲染实测）：**竖线改成画在内容后面**，不再用 `IntrinsicSize` 定行高。
    //
    // 原来整行是 `Row(Modifier.height(IntrinsicSize.Min))`：
    //   · `IntrinsicSize.Min` 取的是**最小**内在高度 —— 带 `maxLines = 1` 的
    //     `Text` 最小内在高度只有一行；
    //   · 而卡片内部 `Arrangement.spacedBy(8.dp)` 的间距**根本不计入内在高度**。
    // 两个因素叠加，行高永远比卡片的真实高度矮一截 —— **卡片底部被裁掉**：
    //   · 每张卡的底部内边距被吃掉（电量带紧贴卡片边缘）；
    //   · 加在卡片末尾的摘要行（对比结论）**完全渲染不出来**。
    // 换成 `IntrinsicSize.Max` 也不够 —— 间距照样不算。
    //
    // 现在：外层 `Box` 的高度 = 卡片的高度（自然测量），
    // 竖线用 `matchParentSize()` 画在**后面**，高度自然等于内容高度 ——
    // 既不用猜行高，也不会裁内容。
    Box(modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().padding(start = 26.dp)) {
            Box(
                Modifier
                    .size(22.dp)
                    .clip(CircleShape)
                    .background(nodeBg),
                contentAlignment = Alignment.Center,
            ) {
                Icon(icon, contentDescription = null, tint = nodeTint, modifier = Modifier.size(13.dp))
            }
            Spacer(Modifier.width(10.dp))
            Box(Modifier.weight(1f)) {
                when (item) {
                    is RecordItem.DriveItem -> DriveItem(
                        item.drive,
                        // ⚠️ v0.17.0：摘要行放在**卡片内部**（不在外面）。
                        footnote = comparison?.shortLabel(),
                    ) { onClick() }
                    is RecordItem.ChargeItem -> {
                        // ⚠️ **v0.182.0**：按服务端的 place_key 查（不再自己算分组键）。
                        val stat = item.charge.place_key?.let { stationStats[it] }
                        ChargeItem(item.charge, stat, rates = rates) { onClick() }
                    }
                }
            }
        }
        // 竖线：从节点圆圈下方一直连到下一条 —— 高度 = 卡片高度（matchParentSize）
        //
        // ⚠️ `matchParentSize` 必须**套一层 Box**：它把元素尺寸强制成父尺寸，
        // 如果 `background` 画在同一个元素上，背景会铺满整块父区域（把卡片盖成灰块）。
        // 所以外层只负责「占满父尺寸」，线画在内层。
        if (!isLast) {
            Box(Modifier.matchParentSize()) {
                Box(
                    Modifier
                        .padding(start = 12.dp, top = 26.dp, end = 12.dp)
                        .width(2.dp)
                        .fillMaxHeight()
                        .background(railColor)
                )
            }
        }
    }
}
