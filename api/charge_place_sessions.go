package main

import (
	"context"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ---------- 「常充地点」下钻（v0.227.0） ----------
//
// ## 为什么要有它
//
// 「常充地点」那张卡（api/charge_places.go）回答的是「我平时在哪儿充」，
// 但**只到地点为止** —— 车主点「石化大道西」想知道的是：
//
//	「我在那儿到底充过几次？每次多少度？有多久？最近一次是什么时候？」
//
// ⇒ **App 里点不进去**（v0.226.0 记的缺口：App 与简报都只报前 3 处，
//   而全量有 61 处 ⇒ 现在**没有任何界面能看到全部**，更谈不上下钻）。
//
// ## 口径：**必须与卡片上的数字一致**
//
// · 聚合头**直接复用** [aggregateChargePlaces]（同一批明细、同一个函数）
//   ⇒ 卡片说「15 场 · 607.8 度」，这里也说 15 场 / 607.8 度，**不会漂**。
// · 窗口**复用** [/charge_stats] 的那套（[dayWindowStart] / [monthStart]）
//   ⇒ App 在「近 7 天」里点进来，这里也是近 7 天（不是全历史）。
// · 明细**取全表**（不受 App 那份「最近 300 条」列表限制）
//   ⇒ 客户端自己筛就是**静默截断**（ADR #38：同一事实只留一处）。
//
// ⚠️ **地点身份键**与充电列表、卡片同一份（[sqlChargePlaces] 的 place_key）。

// ChargePlaceSession 一场在某个地点的充电（明细）。
type ChargePlaceSession struct {
	// At 开始时刻（RFC3339，UTC）。
	At string `json:"at"`
	// Kwh 充入度数（电池侧口径）。
	Kwh float64 `json:"kwh"`
	// Minutes 停留时长（分钟）；nil = 这场没有时长数据（不给数，不编）。
	Minutes *int `json:"minutes"`
	// PowerKw 这一场的**实际平均功率**（kW）= 度数 ÷ 时长。
	// nil = 没有时长 ⇒ 算不出来（不给数，不编）。
	PowerKw *int `json:"power_kw"`
	// FromSoc / ToSoc 这一场的起止电量（%）；nil = 没记到。
	FromSoc *int `json:"from_soc"`
	ToSoc   *int `json:"to_soc"`
	// IsDC 是不是直流（会话级判据，与充电列表同一套）。
	IsDC bool `json:"is_dc"`
	// Kind 快慢类型（**服务端的词**：「直流」/「交流」）⇒ 客户端只印，不自己造词。
	Kind string `json:"kind"`
}

// ChargePlaceDetail 某个地点的详情（聚合头 + 会话明细）。
type ChargePlaceDetail struct {
	// PlaceKey 地点身份键。
	PlaceKey string `json:"place_key"`
	// Label 显示名（服务端唯一一份）。
	Label string `json:"label"`
	// Subtitle **渲染好的事实行**（服务端唯一一份，ADR #41）⇒ App 只透传。
	Subtitle string `json:"subtitle"`
	// Sessions 场次。
	Sessions int `json:"sessions"`
	// Kwh 充入度数。
	Kwh float64 `json:"kwh"`
	// Minutes 总时长（分钟）。
	Minutes float64 `json:"minutes"`
	// WithDuration 有时长的场次（平均时长的分母）。
	WithDuration int `json:"with_duration"`
	// DcSessions 其中直流（快充）的场次。
	DcSessions int `json:"dc_sessions"`
	// Kind 快慢类型：「直流」/「交流」/「快慢都有」。
	Kind string `json:"kind"`
	// AvgMinutes 平均时长（分钟）；nil = 没有带时长的场次。
	AvgMinutes *int `json:"avg_minutes"`
	// AvgPowerKw 平均充电功率（kW）；nil = 没有带时长的场次。
	AvgPowerKw *int `json:"avg_power_kw"`
	// FirstAt 这个地点**最早**一次充电（RFC3339，UTC）。
	FirstAt string `json:"first_at"`
	// LastAt 这个地点**最近**一次充电（RFC3339，UTC）。
	LastAt string `json:"last_at"`
	// WindowStart / WindowEnd 这次查询**实际覆盖**的区间边界（RFC3339，UTC）。
	//
	// ⚠️ 有窗口的区间（近 7 天 / 近 30 天 / 本月）⇒ 就是那个窗口；
	// 「全部历史」⇒ 是**这个地点自己的数据首尾**（它可能比全局短）。
	WindowStart string `json:"window_start"`
	WindowEnd   string `json:"window_end"`
	// RangeKey 服务端认的区间键（7d / 30d / month / all）。
	RangeKey string `json:"range_key"`
	// ChargeSessions 明细（按时间倒序）。
	ChargeSessions []ChargePlaceSession `json:"charge_sessions"`
}

// chargePlaceWindow 取某个区间的窗口（与 [/charge_stats] 同一套 ⇒ 卡片与下钻页同一口径）。
//
// ⚠️ 「全部历史」（days=0 且非自然月）⇒ **没有窗口**（边界是数据自身首尾）
//
//	⇒ 返回 (nil, nil) ⇒ 明细不过滤。
func chargePlaceWindow(spec chargeRangeSpec, loc *time.Location, now time.Time) (*time.Time, *time.Time) {
	switch {
	case spec.calendarMonth:
		ms := monthStart(loc, now)
		return &ms, &now
	case spec.days > 0:
		ws := dayWindowStart(loc, now, spec.days)
		return &ws, &now
	}
	return nil, nil
}

// buildChargePlaceDetail 组装某个地点的详情（**纯函数**，可单测）。
//
// @param rows 这台车的**全部**充电地点明细（[loadChargePlaces] 的原始行）。
// @param ws/we 窗口（nil = 不按窗口过滤，即「全部历史」）。
// @return 没有匹配到任何场次时返回 nil（⇒ 404，不编一个空地点出来）。
func buildChargePlaceDetail(placeKey string, rows []chargePlaceRow, ws, we *time.Time) *ChargePlaceDetail {
	key := strings.TrimSpace(placeKey)
	if key == "" {
		return nil
	}
	sel := make([]chargePlaceRow, 0, len(rows))
	for _, r := range rows {
		if r.PlaceKey == nil || strings.TrimSpace(*r.PlaceKey) != key {
			continue
		}
		if ws != nil && r.StartDate.Before(*ws) {
			continue
		}
		if we != nil && r.StartDate.After(*we) {
			continue
		}
		sel = append(sel, r)
	}
	if len(sel) == 0 {
		return nil
	}
	// ⚠️ **时间倒序**（最新的在前）—— SQL 本来就是 DESC，但这里再排一次
	//   ⇒ 明细的顺序不依赖调用方怎么排。
	sort.SliceStable(sel, func(i, j int) bool {
		return sel[i].StartDate.After(sel[j].StartDate)
	})

	d := &ChargePlaceDetail{
		PlaceKey:       key,
		ChargeSessions: []ChargePlaceSession{},
	}
	// ⚠️ 聚合头**复用卡片那个聚合函数** ⇒ 两处数字必然一致（不另算一套）。
	if agg := aggregateChargePlaces(sel); agg != nil && len(agg.Places) > 0 {
		p := agg.Places[0]
		d.Label = p.Label
		d.Subtitle = p.Subtitle
		d.Sessions = p.Sessions
		d.Kwh = p.Kwh
		d.Minutes = p.Minutes
		d.WithDuration = p.WithDuration
		d.DcSessions = p.DcSessions
		d.Kind = p.Kind
		d.AvgMinutes = p.AvgMinutes
		d.AvgPowerKw = p.AvgPowerKw
	}
	// 兜底：没有名字的地点（[aggregateChargePlaces] 会跳过它们）⇒ 至少给原始标签。
	if d.Label == "" {
		for _, r := range sel {
			if r.PlaceLabel != nil && strings.TrimSpace(*r.PlaceLabel) != "" {
				d.Label = strings.TrimSpace(*r.PlaceLabel)
				break
			}
		}
	}
	first, last := sel[len(sel)-1].StartDate, sel[0].StartDate
	d.FirstAt = first.UTC().Format(time.RFC3339)
	d.LastAt = last.UTC().Format(time.RFC3339)
	if ws != nil {
		d.WindowStart = ws.UTC().Format(time.RFC3339)
	} else {
		d.WindowStart = first.UTC().Format(time.RFC3339)
	}
	if we != nil {
		d.WindowEnd = we.UTC().Format(time.RFC3339)
	} else {
		d.WindowEnd = last.UTC().Format(time.RFC3339)
	}
	for _, r := range sel {
		s := ChargePlaceSession{
			At:      r.StartDate.UTC().Format(time.RFC3339),
			Kwh:     r.EnergyAdded,
			Minutes: r.DurationMin,
			FromSoc: r.StartSoc,
			ToSoc:   r.EndSoc,
			IsDC:    r.IsDC,
		}
		// ⚠️ 每场的实际平均功率 = 度数 ÷ 时长（拿不到时长 ⇒ 不给数）。
		if r.DurationMin != nil && *r.DurationMin > 0 {
			kw := int(math.Round(r.EnergyAdded / float64(*r.DurationMin) * 60.0))
			s.PowerKw = &kw
		}
		// ⚠️ 快慢**词**由服务端给（与地点那一层同一套常量）⇒ 客户端不自己造词。
		if r.IsDC {
			s.Kind = chargePlaceKindDC
		} else {
			s.Kind = chargePlaceKindAC
		}
		d.ChargeSessions = append(d.ChargeSessions, s)
	}
	return d
}

// handleChargePlaceSessions 「常充地点」下钻：某地点的充电会话明细。
//
// GET /api/v1/cars/{id}/charge_places/{place_key}/sessions?range=7d|30d|month|all
func handleChargePlaceSessions(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "car id 无效")
		return
	}
	placeKey := strings.TrimSpace(r.PathValue("place_key"))
	if placeKey == "" {
		writeErr(w, http.StatusBadRequest, "地点标识无效")
		return
	}
	rangeKey := strings.TrimSpace(r.URL.Query().Get("range"))
	if rangeKey == "" {
		rangeKey = "all"
	}
	spec, ok := chargeRangeSpecByKey(rangeKey)
	if !ok {
		writeErr(w, http.StatusBadRequest, "区间只能是 7d / 30d / month / all")
		return
	}
	tz := getenv("TZ_NAME", "Asia/Shanghai")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "时区无效: "+tz)
		return
	}
	rows, err := loadChargePlaces(context.Background(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now().In(loc)
	ws, we := chargePlaceWindow(spec, loc, now)
	detail := buildChargePlaceDetail(placeKey, rows, ws, we)
	if detail == nil {
		// ⚠️ 查不到就**明说查不到**（404），不返回一个空地点让界面显示「0 场」。
		writeErr(w, http.StatusNotFound, "这个地点没有充电记录")
		return
	}
	detail.RangeKey = spec.key
	writeJSON(w, detail)
}
