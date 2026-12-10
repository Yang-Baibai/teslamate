package main

import (
	"math"
	"strings"
	"testing"
	"time"
)

// ⚠️ **v0.229.0**：「哪几趟比平时费电」（排行）的单测。
//
// 判据：① **按差值倒序**（最费电的在前）；② 「明显费电 / 明显省电」的计数；
// ③ limit 截断；④ 地名挂到对应的趟上；⑤ 结论句**复用同一个渲染函数**。

func rankItem(id int, delta float64, km float64) tripRankItem {
	return tripRankItem{
		driveID:     id,
		startDate:   time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC),
		km:          km,
		minutes:     60,
		avgSpeedKph: 70,
		whPerKm:     150,
		baseline:    150,
		deltaPct:    delta,
	}
}

func TestBuildTripEnergyRankSortsByDeltaDesc(t *testing.T) {
	items := []tripRankItem{
		rankItem(1, 5, 80),
		rankItem(2, 25, 90),
		rankItem(3, -12, 70),
	}
	out := buildTripEnergyRank(items, map[int][2]string{2: {"家", "桂园北街"}}, 132, 10)
	if len(out.Trips) != 3 {
		t.Fatalf("应有三趟，实际 %d", len(out.Trips))
	}
	if out.Trips[0].DriveID != 2 || out.Trips[1].DriveID != 1 || out.Trips[2].DriveID != 3 {
		t.Fatalf("应按差值倒序（25 > 5 > -12），实际 %v %v %v",
			out.Trips[0].DriveID, out.Trips[1].DriveID, out.Trips[2].DriveID)
	}
	// 「明显」计数：门槛 10%。
	if out.AboveCount != 1 || out.BelowCount != 1 {
		t.Fatalf("明显费电/省电应是 1/1，实际 %d/%d", out.AboveCount, out.BelowCount)
	}
	// 地名挂在对应的趟上。
	if out.Trips[0].StartPlace != "家" || out.Trips[0].EndPlace != "桂园北街" {
		t.Fatalf("地名没挂上：%+v", out.Trips[0])
	}
	// 结论句**复用**同一个渲染函数（⇒ 两处同一句）。
	if out.Trips[0].Verdict != tripInsightVerdict(25, false, 0) {
		t.Fatalf("结论句不对：%q", out.Trips[0].Verdict)
	}
	if out.PoolSize != 3 || out.SampleSize != 132 {
		t.Fatalf("池子/样本数不对：%d/%d", out.PoolSize, out.SampleSize)
	}
}

func TestBuildTripEnergyRankLimit(t *testing.T) {
	items := []tripRankItem{rankItem(1, 25, 80), rankItem(2, 20, 80), rankItem(3, 15, 80)}
	out := buildTripEnergyRank(items, nil, 132, 2)
	if len(out.Trips) != 2 {
		t.Fatalf("limit=2 应只给两趟，实际 %d", len(out.Trips))
	}
	if out.AboveCount != 3 {
		t.Fatalf("计数应按整个池子算（3），实际 %d", out.AboveCount)
	}
}

func TestTripRankSummary(t *testing.T) {
	if s := tripRankSummary(60, 8, 12); s != "最近 60 趟里 8 趟明显费电、12 趟明显省电" {
		t.Fatalf("摘要句不对：%q", s)
	}
	if s := tripRankSummary(60, 0, 0); s != "最近 60 趟都在常态范围内" {
		t.Fatalf("没有明显偏离时的摘要句不对：%q", s)
	}
}

func TestPlaceFirstSegment(t *testing.T) {
	if got := placeFirstSegment("龙山三路, 西区街道, 惠州市"); got != "龙山三路" {
		t.Fatalf("应取第一段，实际 %q", got)
	}
	if got := placeFirstSegment("  家  "); got != "家" {
		t.Fatalf("应去掉首尾空格，实际 %q", got)
	}
	if got := placeFirstSegment(""); got != "" {
		t.Fatalf("空串应还是空串，实际 %q", got)
	}
}

func TestTripRankNoteWithinNoteLimit(t *testing.T) {
	note := tripRankNote(60, 132, tripRankThresholdPct)
	for _, line := range strings.Split(note, "\n") {
		if w := copyVisualWidth(line); w > noteLineWidthLimit {
			t.Errorf("口径行宽度 %d > %d：%q", w, noteLineWidthLimit, line)
		}
	}
	if math.Abs(float64(tripRankThresholdPct)-10) > 0 {
		t.Fatalf("门槛应是 10%%，实际 %d", tripRankThresholdPct)
	}
}
