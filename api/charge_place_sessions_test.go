package main

import (
	"testing"
	"time"
)

// ⚠️ **v0.227.0**：「常充地点」下钻的单测。
//
// 判据：**下钻页的聚合头必须与卡片上的数字一致**（同一个聚合函数）、
// **窗口与 /charge_stats 同一套**、**明细按时间倒序**、**每场功率 = 度 ÷ 时长**、
// **没有时长就不给功率**、**查不到就返回 nil**（不编一个空地点）。

func socRow(t time.Time, key, label string, kwh float64, minutes *int, isDC bool, s0, s1 int) chargePlaceRow {
	r := placeRow(t, key, label, kwh, minutes, isDC)
	r.StartSoc = &s0
	r.EndSoc = &s1
	return r
}

// TestChargePlaceDetailMatchesCard 下钻页的聚合头 = 卡片上那个地点的数字。
func TestChargePlaceDetailMatchesCard(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	rows := []chargePlaceRow{
		placeRow(base, "a10", "石化大道西", 61.98, placeIntPtr(115), true),
		placeRow(base.Add(-time.Hour), "a10", "石化大道西", 48.96, placeIntPtr(45), true),
		placeRow(base.Add(-2*time.Hour), "a83", "D栋", 22.40, placeIntPtr(15), false),
	}
	card := aggregateChargePlaces(rows)
	if len(card.Places) == 0 || card.Places[0].Label != "石化大道西" {
		t.Fatalf("卡片侧应聚出「石化大道西」：%+v", card.Places)
	}
	d := buildChargePlaceDetail("a10", rows, nil, nil)
	if d == nil {
		t.Fatal("a10 应能下钻出详情")
	}
	if d.Sessions != card.Places[0].Sessions || d.Kwh != card.Places[0].Kwh {
		t.Fatalf("下钻页场次/度数必须与卡片一致：%+v vs %+v", d, card.Places[0])
	}
	if d.Subtitle != card.Places[0].Subtitle {
		t.Fatalf("事实行必须与卡片逐字一致：%q vs %q", d.Subtitle, card.Places[0].Subtitle)
	}
	if d.Kind != chargePlaceKindDC {
		t.Fatalf("两场直流 ⇒ 类型应是直流，实际 %q", d.Kind)
	}
	if d.DcSessions != 2 || d.WithDuration != 2 {
		t.Fatalf("直流场次/有时长场次应是 2/2，实际 %d/%d", d.DcSessions, d.WithDuration)
	}
	if len(d.ChargeSessions) != 2 {
		t.Fatalf("明细应是 2 场，实际 %d", len(d.ChargeSessions))
	}
}

// TestChargePlaceDetailSessionsOrderAndPower 明细倒序 ＋ 每场功率 = 度 ÷ 时长。
func TestChargePlaceDetailSessionsOrderAndPower(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	d := buildChargePlaceDetail("a10", []chargePlaceRow{
		socRow(base, "a10", "石化大道西", 30, placeIntPtr(60), true, 40, 90),
		socRow(base.Add(-time.Hour), "a10", "石化大道西", 48.96, placeIntPtr(45), true, 20, 70),
		socRow(base.Add(-2*time.Hour), "a10", "石化大道西", 5, nil, false, 10, 15),
	}, nil, nil)
	if d == nil {
		t.Fatal("应能下钻出详情")
	}
	if len(d.ChargeSessions) != 3 {
		t.Fatalf("明细应是 3 场，实际 %d", len(d.ChargeSessions))
	}
	// 最新的在前。
	if d.ChargeSessions[0].At != base.UTC().Format(time.RFC3339) {
		t.Fatalf("第一场应是最新那次（%s），实际 %s", base.Format(time.RFC3339), d.ChargeSessions[0].At)
	}
	// 48.96 度 / 45 分钟 = 65.28 kW ⇒ 四舍五入 65。
	second := d.ChargeSessions[1]
	if second.PowerKw == nil || *second.PowerKw != 65 {
		t.Fatalf("第二场功率应是 65 kW，实际 %v", second.PowerKw)
	}
	if second.FromSoc == nil || *second.FromSoc != 20 || second.ToSoc == nil || *second.ToSoc != 70 {
		t.Fatalf("第二场的起止电量应是 20→70，实际 %v→%v", second.FromSoc, second.ToSoc)
	}
	// 没有时长 ⇒ 不给功率（不给数，不编）。
	third := d.ChargeSessions[2]
	if third.PowerKw != nil {
		t.Fatalf("没有时长的场次不该给功率，实际 %v", third.PowerKw)
	}
	if third.Minutes != nil {
		t.Fatalf("没有时长的场次不该有时长，实际 %v", third.Minutes)
	}
}

// TestChargePlaceDetailWindow 下钻页的窗口 = /charge_stats 那一套。
func TestChargePlaceDetailWindow(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	spec, ok := chargeRangeSpecByKey("7d")
	if !ok {
		t.Fatal("应有 7d 区间")
	}
	ws, we := chargePlaceWindow(spec, loc, now)
	if ws == nil || we == nil {
		t.Fatal("7 天窗口不该是空的")
	}
	if !ws.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("7 天窗口起点应是 2026-11-30，实际 %s", ws.Format(time.RFC3339))
	}
	rows := []chargePlaceRow{
		placeRow(time.Date(2026, 12, 2, 4, 0, 0, 0, time.UTC), "a10", "石化大道西", 30, placeIntPtr(60), true),
		placeRow(time.Date(2026, 11, 25, 4, 0, 0, 0, time.UTC), "a10", "石化大道西", 30, placeIntPtr(60), true),
	}
	d := buildChargePlaceDetail("a10", rows, ws, we)
	if d == nil || d.Sessions != 1 {
		t.Fatalf("窗口外那场不该算进来：%+v", d)
	}
	// 「全部历史」⇒ 没有窗口 ⇒ 不过滤。
	allSpec, _ := chargeRangeSpecByKey("all")
	aws, awe := chargePlaceWindow(allSpec, loc, now)
	if aws != nil || awe != nil {
		t.Fatal("全部历史不该有窗口")
	}
	d2 := buildChargePlaceDetail("a10", rows, aws, awe)
	if d2 == nil || d2.Sessions != 2 {
		t.Fatalf("全部历史应是 2 场：%+v", d2)
	}
}

// TestChargePlaceDetailUnknownPlace 查不到 ⇒ nil（不编一个空地点）。
func TestChargePlaceDetailUnknownPlace(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	rows := []chargePlaceRow{
		placeRow(base, "a10", "石化大道西", 30, placeIntPtr(60), true),
	}
	if d := buildChargePlaceDetail("a999", rows, nil, nil); d != nil {
		t.Fatalf("查不到的地点应返回 nil，实际 %+v", d)
	}
	if d := buildChargePlaceDetail("", rows, nil, nil); d != nil {
		t.Fatalf("空地点键应返回 nil，实际 %+v", d)
	}
}
