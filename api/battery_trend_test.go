package main

import (
	"strings"
	"testing"
	"time"
)

// ⚠️ **v0.203.0**：同一批点要**两种排序**（车况页按里程 / 用量页按时间）。
func TestBatteryTrendPointsByDate(t *testing.T) {
	// 故意让「日期顺序」与「里程顺序」**不一致**（倒着给）⇒ 才测得出排序。
	pts := []*BatteryTrendPoint{
		{Km: 104167.0, Kwh: 65.6, At: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)},
		{Km: 91791.3, Kwh: 66.2, At: time.Date(2026, 8, 9, 0, 0, 0, 0, time.UTC)},
		{Km: 96158.3, Kwh: 66.1, At: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)},
	}
	out := batteryTrendPointsByDate(pts)
	if len(out) != 3 {
		t.Fatalf("点数不对：%d", len(out))
	}
	for i := 1; i < len(out); i++ {
		if out[i].At.Before(out[i-1].At) {
			t.Fatalf("没有按日期升序：%v", out)
		}
	}
	// ⚠️ 同一批点（只是排序不同）⇒ **不许**丢点或改值。
	if out[0].Kwh != 66.2 || out[2].Kwh != 65.6 {
		t.Errorf("排序后点的值被改了：%v", out)
	}
}

// ⚠️ **v0.202.0**：体检报告正文里的**趋势行**（首末两个实测点）。
func TestBatteryTrendLine(t *testing.T) {
	// 少于两个点 ⇒ 不给这行（一个点说明不了趋势 —— 与「图不画」同一套规矩）
	if line := batteryTrendLine(nil); line != "" {
		t.Errorf("没有点就不该给趋势行：%q", line)
	}
	if line := batteryTrendLine([]*BatteryTrendPoint{{Km: 1000, Kwh: 66.2}}); line != "" {
		t.Errorf("只有一个点就不该给趋势行：%q", line)
	}
	pts := []*BatteryTrendPoint{
		{Km: 91791.31536, Kwh: 66.1891},
		{Km: 104167.016948, Kwh: 65.6489},
	}
	line := batteryTrendLine(pts)
	for _, must := range []string{"66.2", "65.6", "91791", "104167"} {
		if !strings.Contains(line, must) {
			t.Errorf("趋势行里少了 %q：%q", must, line)
		}
	}
	// ⚠️ 正文行 ⇒ 行宽 ≤ noteLineWidthLimit（96）
	if w := copyVisualWidth(line); w > noteLineWidthLimit {
		t.Errorf("趋势行宽度 %d > %d：%q", w, noteLineWidthLimit, line)
	}
}

// ⚠️ **v0.199.0**：趋势图的点 = 判定用的**同一批**严格档点，且**按里程升序**。
func TestBatteryTrendPointsSortedByKm(t *testing.T) {
	strict := []decayPoint{
		{km: 11559.2, kwh: 65.4},
		{km: 4000.0, kwh: 66.1},
		{km: 8000.5, kwh: 65.8},
	}
	pts := batteryTrendPoints(strict)
	if len(pts) != 3 {
		t.Fatalf("点数不对：%d", len(pts))
	}
	for i := 1; i < len(pts); i++ {
		if pts[i].Km < pts[i-1].Km {
			t.Fatalf("没有按里程升序：%v", pts)
		}
	}
	// ⚠️ 值必须**原样**（客户端只画，不许自己换口径）
	if pts[0].Kwh != 66.1 || pts[0].Km != 4000.0 {
		t.Errorf("点的值不对：%+v", pts[0])
	}
}

// ⚠️ 没有严格档点 ⇒ 空（图不画）⇒ 不许凭空造点。
func TestBatteryTrendPointsEmpty(t *testing.T) {
	if pts := batteryTrendPoints(nil); len(pts) != 0 {
		t.Errorf("没有点就不该造点：%+v", pts)
	}
}

// ⚠️ 趋势图的口径说明：ⓘ 文案 ⇒ 行宽 ≤ noteLineWidthLimit（96）。
func TestBatterySeriesNoteWithinWidth(t *testing.T) {
	if w := copyVisualWidth(batterySeriesNote); w > noteLineWidthLimit {
		t.Errorf("趋势图口径说明宽度 %d > %d：%q", w, noteLineWidthLimit, batterySeriesNote)
	}
	// ⚠️ 必须说清「哪些点算数」与「横纵轴是什么」⇒ 少了就是半句
	for _, must := range []string{"100%", "横轴", "纵轴"} {
		if !containsStr(batterySeriesNote, must) {
			t.Errorf("口径说明里少了 %q：%q", must, batterySeriesNote)
		}
	}
}

// containsStr 小工具（避免为一处测试引入 strings 依赖）。
func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
