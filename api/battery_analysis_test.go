package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func anPtrF(v float64) *float64 { return &v }
func anPtrI(v int) *int         { return &v }

func anTime(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func anRichInput() batteryAnalysisInput {
	t1 := anTime("2026-12-13")
	series := []*BatteryPoint{
		{Date: anTime("2026-08-02"), CapacityKwh: anPtrF(66.12), CapacityKwhEnergy: anPtrF(65.9), EndSoc: anPtrI(100), OutsideTempAvg: anPtrF(28.5)},
		{Date: anTime("2026-09-20"), CapacityKwh: anPtrF(66.01), CapacityKwhEnergy: anPtrF(65.8), EndSoc: anPtrI(100), OutsideTempAvg: anPtrF(24.0)},
		{Date: anTime("2026-10-05"), CapacityKwh: anPtrF(65.4), CapacityKwhEnergy: anPtrF(65.1), EndSoc: anPtrI(100), OutsideTempAvg: anPtrF(21.0)},
		{Date: anTime("2026-11-15"), CapacityKwh: anPtrF(65.3), CapacityKwhEnergy: anPtrF(65.0), EndSoc: anPtrI(100), OutsideTempAvg: anPtrF(13.0)},
		{Date: anTime("2026-11-28"), CapacityKwh: anPtrF(65.2), CapacityKwhEnergy: anPtrF(64.9), EndSoc: anPtrI(100), OutsideTempAvg: anPtrF(16.0)},
		{Date: anTime("2026-12-13"), CapacityKwh: anPtrF(65.79), CapacityKwhEnergy: anPtrF(65.5), EndSoc: anPtrI(100), OutsideTempAvg: anPtrF(21.0)},
	}
	decay := &BatteryDecay{
		N: 6, StrictN: 6, ExcludedN: 3, SpanKm: 11936, SpanDays: 133,
		NaivePer1000Km: -0.104, NaiveCiLo: -0.162, NaiveCiHi: -0.047, NaiveSignificant: true,
		HasStep: true, StepKm: 9679, StepDate: "2026-09-28", StepKwh: -0.5624,
		StepCiLo: -0.87, StepCiHi: -0.255, StepSignificant: true,
		UnderlyingPer1000Km: -0.0595, UnderlyingCiLo: -0.118, UnderlyingCiHi: -0.0006,
		TempPerC: 0.00916, TempR2: 0.18, TempN: 6,
		AdjustedPer1000Km: -0.0553, AdjustedCiLo: -0.1112, AdjustedCiHi: 0.0007,
		LeaveOneOutMin: -0.118, LeaveOneOutMax: -0.004, LeaveOneOutTotal: 6,
		Conclusion: DecayWeak,
	}
	h := &BatteryHealth{
		CurrentCapacityKwh:      anPtrF(65.79),
		NominalCapacityKwh:      anPtrF(78.4),
		HealthPercent:           anPtrF(83.9),
		HealthPercentOfBaseline: anPtrF(98.8),
		CapacityKwhEnergy:       anPtrF(65.5),
		SeriesSpanDays:          anPtrI(133),
		Series:                  series,
		TrendPoints:             []*BatteryTrendPoint{},
		TrendPointsByDate:       []*BatteryTrendPoint{},
		LatestFullRatedKm:       anPtrF(448),
		LatestFullAt:            &t1,
		Measurement: &BatteryMeasurement{
			At: &t1, AgeDays: anPtrI(15), NoteShort: "12-13 实测 · 数据偏旧", Stale: true,
		},
		Decay: decay,
		Usage: &BatteryUsage{
			Sessions: 110, DcSessions: 102, AcSessions: 8,
			AvgStartSoc: anPtrF(25), DeepDischargeN: 12, Efc: anPtrF(42.1),
			UsageHeadline: "充电习惯：平均从 25% 开始充",
			UsageLine:     "充电习惯：平均从 25% 开始充 · 12 次从 10% 以下开始充",
			Line:          "累计等效满充循环 42.1 次（直流 102 / 交流 8 次充电）",
			Note:          "累计等效满充循环 42.1 次（从空到满算 1 次）。\n按充电机送来的度算是 47.0 次（含充电损耗 ⇒ 偏大）。",
		},
	}
	from := anTime("2026-10-28")
	nextDay := anTime("2026-10-02")
	return batteryAnalysisInput{
		CarName:  "测试车",
		Timezone: "Asia/Shanghai",
		Now:      anTime("2026-12-28"),
		Health:   h,
		Charges: []analysisChargeRow{
			{ID: 110, Added: anPtrF(40.5), Used: anPtrF(42.3), DurationMin: anPtrF(47), EndSoc: anPtrI(81), IsDC: true},
			{ID: 109, Added: anPtrF(7.8), Used: anPtrF(9.2), DurationMin: anPtrF(7), EndSoc: anPtrI(21), IsDC: true},
			{ID: 108, Added: anPtrF(40.1), Used: anPtrF(41.9), DurationMin: anPtrF(78), EndSoc: anPtrI(100), IsDC: true},
			{ID: 99, Added: anPtrF(0.0), Used: anPtrF(0.0), DurationMin: anPtrF(1), EndSoc: anPtrI(9)},
			{ID: 98, Added: anPtrF(20.9), Used: anPtrF(23.7), DurationMin: anPtrF(100), EndSoc: anPtrI(99), IsDC: false},
			{ID: 97, Added: anPtrF(5.7), Used: nil, DurationMin: anPtrF(30), EndSoc: anPtrI(100), IsDC: false},
			{ID: 96, Added: anPtrF(30.0), Used: anPtrF(32.0), DurationMin: anPtrF(40), EndSoc: anPtrI(90), IsDC: true},
		},
		Limits: map[int]int{110: 80},
		Updates: []analysisUpdate{
			{Version: "2026.26.200.11", StartDate: anTime("2026-09-22")},
		},
		RangeRows: []fullChargeRow{
			{StartOdoKm: anPtrF(1000), EndOdoKm: anPtrF(1200), StartSoc: anPtrI(20), EndSoc: anPtrI(100), EndRangeKm: anPtrF(448), StartDate: anTime("2026-09-01")},
			{StartOdoKm: anPtrF(1200), EndOdoKm: anPtrF(1600), StartSoc: anPtrI(100), EndSoc: anPtrI(100), EndRangeKm: anPtrF(448), StartDate: anTime("2026-10-01")},
		},
		HighSoc: []analysisHighSocRow{
			{EndDate: anTime("2026-10-01"), EndSoc: 100, OutsideTemp: anPtrF(30), NextAt: &nextDay},
			{EndDate: anTime("2026-10-01"), EndSoc: 95, OutsideTemp: anPtrF(20), NextAt: &nextDay},
			{EndDate: anTime("2026-10-10"), EndSoc: 92, NextAt: nil},
		},
		Alerts:  analysisAlertInput{Count: 0, TelemetryFrom: &from},
		Pending: &BatteryAnalysisPending{Status: "collecting_unverified", FieldsWithSample: 22, Note: "已收到新遥测原始样本；单位与工况未实车验真，暂不纳入结论。"},
	}
}

func anSection(t *testing.T, out BatteryAnalysis, key string) BatteryAnalysisSection {
	t.Helper()
	for _, s := range out.Sections {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("缺少分节 %s", key)
	return BatteryAnalysisSection{}
}

func TestBatteryAnalysisCopyWidths(t *testing.T) {
	summaries := []string{
		fmt.Sprintf(appCopyBatteryAnalysisSohTmpl, 100.0),
		fmt.Sprintf(appCopyBatteryAnalysisSohNoHealthTmpl, 999.9),
		appCopyBatteryAnalysisSohUnknown,
		appCopyBatteryAnalysisDecayInsufficient,
		fmt.Sprintf(appCopyBatteryAnalysisRangeTmpl, 9999),
		appCopyBatteryAnalysisRangeUnknown,
		fmt.Sprintf(appCopyBatteryAnalysisEfficiencyTmpl, 100, 9999),
		appCopyBatteryAnalysisEfficiencyInsufficient,
		appCopyBatteryAnalysisTempInsufficient,
		fmt.Sprintf(appCopyBatteryAnalysisTempTmpl, 3),
		appCopyBatteryAnalysisUsageUnknown,
		fmt.Sprintf(appCopyBatteryAnalysisOutcomeTmpl, 999, 999, 999),
		appCopyBatteryAnalysisOutcomeNone,
		appCopyBatteryAnalysisAlertsNone,
		fmt.Sprintf(appCopyBatteryAnalysisAlertsTmpl, 999),
	}
	for _, s := range summaries {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("电池深度分析结论句宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
	in := anRichInput()
	in.Health.Decay.StepKwh = -9.99
	in.Health.Decay.SpanKm = 99999.9
	in.Health.Decay.TempPerC = -9.999
	out := buildBatteryAnalysis(in)
	for _, sec := range out.Sections {
		if w := copyVisualWidth(sec.Summary); w > appCopyWidthLimit {
			t.Errorf("[%s] summary 宽度 %d > %d：%q", sec.Key, w, appCopyWidthLimit, sec.Summary)
		}
		for _, d := range sec.Details {
			if w := copyVisualWidth(d); w > noteLineWidthLimit {
				t.Errorf("[%s] detail 宽度 %d > %d：%q", sec.Key, w, noteLineWidthLimit, d)
			}
		}
		if w := copyVisualWidth(sec.Meta); w > appCopyWidthLimit {
			t.Errorf("[%s] meta 宽度 %d > %d：%q", sec.Key, w, appCopyWidthLimit, sec.Meta)
		}
	}
}

func TestBatteryAnalysisNoDataBranches(t *testing.T) {
	out := buildBatteryAnalysis(batteryAnalysisInput{Timezone: "Asia/Shanghai", Now: anTime("2026-12-28")})
	want := map[string]string{
		"soh":                 analysisStatusUnknown,
		"decay":               analysisStatusInsufficient,
		"full_charge_range":   analysisStatusUnknown,
		"charging_efficiency": analysisStatusInsufficient,
		"temperature":         analysisStatusInsufficient,
		"usage":               analysisStatusUnknown,
		"high_soc_dwell":      analysisStatusInsufficient,
		"charge_outcome":      analysisStatusUnknown,
		"alerts":              analysisStatusUnknown,
	}
	for key, st := range want {
		sec := anSection(t, out, key)
		if sec.Status != st {
			t.Errorf("[%s] 无数据状态 = %q，期望 %q", key, sec.Status, st)
		}
		if strings.TrimSpace(sec.Summary) == "" {
			t.Errorf("[%s] 无数据时 summary 不能为空", key)
		}
	}
}

func TestBatteryAnalysisHealthyStatuses(t *testing.T) {
	out := buildBatteryAnalysis(anRichInput())
	if got := anSection(t, out, "soh").Status; got != analysisStatusLowConfidence {
		t.Errorf("soh 偏旧应为 low_confidence，实际 %q", got)
	}
	if got := anSection(t, out, "decay").Status; got != analysisStatusLowConfidence {
		t.Errorf("decay 单季 weak 应为 low_confidence，实际 %q", got)
	}
	if got := anSection(t, out, "charging_efficiency").Status; got != analysisStatusLowConfidence {
		t.Errorf("效率 AC 样本少应为 low_confidence，实际 %q", got)
	}
	alerts := anSection(t, out, "alerts")
	if alerts.Status != analysisStatusLowConfidence {
		t.Errorf("alerts 0 条应为 low_confidence，实际 %q", alerts.Status)
	}
	joined := strings.Join(alerts.Details, " ")
	if !strings.Contains(joined, "没收到不等于") {
		t.Errorf("alerts 必须写明「没收到不等于电池无故障」：%q", joined)
	}
	for _, s := range out.Sections {
		txt := s.Summary + " " + s.Meta + " " + strings.Join(s.Details, " ")
		for _, bad := range []string{"IsolationResistance", "BrickVoltage", "绝缘电阻"} {
			if strings.Contains(txt, bad) {
				t.Errorf("[%s] 不应出现未验真遥测字段/结论 %q：%q", s.Key, bad, txt)
			}
		}
	}
	if out.TelemetryPending == nil || out.TelemetryPending.Status != "collecting_unverified" {
		t.Errorf("telemetry_pending 应显式标 collecting_unverified：%+v", out.TelemetryPending)
	}
}

func TestBatteryAnalysisNoFullChargePromptAnywhere(t *testing.T) {
	in := anRichInput()
	in.Alerts = analysisAlertInput{Count: 2, LatestCode: "BMS_a123"}
	out := buildBatteryAnalysis(in)
	for _, s := range out.Sections {
		txt := s.Summary + " " + s.Meta + " " + strings.Join(s.Details, " ")
		for _, bad := range []string{"建议满充", "满充一次", "请充满", "刷新满充"} {
			if strings.Contains(txt, bad) {
				t.Errorf("[%s] 正文出现引导满充文案 %q：%q", s.Key, bad, txt)
			}
		}
	}
}

func TestSummarizeChargingEfficiencyWeighted(t *testing.T) {
	rows := []analysisChargeRow{
		{ID: 1, Added: anPtrF(40.5), Used: anPtrF(42.3), DurationMin: anPtrF(47), IsDC: true},
		{ID: 2, Added: anPtrF(7.8), Used: anPtrF(9.2), DurationMin: anPtrF(7), IsDC: true},
		{ID: 3, Added: anPtrF(0.0), Used: anPtrF(0.0), DurationMin: anPtrF(1), IsDC: true},
		{ID: 4, Added: anPtrF(5.0), Used: anPtrF(3.0), DurationMin: anPtrF(10), IsDC: true},
		{ID: 5, Added: anPtrF(5.0), Used: nil, DurationMin: anPtrF(10), IsDC: true},
		{ID: 6, Added: anPtrF(10.0), Used: anPtrF(26.0), DurationMin: anPtrF(20), IsDC: false},
		{ID: 7, Added: anPtrF(25.0), Used: anPtrF(27.0), DurationMin: anPtrF(30), IsDC: true},
		{ID: 8, Added: anPtrF(15.0), Used: anPtrF(16.0), DurationMin: anPtrF(20), IsDC: true},
	}
	e := summarizeChargingEfficiency(rows)
	if e.TotalSessions != 8 || e.HandshakeN != 1 || e.InvalidN != 1 || e.NoMeterN != 1 {
		t.Fatalf("分类计数错误：%+v", e)
	}
	if e.ValidN != 5 || e.LossFlagN != 1 {
		t.Fatalf("有效/高损耗计数错误：%+v", e)
	}
	wantW := (40.5 + 7.8 + 10.0 + 25.0 + 15.0) / (42.3 + 9.2 + 26.0 + 27.0 + 16.0) * 100
	if e.WeightedPct == nil || math.Abs(*e.WeightedPct-wantW) > 1e-9 {
		t.Fatalf("能量加权效率 = %v，期望 %v", e.WeightedPct, wantW)
	}
	arith := ((40.5 / 42.3) + (7.8 / 9.2) + (10.0 / 26.0) + (25.0 / 27.0) + (15.0 / 16.0)) / 5 * 100
	if math.Abs(arith-wantW) < 0.1 {
		t.Fatalf("测试数据无法区分加权与算术均值（%v vs %v）", arith, wantW)
	}
	if e.ACWeightedPct == nil || math.Abs(*e.ACWeightedPct-10.0/26.0*100) > 1e-9 {
		t.Errorf("交流加权效率错误：%v", e.ACWeightedPct)
	}
	sec := buildEfficiencySection(e)
	if sec.Status != analysisStatusLowConfidence {
		t.Errorf("5 场有效 / 交流 1 场应为 low_confidence，实际 %q", sec.Status)
	}
}

func TestBatteryAnalysisEfficiencyInsufficient(t *testing.T) {
	sec := buildEfficiencySection(summarizeChargingEfficiency([]analysisChargeRow{
		{ID: 1, Added: anPtrF(10), Used: anPtrF(12), DurationMin: anPtrF(10)},
	}))
	if sec.Status != analysisStatusInsufficient {
		t.Fatalf("有效样本 1 场应为 insufficient_data，实际 %q", sec.Status)
	}
}

func TestSummarizeTemperatureBins(t *testing.T) {
	h := anRichInput().Health
	bins, total, span := summarizeTemperatureBins(h)
	if total != 6 || span != 133 {
		t.Fatalf("总样本/跨度错误：%d / %d", total, span)
	}
	counts := map[string]int{}
	for _, b := range bins {
		counts[b.Label] = b.N
	}
	if counts["<15°C"] != 1 || counts["15–25°C"] != 4 || counts[">25°C"] != 1 {
		t.Fatalf("分箱计数错误：%+v", counts)
	}
	sec := buildTemperatureSection(h)
	if sec.Status != analysisStatusInsufficient {
		t.Errorf("每档均 <5 应为 insufficient_data，实际 %q", sec.Status)
	}
}

func TestFindNearbyUpdate(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	ups := []analysisUpdate{
		{Version: "2026.26.200.11", StartDate: time.Date(2026, 9, 22, 10, 0, 0, 0, loc)},
		{Version: "2025.01.01", StartDate: time.Date(2025, 1, 1, 0, 0, 0, 0, loc)},
	}
	u, days, ok := findNearbyUpdate(ups, "2026-09-28", loc)
	if !ok || u.Version != "2026.26.200.11" || days != 6 {
		t.Fatalf("应命中 6 天前的 OTA，实际 ok=%v u=%+v days=%d", ok, u, days)
	}
	if _, _, ok := findNearbyUpdate(ups, "2026-11-20", loc); ok {
		t.Errorf("60 天前的升级不应算「附近」")
	}
	if _, _, ok := findNearbyUpdate(ups, "2026-09-21", loc); ok {
		t.Errorf("阶跃之后的升级不应算作原因")
	}
}

func TestEnergyCapacityAroundStep(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	h := anRichInput().Health
	before, after, ok := energyCapacityAroundStep(h.Series, "2026-09-28", loc)
	if !ok {
		t.Fatal("两侧都有能量反推容量时应返回")
	}
	if math.Abs(before-65.85) > 0.01 || math.Abs(after-65.05) > 0.01 {
		t.Errorf("前后中位数错误：%.2f → %.2f", before, after)
	}
	sec := buildDecaySection(h, anRichInput().Updates, loc)
	joined := strings.Join(sec.Details, " ")
	if !strings.Contains(joined, "2026.26.200.11") || !strings.Contains(joined, "无法区分") {
		t.Errorf("阶跃分节必须并列 OTA 时间线并写明无法区分：%q", joined)
	}
	if !strings.Contains(joined, "能量反推容量") {
		t.Errorf("阶跃分节应带能量反推口径交叉验证：%q", joined)
	}
}

func TestBuildOutcomeSection(t *testing.T) {
	rows := []analysisChargeRow{
		{ID: 110, Added: anPtrF(40), Used: anPtrF(42), DurationMin: anPtrF(47), EndSoc: anPtrI(81), IsDC: true},
		{ID: 109, Added: anPtrF(7.8), Used: anPtrF(9.2), DurationMin: anPtrF(7), EndSoc: anPtrI(21), IsDC: true},
		{ID: 108, Added: anPtrF(40), Used: anPtrF(42), DurationMin: anPtrF(78), EndSoc: anPtrI(100), IsDC: true},
		{ID: 99, Added: anPtrF(0), Used: anPtrF(0), DurationMin: anPtrF(1), EndSoc: anPtrI(9)},
	}
	sec := buildOutcomeSection(rows, map[int]int{110: 80, 109: 90})
	if sec.Status != analysisStatusOK {
		t.Fatalf("结局分节状态 = %q", sec.Status)
	}
	if !strings.Contains(sec.Summary, "到上限 2") || !strings.Contains(sec.Summary, "没到 1") || !strings.Contains(sec.Summary, "不知 0") {
		t.Errorf("结局摘要错误：%q", sec.Summary)
	}
	joined := strings.Join(sec.Details, " ")
	if !strings.Contains(joined, "瞬断/握手失败 1 场") || !strings.Contains(joined, "不判定「电池异常降功率」") {
		t.Errorf("结局明细缺少瞬断/边界说明：%q", joined)
	}
}

func TestBuildAlertsSectionWithRecords(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	from := anTime("2026-10-28")
	sec := buildAlertsSection(analysisAlertInput{Count: 2, LatestCode: "BMS_a123", TelemetryFrom: &from}, loc)
	if sec.Status != analysisStatusOK || !strings.Contains(sec.Summary, "2 条") {
		t.Fatalf("告警有记录分支错误：%+v", sec)
	}
	if sec.Meta != "最新 BMS_a123" {
		t.Errorf("meta = %q", sec.Meta)
	}
}
