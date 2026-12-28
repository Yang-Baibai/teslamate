package main

import (
	"strings"
	"testing"
	"time"
)

func TestSummarizeHighSocDwellBoundaries(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(h float64) *time.Time {
		v := base.Add(time.Duration(h * float64(time.Hour)))
		return &v
	}
	rows := []analysisHighSocRow{
		{EndDate: base, EndSoc: 90, OutsideTemp: anPtrF(30), NextAt: at(11.9)}, // 不到 12 小时
		{EndDate: base, EndSoc: 100, NextAt: at(12.0)},                         // 恰 12 小时
		{EndDate: base, EndSoc: 95, NextAt: at(24.0)},                          // 恰 24 小时
		{EndDate: base, EndSoc: 99, OutsideTemp: anPtrF(25), NextAt: at(30)},   // ≥25°C
		{EndDate: base, EndSoc: 91, NextAt: at(48)},
		{EndDate: base.Add(10 * time.Hour), EndSoc: 92, NextAt: nil}, // 仍在停放
	}
	s := summarizeHighSocDwell(rows, base.Add(20*time.Hour))
	if s.Qualifying != 6 || s.FullCharge != 1 || s.Closed != 5 || s.Ongoing != 1 {
		t.Fatalf("计数错误：%+v", s)
	}
	if s.Over12h != 4 || s.Over24h != 3 {
		t.Fatalf("分档错误：over12=%d over24=%d", s.Over12h, s.Over24h)
	}
	if s.TempKnown != 2 || s.HotN != 2 {
		t.Fatalf("温度计数错误：%d / %d", s.TempKnown, s.HotN)
	}
	wantTotal := 11.9 + 12.0 + 24.0 + 30.0 + 48.0
	if s.TotalHours < wantTotal-1e-9 || s.TotalHours > wantTotal+1e-9 || s.MaxHours != 48 {
		t.Fatalf("时长错误：total=%.2f max=%.2f", s.TotalHours, s.MaxHours)
	}
	if s.OngoingMaxHours != 10 {
		t.Fatalf("仍在停放时长 = %.1f，期望 10", s.OngoingMaxHours)
	}
}

func TestBuildHighSocSectionStatuses(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	next := base.Add(24 * time.Hour)

	none := buildHighSocSection(nil, base)
	if none.Status != analysisStatusInsufficient || none.Summary != appCopyBatteryAnalysisHighSocNone {
		t.Fatalf("无样本分节错误：%+v", none)
	}
	onlyOngoing := buildHighSocSection([]analysisHighSocRow{{EndDate: base, EndSoc: 95}}, base.Add(5*time.Hour))
	if onlyOngoing.Status != analysisStatusInsufficient || onlyOngoing.Summary != appCopyBatteryAnalysisHighSocInsufficient {
		t.Fatalf("仅仍在停放分节错误：%+v", onlyOngoing)
	}
	few := []analysisHighSocRow{
		{EndDate: base, EndSoc: 95, NextAt: &next},
		{EndDate: base, EndSoc: 96, NextAt: &next},
	}
	secFew := buildHighSocSection(few, base)
	if secFew.Status != analysisStatusLowConfidence {
		t.Fatalf("少于 5 场应为 low_confidence，实际 %q", secFew.Status)
	}
	many := make([]analysisHighSocRow, 0, 5)
	for i := 0; i < 5; i++ {
		many = append(many, analysisHighSocRow{EndDate: base, EndSoc: 100, NextAt: &next})
	}
	secMany := buildHighSocSection(many, base)
	if secMany.Status != analysisStatusOK {
		t.Fatalf("5 场应为 ok，实际 %q", secMany.Status)
	}
	if !strings.Contains(secMany.Summary, "5 场") {
		t.Errorf("summary 应给出场次：%q", secMany.Summary)
	}
}

func TestHighSocSectionFactsOnlyAndWidths(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rows := make([]analysisHighSocRow, 0, 160)
	for i := 0; i < 160; i++ {
		end := base.Add(time.Duration(i) * time.Hour)
		if i == 159 {
			rows = append(rows, analysisHighSocRow{EndDate: end, EndSoc: 100, OutsideTemp: anPtrF(30)})
			continue
		}
		next := end.Add(time.Duration(11+i%50) * time.Hour)
		temp := 18.0 + float64(i%15)
		rows = append(rows, analysisHighSocRow{EndDate: end, EndSoc: 90 + i%11, OutsideTemp: &temp, NextAt: &next})
	}
	now := base.Add(5000 * time.Hour)
	sec := buildHighSocSection(rows, now)
	if w := copyVisualWidth(sec.Summary); w > appCopyWidthLimit {
		t.Errorf("summary 宽度 %d > %d：%q", w, appCopyWidthLimit, sec.Summary)
	}
	if w := copyVisualWidth(sec.Meta); w > appCopyWidthLimit {
		t.Errorf("meta 宽度 %d > %d：%q", w, appCopyWidthLimit, sec.Meta)
	}
	for _, d := range sec.Details {
		if w := copyVisualWidth(d); w > noteLineWidthLimit {
			t.Errorf("detail 宽度 %d > %d：%q", w, noteLineWidthLimit, d)
		}
	}
	all := sec.Summary + " " + sec.Meta + " " + strings.Join(sec.Details, " ")
	for _, bad := range []string{"伤电池", "建议", "应该", "避免", "必须"} {
		if strings.Contains(all, bad) {
			t.Errorf("高电量静置只陈述事实，不应出现 %q：%q", bad, all)
		}
	}
	if !strings.Contains(all, "不判断对电池的影响") {
		t.Errorf("必须写明不判断对电池的影响：%q", all)
	}
}

func TestAnalysisStage1BatteryFieldsContract(t *testing.T) {
	if len(analysisStage1BatteryFields) != 16 {
		t.Fatalf("阶段 1 新字段应为 16 个，实际 %d", len(analysisStage1BatteryFields))
	}
	for _, f := range analysisStage1BatteryFields {
		if _, ok := telemetryFields[f]; !ok {
			t.Errorf("字段 %s 不在 telemetryFields 订阅清单里", f)
		}
		if telemetryFieldNames[f] == "" {
			t.Errorf("字段 %s 缺中文标签", f)
		}
	}
	if !strings.Contains(sqlHighSocDwellRows, "cp.end_battery_level >= 90") {
		t.Errorf("高电量静置 SQL 必须以 90%% 为门槛")
	}
}
