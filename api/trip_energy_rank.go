package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- 「哪几趟比平时费电」（v0.229.0） ----------
//
// ## 为什么要有它
//
// v0.228.0 给了**单趟**的复盘（「这一趟为什么费电」）⇒ 但车主的真问题是
// 「**最近哪几趟比我的常态费电？**」⇒ 一次看一趟，等于没有答案。
//
// ## 口径：**与单趟复盘同一份**（不许另起一套）
//
// · 基线 = **同速度档**历史趟次的标定法 Wh/km 中位数（**排除这一趟**）；
// · 差值 = 这一趟比基线高/低多少（%）；
// · 结论句 = **同一个渲染函数**（[tripInsightVerdict]）⇒ 两处不会说不一样的话。
//
// ## 池子 = **最近 N 趟可比的**
//
// ⚠️ 「全部历史」里最费电的那趟可能是半年前 ⇒ 车主关心的是**最近**。
// ⇒ 池子 = 最近 [tripRankDefaultPool] 趟**可比**的（≥ 20 公里 ⇒ 有基线可比的）。

const (
	// tripRankDefaultPool 参与排名的「最近 N 趟」。
	tripRankDefaultPool = 60
	// tripRankDefaultLimit 返回几趟（排行页默认）。
	tripRankDefaultLimit = 20
	// tripRankMaxLimit 返回趟数上限（别把手机变表格）。
	tripRankMaxLimit = 50
	// tripRankThresholdPct 「明显费电」的门槛（%）：差值 ≥ 它就算「明显」。
	tripRankThresholdPct = 10
)

// TripEnergyRankRow 排行里的一趟。
type TripEnergyRankRow struct {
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
	// Verdict 结论句（**服务端原文**，与单趟复盘同款）。
	Verdict string `json:"verdict"`
	// EffectLine 归因句（**服务端原文**）。
	EffectLine string `json:"effect_line"`
}

// TripEnergyRank 「哪几趟比平时费电」。
type TripEnergyRank struct {
	// CarID 这台车。
	CarID int `json:"car_id"`
	// PoolSize 池子大小（最近 N 趟里**可比**的趟数）。
	PoolSize int `json:"pool_size"`
	// SampleSize 基线池的样本数（全部历史可比的趟数 ⇒ 基线有多稳）。
	SampleSize int `json:"sample_size"`
	// ThresholdPct 「明显费电」的门槛（%）。
	ThresholdPct int `json:"threshold_pct"`
	// AboveCount 池子里比基线高 [ThresholdPct]% 以上的趟数。
	AboveCount int `json:"above_count"`
	// BelowCount 池子里比基线低 [ThresholdPct]% 以上的趟数。
	BelowCount int `json:"below_count"`
	// Trips 排行（**按差值倒序** ⇒ 最费电的在前）。
	Trips []TripEnergyRankRow `json:"trips"`
	// Note 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ 96）。
	Note string `json:"note"`
	// Summary 摘要句（**服务端原文**，常驻 ≤ 44）⇒ App 与飞书同一句。
	Summary string `json:"summary"`
}

// tripRankItem 一趟参与排名的行程（纯数据 ⇒ 纯函数可单测）。
type tripRankItem struct {
	driveID     int
	startDate   time.Time
	km          float64
	minutes     float64
	avgSpeedKph float64
	ascentM     float64
	descentM    float64
	whPerKm     float64
	baseline    float64
	deltaPct    float64
	climbExtra  float64
	climbMeters float64
}

// buildTripEnergyRank 组装排行（**纯函数**，可单测）。
//
// ⚠️ [items] 必须是**已经算好基线与差值**的（服务端算，客户端只渲染）。
// ⚠️ 排序 = **差值倒序**（最费电的在前）⇒ 车主一眼看到最该看的那几趟。
func buildTripEnergyRank(items []tripRankItem, labels map[int][2]string, sampleSize, limit int) *TripEnergyRank {
	out := &TripEnergyRank{
		PoolSize:     len(items),
		SampleSize:   sampleSize,
		ThresholdPct: tripRankThresholdPct,
		Trips:        []TripEnergyRankRow{},
	}
	for _, it := range items {
		if it.deltaPct >= float64(tripRankThresholdPct) {
			out.AboveCount++
		}
		if it.deltaPct <= -float64(tripRankThresholdPct) {
			out.BelowCount++
		}
	}
	sorted := make([]tripRankItem, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].deltaPct > sorted[j].deltaPct
	})
	if limit > 0 && len(sorted) > limit {
		sorted = sorted[:limit]
	}
	for _, it := range sorted {
		lbl := labels[it.driveID]
		row := TripEnergyRankRow{
			DriveID:         it.driveID,
			StartDate:       it.startDate.UTC(),
			StartPlace:      lbl[0],
			EndPlace:        lbl[1],
			DistanceKm:      it.km,
			DurationMin:     int(it.minutes),
			AvgSpeedKph:     int(it.avgSpeedKph),
			WhPerKm:         it.whPerKm,
			BaselineWhPerKm: it.baseline,
			DeltaPct:        it.deltaPct,
		}
		// ⚠️ **结论句用同一个渲染函数**（v0.228.0 那张卡的同款）⇒ 两处不会说不一样的话。
		hasClimb := it.climbExtra >= tripInsightMinClimbWhPerKm || it.climbExtra <= -tripInsightMinClimbWhPerKm
		row.Verdict = tripInsightVerdict(it.deltaPct, hasClimb, it.climbMeters)
		if it.climbExtra != 0 {
			row.EffectLine = tripInsightEffectLine(it.climbExtra, it.km)
		}
		out.Trips = append(out.Trips, row)
	}
	return out
}

// sqlTripRankLabels 排行里那几趟的起终点地名（与充电列表同一套优先级）。
const sqlTripRankLabels = `
WITH RECURSIVE` + cteAddrNorm + `
SELECT d.id,
       COALESCE(sg.name, sa.display_name, '') AS start_place,
       COALESCE(eg.name, ea.display_name, '') AS end_place
FROM drives d
LEFT JOIN addr_norm an_s ON an_s.id = d.start_address_id
LEFT JOIN addr_norm an_e ON an_e.id = d.end_address_id
LEFT JOIN addresses sa ON sa.id = an_s.canonical_id
LEFT JOIN addresses ea ON ea.id = an_e.canonical_id
LEFT JOIN geofences sg ON sg.id = d.start_geofence_id
LEFT JOIN geofences eg ON eg.id = d.end_geofence_id
WHERE d.car_id = $1 AND (d.start_date AT TIME ZONE 'UTC') >= $2`

// tripRankPoolData 池子（**缓存件**）。
type tripRankPoolData struct {
	items      []tripRankItem
	labels     map[int][2]string
	sampleSize int
}

var (
	tripRankMu    sync.Mutex
	tripRankCache = map[int]tripRankCacheEntry{}
)

// tripRankCacheEntry 池子的缓存（**30 分钟** —— 里面有一次地址归一化的递归 CTE，秒级）。
type tripRankCacheEntry struct {
	at   time.Time
	data tripRankPoolData
}

// tripRankPool 取「最近 N 趟可比的」＋ 它们的起终点地名（**带缓存**）。
func tripRankPool(ctx context.Context, carID int) (*tripRankPoolData, error) {
	tripRankMu.Lock()
	if hit, ok := tripRankCache[carID]; ok && time.Since(hit.at) < tripRankCacheTTL {
		data := hit.data
		tripRankMu.Unlock()
		return &data, nil
	}
	tripRankMu.Unlock()

	rows, err := loadClimbCalibRows(ctx, carID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	// ⚠️ 基线**用全部历史**（不只是池子）⇒ 池子里的趟不参与基线的「最近」偏好。
	model, modelErr := computeClimbCalib(carID)
	items := make([]tripRankItem, 0, tripRankDefaultPool)
	for _, r := range rows {
		base, ok := tripInsightBaselineFor(rows, r.driveID, r.avgSpeedKph)
		if !ok {
			continue // 同档样本不足 ⇒ 没有基线 ⇒ 不参与排名（不编）
		}
		it := tripRankItem{
			driveID:     r.driveID,
			startDate:   r.startDate,
			km:          r.km,
			minutes:     r.minutes,
			avgSpeedKph: r.avgSpeedKph,
			ascentM:     r.ascentM,
			descentM:    r.descentM,
			whPerKm:     r.whPerKm,
			baseline:    base.WhPerKm,
			deltaPct:    (r.whPerKm/base.WhPerKm - 1.0) * 100.0,
		}
		if modelErr == nil && model.Basis == "calib_net" && r.km > 0 {
			if lo, hi, ok2 := tripInsightBucketRange(r.avgSpeedKph); ok2 {
				gUp := r.ascentM / r.km
				gDn := r.descentM / r.km
				if _, _, _, _, extra, extraM, ok3 := tripInsightClimb(&model, lo, hi, gUp, gDn, r.km); ok3 {
					it.climbExtra = extra
					it.climbMeters = extraM
				}
			}
		}
		items = append(items, it)
		if len(items) >= tripRankDefaultPool {
			break
		}
	}
	if len(items) == 0 {
		return nil, nil
	}
	// 地名：按**池子最早那一趟**的时间窗口查（避开数组参数的编码坑）。
	since := items[len(items)-1].startDate
	labels := loadTripRankLabels(ctx, carID, since)
	data := tripRankPoolData{items: items, labels: labels, sampleSize: len(rows)}
	tripRankMu.Lock()
	tripRankCache[carID] = tripRankCacheEntry{at: time.Now(), data: data}
	tripRankMu.Unlock()
	return &data, nil
}

// tripRankCacheTTL 池子缓存的时长（30 分钟 —— 与 /climb_model 同一档）。
const tripRankCacheTTL = 30 * time.Minute

// handleTripEnergyRank 「哪几趟比平时费电」。
//
// GET /api/v1/cars/{car_id}/trip_energy_rank?limit=20
func handleTripEnergyRank(w http.ResponseWriter, r *http.Request) {
	carID, err := strconv.Atoi(r.PathValue("car_id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "car id 无效")
		return
	}
	limit := tripRankDefaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= tripRankMaxLimit {
			limit = n
		}
	}
	pool, err := tripRankPool(context.Background(), carID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if pool == nil || len(pool.items) == 0 {
		writeErr(w, http.StatusNotFound, "还没有可比的行程（≥ 20 公里）")
		return
	}
	out := buildTripEnergyRank(pool.items, pool.labels, pool.sampleSize, limit)
	out.CarID = carID
	out.Note = tripRankNote(out.PoolSize, out.SampleSize, out.ThresholdPct)
	out.Summary = tripRankSummary(out.PoolSize, out.AboveCount, out.BelowCount)
	writeJSON(w, out)
}

// loadTripRankLabels 取这几趟的起终点地名（取不到就空着 ⇒ 界面显示「—」）。
func loadTripRankLabels(ctx context.Context, carID int, since time.Time) map[int][2]string {
	out := map[int][2]string{}
	rows, err := db.Query(ctx, sqlTripRankLabels, carID, since)
	if err != nil {
		// ⚠️ 取不到就**明说**（别静默给空地名）—— 记在服务端日志里，界面照常显示「—」。
		log.Printf("trip_energy_rank: 取地名失败 %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var s, e string
		if err := rows.Scan(&id, &s, &e); err != nil {
			continue
		}
		out[id] = [2]string{placeFirstSegment(s), placeFirstSegment(e)}
	}
	return out
}

// placeFirstSegment 地名的**第一段**（「龙山三路, 西区街道, 惠州市…」→「龙山三路」）。
//
// ⚠️ 与 App 的 firstSegment() 同一套规则（列表行里显示整串地址会折成一片）。
func placeFirstSegment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.Index(s, ","); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

// ── ⓘ 里的口径说明（**每行 ≤ noteLineWidthLimit = 96**）────────
//
// ⚠️ **为什么不住在 api/app_copy.go**：那儿是**常驻**文案（≤ 44）的定义处
//
//	（Hermes 闸门 26 扫它的每一条中文）⇒ ⓘ 的长句放进去会被判超宽。
const (
	appCopyTripRankNoteBaseTmpl      = "排名池 = 最近 %d 趟可比的行程（≥ 20 公里）；基线用全部历史 %d 趟的同速度档中位数"
	appCopyTripRankNoteThresholdTmpl = "「明显费电」= 比同档基线高 %d%% 以上"
)

// tripRankSummary 摘要句（**服务端渲染** ⇒ 两端同一句，ADR #41）。
func tripRankSummary(pool, above, below int) string {
	if above == 0 && below == 0 {
		return fmt.Sprintf(appCopyTripRankSummaryNoneTmpl, pool)
	}
	return fmt.Sprintf(appCopyTripRankSummaryTmpl, pool, above, below)
}

// tripRankNote 口径说明（ⓘ 里逐行印 ⇒ 每行 ≤ 96）。
func tripRankNote(pool, sample, threshold int) string {
	line1 := fmt.Sprintf(appCopyTripRankNoteBaseTmpl, pool, sample)
	line2 := fmt.Sprintf(appCopyTripRankNoteThresholdTmpl, threshold)
	return line1 + "\n" + line2
}
