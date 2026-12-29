// TeslaMate 手机客户端 API 服务（只读）
// 从 TeslaMate PostgreSQL 读取数据，输出手机友好的 JSON。
// 鉴权：除 /healthz 外全部要求 Authorization: Bearer $API_TOKEN
package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type config struct {
	port     string
	apiToken string
	timezone string // 用于按本地日/月聚合，默认 Asia/Shanghai
}

func loadConfig() config {
	return config{
		port:     getenv("PORT", "8090"),
		apiToken: getenv("API_TOKEN", ""),
		timezone: getenv("TZ_NAME", "Asia/Shanghai"),
	}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

var db *pgxpool.Pool

func main() {
	// APK 必须以 Android 包类型下发：alpine 容器没有 mime 数据库，
	// FileServer 会按内容嗅探把 APK（本质是 zip 容器）标成 application/zip，
	// 手机浏览器就会把它当压缩包下载而拒绝安装。
	_ = mime.AddExtensionType(".apk", "application/vnd.android.package-archive")

	cfg := loadConfig()
	if cfg.apiToken == "" {
		log.Fatal("必须设置 API_TOKEN 环境变量")
	}
	poolCfg, err := pgxpool.ParseConfig("postgres://" + getenv("DATABASE_USER", "teslamate") +
		":" + getenv("DATABASE_PASS", "") + "@" + getenv("DATABASE_HOST", "database") +
		":" + getenv("DATABASE_PORT", "5432") + "/" + getenv("DATABASE_NAME", "teslamate") +
		"?sslmode=" + getenv("DATABASE_SSL_MODE", "disable"))
	if err != nil {
		log.Fatalf("数据库连接串无效: %v", err)
	}
	poolCfg.MaxConns = 4
	poolCfg.MaxConnLifetime = time.Hour
	db, err = pgxpool.NewWithConfig(context.Background(), poolCfg)
	if err != nil {
		log.Fatalf("无法创建连接池: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.Ping(ctx); err != nil {
		log.Fatalf("数据库连接失败: %v", err)
	}
	// AMAP_KEY 启动时软校验：缺则只警告（不退出），staticmap 端点会返回 500
	amapKey := getenv("AMAP_KEY", "")
	if amapKey == "" {
		log.Printf("⚠️  AMAP_KEY 未配置：/api/v1/app/staticmap 端点将不可用")
	}
	// ⚠️ v0.79.0：我们自己的表（记录「每场会话当时的充电上限」）。
	// 建表失败不致命 —— 那样只是充电结局退回近似判定。
	ensureChargeLimitTable(ctx)
	// ⚠️ v0.79.0 3/3：Fleet Telemetry 落地表（故障码 / 遥测错误 / 连接状态）。
	// 建表失败不致命 —— 那样只是拿不到故障码，主服务照常。
	ensureTelemetryTables(ctx)
	// ⚠️ v0.100.0：用户反馈表（App「设置 → 用户反馈」写进来，迭代时逐条取）。
	// 建表失败不致命 —— 那样只是反馈功能不可用，主服务照常。
	ensureUserFeedbackTable(ctx)
	// ⚠️ **v0.123.0**：保养 / 轮胎基准表（基准与判定都在服务端 ⇒ 飞书能问）。
	// 建表失败不致命 —— 那样只是保养提醒不可用，主服务照常。
	ensureMaintenanceTable(ctx)
	// ⚠️ **v0.234.0（ADR #150）**：告警阈值表（**可配置**；默认值 = 现行阈值）。
	// 建表失败不致命 —— 那样只是「阈值改不了」，告警判定照常用默认值。
	ensureThresholdsTable(ctx)
	// ⚠️ **v0.238.0（ADR #153）**：持续状态告警的**计时器状态**表
	//（未锁车 / 车窗未关的「从什么时候起算」⇒ **判定搬回服务端**，ADR #38）。
	// 建表失败不致命 —— 那样只是这两条告警给不出结论，其余照常。
	ensureContinuousAlertStateTable(ctx)
	// ⚠️ **v0.219.0**：地名兜底缓存表（TeslaMate 的地理编码断了时，用高德反查补地名）。
	//
	// ⚠️ **这张表建不出来就得起不来**（与上面几张「失败不致命」的表不同）：
	//    `/drives` 与 `/charges` 的 SQL **直接引用**了它 ⇒ 建不出来那两个端点就是 **500**。
	//    ⇒ 与其起得来然后给 500，**宁可起不来**（起不来看得见，500 看不出来）。
	ensurePlaceCacheTable(ctx)
	// Tesla Fleet API（锁车状态）：没配凭据也照常启动，只是 locked 恒为 null（未知）
	tesla = newTeslaClient(loadTeslaConfig())
	if tesla.configured() {
		teslaCtx, cancelTesla := context.WithCancel(context.Background())
		defer cancelTesla()
		go tesla.Run(teslaCtx)
		log.Printf("Tesla Fleet API 已启用（区域 %s，轮询 %s）", tesla.cfg.region, tesla.cfg.pollInterval)
	} else {
		log.Printf("⚠️  未配置 Tesla Fleet API 凭据（TESLA_CLIENT_ID / TESLA_REFRESH_TOKEN）：锁车状态恒为未知（null）")
	}
	// ⚠️ v0.79.0 3/3：订阅 Fleet Telemetry 数据流（故障码的唯一来源）。
	//
	// ⚠️ 与上面的 Fleet API 客户端**互不依赖** —— 遥测是车主动推的，
	//    不需要令牌、不需要唤醒。没配 broker 就跳过，
	//    遥测是可选增强，不该拖垮主服务。
	if telemetryMQTTConfigured() {
		telemetryCtx, cancelTelemetry := context.WithCancel(context.Background())
		defer cancelTelemetry()
		startTelemetryIngest(telemetryCtx)
		log.Printf("遥测数据落地已启用（%s）", telemetryEnvDump())
	} else {
		log.Printf("ℹ️  未配置 TELEMETRY_MQTT_URL：遥测数据落地未启用（故障码拿不到）")
	}
	// ⚠️ **v0.219.0**：地名兜底解析 worker（后台**增量**解析 ⇒ 落库 ⇒ 响应**纯 DB 读取**）。
	//    没配 AMAP_KEY 就**不启用**（只是没有兜底，不是错误）。
	placeCtx, cancelPlace := context.WithCancel(context.Background())
	defer cancelPlace()
	startPlaceResolver(placeCtx)
	log.Printf("API 服务就绪，端口 %s，时区 %s", cfg.port, cfg.timezone)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealth)
	// ⚠️ v0.22.0：给 App「服务器状态」页用的详细端点（**需鉴权** ——
	// /healthz 是免鉴权且对外映射的，不能往里加内部状态）。
	mux.HandleFunc("GET /api/v1/health", auth(handleHealthDetailed))
	mux.HandleFunc("GET /api/v1/cars", auth(handleCars))
	mux.HandleFunc("GET /api/v1/cars/{id}/status", auth(handleStatus))
	mux.HandleFunc("GET /api/v1/cars/{id}/drives", auth(handleDrives))
	mux.HandleFunc("GET /api/v1/drives/{id}/track", auth(handleTrack))
	// ⚠️ **v0.228.0**：「这一趟为什么费电」—— 事实 ＋ 同速度档基线 ＋ 标定爬升归因。
	//   基线与系数都在**服务端**算（App 与飞书同一个数，ADR #38）。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/trip_energy/{drive_id}", auth(handleTripEnergyInsight))
	// ⚠️ **v0.229.0**：「哪几趟比平时费电」—— 把单趟复盘扩成**可扫的排行**。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/trip_energy_rank", auth(handleTripEnergyRank))
	// ⚠️ **能耗时间段结论**：「这段时间开得费不费电」—— 按本周 / 本月聚合
	//   （口径与单趟复盘、排行**同一套** ⇒ ADR #141 / #142 的裁决照旧）。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/energy_period", auth(handleEnergyPeriod))
	// ⚠️ **v0.233.0**：阶段③「充电成本账单」—— 「这段时间充电花了多少钱」。
	//   电价**固定 1 元/度**（车主 2026-12-12 定）⇒ 判定只在服务端一处（ADR #38），
	//   App 与飞书只读服务端结果（ADR #41）；窗口与阶段①同一套（本周 / 上周 / 本月 / 上月）。
	mux.HandleFunc("GET /api/v1/cars/{id}/charge_cost", auth(handleChargeCost))
	// ⚠️ v0.24.0：真实逐公里 SOC 剖面（长途规划用）。
	mux.HandleFunc("GET /api/v1/drives/{id}/soc_profile", auth(handleSocProfile))
	// ⚠️ v0.26.0：整条路线（多趟行程拼成一条）的逐公里 SOC 剖面。
	// 一次长途旅程被充电切成很多段，App 要的是**一条连续曲线**而不是一堆碎片。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/route_profile", auth(handleRouteProfile))
	// ⚠️ v0.27.0：驾驶风格画像（最近 N 趟行程的评分 + 汇总）。
	// /drives 只说「开了多远」，从不说「开得急不急、是不是夜里开、能耗高不高」。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/driving_profile", auth(handleDrivingProfile))
	// ⚠️ v0.28.0：常驻点（车平时停在哪、停多久）。
	// 官方 App 只说「车现在在哪」—— 这里说「它**平时**停哪、停多久」。
	// ⚠️ 这是**推断停留**（由相邻行程的时间间隙推出来的），
	// 不是实时停车时长 —— 车睡着后 TeslaMate 就不再记位置了。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/stay_points", auth(handleStayPoints))
	// ⚠️ v0.28.0：能耗-车速曲线（不同车速下真实耗多少电）。
	// 官方 App 只有**平均** Wh/km，这里给的是一条曲线。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/energy_profile", auth(handleEnergyProfile))
	// ⚠️ v0.33.0：本车的**爬升能耗系数**（上坡 Wh/m、回充 Wh/m）。
	// 「爬升修正」原来在客户端是二值饱和的 ×1.05，实测必须是**加性** ——
	// 重力位能 m·g·h 是绝对量，与车速无关。口径只在服务端算一处。
	mux.HandleFunc("GET /api/v1/cars/{car_id}/climb_model", auth(handleClimbModel))
	// ⚠️ v0.25.0：充电成本构成（每公里成本用）。
	mux.HandleFunc("GET /api/v1/cars/{id}/cost_summary", auth(handleCostSummary))
	mux.HandleFunc("GET /api/v1/cars/{id}/charges", auth(handleCharges))
	// ⚠️ v0.108.0（用户反馈 #27）：充电统计的三个区间（近 7 天 / 近 30 天 / 全部）。
	//   区间口径与聚合都在服务端（App 只渲染）—— 理由见 api/charge_stats.go。
	mux.HandleFunc("GET /api/v1/cars/{id}/charge_stats", auth(handleChargeStats))
	// ⚠️ **v0.227.0**：「常充地点」**下钻** —— 点某个地点 ⇒ 看那儿每一场充电。
	//   聚合头复用卡片那个聚合函数 ⇒ 卡片与下钻页的数字必然一致（ADR #38）。
	mux.HandleFunc("GET /api/v1/cars/{id}/charge_places/{place_key}/sessions", auth(handleChargePlaceSessions))
	// ⚠️ **v0.111.0**：充电简报（服务端渲染好的一段话）——
	//   给 Hermes / 飞书的周期性推送用（判定与文案都在服务端，见 api/charge_brief.go）。
	mux.HandleFunc("GET /api/v1/cars/{id}/charge_brief", auth(handleChargeBrief))
	mux.HandleFunc("GET /api/v1/charges/{id}/curve", auth(handleChargeCurve))
	mux.HandleFunc("GET /api/v1/cars/{id}/stats", auth(handleStats))
	mux.HandleFunc("GET /api/v1/cars/{id}/battery", auth(handleBattery))
	// ⚠️ **v0.190.0**：电池体检报告（**服务端渲染好的标题 + 正文**）——
	// 与 /charge_brief 同一个套路：判定与文案都在服务端，App / MCP / 推送只转述（ADR #41）。
	mux.HandleFunc("GET /api/v1/cars/{id}/battery_report", auth(handleBatteryReport))
	// ⚠️ **2026-12-28（阶段 2 · docs/38）**：电池深度分析 v1 —— 汇总服务端
	// 各电池口径（状态枚举 + summary/meta/details 均为服务端文案，App 只渲染）。
	mux.HandleFunc("GET /api/v1/cars/{id}/battery_analysis", auth(handleBatteryAnalysis))
	mux.HandleFunc("GET /api/v1/cars/{id}/range_estimate", auth(handleRangeEstimate))
	// ⚠️ **v0.174.0**：实测满电续航（**服务端算的结论**）。
	//   原来 App 那个「实测满电续航」是**客户端自己折算**的
	//   ⇒ ① 飞书里问不出来（mission §2.1）；② 两端各算一套阈值，必然漂。
	//   ⇒ 判定、阈值与文案都收归服务端（api/full_charge_range.go），App 只透传。
	mux.HandleFunc("GET /api/v1/cars/{id}/full_charge_range", auth(handleFullChargeRange))
	// ⚠️ v0.181.0：长途线路清单 + 沿途站（选线与归属都在服务端 ⇒ App 与飞书同一个数）。
	mux.HandleFunc("GET /api/v1/cars/{id}/route_plans", auth(handleRoutePlans))
	// ⚠️ v0.182.0：按站画像（这个桩快不快 / 要等多久）—— 聚合在服务端 ⇒ App 与飞书同一份。
	mux.HandleFunc("GET /api/v1/cars/{id}/station_stats", auth(handleStationStats))
	// ⚠️ **v0.186.0**：「我附近的桩哪个快」（按车最后一次位置算距离）。
	mux.HandleFunc("GET /api/v1/cars/{id}/nearby_stations", auth(handleNearbyStations))
	// ⚠️ **v0.188.0**：路线余量表（到下一站还剩多少电）—— 判定收归服务端。
	mux.HandleFunc("GET /api/v1/cars/{id}/route_margin", auth(handleRouteMargin))
	// ⚠️ v0.183.0：标定法实测能耗模型（客户端不再自己拟合 ⇒ App 与飞书同一个数）。
	mux.HandleFunc("GET /api/v1/cars/{id}/consumption_model", auth(handleConsumptionModel))
	// ⚠️ **v0.123.0**：保养 / 轮胎提醒（**基准与判定都在服务端**）。
	//   GET  → 读某台车的基准 + 算好的提醒结论（App 与 Hermes 共用）
	//   POST → 写某台车的基准（App「设置 → 保养与轮胎」页调用）
	// 理由：之前基准只在手机本地 ⇒ 飞书完全问不出「我轮胎还能跑多少」。
	mux.HandleFunc("GET /api/v1/cars/{id}/maintenance", auth(handleMaintenance))
	mux.HandleFunc("POST /api/v1/cars/{id}/maintenance/baseline", auth(handleMaintenanceBaseline))

	// ⚠️ **v0.234.0（ADR #150）**：告警阈值（**可配置**）。
	//   判定仍然只在服务端一处（ADR #38）—— 这里给的是**阈值**，
	//   结论仍然由服务端算；App / MCP / 推送脚本都只读结论。
	//   ⚠️ 本轮**只有服务端**：App 设置页与飞书侧留给后续轮次。
	mux.HandleFunc("GET /api/v1/thresholds", auth(handleThresholdsGet))
	// ⚠️ 批量写在**单键写之前**声明（顺序不影响 Go 1.22 的 mux 匹配，但读起来先整批后单项）。
	mux.HandleFunc("PUT /api/v1/thresholds", auth(handleThresholdsSetBatch))
	mux.HandleFunc("PUT /api/v1/thresholds/{key}", auth(handleThresholdsSet))
	mux.HandleFunc("DELETE /api/v1/thresholds/{key}", auth(handleThresholdsReset))
	// ⚠️ **v0.238.0（ADR #153）**：持续状态告警（未锁车 / 车窗未关）。
	//   POST → 推送脚本报告一次观测（锁车 / 车窗 / 在不在动 ＋ 各自的 stale）
	//          ⇒ 服务端推进计时器、给出结论（**脚本只读结论，不再自己比阈值**）。
	//   ⚠️ 这是「有副作用的读」⇒ **MCP 不调**（飞书随口一问不该改计时器）。
	mux.HandleFunc("POST /api/v1/cars/{id}/continuous_alerts", auth(handleContinuousAlertsObserve))
	// ⚠️ v0.66.0：车辆控制（车控下沉到本项目；Housekeeper 将来调这里）。
	//   GET  → 支持哪些动作（App 与 MCP 用它渲染）
	//   POST → 下发一条命令（/api/v1/cars/{id}/commands/{action}）
	mux.HandleFunc("GET /api/v1/cars/{id}/commands", auth(handleTeslaCommandCatalog))
	mux.HandleFunc("POST /api/v1/cars/{id}/commands/{action}", auth(handleTeslaCommand))
	// ⚠️ **v0.67.0：给下游（Housekeeper）的车辆原始数据** ——
	// **原样转发** Tesla 的响应（连信封一样），下游的归一化逻辑一行都不用改。
	mux.HandleFunc("GET /api/v1/cars/{id}/vehicle_data", auth(handleTeslaVehicleData))
	mux.HandleFunc("GET /api/v1/cars/{id}/vehicles", auth(handleTeslaVehiclesMeta))
	mux.HandleFunc("GET /api/v1/cars/{id}/vehicle_snapshot", auth(handleTeslaVehicleSnapshot))
	// ⚠️ v0.79.0 3/3：Fleet Telemetry（故障码的唯一来源）。
	//   GET  → 这台车能不能接遥测、现在接上了没
	//   POST → 下发遥测配置（走 command-proxy 签名）
	mux.HandleFunc("GET /api/v1/cars/{id}/fleet_telemetry", auth(handleFleetTelemetryStatus))
	mux.HandleFunc("POST /api/v1/cars/{id}/fleet_telemetry", auth(handleFleetTelemetryDeploy))
	// ⚠️ v0.79.0 3/3：遥测落地的故障码 / 遥测错误 / 连接状态。
	mux.HandleFunc("GET /api/v1/cars/{id}/alerts", auth(handleTelemetryAlerts))
	// ⚠️ **v0.80.0**：遥测的 **V 字段**（车主动推的车辆实时数据）。
	// 锁车 / 电量 / 胎压 / 车窗… —— 车睡着时也有「断线前的最后已知值」。
	mux.HandleFunc("GET /api/v1/cars/{id}/telemetry_state", auth(handleTelemetryState))
	// ⚠️ **v0.81.0**：遥测的**车辆实况**（解读后的胎压 / 车窗 / 门 / 哨兵 / 温度 / 充电上限）。
	// 与上面的 telemetry_state 分工：那个给原始字段流，这个给能直接用的结论。
	mux.HandleFunc("GET /api/v1/cars/{id}/telemetry_vehicle", auth(handleTelemetryVehicle))
	// ⚠️ **本轮（Gemini 三身份评审裁决）**：遥测时序只读查询（tm_telemetry_series）。
	// 收口轮实车验真 / 脚本导出 / 后续电池深度分析用；本轮 App 不调用。
	mux.HandleFunc("GET /api/v1/cars/{id}/telemetry_history", auth(handleTelemetryHistory))
	mux.HandleFunc("GET /api/v1/app/latest", auth(handleAppLatest))
	// ⚠️ **v0.100.0：用户反馈**（迭代闭环的「问题从哪来」）。
	//   GET  → 读反馈列表（新的在前，可按状态筛）
	//   POST → 提交一条（正文 + 页面/版本/车辆上下文）
	//   POST → 改状态 / 写评估结论（要处理 / 不处理+理由 / 已修好）
	//   POST → 传一张截图（multipart）
	//   GET  → 看截图
	// ⚠️ 与车况端点一样**要鉴权**：反馈与截图里可能有用户自己写的敏感内容。
	mux.HandleFunc("GET /api/v1/feedback", auth(handleUserFeedbackList))
	mux.HandleFunc("POST /api/v1/feedback", auth(handleUserFeedbackCreate))
	mux.HandleFunc("POST /api/v1/feedback/{id}/status", auth(handleUserFeedbackStatus))
	mux.HandleFunc("POST /api/v1/feedback/{id}/image", auth(handleUserFeedbackImageUpload))
	mux.HandleFunc("GET /api/v1/feedback/{id}/image", auth(handleUserFeedbackImageGet))
	mux.HandleFunc("GET /api/v1/app/staticmap", auth(handleStaticMap))
	// APK 下载（v0.243.0：短时效签名 URL —— exp + HMAC-SHA256 sig 由 /api/v1/app/latest 下发；
	// 不走 Bearer auth 因为 Android DownloadManager 无法加自定义 header；无签名/过期一律 403）
	mux.HandleFunc("/apk/", apkDownloadHandler("/apk"))

	srv := &http.Server{
		Addr:         ":" + cfg.port,
		Handler:      recoverLogger(gzipMiddleware(mux)),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

func recoverLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("PANIC %s %s: %v", r.Method, r.URL.Path, rec)
				writeErr(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
		log.Printf("%s %s -> %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(h, prefix) ||
			subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(h, prefix)), []byte(getenv("API_TOKEN", ""))) != 1 {
			writeErr(w, http.StatusUnauthorized, "token 无效")
			return
		}
		next(w, r)
	}
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeErrCode(w, code, msg, "")
}

// writeErrCode 带**机器可读错误码**的 JSON 错误响应。
//
// 为什么要错误码：App 需要区分
//   - no_data：这台车还没数据 —— **正常状态**，该走空状态引导，不该是红色错误条
//   - no_car ：根本没这台车 —— 配置错了，该提示去检查设置
//
// 光看 HTTP 状态码（都是 404）App 只能靠中文文案做字符串匹配 —— 那种做法
// 脆得很（改一个字就失效），而且对非中文文案完全失效。
func writeErrCode(w http.ResponseWriter, code int, msg, errCode string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	body := map[string]string{"error": msg}
	if errCode != "" {
		body["error_code"] = errCode
	}
	json.NewEncoder(w).Encode(body)
}

func pathID(r *http.Request) (int, error) {
	return strconv.Atoi(r.PathValue("id"))
}
