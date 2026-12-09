package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

// ---------- 「常充地点」聚合（v0.223.0） ----------
//
// ## 为什么要有它
//
// 简报（[renderChargeBrief]）原来只说「充电 N 次 · 充入 X 度 / 直流 N 次 / 交流 N 次」
// ⇒ **不说在哪儿充的** ⇒ 车主看不出自己的充电**习惯**：「我平时到底在哪儿充？那里快不快？」
//
// ⚠️ **本机实测（2026-12-08 查库）**：这 107 场充电里
//
//	· 家（永丰社区，围栏 id=1）**一场都没在它 200 米范围内**；
//	· 车主真正的固定充电点是**上合社区 / 西乡体育中心 D栋**（离「家」围栏中心约 1.1 公里）；
//	· charging_processes.geofence_id **107 场全为 NULL**
//	  ⇒ 现有 cost_summary 的「家充」桶（[CostSummary.HomeUsedKwh]）**恒为 0**
//	  ⇒ 家充与公共桩的度数分桶对这台车**永远**不准（不是 bug，是事实：没有证据）。
//
// ⇒ 所以**别用「家/公共」这个口径**（要围栏归属，而围栏覆盖不到实际充电点）
// ⇒ 改用**数据驱动**的口径：「**你在哪儿充的**」（按地点身份键聚合，与 App 充电列表同一份）。
//
// ## 口径（与 App 充电列表**同一份**，不许另写一套）
//
//	· 同一张表、同一过滤条件（charge_energy_added > 0.01）、同一会话级直交流判据；
//	· **地点身份键** = [sqlChargePlaces] 里的 place_key（'g'||geofence / 'a'||addr_norm）
//	  ⇒ 与 App 充电列表里的 place_key **完全一致** ⇒ 同一个地方不会被拆成两个；
//	· **显示名** = POI 名 / 地址第一段（与 App 充电列表的显示规则同源）；
//	· **窗口**从充电段的区间借（[ChargeStatsRange.WindowStart] / [WindowEnd]）—— 不许再算一次。
//
// ⚠️ 「全部历史」那一档：窗口边界是数据首尾（[ChargeStatsRange] 的 WindowStart 可能为 nil）
// ⇒ 那时**不过滤**（全部会话都在窗口内）。

// sqlChargePlaces 充电地点聚合用的**明细**查询。
//
// ⚠️ 口径必须与 [sqlChargeStats] / [sqlCharges] 一致（同一批会话、同一地点身份）。
const sqlChargePlaces = `
WITH RECURSIVE` + cteAddrNorm + `,
` + cteChargeDC + `
SELECT cp.start_date,
       cp.charge_energy_added::float8,
       cp.duration_min,
       -- ⚠️ **v0.227.0**：起止电量（下钻页那一行「从 X% 充到 Y%」）。
       cp.start_battery_level,
       cp.end_battery_level,
       COALESCE(cd.is_dc, false) AS is_dc,
       COALESCE('g' || g.id::text, 'a' || an.comp_min::text) AS place_key,
       -- ⚠️ **v0.226.0**：标签 = 「地址第一段 + POI 名」（两者不同时）。
       --   实测：只给 POI 名时是「D栋」⇒ 车主看不出是哪儿 ⇒ 补上地址第一段
       --   ⇒ 「西乡体育中心 D栋」。
       --
       -- ⚠️⚠️ **v0.225.0 踩坑的根因（这次查清了）**：
       --   上一轮把这段写成
       --       split_part(ao.display_name, ',', 1) || ' ' || ao.raw->>'name'
       --   ⇒ **线上 /charge_stats 直接 500**（operator does not exist: text ->> unknown）
       --   ⇒ 根因**不是** raw 的类型（实测在查询上下文里它就是 jsonb），
       --   而是 **|| 的优先级高于 ->>** ⇒ 解析成
       --       (split_part(...) || ' ') ->> 'name'
       --   ⇒ 左操作数是 text ⇒ 必然报错。
       --   ⇒ **凡是把 jsonb 取值与字符串拼接，必须给取值加括号**（下面那行）。
       CASE
         WHEN ao.raw->>'name' IS NOT NULL AND ao.raw->>'name' <> ''
              -- ⚠️ **POI 名本身就是路名时不要拼**（与 sqlCharges 的 place_label 同一套判据）
              --   ⇒ 「建华路」不要变成「岗东路 建华路」。
              AND ao.raw->>'name' <> COALESCE(ao.raw->'address'->>'road', '')
              AND split_part(a.display_name, ',', 1) <> ''
              AND split_part(a.display_name, ',', 1) <> ao.raw->>'name'
           THEN split_part(a.display_name, ',', 1) || ' ' || (ao.raw->>'name')
         ELSE COALESCE(NULLIF(ao.raw->>'name', ''), NULLIF(a.raw->>'name', ''),
                       NULLIF(split_part(ao.display_name, ',', 1), ''),
                       NULLIF(split_part(a.display_name, ',', 1), ''),
                       pc.place_text)
       END AS place_label
FROM charging_processes cp
LEFT JOIN addr_norm an ON an.id = cp.address_id
LEFT JOIN addresses a ON a.id = an.canonical_id
LEFT JOIN addresses ao ON ao.id = cp.address_id
LEFT JOIN geofences g ON g.id = cp.geofence_id
LEFT JOIN positions sp ON sp.id = cp.position_id
LEFT JOIN tm_place_cache pc ON pc.car_id = cp.car_id
  AND pc.lat = round(sp.latitude::numeric, 5)
  AND pc.lng = round(sp.longitude::numeric, 5)
LEFT JOIN charge_dc cd ON cd.charging_process_id = cp.id
WHERE cp.car_id = $1 AND cp.charge_energy_added > 0.01
ORDER BY cp.start_date DESC`

// 快慢类型的三种说法（**服务端唯一一份**，客户端只印）。
const (
	chargePlaceKindDC    = "直流"
	chargePlaceKindAC    = "交流"
	chargePlaceKindMixed = "快慢都有"
)

// chargePlaceRow 一行充电地点明细。
type chargePlaceRow struct {
	StartDate   time.Time
	EnergyAdded float64
	DurationMin *int
	// ⚠️ **v0.227.0**：起止电量（下钻页要显示「这次从多少充到多少」）。
	StartSoc   *int
	EndSoc     *int
	IsDC       bool
	PlaceKey   *string
	PlaceLabel *string
}

// ChargePlace 一个「常充地点」的聚合。
type ChargePlace struct {
	// Label 显示名（POI 名 / 地址第一段；与 App 充电列表同源）。
	Label string `json:"label"`
	// PlaceKey 地点身份键（与 App 充电列表的 place_key 同一份）。
	PlaceKey string `json:"place_key"`
	// Sessions 场次。
	Sessions int `json:"sessions"`
	// Kwh 充入度数（电池侧口径）。
	Kwh float64 `json:"kwh"`
	// Minutes 总时长（分钟）。
	Minutes float64 `json:"minutes"`
	// WithDuration 有时长的场次（平均时长的分母）。
	WithDuration int `json:"with_duration"`
	// DcSessions 其中直流（快充）的场次。
	DcSessions int `json:"dc_sessions"`
	// Kind 快慢类型（**服务端这一份**）：「直流」/「交流」/「快慢都有」。
	//
	// ⚠️ **为什么由服务端给**：客户端不许自己拿「直流场次 ÷ 总场次」推断类型
	//   （那是第二份口径 —— ADR #41）。
	Kind string `json:"kind"`
	// AvgMinutes 平均时长（分钟）；nil = 这一处没有带时长的场次（不给数，不编）。
	AvgMinutes *int `json:"avg_minutes"`
	// AvgPowerKw 平均充电功率（kW）= 度数 ÷ 时长（**时间加权**，与 App 其它地方同一口径）。
	// nil = 这一处没有带时长的场次（不给数，不编）。
	AvgPowerKw *int `json:"avg_power_kw"`
	// Subtitle **渲染好的事实行**（服务端唯一一份，ADR #41）⇒ App / 飞书只透传。
	Subtitle string `json:"subtitle"`
}

// ChargePlaces 简报的「充电地点」段。
type ChargePlaces struct {
	// Places 按场次数倒序（同数按度数倒序）⇒ 第一个就是「最常去的那个」。
	Places []ChargePlace `json:"places"`
}

// aggregateChargePlaces 把明细按地点聚合（纯函数，可单测）。
//
// ⚠️ **地点键为空**的会话（地址没解析出来）⇒ 归到「未知地点」**并且不报**
//
//	（宁可少说，也不说一个编出来的地点）。
func aggregateChargePlaces(rows []chargePlaceRow) *ChargePlaces {
	type agg struct {
		label        string
		sessions     int
		kwh          float64
		minutes      float64
		withDuration int
		kwhTimed     float64 // ⚠️ **有时长**那几场的度数（算平均功率用）
		dcSessions   int
	}
	m := map[string]*agg{}
	keys := []string{}
	for _, r := range rows {
		key := ""
		if r.PlaceKey != nil {
			key = strings.TrimSpace(*r.PlaceKey)
		}
		label := "未知地点"
		if r.PlaceLabel != nil {
			if t := strings.TrimSpace(*r.PlaceLabel); t != "" {
				label = t
			}
		}
		a, ok := m[key]
		if !ok {
			a = &agg{label: label}
			m[key] = a
			keys = append(keys, key)
		}
		// ⚠️ 同一个键下可能一行有名字、一行没有 ⇒ 有名字的**补上**（不丢信息）。
		if a.label == "未知地点" && label != "未知地点" {
			a.label = label
		}
		a.sessions++
		a.kwh += r.EnergyAdded
		if r.DurationMin != nil {
			a.minutes += float64(*r.DurationMin)
			a.withDuration++
			a.kwhTimed += r.EnergyAdded
		}
		if r.IsDC {
			a.dcSessions++
		}
	}
	out := &ChargePlaces{}
	for _, k := range keys {
		a := m[k]
		if a.label == "未知地点" {
			continue // 地点没解析出来 ⇒ 不报（宁可少说）
		}
		p := ChargePlace{
			Label:        a.label,
			PlaceKey:     k,
			Sessions:     a.sessions,
			Kwh:          a.kwh,
			Minutes:      a.minutes,
			WithDuration: a.withDuration,
			DcSessions:   a.dcSessions,
		}
		// ⚠️ 快慢类型与平均时长**在服务端算好** ⇒ 客户端只印，不自己推断。
		switch {
		case a.dcSessions == a.sessions:
			p.Kind = chargePlaceKindDC
		case a.dcSessions == 0:
			p.Kind = chargePlaceKindAC
		default:
			p.Kind = chargePlaceKindMixed
		}
		if a.withDuration > 0 {
			avg := int(math.Round(a.minutes / float64(a.withDuration)))
			p.AvgMinutes = &avg
			// ⚠️ **平均功率 = 度数 ÷ 时长**（时间加权，与 App 其它地方同一口径）。
			//   只用**有时长**那几场（没时长的场次不能参与，否则分母对不上）。
			if a.minutes > 0 {
				kw := int(math.Round(a.kwhTimed / (a.minutes / 60.0)))
				p.AvgPowerKw = &kw
			}
		}
		// ⚠️ 事实行**在服务端渲染**（ADR #41）⇒ App / 飞书只透传，不各拼一次。
		p.Subtitle = chargePlaceSubtitle(p)
		out.Places = append(out.Places, p)
	}
	// 排序：场次倒序 ⇒ 同数再按度数倒序 ⇒ **第一个就是最常去的那个**。
	sortPlaces(out.Places)
	return out
}

// sortPlaces 按「场次倒序 ＋ 度数倒序」排（纯函数，可单测）。
func sortPlaces(ps []ChargePlace) {
	for i := 1; i < len(ps); i++ {
		for j := i; j > 0; j-- {
			a, b := ps[j-1], ps[j]
			better := b.Sessions > a.Sessions ||
				(b.Sessions == a.Sessions && b.Kwh > a.Kwh)
			if !better {
				break
			}
			ps[j-1], ps[j] = b, a
		}
	}
}

// chargePlaceSubtitle 渲染一个地点的**事实行**（服务端唯一一份，ADR #41）。
//
// ⚠️ 客户端只**透传**这一句 ⇒ 不在 App / 推送里再拼一次（两处各拼一次迟早漂）。
func chargePlaceSubtitle(p ChargePlace) string {
	// ⚠️ **v0.228.0**：模板**搬进 app_copy.go** ⇒ 这条常驻文案从此受宽度管辖
	//   （极端值 43 宽 ≤ 44；此前它是 fmt.Sprintf 拼的 ⇒ **没人管长度**）。
	parts := []string{fmt.Sprintf(appCopyChargePlaceSessionsTmpl, p.Sessions, fmtKwh(p.Kwh))}
	if p.AvgMinutes != nil {
		parts = append(parts, fmt.Sprintf(appCopyChargePlaceAvgMinutesTmpl, *p.AvgMinutes))
	}
	if p.AvgPowerKw != nil {
		parts = append(parts, fmt.Sprintf(appCopyChargePlaceAvgPowerTmpl, *p.AvgPowerKw))
	}
	if p.Kind != "" {
		parts = append(parts, p.Kind)
	}
	return strings.Join(parts, " · ")
}

// renderChargePlacesLine 渲染「充电地点」那一行（纯函数，可单测）。
//
// ⚠️ **最多报三个地点**（再多就成清单了 ⇒ 啰嗦棘轮）。
// ⚠️ 一个可报的地点都没有 ⇒ 返回空串 ⇒ **整行不出现**（宁可不说）。
func renderChargePlacesLine(p *ChargePlaces) string {
	if p == nil || len(p.Places) == 0 {
		return ""
	}
	parts := []string{}
	for i, pl := range p.Places {
		if i >= 3 {
			break
		}
		// ⚠️ 事实行是**服务端渲染好的**（[chargePlaceSubtitle]）⇒ 这里只拼「地点名 + 事实行」。
		s := pl.Label
		if pl.Subtitle != "" {
			s += " " + pl.Subtitle
		}
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return ""
	}
	return "充电地点：" + strings.Join(parts, "；")
}

// chargePlacesForWindow 取窗口内的充电地点聚合（纯函数，可单测）。
//
// ⚠️ 窗口为 nil（「全部历史」那一档）⇒ **不过滤**（全部会话都在窗口内）。
func chargePlacesForWindow(rows []chargePlaceRow, ws, we *time.Time) *ChargePlaces {
	sel := []chargePlaceRow{}
	for _, r := range rows {
		if ws != nil && r.StartDate.Before(*ws) {
			continue
		}
		if we != nil && r.StartDate.After(*we) {
			continue
		}
		sel = append(sel, r)
	}
	return aggregateChargePlaces(sel)
}

// loadChargePlaces 取这台车的充电地点明细（DB）。
func loadChargePlaces(ctx context.Context, carID int) ([]chargePlaceRow, error) {
	rows, err := db.Query(ctx, sqlChargePlaces, carID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []chargePlaceRow{}
	for rows.Next() {
		var r chargePlaceRow
		if err := rows.Scan(&r.StartDate, &r.EnergyAdded, &r.DurationMin,
			&r.StartSoc, &r.EndSoc,
			&r.IsDC, &r.PlaceKey, &r.PlaceLabel); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
