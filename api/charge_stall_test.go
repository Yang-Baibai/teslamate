package main

import (
	"strings"
	"testing"
	"time"
)

// ⚠️ **v0.222.0**：「充电停住了」那条判定的单测。
//
// 判据是**七个条件缺一不可**（见 api/charge_stall.go 顶部）⇒
// 这里逐条把某个条件改坏 ⇒ 必须**都不判**（宁可不说，也不说错）。

// stallTestFacts 一份「确实停住了」的事实。
func stallTestFacts(now time.Time) ChargeStallFacts {
	latched := true
	notScheduled := false
	zeroKW := 0
	soc := 62
	added := 18.4
	lastCharging := now.Add(-12 * time.Minute)
	lastSample := now.Add(-2 * time.Minute)
	return ChargeStallFacts{
		ActiveCharging: true,
		FleetState:     ChargeStateStopped,
		FleetFresh:     true,
		PortLatched:    &latched,
		ScheduledPend:  &notScheduled,
		LastChargingAt: &lastCharging,
		LastSampleAt:   &lastSample,
		LastSampleKW:   &zeroKW,
		Now:            now,
		Soc:            &soc,
		EnergyAdded:    &added,
	}
}

// TestEvaluateChargeStallDetects 正常那一条：判「interrupted」，事实齐全。
func TestEvaluateChargeStallDetects(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	got := EvaluateChargeStall(stallTestFacts(now))
	if !got.Stalled {
		t.Fatalf("该判成停住了，实际没判：%+v", got)
	}
	if got.Outcome != OutcomeInterrupted {
		t.Fatalf("结局应是 %s，实际 %s", OutcomeInterrupted, got.Outcome)
	}
	if got.Verdict != appCopyStallInterrupted {
		t.Fatalf("结论词应是服务端那一份，实际 %q", got.Verdict)
	}
	if got.Minutes != 12 {
		t.Fatalf("停了 12 分钟，实际 %d", got.Minutes)
	}
	if got.Since == nil {
		t.Fatalf("该给「从什么时候停的」")
	}
	// 事实行：分钟 / 电量 / 充入量，一样都不许少。
	for _, want := range []string{"12", "62", "18.4"} {
		if !strings.Contains(got.Detail, want) {
			t.Fatalf("事实行缺 %q：%q", want, got.Detail)
		}
	}
	if got.Advice == "" {
		t.Fatalf("该给用户一句「下一步」")
	}
}

// TestEvaluateChargeStallNoPower 车端说「桩没供电」⇒ 另一个结局值。
func TestEvaluateChargeStallNoPower(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	f := stallTestFacts(now)
	f.FleetState = ChargeStateNoPower
	got := EvaluateChargeStall(f)
	if !got.Stalled {
		t.Fatalf("该判成停住了")
	}
	if got.Outcome != OutcomeNoPower {
		t.Fatalf("结局应是 %s，实际 %s", OutcomeNoPower, got.Outcome)
	}
	if got.Verdict != appCopyStallNoPower {
		t.Fatalf("结论词应是 %q，实际 %q", appCopyStallNoPower, got.Verdict)
	}
}

// TestEvaluateChargeStallRejects 七个条件，缺一不可 ⇒ 逐条改坏都必须**不判**。
func TestEvaluateChargeStallRejects(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	notLatched := false
	scheduled := true
	chargingKW := 7
	cases := []struct {
		name string
		mut  func(f *ChargeStallFacts)
	}{
		{"会话没开着", func(f *ChargeStallFacts) { f.ActiveCharging = false }},
		{"车端说在充", func(f *ChargeStallFacts) { f.FleetState = ChargeStateCharging }},
		{"车端说充满", func(f *ChargeStallFacts) { f.FleetState = ChargeStateComplete }},
		{"车端说未插枪", func(f *ChargeStallFacts) { f.FleetState = ChargeStateDisconnected }},
		{"车端状态不明", func(f *ChargeStallFacts) { f.FleetState = ChargeStateUnknown }},
		{"车睡着（读数不是现在的）", func(f *ChargeStallFacts) { f.FleetFresh = false }},
		{"枪没插", func(f *ChargeStallFacts) { f.PortLatched = &notLatched }},
		{"枪插没插读不到", func(f *ChargeStallFacts) { f.PortLatched = nil }},
		{"预约等待", func(f *ChargeStallFacts) { f.ScheduledPend = &scheduled }},
		{"只停了 2 分钟（抖动）", func(f *ChargeStallFacts) {
			t2 := now.Add(-2 * time.Minute)
			f.LastChargingAt = &t2
		}},
		{"最新采样太旧（我们看不见车）", func(f *ChargeStallFacts) {
			t2 := now.Add(-40 * time.Minute)
			f.LastSampleAt = &t2
		}},
		{"最新采样还在充", func(f *ChargeStallFacts) { f.LastSampleKW = &chargingKW }},
		{"没有采样时刻", func(f *ChargeStallFacts) { f.LastSampleAt = nil }},
		{"不知道从什么时候停的", func(f *ChargeStallFacts) { f.LastChargingAt = nil }},
	}
	for _, c := range cases {
		f := stallTestFacts(now)
		c.mut(&f)
		if got := EvaluateChargeStall(f); got.Stalled {
			t.Errorf("[%s] 不该判成停住，实际判了：%+v", c.name, got)
		}
	}
}

// TestChargeStallCopyWidth 宽度：结论词 ≤ 常驻上限，事实行 ≤ ⓘ 行上限。
//
// ⚠️ 数字位数会变 ⇒ 一律用**极端值**渲染一遍。
func TestChargeStallCopyWidth(t *testing.T) {
	for _, s := range []string{
		appCopyStallInterrupted,
		appCopyStallNoPower,
		appCopyStallAdvice,
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("常驻句子宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
	for _, c := range []struct {
		minutes int
		soc     int
		added   float64
	}{
		{12, 62, 18.4},
		{9999, 100, 9999.9},
	} {
		s := chargeStallDetail(c.minutes, &c.soc, &c.added)
		if w := copyVisualWidth(s); w > noteLineWidthLimit {
			t.Errorf("事实行宽度 %d > %d：%q", w, noteLineWidthLimit, s)
		}
	}
}
