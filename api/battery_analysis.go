package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ── 电池深度分析 v1（阶段 2 · 服务端唯一判定与文案）───────────────────────
//
// 口径来源：docs/32 §4 阶段 2、docs/38（本轮设计取舍与 Gemini 评审记录）。
//
// 规矩（与既有模块一致）：
//   · 判定、阈值、文案全部在服务端这一处（ADR #38 / #41）；App 只渲染本端点
//     下发的 summary / meta / details。
//   · 每个子项都有明确的状态枚举与「不知道」分支：
//       ok / low_confidence / insufficient_data / unknown / unverified
//   · 不写死任何未实车核对单位的遥测数值（docs/34）；新遥测只回传
//     telemetry_pending 状态，不进入任何结论。
//   · 不下方向性结论（不写「快充伤电池」），不做故障诊断 / 寿命预测。
//   · 不引导刻意满充（docs/32 采纳裁决）—— 只陈述数据日期与偏旧事实。

const (
	analysisStatusOK            = "ok"
	analysisStatusLowConfidence = "low_confidence"
	analysisStatusInsufficient  = "insufficient_data"
	analysisStatusUnknown       = "unknown"
	analysisStatusUnverified    = "unverified"

	// 充电效率：有效场次低于此值不给百分比结论（「不知道」分支）。
	analysisMinValidSessions = 5
	// 直流/交流分列对比：交流样本低于此值只报数、不下对比结论。
	analysisMinACCompare = 10
	// 损耗 ≥ 60% 的场次单独计数（不静默吞掉；可能是低温电池加热）。
	analysisLossFlagPct = 60.0
	// 瞬断 / 握手失败判据：不足 2 分钟（或几乎没充进电）。
	analysisHandshakeMin = 2.0

	// 温度分箱边界（°C）与每档最小样本。
	analysisTempBinLow        = 15.0
	analysisTempBinHigh       = 25.0
	analysisTempMinBinSamples = 5

	// 数据覆盖不足一个完整年度时，温度/衰减结论强制标 low_confidence。
	analysisFullSeasonDays = 365
	// 阶跃与固件升级的时间接近判据（天）。
	analysisOTANearDays = 30
)

// BatteryAnalysisSection 一个分析子项（App 只渲染这里的服务端文案）。
type BatteryAnalysisSection struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Status  string   `json:"status"`
	Summary string   `json:"summary"`
	Meta    string   `json:"meta"`
	Details []string `json:"details"`
}

// BatteryAnalysisPending 尚未实车验真的新遥测状态（不进任何结论、App 不展示）。
type BatteryAnalysisPending struct {
	Status           string `json:"status"`
	FieldsWithSample int    `json:"fields_with_sample"`
	Note             string `json:"note"`
}

// BatteryAnalysis GET /api/v1/cars/{id}/battery_analysis 的响应。
type BatteryAnalysis struct {
	CarName          string                   `json:"car_name"`
	ServerTimezone   string                   `json:"server_timezone"`
	GeneratedAt      time.Time                `json:"generated_at"`
	Sections         []BatteryAnalysisSection `json:"sections"`
	TelemetryPending *BatteryAnalysisPending  `json:"telemetry_pending"`
}

// analysisChargeRow 一次充电会话用于效率/结局统计的最小字段集。
type analysisChargeRow struct {
	ID          int
	Added       *float64
	Used        *float64
	DurationMin *float64
	EndSoc      *int
	IsDC        bool
}

// analysisUpdate 一条固件升级记录（updates 表）。
type analysisUpdate struct {
	Version   string
	StartDate time.Time
}

// analysisAlertInput 告警记录与监听覆盖。
type analysisAlertInput struct {
	Count         int
	LatestCode    string
	TelemetryFrom *time.Time
}

// batteryAnalysisInput 汇总渲染电池深度分析所需的全部事实。
type batteryAnalysisInput struct {
	CarName   string
	Timezone  string
	Now       time.Time
	Health    *BatteryHealth
	Charges   []analysisChargeRow
	Limits    map[int]int
	Updates   []analysisUpdate
	RangeRows []fullChargeRow
	HighSoc   []analysisHighSocRow
	Alerts    analysisAlertInput
	Pending   *BatteryAnalysisPending
}

type analysisEfficiency struct {
	TotalSessions int
	HandshakeN    int
	NoMeterN      int
	InvalidN      int
	LossFlagN     int
	ValidN        int
	SumAdded      float64
	SumUsed       float64
	WeightedPct   *float64
	MedianPct     *float64
	P25Pct        *float64
	P75Pct        *float64
	DCNSessions   int
	DCWeightedPct *float64
	ACNSessions   int
	ACWeightedPct *float64
}

// percentileSorted 求已升序切片的分位数（线性插值，与 numpy 默认口径一致）。
func percentileSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := p * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// summarizeChargingEfficiency 充电效率统计（纯函数，可单测）。
//
// 主指标是**能量加权总效率** SUM(added)/SUM(used)——算术均值会把短充与长充
// 等权，口径失真（Gemini 评审 2026-12-28）。辅以单次效率中位数与四分位区间。
func summarizeChargingEfficiency(rows []analysisChargeRow) analysisEfficiency {
	e := analysisEfficiency{TotalSessions: len(rows)}
	var ratios []float64
	var dcAdded, dcUsed, acAdded, acUsed float64
	for _, r := range rows {
		added := 0.0
		if r.Added != nil {
			added = *r.Added
		}
		// 瞬断 / 握手失败：几乎没充进电，或时长不足 2 分钟。
		if added <= 0.01 || (r.DurationMin != nil && *r.DurationMin < analysisHandshakeMin) {
			e.HandshakeN++
			continue
		}
		if r.Used == nil || *r.Used <= 0 {
			e.NoMeterN++
			continue
		}
		used := *r.Used
		if added > used {
			e.InvalidN++
			continue
		}
		e.ValidN++
		e.SumAdded += added
		e.SumUsed += used
		ratios = append(ratios, added/used)
		if (used-added)/used*100.0 >= analysisLossFlagPct {
			e.LossFlagN++
		}
		if r.IsDC {
			e.DCNSessions++
			dcAdded += added
			dcUsed += used
		} else {
			e.ACNSessions++
			acAdded += added
			acUsed += used
		}
	}
	if e.ValidN > 0 && e.SumUsed > 0 {
		v := e.SumAdded / e.SumUsed * 100.0
		e.WeightedPct = &v
		sort.Float64s(ratios)
		m := percentileSorted(ratios, 0.5) * 100.0
		lo := percentileSorted(ratios, 0.25) * 100.0
		hi := percentileSorted(ratios, 0.75) * 100.0
		e.MedianPct, e.P25Pct, e.P75Pct = &m, &lo, &hi
	}
	if e.DCNSessions > 0 && dcUsed > 0 {
		v := dcAdded / dcUsed * 100.0
		e.DCWeightedPct = &v
	}
	if e.ACNSessions > 0 && acUsed > 0 {
		v := acAdded / acUsed * 100.0
		e.ACWeightedPct = &v
	}
	return e
}

// tempBin 温度分箱结果。
type tempBin struct {
	Label  string
	N      int
	Median *float64
}

// summarizeTemperatureBins 按充电时气温分箱看实测容量中位数（纯函数，可单测）。
//
// 只做描述统计：不足完整年度时气温与里程共线，不能当因果结论。
func summarizeTemperatureBins(h *BatteryHealth) (bins []tempBin, total int, spanDays int) {
	if h != nil && h.SeriesSpanDays != nil {
		spanDays = *h.SeriesSpanDays
	}
	type acc struct {
		label string
		vals  []float64
	}
	groups := []acc{{label: "<15°C"}, {label: "15–25°C"}, {label: ">25°C"}}
	if h == nil {
		return nil, 0, spanDays
	}
	for _, p := range h.Series {
		if p == nil || p.CapacityKwh == nil || p.OutsideTempAvg == nil {
			continue
		}
		t := *p.OutsideTempAvg
		idx := 2
		if t < analysisTempBinLow {
			idx = 0
		} else if t <= analysisTempBinHigh {
			idx = 1
		}
		groups[idx].vals = append(groups[idx].vals, *p.CapacityKwh)
		total++
	}
	for _, g := range groups {
		if len(g.vals) == 0 {
			continue
		}
		m := medianOfFloats(g.vals)
		bins = append(bins, tempBin{Label: g.label, N: len(g.vals), Median: &m})
	}
	return bins, total, spanDays
}

// findNearbyUpdate 找到阶跃日期之前 analysisOTANearDays 天内的最近一次固件升级（纯函数，可单测）。
func findNearbyUpdate(updates []analysisUpdate, stepDate string, loc *time.Location) (analysisUpdate, int, bool) {
	if _, err := time.Parse("2006-01-02", stepDate); err != nil {
		return analysisUpdate{}, 0, false
	}
	if loc == nil {
		loc = time.UTC
	}
	bestIdx := -1
	bestDays := 0
	for i, u := range updates {
		d := calendarDaysBetween(u.StartDate.In(loc), mustParseDay(stepDate, loc), loc)
		if d < 0 || d > analysisOTANearDays {
			continue
		}
		if bestIdx < 0 || d < bestDays {
			bestIdx = i
			bestDays = d
		}
	}
	if bestIdx < 0 {
		return analysisUpdate{}, 0, false
	}
	return updates[bestIdx], bestDays, true
}

func mustParseDay(s string, loc *time.Location) time.Time {
	t, _ := time.ParseInLocation("2006-01-02", s, loc)
	return t
}

// laymanSohMeta SOH 副标题：测量日期 + 相对首测（服务端拼好，App 只透传）。
func laymanSohMeta(h *BatteryHealth) string {
	if h == nil || h.Measurement == nil {
		return ""
	}
	meta := h.Measurement.NoteShort
	if h.HealthPercentOfBaseline != nil {
		meta += fmt.Sprintf(" · 相对首测 %.1f%%", *h.HealthPercentOfBaseline)
	}
	return meta
}

func buildSohSection(h *BatteryHealth) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "soh", Title: "容量与健康度", Details: []string{}}
	if h == nil || (h.HealthPercent == nil && h.CurrentCapacityKwh == nil) {
		sec.Status = analysisStatusUnknown
		sec.Summary = appCopyBatteryAnalysisSohUnknown
		sec.Details = append(sec.Details,
			"还没有容量测量点：容量由充到 90% 以上的充电记录推算。",
			"分母是铭牌可用容量；未配置时不下结论。")
		return sec
	}
	// 最近一个容量点是否来自 100% 满充（否则是外推，系统性偏高倾向）。
	lastEndSoc := (*int)(nil)
	for i := len(h.Series) - 1; i >= 0; i-- {
		if h.Series[i] != nil && h.Series[i].CapacityKwh != nil {
			lastEndSoc = h.Series[i].EndSoc
			break
		}
	}
	latestFull := lastEndSoc != nil && *lastEndSoc >= 100
	stale := h.Measurement != nil && h.Measurement.Stale
	if latestFull && !stale {
		sec.Status = analysisStatusOK
	} else {
		sec.Status = analysisStatusLowConfidence
	}
	if h.HealthPercent != nil {
		sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisSohTmpl, *h.HealthPercent)
	} else if h.CurrentCapacityKwh != nil {
		sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisSohNoHealthTmpl, *h.CurrentCapacityKwh)
	}
	sec.Meta = laymanSohMeta(h)
	if h.NominalCapacityKwh != nil {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"分母是铭牌可用容量 %.1f 度；分子由续航估值 × 效率常数推算，不是车内 BMS 实测。", *h.NominalCapacityKwh))
	} else {
		sec.Details = append(sec.Details, "铭牌可用容量未配置 ⇒ 健康度分母缺失，只给容量与相对首测。")
	}
	if !latestFull && lastEndSoc != nil {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"最近一次容量点来自充到 %d%% 的充电（非 100%% 满充），线性外推可能偏高 0.56%%。", *lastEndSoc))
	}
	if h.HealthPercentOfBaseline != nil {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"相对首测 %.1f%%：当前 ÷ 前 3 次有容量测量的中位数，不受效率常数影响。", *h.HealthPercentOfBaseline))
	}
	if h.CapacityKwhEnergy != nil {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"能量反推口径 %.1f 度（充入 ÷ ΔSOC），与上面口径互相印证。", *h.CapacityKwhEnergy))
	}
	if stale && h.Measurement != nil && h.Measurement.AgeDays != nil {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"最近测量已是 %d 天前，读数可能滞后。", *h.Measurement.AgeDays))
	}
	return sec
}

func buildDecaySection(h *BatteryHealth, updates []analysisUpdate, loc *time.Location) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "decay", Title: "衰减趋势与阶跃", Details: []string{}}
	if h == nil || h.Decay == nil {
		sec.Status = analysisStatusInsufficient
		sec.Summary = appCopyBatteryAnalysisDecayInsufficient
		sec.Details = append(sec.Details,
			"至少要有 2 个严格满充点（充到 100%）才做趋势判定。",
			"严格档只用充到 100% 的点：90~98% 外推系统性偏高 0.56%。")
		return sec
	}
	d := h.Decay
	sec.Summary = decayHeadline(d)
	if sec.Summary == "" {
		sec.Summary = appCopyDecayNoSamples
	}
	span := d.SpanDays
	switch {
	case d.Conclusion == DecayInsufficient:
		sec.Status = analysisStatusInsufficient
	case d.Conclusion == DecayDetectable && span >= analysisFullSeasonDays:
		sec.Status = analysisStatusOK
	default:
		sec.Status = analysisStatusLowConfidence
	}
	sec.Meta = fmt.Sprintf("严格满充 %d 个 · 覆盖 %d 天 · %d 公里", d.StrictN, d.SpanDays, int(d.SpanKm+0.5))
	if ev := decayEvidenceLine(d); ev != "" {
		sec.Details = append(sec.Details, ev)
	}
	if d.HasStep && d.StepDate != "" {
		if u, days, ok := findNearbyUpdate(updates, d.StepDate, loc); ok {
			sec.Details = append(sec.Details,
				fmt.Sprintf("阶跃 %.2f 度（%s）距固件 %s（%s）%d 天。", d.StepKwh, d.StepDate, u.Version, u.StartDate.In(loc).Format("2006-01-02"), days),
				"无法区分是固件/BMS 重新标定、气温变化还是实际容量变化。")
		} else {
			sec.Details = append(sec.Details, fmt.Sprintf("阶跃 %.2f 度（%s）附近 30 天内没有固件升级记录。", d.StepKwh, d.StepDate))
		}
		if before, after, ok := energyCapacityAroundStep(h.Series, d.StepDate, loc); ok {
			sec.Details = append(sec.Details, fmt.Sprintf(
				"能量反推容量（不需效率常数）前后中位数 %.1f → %.1f 度。", before, after))
		}
	}
	if d.TempN > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"充电气温是混杂项：系数 %.3f 度/°C（%d 点），只在这段观测气温内有效。", d.TempPerC, d.TempN))
	}
	sec.Details = append(sec.Details,
		"按里程拟合是为避免用车频次波动扭曲斜率，不代表日历老化不存在。",
		"结论只在这段里程/时间窗内有效。")
	return sec
}

// energyCapacityAroundStep 阶跃日期前后的能量反推容量中位数（纯函数；两侧都有点才返回）。
func energyCapacityAroundStep(series []*BatteryPoint, stepDate string, loc *time.Location) (float64, float64, bool) {
	step, err := time.Parse("2006-01-02", stepDate)
	if err != nil {
		return 0, 0, false
	}
	var before, after []float64
	for _, p := range series {
		if p == nil || p.CapacityKwhEnergy == nil {
			continue
		}
		day := p.Date.In(loc).Format("2006-01-02")
		if day < stepDate {
			before = append(before, *p.CapacityKwhEnergy)
		} else if day > step.Format("2006-01-02") {
			after = append(after, *p.CapacityKwhEnergy)
		}
	}
	if len(before) == 0 || len(after) == 0 {
		return 0, 0, false
	}
	return medianOfFloats(before), medianOfFloats(after), true
}

func buildRangeSection(h *BatteryHealth, rows []fullChargeRow, loc *time.Location) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "full_charge_range", Title: "满电续航", Details: []string{}}
	if h == nil || h.LatestFullRatedKm == nil {
		sec.Status = analysisStatusUnknown
		sec.Summary = appCopyBatteryAnalysisRangeUnknown
		sec.Details = append(sec.Details, "还没有充到 100% 且带车机标定续航的记录。")
		return sec
	}
	sec.Status = analysisStatusLowConfidence
	sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisRangeTmpl, int(*h.LatestFullRatedKm+0.5))
	if h.LatestFullAt != nil {
		sec.Meta = "最近满充 " + h.LatestFullAt.In(loc).Format("2006-01-02")
	}
	sec.Details = append(sec.Details, "车机满电时自己报的读数，随温度与标定浮动，不是实测折算。")
	if official := officialFullChargeRangeKm(rows); official != nil {
		segs := buildFullChargeSegments(rows, official)
		if len(segs) > 0 {
			var fulls []float64
			for _, s := range segs {
				fulls = append(fulls, s.FullCharge)
			}
			m := medianOfFloats(fulls)
			sec.Details = append(sec.Details, fmt.Sprintf(
				"实测折算满电续航（两充之间里程 ÷ 掉电%%）中位数 %.0f 公里（%d 段）。", m, len(segs)))
		}
	} else {
		sec.Details = append(sec.Details, "官方标称拿不到，实测折算满电续航不给数。")
	}
	return sec
}

func buildEfficiencySection(e analysisEfficiency) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "charging_efficiency", Title: "充电效率与损耗", Details: []string{}}
	sec.Meta = fmt.Sprintf("快充 %d 场 · 慢充 %d 场", e.DCNSessions, e.ACNSessions)
	if e.ValidN < analysisMinValidSessions || e.WeightedPct == nil {
		sec.Status = analysisStatusInsufficient
		sec.Summary = appCopyBatteryAnalysisEfficiencyInsufficient
		sec.Details = append(sec.Details, fmt.Sprintf(
			"有效样本 %d 场（门槛 %d 场）：需要网侧度数、充入度数都有效且充入 ≤ 网侧。", e.ValidN, analysisMinValidSessions))
		return sec
	}
	if e.ValidN < 10 || (e.ACNSessions > 0 && e.ACNSessions < analysisMinACCompare) {
		sec.Status = analysisStatusLowConfidence
	} else {
		sec.Status = analysisStatusOK
	}
	sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisEfficiencyTmpl, int(*e.WeightedPct+0.5), e.ValidN)
	sec.Details = append(sec.Details, fmt.Sprintf(
		"总效率（能量加权）= 充入 %.1f 度 ÷ 网侧 %.1f 度 = %.1f%%。", e.SumAdded, e.SumUsed, *e.WeightedPct))
	if e.MedianPct != nil && e.P25Pct != nil && e.P75Pct != nil {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"单次效率中位数 %.1f%%，四分位区间 %.1f%%~%.1f%%。", *e.MedianPct, *e.P25Pct, *e.P75Pct))
	}
	if e.DCWeightedPct != nil {
		sec.Details = append(sec.Details, fmt.Sprintf("直流（快充）%.1f%%（%d 场）。", *e.DCWeightedPct, e.DCNSessions))
	}
	if e.ACWeightedPct != nil {
		line := fmt.Sprintf("交流（慢充）%.1f%%（%d 场）。", *e.ACWeightedPct, e.ACNSessions)
		if e.ACNSessions < analysisMinACCompare {
			line += "慢充样本少，不下快慢对比结论。"
		}
		sec.Details = append(sec.Details, line)
	}
	sec.Details = append(sec.Details,
		"直流桩的整流损耗不计入车端用电；交流慢充含车载充电损耗与整夜唤醒耗电。",
		"损耗含线损、转化损耗、电池加热与车内用电。")
	if e.HandshakeN > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"瞬断/握手失败 %d 场（不足 2 分钟或几乎没充进电），不参与效率统计。", e.HandshakeN))
	}
	if e.NoMeterN > 0 || e.InvalidN > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"剔除：网侧未记录 %d 场、数据矛盾 %d 场。", e.NoMeterN, e.InvalidN))
	}
	if e.LossFlagN > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"其中损耗 ≥60%% 的 %d 场仍计入（可能是低温电池加热）。", e.LossFlagN))
	}
	if e.ACNSessions < analysisMinACCompare {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"慢充只有 %d 场（< %d），效率对比只作参考。", e.ACNSessions, analysisMinACCompare))
	}
	return sec
}

func buildTemperatureSection(h *BatteryHealth) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "temperature", Title: "温度影响", Details: []string{}}
	bins, total, spanDays := summarizeTemperatureBins(h)
	qualified := 0
	for _, b := range bins {
		if b.N >= analysisTempMinBinSamples {
			qualified++
		}
	}
	if total < analysisTempMinBinSamples || qualified == 0 {
		sec.Status = analysisStatusInsufficient
		sec.Summary = appCopyBatteryAnalysisTempInsufficient
		sec.Details = append(sec.Details, fmt.Sprintf(
			"带充电气温的容量点共 %d 个；每档至少 %d 个才展示。", total, analysisTempMinBinSamples))
		return sec
	}
	if spanDays >= analysisFullSeasonDays {
		sec.Status = analysisStatusOK
	} else {
		sec.Status = analysisStatusLowConfidence
	}
	sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisTempTmpl, qualified)
	sec.Meta = fmt.Sprintf("带气温容量点 %d 个 · 覆盖 %d 天", total, spanDays)
	for _, b := range bins {
		if b.N < analysisTempMinBinSamples || b.Median == nil {
			continue
		}
		sec.Details = append(sec.Details, fmt.Sprintf("气温 %s：容量中位数 %.1f 度（%d 次）。", b.Label, *b.Median, b.N))
	}
	if h != nil && h.Decay != nil && h.Decay.TempN > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"全段拟合气温系数 %.3f 度/°C（%d 点），仅在观测气温区间内参考。", h.Decay.TempPerC, h.Decay.TempN))
	}
	sec.Details = append(sec.Details,
		"相关不是因果；数据不足一个完整年度，气温与里程共线。",
		"低温会临时锁住部分可用容量（回暖可恢复），不等于永久衰减。")
	return sec
}

func buildUsageSection(h *BatteryHealth) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "usage", Title: "充电习惯", Details: []string{}}
	if h == nil || h.Usage == nil {
		sec.Status = analysisStatusUnknown
		sec.Summary = appCopyBatteryAnalysisUsageUnknown
		sec.Details = append(sec.Details, "还没有充电记录，算不出充电习惯。")
		return sec
	}
	u := h.Usage
	sec.Status = analysisStatusOK
	sec.Summary = u.UsageHeadline
	if sec.Summary == "" {
		sec.Summary = u.UsageLine
	}
	if sec.Summary == "" {
		sec.Status = analysisStatusUnknown
		sec.Summary = appCopyBatteryAnalysisUsageUnknown
	}
	if u.Efc != nil {
		sec.Meta = fmt.Sprintf("累计等效满充循环 %.1f 次", *u.Efc)
	}
	if u.UsageLine != "" {
		sec.Details = append(sec.Details, u.UsageLine)
	}
	if u.Line != "" {
		sec.Details = append(sec.Details, u.Line)
	}
	for _, l := range strings.Split(u.Note, "\n") {
		l = strings.TrimSpace(l)
		if l != "" {
			sec.Details = append(sec.Details, l)
		}
	}
	sec.Details = append(sec.Details,
		"只看事实，不下快充伤电池这类结论。",
		"等效满充循环只计插枪充入，不含动能回收。")
	return sec
}

func buildOutcomeSection(rows []analysisChargeRow, limits map[int]int) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "charge_outcome", Title: "充电结局与异常", Details: []string{}}
	var handshake, atFull, atLimit, notAtLimit, unknown int
	withLimit := 0
	for _, r := range rows {
		added := 0.0
		if r.Added != nil {
			added = *r.Added
		}
		if added <= 0.01 || (r.DurationMin != nil && *r.DurationMin < analysisHandshakeMin) {
			handshake++
			continue
		}
		if r.EndSoc != nil && *r.EndSoc >= 100 {
			atFull++
			continue
		}
		if lim, ok := limits[r.ID]; ok && lim > 0 {
			withLimit++
			if r.EndSoc != nil && *r.EndSoc >= lim-1 {
				atLimit++
			} else {
				notAtLimit++
			}
			continue
		}
		unknown++
	}
	total := len(rows)
	if total == 0 {
		sec.Status = analysisStatusUnknown
		sec.Summary = appCopyBatteryAnalysisOutcomeNone
		sec.Details = append(sec.Details, "还没有已结束的充电记录。")
		return sec
	}
	sec.Status = analysisStatusOK
	sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisOutcomeTmpl, atFull+atLimit, notAtLimit, unknown)
	sec.Meta = fmt.Sprintf("共 %d 场 · 瞬断 %d 场", total, handshake)
	sec.Details = append(sec.Details,
		fmt.Sprintf("到上限 %d 场（含充到 100%% 的 %d 场）；没到上限 %d 场（据当时上限记录）。", atFull+atLimit, atFull, notAtLimit),
		fmt.Sprintf("有当时上限记录 %d 场；没有上限记录的 %d 场不猜结局。", withLimit, unknown))
	if handshake > 0 {
		sec.Details = append(sec.Details, fmt.Sprintf(
			"瞬断/握手失败 %d 场（不足 2 分钟或几乎没充进电），不算异常中断。", handshake))
	}
	sec.Details = append(sec.Details,
		"不判定「电池异常降功率」：正常末端降流、桩端限流与电池异常分不清。")
	return sec
}

func buildAlertsSection(a analysisAlertInput, loc *time.Location) BatteryAnalysisSection {
	sec := BatteryAnalysisSection{Key: "alerts", Title: "故障码告警", Details: []string{}}
	since := ""
	if a.TelemetryFrom != nil {
		since = a.TelemetryFrom.In(loc).Format("2006-01-02")
	}
	if a.Count > 0 {
		sec.Status = analysisStatusOK
		sec.Summary = fmt.Sprintf(appCopyBatteryAnalysisAlertsTmpl, a.Count)
		if a.LatestCode != "" {
			sec.Meta = "最新 " + a.LatestCode
		}
		sec.Details = append(sec.Details, "只来自 Fleet Telemetry 上报的告警记录，不等于全面诊断。")
		return sec
	}
	if a.TelemetryFrom == nil {
		sec.Status = analysisStatusUnknown
		sec.Summary = appCopyBatteryAnalysisAlertsNone
		sec.Details = append(sec.Details, "尚未确认告警监听链路接入，暂不能判断有没有告警。")
		return sec
	}
	sec.Status = analysisStatusLowConfidence
	sec.Summary = appCopyBatteryAnalysisAlertsNone
	sec.Meta = "监听自 " + since + " 起"
	sec.Details = append(sec.Details,
		fmt.Sprintf("自 %s 接入遥测告警监听以来收到 0 条记录。", since),
		"没收到不等于电池无故障：只说明没有告警上报。")
	return sec
}

// buildBatteryAnalysis 汇总各子项（纯函数，可单测）。
func buildBatteryAnalysis(in batteryAnalysisInput) BatteryAnalysis {
	loc := time.FixedZone("CST", 8*3600)
	if in.Timezone != "" {
		if l, err := time.LoadLocation(in.Timezone); err == nil {
			loc = l
		}
	}
	eff := summarizeChargingEfficiency(in.Charges)
	out := BatteryAnalysis{
		CarName:        in.CarName,
		ServerTimezone: in.Timezone,
		GeneratedAt:    in.Now.UTC(),
		Sections: []BatteryAnalysisSection{
			buildSohSection(in.Health),
			buildDecaySection(in.Health, in.Updates, loc),
			buildRangeSection(in.Health, in.RangeRows, loc),
			buildEfficiencySection(eff),
			buildTemperatureSection(in.Health),
			buildUsageSection(in.Health),
			buildHighSocSection(in.HighSoc, in.Now),
			buildOutcomeSection(in.Charges, in.Limits),
			buildAlertsSection(in.Alerts, loc),
		},
		TelemetryPending: in.Pending,
	}
	return out
}

// ── 数据读取（DB）────────────────────────────────────────────────────

const sqlBatteryAnalysisCharges = `
WITH ` + cteChargeDC + `
SELECT cp.id,
       cp.charge_energy_added::float8,
       cp.charge_energy_used::float8,
       cp.duration_min::float8,
       cp.end_battery_level,
       COALESCE(cd.is_dc, false) AS is_dc
FROM charging_processes cp
LEFT JOIN charge_dc cd ON cd.charging_process_id = cp.id
WHERE cp.car_id = $1 AND cp.end_date IS NOT NULL
ORDER BY cp.start_date`

func queryBatteryAnalysisCharges(ctx context.Context, carID int) ([]analysisChargeRow, error) {
	rows, err := db.Query(ctx, sqlBatteryAnalysisCharges, carID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []analysisChargeRow{}
	for rows.Next() {
		var r analysisChargeRow
		if err := rows.Scan(&r.ID, &r.Added, &r.Used, &r.DurationMin, &r.EndSoc, &r.IsDC); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// queryChargeLimits 取每场会话当时的充电上限（表可能不存在 ⇒ 当作没有记录）。
func queryChargeLimits(ctx context.Context, carID int) map[int]int {
	out := map[int]int{}
	if db == nil {
		return out
	}
	rows, err := db.Query(ctx, `SELECT charge_id, limit_soc FROM tm_charge_limits WHERE car_id = $1`, carID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, lim int
		if err := rows.Scan(&id, &lim); err == nil {
			out[id] = lim
		}
	}
	return out
}

// queryUpdates 取这台车的固件升级记录（读取失败 ⇒ 当作没有记录）。
func queryUpdates(ctx context.Context, carID int) []analysisUpdate {
	if db == nil {
		return nil
	}
	rows, err := db.Query(ctx, `SELECT version, start_date FROM updates WHERE car_id = $1 ORDER BY start_date`, carID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []analysisUpdate
	for rows.Next() {
		var u analysisUpdate
		if err := rows.Scan(&u.Version, &u.StartDate); err == nil {
			out = append(out, u)
		}
	}
	return out
}

// queryAnalysisAlerts 取告警计数与遥测连接覆盖起点（读取失败 ⇒ 当作不知道）。
func queryAnalysisAlerts(ctx context.Context, carID int) analysisAlertInput {
	out := analysisAlertInput{}
	if db == nil {
		return out
	}
	var vin string
	if err := db.QueryRow(ctx, `SELECT COALESCE(vin, '') FROM cars WHERE id = $1`, carID).Scan(&vin); err == nil && vin != "" {
		_ = db.QueryRow(ctx,
			`SELECT count(*), COALESCE((array_agg(code ORDER BY started_at DESC NULLS LAST))[1], '') FROM tm_vehicle_alerts WHERE vin = $1`,
			vin).Scan(&out.Count, &out.LatestCode)
	}
	var first *time.Time
	if err := db.QueryRow(ctx, `SELECT min(created_at) FROM tm_telemetry_connectivity`).Scan(&first); err == nil {
		out.TelemetryFrom = first
	}
	return out
}

// queryTelemetryPending 新遥测样本只报告「收到了哪些字段」，不做任何结论。
func queryTelemetryPending(ctx context.Context) *BatteryAnalysisPending {
	p := &BatteryAnalysisPending{
		Status: "collecting_unverified",
		Note:   "已收到新遥测原始样本；单位与工况未实车验真，暂不纳入结论。",
	}
	if db == nil {
		return p
	}
	// ⚠️ 2026-12-28 修正：只数阶段 1 的 16 个新字段（原先把全表 49 个字段都数进来）。
	_ = db.QueryRow(ctx,
		`SELECT count(DISTINCT field) FROM tm_telemetry_series WHERE field = ANY($1)`,
		analysisStage1BatteryFields).Scan(&p.FieldsWithSample)
	return p
}

// handleBatteryAnalysis GET /api/v1/cars/{id}/battery_analysis
//
// 阶段 2「电池深度分析 v1」：一个只读端点，汇总服务端已有的电池口径。
// 所有结论与文案都在服务端；App 只渲染返回的分节。
func handleBatteryAnalysis(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "car id 无效")
		return
	}
	ctx := context.Background()
	h, err := computeBatteryHealthWithUsage(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	charges, err := queryBatteryAnalysisCharges(ctx, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	rangeRows, err := queryFullChargeRows(ctx, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	highSoc, err := queryHighSocDwellRows(ctx, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	tz := getenv("TZ_NAME", "Asia/Shanghai")
	out := buildBatteryAnalysis(batteryAnalysisInput{
		CarName:   carDisplayName(id),
		Timezone:  tz,
		Now:       time.Now(),
		Health:    h,
		Charges:   charges,
		Limits:    queryChargeLimits(ctx, id),
		Updates:   queryUpdates(ctx, id),
		RangeRows: rangeRows,
		HighSoc:   highSoc,
		Alerts:    queryAnalysisAlerts(ctx, id),
		Pending:   queryTelemetryPending(ctx),
	})
	writeJSON(w, out)
}
