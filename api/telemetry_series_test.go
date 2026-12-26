package main

// ---------- 遥测时序落盘单测（本轮 · Gemini 三身份评审裁决） ----------
//
// 守四件事：
//  1. 16 个电池字段真的配进了下发配置，且间隔钉死具体数值；
//  2. 三道防线（retained / 在线闸门 / 值变化去重）按裁决生效；
//  3. 值指纹对类型漂移稳定；
//  4. 表结构与保留期钉死（90 天）。

import (
	"strings"
	"testing"
	"time"
)

// telemetryBatteryFields 本轮新增的 16 个字段与裁决间隔（秒）。
//
// ⚠️ 阈值型断言要钉具体数值（红线）：间隔改了就得同步改这里与报告。
var telemetryBatteryFields = map[string]int{
	"PackVoltage":               15,
	"PackCurrent":               15,
	"BMSState":                  30,
	"BrickVoltageMax":           30,
	"BrickVoltageMin":           30,
	"NumBrickVoltageMax":        30,
	"NumBrickVoltageMin":        30,
	"ModuleTempMax":             60,
	"ModuleTempMin":             60,
	"NumModuleTempMax":          60,
	"NumModuleTempMin":          60,
	"BatteryHeaterOn":           60,
	"EnergyRemaining":           60,
	"BmsFullchargecomplete":     300,
	"LifetimeEnergyUsed":        300,
	"LifetimeEnergyGainedRegen": 300,
}

// TestTelemetryBatteryFieldsConfigured 16 个电池字段必须真的配进下发配置，
// 且 interval_seconds 与裁决数值完全一致。
func TestTelemetryBatteryFieldsConfigured(t *testing.T) {
	for name, interval := range telemetryBatteryFields {
		raw, ok := telemetryFields[name]
		if !ok {
			t.Errorf("电池字段 %q 没有配进 telemetryFields", name)
			continue
		}
		m, ok := raw.(map[string]any)
		if !ok {
			t.Errorf("字段 %q 的配置类型不对：%T", name, raw)
			continue
		}
		got, ok := m["interval_seconds"].(int)
		if !ok || got != interval {
			t.Errorf("字段 %q 的间隔应为 %ds，实际 %v", name, interval, m["interval_seconds"])
		}
	}
}

// TestTelemetryBatteryFieldsHaveLabels 新增字段都要有中文标签（/telemetry_state 直接印）。
func TestTelemetryBatteryFieldsHaveLabels(t *testing.T) {
	for name := range telemetryBatteryFields {
		if strings.TrimSpace(telemetryFieldNames[name]) == "" {
			t.Errorf("电池字段 %q 没有中文标签", name)
		}
	}
}

// TestTelemetrySeriesDecision 三道防线（纯函数）：retained / 离线 / 同值 一律不写。
func TestTelemetrySeriesDecision(t *testing.T) {
	cases := []struct {
		name             string
		retained, online bool
		prev, cur        string
		want             bool
	}{
		{"retained 重放不写", true, true, "", "a", false},
		{"离线不写", false, false, "", "a", false},
		{"值没变不写", false, true, "a", "a", false},
		{"在线且值变了写", false, true, "a", "b", true},
		{"首次在线写", false, true, "", "a", true},
	}
	for _, c := range cases {
		if got := telemetrySeriesDecision(c.retained, c.online, c.prev, c.cur); got != c.want {
			t.Errorf("%s：期望 %v，得到 %v", c.name, c.want, got)
		}
	}
}

// TestTelemetryValueFingerprint 指纹对类型漂移稳定（"1" vs 1 同指纹），不同值不同指纹。
func TestTelemetryValueFingerprint(t *testing.T) {
	num1 := parseTelemetryValue([]byte("1"))
	str1 := parseTelemetryValue([]byte("\"1\""))
	if telemetryValueFingerprint(num1) != telemetryValueFingerprint(str1) {
		t.Errorf("类型漂移（1 与 \"1\"）应得同一指纹：%q vs %q",
			telemetryValueFingerprint(num1), telemetryValueFingerprint(str1))
	}
	if telemetryValueFingerprint(parseTelemetryValue([]byte("1"))) ==
		telemetryValueFingerprint(parseTelemetryValue([]byte("2"))) {
		t.Errorf("不同数值不该同指纹")
	}
	if telemetryValueFingerprint(parseTelemetryValue([]byte("true"))) ==
		telemetryValueFingerprint(parseTelemetryValue([]byte("false"))) {
		t.Errorf("true/false 不该同指纹")
	}
	if telemetryValueFingerprint(parseTelemetryValue([]byte("true"))) ==
		telemetryValueFingerprint(parseTelemetryValue([]byte("\"true\""))) {
		// 字符串形态布尔也会被解析成 Bool=true ⇒ 同指纹（类型漂移）
	} else {
		t.Errorf("类型漂移（true 与 \"true\"）应得同一指纹")
	}
}

// TestTelemetryStreamCarOnlineGate 在线闸门：未知 / 离线 ⇒ false；CONNECTED ⇒ true。
func TestTelemetryStreamCarOnlineGate(t *testing.T) {
	var s telemetryStreamState
	if s.carOnlineNow() {
		t.Errorf("从没收到连接状态 ⇒ 不算在线")
	}
	t0 := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Minute)
	s.noteCarStatusEvent(carStatusEvent{Status: "CONNECTED", At: &t0})
	if !s.carOnlineNow() {
		t.Errorf("收到 CONNECTED ⇒ 应算在线")
	}
	s.noteCarStatusEvent(carStatusEvent{Status: "DISCONNECTED", At: &t1})
	if s.carOnlineNow() {
		t.Errorf("收到更新的 DISCONNECTED ⇒ 应算离线")
	}
}

// TestTelemetrySeriesTableDDL 建表语句与索引钉死（幂等 IF NOT EXISTS）。
func TestTelemetrySeriesTableDDL(t *testing.T) {
	joined := strings.Join(telemetryTables, "\n")
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS tm_telemetry_series",
		"value_text TEXT NOT NULL DEFAULT ''",
		"value_num DOUBLE PRECISION",
		"value_bool BOOLEAN",
		"received_at TIMESTAMPTZ NOT NULL DEFAULT now()",
		"CREATE INDEX IF NOT EXISTS tm_telemetry_series_vin_field_at_idx",
		"CREATE INDEX IF NOT EXISTS tm_telemetry_series_received_at_idx",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("遥测时序建表语句缺少：%s", want)
		}
	}
	if telemetrySeriesRetentionDays != 90 {
		t.Errorf("时序保留期应为 90 天，实际 %d", telemetrySeriesRetentionDays)
	}
	if telemetrySeriesCleanupInterval != 24*time.Hour {
		t.Errorf("时序清理间隔应为 24h，实际 %s", telemetrySeriesCleanupInterval)
	}
}

// TestTelemetryFieldViewUnitIsNull 单位未实车核对前一律 null（不知道），不许编。
func TestTelemetryFieldViewUnitIsNull(t *testing.T) {
	v := telemetryFieldView{Field: "PackVoltage", Label: telemetryFieldNames["PackVoltage"], Text: "382.4", Num: f64(382.4)}
	if v.Unit != nil {
		t.Errorf("单位未核对前应为 nil（JSON null）")
	}
}
