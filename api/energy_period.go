package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------- 「这段时间开得费不费电」（能耗的时间段结论） ----------
//
// ## 为什么要有它
//
// v0.228.0 给了**单趟**的复盘（「这一趟为什么费电」）、v0.229.0 给了**排行**
//（「哪几趟比平时费电」）⇒ 但车主真正会问的是「**这段时间我开得费不费电？**」
// ⇒ 一次看一趟回答不了「这段时间」。
//
// ⇒ 这一层把**同一套口径**按时间窗（本周 / 本月）聚合成**一句话**：
//
//	· 跑了多少公里、多少度电（**事实**）；
//	· 相对**同速度档基线**偏高还是偏低（**结论**）；
//	· 哪些趟次明显费电（**排行里同一个门槛**）。
//
// ## 口径：**不许另起一套**（ADR #38 / #41 / #141 / #142）
//
// · 基线 = 本车**同速度档**历史趟次的标定法 Wh/km 中位数（**排除该趟**）
//
//	⇒ 直接复用 [tripInsightBaselineFor]（与单趟复盘、排行**同一个函数**）；
//
// · 每趟的差值 = **同一份**（同一套 Wh/km 口径 + 同一个基线函数）
//
//	⇒ 期内的差值 = **按里程加权**：
//
//		偏差 = 实际度数 ÷ 「按各趟自己的同档基线折算出来的预期度数」 − 1
//
//	（分子分母都是**这一批趟**的里程加权和 ⇒ 与「每趟自己的结论」同源）；
//
// · 每趟的结论句 = **同一个渲染器**（[tripInsightVerdict]）⇒ 与单趟卡逐字相同；
//
// · 「明显费电」的门槛 = **同一个常量**（[tripRankThresholdPct] = 10%）。
//
// ## ⚠️ 短途（< 20 公里）**不进结论**，但**必须明说**
//
// ADR #141 / #142 的裁决：短途相对同距离档中位数的偏离中位 16~20%、P90 近 48%
// ⇒ 那层结论是**噪声** ⇒ 不给结论。
//
// ⇒ 但「这段时间跑了多少公里」里**短途占大头** ⇒ 默默不报 ⇒ 用户会对不上账
// ⇒ 本模块把短途的**趟数 / 公里 / 度数**如实带出，并写进口径说明（ⓘ）。
//
// ## ⚠️ 「不知道」也必须说出来
//
// · 算不出度数的趟（缺标定续航 / 标定续航没降）⇒ 计入 unmeasured_trips，
//
//	它们的度数**没有**进 total_kwh ⇒ 不假装「全都在里面」；
//
// · 长途但 Wh/km 超出合理区间（[50,400]）⇒ 计入 no_wh_trips ⇒ 不进结论范围；
//
// · 同档基线样本不足（< [tripInsightMinVerdictSamples]）⇒ 计入 few_sample_trips
//
//	⇒ 不下结论（与单趟复盘同款纪律）。
//
// ## 窗口
//
// · 「本周」= **自然周**（周一 00:00 起，服务器时区）—— ⚠️ 与 /stats 的
//
//	period=week（**近 7 个自然日**）**不是一回事**（与「本月」vs「近 30 天」同型）
//	⇒ 窗口两端写进 ⓘ ⇒ 用户看得见；
//
// · 「本月」= **自然月**（1 号 00:00 起）⇒ 复用 [monthStart]（与充电统计同一套）。

const (
	// energyPeriodWindowWeek 本周（自然周：周一 00:00 起）。
	energyPeriodWindowWeek = "week"
	// energyPeriodWindowMonth 本月（自然月：1 号 00:00 起）。
	energyPeriodWindowMonth = "month"
	// energyPeriodWindowLastWeek 上周（**上一个自然周**：上周一 00:00 → 本周一 00:00）。
	//
	// ⚠️ **为什么需要它（v0.230.0）**：周一早上问「本周」⇒ 窗口才过了几个小时
	//    ⇒ 每周一次的推送若报「本周」，多半是「没有可比行程」⇒ **等于没推**。
	//    ⇒ 推送报**已经走完的那一周**（终点固定在「本周一 00:00」）。
	energyPeriodWindowLastWeek = "last_week"
	// energyPeriodWindowLastMonth 上月（上一个自然月：上月 1 号 00:00 → 本月 1 号 00:00）。
	//
	// ⚠️ v0.254.0：记录页能耗时段与充电成本共用同一个时间窗分段器 ⇒ 两处窗口必须一致。
	energyPeriodWindowLastMonth = "last_month"
	// energyPeriodDefaultTrips 返回最费的几趟（默认）。
	energyPeriodDefaultTrips = 5
	// energyPeriodMaxTrips 返回趟数上限（别把手机变表格）。
	energyPeriodMaxTrips = 20
	// energyPeriodMinClimbKwh 爬升那半句的门槛（度数 ≥ 0.1 才值得说）。
	energyPeriodMinClimbKwh = 0.1
)

// EnergyPeriodTrip 期内一趟（**结论范围**里可比的那些）。
type EnergyPeriodTrip struct {
	// DriveID 这一趟（点进去就是它的行程详情）。
	DriveID int `json:"drive_id"`
	// StartDate 开始时刻（RFC3339，UTC）。
	StartDate time.Time `json:"start_date"`
	// StartPlace / EndPlace 起点与终点（服务端取的地名；空 = 没解析出来）。
	StartPlace string `json:"start_place"`
	EndPlace   string `json:"end_place"`
	// DistanceKm 里程（公里）。
	DistanceKm float64 `json:"distance_km"`
	// DurationMin 时长（分钟）。
	DurationMin int `json:"duration_min"`
	// AvgSpeedKph 平均车速（km/h）。
	AvgSpeedKph int `json:"avg_speed_kph"`
	// WhPerKm 这一趟的实测 Wh/km（标定法净值）。
	WhPerKm float64 `json:"wh_per_km"`
	// BaselineWhPerKm 同速度档的基线 Wh/km（**排除这一趟**）。
	BaselineWhPerKm float64 `json:"baseline_wh_per_km"`
	// DeltaPct 比基线高/低多少（%，正 = 更费电）。
	DeltaPct float64 `json:"delta_pct"`
	// OverThreshold 是否「明显费电」（≥ 门槛）。
	OverThreshold bool `json:"over_threshold"`
	// Verdict 这一趟的结论句（**服务端原文**，与单趟复盘逐字相同）。
	Verdict string `json:"verdict"`
	// EffectLine 这一趟的归因句（**服务端原文**）。
	EffectLine string `json:"effect_line"`
}

// EnergyPeriodWindow 一个可选的时间窗。
//
// ⚠️ **标签由服务端下发** ⇒ App 不自己写「本周 / 本月」
//
//	⇒ 同一件事只有一份说法（ADR #41）⇒ 改窗口名只改服务端一处。
type EnergyPeriodWindow struct {
	// Key 窗口键（week / month）。
	Key string `json:"key"`
	// Label 中文名（「本周」/「本月」）。
	Label string `json:"label"`
}

// EnergyPeriod 「这段时间开得费不费电」的结论（服务端唯一一份，ADR #41）。
type EnergyPeriod struct {
	// CarID 这台车。
	CarID int `json:"car_id"`
	// WindowKey 窗口键（week / month）。
	WindowKey string `json:"window_key"`
	// WindowLabel 窗口名（服务端唯一一份：「本周」/「本月」）。
	WindowLabel string `json:"window_label"`
	// WindowStart / WindowEnd 窗口两端（RFC3339，UTC）。
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
	// ServerTimezone 窗口是按哪个时区切的（用户看得见 ⇒ 免得对不上账）。
	ServerTimezone string `json:"server_timezone"`
	// GeneratedAt 生成时刻（RFC3339，UTC）。
	GeneratedAt time.Time `json:"generated_at"`
	// Windows **可选的时间窗**（含服务端下发的中文标签）⇒ App 不自己写窗口名。
	Windows []EnergyPeriodWindow `json:"windows"`
	// ScopeLine 结论**覆盖了几趟**（**服务端渲染**，常驻 ≤ 44）。
	//
	// ⚠️ **为什么要有它**：摘要句里的「N 趟」是**窗口内全部**的趟，
	//   而结论只覆盖**可比的那几趟** ⇒ 不说清楚 ⇒ 用户会把「27 趟」当成「27 趟都进了结论」。
	ScopeLine string `json:"scope_line"`

	// Title 推送标题（**服务端渲染** ⇒ 脚本只转述，ADR #41）。
	Title string `json:"title"`
	// Body 推送正文（**服务端渲染**，多行）。
	//
	// ⚠️ 里面是**服务端自己写的句子**（窗口 / 摘要 / 覆盖 / 结论 / 归因），
	//    ⓘ 里的口径说明**不进这里**（太长 ⇒ 推送不是文档）。
	Body string `json:"body"`

	// ── 事实（窗口内**全部**行程）──
	// TotalTrips 趟数。
	TotalTrips int `json:"total_trips"`
	// TotalKm 里程（公里；含短途）。
	TotalKm float64 `json:"total_km"`
	// TotalMinutes 总时长（分钟）。
	TotalMinutes int `json:"total_minutes"`
	// TotalKwh 用掉的度数（kWh；**只算能量可测的趟** ⇒ 缺数的趟见 UnmeasuredTrips）。
	TotalKwh *float64 `json:"total_kwh"`

	// ── 结论范围（≥ 20 公里、Wh/km 可算、同档基线样本足）──
	// ConclusionTrips 参与结论的趟数。
	ConclusionTrips int `json:"conclusion_trips"`
	// ConclusionKm 这些趟的里程（公里）。
	ConclusionKm float64 `json:"conclusion_km"`
	// ConclusionKwh 这些趟的度数（kWh）。
	ConclusionKwh *float64 `json:"conclusion_kwh"`
	// WhPerKm 期内实测 Wh/km（**里程加权**）。
	WhPerKm *float64 `json:"wh_per_km"`
	// BaselineWhPerKm 期内基线 Wh/km（**各趟自己的同档基线、按里程加权**）。
	BaselineWhPerKm *float64 `json:"baseline_wh_per_km"`
	// DeltaPct 期内比基线高/低多少（%，正 = 更费电）。
	DeltaPct *float64 `json:"delta_pct"`
	// Verdict 结论句（**服务端渲染**，常驻 ≤ 44）。
	Verdict string `json:"verdict"`
	// EffectLine 归因句（爬升那半句；**服务端渲染**）。
	EffectLine string `json:"effect_line"`
	// ClimbExtraKwh 期内爬升带来的额外度数（kWh；正 = 多耗）。
	ClimbExtraKwh *float64 `json:"climb_extra_kwh"`
	// ClimbExtraMeters 期内比各档典型多爬/少爬多少米。
	ClimbExtraMeters *float64 `json:"climb_extra_meters"`

	// ── 明显费电的趟 ──
	// ThresholdPct 「明显费电」的门槛（%）。
	ThresholdPct int `json:"threshold_pct"`
	// AboveCount 结论范围里比基线高 [ThresholdPct]% 以上的趟数。
	AboveCount int `json:"above_count"`
	// BelowCount 结论范围里比基线低 [ThresholdPct]% 以上的趟数。
	BelowCount int `json:"below_count"`
	// Trips 结论范围内**按差值倒序**的几趟（默认 5，最多 20）。
	Trips []EnergyPeriodTrip `json:"trips"`

	// ── 被排除的（**必须明说**，不许默默不报）──
	// ShortTrips 短途趟数（< 20 公里 ⇒ 不进结论，ADR #141/#142）。
	ShortTrips int `json:"short_trips"`
	// ShortKm 短途里程（公里）。
	ShortKm float64 `json:"short_km"`
	// ShortKwh 短途度数（kWh；**只算能量可测的短途**）。
	ShortKwh *float64 `json:"short_kwh"`
	// UnmeasuredTrips 算不出度数的趟数（缺标定续航 / 标定续航没降；**全部趟**）。
	UnmeasuredTrips int `json:"unmeasured_trips"`
	// ShortUnmeasuredTrips 上面那些里**属于短途**的趟数（⇒ 免得与短途重复计）。
	ShortUnmeasuredTrips int `json:"short_unmeasured_trips"`
	// NoWhTrips 长途但 Wh/km 超出合理区间（[50,400]）的趟数 ⇒ 不进结论。
	NoWhTrips int `json:"no_wh_trips"`
	// FewSampleTrips 同档基线样本不足（< 5 趟）⇒ 不下结论的趟数。
	FewSampleTrips int `json:"few_sample_trips"`
	// IncompleteRecords 窗口内**没有里程的行程记录**（这趟还没跑完 ⇒ 不是一趟行程）。
	//
	// ⚠️ 它们**不计入** TotalTrips / TotalKm / TotalMinutes（**不当「0 公里」填进合计**）
	//    ⇒ 但**必须报出来**（否则用户以为这趟不存在）。
	//
	// ⚠️ **为什么会有这种行**：TeslaMate 在车**一动**就先建一行 drives 记录，
	//    里程 / 时长 / 标定续航**全为 NULL**，等这趟跑完才回填
	//    ⇒ 任何落在「这趟还没跑完」那段时间里的窗口都会带着这么一行（v0.240.0 修的 500 根因）。
	IncompleteRecords int `json:"incomplete_records"`

	// ── 文案（服务端渲染，客户端只透传）──
	// Summary 事实摘要句（**常驻** ⇒ 宽度受 appCopyWidthLimit = 44 约束）。
	Summary string `json:"summary"`
	// Note 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ noteLineWidthLimit = 96）。
	Note string `json:"note"`
	// Caveat 算不出结论时**明说**（不给数，不编）。
	Caveat string `json:"caveat"`
}

// ── ⓘ 里的口径说明（**每行 ≤ noteLineWidthLimit = 96**，不是常驻的 44）────────
//
// ⚠️ **为什么不住在 api/app_copy.go**：那儿是**常驻**文案（≤ 44）的定义处
//
//	（Hermes 闸门 26 扫它的每一条中文）⇒ ⓘ 的长句放进去会被判超宽。
//	⇒ ⓘ 的模板住在**本模块**，宽度由单测钉住。
const (
	appCopyEnergyPeriodNoteWindowTmpl     = "窗口：%s ~ %s（%s）"
	appCopyEnergyPeriodNoteScopeTmpl      = "结论范围：期内 ≥ %d 公里、能耗可算、且同档基线样本 ≥ %d 趟的行程"
	appCopyEnergyPeriodNoteBaselineTmpl   = "基线：本车同速度档历史趟次的标定法 Wh/km 中位数（用全部历史，不用本期）"
	appCopyEnergyPeriodNoteShortTmpl      = "短途 %d 趟 %d 公里未纳入结论（每趟固定开销摊得少 ⇒ 与长途基线不可比）"
	appCopyEnergyPeriodNoteExcludedTmpl   = "另有 %d 趟长途未纳入结论（同档样本不足 / Wh/km 超区间 / 算不出度数）"
	appCopyEnergyPeriodNoteUnmeasuredTmpl = "共 %d 趟算不出度数（含短途；标定续航没降或缺）⇒ 上面的度数不含它们"
	appCopyEnergyPeriodNoteIncompleteTmpl = "另有 %d 条行程记录未完成（没有里程）⇒ 未计入趟数与结论"
	appCopyEnergyPeriodNoteThresholdTmpl  = "「明显费电」= 比同档基线高 %d%% 以上"
	appCopyEnergyPeriodNoteEnergyTmpl     = "能耗口径：标定法净值（Δ标定续航 × 效率）；空调与空驶无实测值 ⇒ 不做归因"
)

// 算不出结论时**明说**（不给数，不编）。
const (
	appCopyEnergyPeriodCaveatNoData  = "这段时间还没有行程记录"
	appCopyEnergyPeriodCaveatNoTrips = "这段时间没有 ≥ 20 公里的可比行程 ⇒ 不下结论"
	// appCopyEnergyPeriodCaveatIncompleteTmpl 窗口里**只有没跑完的记录**时用。
	//
	// ⚠️ **不许**用「这段时间还没有行程记录」那种说法 ⇒ 明明有记录，只是还没跑完
	//    ⇒ 说成「没有行程」= 把「不知道」说成「正常」（假安全）。
	appCopyEnergyPeriodCaveatIncompleteTmpl = "这段时间只有 %d 条未完成的行程记录（还没跑完）⇒ 暂时给不出结论"
)

// 推送标题（**服务端渲染** ⇒ 脚本只转述，ADR #41）。
//
// ⚠️ 不在 api/app_copy.go：那儿是**常驻**文案（≤ 44）的定义处，
//
//	而这一句只出现在**推送标题**里（App 不印它）⇒ 宽度由本模块的单测钉。
const appCopyEnergyPeriodTitleTmpl = "⚡ %s · %s用车能耗"

// energyPeriodWindowSpec 一个时间窗的定义。
type energyPeriodWindowSpec struct {
	key   string
	label string
	// start 本地时区里的窗口起点（周一 00:00 / 1 号 00:00 / 上周一 00:00）。
	start func(loc *time.Location, now time.Time) time.Time
	// end 窗口终点；nil = 「到现在」（**进行中**的窗口）。
	//
	// ⚠️ 「上周」要的是**已经走完**的一周 ⇒ 终点固定在「本周一 00:00」，
	//    不是「现在」（否则窗口会随查询时刻漂 ⇒ 两处对不上账）。
	end func(loc *time.Location, now time.Time) time.Time
}

// energyPeriodWindows 服务端认的三个窗口。
//
// ⚠️ **白名单**：未知值一律 400（不默默夹到本周）—— 与 /stats 的 period 同款纪律。
//
// ⚠️ **这一份同时是 App 界面上的时间窗标签**（随响应下发给客户端）
//
//	⇒ App 不自己写「本周 / 上周 / 本月」（ADR #41）。
var energyPeriodWindows = []energyPeriodWindowSpec{
	{key: energyPeriodWindowWeek, label: appCopyEnergyPeriodLabelWeek, start: weekStart},
	{key: energyPeriodWindowLastWeek, label: appCopyEnergyPeriodLabelLastWeek, start: lastWeekStart, end: lastWeekEnd},
	{key: energyPeriodWindowMonth, label: appCopyEnergyPeriodLabelMonth, start: monthStart},
	{key: energyPeriodWindowLastMonth, label: appCopyChargeCostLabelLastMonth, start: lastMonthStart, end: lastMonthEnd},
}

// energyPeriodWindowSpecByKey 按 key 取窗口定义。
func energyPeriodWindowSpecByKey(key string) (energyPeriodWindowSpec, bool) {
	for _, s := range energyPeriodWindows {
		if s.key == key {
			return s, true
		}
	}
	return energyPeriodWindowSpec{}, false
}

// weekStart **自然周**的起点：本周一 00:00（服务器时区）。
//
// ⚠️ 与 /stats 的 period=week（**近 7 个自然日**）**不是一回事**
//
//	（与「本月」vs「近 30 天」同型：v0.29.0 记过两者差 25.9%）
//
// ⇒ 这里的「本周」= 自然周，窗口两端写进 ⓘ ⇒ 用户看得见。
func weekStart(loc *time.Location, now time.Time) time.Time {
	y, m, d := now.Date()
	// Go 的 Weekday：周日 = 0 … 周六 = 6 ⇒ 换算成「周一 = 0 … 周日 = 6」。
	offset := (int(now.Weekday()) + 6) % 7
	return time.Date(y, m, d, 0, 0, 0, 0, loc).AddDate(0, 0, -offset)
}

// lastWeekStart **上一个自然周**的起点（上周一 00:00，服务器时区）。
//
// ⚠️ 复用 [weekStart]（不另写一套「周」的定义 ⇒ 口径不分叉）。
func lastWeekStart(loc *time.Location, now time.Time) time.Time {
	return weekStart(loc, now).AddDate(0, 0, -7)
}

// lastWeekEnd 上一个自然周的终点（本周一 00:00）—— **固定边界**。
//
// ⚠️ 不是「现在」：窗口两端写进 ⓘ 与推送正文 ⇒ 固定边界才能对得上账。
func lastWeekEnd(loc *time.Location, now time.Time) time.Time {
	return weekStart(loc, now)
}

// energyPeriodRow 窗口内一趟行程的原始行（DB）。
type energyPeriodRow struct {
	driveID   int
	startDate time.Time
	// km 里程（公里）。
	//
	// ⚠️ **可空**（nil = **没有里程**）：TeslaMate 在车一动时就先建一行 drives 记录，
	//    里程 / 时长 / 标定续航**全为 NULL**，等这趟跑完才回填
	//    ⇒ 那一行**不是一趟行程**，是「这趟还没跑完」的占位记录（v0.240.0 修的 500 根因）。
	//
	// ⚠️ **不许**把它当 0 公里填进合计（那是把「不知道」说成「0」⇒ 结论失真）
	//    ⇒ 用可空指针，让编译器逼着每个使用点先判 nil。
	km          *float64
	minutes     float64
	ascentM     float64
	descentM    float64
	startRated  *float64
	endRated    *float64
	efficiency  float64
	avgSpeedKph int
}

// sqlEnergyPeriodTrips 窗口内的**全部**行程（短途也要 ⇒ 才能如实报「跑了多少公里」）。
//
// ⚠️ **时间列是 UTC naive** ⇒ 必须写成 (d.start_date AT TIME ZONE 'UTC') >= $2
//
//	（与 sqlStatsDrives 同一写法；❌ 直接 d.start_date >= $2 会按会话时区偏 8 小时）。
const sqlEnergyPeriodTrips = `
SELECT d.id,
       d.start_date,
       d.distance::float8,
       COALESCE(d.duration_min, 0)::float8,
       COALESCE(d.ascent, 0)::float8,
       COALESCE(d.descent, 0)::float8,
       d.start_rated_range_km::float8,
       d.end_rated_range_km::float8,
       COALESCE(c.efficiency, 0)::float8,
       CASE WHEN d.duration_min > 0 AND d.distance IS NOT NULL
            THEN round(d.distance::numeric / d.duration_min * 60)::int
            ELSE 0 END
FROM drives d
JOIN cars c ON c.id = d.car_id
WHERE d.car_id = $1
  AND (d.start_date AT TIME ZONE 'UTC') >= $2
  AND (d.start_date AT TIME ZONE 'UTC') <= $3
ORDER BY d.start_date DESC`

// energyPeriodScanner 扫一行（**只声明 Scan** ⇒ 单测能塞一个假的进来模拟 NULL）。
type energyPeriodScanner interface {
	Scan(dest ...any) error
}

// energyPeriodScanTargets 扫描目标（**顺序与 [sqlEnergyPeriodTrips] 的列一一对应**）。
//
// ⚠️ **顺序不许单独改**：改了就得连 SQL 一起改（单测里有一条钉住两边的列数）。
func energyPeriodScanTargets(r *energyPeriodRow) []any {
	return []any{
		&r.driveID, &r.startDate, &r.km, &r.minutes, &r.ascentM, &r.descentM,
		&r.startRated, &r.endRated, &r.efficiency, &r.avgSpeedKph,
	}
}

// scanEnergyPeriodRow 扫一行。
//
// ⚠️ **为什么抽出来**：v0.240.0 之前这里直接把 NULL 里程扫进 **float64
//
//	⇒ 报 “can't scan into dest[2]: cannot scan NULL into *float64” ⇒ 整个端点 500。
//	抽成函数后，单测能**真的**模拟一次「驱动把 NULL 递进来」⇒ 钉住这个场景。
func scanEnergyPeriodRow(rows energyPeriodScanner) (energyPeriodRow, error) {
	var r energyPeriodRow
	if err := rows.Scan(energyPeriodScanTargets(&r)...); err != nil {
		return r, err
	}
	return r, nil
}

// loadEnergyPeriodRows 取窗口内的全部行程。
func loadEnergyPeriodRows(ctx context.Context, carID int, ws, we time.Time) ([]energyPeriodRow, error) {
	rows, err := db.Query(ctx, sqlEnergyPeriodTrips, carID, ws, we)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []energyPeriodRow{}
	for rows.Next() {
		r, err := scanEnergyPeriodRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// energyPeriodTripKwh 这一趟用掉多少度（**标定法净值**口径）。
//
// 度数 = Δ标定续航 × 效率（efficiency 是 kWh/km ⇒ 乘出来就是 kWh）。
// ⚠️ 与 Wh/km 口径**同源**（wh_per_km = Δ标定续航 × 效率 × 1000 / km）。
// ⚠️ 标定续航**不降反升**（温度 / 胎压 / 充电后重算）⇒ 算不出 ⇒ 返回 false（不给数，不编）。
func energyPeriodTripKwh(r energyPeriodRow) (float64, bool) {
	if r.km == nil || r.startRated == nil || r.endRated == nil || r.efficiency <= 0 || *r.km <= 0.1 {
		return 0, false
	}
	delta := *r.startRated - *r.endRated
	if delta <= 0 {
		return 0, false
	}
	return delta * r.efficiency, true
}

// energyPeriodTrip 一趟参与结论的行程（纯数据 ⇒ 纯函数可单测）。
type energyPeriodTrip struct {
	driveID     int
	startDate   time.Time
	km          float64
	minutes     float64
	avgSpeedKph float64
	whPerKm     float64
	baseline    float64
	deltaPct    float64
	climbExtra  float64
	climbMeters float64
}

// energyPeriodStats 分类后的聚合素材（纯数据 ⇒ 纯函数可单测）。
type energyPeriodStats struct {
	totalTrips      int
	totalKm         float64
	totalMinutes    int
	totalKwh        float64
	kwhMeasured     bool
	shortTrips      int
	shortKm         float64
	shortKwh        float64
	shortKwhOK      bool
	unmeasured      int
	shortUnmeasured int
	longUnmeasured  int
	noWh            int
	fewSample       int
	noBaseline      int
	// incomplete 窗口里**没有里程的行程记录**（这趟还没跑完 ⇒ 不是一趟行程）。
	//
	// ⚠️ 它们**不进** totalTrips / totalKm / totalMinutes（不当 0 公里填进去）
	//    ⇒ 但要**报出来**（不许默默不报）。
	incomplete int
	conclusion []energyPeriodTrip
}

// classifyEnergyPeriod 把窗口内的行程分类（**事实** / **短途** / **不进结论** / **进结论**）。
//
// ⚠️ 「进结论」的四个条件**逐条**与单趟复盘（ADR #141）对齐：
//
//	① 里程 ≥ [consumptionMinKm]（20 公里）—— 短途不进（ADR #142）；
//	② Wh/km 算得出来且在合理区间 —— 与 [tripInsightWhPerKm] **同一个函数**；
//	③ 有同档基线 —— 与 [tripInsightBaselineFor] **同一个函数**；
//	④ 基线样本 ≥ [tripInsightMinVerdictSamples]（5 趟）—— 与单趟「不下结论」同门槛。
func classifyEnergyPeriod(rows []energyPeriodRow, pool []climbCalibRow, model *ClimbModel) *energyPeriodStats {
	st := &energyPeriodStats{}
	for _, r := range rows {
		// ⚠️ **没有里程的记录** = 这趟**还没跑完**（TeslaMate 先建行、后回填）
		//    ⇒ 它**不是一趟行程** ⇒ 不进趟数 / 里程 / 结论；
		//    ⇒ **不许**当 0 公里填进合计（那会把「不知道」说成「0」⇒ 结论失真）；
		//    ⇒ 但**必须明说**（note 一行 ＋ 计数字段 ＋ 空窗口时的 caveat）。
		if r.km == nil {
			st.incomplete++
			continue
		}
		km := *r.km
		st.totalTrips++
		st.totalKm += km
		st.totalMinutes += int(r.minutes)

		kwh, hasKwh := energyPeriodTripKwh(r)
		if hasKwh {
			st.totalKwh += kwh
			st.kwhMeasured = true
		}

		if km < consumptionMinKm {
			// 短途：**不进结论**（ADR #141/#142）⇒ 但如实报出来（趟数 / 公里 / 度数）。
			st.shortTrips++
			st.shortKm += km
			if hasKwh {
				st.shortKwh += kwh
				st.shortKwhOK = true
			} else {
				// 算不出度数 ⇒ 它的度数**没有**进 total_kwh ⇒ 必须明说（且只算一次）。
				st.shortUnmeasured++
				st.unmeasured++
			}
			continue
		}

		// 长途：Wh/km 必须**与单趟复盘同一套** ⇒ 算不出来 / 超区间 ⇒ 不进结论。
		//
		// ⚠️ **算不出度数的**只计入 unmeasured（一次）⇒ 不再重复计入 noWh
		//	⇒ 一个事实只算一次（ADR #38）。
		if !hasKwh {
			st.longUnmeasured++
			st.unmeasured++
			continue
		}
		wh, ok := tripInsightWhPerKm(km, r.startRated, r.endRated, r.efficiency)
		if !ok {
			st.noWh++
			continue
		}
		base, ok2 := tripInsightBaselineFor(pool, r.driveID, float64(r.avgSpeedKph))
		if !ok2 {
			st.noBaseline++
			continue
		}
		if base.Samples < tripInsightMinVerdictSamples {
			st.fewSample++
			continue
		}
		it := energyPeriodTrip{
			driveID:     r.driveID,
			startDate:   r.startDate,
			km:          km,
			minutes:     r.minutes,
			avgSpeedKph: float64(r.avgSpeedKph),
			whPerKm:     wh,
			baseline:    base.WhPerKm,
			deltaPct:    (wh/base.WhPerKm - 1.0) * 100.0,
		}
		// 爬升归因（**同一套**系数与同一套分档）。
		if model != nil && model.Basis == "calib_net" && km > 0 && r.avgSpeedKph > 0 {
			if lo, hi, ok3 := tripInsightBucketRange(float64(r.avgSpeedKph)); ok3 {
				gUp := r.ascentM / km
				gDn := r.descentM / km
				if _, _, _, _, extra, extraM, ok4 := tripInsightClimb(model, lo, hi, gUp, gDn, km); ok4 {
					it.climbExtra = extra
					it.climbMeters = extraM
				}
			}
		}
		st.conclusion = append(st.conclusion, it)
	}
	return st
}

// aggregateEnergyPeriod 期内聚合（**纯函数** ⇒ 可单测）。
//
// ⚠️ **偏差**按**里程加权**：实际度数 ÷ 「按各趟自己的同档基线折算的预期度数」 − 1
//
//	⇒ 与「每趟自己的结论」同源（不是把各趟百分比平均一遍）。
func aggregateEnergyPeriod(st *energyPeriodStats) (
	whPerKm, baseline, delta, climbKwh, climbMeters *float64) {
	if len(st.conclusion) == 0 {
		return nil, nil, nil, nil, nil
	}
	var sumKm, sumWhKm, sumBaseKm, sumClimbWhKm, sumClimbM float64
	for _, it := range st.conclusion {
		sumKm += it.km
		sumWhKm += it.whPerKm * it.km
		sumBaseKm += it.baseline * it.km
		sumClimbWhKm += it.climbExtra * it.km
		sumClimbM += it.climbMeters
	}
	if sumKm <= 0 {
		return nil, nil, nil, nil, nil
	}
	w := sumWhKm / sumKm
	b := sumBaseKm / sumKm
	d := (w/b - 1.0) * 100.0
	ck := sumClimbWhKm / 1000.0
	cm := sumClimbM
	return &w, &b, &d, &ck, &cm
}

// buildEnergyPeriod 组装结论（**纯函数** ⇒ 可单测）。
//
// @param rows 窗口内的**全部**行程。
// @param pool 基线样本池（**全部历史**的 ≥ 20 公里行程 ⇒ 与排行同一套）。
// @param model 爬升标定模型（nil / 失败 ⇒ 不做归因，不编）。
// @param labels 起终点地名。
func buildEnergyPeriod(spec energyPeriodWindowSpec, ws, we time.Time, loc *time.Location, tz string,
	rows []energyPeriodRow, pool []climbCalibRow, model *ClimbModel,
	labels map[int][2]string, limit int) *EnergyPeriod {

	st := classifyEnergyPeriod(rows, pool, model)
	whPerKm, baseline, delta, climbKwh, climbMeters := aggregateEnergyPeriod(st)

	out := &EnergyPeriod{
		WindowKey:            spec.key,
		WindowLabel:          spec.label,
		WindowStart:          ws,
		WindowEnd:            we,
		ServerTimezone:       tz,
		GeneratedAt:          time.Now().UTC(),
		TotalTrips:           st.totalTrips,
		TotalKm:              round1(st.totalKm),
		TotalMinutes:         st.totalMinutes,
		ConclusionTrips:      len(st.conclusion),
		ThresholdPct:         tripRankThresholdPct,
		Trips:                []EnergyPeriodTrip{},
		ShortTrips:           st.shortTrips,
		ShortKm:              round1(st.shortKm),
		UnmeasuredTrips:      st.unmeasured,
		ShortUnmeasuredTrips: st.shortUnmeasured,
		NoWhTrips:            st.noWh,
		FewSampleTrips:       st.fewSample + st.noBaseline,
		IncompleteRecords:    st.incomplete,
	}
	if st.kwhMeasured {
		v := round1(st.totalKwh)
		out.TotalKwh = &v
	}
	if st.shortKwhOK {
		v := round1(st.shortKwh)
		out.ShortKwh = &v
	}
	// 结论范围（里程 / 度数）。
	var cKm, cKwh float64
	for _, it := range st.conclusion {
		cKm += it.km
		cKwh += it.whPerKm * it.km / 1000.0
	}
	out.ConclusionKm = round1(cKm)
	if len(st.conclusion) > 0 {
		v := round1(cKwh)
		out.ConclusionKwh = &v
	}
	out.WhPerKm = whPerKm
	out.BaselineWhPerKm = baseline
	out.DeltaPct = delta
	out.ClimbExtraKwh = climbKwh
	out.ClimbExtraMeters = climbMeters

	// 明显费电 / 省电的趟数（**同一个门槛常量** ⇒ 与排行一致）。
	for _, it := range st.conclusion {
		if it.deltaPct >= float64(tripRankThresholdPct) {
			out.AboveCount++
		}
		if it.deltaPct <= -float64(tripRankThresholdPct) {
			out.BelowCount++
		}
	}

	// 趟列表（按差值倒序 ⇒ 最费的在前）。
	sorted := make([]energyPeriodTrip, len(st.conclusion))
	copy(sorted, st.conclusion)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].deltaPct > sorted[j].deltaPct
	})
	if limit > 0 && len(sorted) > limit {
		sorted = sorted[:limit]
	}
	for _, it := range sorted {
		lbl := labels[it.driveID]
		row := EnergyPeriodTrip{
			DriveID:         it.driveID,
			StartDate:       it.startDate.UTC(),
			StartPlace:      lbl[0],
			EndPlace:        lbl[1],
			DistanceKm:      round1(it.km),
			DurationMin:     int(it.minutes),
			AvgSpeedKph:     int(it.avgSpeedKph),
			WhPerKm:         round1(it.whPerKm),
			BaselineWhPerKm: round1(it.baseline),
			DeltaPct:        round1(it.deltaPct),
			OverThreshold:   it.deltaPct >= float64(tripRankThresholdPct),
		}
		hasClimb := it.climbExtra >= tripInsightMinClimbWhPerKm || it.climbExtra <= -tripInsightMinClimbWhPerKm
		row.Verdict = tripInsightVerdict(it.deltaPct, hasClimb, it.climbMeters)
		if it.climbExtra != 0 {
			row.EffectLine = tripInsightEffectLine(it.climbExtra, it.km)
		}
		out.Trips = append(out.Trips, row)
	}

	// 结论句 ＋ 归因句 ＋ 事实摘要 ＋ 口径说明。
	if delta != nil {
		hasClimb := climbKwh != nil && math.Abs(*climbKwh) >= energyPeriodMinClimbKwh
		out.Verdict = energyPeriodVerdict(*delta, hasClimb, derefOr(climbMeters, 0))
		if hasClimb {
			out.EffectLine = energyPeriodEffectLine(*climbKwh)
		}
	}
	// 可选的时间窗（**标签由服务端下发** ⇒ App 不自己写「本周 / 本月」）。
	out.Windows = []EnergyPeriodWindow{}
	for _, w := range energyPeriodWindows {
		out.Windows = append(out.Windows, EnergyPeriodWindow{Key: w.key, Label: w.label})
	}
	if len(st.conclusion) > 0 {
		out.ScopeLine = fmt.Sprintf(appCopyEnergyPeriodScopeTmpl,
			len(st.conclusion), int(consumptionMinKm))
	}
	out.Summary = energyPeriodSummary(spec.label, st, out.AboveCount, out.BelowCount)
	out.Note = energyPeriodNote(ws, we, loc, tz, st, tripRankThresholdPct)
	out.Caveat = energyPeriodCaveat(st)
	return out
}

// energyPeriodSummary 事实摘要句（**服务端渲染** ⇒ 两端同一句，ADR #41）。
func energyPeriodSummary(label string, st *energyPeriodStats, above, below int) string {
	kwh := 0
	if st.kwhMeasured {
		kwh = int(math.Round(st.totalKwh))
	}
	switch {
	case above > 0:
		return fmt.Sprintf(appCopyEnergyPeriodSummaryHotTmpl, label, st.totalTrips,
			int(math.Round(st.totalKm)), kwh, above)
	case below > 0:
		return fmt.Sprintf(appCopyEnergyPeriodSummaryCoolTmpl, label, st.totalTrips,
			int(math.Round(st.totalKm)), kwh, below)
	default:
		return fmt.Sprintf(appCopyEnergyPeriodSummaryTmpl, label, st.totalTrips,
			int(math.Round(st.totalKm)), kwh)
	}
}

// energyPeriodVerdict 结论句（**服务端渲染**，宽度受 app_copy.go 约束）。
func energyPeriodVerdict(deltaPct float64, hasClimb bool, extraMeters float64) string {
	pct := int(math.Round(math.Abs(deltaPct)))
	high := deltaPct >= 0
	meters := int(math.Round(math.Abs(extraMeters)))
	// ⚠️ **v0.230.0 实测修正**：那半句是**因** ⇒ 只有**爬升偏差与能量偏差同向**
	//    （费电 + 多爬 / 省电 + 少爬）时才说它；否则**不说**（归因句仍给净效果）。
	//    ⚠️ 原来按「能量差的符号」选词 ⇒ 实测「少爬 408 米」印成「多爬约 408 米」，
	//    与同一屏的归因句「下坡回充多约 4.6 度」自相矛盾 ⇒ 假事实。
	climbExplains := hasClimb && ((high && extraMeters > 0) || (!high && extraMeters < 0))
	switch {
	case pct < 3:
		return fmt.Sprintf(appCopyEnergyPeriodEvenTmpl, pct)
	case high && climbExplains:
		return fmt.Sprintf(appCopyEnergyPeriodHighClimbTmpl, pct, meters)
	case high:
		return fmt.Sprintf(appCopyEnergyPeriodHighTmpl, pct)
	case climbExplains:
		return fmt.Sprintf(appCopyEnergyPeriodLowClimbTmpl, pct, meters)
	default:
		return fmt.Sprintf(appCopyEnergyPeriodLowTmpl, pct)
	}
}

// energyPeriodEffectLine 归因句（**服务端渲染**）。
//
// ⚠️ **复用**单趟那两句（appCopyTripEnergyClimbUpTmpl / DownTmpl）
// ⇒ 同一件事只有一份说法（ADR #41）。
func energyPeriodEffectLine(climbKwh float64) string {
	if climbKwh > 0 {
		return fmt.Sprintf(appCopyTripEnergyClimbUpTmpl, climbKwh)
	}
	return fmt.Sprintf(appCopyTripEnergyClimbDownTmpl, -climbKwh)
}

// energyPeriodNote 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ 96）。
func energyPeriodNote(ws, we time.Time, loc *time.Location, tz string,
	st *energyPeriodStats, threshold int) string {
	lines := []string{}
	lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteWindowTmpl,
		ws.In(loc).Format("2006-01-02 15:04"), we.In(loc).Format("2006-01-02 15:04"), tz))
	lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteScopeTmpl,
		int(consumptionMinKm), tripInsightMinVerdictSamples))
	lines = append(lines, appCopyEnergyPeriodNoteBaselineTmpl)
	if st.shortTrips > 0 {
		lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteShortTmpl,
			st.shortTrips, int(math.Round(st.shortKm))))
	}
	// 长途里**没进结论**的趟数（同档样本不足 / Wh/km 超区间 / 算不出度数）。
	if longExcluded := st.noWh + st.fewSample + st.noBaseline + st.longUnmeasured; longExcluded > 0 {
		lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteExcludedTmpl, longExcluded))
	}
	// 算不出度数的趟（**含短途**）⇒ 上面的度数不含它们。
	if st.unmeasured > 0 {
		lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteUnmeasuredTmpl, st.unmeasured))
	}
	// **没跑完**的行程记录（没有里程）⇒ 不计入趟数与结论（但必须明说）。
	if st.incomplete > 0 {
		lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteIncompleteTmpl, st.incomplete))
	}
	lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteThresholdTmpl, threshold))
	lines = append(lines, appCopyEnergyPeriodNoteEnergyTmpl)
	return joinLines(lines)
}

// energyPeriodCaveat 算不出结论时**明说**（不给数，不编）。
func energyPeriodCaveat(st *energyPeriodStats) string {
	switch {
	case st.totalTrips == 0 && st.incomplete > 0:
		// ⚠️ 明明有记录（只是还没跑完）⇒ 不许说成「还没有行程记录」
		//    （把「不知道」说成「没有」= 假安全）。
		return fmt.Sprintf(appCopyEnergyPeriodCaveatIncompleteTmpl, st.incomplete)
	case st.totalTrips == 0:
		return appCopyEnergyPeriodCaveatNoData
	case len(st.conclusion) == 0:
		return appCopyEnergyPeriodCaveatNoTrips
	}
	return ""
}

// renderEnergyPeriodPush 渲染**推送**用的标题与正文（**服务端渲染** ⇒ 脚本只转述）。
//
// ⚠️ **为什么在服务端渲染**：推送正文要是脚本自己拼的，就多了一份措辞
//
//	⇒ App 那张卡与飞书那条可能各说各话（ADR #41）。
//	⇒ 标题与正文都在这里出，**脚本一个字都不加**。
//
// ⚠️ 正文里的每一句都是**服务端自己的句子**（窗口 / 摘要 / 覆盖 / 结论 / 归因）；
//
//	ⓘ 的口径说明**不进这里**（七行 ⇒ 推送不是文档）。
func renderEnergyPeriodPush(carName string, out *EnergyPeriod, loc *time.Location) (string, string) {
	if carName == "" {
		carName = "车辆"
	}
	title := fmt.Sprintf(appCopyEnergyPeriodTitleTmpl, carName, out.WindowLabel)
	lines := []string{}
	// 窗口两端：**复用 ⓘ 里那一句**（不多写一份措辞）。
	lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteWindowTmpl,
		out.WindowStart.In(loc).Format("2006-01-02 15:04"),
		out.WindowEnd.In(loc).Format("2006-01-02 15:04"),
		out.ServerTimezone))
	// ⚠️ **没有结论** ⇒ 正文给服务端那句「为什么给不出结论」，
	//    **不写「0 趟 0 公里」**（那看起来像 App 出故障 ⇒ 假故障）。
	if out.Caveat != "" {
		// ⚠️ **v0.231.0（实测修正）**：caveat 分两种，这里只补**确实开了车**的那一种：
		//   ① 确实没有行程 ⇒ 只给 caveat（写「0 趟 0 公里」会是假故障 ⇒ 不写）；
		//   ② 开了车、但没有一趟 ≥ 20 公里（给不出能耗对比）⇒
		//      **摘要也要给**（否则车主只看到「没有可比行程」，看不到「上周开了 12 趟」）。
		if out.TotalTrips > 0 && out.Summary != "" {
			lines = append(lines, out.Summary)
		}
		lines = append(lines, out.Caveat)
		return title, strings.Join(lines, "\n")
	}
	// 事实摘要句（服务端原文）。
	lines = append(lines, out.Summary)
	// 结论覆盖范围（空 ⇒ 这段没有可比行程，服务端已给了 caveat）。
	if out.ScopeLine != "" {
		lines = append(lines, out.ScopeLine)
	}
	// 结论句（服务端原文；没有结论时为空 ⇒ 不给）。
	if out.Verdict != "" {
		lines = append(lines, out.Verdict)
	}
	// 归因句（服务端原文；爬升那半句）。
	if out.EffectLine != "" {
		lines = append(lines, out.EffectLine)
	}
	return title, strings.Join(lines, "\n")
}

// joinLines 拼多行（ⓘ 里逐行印 ⇒ 每行各自算宽度）。
func joinLines(lines []string) string {
	out := ""
	for i, l := range lines {
		if i > 0 {
			out += "\n"
		}
		out += l
	}
	return out
}

// handleEnergyPeriod 「这段时间开得费不费电」。
//
// GET /api/v1/cars/{car_id}/energy_period?window=week|month&trips=5
func handleEnergyPeriod(w http.ResponseWriter, r *http.Request) {
	carID, err := strconv.Atoi(r.PathValue("car_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "car id 无效")
		return
	}
	key := r.URL.Query().Get("window")
	if key == "" {
		key = energyPeriodWindowWeek
	}
	spec, ok := energyPeriodWindowSpecByKey(key)
	if !ok {
		writeErr(w, http.StatusBadRequest, "window 只认 week / last_week / month / last_month")
		return
	}
	tz := getenv("TZ_NAME", "Asia/Shanghai")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "时区无效: "+tz)
		return
	}
	limit := energyPeriodDefaultTrips
	if v := r.URL.Query().Get("trips"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= energyPeriodMaxTrips {
			limit = n
		}
	}
	now := time.Now()
	ws := spec.start(loc, now).UTC()
	we := now.UTC()
	if spec.end != nil {
		// 「上周」这类**已经走完**的窗口 ⇒ 终点是固定边界（不是「现在」）。
		we = spec.end(loc, now).UTC()
	}
	ctx := context.Background()
	rows, err := loadEnergyPeriodRows(ctx, carID, ws, we)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 基线池 = **全部历史**（与排行同一套 ⇒ 基线不随窗口漂）。
	pool, err := loadClimbCalibRows(ctx, carID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 归因模型：取不到就**不做归因**（不给数，不编）。
	model, _ := computeClimbCalib(carID)
	labels := loadTripRankLabels(ctx, carID, ws)
	out := buildEnergyPeriod(spec, ws, we, loc, tz, rows, pool, &model, labels, limit)
	out.CarID = carID
	// 推送用的标题与正文**也在服务端渲染** ⇒ 脚本只转述（ADR #41）。
	out.Title, out.Body = renderEnergyPeriodPush(carDisplayName(carID), out, loc)
	writeJSON(w, out)
}
