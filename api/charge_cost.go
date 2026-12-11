package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------- 「充电成本账单」（阶段③第 1 轮：**服务端唯一一份判定**） ----------
//
// ## 这一层回答什么
//
// 车主的问题：「**这段时间我充电花了多少钱？钱花在哪儿？**」
//
// ⇒ 服务端按**固定电价**把窗口内的每一场充电换算成钱，并给出：
//
//	· 这段时间充了多少度、花了多少钱（事实）；
//	· **每次**充电各花了多少（逐场明细）；
//	· 算不出度数的场次**单独计数并明说**（不许装成 0）。
//
// ## 口径（ADR #146）
//
// · **电价固定 1 元/度**（车主 2026-12-12 定：「电价按固定的1元来计算。」）
//
//	⇒ 不分峰谷；**家充与公共充电同档**（不在自家充就不便宜）。
//
// · **结算度数 = 桩的网侧送出**（`charge_energy_used`）
//
//	⇒ 电费是按**桩的计量**算的；与既有 `/cost_summary` **同一套**口径
//	⇒ 两处不会对不上账（ADR #38：同一件事只有一份说法）。
//
// · **电池实充**（`charge_energy_added`）作为**另一个口径的事实**一并给出
//
//	⇒ 两个数不一样是**事实**（本机全库 101 场同时有值时，网侧送出比电池实充多约 7%）
//	⇒ 必须明说，否则用户会以为「充了 60 度却算了 60 度的钱」是错的。
//
// · **窗口与阶段①「能耗的时间段结论」同一套**（同一批起点函数）
//
//	⇒ 同一个「上周」在两个端点里指的是**同一段时间**（口径不分叉）。
//
// ## ⚠️ 为什么不读 TeslaMate 的 `cost` 列
//
// 那一列的官方语义是「**本场总费用**」，且**默认不填**
// ⇒ 本机实测 107 场**全为 NULL**（`cost_pos = 0`）
// ⇒ 拿它当费用来源 ⇒ **永远是 0 元**（假数字）
// ⇒ 费用只能按电价**算**出来（本轮 `note` 里把这句事实写出来）。
//
// ## ⚠️ 「家充 / 公共充电」不去区分
//
// 车主定的电价**家充与公共同档** ⇒ 成本上**不需要**分家充/公共。
// ⇒ 现有记录也**分不出**：`geofence_id` 本机 107 场**全为 NULL**
// （「家」围栏是 2026-10-25 才建的，在全部数据之后）
// ⇒ 本轮**不区分**，并在 `note` 里**如实写明这个限制**（不说「分不出来」以外的话）。

const (
	// chargeCostPriceYuanPerKwh 结算电价（元/度）。
	//
	// ⚠️ **车主 2026-12-12 明确指示**：「电价按固定的1元来计算。」
	//	⇒ **固定一档**、不分峰谷、家充与公共同档。
	//	⇒ 这是**唯一的电价事实源**：服务端算一次，客户端与推送只转述（ADR #41）。
	chargeCostPriceYuanPerKwh = 1.0
	// chargeCostCurrency 币种（元）。
	chargeCostCurrency = "CNY"
)

// ── ⓘ 里的口径说明（**每行 ≤ noteLineWidthLimit = 96**，不是常驻的 44）────
//
// ⚠️ **为什么不住在 api/app_copy.go**：那儿是**常驻**文案（≤ 44）的定义处
//
//	（Hermes 闸门 26 扫它的每一条中文）⇒ ⓘ 的长句放进去会被判超宽。
//	⇒ ⓘ 的模板住在**本模块**，宽度由单测钉住（与阶段①同一套路）。
const (
	// chargeCostNotePriceTmpl 电价口径（**车主定的**）。
	chargeCostNotePriceTmpl = "电价：固定 1 元/度（不分峰谷；家充与公共充电同档）"
	// chargeCostNoteBillingTmpl 结算度数的口径。
	chargeCostNoteBillingTmpl = "结算度数：桩的网侧送出（charge_energy_used）—— 电费按这个数算"
	// chargeCostNoteAddedTmpl 两个口径的差（**同一批场次**；有差才说）。
	chargeCostNoteAddedTmpl = "同样 %d 场里：电池实充 %s 度，与网侧送出差 %s 度 ⇒ 两个口径"
	// chargeCostNoteGeofenceTmpl 家充 / 公共充电分不分得出来（**按实际数据说**）。
	chargeCostNoteGeofenceTmpl = "家充归属：窗口内 %d 场带围栏归属；分不出的按同一档电价结算"
	// chargeCostNoteCostColTmpl TeslaMate 自己记的费用（**运行时事实**）。
	chargeCostNoteCostColTmpl = "TeslaMate 自己记的费用：窗口内 %d 场有值 ⇒ 这里的费用是按电价算的"
	// chargeCostNoteUnknownTmpl 算不出度数的场次（**必须明说**）。
	chargeCostNoteUnknownTmpl = "另有 %d 场没有度数记录 ⇒ 没算进上面的度数与费用"
	// chargeCostNoteWindowTmpl 窗口口径与阶段①的关系。
	chargeCostNoteWindowTmpl = "窗口口径与「这段时间开得费不费电」同一套（自然周 / 自然月，服务器时区）"
)

// ── 推送用的标题与正文零件（**不是 App 常驻文案** ⇒ 不住在 app_copy.go）────
//
// ⚠️ 宽度由本模块的单测钉住（ⓘ 行 ≤ 96；标题 ≤ 44）。
const (
	// chargeCostPushTitleTmpl 推送标题。
	chargeCostPushTitleTmpl = "🔋 %s · %s充电花费"
	// chargeCostPushSessionTmpl 推送正文里的一场（逐场明细）。
	chargeCostPushSessionTmpl = "· %s 充 %s 度 · %s 元"
)

// ── 窗口（**与阶段①同一批起点函数**）────────────────────────────────
//
// ⚠️ 「本周 / 上周 / 本月」三档**直接复用** [weekStart] / [lastWeekStart] / [monthStart]
//
//	⇒ 不是「照抄一遍」⇒ 同一个「本周」在两个端点里指的是**同一段时间**。
//
// · week       = 本周（**自然周**：周一 00:00 起 → 现在）
// · last_week  = 上周（**上一个自然周**：上周一 00:00 → 本周一 00:00，**固定边界**）
// · month      = 本月（**自然月**：1 号 00:00 起 → 现在）
// · last_month = 上月（**上一个自然月**：上月 1 号 00:00 → 本月 1 号 00:00，**固定边界**）
//
// ⚠️ **上月是阶段①没有的一档** ⇒ 它由 [monthStart] 往前推一个月得出
//	⇒ 与「本月」同一套定义，不另写一套「月」。

const (
	chargeCostWindowWeek      = "week"
	chargeCostWindowLastWeek  = "last_week"
	chargeCostWindowMonth     = "month"
	chargeCostWindowLastMonth = "last_month"
	chargeCostWindowDefault   = chargeCostWindowWeek
	chargeCostMaxPushSessions = 3
)

// chargeCostWindows 服务端认的四个窗口（**白名单** ⇒ 未知值 400）。
//
// ⚠️ 复用 [energyPeriodWindowSpec] 这个结构 ⇒ 窗口的**定义方式**与阶段①完全一致。
var chargeCostWindows = []energyPeriodWindowSpec{
	{key: chargeCostWindowWeek, label: appCopyEnergyPeriodLabelWeek, start: weekStart},
	{key: chargeCostWindowLastWeek, label: appCopyEnergyPeriodLabelLastWeek, start: lastWeekStart, end: lastWeekEnd},
	{key: chargeCostWindowMonth, label: appCopyEnergyPeriodLabelMonth, start: monthStart},
	{key: chargeCostWindowLastMonth, label: appCopyChargeCostLabelLastMonth, start: lastMonthStart, end: lastMonthEnd},
}

// chargeCostWindowSpecByKey 按 key 取窗口定义。
func chargeCostWindowSpecByKey(key string) (energyPeriodWindowSpec, bool) {
	for _, s := range chargeCostWindows {
		if s.key == key {
			return s, true
		}
	}
	return energyPeriodWindowSpec{}, false
}

// lastMonthStart **上一个自然月**的起点（上月 1 号 00:00，服务器时区）。
//
// ⚠️ **由 [monthStart] 推出**（不另写一套「月」的定义 ⇒ 口径不分叉）。
func lastMonthStart(loc *time.Location, now time.Time) time.Time {
	return monthStart(loc, now).AddDate(0, -1, 0)
}

// lastMonthEnd 上一个自然月的终点（本月 1 号 00:00）—— **固定边界**。
//
// ⚠️ 与 [lastWeekEnd] 同款：终点是**边界**，不是「现在」⇒ 两处对得上账。
func lastMonthEnd(loc *time.Location, now time.Time) time.Time {
	return monthStart(loc, now)
}

// ---------- 响应结构（服务端唯一定义，App 与推送只读）────────────────

// ChargeCostWindow 一个可选的时间窗（**标签由服务端下发** ⇒ App 不自己写窗口名）。
type ChargeCostWindow struct {
	// Key 窗口键（week / last_week / month / last_month）。
	Key string `json:"key"`
	// Label 中文名（「本周」/「上周」/「本月」/「上月」）。
	Label string `json:"label"`
}

// ChargeCostSession 一场充电（**「每次充电花了多少」的逐场明细**）。
type ChargeCostSession struct {
	// SessionID 这场充电的会话 id（点进去就是它的曲线）。
	SessionID int `json:"session_id"`
	// StartDate 开始时刻（RFC3339，UTC）。
	StartDate time.Time `json:"start_date"`
	// DurationMin 时长（分钟；TeslaMate 没记就是 null）。
	DurationMin *int `json:"duration_min"`
	// EnergyUsedKwh **网侧送出**（kWh；结算度数；没记 = null）。
	EnergyUsedKwh *float64 `json:"energy_used_kwh"`
	// EnergyAddedKwh **电池实充**（kWh；另一个口径的事实；没记 = null）。
	EnergyAddedKwh *float64 `json:"energy_added_kwh"`
	// BillKwh **结算度数**（kWh；= 网侧送出；算不出来 = null）。
	BillKwh *float64 `json:"bill_kwh"`
	// CostYuan 这场**花了多少钱**（元；算不出来 = null ⇒ 不写 0）。
	CostYuan *float64 `json:"cost_yuan"`
	// StartSoc / EndSoc 起止电量（%）。
	StartSoc *int `json:"start_soc"`
	EndSoc   *int `json:"end_soc"`
	// IsDC 是否直流（会话级判据，见 cteChargeDC）。
	IsDC bool `json:"is_dc"`
}

// ChargeCost 「这段时间充电花了多少钱」的结论（**服务端唯一一份**，ADR #41）。
type ChargeCost struct {
	// CarID 这台车。
	CarID int `json:"car_id"`
	// WindowKey 窗口键。
	WindowKey string `json:"window_key"`
	// WindowLabel 窗口名（服务端唯一一份）。
	WindowLabel string `json:"window_label"`
	// WindowStart / WindowEnd 窗口两端（RFC3339，UTC）。
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
	// ServerTimezone 窗口按哪个时区切的（用户看得见 ⇒ 免得对不上账）。
	ServerTimezone string `json:"server_timezone"`
	// GeneratedAt 生成时刻（RFC3339，UTC）。
	GeneratedAt time.Time `json:"generated_at"`
	// PriceYuanPerKwh 用的电价（元/度）—— **固定 1 元**，由服务端下发。
	PriceYuanPerKwh float64 `json:"price_yuan_per_kwh"`
	// Currency 币种。
	Currency string `json:"currency"`

	// Sessions 窗口内**全部**充电场次（含算不出度数的那些）。
	Sessions int `json:"sessions"`
	// BillableSessions 算得出费用的场次。
	BillableSessions int `json:"billable_sessions"`
	// UnknownSessions 算不出度数的场次（**必须明说**，不许装成 0 元）。
	UnknownSessions int `json:"unknown_sessions"`

	// TotalKwh **结算度数**合计（kWh；= 网侧送出）。
	TotalKwh *float64 `json:"total_kwh"`
	// TotalCostYuan **总花费**（元）。
	TotalCostYuan *float64 `json:"total_cost_yuan"`
	// TotalAddedKwh **电池实充**合计（kWh；另一个口径的事实）。
	TotalAddedKwh *float64 `json:"total_added_kwh"`
	// AvgCostPerSessionYuan 每场平均花多少（元；按可算的场次）。
	AvgCostPerSessionYuan *float64 `json:"avg_cost_per_session_yuan"`
	// MaxCostPerSessionYuan 最贵的一场花多少（元）。
	MaxCostPerSessionYuan *float64 `json:"max_cost_per_session_yuan"`
	// MaxCostSessionID 最贵的那场是第几场（点进去看依据）。
	MaxCostSessionID *int `json:"max_cost_session_id"`

	// Windows **可选的时间窗**（含服务端下发的中文标签）。
	Windows []ChargeCostWindow `json:"windows"`
	// SessionList 窗口内**每一场**（**按开始时刻倒序**）—— 「每次充电花了多少」。
	SessionList []ChargeCostSession `json:"session_list"`

	// Summary 事实摘要句（**服务端渲染**，常驻 ≤ 44）。
	Summary string `json:"summary"`
	// Note 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ noteLineWidthLimit = 96）。
	Note string `json:"note"`
	// Caveat 算不出费用时**明说**（不给数，不编）。
	Caveat string `json:"caveat"`

	// Title 推送标题（**服务端渲染** ⇒ 脚本只转述）。
	Title string `json:"title"`
	// Body 推送正文（**服务端渲染**，多行）。
	Body string `json:"body"`
}

// ---------- 取数 -----------------------------------------------------

// chargeCostRow 窗口内一场充电的原始行（DB）。
type chargeCostRow struct {
	sessionID   int
	startDate   time.Time
	durationMin *int
	energyAdded *float64
	energyUsed  *float64
	cost        *float64
	startSoc    *int
	endSoc      *int
	geofenceID  *int
	isDC        bool
}

// sqlChargeCostSessions 窗口内的**全部**充电会话。
//
// ⚠️ **时间列是 UTC naive** ⇒ 必须写成 (cp.start_date AT TIME ZONE 'UTC') >= $2
//
//	（与 sqlStatsDrives、sqlCostSummary 同一写法；❌ 直接比会按会话时区偏 8 小时）。
//
// ⚠️ **直流判据复用 [cteChargeDC]**（会话级）⇒ 与别处的「直流 / 交流」是**同一个**判据。
const sqlChargeCostSessions = `
WITH` + cteChargeDC + `
SELECT cp.id,
       cp.start_date,
       cp.duration_min,
       cp.charge_energy_added::float8,
       cp.charge_energy_used::float8,
       cp.cost::float8,
       cp.start_battery_level,
       cp.end_battery_level,
       cp.geofence_id,
       COALESCE(cd.is_dc, false) AS is_dc
FROM charging_processes cp
LEFT JOIN charge_dc cd ON cd.charging_process_id = cp.id
WHERE cp.car_id = $1
  AND (cp.start_date AT TIME ZONE 'UTC') >= $2
  AND (cp.start_date AT TIME ZONE 'UTC') <= $3
ORDER BY cp.start_date DESC`

// loadChargeCostRows 取窗口内的全部充电会话。
func loadChargeCostRows(ctx context.Context, carID int, ws, we time.Time) ([]chargeCostRow, error) {
	rows, err := db.Query(ctx, sqlChargeCostSessions, carID, ws, we)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []chargeCostRow{}
	for rows.Next() {
		var r chargeCostRow
		if err := rows.Scan(&r.sessionID, &r.startDate, &r.durationMin,
			&r.energyAdded, &r.energyUsed, &r.cost,
			&r.startSoc, &r.endSoc, &r.geofenceID, &r.isDC); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------- 判定（**纯函数** ⇒ 可单测）-------------------------------

// chargeCostBillableKwh 这一场能**结算**多少度（kWh）。
//
// ⚠️ 口径（ADR #146）：
//
//  1. **网侧送出**（`charge_energy_used`）有值 ⇒ 就用它（**桩的计量** ⇒ 电费按它算）；
//  2. 网侧没记、但**电池实充明确是 0** ⇒ 充进去 0 度 ⇒ 电费**必为 0 元**（不是「不知道」）；
//  3. 其余（网侧没记 / 电池实充也没记 / 出现负数）⇒ **不知道**
//     ⇒ 返回 ok=false ⇒ **不计入合计**，并单独计数（不许装成 0 元）。
//
// ⚠️ 为什么不退回用「电池实充」结算：那是**另一个口径** ⇒ 混用会让同一张账单里
//
//	有的场按桩的计量算、有的按电池算 ⇒ 合计**没有意义**（ADR #38）。
func chargeCostBillableKwh(r chargeCostRow) (float64, bool) {
	if r.energyUsed != nil {
		if *r.energyUsed < 0 {
			return 0, false
		}
		return *r.energyUsed, true
	}
	if r.energyAdded != nil && *r.energyAdded == 0 {
		return 0, true
	}
	return 0, false
}

// chargeCostAgg 窗口内的聚合素材（纯数据 ⇒ 纯函数可单测）。
type chargeCostAgg struct {
	sessions  []ChargeCostSession
	billable  int
	unknown   int
	totalKwh  float64
	totalCost float64
	// totalAdded 电池实充合计（**只算与结算度数同一批场次** ⇒ 两个口径可直接比）。
	totalAdded float64
	// matched 两个口径都有的场次数（用于说明「差」是同一批算出来的）。
	matched   int
	costKnown int
	geofenced int
}

// classifyChargeCost 把窗口内的充电会话分类并合计（**纯函数**）。
func classifyChargeCost(rows []chargeCostRow) *chargeCostAgg {
	agg := &chargeCostAgg{sessions: []ChargeCostSession{}}
	for _, r := range rows {
		s := ChargeCostSession{
			SessionID:      r.sessionID,
			StartDate:      r.startDate.UTC(),
			DurationMin:    r.durationMin,
			EnergyUsedKwh:  r.energyUsed,
			EnergyAddedKwh: r.energyAdded,
			StartSoc:       r.startSoc,
			EndSoc:         r.endSoc,
			IsDC:           r.isDC,
		}
		if r.geofenceID != nil {
			agg.geofenced++
		}
		if r.cost != nil {
			agg.costKnown++
		}
		kwh, ok := chargeCostBillableKwh(r)
		if ok {
			cost := kwh * chargeCostPriceYuanPerKwh
			agg.billable++
			agg.totalKwh += kwh
			agg.totalCost += cost
			b := chargeCostRound2(kwh)
			c := chargeCostRound2(cost)
			s.BillKwh = &b
			s.CostYuan = &c
			// ⚠️ 电池实充**只在这一批**上加 ⇒ 与结算度数**同一批场次**
			//	⇒ 两个口径可以直接比（否则「差多少」是拿两批场次相减 ⇒ 没意义）。
			if r.energyAdded != nil {
				agg.totalAdded += *r.energyAdded
				agg.matched++
			}
		} else {
			agg.unknown++
		}
		agg.sessions = append(agg.sessions, s)
	}
	return agg
}

// buildChargeCost 组装结论（**纯函数** ⇒ 可单测）。
func buildChargeCost(spec energyPeriodWindowSpec, ws, we time.Time, loc *time.Location, tz string,
	rows []chargeCostRow) *ChargeCost {

	agg := classifyChargeCost(rows)

	out := &ChargeCost{
		WindowKey:        spec.key,
		WindowLabel:      spec.label,
		WindowStart:      ws,
		WindowEnd:        we,
		ServerTimezone:   tz,
		GeneratedAt:      time.Now().UTC(),
		PriceYuanPerKwh:  chargeCostPriceYuanPerKwh,
		Currency:         chargeCostCurrency,
		Sessions:         len(agg.sessions),
		BillableSessions: agg.billable,
		UnknownSessions:  agg.unknown,
		SessionList:      agg.sessions,
	}
	// 合计（**没有可算的场次 ⇒ 字段为 null** ⇒ 不写 0 冒充「没花钱」）。
	if agg.billable > 0 {
		kwh := chargeCostRound2(agg.totalKwh)
		cost := chargeCostRound2(agg.totalCost)
		out.TotalKwh = &kwh
		out.TotalCostYuan = &cost
		avg := chargeCostRound2(agg.totalCost / float64(agg.billable))
		out.AvgCostPerSessionYuan = &avg
		maxCost := -1.0
		maxID := 0
		for _, s := range agg.sessions {
			if s.CostYuan == nil {
				continue
			}
			if *s.CostYuan > maxCost {
				maxCost = *s.CostYuan
				maxID = s.SessionID
			}
		}
		if maxID > 0 {
			mc := chargeCostRound2(maxCost)
			id := maxID
			out.MaxCostPerSessionYuan = &mc
			out.MaxCostSessionID = &id
		}
	}
	if agg.matched > 0 {
		added := chargeCostRound2(agg.totalAdded)
		out.TotalAddedKwh = &added
	}

	// 可选的时间窗（**标签由服务端下发** ⇒ App 不自己写「本周 / 上周 / 本月 / 上月」）。
	out.Windows = []ChargeCostWindow{}
	for _, w := range chargeCostWindows {
		out.Windows = append(out.Windows, ChargeCostWindow{Key: w.key, Label: w.label})
	}

	out.Summary = chargeCostSummary(spec.label, agg)
	out.Caveat = chargeCostCaveat(agg)
	out.Note = chargeCostNote(ws, we, loc, tz, agg)
	return out
}

// chargeCostSummary 事实摘要句（**服务端渲染** ⇒ 两端同一句，ADR #41）。
func chargeCostSummary(label string, agg *chargeCostAgg) string {
	switch {
	case agg.billable == 0 && len(agg.sessions) == 0:
		return fmt.Sprintf(appCopyChargeCostSummaryEmptyTmpl, label)
	case agg.billable == 0:
		return fmt.Sprintf(appCopyChargeCostSummaryUnknownTmpl, label)
	default:
		return fmt.Sprintf(appCopyChargeCostSummaryTmpl, label,
			chargeCostNum(agg.totalKwh), chargeCostNum(agg.totalCost))
	}
}

// chargeCostCaveat 算不出费用的部分**明说**（不给数，不编）。
func chargeCostCaveat(agg *chargeCostAgg) string {
	if agg.unknown == 0 {
		return ""
	}
	if agg.billable == 0 {
		return fmt.Sprintf(appCopyChargeCostCaveatNoneTmpl, agg.unknown)
	}
	return fmt.Sprintf(appCopyChargeCostCaveatPartialTmpl, agg.unknown)
}

// chargeCostNote 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ 96）。
//
// ⚠️ **这里只写事实与限制**，不写「怎么算」的推导 —— 推导在 ADR #146。
func chargeCostNote(ws, we time.Time, loc *time.Location, tz string, agg *chargeCostAgg) string {
	lines := []string{}
	lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteWindowTmpl,
		ws.In(loc).Format("2006-01-02 15:04"), we.In(loc).Format("2006-01-02 15:04"), tz))
	lines = append(lines, chargeCostNotePriceTmpl)
	lines = append(lines, chargeCostNoteBillingTmpl)
	// 电池实充 vs 网侧送出（**同一批场次** ⇒ 有差才说）。
	if agg.matched > 0 {
		diff := agg.totalKwh - agg.totalAdded
		lines = append(lines, fmt.Sprintf(chargeCostNoteAddedTmpl,
			agg.matched, chargeCostNum(agg.totalAdded), chargeCostNum(diff)))
	}
	// 家充 / 公共：分不分得出来（**按实际数据说**，不猜）。
	lines = append(lines, fmt.Sprintf(chargeCostNoteGeofenceTmpl, agg.geofenced))
	// TeslaMate 自己记的费用（**运行时事实**：本机全库为 NULL）。
	lines = append(lines, fmt.Sprintf(chargeCostNoteCostColTmpl, agg.costKnown))
	// 算不出度数的场次（**必须明说**）。
	if agg.unknown > 0 {
		lines = append(lines, fmt.Sprintf(chargeCostNoteUnknownTmpl, agg.unknown))
	}
	lines = append(lines, chargeCostNoteWindowTmpl)
	return joinLines(lines)
}

// renderChargeCostPush 渲染**推送**用的标题与正文（**服务端渲染** ⇒ 脚本只转述）。
//
// ⚠️ 与阶段①同一套路（ADR #41 / #145）：推送正文要是脚本自己拼的，
//
//	就多了一份措辞 ⇒ App 那张卡与飞书那条可能各说各话。
func renderChargeCostPush(carName string, out *ChargeCost, loc *time.Location) (string, string) {
	if carName == "" {
		carName = "车辆"
	}
	title := fmt.Sprintf(chargeCostPushTitleTmpl, carName, out.WindowLabel)
	lines := []string{}
	// 窗口两端（**复用 ⓘ 里那一句**，不多写一份措辞）。
	lines = append(lines, fmt.Sprintf(appCopyEnergyPeriodNoteWindowTmpl,
		out.WindowStart.In(loc).Format("2006-01-02 15:04"),
		out.WindowEnd.In(loc).Format("2006-01-02 15:04"),
		out.ServerTimezone))
	// 摘要句（服务端原文）。
	lines = append(lines, out.Summary)
	// 最贵的几场（**服务端挑**，脚本一个字都不加）。
	lines = append(lines, chargeCostPushTopSessions(out.SessionList, loc)...)
	// 算不出的部分（服务端原文）。
	if out.Caveat != "" {
		lines = append(lines, out.Caveat)
	}
	return title, strings.Join(lines, "\n")
}

// chargeCostPushTopSessions 最贵的几场（**服务端挑** ⇒ 推送脚本只转述）。
func chargeCostPushTopSessions(sessions []ChargeCostSession, loc *time.Location) []string {
	type item struct {
		s    ChargeCostSession
		cost float64
	}
	items := []item{}
	for _, s := range sessions {
		if s.CostYuan == nil {
			continue
		}
		items = append(items, item{s: s, cost: *s.CostYuan})
	}
	// 降序（费用高的在前）—— 不用 sort 包的泛型排序，手写插入保持稳定。
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].cost > items[j-1].cost; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	if len(items) > chargeCostMaxPushSessions {
		items = items[:chargeCostMaxPushSessions]
	}
	lines := []string{}
	for _, it := range items {
		lines = append(lines, fmt.Sprintf(chargeCostPushSessionTmpl,
			it.s.StartDate.In(loc).Format("01-02 15:04"),
			chargeCostNum(*it.s.BillKwh),
			chargeCostNum(it.cost)))
	}
	return lines
}

// chargeCostNum 数字格式化（**两位小数** ⇒ 度数与金额同精度 ⇒ 两个数不会看起来打架）。
func chargeCostNum(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}

// chargeCostRound2 保留两位小数。
//
// ⚠️ **为什么必须舍**：浮点相加会留下尾数（542.8899999999999）
//
//	⇒ 同一个数在 App 的卡上、在飞书里、在 JSON 里长得不一样 ⇒ 用户以为两处对不上。
func chargeCostRound2(v float64) float64 {
	return math.Round(v*100) / 100
}

// ---------- 端点 -----------------------------------------------------

// handleChargeCost 「这段时间充电花了多少钱」。
//
// GET /api/v1/cars/{id}/charge_cost?window=week|last_week|month|last_month
//
// ⚠️ **白名单**：未知 window 一律 400（不默默夹到本周）—— 与阶段①同款纪律。
func handleChargeCost(w http.ResponseWriter, r *http.Request) {
	carID, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "car id 无效")
		return
	}
	key := r.URL.Query().Get("window")
	if key == "" {
		key = chargeCostWindowDefault
	}
	spec, ok := chargeCostWindowSpecByKey(key)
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
	now := time.Now()
	ws := spec.start(loc, now).UTC()
	we := now.UTC()
	if spec.end != nil {
		// 「上周 / 上月」这类**已经走完**的窗口 ⇒ 终点是固定边界（不是「现在」）。
		we = spec.end(loc, now).UTC()
	}
	ctx := context.Background()
	rows, err := loadChargeCostRows(ctx, carID, ws, we)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := buildChargeCost(spec, ws, we, loc, tz, rows)
	out.CarID = carID
	// 推送用的标题与正文**也在服务端渲染** ⇒ 脚本只转述（ADR #41）。
	out.Title, out.Body = renderChargeCostPush(carDisplayName(carID), out, loc)
	writeJSON(w, out)
}
