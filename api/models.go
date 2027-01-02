package main

import "time"

// ---------- API 数据模型 ----------
// 时间字段统一为 UTC（数据库即 UTC 存储），App 端负责转本地时区显示。

type Car struct {
	ID          int      `json:"id"`
	Name        string   `json:"name"`
	Model       string   `json:"model"`
	TrimBadging *string  `json:"trim_badging"`
	VIN         *string  `json:"vin"`
	Marketing   *string  `json:"marketing_name"`
	Efficiency  *float64 `json:"efficiency"` // kWh/km
	Exterior    *string  `json:"exterior_color"`
	WheelType   *string  `json:"wheel_type"`
}

type CarStatus struct {
	CarID        int        `json:"car_id"`
	UpdatedAt    time.Time  `json:"updated_at"`
	State        *string    `json:"state"` // online / asleep / offline
	StateSince   *time.Time `json:"state_since"`
	BatteryLevel *int       `json:"battery_level"`
	UsableLevel  *int       `json:"usable_battery_level"`
	IdealRangeKm *float64   `json:"ideal_range_km"`
	EstRangeKm   *float64   `json:"est_range_km"`
	RatedRangeKm *float64   `json:"rated_range_km"`
	Odometer     *float64   `json:"odometer"`
	Speed        *int       `json:"speed"`
	Power        *int       `json:"power"`
	// ⚠️ **v0.142.0**：OutsideTemp 收窄为「**当前**读到的车外温度」。
	//
	// positions.outside_temp 与 inside_temp 是**同一批稀疏行**（实测非空率同为 3.32%，
	// 最后一条读数的时刻也相同）⇒ 车睡着后它停在**停车那一刻**的气温。
	// 原来这里直接把它当「现在的车外温度」下发 ⇒ App 车况页显示成一个**裸数字**
	//（实测：车停了 28 小时，界面仍写「车外 22.5℃」）⇒ **假新鲜度**。
	//
	// ⇒ 现在：读数**不是当前的** ⇒ 这里给 null（App 显示「—」，零 App 改动）；
	//   「上次读到多少、什么时候」另给 outside_temp_last / outside_temp_at（信息不丢）。
	OutsideTemp *float64 `json:"outside_temp"`
	// OutsideTempLast 最后一次读到的车外温度（℃）（无论新旧都有）。
	OutsideTempLast *float64 `json:"outside_temp_last"`
	// OutsideTempAt 上面那个读数的**车端采集时刻**（不是落地时刻）。
	OutsideTempAt *time.Time `json:"outside_temp_at"`
	// ⚠️ **v0.137.0**：InsideTemp 收窄为「**当前**读到的车内温度」。
	//
	// positions.inside_temp 是**车醒着时才更新**的稀疏列（实测非空率仅 3.5%）
	// ⇒ 车睡着后它停在**停车那一刻**的值。
	// 原来这里直接把它当「现在的车内温度」下发 ⇒ App 显示成一个**裸数字**
	//（实测：车停了 22 小时，界面仍写「车内 25.8℃」）⇒ **假新鲜度 / 假安全**
	//（车在外面暴晒一整天时，界面反而说「不闷热」）。
	//
	// ⇒ 现在：读数**不是当前的** ⇒ 这里给 null（App 显示「—」，零 App 改动）；
	//   「上次读到多少、什么时候」另给 inside_temp_last / inside_temp_at（信息不丢）。
	InsideTemp *float64 `json:"inside_temp"`
	// InsideTempLast 最后一次读到的车内温度（℃）（无论新旧都有）。
	InsideTempLast *float64 `json:"inside_temp_last"`
	// InsideTempAt 上面那个读数的**车端采集时刻**（不是落地时刻）。
	InsideTempAt *time.Time `json:"inside_temp_at"`
	IsClimateOn  *bool      `json:"is_climate_on"`
	Elevation    *int       `json:"elevation"`
	Lat          *float64   `json:"lat"`
	Lng          *float64   `json:"lng"`
	MapLat       *float64   `json:"map_lat"` // GCJ-02（配高德瓦片）
	MapLng       *float64   `json:"map_lng"`
	LocationName *string    `json:"location_name"`
	// v0.5.0 新增：四轮胎压（bar）
	TpmsFL *float64 `json:"tpms_fl"`
	TpmsFR *float64 `json:"tpms_fr"`
	TpmsRL *float64 `json:"tpms_rl"`
	TpmsRR *float64 `json:"tpms_rr"`

	// v0.8.4 新增：锁车状态（来源 Tesla Fleet API，后台轮询后缓存）
	// 三态：true=已上锁 / false=未上锁 / null=未知（没配凭据或拉取失败）。
	// 注意：不能用 omitempty——nil 必须原样输出成 null，否则 App 分不清
	// 「没锁」和「不知道」。
	Locked   *bool      `json:"locked"`
	LockedAt *time.Time `json:"locked_at"` // 本次状态采集时刻（App 用它判断新鲜度）

	// ⚠️ **v0.80.0：锁车状态的数据来源**。
	//
	//	"telemetry" —— 来自 Fleet Telemetry（**车主动推**，车睡着也有）
	//	"poll"      —— 来自 Fleet API 轮询缓存（车睡着时拉不到）
	//	"unknown"   —— 两边都没有
	//
	// ⚠️ 为什么必须说清楚：**同一个「已上锁」，来源不同意味着完全不同的新鲜度**。
	// 遥测给的是「车断线前的最后已知值」⇒ 可能已经过了 9 小时。
	// 不标来源，调用方就会把 9 小时前的状态当现在的样子报出去。
	LockedSource string `json:"locked_source"`

	// ⚠️ **v0.84.0：当前固件版本**（遥测 `Version` 优先，轮询 `car_version` 兜底）。
	//
	// 空串 = 不知道（两个来源都没拿到）。
	CarVersion string `json:"car_version"`

	// ⚠️ **v0.84.0：待安装的固件版本**（官方 `SoftwareUpdateVersion`，编号 220）。
	//
	// 空串 = 不知道（**不是**「没有更新」—— 这两个必须分开）。
	SoftwareUpdateVersion string `json:"software_update_version"`

	// ⚠️ **v0.84.0：真的**有**待安装的更新**。
	//
	// 只有「两个版本号都拿到且不相等」才为 true（见 api/telemetry_update.go）。
	UpdatePending bool `json:"update_pending"`

	// ⚠️ **v0.80.0：这个锁车状态是不是「车断线前的最后已知值」**。
	//
	// true ⇒ 车现在离线，这个值是它断线那一刻的（**旧，但真实**）。
	// false ⇒ 车在线，或这个值是车在线时收到的。
	LockedStale bool `json:"locked_stale"`

	// ⚠️ **v0.77.0：开着哪几扇窗**（来源 Tesla Fleet API 的 vehicle_state）。
	//
	// 三态，**不能用 omitempty**，也**不能**压成空数组：
	//   - null  → **不知道**（还没拿到过 vehicle_data / 车一直睡着）
	//   - []    → 知道，**全关着**
	//   - [...] → 知道，开着这些（"左前窗" / "右前窗" / "左后窗" / "右后窗"）
	//
	// 「不知道」与「全关」必须分开：
	// 推送侧的「车窗未关」是**带计时器**的判定（开着超过 N 分钟才提醒），
	// 而「读不到」时计时器必须**保持不动** ——
	// 读不到 ≠ 关上了；压成空数组会让计时器误判成「刚关上」，提醒凭空消失。
	OpenWindows []string `json:"open_windows"`

	// ⚠️ **v0.29.0：服务端时区**（如 "Asia/Shanghai"）。
	//
	// 服务端按这个时区分日/月桶，而 App 的时间戳按**手机时区**显示 ——
	// 跨时区时同一件事在时间轴属于 10-06、在图表里却落到 10-07，
	// 「跨页跨日错位」，用户对不上账。
	//
	// 现在 App 拿到它之后**统一以服务端时区为准**
	// （项目自己的方向：见 `Fmt.kt` 里那段「已知未修」的说明）。
	ServerTimezone string `json:"server_timezone"`

	// ⚠️ v0.21.0：**车端里程表**（**km**），来源 Fleet API 的 vehicle_state.odometer。
	//
	// ⚠️ **v0.127.0 订正**：官方那个字段的原始单位是**英里**，
	// 服务端已换算（[odometerKmFromMiles]）⇒ **这个字段是公里**。
	//   （v0.127.0 之前这里给的是英里却标成公里 ⇒ App 显示「里程表 63,055 公里」，
	//     保养超期判定也跟着少算了 38,412 公里。）
	//
	// 与 `odometer`（TeslaMate 那份，也是公里）的区别：
	// 车端里程表是**车辆自己**记的数、没有采样噪声，保养基准应该对齐它 ——
	// 基准是车主的知识（他记的是仪表盘上的数）。
	//
	// nil = 没读到（没配 Fleet 凭据 / 车在休眠 / 遥测也没接上），**不是 0**。
	OdometerVehicle *float64 `json:"odometer_vehicle"`

	// ⚠️ **v0.127.0**：车端里程表的**采集时刻**（车端上报的时刻）。
	//
	// nil = 不知道什么时候读的 ⇒ 调用方**不许**当成「此刻」。
	OdometerVehicleAt *time.Time `json:"odometer_vehicle_at"`

	// ⚠️ **v0.127.0**：「里程表」那一行的**限定语**（服务端唯一一份文案，ADR #41）。
	//
	// 例：「（车端 · 11-03 读数）」/「（GPS 估算）」。
	OdometerNote string `json:"odometer_note"`

	// ⚠️ **v0.129.0**：座舱闷热的**服务端结论**（暴晒后车内能到 60℃）。
	//
	// 阈值与中文文案都在服务端（ADR #38 / #41），App 与 Hermes 只透传。
	// nil = 没读到 / 车况数据太旧 ⇒ **不知道**（不是「不闷热」）。
	CabinHeat *CabinHeat `json:"cabin_heat"`
	// ⚠️ **v0.198.0**：**当前充电状态**（官方 charge_state）——
	//   车睡着 ⇒ 轮询缓存停更 ⇒ Stale=true ⇒ 值是「断线前的最后已知值」
	//   ⇒ App 显示「**上次已知**：…」（不当现状、不当告警）。
	ChargeStatus *ChargeStatus `json:"charge_status"`
	// ⚠️ **充电口盖开合态 ＋ 除霜态**（官方 charge_state / climate_state）——
	//   阶段 3 车控首批能**发**充电口盖与最大除霜的指令，
	//   但 /status **读不回** ⇒ 盲操作缺口（docs/42 §6 第 7 条）。
	//   nil = 没读到（车离线 / 休眠 / 还没拿到过）⇒ **不知道**（不是「关着」）。
	//   Stale = true ⇒ 值是「车断线前的最后已知值」（不当现状）。
	PortDefrost *PortDefrost `json:"port_defrost"`

	// ⚠️ **v0.164.0**：天气的判定（**服务端一份**：ADR #38 / #41 / #79）。
	// nil = 没取到（没配 AMAP_KEY / API 失败 / 车没有位置）
	// ⇒ **不知道**（**不是**「天气没问题」—— 宁可说不知道，不可编）。
	WeatherRisk *WeatherRisk `json:"weather_risk"`

	// ⚠️ v0.21.0：**是否配置了 Fleet API 凭据**。
	//
	// false = 这台服务器**没有实时状态源** → 锁车与实时胎压恒为「未知」。
	// 这与「暂时读不到」是**两件事**，App 必须分开说：
	// 前者是「没装这个功能」，后者是「这会儿读不到」。
	// （原来 App 一律说「没读到」，车主会以为是车机或网络故障。）
	FleetEnabled *bool `json:"fleet_enabled"`

	// ⚠️ v0.22.0：**Fleet 实时状态**（disabled / asleep / unauthorized / unreachable / ok）。
	//
	// 「没值」其实是四种完全不同的情况，不分开就会误导：
	//   disabled     这台服务器**没有实时状态源**（没配凭据）—— 永远不会变
	//   asleep       车在休眠 —— **正常状态**，等它醒来就更新
	//   unauthorized 授权失效 —— 一次性 token 过期，**不会自愈**，要人工重新授权
	//   unreachable  云端故障 —— 会自愈（退避重试中）
	//
	// 不分开的后果：「授权失效」被说成「稍后自动重试」——
	// 而一次性 token **永远重试也不会成功**，锁车与实时胎压会静默停更。
	FleetState string `json:"fleet_state"`

	// v0.8.5 新增：实时胎压（来源 Tesla Fleet API 的 vehicle_state，后台轮询后缓存）
	//
	// ⚠️ 与上面的 tpms_fl/fr/rl/rr 是**两个来源，不要互相覆盖**：
	//   - tpms_fl…   = TeslaMate 的稀疏采样（车开动/充电时才记，数小时才有一条）
	//   - tpms_live… = Fleet API 的实时值（车醒着时每 2 分钟一条，明显更鲜）
	// App 端：live 有值就用 live，没有才回退 tpms_fl…。
	//
	// 同样不能用 omitempty：nil 必须原样输出成 null，
	// 否则 App 分不清「没读到」和「读到 0」（0 bar 是不可能值）。
	TpmsLiveFL *float64   `json:"tpms_live_fl"`
	TpmsLiveFR *float64   `json:"tpms_live_fr"`
	TpmsLiveRL *float64   `json:"tpms_live_rl"`
	TpmsLiveRR *float64   `json:"tpms_live_rr"`
	TpmsLiveAt *time.Time `json:"tpms_live_at"` // 这批实时值的采集时刻

	// 实时胎压的告警判定（与服务端算好的 tpms_alert* 同口径，但只针对 live 值）。
	// TpmsLiveAlert 三态：true=有异常 / false=已知正常 / null=未知（没读到数据）。
	// 同样不用 omitempty：没数据时必须输出 null，让 App 区分「正常」和「不知道」。
	TpmsLiveAlert       *bool    `json:"tpms_live_alert"`
	TpmsLiveAlertWheels []string `json:"tpms_live_alert_wheels"` // 异常轮次，如 ["左后"]
	TpmsLiveAlertDetail string   `json:"tpms_live_alert_detail"` // 如 "左后 2.80 bar"
	TpmsLiveWarnWheels  []string `json:"tpms_live_warn_wheels"`  // 接近阈值的轮次（软告警）

	// ⚠️ **v0.81.0**：这批实时胎压的**数据来源**（telemetry / poll / 空 = 没有数据）。
	//
	//	两个来源都是真的，但**新鲜度的算法不同**：
	//	- telemetry = 车主动推（Fleet Telemetry）⇒ 车睡着时留「断线前的最后已知值」
	//	- poll      = 我们每 2 分钟去 Fleet API 拉的
	//
	//	⇒ 必须标出来，否则调用方会把「9 小时前的遥测值」当成「刚刚的轮询值」。
	TpmsSource string `json:"tpms_source"`

	// ⚠️ **v0.81.0**：开着哪几扇窗这批结论的**数据来源**（telemetry / poll / 空）。
	// 语义与 OpenWindows 一致（三态：nil=不知道 / 空数组=全关 / 列表=开着这些）。
	OpenWindowsSource string `json:"open_windows_source"`

	// ⚠️ **v0.194.0**：车窗结论是不是「**车断线前的最后已知值**」。
	//
	// true ⇒ 车现在离线 ⇒ 这个值**可能已经变了**（用户后来关了窗，
	// 而服务端还拿着断线前的「开着」当事实）⇒ **不许当现在的状态**。
	//
	// ⚠️ 与 LockedStale 同一族规矩（v0.193.0）⇒ 持续状态族统一由
	// continuousStateStale 判（服务端唯一一份）。
	OpenWindowsStale bool `json:"open_windows_stale"`

	// ⚠️ **v0.82.0**：开着的门 / 舱盖。
	//
	// 三态与 OpenWindows 完全一致：
	// nil = 不知道（没读到）/ 空数组 = 知道，全关 / 列表 = 开着这些。
	//
	// ⚠️ 「不知道」**不能**压成空数组 —— 那是「全关」，
	// 会让 App 显示「车门全关」而实际根本没读到。
	OpenDoors []string `json:"open_doors"`

	// ⚠️ **v0.82.0**：车门结论的**数据来源**（telemetry / poll / 空）。
	// 语义与 OpenWindowsSource 一致。
	DoorsSource string `json:"doors_source"`

	// ⚠️ **v0.195.0**：车门结论是不是「**车断线前的最后已知值**」。
	//
	// true ⇒ 车现在离线 ⇒ 这个值**可能已经变了**（用户后来关了门）
	// ⇒ **不许当现在的状态**（与 OpenWindowsStale / LockedStale 同一族规矩）。
	OpenDoorsStale bool `json:"open_doors_stale"`

	// ⚠️ **v0.82.0**：哨兵模式。
	//
	// SentryState 是**归一化状态词**：
	//
	//	off / idle / armed / aware / panic / quiet —— 遥测侧，
	//	      直接用官方 `enum SentryModeState` 的枚举名（小写）
	//	on        —— 轮询侧只能分辨「开 / 关」（中国区实测是布尔）
	//	unsupported —— 这台车不支持哨兵
	//	unknown   —— 车自己说「不知道」
	//
	// ⚠️ 空串 = **完全没读到**（两个来源都没有）；
	// "unknown" = 车报告的状态未知 ⇒ 两者都**不能**当成「未开启」。
	SentryState string `json:"sentry_state"`
	// SentryText 给用户看的中文（认不出来不编 ⇒ 摊「状态未知」）。
	SentryText string `json:"sentry_text"`
	// SentrySource 这批结论的来源（telemetry / poll / 空）。
	SentrySource string `json:"sentry_source"`
	// ⚠️ **v0.195.0**：哨兵结论是不是「**车断线前的最后已知值**」。
	//
	// true ⇒ 车现在离线 ⇒ 这个值**可能已经变了**（车睡着时可能被人动过）
	// ⇒ **不许当现在的状态**（与 LockedStale / OpenWindowsStale 同一族规矩）。
	SentryStale bool `json:"sentry_stale"`
	// SentryAt 这批结论的**采集时刻**（两个来源里更晚的那个）。
	SentryAt *time.Time `json:"sentry_at"`
	// ⚠️ **v0.168.0**：哨兵**警报**是否触发（true = 有人在动车 / 车被撬）。
	// 判定只在服务端做一次（ADR #38）⇒ 推送脚本与 Hermes 都只读这个布尔。
	SentryAlarm bool `json:"sentry_alarm"`

	// ⚠️ **v0.82.0**：这一组安全状态（车窗 / 车门 / 哨兵）里**最旧**的采集时刻。
	//
	// ⚠️ 为什么取**最旧**：一组里只要有一项是旧的，整组就不能说成「都是新的」。
	//
	// 这是「车睡着了 9 小时，broker 上留着断线前的最后已知值」那类场景的
	// **时间诚实**出口 —— App 据它决定要不要提示「这是旧值」。
	VehicleSafetyAt *time.Time `json:"vehicle_safety_at"`

	// ⚠️ **v0.88.0**：座舱状态（空调 / 座椅加热 / 方向盘加热）。
	//
	//	**每个可空字段 nil = 没读到**，≠「关」（ADR #25）。
	Cabin CabinState `json:"cabin"`

	// v0.7.0 新增：服务端算好的告警判定（唯一事实源，App 与推送脚本共用）
	// 详见 alerts.go —— 阈值与判定逻辑只在服务端实现一次。
	TpmsAlert       bool     `json:"tpms_alert"`
	TpmsAlertWheels []string `json:"tpms_alert_wheels"` // 如 ["左后"]
	TpmsAlertDetail string   `json:"tpms_alert_detail"` // 如 "左后 2.80 bar"
	TpmsMinBar      float64  `json:"tpms_min_bar"`      // 正常范围下限（供 App 展示，避免两边各写一份）
	TpmsMaxBar      float64  `json:"tpms_max_bar"`      // 正常范围上限
	// TpmsOutlierDelta 单胎离群差（比四轮中位数低这么多算漏气）。
	// ⚠️ **v0.234.0（ADR #150）**：下面这几个阈值是**生效值**
	// （默认值 ＋ 车主的配置）⇒ 不配置时与现行阈值完全一致。
	TpmsOutlierDelta float64 `json:"tpms_outlier_delta"`
	DataAgeHours     int     `json:"data_age_hours"` // 数据距今多少小时
	DataStale        bool    `json:"data_stale"`     // 数据是否已过期（超过 DataStaleHours）
	// ⚠️ v0.9.0：新增「注意」级阈值。
	// 原来 App 自己按 6 小时 / 24 小时两档判断，而服务端 DataStaleHours=24
	// 才是唯一事实源 —— 两边各写一份阈值，改一边就打架。
	// 现在两档都在服务端算（DataWarnHours / DataStaleHours），App 只读结果。
	DataWarn bool `json:"data_warn"` // 数据已超过「注意」阈值（未过期）
	// DataWarnHours / DataStaleHours 两档阈值的**生效值**（App 展示口径用）。
	DataWarnHours  int `json:"data_warn_hours"`
	DataStaleHours int `json:"data_stale_hours"`

	// ⚠️ **v0.162.0**：「低电量」的判定与阈值**只在服务端一份**（ADR #38 / #41）。
	//
	// 原来 App 自己在客户端按 soc < 20 / soc < 10 判（ui/Widgets.kt 三处）
	// ⇒ 阈值写死在客户端 ⇒ 改一边就打架；而且**飞书那边一条低电量提醒都没有**。
	//
	// ⚠️ 阈值也一起下发：App 只读结果，老服务端没有这些字段时才用客户端兜底。
	LowBatterySoc       int  `json:"low_battery_soc"`        // 低电量阈值（SOC %）
	LowBatterySevereSoc int  `json:"low_battery_severe_soc"` // 严重偏低阈值（SOC %）
	LowBattery          bool `json:"low_battery"`            // 电量低（此刻不在充电）
	LowBatterySevere    bool `json:"low_battery_severe"`     // 电量严重偏低
	// LowBatteryParked 低电量 ＋ **停着不动**（飞书那条提醒用；App 角标不用它）。
	LowBatteryParked bool `json:"low_battery_parked"`
	// LowBatteryParkedAgeHours 「停着不动」的数据年龄门槛（生效值，单位小时）。
	LowBatteryParkedAgeHours int `json:"low_battery_parked_age_hours"`

	// ⚠️ v0.9.0：Fleet API 后台轮询的健康状态。
	//   FleetError  非空 = 轮询失败原因（空 = 正常）
	//   FleetLastOK 最近一次成功拉取的时刻
	// App 用它区分「车真没锁」和「这会儿没取到数据」——
	// 失败时我们**保留**上次已知的锁车状态（宁可给一个带时间戳的旧值，
	// 也不给「未知」），并把原因告诉用户。
	FleetError  string     `json:"fleet_error"`
	FleetLastOK *time.Time `json:"fleet_last_ok"`

	ActiveCharge *ActiveCharge `json:"active_charge,omitempty"`
	ActiveDrive  *ActiveDrive  `json:"active_drive,omitempty"`

	// ⚠️ **v0.218.0**：「车此刻在动吗」—— 服务端**唯一一份**判定（api/moving.go）。
	//
	// true = 在动 / false = 停着 / **nil = 不知道**（采集器在行驶中断了）。
	//
	// ⚠️ 与上面的 [ActiveDrive]（「有没有进行中的行程」）**不是同一件事**：
	//   行程是「车睡着才闭合」的 ⇒ 车**停着**也可能「有进行中的行程」
	//   （实测 2026-12-06 12:07 车停下，那一趟直到采集器收工才闭合）。
	//   而「车窗未关」那条提醒要的是**物理上停着** ⇒ 用这一个。
	//
	// 不用 omitempty：没有就输出 null ⇒ 调用方能区分「停着」与「不知道」。
	MovingNow *bool `json:"moving_now"`

	// ⚠️ **v0.78.0：这次充电到底怎么了**。
	//
	// 旧版通知里充电结束**一律**说「✅ 充电完成」，
	// 而实测本机最近一次只充到 80%（上限 100%）——
	// **假成功**。现在由服务端算好结局（见 charge_outcome.go），
	// App / 推送脚本 / Hermes 工具都只读这一份，不各写一套口径。
	//
	// nil = 没东西可说（既没有进行中的充电，也没有任何已结束的会话）。
	ChargeOutcome *ChargeOutcome `json:"charge_outcome,omitempty"`

	// ⚠️ **v0.222.0**：「充电停住了」—— 进行中的会话，**车端已经不充了**。
	//
	// 「还在充吗」历来只看 DB 里那条会话闭没闭合 ⇒ 车端早就不充了，
	// App 照样印绿色的「充电中」⇒ **假现状**（同一屏两句话）。
	//
	// 这里给一条**服务端唯一**的判定（api/charge_stall.go）：
	// nil = 没有这回事（正常在充 / 不在充 / 判不出来）⇒ App 不显示、飞书不推。
	ChargeStall *ChargeStall `json:"charge_stall,omitempty"`

	// ⚠️ **v0.79.0：故障码（遥测）**。
	//
	// 故障码（`BMS_*` / `DI_*` / `VCFRONT_*` / `CP_*`）**只能**从 Fleet Telemetry 拿 ——
	// `vehicle_data` 端点里根本没有这些字段。
	//
	// ⚠️ **永远给这个字段**（不 omitempty）：App 必须能区分三件事：
	//   1. 有活跃故障码      → 显示故障码卡
	//   2. 遥测接上了、没告警 → 不显示卡（装饰宁删勿留）
	//   3. 遥测**从未**接上   → 显式说「故障码暂无数据」
	// 把 3 渲染成 2 就是**假安全** —— 车真出问题时用户以为一切正常。
	Telemetry *TelemetryStatus `json:"telemetry"`
}

// TelemetryStatus 遥测块（v0.79.0）。
//
// 事实源在 api/telemetry.go —— App / 推送脚本 / Hermes 都只读这一份。
type TelemetryStatus struct {
	// Connected 车端**此刻**是否连着我们的遥测接收端。
	Connected bool `json:"connected"`
	// EverConnected 遥测流**曾经**接上过吗（查库里的历史，跨重启有效）。
	EverConnected bool `json:"ever_connected"`
	// ActiveAlerts 仍在持续的故障码数量 —— App 的**主角数字**。
	ActiveAlerts int `json:"active_alerts"`
	// TotalAlerts 收到过的故障码总数（含已结束的）。
	TotalAlerts int `json:"total_alerts"`
	// Alerts 故障码明细，活跃的排在最前。
	Alerts []telemetryAlertView `json:"alerts"`
	// Stream 遥测流自身的健康度（broker 连没连、收到多少条）。
	Stream telemetryStreamView `json:"stream"`
	// Hint 遇到**不认识**的码时给用户的下一步指引（不解释原因，只指路）。
	Hint string `json:"hint,omitempty"`
	// UpdatedAt 库里最后一条遥测数据的时间。
	//
	// ⚠️ 不用 omitempty —— 没有就输出 null，
	//    让 App 能区分「还没有遥测数据」与「这个字段没传」。
	UpdatedAt *time.Time `json:"updated_at"`
	// Error 读取遥测数据本身出了什么问题（不是车的故障，是我们的故障）。
	//
	// 空串 = 一切正常 ⇒ 不输出这个键（不让 App 以为出事了）。
	Error string `json:"error,omitempty"`
}

type ActiveCharge struct {
	ChargeID     int       `json:"charge_id"`
	StartedAt    time.Time `json:"started_at"`
	EnergyAdded  *float64  `json:"energy_added_kwh"`
	ChargerPower *int      `json:"charger_power_kw"`
	ChargerVolt  *int      `json:"charger_voltage"`
	CurrentAmps  *int      `json:"charger_current"`
	Phases       *int      `json:"charger_phases"`
	FastCharger  *bool     `json:"fast_charger_present"`
	SocNow       *int      `json:"battery_level"`
}

type ActiveDrive struct {
	DriveID   int       `json:"drive_id"`
	StartedAt time.Time `json:"started_at"`
}

type Drive struct {
	ID          int        `json:"id"`
	StartDate   time.Time  `json:"start_date"`
	EndDate     *time.Time `json:"end_date"`
	DurationMin *int       `json:"duration_min"`
	Distance    *float64   `json:"distance_km"`
	StartPlace  *string    `json:"start_place"`
	EndPlace    *string    `json:"end_place"`
	// ⚠️ **v0.31.0：归一后的地点标识。**
	//
	// 形如 `g1`（围栏 1）或 `a71`（归一后的地址 71）。
	// 实测「永丰社区」与「新湖路」相距 **300 米**（同一个小区，被地理编码拆成两个地址），
	// 原来 App 把 6227 公里的**往返**显示成「永丰社区 → 新湖路」的**单程** ——
	// 客户端靠这两个 key 相等与否判断「是不是回到了同一个地方」。
	StartPlaceKey *string  `json:"start_place_key"`
	EndPlaceKey   *string  `json:"end_place_key"`
	StartSoc      *int     `json:"start_soc"`
	EndSoc        *int     `json:"end_soc"`
	EnergyKwh     *float64 `json:"energy_kwh"`
	WhPerKm       *float64 `json:"wh_per_km"`
	SpeedMax      *int     `json:"speed_max"`
	OutsideTemp   *float64 `json:"outside_temp_avg"`
	OdoStart      *float64 `json:"odometer_start"`
	OdoEnd        *float64 `json:"odometer_end"`
	// v0.1.2 新增
	AvgSpeedKph     *int     `json:"avg_speed_kph"`
	AscentM         *int     `json:"ascent_m"`
	DescentM        *int     `json:"descent_m"`
	InsideTempAvg   *float64 `json:"inside_temp_avg"`
	PowerMaxKw      *int     `json:"power_max_kw"`
	PowerMinKw      *int     `json:"power_min_kw"`
	StartRatedKm    *float64 `json:"start_rated_range_km"`
	EndRatedKm      *float64 `json:"end_rated_range_km"`
	StartIdealKm    *float64 `json:"start_ideal_range_km"`
	EndIdealKm      *float64 `json:"end_ideal_range_km"`
	StartGeofence   *string  `json:"start_geofence"`
	EndGeofence     *string  `json:"end_geofence"`
	HasSupercharger bool     `json:"has_supercharger"`
	// v0.7.1 新增：行程终点附近是否发生过充电（含交流慢充）。
	// has_supercharger 只表示「终点附近有直流快充」，两者语义不同，别混用。
	ChargeAfterTrip bool `json:"charge_after_trip"`
	// ⚠️ **v0.219.0**：高德兜底地名（**未导出 ⇒ 不进 JSON**）。
	//
	// 这是「TeslaMate 自己没解析出地名」时的**兜底**（见 api/place_cache.go）：
	// 合并进 [StartPlace] / [EndPlace] 之后，**对外的 JSON 一个字都不变**
	// ⇒ App 零改动就能显示地名。
	startPlaceFallback *string
	endPlaceFallback   *string
	// ⚠️ **v0.219.0**：兜底地点的**身份键**（'p' ＋ 坐标）。
	// ⚠️ 「有名字必有键」是不变式（v0.160.0）⇒ 兜底给了名字就得给键。
	startPlaceFallbackKey *string
	endPlaceFallbackKey   *string
}

// CostSummary 一个时间窗口内的充电成本构成。
//
// ⚠️ v0.25.0（第 16 轮充电成本专家 P0-2 / P1-7）。
//
// 度数一律是**网侧送出**（`charge_energy_used`）而不是充入电池 ——
// 桩是按它送出去的度数收费的，实测两者差 6.79%。
type CostSummary struct {
	// 公共桩（直流）网侧度数
	DcUsedKwh float64 `json:"dc_used_kwh"`
	// ⚠️ **v0.31.0：这里的注释原来写「家充（交流）」，是错的。**
	//
	// v0.30.0 起「家充」有了**真凭据**（充电围栏），就是下面的 [HomeUsedKwh]。
	// 而 [AcUsedKwh] 是**全部交流**（含没有围栏归属的异地交流）。
	//
	// 字段名与注释互相矛盾，正是「交流 ⇒ 家充」这个误读的源头 —— 订正。
	AcUsedKwh float64 `json:"ac_used_kwh"`
	// 公共桩场次
	DcSessions int `json:"dc_sessions"`
	// 交流场次（**不是**家充场次 —— 家充场次见 [HomeSessions]）
	AcSessions int `json:"ac_sessions"`
	// 公共桩总时长（分钟）—— 按分钟计服务费时用它
	DcMinutes float64 `json:"dc_minutes"`
	// 交流总时长（分钟）（**不是**家充时长 —— 家充时长见 [HomeMinutes]）
	AcMinutes float64 `json:"ac_minutes"`

	// ⚠️ **v0.30.0（第 19 轮财务评审 P0-3）：围栏命中的「真家充」。**
	//
	// 这是 [AcUsedKwh] 的**子集**：交流 ∧ 有 `geofence_id` 归属。
	// 没有围栏归属的交流度数 = `AcUsedKwh − HomeUsedKwh`，
	// 客户端要用它按「公共/其它交流」价算 —— 不能重复计数。
	//
	// ⚠️ 本机实测：78 场充电的 `geofence_id` **全为 NULL**，
	// 而「家」围栏是 2026-10-25 才建的（在全部数据之后），
	// 所以历史窗口的 `home_used_kwh` 恒为 0 —— 这是**事实**，不是 bug。
	// 今后 TeslaMate 会给新会话回填围栏，这个数才会起来。
	HomeUsedKwh float64 `json:"home_used_kwh"`
	// 围栏命中的家充场次
	HomeSessions int `json:"home_sessions"`
	// 围栏命中的家充总时长（分钟）
	HomeMinutes float64 `json:"home_minutes"`

	// ⚠️ **v0.31.0（第 20 轮费用复审 P0-1）：行驶里程的两个分母。**
	//
	// - [KmDrives]：`sum(drives.distance)` —— App 记录到的行驶里程。
	// - [KmOdometer]：里程表在窗口内的**跨度**（MAX − MIN）——
	//   它**包含**「两趟行程之间的遥测断档」里车真的开过的那些公里。
	//
	// 实测两者差 **1459.62 公里（16.71%）**，且**全部断档都发生在 2026-10-01 之前** ——
	// 所以「今天 / 7 天 / 本月」三段两者几乎相等（差 0.10%~0.12%），
	// 而「1 年」段差 16.71%。
	//
	// 因此「每公里成本」在长窗口上是一个**区间**：费用 ÷ 里程表（下界）~ 费用 ÷ 行驶里程（上界）。
	// 客户端据此显示区间，不显示点值。
	KmDrives   float64 `json:"km_drives"`
	KmOdometer float64 `json:"km_odometer"`
}

// SocProfilePoint 剖面上的一个点（真实逐公里 SOC）。
//
// ⚠️ v0.24.0（长途充电规划专家 P0-2）：
// 原来 App 的线路余量剖面只有 2~6 个点，中间是**直线插值** ——
// 山区长途（爬升 1500~2600 m）误差实测达 **13 公里**：
// 真实跌破 20% 保底在第 244 公里，插值算出来是 231 公里。
// 用户按 231 公里规划，到 244 公里时电已经见底 —— 会导致危险决策。
//
// 数据本来就在库里（positions 162 万点，采样中位 0.251 秒），
// 现在按**里程 5 公里**分箱取 battery_level 中位数。
// 独立端点 `GET /api/v1/drives/{id}/soc_profile`。
type SocProfilePoint struct {
	Km  float64 `json:"km"`
	Soc float64 `json:"soc"`
}

// ⚠️ v0.26.0：**整条路线**的逐公里 SOC 剖面（多趟行程拼成一条）。
//
// 一次长途旅程是被充电切成很多段的（开 300 km → 充 → 再开 200 km → …），
// App 想画的是**一条连续的余量曲线**，不是七八张互不相干的碎片。
// 端点：`GET /api/v1/cars/{car_id}/route_profile?drive_ids=1,2,3&step_km=5`。
type RouteProfile struct {
	// TotalKm 整条路线的里程跨度 = 最远一段的终点里程 − 最早一段的起点里程。
	//
	// ⚠️ 为什么不是「各段里程之和」：
	//   各段之和**不含中间充电时停的那段路**（可能是几十公里），
	//   而采样点的相对 km 是按**里程表**换算的，
	//   用「各段之和」当横轴长度会把曲线尾巴画到轴外面去。
	//   跨度才是采样点横轴的真实长度。
	TotalKm float64 `json:"total_km"`
	// ⚠️ **v0.31.0：整条路线的毛爬升 / 毛下降 / 净爬升（米）。**
	//
	// 毛爬升 = 各段 ascent 之和；净爬升 = 毛爬升 − 毛下降。
	//
	// ⚠️ **净爬升可以是负的**：实测那条 6227 公里的川藏滇线
	// 毛爬升 51,804 米、毛下降 62,554 米、**净爬升 −750 米**
	// （终点比起点低 750 米）—— 所以**不能用净爬升**做能耗修正，
	// 必须「上坡按毛爬升算、下坡按毛下降抵扣」。
	AscentM    int `json:"ascent_m"`
	DescentM   int `json:"descent_m"`
	NetAscentM int `json:"net_ascent_m"`
	// Legs 参与这条路线的各段，按 App 传入的行驶顺序。
	Legs []RouteProfileLeg `json:"legs"`
	// Points 整条路线上的采样点，按 km 升序。
	Points []RouteProfilePoint `json:"points"`
}

// RouteProfileLeg 一段行程在整条路线里的位置。
type RouteProfileLeg struct {
	DriveID int `json:"drive_id"`
	// StartKm / EndKm / DistanceKm 绝对里程（公里表读数）与本段里程
	StartKm    float64 `json:"start_km"`
	EndKm      float64 `json:"end_km"`
	DistanceKm float64 `json:"distance_km"`
	// KmOffset 本段起点相对**整条路线起点**的公里数
	// = 本段起点里程 − 各段起点里程的最小值。
	//
	// ⚠️ 它保证**正好落在本段第一个采样点上**，
	// 这样 App 把段边界和曲线对齐时不会错位。
	KmOffset float64 `json:"km_offset"`
	// ⚠️ **v0.31.0：这一段的爬升 / 下降（米）。**
	//
	// 口径 = `drives.ascent` / `drives.descent`（原样，不去噪）。
	// 实测 drives.ascent == 相邻点正高差之和（439/439 逐条精确相等）。
	//
	// ⚠️ 含 GPS 量化噪声：长途大段偏差只有 0.8%~2.3%，
	// 短途行程中位虚高 17.1% —— **只适合长途场景**。
	AscentM  int `json:"ascent_m"`
	DescentM int `json:"descent_m"`
}

// RouteProfilePoint 路线上的一个 SOC 采样点。
//
// 口径和 SocProfilePoint 一致：段内按 step_km 分桶取 battery_level 的中位数。
type RouteProfilePoint struct {
	Km  float64 `json:"km"`
	Soc float64 `json:"soc"`
}

// ⚠️ **v0.33.0（第 20 轮爬升能耗建模评审）：本车的爬升能耗系数。**
//
// 端点：`GET /api/v1/cars/{car_id}/climb_model?min_km=20`。
//
// ## 用途
//
// 「爬升修正」原来在客户端是 `if (ascentM >= 200) 1.05 else 1.0` ——
// **二值饱和**（200 m 与 2,571 m 同价）而且是**乘性**。
// 实测证明必须是**加性**：重力位能 m·g·h 是**绝对量**，与车速无关。
//
// ## 两个系数要分开看
//
//   - [CUpWhPerM]：上坡每米多耗的电（Wh/m）。实测约 **6.4**，
//     隐含传动效率约 **78%** —— 落在物理区间内，可宣称「本车实测」。
//   - [CRegenWhPerM]：下坡每米回充抵扣（Wh/m）。实测约 **3.4**，
//     但纯下坡样本只有 5 趟 → [CRegenTrustworthy] = false，
//     客户端应改用 [ConservativeCRegen]（分裂半下界，偏保守）。
//
// ⚠️ **净爬升（毛爬升 − 毛下降）不能用于修正** ——
// 实测那条 6227 公里的线毛爬升 51,791 米但净爬升只有 +3,278 米。
type ClimbModel struct {
	// 上坡每米的额外耗电（Wh/m，正数）
	CUpWhPerM float64 `json:"c_up_wh_per_m"`
	// 下坡每米的回充抵扣（Wh/m，正数）
	CRegenWhPerM float64 `json:"c_regen_wh_per_m"`
	// 上坡系数的隐含传动效率（m·g ÷ 系数）
	ImpliedEtaUp float64 `json:"implied_eta_up"`
	// 回充系数的隐含效率
	ImpliedEtaRegen float64 `json:"implied_eta_regen"`
	// 参与拟合的行程数
	NDrive int `json:"n_drive"`
	// 「纯上坡」行程数（坡度 ≥5 m/km 且另一侧 ≤1.5 m/km）
	NPureUp int `json:"n_pure_up"`
	// 「纯下坡」行程数
	NPureDown int `json:"n_pure_down"`
	// 毛耗电回归的 R²
	R2Gross float64 `json:"r2_gross"`
	// 回充回归的 R²
	R2Regen float64 `json:"r2_regen"`
	// 分裂半得到的 c_up（两个半样本各拟合一次）
	SplitHalfCUp []float64 `json:"split_half_c_up"`
	// 分裂半得到的 c_regen
	SplitHalfCRegen []float64 `json:"split_half_c_regen"`
	// 拟合用的最小行程里程（km）
	MinKm float64 `json:"min_km"`
	// 上坡系数能否宣称「本车实测」
	CUpTrustworthy bool `json:"c_up_trustworthy"`
	// 回充系数能否宣称「本车实测」
	CRegenTrustworthy bool `json:"c_regen_trustworthy"`
	// ⚠️ 回充系数的**保守取值**（不可信时取分裂半下界 → 少抵扣回充 → 偏安全）
	ConservativeCRegen float64 `json:"conservative_c_regen"`
	// 方法说明
	Method string `json:"method"`
	// 警告说明
	Caveat string `json:"caveat"`
	// 隐含效率的物理前提
	ImpliedEtaNote string `json:"implied_eta_note"`

	// ⚠️ **v0.36.0（第 21 轮口径审计 P1-6）：标准误与 95% 置信区间。**
	//
	// 原来只上报**分裂半**（两半样本各拟合一次）—— 但分裂半只是**一次**实现，
	// **不是估计量方差**：c_up 的分裂半是 ±2.3%，而真实抽样不确定度是 **±14.5%**。
	// 只报分裂半会让读者以为精度好 6 倍。
	CUpSE      float64   `json:"c_up_se"`
	CRegenSE   float64   `json:"c_regen_se"`
	CUpCI95    []float64 `json:"c_up_ci95"`
	CRegenCI95 []float64 `json:"c_regen_ci95"`

	// ────────────────────────────────────────────────────────────
	// ⚠️ **v0.34.0（第 21 轮口径审计 P0-2 + 独立复算）：标定法口径的新系数。**
	//
	// 上面那套（c_up / c_regen）是**车轮功率毛耗电**口径，
	// 而客户端的能耗底档是**标定法净值**口径 —— **两者不同源**，
	// 混用会造成三重重复计量（回充扣两次、该档典型爬升算两次、
	// 同段既上又下时给 (c_up−c_regen)×grade）。
	//
	// 实测偏差：旧口径公式比真实能耗**高估 +12.08%**，
	// 在「到站电量 vs 20% 保底线」上造成 **4 次结论翻转**；
	// 新口径偏差 **−0.84%**、**0 次翻转**。
	//
	// 客户端**只准用**下面这套（[Basis] 必须等于 calib_net）。
	// ────────────────────────────────────────────────────────────

	// 口径标记：固定 "calib_net"（标定法净值，与能耗底档同源）。
	// 客户端据此拒绝使用旧口径的系数。
	Basis string `json:"basis"`
	// 标定法口径的上坡系数（Wh/m，正数 = 上坡每米多耗）
	CUpCalibNet float64 `json:"c_up_calib_net_wh_per_m"`
	// 标定法口径的下坡系数（Wh/m，正数 = 下坡每米回充抵扣）
	CRegenCalibNet float64 `json:"c_regen_calib_net_wh_per_m"`
	// 上面两个系数的标准误（抽样不确定度）
	CUpCalibNetSE    float64 `json:"c_up_calib_net_se"`
	CRegenCalibNetSE float64 `json:"c_regen_calib_net_se"`
	// 上面两个系数的 95% 置信区间（[下界, 上界]）
	CUpCalibNetCI95    []float64 `json:"c_up_calib_net_ci95"`
	CRegenCalibNetCI95 []float64 `json:"c_regen_calib_net_ci95"`
	// 参与标定法拟合的行程数
	NCalib int `json:"n_calib"`
	// 标定法回归的 R²
	R2Calib float64 `json:"r2_calib"`
	// 每个车速档的**典型坡度**（delta 基准）
	TypicalGrade []TypicalGrade `json:"typical_grade"`
}

// ⚠️ **v0.34.0：某个车速档的典型坡度（delta 基准）。**
//
// 口径：该档**所有**可用趟次的 `ascent/km`、`descent/km` 的**中位数**。
// 为什么必须要它：能耗底档是该档趟次的中位数，**已经包含**该档的典型爬升；
// 用绝对坡度等于把典型值再叠一遍。delta 形式在「该段坡度 = 该档典型坡度」时
// 修正恰好为 0，**结构上不可能**系统性抬高。
type TypicalGrade struct {
	// 档位下界（km/h）
	MinKph int `json:"min_kph"`
	// 档位上界（km/h）；末档为 0 表示开区间
	MaxKph int `json:"max_kph"`
	// 典型上坡坡度（m/km）
	GradeUpTyp float64 `json:"grade_up_typ_m_per_km"`
	// 典型下坡坡度（m/km）
	GradeDownTyp float64 `json:"grade_down_typ_m_per_km"`
	// 该档样本数
	N int `json:"n"`
}

// ⚠️ v0.27.0：**驾驶风格画像**（最近 N 趟行程的评分 + 汇总）。
//
// 端点：`GET /api/v1/cars/{car_id}/driving_profile?limit=30`。
//
// 为什么要有这个端点：`/drives` 给的是「这趟开了多远、多久」，
// 但**开得急不急、是不是夜里开、能耗高不高**这些「驾驶风格」信息
// 一次都没给过 —— 而这恰恰是用户最想知道的（「我这车到底费不费油」）。
//
// 所有阈值都随 params 一起下发：分数是**有口径的**，
// 用户可以自己核对服务端是怎么算的，不必相信一个神秘数字。
type DrivingProfile struct {
	Drives  []DrivingProfileDrive `json:"drives"`
	Summary DrivingProfileSummary `json:"summary"`
	Params  DrivingProfileParams  `json:"params"`
}

// DrivingProfileDrive 一趟行程的驾驶风格画像。
//
// ⚠️ 所有比率都保留 1 位小数：这些数是要给人看的，
// 小数点后面拖 8 位只会让人怀疑服务端在乱算。
type DrivingProfileDrive struct {
	DriveID     int       `json:"drive_id"`
	StartDate   time.Time `json:"start_date"`
	DistanceKm  float64   `json:"distance_km"`
	DurationMin int       `json:"duration_min"`
	// Score 驾驶风格分（0~100，越高越好）。
	//
	// ⚠️ 它是**扣分制**：100 分满分，按「急刹车 / 急加速 / 超速 / 能耗 / 夜驾」五项扣。
	// 扣分上限写死（30/20/20/15/15 = 最多扣 100 分），所以分数永远不会跑出 0~100。
	Score float64 `json:"score"`
	// HardBrake / HardAccel 2 秒窗口内速度落差达到 ±20 km/h 的次数
	HardBrake int `json:"hard_brake"`
	HardAccel int `json:"hard_accel"`
	// BrakePer100Km / AccelPer100Km 每 100 公里的急刹车 / 急加速次数
	BrakePer100Km float64 `json:"brake_per_100km"`
	AccelPer100Km float64 `json:"accel_per_100km"`
	// NightPct 这趟行程里在夜间（22:00~06:00）的比例（%）
	NightPct float64 `json:"night_pct"`
	// OverSpeedPct 这趟行程里速度超过 120 km/h 的时间比例（%）
	OverSpeedPct float64 `json:"over_speed_pct"`
	// WhPerKm 每公里耗电（Wh/km），由车轮功率梯形积分算出来（**净值**，下坡回充会抵扣）
	WhPerKm float64 `json:"wh_per_km"`
	// ⚠️ v0.29.0：WhPerKmGross 每公里**毛耗电**（Wh/km，不含回充抵扣）
	// —— 评分里的「能耗」项用它，净值会被下坡拉出假象（下坡白送分）
	WhPerKmGross float64 `json:"wh_per_km_gross"`
	DescentM     int     `json:"descent_m"`
	AscentM      int     `json:"ascent_m"`
}

// DrivingProfileSummary 最近 N 趟行程的汇总。
//
// ⚠️ 中位数和均值都给：均值会被一趟「狂踩刹车」拉飞，
// 中位数才代表「我平时到底开成什么样」。
type DrivingProfileSummary struct {
	DriveCount      int     `json:"drive_count"`
	TotalKm         float64 `json:"total_km"`
	AvgScore        float64 `json:"avg_score"`
	MedianScore     float64 `json:"median_score"`
	HardBrakeTotal  int     `json:"hard_brake_total"`
	HardAccelTotal  int     `json:"hard_accel_total"`
	NightPctAvg     float64 `json:"night_pct_avg"`
	OverSpeedPctAvg float64 `json:"over_speed_pct_avg"`
	WhPerKmMedian   float64 `json:"wh_per_km_median"`
	// ⚠️ v0.29.0：WhPerKmMedianGross 毛耗电中位（不含回充抵扣）—— App 展示用这个
	WhPerKmMedianGross float64 `json:"wh_per_km_median_gross"`
}

// DrivingProfileParams 服务端这次用的**全部**阈值。
//
// ⚠️ 为什么必须下发：分数本身是「有口径的」，
// 用户要能看见「20 km/h/2s 算急刹车」这条线，否则这个分数就是个玄学数字。
type DrivingProfileParams struct {
	// HardEventThresholdKmhPer2s 判定急刹车/急加速的速度落差阈值（km/h / 2 秒）
	HardEventThresholdKmhPer2s int `json:"hard_event_threshold_kmh_per_2s"`
	// OverSpeedKph 超速判定线（km/h）
	OverSpeedKph int `json:"over_speed_kph"`
	// NightStartHour / NightEndHour 夜间时段（服务器时区的本地小时）
	NightStartHour int `json:"night_start_hour"`
	NightEndHour   int `json:"night_end_hour"`
	// MinDistanceKm 参与统计的最小行程里程（km），短途不计入
	MinDistanceKm float64 `json:"min_distance_km"`
	// Note 阈值来源的说明 —— 免得用户以为这些数是「拟合出来的精准模型」
	Note string `json:"note"`
}

type TrackPoint struct {
	Date      time.Time `json:"date"`
	Lat       float64   `json:"lat"`
	Lng       float64   `json:"lng"`
	MapLat    *float64  `json:"map_lat"`
	MapLng    *float64  `json:"map_lng"`
	Speed     *int      `json:"speed"`
	Power     *int      `json:"power"`
	Battery   *int      `json:"battery_level"`
	Elevation *int      `json:"elevation"`
}

type Charge struct {
	ID          int        `json:"id"`
	StartDate   time.Time  `json:"start_date"`
	EndDate     *time.Time `json:"end_date"`
	DurationMin *int       `json:"duration_min"`
	EnergyAdded *float64   `json:"energy_added_kwh"`
	EnergyUsed  *float64   `json:"energy_used_kwh"`
	Cost        *float64   `json:"cost"`
	StartSoc    *int       `json:"start_soc"`
	EndSoc      *int       `json:"end_soc"`
	Place       *string    `json:"place"`
	// ⚠️ **v0.31.0：归一后的地点标识**（形如 `g1` / `a71`）。
	//
	// 客户端的「同一个地方」判定以前用「名字 + 坐标四舍五入到 2 位小数」——
	// 而 300 米的两个点会被**舍入边界**劈开（22.57 / 22.58），
	// 于是同一个地方被算成两个。现在由服务端按**真实距离**聚类后下发。
	PlaceKey *string `json:"place_key"`
	// ⚠️ v0.24.0：**真实 POI 名**（「金田服务区」这种）。
	//
	// 原来只有 `place` —— 那是**反向地理编码的长串**
	//（「汕昆高速公路, 北庄, 宜州区, 河池市…」），
	// 而库里其实有 OSM 的原始 POI 名。用户要找的是「哪个服务区」，不是一段地址。
	PoiName *string `json:"poi_name"`
	// ⚠️ **v0.36.0（第 21 轮一线车主复审 P1-2）：地址的人类可读标签。**
	//
	// 没有 POI 名时的回退。第一段是**路名**时带上第二段（地名），
	// 因为「G227;G318」在地图上根本搜不到，而「G227;G318 更登亚批社区」能。
	PlaceLabel *string `json:"place_label"`
	// POI 类型（services / charging_station / fuel …）
	PoiType *string `json:"poi_type"`
	// ⚠️ v0.24.0：**是不是特斯拉超充** ——
	// 官方 App 的核心区分（超充 / 国标直流 / 交流），
	// 原来只有「直流 / 交流」两档，用户没法判断「这个桩是不是超充」。
	IsTeslaSC bool     `json:"is_tesla_sc"`
	MapLat    *float64 `json:"map_lat"`
	MapLng    *float64 `json:"map_lng"`
	IsDC      bool     `json:"is_dc"`
	// v0.1.2 新增
	GeofenceName *string  `json:"geofence_name"`
	StartRangeKm *float64 `json:"start_range_km"` // start_rated_range_km
	EndRangeKm   *float64 `json:"end_range_km"`   // end_rated_range_km
	StartOdoKm   *float64 `json:"start_odometer_km"`
	EndOdoKm     *float64 `json:"end_odometer_km"`
	PeakPowerKw  *int     `json:"peak_power_kw"`
	AvgPowerKw   *int     `json:"avg_power_kw"`
	// ⚠️ v0.21.0：**时间加权**平均功率（kW）—— 真正的「这个桩平均能跑多少 kW」。
	//
	// `avg_power_kw` 是**按采样点数**的算术平均，而采样间隔不均匀
	// （高功率段 5 秒一个点、掉功率段几十秒一个点），所以它**系统性高估**（实测 18%~50%）。
	// 它是「从 X% 充到 80% 约 N 分钟」的唯一来源 ——
	// 功率高估 45% 就意味着**等待时间低估 31%**。
	//
	// 保留旧字段是为了兼容旧客户端；新代码请用这个。
	AvgPowerKwTrue *int     `json:"avg_power_kw_true"`
	PeakVoltage    *int     `json:"peak_voltage"`
	AvgVoltage     *int     `json:"avg_voltage"`
	PeakCurrent    *int     `json:"peak_current"`
	AvgCurrent     *int     `json:"avg_current"`
	StartOutsideT  *float64 `json:"start_outside_temp"`
	EndOutsideT    *float64 `json:"end_outside_temp"`
	StartIndoorT   *float64 `json:"start_indoor_temp"`
	EndIndoorT     *float64 `json:"end_indoor_temp"`
	ChargerPhases  *int     `json:"charger_phases"`
	ChargerVolts   *int     `json:"charger_voltage"` // 末尾充电采样（最近一次）
	ChargerAmps    *int     `json:"charger_current"`
	// v0.5.0 新增
	OutsideTempAvg *float64 `json:"outside_temp_avg"`        // 充电全程平均车外温度
	CableType      *string  `json:"cable_type,omitempty"`    // GB_AC / GB_DC / Tesla
	ChargerBrand   *string  `json:"charger_brand,omitempty"` // fast_charger_brand
	LossPercent    *float64 `json:"loss_percent,omitempty"`  // (表计-充入)/表计 ×100
	// ⚠️ **v0.31.0（第 20 轮充电系统数据专家 P0-1）：本场「实测」从起始 SOC 充到 80% 的分钟数。**
	//
	// ## 口径
	//
	// - **来源**：`charges` 表逐点采样直读，**不是**任何模型折算。
	// - **起点**：本场 charges 表**第一个采样点**的 `battery_level`
	//   （不是 `cp.start_battery_level` —— 曲线可能中途才接上监控；
	//   实测本机 30 场有效样本全部与 `cp.start_date` 重合，但护栏必须留）。
	// - **终点**：**首个** `battery_level >= 80` 的采样点。
	// - **取值**：`floor((t80 - t0) / 60s)`，**截断取整**
	//   （与 Kotlin `Duration.toMinutes()` 一致，不是四舍五入）。
	// - **不可用时为 null**，原因见 [MeasuredUnavailableReason]。
	//
	// ## 为什么必须有它（v0.30.0 遗留的硬伤）
	//
	// 原来 App 的「充到 80% 约 N 分钟」是**线性折算**：
	// `needKwh ÷ (整场时间加权平均功率) × 60`。
	// 而直流桩在高 SOC 段会**降功率**（曲线是弯的）——
	// 整场平均功率被 80%→100% 的拖尾砍掉近一半：
	//
	// 实测 id=76：起始→80% 段实跑 **70.7 kW**，
	// 80%→100% 拖尾只有 **13.0 kW** 却占了 **57.6 分钟**（整场 94 分钟），
	// 整场时间加权平均只有 **37 kW** —— 用 37 kW 去外推 70 kW 的那一段 → 时间翻倍。
	//
	// 实测 30 组可比场次：高估中位 **+33%**，P75 **+72%**，最大 **+185%**；
	// 18/30 高估 >20%，13/30 高估 >50%，仅 4/30 低估。
	//
	// 这两个数曾**同时出现在同一张屏上**（详情页「约 63 分钟」与「实测 36 分钟」），
	// 差 **72%**，却没有任何一句话解释它们是两个口径。
	//
	// ⚠️ **与 [AvgPowerKwTrue] 是互补的，不是替代关系**：
	// `avg_power_kw_true` 回答「这个桩平均能跑多少 kW」，
	// 本字段回答「**这一次**真的花了多久」。两者都要留。
	// ⚠️ v0.31.0：**不加 omitempty** —— 字段必须**始终**出现（不可用时为 null）。
	// 否则「这个服务端没有这个字段」与「这个字段不可用」在客户端看起来一样。
	MeasuredMinutesTo80 *int `json:"measured_minutes_to_80"`
	// ⚠️ v0.31.0：本字段的**口径起点**（= 曲线首个采样点的 battery_level）。
	//
	// 必须随 [MeasuredMinutesTo80] 一起下发 ——
	// 不然用户会把它当成「从 0% 充到 80%」或「从本次到站电量充到 80%」，
	// 而实际起点是**曲线的第一个采样点**。
	MeasuredFromSoc *int `json:"measured_from_soc"`
	// ⚠️ v0.31.0：[MeasuredMinutesTo80] 为 null 时的**原因**（机器可读）。
	//
	// 取值：`start_soc_ge_80` / `never_reached_80` / `too_few_points` /
	//       `soc_regressed` / `too_fast` / `too_long`。
	// 服务端统计：78 场里 41 场没充到 80%、7 场起始就 ≥80%、
	// 有效实测仅 **30 场（38.5%）**。
	// 客户端据此决定显示什么文案 —— 而不是一律显示「—」。
	MeasuredUnavailableReason *string `json:"measured_unavailable_reason"`
	// ⚠️ **v0.219.0**：高德兜底地名（**未导出 ⇒ 不进 JSON**）。
	// 合并进 [Place] / [PlaceLabel] 之后，对外的 JSON 一个字都不变。
	placeFallback *string
	// ⚠️ **v0.219.0**：兜底地点的**身份键**（见 [Drive] 的同型注释）。
	placeFallbackKey *string
}

type CurvePoint struct {
	Date    time.Time `json:"date"`
	Battery *int      `json:"battery_level"`
	PowerKw *int      `json:"charger_power_kw"`
	Voltage *int      `json:"charger_voltage"`
	Current *int      `json:"charger_current"`
	Phases  *int      `json:"charger_phases"`
}

type StatsBucket struct {
	Start       string   `json:"start"`
	Km          float64  `json:"km"`
	Minutes     float64  `json:"minutes"`
	KwhUsed     float64  `json:"kwh_used"`
	WhPerKm     *float64 `json:"wh_per_km"`
	DriveCount  int      `json:"drive_count"`
	ChargeKwh   float64  `json:"charge_kwh"`
	DcKwh       float64  `json:"dc_kwh"`
	AcKwh       float64  `json:"ac_kwh"`
	Cost        float64  `json:"cost"`
	ChargeCount int      `json:"charge_count"`
}

type Stats struct {
	Granularity string         `json:"granularity"`
	Buckets     []*StatsBucket `json:"buckets"`
	Summary     *StatsBucket   `json:"summary"`
	// ⚠️ v0.21.0：**服务端分日用的时区**（如 "Asia/Shanghai"）。
	//
	// 服务端按这个时区分桶，App 的时间戳却按**手机时区**显示 ——
	// 对非该时区的用户，同一件事在时间轴与图表里会落到不同的日子。
	// 显式下发，客户端才能把话说准（「按北京时间分日」）。
	ServerTimezone string `json:"server_timezone"`
}

// ── 充电统计（区间）────────────────────────────────────────────────
//
// ⚠️ **v0.108.0（用户反馈 #27）**：充电记录页顶部的统计要能手动切区间
// （近 7 天 / 近 30 天 / 全部）⇒ 区间口径与聚合**放服务端**
// （理由见 [charge_stats.go] 的注释：窗口只能有一份、「全部」不能是客户端截断的历史）。

// ChargeStatsRange 一个统计区间的充电聚合。
type ChargeStatsRange struct {
	// Key 区间标识："7d" / "30d" / "all"。
	Key string `json:"key"`
	// Days 窗口天数；0 = 全部历史。
	Days int `json:"days"`
	// WindowStart / WindowEnd 区间边界（UTC 下发）。
	//
	// ⚠️ 语义随区间而变：「7d」/「30d」是**窗口**的起止；
	// 「all」是**数据自身**的首尾（与旧卡片那行一致）。两者都是
	// 「这组数说的是哪段时间」⇒ App 只按服务端给的边界显示。
	WindowStart *time.Time `json:"window_start"`
	WindowEnd   *time.Time `json:"window_end"`
	// Count 区间内的充电场次。
	Count int `json:"count"`
	// TotalKwh 区间内充入的总电量（度）。
	TotalKwh float64 `json:"total_kwh"`
	// DcKwh / DcCount 直流（会话级判据）。
	DcKwh   float64 `json:"dc_kwh"`
	DcCount int     `json:"dc_count"`
	// DcAvgMin 直流场次的平均时长（分钟）；没有样本时为 null（不给数，不编）。
	DcAvgMin *int `json:"dc_avg_min"`
	// AcKwh / AcCount 交流。
	AcKwh   float64 `json:"ac_kwh"`
	AcCount int     `json:"ac_count"`
	// AcAvgMin 交流场次的平均时长（分钟）；没有样本时为 null。
	AcAvgMin *int `json:"ac_avg_min"`
	// LastFull 区间内**真的充到 100%** 的最后一场；区间内没有充满过则为 null。
	LastFull *ChargeStatsLastFull `json:"last_full"`
	// Places 区间内的**常充地点**（按地点身份键聚合，v0.224.0）。
	//
	// ⚠️ **与这张卡的其它数字同一个窗口** ⇒ App 切区间时这张「地点」也跟着走
	//   ⇒ 不会出现「上面说近 7 天、下面说全部历史」这种两个口径。
	//
	// ⚠️ **必须是数组**（不是 {"places":[...]} 那种包裹）⇒ App 的模型声明的是
	//   List<ChargePlace> ⇒ 形状对不上 ⇒ kotlinx.serialization 会**抛异常**
	//   ⇒ 整张充电统计卡都读不出来（v0.224.0 实测踩到，已就地订正）。
	// 空数组 = 没有可报的地点（地点没解析出来 ⇒ 不报）。
	Places []ChargePlace `json:"places"`
}

// ChargeStatsLastFull 「上一次充满」的那一场。
type ChargeStatsLastFull struct {
	Date    time.Time `json:"date"`
	FromSoc *int      `json:"from_soc"`
	ToSoc   *int      `json:"to_soc"`
}

// ChargeStats 充电统计（三个区间一次给全 ⇒ App 切区间不用重新请求）。
type ChargeStats struct {
	// ServerTimezone 服务端分日用的时区（如 "Asia/Shanghai"）。
	ServerTimezone string `json:"server_timezone"`
	// GeneratedAt 生成时刻。
	GeneratedAt time.Time `json:"generated_at"`
	// Ranges 三个区间，顺序固定：7d / 30d / all。
	Ranges []*ChargeStatsRange `json:"ranges"`
}

// ── 充电简报（服务端渲染好的标题 + 正文）────────────────────────────
//
// ⚠️ **v0.111.0**：给 Hermes / 飞书的**周期性**简报。
// 判定与文案**都在服务端**（api/charge_brief.go）⇒ 推送脚本与 MCP 只转述
// （三处各写一份文案，迟早漂 —— v0.76.0 / v0.78.0 都这么漂过）。
type ChargeBrief struct {
	// CarName 车名（如「爱车」）。
	CarName string `json:"car_name"`
	// PeriodLabel 区间标签（服务端这一份文案）。
	PeriodLabel string `json:"period_label"`
	// ServerTimezone 分日用的时区（如 "Asia/Shanghai"）。
	ServerTimezone string `json:"server_timezone"`
	// Title / Body 渲染好的简报：**可直接推给用户**。
	Title string `json:"title"`
	Body  string `json:"body"`
	// 聚合数字：与 ChargeStatsRange 同一份（内嵌 ⇒ JSON 里是平铺的键）。
	ChargeStatsRange
	// Energy 能耗段（**与充电同一个窗口** ⇒ 全篇只有一个窗口）。
	//
	// ⚠️ **v0.115.1**：这一段与 App 用量页**共用同一份算法**
	// （statsBucketsForWindow）⇒ 两边不会各说各话。
	// 为 nil 时看 [ChargeBrief.EnergyNote]（为什么没有）。
	Energy *ChargeBriefEnergy `json:"energy"`
	// EnergyNote 没有能耗段时的**一句话**说明（空 = 有能耗段）。
	//
	// ⚠️ 理由写在代码注释里，**不塞进这里**（啰嗦棘轮：那行是用户真读的东西）。
	//
	// ⚠️ **不带 omitempty** ⇒ 这个键**恒在**（没有说明时是空串）——
	// 客户端不必区分「键不存在」与「键是空的」。
	EnergyNote string `json:"energy_note"`
	// Battery 电池健康段（**当前 SOH% + 窗口内满充实测趋势**）。
	//
	// ⚠️ **v0.116.0 补记**：这一段里有**两个口径**，必须分开看：
	//   · `soh_percent` 是**当前值**（最近一次满充实测 ÷ 出厂标称容量）⇒ **与窗口无关**；
	//   · `full_count` / `first_kwh` / `last_kwh` 是**窗口内**严格档实测点。
	// 为 nil 时看 [ChargeBrief.BatteryNote]。
	Battery *ChargeBriefBattery `json:"battery"`
	// BatteryNote 没有电池趋势段时的**一句话**说明（空 = 有趋势段）。
	BatteryNote string `json:"battery_note"`
	// Range 续航段（**当前值**：与窗口无关）。
	//
	// ⚠️ **v0.119.0 补记**：这一段回答的是「**现在**能开多远」
	// ⇒ 不是窗口内的量 ⇒ 文案里**必须**写「当前」（同 ADR #46 的规矩）。
	// 为 nil 时看 [ChargeBrief.RangeNote]。
	Range *ChargeBriefRange `json:"range"`
	// RangeNote 没有续航段时的**一句话**说明（空 = 有续航段）。
	RangeNote string `json:"range_note"`
	// Places 充电地点段（**按地点身份键聚合**，与 App 充电列表同一份）。
	//
	// ⚠️ **v0.223.0**：回答「我平时到底在哪儿充的」⇒ 每周简报里多这一行。
	// 为 nil = 一个可报的地点都没有（宁可不说，也不说「未知地点」）。
	Places *ChargePlaces `json:"places"`
	// PlacesLine **渲染好的那一行**（服务端写的原文）。
	//
	// ⚠️ **为什么单独给一行字符串**：MCP 只**透传**它（ADR #41）
	// ⇒ 不用在 MCP 里再拼一遍（两处各拼一次迟早漂）。
	// 空 = 没有可报的地点。
	PlacesLine string `json:"places_line"`
}

// ChargeBriefSegments 简报里那些**可能有、也可能没有**的段。
//
// ⚠️ 为什么用结构体而不是逐个参数：能耗段与电池段的载荷**都是指针**，
// 逐个传（energy, energyNote, battery, batteryNote）时传错位置
// **编译器不会报错** ⇒ 静默的错数据。用结构体 ⇒ 一眼看得见是哪一段。
type ChargeBriefSegments struct {
	// Energy 能耗段（nil = 没有）。
	Energy *ChargeBriefEnergy
	// EnergyNote 没有能耗段时的一句话说明。
	EnergyNote string
	// Battery 电池健康段（nil = 没有）。
	Battery *ChargeBriefBattery
	// BatteryNote 没有电池趋势段时的一句话说明。
	BatteryNote string
	// Range 续航段（nil = 没有）。
	Range *ChargeBriefRange
	// RangeNote 没有续航段时的一句话说明。
	RangeNote string
	// Places 充电地点段（nil = 没有 / 一个可报的地点都没有）。
	//
	// ⚠️ **v0.223.0**：按**地点身份键**聚合（与 App 充电列表同一份）
	// ⇒ 回答「我平时到底在哪儿充的」。
	Places *ChargePlaces
}

// ChargeBriefBattery 简报的**电池健康段**（v0.116.0 补记）。
//
// ⚠️ **两个口径必须分开**（这一段最要紧的事实）：
//
//	· **当前 SOH%** —— 最近一次满充实测容量 ÷ 出厂标称可用容量
//	  ⇒ 与简报窗口**无关**（换哪个窗口都是同一个数）。
//	· **窗口内趋势** —— 窗口内那些**严格档**（真的充到 100%）的实测点
//	  ⇒ 与窗口**有关**。
//
// 同一行里同时出现两个口径时，文案**必须写「当前」**
// —— 否则用户会以为「近 30 天的 SOH 是 83%」，那是一个我们**没算过**的数。
type ChargeBriefBattery struct {
	// SohPercent 当前 SOH%（相对出厂可用容量）；没有出厂基准时为 null。
	SohPercent *float64 `json:"soh_percent"`
	// FullCount 窗口内**严格档**（充到 100%）满充实测的点数。
	FullCount int `json:"full_count"`
	// Windowed 这一段**有没有窗口**。
	//
	// ⚠️ 为什么要有这个标志：「全部历史」那一档**没有窗口**（边界是数据首尾），
	// 而「有窗口但窗口内没有满充实测」是**另一件事** ——
	// 两者都说成「本窗口没有满充实测」就是**编**（那一档压根没有「本窗口」）。
	Windowed bool `json:"windowed"`
	// FirstKwh / LastKwh 窗口内**最早 / 最晚**那次严格档满充实测的容量（度）。
	//
	// ⚠️ 这是**时间序**，不是趋势 —— 见 [ChargeBriefBattery.MinKwh] 的说明。
	FirstKwh *float64 `json:"first_kwh"`
	LastKwh  *float64 `json:"last_kwh"`
	// MinKwh / MaxKwh 窗口内**所有**严格档实测容量的最小 / 最大值（度）。
	//
	// ⚠️ 为什么另存这两个：**范围**才是能如实报的东西。
	// 「首 → 末」会被读成「电池变好了 / 变差了」——
	// 而那个方向**不是结论**（严格档离散度 MAD/中位数 ≈ 0.59%，
	// 窗口内首末差很可能只是测量噪声）⇒ 正文只报范围（ADR #46）。
	MinKwh *float64 `json:"min_kwh"`
	MaxKwh *float64 `json:"max_kwh"`
	// FirstAt / LastAt 那两次实测的时刻。
	FirstAt *time.Time `json:"first_at"`
	LastAt  *time.Time `json:"last_at"`
	// At / AgeDays / NoteShort 这个「当前 SOH」是**哪一次充电**测的。
	//
	// ⚠️ **与服务端 /battery 的 measurement 同源**（都来自 computeBatteryHealth）
	// ⇒ 简报正文里那个短口径与 App 电池页上的那个短口径是**同一句话**。
	At        *time.Time `json:"at"`
	AgeDays   *int       `json:"age_days"`
	NoteShort string     `json:"note_short"`
}

// ChargeBriefEnergy 简报的能耗段（窗口与充电段完全相同）。
type ChargeBriefEnergy struct {
	// Km 窗口内行驶里程（km）。
	Km float64 `json:"km"`
	// Minutes 窗口内行驶时长（分钟）。
	Minutes float64 `json:"minutes"`
	// KwhUsed 窗口内用电（度；标定续航差法，与用量页同源）。
	KwhUsed float64 `json:"kwh_used"`
	// WhPerKm 平均能耗（Wh/km）；里程不足时为 null。
	WhPerKm *float64 `json:"wh_per_km"`
	// KwhPer100Km 平均能耗（kWh/100km）—— **界面上给用户看的那个口径**
	// （与 App 的 Fmt.kt.fmtKwh100 同口径：÷10）。
	KwhPer100Km *float64 `json:"kwh_per_100km"`
	// DriveCount 窗口内行程数。
	DriveCount int `json:"drive_count"`
}

// ChargeBriefRange 简报的**续航段**（v0.119.0 补记）。
//
// ⚠️ 这一段是「**当前**真实可达续航」⇒ **与简报窗口无关**
// ⇒ 换任何区间档位，这个数都**不变**（它取决于当次的电量 / 标定续航 /
//
//	气温 / 车速与实测样本，不取决于充电历史）。
type ChargeBriefRange struct {
	// TrueRangeKm 当前真实可达（km）；nil = 样本不足，**不敢给数**。
	TrueRangeKm *float64 `json:"true_range_km"`
	// TrueRangeLoKm / TrueRangeHiKm 真实可达的区间（悲观, 乐观）。
	//
	// ⚠️ **故意摊平**（不嵌 RangeBand）：MCP 读的键必须在简报的结构体里
	// **直接看得见**（Hermes 闸门 2 按 json tag 核对）⇒ 嵌一层就看不见了。
	TrueRangeLoKm *int `json:"true_range_lo_km"`
	TrueRangeHiKm *int `json:"true_range_hi_km"`
	// FloorRangeKm 「留 20% 保底还能开多少」（km）。
	FloorRangeKm *float64 `json:"floor_range_km"`
	// FloorRangeLoKm / FloorRangeHiKm 保底那一行自己的区间。
	FloorRangeLoKm *int `json:"floor_range_lo_km"`
	FloorRangeHiKm *int `json:"floor_range_hi_km"`
	// BucketLabel 采用的实测档位（如「0–60」）。
	BucketLabel string `json:"bucket_label"`
	// SampleCount 模型样本条数（行程条数）。
	SampleCount int `json:"sample_count"`
}

type BatteryHealth struct {
	CurrentCapacityKwh *float64 `json:"current_capacity_kwh"` // 最近一次满充实测容量
	MaxCapacityKwh     *float64 `json:"max_capacity_kwh"`     // 记录中的最大实测值（仅供趋势参考，不是基准）
	NominalCapacityKwh *float64 `json:"nominal_capacity_kwh"` // 出厂标称**可用**容量，来自 NOMINAL_BATTERY_KWH；健康度的分母
	// ⚠️ **v0.62.0（第 31 轮电池出厂态核查）：口径纠正 —— 这个数**就是**「电池健康度（SOH）」。**
	//
	// v0.22.0 的注释写的是「分子是可用容量（实测），分母是铭牌**毛**容量（出厂），
	// 两者不是同一个量，它回答的是『可用容量占铭牌多少』，
	// **不是『电池衰减了多少』」——
	// **这句话是错的**：`NOMINAL_BATTERY_KWH` 存的就是**出厂可用容量**（不是毛容量），
	// 分母是「这辆车出厂时能装多少度」，分子是「现在还能装多少度」——
	// 两边是**同一口径的可用容量**，比值就是**相对出厂衰减了多少**。
	//
	// 实测复核（本车 Model 3 LR AWD Performance / P74D，2026-10-25）：
	//   出厂 76.8 度 → 现在 65.17 度 ⇒ SOH = **83.13%**；
	//   能量反推口径 65.80 度 ⇒ SOH = **83.92%**（两口径互证，差 1.1%）。
	// 即：**这台车相对出厂衰减约 15%**，这是事实，不该被说成「不是衰减」。
	//
	// 真正需要担心的不是这个数，而是它的**分子依赖 `cars.efficiency`**（见下）。
	HealthPercent *float64        `json:"health_percent"` // 当前实测可用容量 ÷ 出厂标称可用容量 × 100 ＝ 电池健康度 SOH
	Series        []*BatteryPoint `json:"series"`
	// ⚠️ **v0.199.0**：**趋势图上的那批点**（服务端挑好，App 只画）。
	//
	// ⚠️ **与服务端判定用的是同一批点**（严格档：充到 100%、有容量、有里程）
	//   ⇒ 图上看到的形状 **就是** 判定依据的形状 ⇒ 界面与结论**不会自相矛盾**。
	//
	// ⚠️ 客户端**不许自己挑点**（客户端闸门 59 钉住）——
	//   「哪些点算数」是**口径**（ADR #38），不是排版。
	TrendPoints []*BatteryTrendPoint `json:"trend_points"`
	// ⚠️ **v0.203.0**：**同一批**点，按**日期**升序（给用量页那条「横轴是时间」的曲线）。
	//
	// ⚠️ 为什么有两份：车况页那条迷你图横轴是**里程**，用量页那条横轴是**时间**
	// ⇒ 同一批点要两种排序 ⇒ 但**都在服务端排**（客户端只画，不排序）。
	TrendPointsByDate []*BatteryTrendPoint `json:"trend_points_by_date"`
	// SeriesNote 趋势图的**口径说明**（服务端唯一一份，ADR #41）。
	// ⚠️ 走 ⓘ 通道（上限 96）⇒ 不是常驻文案 ⇒ 定义在 api/battery_trend.go。
	SeriesNote string `json:"series_note"`
	// ⚠️ **v0.200.0**：**首测基线**的那一次测量（时刻）。
	//
	// ⚠️ **为什么从客户端搬过来**：客户端原来自己按「序列前 3 个排序取中位数」
	//   算基线**日期**，而服务端算「相对首测」用的是「前 3 个**有容量**的点」
	//   ⇒ 两边**可能不是同一个点** ⇒ 界面显示的日期与结论依据对不上。
	//   ⇒ 现在**基线容量与基线日期是同一个点**（服务端一份，ADR #38）。
	BaselineAt *time.Time `json:"baseline_at"`
	// ⚠️ **v0.200.0**：**最近一次满充点**的车机满电标定续航（km）。
	//
	// ⚠️ 原来也是客户端自己挑的（按 end_soc >= 100 过滤再取最新）
	//   ⇒ 「哪些点算数」是口径 ⇒ 搬回服务端。
	LatestFullRatedKm *float64 `json:"latest_full_rated_km"`
	// ⚠️ **v0.200.0**：那个**满充点**的时刻（与上面的续航是**同一个点**）。
	LatestFullAt *time.Time `json:"latest_full_at"`

	// ⚠️ **v0.35.0（第 21 轮数据口径审计 P1-D + 独立复算）：电池容量衰减的判定。**
	//
	// 服务端唯一事实源（客户端只显示，不自己算）。
	// 判定用**严格档**（充到 100%）+ **t 检验** + **阶跃检测**，
	// 而不是「样本数够不够」的经验闸门。
	Decay *BatteryDecay `json:"decay"`

	// ⚠️ **v0.192.0**：充电习惯与**累计等效满充循环**（EFC）。
	//
	// ⚠️ **只给事实，不下方向性结论**（不做「快充伤电池」这类断言）：
	//   · 场次 / 直交流拆分 / 两种口径的等效满充循环；
	//   · 口径说明（[BatteryUsage.Note]）是**服务端唯一一份**（ADR #41）。
	Usage *BatteryUsage `json:"usage"`

	// ⚠️ **v0.62.0（第 31 轮电池出厂态核查）：**「出厂满电标定续航」（km）——
	// 与车机读数**同一套刻度**。
	//
	// 为什么要它：车主最关心的单位是「公里」不是「度」，
	// 而「度」还得再解释一遍「这是可用容量不是毛容量」。
	//
	// ⚠️ **官方标称续航不能直接和车机读数比** —— 但**理由要说准**：
	// 官方 CLTC 是**新车认证值**，不是「本车当前这把尺子上的读数」。
	// 车机读数是 Tesla 自己的保守估计，天然低于认证值（差 20% 属正常 derate），
	// 所以这个差**不能**推出「刻度不是 CLTC」，只能推出
	// 「**官方数字不是这把尺子上的数，不能直接相除**」。
	// 本机同刻度 SOH = 446.37 / 538.50 = 82.9%（≈ health_percent 83.13%）。
	//
	// 推导：出厂可用容量 × K，其中
	//   K = median( 满电标定续航_i ÷ 能量反推容量_i )
	// **全程不需要 `cars.efficiency`**（能量反推口径与那个常数无关）。
	FactoryRatedRangeKm *float64 `json:"factory_rated_range_km"`

	// ⚠️ v0.22.0（电池健康专家 P0-1 / P0-2 / P1-1 / P1-5 / P0-3）。
	//
	// 原来的 `health_percent` 有两个硬伤：
	//   ① **分母口径不同** —— **v0.62.0 已证伪并纠正**：
	//      「分子是可用容量、分母是**铭牌毛容量**，两者不是同一个量，
	//      它不是『衰减了多少』」——**这句话是错的**。
	//      `NOMINAL_BATTERY_KWH` 存的就是**出厂可用容量**（不是毛容量），
	//      分子（实测可用容量）与分母（出厂可用容量）**是同一口径** ——
	//      比值就是「相对出厂衰减了多少」。
	//      实测复核：出厂 76.8 度 → 现在 65.17 度 ⇒ SOH = **83.13%**
	//      （能量反推口径 65.80 度 ⇒ **85.68%**，两口径互证，差 1.1%）。
	//      **这台车相对出厂衰减约 16.9% —— 这是事实，不该被说成「不是衰减」。**
	//   ② **依赖一个车主可改的常数**：容量公式里的 `cars.efficiency` 是车主为修
	//      Wh/km 显示而配的**实际行驶能耗**（含空调/路况/风格），
	//      与「电池容量」不是同一个 kWh/km。实测把它从 0.146 改成 0.153，
	//      健康度会从 84.9% 跳到 88.9% —— 一次改配置就改了 4 个百分点。
	//
	// 下面是**不受该常数影响**的一组新指标。
	//
	// **相对首测**：分母取**首测**容量（不是历史最大值 —— 历史最大值会随衰减漂移，
	// ADR #11 已否决用它当基准）。
	// 分子分母同比例缩放，所以 `cars.efficiency` 改多少，这个数都**不变**。
	// 这才是「电池比刚开始测的时候差了多少」的直接答案。
	BaselineCapacityKwh     *float64 `json:"baseline_capacity_kwh"`      // 首测容量（取前 3 次的中位数，抗首测锚歪）
	HealthPercentOfBaseline *float64 `json:"health_percent_of_baseline"` // 当前 ÷ 首测 × 100

	// ⚠️ P1-5：严格档 —— 只取**充到 100%** 的测量点。
	//
	// 原来的 `max_capacity_kwh` 取的是全部 `end_battery_level >= 90` 的点里的最大值，
	// 而 e_soc 90~98 的点**系统性偏高 0.56%**（从 94% 线性外推到 100% 会高估，
	// 车机的续航-电量曲线在顶部是平的）——
	// 实测「历史最好时 66.72 度」取的正是一个 e_soc=96 的点，
	// 比严格档的真实上限（65.41）虚高 0.31 度。
	MaxCapacityKwhStrict *float64 `json:"max_capacity_kwh_strict"` // 只取充到 100% 的点

	// ⚠️ P1-6：**能量反推口径**的容量 —— 与上面的续航×效率口径**完全独立**。
	//
	// 公式：充入 kWh ÷ ΔSOC% × 100，**不需要任何 kWh/km 常数**。
	// 实测两个口径：65.2（续航×效率） vs 65.89（能量反推），差 1.1%。
	// 同一个 App 里出现三个容量数（这里两个 + 充电页的 65.89），
	// 而没有一个地方说明它们为什么不同 —— 现在各自标出来源。
	CapacityKwhEnergy *float64 `json:"capacity_kwh_energy"` // 能量反推口径的容量中位数

	// ⚠️ P0-3：**数据覆盖范围** —— 电池曲线只覆盖车龄的一小段，
	// 却没有任何说明（车主会以为那条下滑的线就是电池的全部历史）。
	// 实测本机只覆盖 83 天 / 9,936 公里 = 车龄的 10%，且**没有任何冬季数据**。
	SeriesSpanDays *int     `json:"series_span_days"` // 序列覆盖的天数
	OdometerSpanKm *float64 `json:"odometer_span_km"` // 序列覆盖的里程
	// Measurement 这个「现在还能装 X 度」是**哪一次充电**测的（+ 有多旧）。
	//
	// ⚠️ **nil = 不知道**（不是「新鲜」）：没有测量点时不给这个数，
	// 宁可空着也不能让缺数据看起来像好消息。
	Measurement *BatteryMeasurement `json:"measurement"`
}

// BatteryMeasurement 「现在还能装 X 度」这个数是**哪一次充电**测出来的。
//
// ⚠️ **为什么要有它**：那个数来自**最近一次充到 90% 以上**的充电（sqlBattery），
// 而 App 印的是「现在还能装」、简报印的是「当前 83.3%」——
// 两处都**没有说是哪一次**测的 ⇒ 用户默认它是「此刻」的读数。
// ⇒ 车停着不动、用户两个月不充电时，这两句话就在**把旧值当现在讲**。
//
// ⚠️ **文案只有服务端一份**（ADR #41）：Note / NoteShort 都在服务端生成，
// App 与 Hermes **只读**，不许自己算日期、不许自己拼措辞
// （Hermes 闸门 14 机器核对）。
type BatteryMeasurement struct {
	// At 那次充电的结束时刻。
	At *time.Time `json:"at"`
	// AgeDays 距今多少天（向下取整；时钟回拨时为 0）。
	AgeDays *int `json:"age_days"`
	// Note 完整口径说明（长版：给飞书工具与 App 的角标）。
	Note string `json:"note"`
	// NoteShort 短版（给简报正文与 App 的副标题行 —— 长版放不下）。
	NoteShort string `json:"note_short"`
	// Stale 这个数是不是已经**偏旧**（超过新鲜期）。
	Stale bool `json:"stale"`
}

// BatteryTrendPoint 趋势图上的一个点（**满充点**，由服务端挑好）。
//
// ⚠️ 只有两个数：**里程**（横轴）与**实测可用容量**（纵轴）——
// 图里不印任何文字（数字卡上已有）⇒ 客户端只画形状。
type BatteryTrendPoint struct {
	// Km 该次满充实测时的里程表（km）。
	Km float64 `json:"km"`
	// Kwh 该次满充实测的**实测可用容量**（度）。
	Kwh float64 `json:"kwh"`
	// ⚠️ **v0.203.0**：那一次测量的**时刻**（车况页按里程画、用量页按时间画 ⇒ 两个横轴）。
	At time.Time `json:"at"`
}

type BatteryPoint struct {
	Date        time.Time `json:"date"`
	CapacityKwh *float64  `json:"capacity_kwh"`
	EndSoc      *int      `json:"end_soc"`
	// ⚠️ v0.22.0：这个点用的是**哪个 kWh/km 常数**。
	//
	// 以前它藏在一句 SQL 里，用户无从核对 —— 而它恰恰是「健康度」会漂移的原因。
	// 现在随点下发，至少能看出「这个数依赖哪个常数」。
	EfficiencyUsed *float64 `json:"efficiency_used"`
	// ⚠️ 该次测量时的里程表（km）—— 用于算「每万公里衰减」。
	OdometerKm *float64 `json:"odometer_km"`
	// ⚠️ 能量反推口径的容量（不需要 kWh/km 常数）。
	CapacityKwhEnergy *float64 `json:"capacity_kwh_energy"`
	// ⚠️ **v0.62.0**：车机自己报的**满电标定续航**（km）。
	// 与「度」无关的独立刻度 —— 车主真正关心的单位。
	RatedRangeKm *float64 `json:"rated_range_km"`
	// ⚠️ **v0.41.0**：充电时平均气温（°C）。
	// 「续航估值 × 效率常数」这个口径受气温影响 ——
	// 它是衰减回归的**混杂因素**，不建模会把气温当成电池变化。
	OutsideTempAvg *float64 `json:"outside_temp_avg"`
	// ⚠️ **v0.41.0**：插枪时电量 —— 与 end_soc 相同说明**这一场没实际充电**，
	// 那它就不是一个独立的容量测量点。
	StartSoc *int `json:"start_soc"`
	// ⚠️ **v0.41.0**：本次充电时长（分钟）。
	DurationMin *int `json:"duration_min"`
}

// AppLatest — App 内更新元数据。
// 字段用 string 是为了与 Android BuildConfig 的字符串比较语义保持一致；
// versionCode 必须可解析为正整数（>=1）才能视为有效。
type AppLatest struct {
	VersionCode  string `json:"version_code"`
	VersionName  string `json:"version_name"`
	ApkURL       string `json:"apk_url"`
	Sha256       string `json:"sha256,omitempty"`
	ReleaseNotes string `json:"release_notes,omitempty"`
	Mandatory    bool   `json:"mandatory"`
}

// ⚠️ v0.28.0：**常驻点**（车平时停在哪 / 停多久）。
//
// 端点：`GET /api/v1/cars/{car_id}/stay_points?min_hours=3`。
//
// ⚠️ 为什么叫「**推断**停留」而不是「停车时长」：
// 车停下来之后 TeslaMate **不再记录位置**（states 里 asleep 44 / offline 123），
// 所以「这一停停了多久」在数据库里并不存在 —— 只能由
// **相邻两趟行程之间的时间间隙**推断出来。
// 界面文案写「停车时长」会让人以为是实时监控，那是骗人的。
type StayPoints struct {
	// Points 常驻点，按累计停留时长降序，最多 12 个
	Points []StayPoint `json:"points"`
	// Note 口径说明 —— 必须随数据一起下发（App 直接展示，不用自己编话术）
	Note string `json:"note"`
}

// StayPoint 一个常驻点（一个地址）。
type StayPoint struct {
	AddressID int     `json:"address_id"`
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	// Visits 推断出的停留次数（= 满足阈值的间隙个数）
	Visits int `json:"visits"`
	// TotalHours 累计停留小时数 / AvgHours 平均 / MaxHours 单次最长
	TotalHours float64 `json:"total_hours"`
	AvgHours   float64 `json:"avg_hours"`
	MaxHours   float64 `json:"max_hours"`
	// FirstSeen / LastSeen 第一次、最后一次**开出去**的时间（RFC3339）
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// ⚠️ v0.28.0：**能耗-车速曲线**（不同车速下真实耗多少电）。
//
// 端点：`GET /api/v1/cars/{car_id}/energy_profile`。
//
// 官方 App 只给**平均** Wh/km；这里给的是一条曲线（分档）。
type EnergyProfile struct {
	// Bands 按速度分档的能耗曲线
	Bands []EnergyBand `json:"bands"`
	// TotalKm 全车累计里程（公里表口径，与 drives.distance 一致）
	TotalKm float64 `json:"total_km"`
	// ⚠️ **v0.30.0（第 19 轮数据口径审计 P0-2）：剖面实际覆盖的里程。**
	//
	// 分子（能量）只覆盖剖面**分过箱**的那部分里程（实测 8618.1 km），
	// 而 [TotalKm] 是全车 `sum(drives.distance)`（实测 8759.9 km）——
	// 两者**不同源**，用它当分母会把 Wh/km **低估 1.6%**。
	//
	// 现在两个比值都用 [CoveredKm] 做分母（分子分母同源），
	// [TotalKm] 只用于「全车跑了多少」这句话。
	CoveredKm float64 `json:"covered_km"`
	// OverallWhPerKm 全车平均能耗（车轮功率积分 ÷ 覆盖里程）—— **净值**
	OverallWhPerKm float64 `json:"overall_wh_per_km"`
	// ⚠️ v0.29.0：OverallWhPerKmGross 全车**毛耗电**（不含回充抵扣）
	OverallWhPerKmGross float64 `json:"overall_wh_per_km_gross"`
	// BestBand 效率最好的一档（wh_per_km 最小）
	BestBand *EnergyBestBand `json:"best_band"`
	// Note 口径说明 —— 必须随数据一起下发
	Note string `json:"note"`
}

// EnergyBand 一个速度档位。
type EnergyBand struct {
	// MinKph / MaxKph 该档的速度区间（km/h）
	// ⚠️ 最后一档 MaxKph 是**开区间**上界（145+），更高的速度都并进来
	MinKph int `json:"min_kph"`
	MaxKph int `json:"max_kph"`
	// WhPerKm 该档的能耗（Wh/km）—— **净值**（下坡回充会抵扣）
	WhPerKm float64 `json:"wh_per_km"`
	// ⚠️ v0.29.0：WhPerKmGross 该档的**毛耗电**（Wh/km，不含回充抵扣）。
	//
	// 为什么必须分开给：净值口径下「40–50 km/h = 118.8 Wh/km」看着最省电，
	// 但那是**一次下坡 + 一次长途**的产物 —— 物理上不可能。
	// 「最省电的速度」必须按毛耗电选（评审复算：扣掉回充后最低档变成 100–110 km/h）。
	WhPerKmGross float64 `json:"wh_per_km_gross"`
	// Km 该档累计里程、 Bins 该档的 1 km 分箱个数（样本量）
	Km   float64 `json:"km"`
	Bins int     `json:"bins"`
}

// EnergyBestBand 效率最好的一档。
type EnergyBestBand struct {
	MinKph  int     `json:"min_kph"`
	MaxKph  int     `json:"max_kph"`
	WhPerKm float64 `json:"wh_per_km"`
	// ⚠️ v0.29.0：毛耗电（不含回充抵扣）—— **「最省电档」按它选**
	WhPerKmGross float64 `json:"wh_per_km_gross"`
	// ⚠️ v0.28.0（主控修正）：**必须带上 km 与 bins** ——
	// 原来只有 min/max/wh，App 想显示「这一档跑了多少公里」时拿到的是 0，
	// 而且 App 用整字段相等来比较「是不是最省电那档」→ **恒为 false**，
	// 于是「蓝色 = 最省电」的图例是假的。
	Km   float64 `json:"km"`
	Bins int     `json:"bins"`
}
