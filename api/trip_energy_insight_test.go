package main

import (
	"math"
	"testing"
)

// ⚠️ **v0.228.0**：「这一趟为什么费电」的单测。
//
// 判据：① 标定续航**没降** ⇒ 算不出 Wh/km（不给数，不编）；
// ② 基线**排除这一趟本身**（否则自己拉高/拉低自己的基线）；
// ③ 样本不足 ⇒ **不给基线**；
// ④ 爬升归因 = 标定系数 × 与该档**典型坡度**之差（delta 口径）；
// ⑤ 结论句**服务端渲染**且宽度受管。

func insightPtrF(v float64) *float64 { return &v }

func TestTripInsightWhPerKm(t *testing.T) {
	// 正常：(400-300) × 0.16 × 1000 / 50 = 320 Wh/km
	w, ok := tripInsightWhPerKm(50, insightPtrF(400), insightPtrF(300), 0.16)
	if !ok {
		t.Fatal("正常行程应算出 Wh/km")
	}
	if math.Abs(w-320) > 0.001 {
		t.Fatalf("Wh/km 应是 320，实际 %v", w)
	}
	// ⚠️ 标定续航**不降反升** ⇒ 算不出来（负数没有意义）。
	if _, ok := tripInsightWhPerKm(50, insightPtrF(300), insightPtrF(320), 0.16); ok {
		t.Fatal("标定续航不降时不该给 Wh/km")
	}
	// 里程为 0 ⇒ 不给数。
	if _, ok := tripInsightWhPerKm(0, insightPtrF(400), insightPtrF(300), 0.16); ok {
		t.Fatal("里程为 0 时不该给 Wh/km")
	}
	// 超出合理区间 ⇒ 不给数。
	if _, ok := tripInsightWhPerKm(50, insightPtrF(1000), insightPtrF(300), 0.16); ok {
		t.Fatal("Wh/km 超出合理区间时不该给数")
	}
}

func TestTripInsightBaselineExcludesThisDrive(t *testing.T) {
	rows := []climbCalibRow{
		{driveID: 1, avgSpeedKph: 70, whPerKm: 100},
		{driveID: 2, avgSpeedKph: 70, whPerKm: 120},
		{driveID: 3, avgSpeedKph: 70, whPerKm: 300},  // ← 这一趟自己
		{driveID: 4, avgSpeedKph: 100, whPerKm: 200}, // ← 别的速度档
	}
	base, ok := tripInsightBaselineFor(rows, 3, 70)
	if !ok {
		t.Fatal("同档有 2 个样本，应给出基线")
	}
	if base.Samples != 2 {
		t.Fatalf("基线样本应是 2（排除这一趟 ＋ 排除别的档），实际 %d", base.Samples)
	}
	if math.Abs(base.WhPerKm-110) > 0.001 {
		t.Fatalf("基线应是 100/120 的中位数 110，实际 %v", base.WhPerKm)
	}
	if base.MinKph != 60 || base.MaxKph != 90 {
		t.Fatalf("基线档位应是 60~90，实际 %d~%d", base.MinKph, base.MaxKph)
	}
}

func TestTripInsightBaselineNeedsTwoSamples(t *testing.T) {
	rows := []climbCalibRow{{driveID: 1, avgSpeedKph: 70, whPerKm: 100}}
	if _, ok := tripInsightBaselineFor(rows, 2, 70); ok {
		t.Fatal("样本不足时不该给基线（中位数不可信）")
	}
}

func TestTripInsightClimbAttribution(t *testing.T) {
	model := &ClimbModel{
		Basis:          "calib_net",
		CUpCalibNet:    0.064,
		CRegenCalibNet: 0.032,
		TypicalGrade: []TypicalGrade{
			{MinKph: 60, MaxKph: 90, GradeUpTyp: 4.0, GradeDownTyp: 3.5, N: 10},
		},
	}
	tUp, tDown, dUp, dDown, extra, extraM, ok := tripInsightClimb(model, 60, 90, 6.0, 3.5, 100)
	if !ok {
		t.Fatal("档位与典型坡度都在 ⇒ 应给出归因")
	}
	if math.Abs(tUp-4.0) > 0.001 || math.Abs(tDown-3.5) > 0.001 {
		t.Fatalf("该档典型坡度应是 4.0 / 3.5，实际 %v / %v", tUp, tDown)
	}
	if math.Abs(dUp-2.0) > 0.001 || math.Abs(dDown-0.0) > 0.001 {
		t.Fatalf("Δ坡度应是 +2.0 / 0，实际 %v / %v", dUp, dDown)
	}
	if math.Abs(extra-0.128) > 0.0001 {
		t.Fatalf("归因应是 0.064×2.0 = 0.128 Wh/km，实际 %v", extra)
	}
	if math.Abs(extraM-200) > 0.001 {
		t.Fatalf("折算成米应是 2.0×100 = 200，实际 %v", extraM)
	}
	// 口径不对（Basis 不是 calib_net）⇒ 不给归因。
	bad := *model
	bad.Basis = "gross"
	if _, _, _, _, _, _, ok := tripInsightClimb(&bad, 60, 90, 6.0, 3.5, 100); ok {
		t.Fatal("非标定法口径不该给归因")
	}
	// ⚠️ **末档**（130 km/h 以上）：模型里 MaxKph=0（开区间），基线那边是 2147483647
	//   ⇒ 两边不归一化就永远匹配不上。
	last := &ClimbModel{
		Basis:          "calib_net",
		CUpCalibNet:    0.064,
		CRegenCalibNet: 0.032,
		TypicalGrade: []TypicalGrade{
			{MinKph: 130, MaxKph: 0, GradeUpTyp: 1.0, GradeDownTyp: 1.0, N: 5},
		},
	}
	if _, _, _, _, _, _, ok := tripInsightClimb(last, 130, consumptionMaxKph, 3.0, 1.0, 50); !ok {
		t.Fatal("末档（130 km/h 以上）应能匹配上")
	}
}

func TestTripInsightVerdict(t *testing.T) {
	// ⚠️ **v0.230.0 就地订正**：原来这里断言「偏低时一律「少爬约 N 米」」
	//    ⇒ 那条断言**把「按能量差的符号选词」这个 bug 写进了测试**
	//    （extraMeters = +40 是**多爬** 40 米，却要求印成「少爬」）
	//    ⇒ 现在按「**爬升偏差与能量偏差同向**才说那半句」来钉。
	if v := tripInsightVerdict(12, true, 93); v != "这趟偏费电：比同档基线高 12%，多爬约 93 米" {
		t.Fatalf("偏高且爬升多时的结论句不对：%q", v)
	}
	// 省电 ＋ **少爬** ⇒ 那半句说得通（少爬 ⇒ 省电）⇒ 说它。
	if v := tripInsightVerdict(-8, true, -40); v != "这趟偏省电：比同档基线低 8%，少爬约 40 米" {
		t.Fatalf("偏低且爬升少时的结论句不对：%q", v)
	}
	// ⚠️ 省电 ＋ **多爬** ⇒ 那半句**说不通**（多爬怎么会省电？）⇒ **不说它**
	//    （原来这里印「少爬约 40 米」⇒ 事实是反的 ⇒ 假事实）。
	if v := tripInsightVerdict(-8, true, 40); v != "这趟偏省电：比同档基线低 8%" {
		t.Fatalf("省电却多爬 ⇒ 不该带爬升半句：%q", v)
	}
	// ⚠️ 费电 ＋ **少爬** ⇒ 同理**不说那半句**（原来印「多爬约 N 米」⇒ 说反了）。
	if v := tripInsightVerdict(12, true, -93); v != "这趟偏费电：比同档基线高 12%" {
		t.Fatalf("费电却少爬 ⇒ 不该带爬升半句：%q", v)
	}
	if v := tripInsightVerdict(1, false, 0); v != "这趟与同档基线差不多（1%）" {
		t.Fatalf("差不多时的结论句不对：%q", v)
	}
	// 爬升差异太小 ⇒ 不带「多爬约」那半句（避免说没有意义的话）。
	if v := tripInsightVerdict(12, false, 3); v != "这趟偏费电：比同档基线高 12%" {
		t.Fatalf("不该带爬升半句：%q", v)
	}
}

func TestTripInsightEffectLine(t *testing.T) {
	// 0.128 Wh/km × 100 km = 12.8 Wh = 0.0128 度 ⇒ 太小 ⇒ 不给这句。
	if s := tripInsightEffectLine(0.128, 100); s != "" {
		t.Fatalf("太小不该给归因句：%q", s)
	}
	if s := tripInsightEffectLine(9.0, 100); s != "爬升多耗约 0.9 度" {
		t.Fatalf("归因句不对：%q", s)
	}
	if s := tripInsightEffectLine(-9.0, 100); s != "下坡回充多约 0.9 度" {
		t.Fatalf("归因句不对：%q", s)
	}
}

func TestTripInsightBucketRange(t *testing.T) {
	lo, hi, ok := tripInsightBucketRange(70)
	if !ok || lo != 60 || hi != 90 {
		t.Fatalf("70 km/h 应落在 60~90，实际 %d~%d（ok=%v）", lo, hi, ok)
	}
	lo, hi, ok = tripInsightBucketRange(200)
	if !ok || lo != 130 || hi != consumptionMaxKph {
		t.Fatalf("200 km/h 应落在末档，实际 %d~%d", lo, hi)
	}
}
