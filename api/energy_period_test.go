package main

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// epFloat 取一个 *float64（测试用）。
func epFloat(v float64) *float64 { return &v }

// epLoc 测试用的时区（Asia/Shanghai）。
func epLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("时区加载失败: %v", err)
	}
	return loc
}

// epAt 造一个本地时区的时间。
func epAt(y int, m time.Month, d, hh, mm int, loc *time.Location) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, loc)
}

// epPool 造一批基线样本（同一速度档 ⇒ 中位数稳定）。
func epPool(whPerKm float64, n int, speed int) []climbCalibRow {
	out := make([]climbCalibRow, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, climbCalibRow{
			driveID:     1000 + i,
			startDate:   time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC),
			km:          50,
			minutes:     40,
			avgSpeedKph: float64(speed),
			whPerKm:     whPerKm,
		})
	}
	return out
}

// epRow 造一趟行程（Wh/km 由 Δ标定续航 × 效率 决定 ⇒ 与服务端口径同源）。
func epRow(id int, km, whPerKm float64, speed int, at time.Time) energyPeriodRow {
	eff := 0.15
	deltaRated := whPerKm * km / 1000.0 / eff
	start := 500.0
	end := start - deltaRated
	return energyPeriodRow{
		driveID:     id,
		startDate:   at,
		km:          epFloat(km),
		minutes:     km / float64(speed) * 60,
		efficiency:  eff,
		startRated:  epFloat(start),
		endRated:    epFloat(end),
		avgSpeedKph: speed,
	}
}

// --------------------------------------------------------------------------
// ① 窗口边界：**钉具体时刻**（不许「差不多这一周」）。
// --------------------------------------------------------------------------

func TestEnergyPeriodWindowPinned(t *testing.T) {
	loc := epLoc(t)
	// 2026-12-10 是周四 ⇒ 自然周的起点 = 2026-12-07（周一）00:00 +08:00。
	now := epAt(2026, time.December, 10, 22, 23, loc)
	got := weekStart(loc, now)
	want := epAt(2026, time.December, 7, 0, 0, loc)
	if !got.Equal(want) {
		t.Fatalf("自然周起点 = %s，期望 %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
	}
	// 周日**属于**同一周（起点仍是周一，不是往后推）。
	sun := epAt(2026, time.December, 13, 23, 59, loc)
	if got := weekStart(loc, sun); !got.Equal(want) {
		t.Fatalf("周日那天的周起点 = %s，期望 %s", got.Format(time.RFC3339), want.Format(time.RFC3339))
	}
	// 本月 = 1 号 00:00（复用 monthStart ⇒ 与充电统计同一套）。
	ms := monthStart(loc, now)
	wantMonth := epAt(2026, time.December, 1, 0, 0, loc)
	if !ms.Equal(wantMonth) {
		t.Fatalf("自然月起点 = %s，期望 %s", ms.Format(time.RFC3339), wantMonth.Format(time.RFC3339))
	}
}

// 未知窗口键 ⇒ **不认**（不默默夹到本周）。
func TestEnergyPeriodWindowKeyWhitelist(t *testing.T) {
	for _, k := range []string{"week", "last_week", "month", "last_month"} {
		if _, ok := energyPeriodWindowSpecByKey(k); !ok {
			t.Fatalf("窗口 %q 应当被认", k)
		}
	}
	for _, k := range []string{"", "year", "7d", "30d", "all"} {
		if _, ok := energyPeriodWindowSpecByKey(k); ok {
			t.Fatalf("窗口 %q 不该被认", k)
		}
	}
}

// --------------------------------------------------------------------------
// ① 之二「上周」窗口：**钉具体时刻**（每周推送靠它报「已经走完的那一周」）。
// --------------------------------------------------------------------------

func TestEnergyPeriodLastWeekWindowPinned(t *testing.T) {
	loc := epLoc(t)
	// 2026-12-10 是周四 ⇒ 本周一 = 2026-12-07、上周一 = 2026-11-30。
	now := epAt(2026, time.December, 10, 22, 23, loc)
	wantStart := epAt(2026, time.November, 30, 0, 0, loc)
	wantEnd := epAt(2026, time.December, 7, 0, 0, loc)
	if got := lastWeekStart(loc, now); !got.Equal(wantStart) {
		t.Fatalf("上周起点 = %s，期望 %s", got.Format(time.RFC3339), wantStart.Format(time.RFC3339))
	}
	if got := lastWeekEnd(loc, now); !got.Equal(wantEnd) {
		t.Fatalf("上周终点 = %s，期望 %s", got.Format(time.RFC3339), wantEnd.Format(time.RFC3339))
	}
	// ⚠️ **终点是固定边界，不是「现在」** ⇒ 窗口不随查询时刻漂（对得上账）。
	spec, ok := energyPeriodWindowSpecByKey("last_week")
	if !ok {
		t.Fatalf("服务端不认 last_week")
	}
	if spec.end == nil {
		t.Fatalf("「上周」必须有固定终点（否则窗口会随查询时刻漂）")
	}
	if got := spec.end(loc, now); !got.Equal(wantEnd) {
		t.Fatalf("窗口定义的终点 = %s，期望 %s", got.Format(time.RFC3339), wantEnd.Format(time.RFC3339))
	}
	if got := spec.start(loc, now); !got.Equal(wantStart) {
		t.Fatalf("窗口定义的起点 = %s，期望 %s", got.Format(time.RFC3339), wantStart.Format(time.RFC3339))
	}
	// 「本周 / 本月」是**进行中**的窗口 ⇒ 终点就是「现在」（end = nil）。
	for _, k := range []string{"week", "month"} {
		s, ok := energyPeriodWindowSpecByKey(k)
		if !ok {
			t.Fatalf("窗口 %q 应当被认", k)
		}
		if s.end != nil {
			t.Fatalf("窗口 %q 是进行中的 ⇒ 不该有固定终点", k)
		}
	}
}

// --------------------------------------------------------------------------
// ① 之三 推送的标题与正文：**服务端渲染**（脚本一个字都不加）。
// --------------------------------------------------------------------------

func TestEnergyPeriodPushTitleAndBody(t *testing.T) {
	loc := epLoc(t)
	ws := epAt(2026, time.November, 30, 0, 0, loc).UTC()
	we := epAt(2026, time.December, 7, 0, 0, loc).UTC()
	out := &EnergyPeriod{
		WindowKey:      "last_week",
		WindowLabel:    appCopyEnergyPeriodLabelLastWeek,
		WindowStart:    ws,
		WindowEnd:      we,
		ServerTimezone: "Asia/Shanghai",
		Summary:        "上周 23 趟 312 公里 · 58 度电",
		ScopeLine:      "结论覆盖 4 趟（≥ 20 公里）",
		Verdict:        "这段时间比同档基线低 3%",
		EffectLine:     "爬升少耗 1.2 度电",
	}
	title, body := renderEnergyPeriodPush("测试车", out, loc)
	if title != "⚡ 测试车 · 上周用车能耗" {
		t.Fatalf("推送标题 = %q", title)
	}
	// 正文里的每一句都是**服务端自己的句子**（逐字透传）。
	for _, want := range []string{out.Summary, out.ScopeLine, out.Verdict, out.EffectLine} {
		if !strings.Contains(body, want) {
			t.Fatalf("推送正文里少了 %q：%q", want, body)
		}
	}
	// 窗口两端也在（**与 ⓘ 里那一句同一句**）。
	if !strings.Contains(body, "窗口：2026-11-30 00:00 ~ 2026-12-07 00:00（Asia/Shanghai）") {
		t.Fatalf("推送正文里没有窗口两端：%q", body)
	}
	// 每行 ≤ 96（ⓘ 的行宽上限；推送正文逐行印在飞书里）。
	for _, line := range strings.Split(body, "\n") {
		if w := copyVisualWidth(line); w > noteLineWidthLimit {
			t.Errorf("推送正文行宽 %d > %d：%q", w, noteLineWidthLimit, line)
		}
	}
	// 标题的**骨架**也要窄（≤ 44 的常驻上限；车名另有其宽度）。
	if w := copyVisualWidth(fmt.Sprintf(appCopyEnergyPeriodTitleTmpl, "车", appCopyEnergyPeriodLabelLastWeek)); w > appCopyWidthLimit {
		t.Errorf("推送标题骨架宽度 %d > %d", w, appCopyWidthLimit)
	}
	// ⚠️ **没有结论时**：正文**不许**出现「0 趟 0 公里」那种像故障的字样
	//    （空窗口的摘要句是服务端给的，但结论句与覆盖句都不该出现）。
	empty := &EnergyPeriod{
		WindowKey:      "last_week",
		WindowLabel:    appCopyEnergyPeriodLabelLastWeek,
		WindowStart:    ws,
		WindowEnd:      we,
		ServerTimezone: "Asia/Shanghai",
		Summary:        "上周 0 趟 0 公里 · 0 度电",
		Caveat:         appCopyEnergyPeriodCaveatNoData,
	}
	_, emptyBody := renderEnergyPeriodPush("测试车", empty, loc)
	// ⚠️ **v0.231.0（实测修正）**：caveat 有**两种** ⇒ 正文要能区分：
	//   ① 确实没有行程 ⇒ 正文**只有**那句说明（不许出现「0 趟」那种像故障的字样）；
	//   ② **开了车但没有一趟 ≥ 20 公里** ⇒ 正文**还要给摘要**
	//      （否则车主只看到「没有可比行程」，看不到「上周开了 12 趟」）。
	short := &EnergyPeriod{
		WindowKey:      "last_week",
		WindowLabel:    appCopyEnergyPeriodLabelLastWeek,
		WindowStart:    ws,
		WindowEnd:      we,
		ServerTimezone: "Asia/Shanghai",
		TotalTrips:     12,
		Summary:        "上周 12 趟 45 公里 · 3 度电",
		Caveat:         appCopyEnergyPeriodCaveatNoTrips,
	}
	_, shortBody := renderEnergyPeriodPush("测试车", short, loc)
	if !strings.Contains(shortBody, short.Summary) {
		t.Fatalf("开了车但没有可比长途时，正文里应有摘要（让车主看到开了多少趟）：%q", shortBody)
	}
	if !strings.Contains(shortBody, appCopyEnergyPeriodCaveatNoTrips) {
		t.Fatalf("正文里应有服务端那句「为什么给不出结论」：%q", shortBody)
	}
	if strings.Contains(shortBody, "结论覆盖") || strings.Contains(shortBody, "这段时间比") {
		t.Fatalf("给不出结论时正文里不该出现结论句：%q", shortBody)
	}
	// 确实没有行程（total_trips = 0）⇒ 正文**不许**带摘要（那会写出「0 趟 0 公里」）。
	if strings.Contains(emptyBody, empty.Summary) {
		t.Fatalf("空窗口的正文不该带摘要（会出现「0 趟 0 公里」）：%q", emptyBody)
	}
	if strings.Contains(emptyBody, "结论覆盖") || strings.Contains(emptyBody, "这段时间比") {
		t.Fatalf("没有结论时正文里出现了结论句：%q", emptyBody)
	}
	if !strings.Contains(emptyBody, appCopyEnergyPeriodCaveatNoData) {
		t.Fatalf("空窗口的正文里没有服务端那句说明：%q", emptyBody)
	}
	if strings.Contains(emptyBody, "0 趟") {
		t.Fatalf("空窗口的正文不该出现「0 趟 0 公里」（像 App 出故障）：%q", emptyBody)
	}
}

// --------------------------------------------------------------------------
// ② 期内偏差：**按里程加权**（不是把各趟百分比平均一遍）。
// --------------------------------------------------------------------------

func TestEnergyPeriodDeltaWeightedByKm(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")

	// 基线池：同速度档（70 km/h ⇒ 落在 60~90 那一档）、Wh/km 恒为 150、共 5 趟
	// ⇒ 样本数 5 ⇒ 刚好够下结论（tripInsightMinVerdictSamples = 5）。
	pool := epPool(150, 5, 70)

	rows := []energyPeriodRow{
		epRow(1, 100, 180, 70, now.Add(-2*time.Hour)), // 高 20%
		epRow(2, 20, 120, 70, now.Add(-4*time.Hour)),  // 低 20%
	}
	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		rows, pool, nil, map[int][2]string{1: {"A", "B"}, 2: {"C", "D"}}, 5)

	if out.ConclusionTrips != 2 {
		t.Fatalf("结论趟数 = %d，期望 2", out.ConclusionTrips)
	}
	// 加权：实际 = (180×100 + 120×20) / 120 = 170；基线 = 150 ⇒ +13.3%
	// ⚠️ **不是** (20% + (−20%)) / 2 = 0 ⇒ 这就是「按里程加权」的意义。
	if out.WhPerKm == nil || math.Abs(*out.WhPerKm-170) > 0.01 {
		t.Fatalf("期内 Wh/km = %v，期望 170", out.WhPerKm)
	}
	if out.BaselineWhPerKm == nil || math.Abs(*out.BaselineWhPerKm-150) > 0.01 {
		t.Fatalf("期内基线 = %v，期望 150", out.BaselineWhPerKm)
	}
	if out.DeltaPct == nil || math.Abs(*out.DeltaPct-13.3333) > 0.01 {
		t.Fatalf("期内偏差 = %v，期望 ≈13.33", out.DeltaPct)
	}
	if out.AboveCount != 1 || out.BelowCount != 1 {
		t.Fatalf("明显费电/省电趟数 = %d/%d，期望 1/1", out.AboveCount, out.BelowCount)
	}
	// 趟列表按差值倒序 ⇒ 最费的在前。
	if len(out.Trips) != 2 || out.Trips[0].DriveID != 1 {
		t.Fatalf("趟列表没按差值倒序：%+v", out.Trips)
	}
	if !out.Trips[0].OverThreshold || out.Trips[1].OverThreshold {
		t.Fatalf("「明显费电」标记错了：%+v", out.Trips)
	}
	// 结论句与服务端渲染一致（不是「这趟…」⇒ 那是单趟那张卡的句子）。
	if out.Verdict == "" || !strings.Contains(out.Verdict, "这段时间") {
		t.Fatalf("期内结论句不对：%q", out.Verdict)
	}
	// 每趟的结论句 = **同一个渲染器** ⇒ 与单趟复盘逐字相同。
	if out.Trips[0].Verdict != tripInsightVerdict(20, false, 0) {
		t.Fatalf("趟结论句与服务端渲染器不一致：%q", out.Trips[0].Verdict)
	}
}

// --------------------------------------------------------------------------
// ③ 短途（< 20 公里）：**不进结论**，但**必须明说**。
// --------------------------------------------------------------------------

func TestEnergyPeriodShortTripsDisclosedNotSilentlyDropped(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")
	pool := epPool(150, 5, 70)

	rows := []energyPeriodRow{
		epRow(1, 100, 180, 70, now.Add(-2*time.Hour)), // 长途 ⇒ 进结论
		epRow(2, 8, 400, 70, now.Add(-3*time.Hour)),   // 短途 ⇒ 不进结论
	}
	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		rows, pool, nil, nil, 5)

	if out.ShortTrips != 1 {
		t.Fatalf("短途趟数 = %d，期望 1", out.ShortTrips)
	}
	if math.Abs(out.ShortKm-8) > 0.01 {
		t.Fatalf("短途里程 = %v，期望 8", out.ShortKm)
	}
	// 度数 = Wh/km × 公里 ÷ 1000 = 400 × 8 ÷ 1000 = 3.2 度。
	if out.ShortKwh == nil || math.Abs(*out.ShortKwh-3.2) > 0.05 {
		t.Fatalf("短途度数 = %v，期望 ≈3.2", out.ShortKwh)
	}
	if out.ConclusionTrips != 1 {
		t.Fatalf("短途混进结论范围了：结论趟数 = %d", out.ConclusionTrips)
	}
	// ⚠️ **不许默默不报** ⇒ 口径说明里必须写清短途被排除了。
	if !strings.Contains(out.Note, "短途") || !strings.Contains(out.Note, "未纳入结论") {
		t.Fatalf("口径说明里没有明说短途被排除：%q", out.Note)
	}
	// 总里程/总度数**含**短途（那是事实）⇒ 用户对得上账。
	if math.Abs(out.TotalKm-108) > 0.01 {
		t.Fatalf("总里程 = %v，期望 108（含短途）", out.TotalKm)
	}
	// 总度数 = 18（长途）+ 3.2（短途）= 21.2 度。
	if out.TotalKwh == nil || math.Abs(*out.TotalKwh-21.2) > 0.05 {
		t.Fatalf("总度数 = %v，期望 ≈21.2（含短途）", out.TotalKwh)
	}
}

// --------------------------------------------------------------------------
// ④ 「不知道」也必须说出来：算不出度数 / 样本不足 / Wh/km 超区间。
// --------------------------------------------------------------------------

func TestEnergyPeriodUnknownsAreCounted(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")

	// ① 缺标定续航 ⇒ 算不出度数（unmeasured）。
	noRated := epRow(1, 100, 180, 70, now.Add(-2*time.Hour))
	noRated.startRated = nil
	noRated.endRated = nil

	// ② Wh/km 超区间（[50,400]）⇒ 长途但算不出可比 Wh/km。
	tooHigh := epRow(2, 100, 900, 70, now.Add(-3*time.Hour))

	// ③ 同档样本不足（池里只有 3 趟 < 5）⇒ 不下结论。
	thinPool := epPool(150, 3, 70)
	thin := epRow(3, 100, 180, 70, now.Add(-4*time.Hour))

	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		[]energyPeriodRow{noRated, tooHigh, thin}, thinPool, nil, nil, 5)

	if out.UnmeasuredTrips != 1 {
		t.Fatalf("算不出度数的趟数 = %d，期望 1", out.UnmeasuredTrips)
	}
	if out.NoWhTrips != 1 {
		t.Fatalf("Wh/km 超区间的趟数 = %d，期望 1", out.NoWhTrips)
	}
	if out.FewSampleTrips != 1 {
		t.Fatalf("样本不足的趟数 = %d，期望 1", out.FewSampleTrips)
	}
	if out.ConclusionTrips != 0 || out.Verdict != "" || out.DeltaPct != nil {
		t.Fatalf("不该下结论：%+v", out)
	}
	if out.Caveat == "" {
		t.Fatalf("没有结论时必须明说（caveat）")
	}
	// 口径说明里也要写出来（ⓘ）。
	if !strings.Contains(out.Note, "算不出度数") {
		t.Fatalf("口径说明里没有写「算不出度数」：%q", out.Note)
	}
}

func TestEnergyPeriodCaveatWhenNoTrips(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")
	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		nil, nil, nil, nil, 5)
	if out.Caveat != appCopyEnergyPeriodCaveatNoData {
		t.Fatalf("caveat = %q，期望 %q", out.Caveat, appCopyEnergyPeriodCaveatNoData)
	}
	if out.Summary == "" {
		t.Fatalf("摘要句不该为空")
	}
}

// --------------------------------------------------------------------------
// ⑧ 一个事实只算一次：短途里**算不出度数**的趟，既进「短途」也进「算不出度数」
//
//	⇒ 但**不能**被重复计（否则用户对不上账）。
// --------------------------------------------------------------------------

func TestEnergyPeriodShortWithoutEnergyCountedOnce(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")
	pool := epPool(150, 5, 70)

	// 短途且没有标定续航 ⇒ 度数算不出来。
	shortNoEnergy := epRow(2, 8, 400, 70, now.Add(-3*time.Hour))
	shortNoEnergy.startRated = nil
	shortNoEnergy.endRated = nil

	rows := []energyPeriodRow{
		epRow(1, 100, 180, 70, now.Add(-2*time.Hour)), // 长途 ⇒ 进结论
		shortNoEnergy, // 短途 ⇒ 不进结论、度数也算不出
	}
	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		rows, pool, nil, nil, 5)

	if out.ShortTrips != 1 {
		t.Fatalf("短途趟数 = %d，期望 1", out.ShortTrips)
	}
	if out.ShortUnmeasuredTrips != 1 {
		t.Fatalf("短途里算不出度数的趟数 = %d，期望 1", out.ShortUnmeasuredTrips)
	}
	if out.UnmeasuredTrips != 1 {
		t.Fatalf("算不出度数的趟数 = %d，期望 1（只算一次）", out.UnmeasuredTrips)
	}
	if out.ShortKwh != nil {
		t.Fatalf("短途里那趟没有度数 ⇒ short_kwh 不该有数：%v", *out.ShortKwh)
	}
	// 口径说明要说清「上面的度数不含它们」。
	if !strings.Contains(out.Note, "算不出度数") || !strings.Contains(out.Note, "不含它们") {
		t.Fatalf("口径说明里没有写清「算不出度数 ⇒ 度数不含它们」：%q", out.Note)
	}
}

// --------------------------------------------------------------------------
// ⑨ 时间窗的**标签由服务端下发**（App 不自己写「本周/本月」）＋ 结论覆盖范围。
// --------------------------------------------------------------------------

func TestEnergyPeriodWindowsAndScopeLine(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")
	pool := epPool(150, 5, 70)
	rows := []energyPeriodRow{
		epRow(1, 100, 180, 70, now.Add(-2*time.Hour)),
		epRow(2, 90, 170, 70, now.Add(-3*time.Hour)),
	}
	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		rows, pool, nil, nil, 3)

	// 四个窗口都要给，**标签逐字来自服务端**。
	if len(out.Windows) != 4 {
		t.Fatalf("时间窗个数 = %d，期望 4", len(out.Windows))
	}
	if out.Windows[0].Key != "week" || out.Windows[0].Label != appCopyEnergyPeriodLabelWeek {
		t.Fatalf("第一个时间窗 = %+v", out.Windows[0])
	}
	if out.Windows[1].Key != "last_week" || out.Windows[1].Label != appCopyEnergyPeriodLabelLastWeek {
		t.Fatalf("第二个时间窗 = %+v", out.Windows[1])
	}
	if out.Windows[2].Key != "month" || out.Windows[2].Label != appCopyEnergyPeriodLabelMonth {
		t.Fatalf("第三个时间窗 = %+v", out.Windows[2])
	}
	if out.Windows[3].Key != "last_month" || out.Windows[3].Label != appCopyChargeCostLabelLastMonth {
		t.Fatalf("第四个时间窗 = %+v", out.Windows[3])
	}
	// 结论覆盖范围：2 趟进结论 ⇒ 一句话说清（免得把「窗口内全部趟」当成「都进了结论」）。
	if out.ScopeLine != "结论覆盖 2 趟（≥ 20 公里）" {
		t.Fatalf("结论覆盖范围句 = %q", out.ScopeLine)
	}
	// 没有结论 ⇒ 不给那句（不许显示「结论覆盖 0 趟」这种像故障的字样）。
	empty := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		nil, pool, nil, nil, 3)
	if empty.ScopeLine != "" {
		t.Fatalf("没有结论时不该给覆盖范围句：%q", empty.ScopeLine)
	}
}

// --------------------------------------------------------------------------
// ⑤ 结论句的分支（与服务端渲染器同款）。
// --------------------------------------------------------------------------

func TestEnergyPeriodVerdictBranches(t *testing.T) {
	cases := []struct {
		delta float64
		climb bool
		want  string
	}{
		{20, false, "这段时间比同档基线高 20%"},
		{20, true, "这段时间比同档基线高 20%，多爬约 300 米"},
		{-15, false, "这段时间比同档基线低 15%"},
		{1, false, "这段时间与同档基线差不多（1%）"},
	}
	for _, c := range cases {
		got := energyPeriodVerdict(c.delta, c.climb, 300)
		if got != c.want {
			t.Fatalf("energyPeriodVerdict(%v, %v) = %q，期望 %q", c.delta, c.climb, got, c.want)
		}
	}
}

// ⚠️ **v0.230.0 实测修正**：爬升那半句只在**说得通**时才出现。
//
// 根因：原来按「**能量差**的符号」选词（多爬 / 少爬）⇒ 实测「少爬 408 米」
// 也印成「多爬约 408 米」⇒ 与同一屏的归因句「下坡回充多约 4.6 度」自相矛盾 ⇒ 假事实。
// ⇒ 现在按「**爬升偏差与能量偏差同向**才说那半句」来钉。
func TestEnergyPeriodVerdictClimbClauseDirection(t *testing.T) {
	cases := []struct {
		delta  float64
		climb  bool
		meters float64
		want   string
	}{
		// 费电 ＋ 多爬 ⇒ 那半句说得通 ⇒ 说它。
		{3.84, true, 408, "这段时间比同档基线高 4%，多爬约 408 米"},
		// ⚠️ 费电 ＋ **少爬** ⇒ 说不通 ⇒ **不说**（实测踩到的那一条）。
		{3.84, true, -408, "这段时间比同档基线高 4%"},
		// 省电 ＋ 少爬 ⇒ 说得通 ⇒ 说它。
		{-3.84, true, -408, "这段时间比同档基线低 4%，少爬约 408 米"},
		// 省电 ＋ 多爬 ⇒ 说不通 ⇒ 不说。
		{-3.84, true, 408, "这段时间比同档基线低 4%"},
	}
	for _, c := range cases {
		got := energyPeriodVerdict(c.delta, c.climb, c.meters)
		if got != c.want {
			t.Errorf("energyPeriodVerdict(%v, %v, %v) = %q，期望 %q",
				c.delta, c.climb, c.meters, got, c.want)
		}
	}
}

// ⑥ 返回趟数上限（别把手机变表格）。
func TestEnergyPeriodTripsLimit(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")
	pool := epPool(150, 5, 70)
	rows := []energyPeriodRow{
		epRow(1, 100, 180, 70, now.Add(-2*time.Hour)),
		epRow(2, 90, 170, 70, now.Add(-3*time.Hour)),
		epRow(3, 80, 160, 70, now.Add(-4*time.Hour)),
	}
	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		rows, pool, nil, nil, 2)
	if len(out.Trips) != 2 {
		t.Fatalf("返回趟数 = %d，期望 2", len(out.Trips))
	}
	if out.ConclusionTrips != 3 {
		t.Fatalf("结论趟数 = %d，期望 3（趟数上限只管返回几趟，不改结论范围）", out.ConclusionTrips)
	}
}

// --------------------------------------------------------------------------
// ⑦ 宽度：常驻 ≤ 44、ⓘ 每行 ≤ 96（极端值渲染）。
// --------------------------------------------------------------------------

func TestEnergyPeriodNoteWidth(t *testing.T) {
	// 常驻（≤ 44）
	for _, s := range []string{
		fmt.Sprintf(appCopyEnergyPeriodSummaryTmpl, appCopyEnergyPeriodLabelWeek, 999, 9999, 9999),
		fmt.Sprintf(appCopyEnergyPeriodSummaryHotTmpl, appCopyEnergyPeriodLabelWeek, 999, 9999, 9999, 999),
		fmt.Sprintf(appCopyEnergyPeriodSummaryCoolTmpl, appCopyEnergyPeriodLabelMonth, 999, 9999, 9999, 999),
		fmt.Sprintf(appCopyEnergyPeriodHighTmpl, 999),
		fmt.Sprintf(appCopyEnergyPeriodLowTmpl, 999),
		fmt.Sprintf(appCopyEnergyPeriodEvenTmpl, 999),
		fmt.Sprintf(appCopyEnergyPeriodHighClimbTmpl, 999, 9999),
		fmt.Sprintf(appCopyEnergyPeriodLowClimbTmpl, 999, 9999),
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("常驻文案宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
	// ⓘ（每行 ≤ 96）
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	st := &energyPeriodStats{
		shortTrips: 999, shortKm: 9999,
		fewSample: 999, noBaseline: 999, noWh: 999, unmeasured: 999,
	}
	note := energyPeriodNote(now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai", st, 999)
	for _, line := range strings.Split(note, "\n") {
		if w := copyVisualWidth(line); w > noteLineWidthLimit {
			t.Errorf("口径行宽度 %d > %d：%q", w, noteLineWidthLimit, line)
		}
	}
}

// --------------------------------------------------------------------------
// ⑩ **没跑完的行程记录**（v0.240.0 修的那个 500 的根因）
//
// ⚠️ **背景**：TeslaMate 在车一动时就先建一行 drives 记录（里程 / 时长 / 标定续航
//    **全为 NULL**），等这趟跑完才回填 ⇒ 任何「窗口里含这趟还没跑完」的查询，
//    以前都会把 NULL 里程扫进非空目标 ⇒ `can't scan into dest[2]: cannot scan NULL into *float64` ⇒ **整个端点 500**。
//    ⇒ `last_week` 正常（固定边界 ⇒ 不含进行中的记录）⇒ `week` / `month` 500。
//
// ⇒ 纪律：**不许把 NULL 当 0 填进去**（那是把「不知道」说成「0」⇒ 结论失真）。
// --------------------------------------------------------------------------

// epFakeScanner 模拟驱动的扫描行为：**NULL → 目标指针置 nil**（pgx 对 **float64 的行为）。
type epFakeScanner struct {
	values []any // 每一列的值（nil = SQL 的 NULL）
	err    error
}

func (s *epFakeScanner) Scan(dest ...any) error {
	if s.err != nil {
		return s.err
	}
	if len(dest) != len(s.values) {
		return fmt.Errorf("列数对不上：%d 个目标 / %d 列", len(dest), len(s.values))
	}
	for i, d := range dest {
		switch p := d.(type) {
		case *int:
			*p = s.values[i].(int)
		case *float64:
			*p = s.values[i].(float64)
		case **float64:
			if s.values[i] == nil {
				*p = nil
			} else {
				v := s.values[i].(float64)
				*p = &v
			}
		case *time.Time:
			*p = s.values[i].(time.Time)
		default:
			return fmt.Errorf("没实现的扫描目标 %T", d)
		}
	}
	return nil
}

// epIncompleteRowValues 一行「还没跑完」的记录：里程 / 标定续航**全是 NULL**。
func epIncompleteRowValues(at time.Time) []any {
	return []any{737, at, nil, 0.0, 0.0, 0.0, nil, nil, 0.146, 0}
}

// 扫描层：NULL 里程**不许**把这一行炸掉（以前就是在这里 500 的）。
func TestEnergyPeriodScanSurvivesNullDistance(t *testing.T) {
	at := time.Date(2026, 12, 13, 11, 21, 45, 0, time.UTC)
	row, err := scanEnergyPeriodRow(&epFakeScanner{values: epIncompleteRowValues(at)})
	if err != nil {
		t.Fatalf("NULL 里程不该让扫描失败：%v", err)
	}
	if row.km != nil {
		t.Fatalf("里程应当是「没有」（nil），不该被填成 %v", *row.km)
	}
	if row.driveID != 737 {
		t.Fatalf("行程 id = %d，期望 737", row.driveID)
	}
}

// 分类层：**没里程的行不是一趟行程** ⇒ 不进趟数 / 里程 / 度数，但要**报出来**。
func TestEnergyPeriodIncompleteRowIsNotAFabricatedTrip(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")
	at := now.Add(-2 * time.Hour).UTC()

	row, err := scanEnergyPeriodRow(&epFakeScanner{values: epIncompleteRowValues(at)})
	if err != nil {
		t.Fatalf("扫描失败：%v", err)
	}
	st := classifyEnergyPeriod([]energyPeriodRow{row}, nil, nil)
	if st.totalTrips != 0 {
		t.Fatalf("没跑完的记录不该算一趟：totalTrips = %d", st.totalTrips)
	}
	if st.totalKm != 0 {
		t.Fatalf("没跑完的记录不该贡献里程：totalKm = %v", st.totalKm)
	}
	if st.incomplete != 1 {
		t.Fatalf("未完成记录数 = %d，期望 1", st.incomplete)
	}

	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		[]energyPeriodRow{row}, nil, nil, nil, 5)
	if out.TotalTrips != 0 || out.TotalKm != 0 {
		t.Fatalf("结论里也不该出现这趟：total_trips=%d total_km=%v", out.TotalTrips, out.TotalKm)
	}
	if out.TotalKwh != nil {
		t.Fatalf("没有能量可测的趟 ⇒ total_kwh 必须是「没有」（nil），不该是 %v", *out.TotalKwh)
	}
	if out.Verdict != "" || out.DeltaPct != nil {
		t.Fatalf("没有可比样本 ⇒ 不该下结论：%+v", out)
	}
	if out.IncompleteRecords != 1 {
		t.Fatalf("未完成记录数没透出：incomplete_records = %d", out.IncompleteRecords)
	}
	// ⚠️ 明明有记录（只是还没跑完）⇒ **不许**说成「这段时间还没有行程记录」。
	if out.Caveat != fmt.Sprintf(appCopyEnergyPeriodCaveatIncompleteTmpl, 1) {
		t.Fatalf("caveat = %q，期望 %q", out.Caveat,
			fmt.Sprintf(appCopyEnergyPeriodCaveatIncompleteTmpl, 1))
	}
	if !strings.Contains(out.Note, "未完成") {
		t.Fatalf("口径说明里没有明说「未完成」：%q", out.Note)
	}
}

// 有正常行程时：**未完成的记录不许混进事实里**（也不许把 0 公里加进总里程）。
func TestEnergyPeriodIncompleteRowAlongsideNormalTrips(t *testing.T) {
	loc := epLoc(t)
	now := epAt(2026, time.December, 10, 22, 23, loc)
	spec, _ := energyPeriodWindowSpecByKey("week")
	pool := epPool(150, 5, 70)

	incomplete, err := scanEnergyPeriodRow(&epFakeScanner{values: epIncompleteRowValues(now.Add(-time.Hour).UTC())})
	if err != nil {
		t.Fatalf("扫描失败：%v", err)
	}
	normal := epRow(1, 100, 180, 70, now.Add(-2*time.Hour))

	out := buildEnergyPeriod(spec, now.Add(-72*time.Hour).UTC(), now.UTC(), loc, "Asia/Shanghai",
		[]energyPeriodRow{normal, incomplete}, pool, nil, nil, 5)

	if out.TotalTrips != 1 {
		t.Fatalf("趟数 = %d，期望 1（未完成的那条不算一趟）", out.TotalTrips)
	}
	if math.Abs(out.TotalKm-100) > 0.01 {
		t.Fatalf("总里程 = %v，期望 100（不许把未完成那条当 0 公里混进来）", out.TotalKm)
	}
	if out.IncompleteRecords != 1 {
		t.Fatalf("未完成记录数 = %d，期望 1", out.IncompleteRecords)
	}
	if out.ConclusionTrips != 1 {
		t.Fatalf("结论趟数 = %d，期望 1", out.ConclusionTrips)
	}
	// 事实（总度数）只算能量可测的趟。
	wantKwh := 180.0 * 100 / 1000.0
	if out.TotalKwh == nil || math.Abs(*out.TotalKwh-wantKwh) > 0.05 {
		t.Fatalf("总度数 = %v，期望 ≈%v", out.TotalKwh, wantKwh)
	}
}

// 扫描层：**每一列都是 NULL** 的行也不该炸（防御：别再冒出第二个 500）。
func TestEnergyPeriodScanSurvivesAllNullColumns(t *testing.T) {
	at := time.Date(2026, 12, 13, 11, 21, 45, 0, time.UTC)
	row, err := scanEnergyPeriodRow(&epFakeScanner{values: []any{1, at, nil, 0.0, 0.0, 0.0, nil, nil, 0.0, 0}})
	if err != nil {
		t.Fatalf("全 NULL 的行不该让扫描失败：%v", err)
	}
	if row.km != nil {
		t.Fatalf("里程应当是 nil")
	}
	st := classifyEnergyPeriod([]energyPeriodRow{row}, nil, nil)
	if st.totalTrips != 0 || st.incomplete != 1 {
		t.Fatalf("分类不对：totalTrips=%d incomplete=%d", st.totalTrips, st.incomplete)
	}
}

// SQL 侧：**列数与扫描目标一一对应**；且**不许**把 NULL 里程 COALESCE 成 0。
//
// ⚠️ 这是「不许把 NULL 当 0 填进去」的**机检**：谁想用 COALESCE(d.distance, 0)
//
//	把这个坑糊过去 ⇒ 这条单测当场报红。
func TestEnergyPeriodSQLColumnsMatchScanTargets(t *testing.T) {
	cols := epSelectColumns(sqlEnergyPeriodTrips)
	targets := energyPeriodScanTargets(&energyPeriodRow{})
	if len(cols) != len(targets) {
		t.Fatalf("SQL 的列数 = %d，扫描目标数 = %d ⇒ 两边对不上（改了 SQL 就要改扫描顺序）",
			len(cols), len(targets))
	}
	// 里程列（index 2）：必须**保持可空**（不许 COALESCE 成 0）。
	kmCol := cols[2]
	if strings.Contains(strings.ToUpper(kmCol), "COALESCE") {
		t.Fatalf("里程列不许被 COALESCE 兜住（那会把「没有里程」说成「0 公里」）：%q", kmCol)
	}
	if !strings.Contains(kmCol, "d.distance") {
		t.Fatalf("里程列不是 d.distance？%q", kmCol)
	}
	// 扫描目标必须是**可空指针**（**float64）⇒ NULL 才进得来。
	if reflect.TypeOf(targets[2]).Elem().Kind() != reflect.Ptr {
		t.Fatalf("里程的扫描目标必须是可空指针（指针套指针），当前是 %T", targets[2])
	}
	// 平均车速那列：**距离为 NULL 时不能算出 NULL**（否则又是 dest[N] 那个 500）。
	speedCol := cols[9]
	if !strings.Contains(speedCol, "d.distance IS NOT NULL") {
		t.Fatalf("平均车速那列必须挡住 NULL 距离：%q", speedCol)
	}
	// 效率（cars.efficiency 可空）：要么 SQL 兜住，要么扫描成可空指针。
	effCol := cols[8]
	effPtr := reflect.TypeOf(targets[8]).Elem().Kind() == reflect.Ptr
	if !strings.Contains(strings.ToUpper(effCol), "COALESCE") && !effPtr {
		t.Fatalf("效率列既没被 COALESCE 兜住、也没扫成可空指针：%q", effCol)
	}
}

// epSelectColumns 把 SELECT 那一段按**顶层逗号**拆开（括号里的逗号不算）。
func epSelectColumns(sqlText string) []string {
	s := strings.TrimSpace(sqlText)
	up := strings.ToUpper(s)
	i := strings.Index(up, "SELECT")
	j := strings.Index(up, "FROM")
	if i < 0 || j < 0 || j <= i {
		return nil
	}
	body := s[i+len("SELECT") : j]
	cols := []string{}
	cur := strings.Builder{}
	depth := 0
	for _, c := range body {
		switch c {
		case '(':
			depth++
			cur.WriteRune(c)
		case ')':
			depth--
			cur.WriteRune(c)
		case ',':
			if depth == 0 {
				cols = append(cols, strings.TrimSpace(cur.String()))
				cur.Reset()
			} else {
				cur.WriteRune(c)
			}
		default:
			cur.WriteRune(c)
		}
	}
	if last := strings.TrimSpace(cur.String()); last != "" {
		cols = append(cols, last)
	}
	return cols
}
