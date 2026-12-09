package main

import (
	"strings"
	"testing"
	"time"
)

// ⚠️ **v0.223.0**：「常充地点」聚合与渲染的单测。
//
// 判据：**同一个地点键合成一个地点**、**没名字的不报**、**排序第一位是最常去的**、
// **窗口只留窗口内**、**最多报三个**。

func placeRow(t time.Time, key, label string, kwh float64, minutes *int, isDC bool) chargePlaceRow {
	var kp, lp *string
	if key != "" {
		kp = &key
	}
	if label != "" {
		lp = &label
	}
	return chargePlaceRow{
		StartDate: t, EnergyAdded: kwh, DurationMin: minutes,
		IsDC: isDC, PlaceKey: kp, PlaceLabel: lp,
	}
}

func placeIntPtr(v int) *int { return &v }

// TestAggregateChargePlaces 同一地点键合并 ⇒ 一个地点。
func TestAggregateChargePlaces(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	rows := []chargePlaceRow{
		placeRow(base, "a10", "石化大道西", 61.98, placeIntPtr(115), true),
		placeRow(base.Add(-time.Hour), "a10", "石化大道西", 48.96, placeIntPtr(45), true),
		placeRow(base.Add(-2*time.Hour), "a83", "D栋", 22.40, placeIntPtr(15), false),
	}
	got := aggregateChargePlaces(rows)
	if len(got.Places) != 2 {
		t.Fatalf("应聚成 2 个地点，实际 %d：%+v", len(got.Places), got.Places)
	}
	// 场次倒序 ⇒ 第一是最常去的那个。
	if got.Places[0].Label != "石化大道西" || got.Places[0].Sessions != 2 {
		t.Fatalf("第一个应是「石化大道西」2 场，实际 %+v", got.Places[0])
	}
	if got.Places[0].Kwh != 110.94 {
		t.Fatalf("合并后度数应是 110.94，实际 %v", got.Places[0].Kwh)
	}
	if got.Places[0].Minutes != 160 || got.Places[0].WithDuration != 2 {
		t.Fatalf("合并后时长应是 160 分钟 / 2 场，实际 %v / %d", got.Places[0].Minutes, got.Places[0].WithDuration)
	}
	if got.Places[0].DcSessions != 2 {
		t.Fatalf("直流场次应是 2，实际 %d", got.Places[0].DcSessions)
	}
}

// TestAggregateChargePlacesUnknownPlaceIsDropped 地点没解析出来 ⇒ **不报**。
func TestAggregateChargePlacesUnknownPlaceIsDropped(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	got := aggregateChargePlaces([]chargePlaceRow{
		placeRow(base, "", "", 10, placeIntPtr(60), false),
	})
	if len(got.Places) != 0 {
		t.Fatalf("没有名字的地点不该报：%+v", got.Places)
	}
	if line := renderChargePlacesLine(got); line != "" {
		t.Fatalf("没有可报地点 ⇒ 整行不出现，实际 %q", line)
	}
}

// TestAggregateChargePlacesLabelFilledFromOtherRow 同一个键下有一行没名字 ⇒ **补上**。
func TestAggregateChargePlacesLabelFilledFromOtherRow(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	got := aggregateChargePlaces([]chargePlaceRow{
		placeRow(base, "a10", "", 10, placeIntPtr(60), false),
		placeRow(base.Add(-time.Hour), "a10", "石化大道西", 20, placeIntPtr(30), false),
	})
	if len(got.Places) != 1 || got.Places[0].Label != "石化大道西" {
		t.Fatalf("应补上地点名：%+v", got.Places)
	}
}

// TestChargePlacesForWindow 窗口只留窗口内；nil 窗口（全部历史）⇒ 不过滤。
func TestChargePlacesForWindow(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	rows := []chargePlaceRow{
		placeRow(base, "a10", "石化大道西", 10, placeIntPtr(60), true),
		placeRow(base.Add(-72*time.Hour), "a11", "别处", 20, placeIntPtr(30), false),
	}
	ws := base.Add(-48 * time.Hour)
	we := base.Add(time.Hour)
	got := chargePlacesForWindow(rows, &ws, &we)
	if len(got.Places) != 1 || got.Places[0].Label != "石化大道西" {
		t.Fatalf("窗口外的不该算：%+v", got.Places)
	}
	all := chargePlacesForWindow(rows, nil, nil)
	if len(all.Places) != 2 {
		t.Fatalf("nil 窗口 ⇒ 不过滤，实际 %d 个地点", len(all.Places))
	}
}

// TestRenderChargePlacesLine 文案：最多三个地点 ＋ 快慢类型 ＋ 平均时长。
func TestRenderChargePlacesLine(t *testing.T) {
	base := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	rows := []chargePlaceRow{
		placeRow(base, "a1", "甲", 10, placeIntPtr(60), true),
		placeRow(base.Add(-time.Hour), "a1", "甲", 5, placeIntPtr(30), true),
		placeRow(base, "a2", "乙", 20, placeIntPtr(30), false),
		placeRow(base, "a3", "丙", 30, placeIntPtr(20), false),
		placeRow(base, "a4", "丁", 40, placeIntPtr(10), false),
	}
	line := renderChargePlacesLine(aggregateChargePlaces(rows))
	if line == "" {
		t.Fatalf("该渲染出一行")
	}
	if strings.Count(line, "场") != 3 {
		t.Fatalf("最多报三个地点，实际 %q", line)
	}
	if !strings.Contains(line, "· 直流") || !strings.Contains(line, "· 交流") {
		t.Fatalf("该标出快慢类型：%q", line)
	}
	// ⚠️ **v0.225.0**：平均功率（那里快不快）⇒ 由服务端从同一批聚合算。
	if !strings.Contains(line, "kW") {
		t.Fatalf("该给平均功率：%q", line)
	}
	// 甲有两场（60 + 30 分钟）⇒ 平均 45 分钟。
	if !strings.Contains(line, "平均 45 分钟") {
		t.Fatalf("该给平均时长：%q", line)
	}
	if !strings.HasPrefix(line, "充电地点：") {
		t.Fatalf("该以「充电地点：」开头：%q", line)
	}
}
