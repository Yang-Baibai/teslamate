package main

// ---------- 遥测时序查询单测（GET /telemetry_history） ----------

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

func testKnownTelemetryField(name string) bool {
	_, ok := telemetryFields[name]
	return ok
}

// TestParseTelemetryHistoryQueryDefaults 默认：最近 24 小时、limit 500。
func TestParseTelemetryHistoryQueryDefaults(t *testing.T) {
	now := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	q, err := parseTelemetryHistoryQuery(url.Values{"field": {"PackVoltage"}}, now, testKnownTelemetryField)
	if err != nil {
		t.Fatalf("默认参数不应报错：%v", err)
	}
	if q.Limit != 500 {
		t.Errorf("默认 limit 应为 500，实际 %d", q.Limit)
	}
	if !q.To.Equal(now) {
		t.Errorf("默认 to 应为 now，实际 %s", q.To)
	}
	if !q.From.Equal(now.Add(-24 * time.Hour)) {
		t.Errorf("默认 from 应为 now-24h，实际 %s", q.From)
	}
	if len(q.Fields) != 1 || q.Fields[0] != "PackVoltage" {
		t.Errorf("字段解析不对：%v", q.Fields)
	}
}

// TestParseTelemetryHistoryQueryFields 多字段去重、超 5 个报错、不认识字段报错。
func TestParseTelemetryHistoryQueryFields(t *testing.T) {
	now := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	q, err := parseTelemetryHistoryQuery(url.Values{"field": {" PackVoltage , PackCurrent ,PackVoltage"}}, now, testKnownTelemetryField)
	if err != nil {
		t.Fatalf("多字段不应报错：%v", err)
	}
	if len(q.Fields) != 2 || q.Fields[0] != "PackVoltage" || q.Fields[1] != "PackCurrent" {
		t.Errorf("去重/去空格不对：%v", q.Fields)
	}

	if _, err := parseTelemetryHistoryQuery(url.Values{"field": {""}}, now, testKnownTelemetryField); err == nil {
		t.Errorf("缺少 field 应报错")
	}
	if _, err := parseTelemetryHistoryQuery(url.Values{"field": {"NotARealField"}}, now, testKnownTelemetryField); err == nil {
		t.Errorf("不认识的字段应报错")
	}
	if _, err := parseTelemetryHistoryQuery(url.Values{"field": {"PackVoltage,PackCurrent,BMSState,EnergyRemaining,ModuleTempMax,ModuleTempMin"}}, now, testKnownTelemetryField); err == nil {
		t.Errorf("超过 5 个不同字段应报错")
	}
}

// TestParseTelemetryHistoryQueryWindow 时间窗：from<to、跨度 ≤7 天、RFC3339 校验。
func TestParseTelemetryHistoryQueryWindow(t *testing.T) {
	now := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	vals := url.Values{
		"field": {"PackVoltage"},
		"from":  {now.Add(-7 * 24 * time.Hour).Format(time.RFC3339)},
		"to":    {now.Format(time.RFC3339)},
	}
	q, err := parseTelemetryHistoryQuery(vals, now, testKnownTelemetryField)
	if err != nil {
		t.Fatalf("正好 7 天不应报错：%v", err)
	}
	if !q.From.Equal(now.Add(-7 * 24 * time.Hour)) {
		t.Errorf("from 不对：%s", q.From)
	}

	bad := []url.Values{
		{"field": {"PackVoltage"}, "from": {now.Add(-8 * 24 * time.Hour).Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}},
		{"field": {"PackVoltage"}, "from": {now.Format(time.RFC3339)}, "to": {now.Format(time.RFC3339)}},
		{"field": {"PackVoltage"}, "from": {"not-a-time"}},
		{"field": {"PackVoltage"}, "to": {"not-a-time"}},
	}
	for i, v := range bad {
		if _, err := parseTelemetryHistoryQuery(v, now, testKnownTelemetryField); err == nil {
			t.Errorf("第 %d 个非法时间窗应报错：%v", i, v)
		}
	}
}

// TestParseTelemetryHistoryQueryLimit limit：默认 500、上限 2000（超了夹到 2000）、非法报错。
func TestParseTelemetryHistoryQueryLimit(t *testing.T) {
	now := time.Date(2026, 12, 27, 2, 0, 0, 0, time.UTC)
	q, err := parseTelemetryHistoryQuery(url.Values{"field": {"PackVoltage"}, "limit": {"9999"}}, now, testKnownTelemetryField)
	if err != nil {
		t.Fatalf("limit 超上限不应报错（应夹到 2000）：%v", err)
	}
	if q.Limit != 2000 {
		t.Errorf("limit 上限应为 2000，实际 %d", q.Limit)
	}
	for _, bad := range []string{"0", "-1", "abc"} {
		if _, err := parseTelemetryHistoryQuery(url.Values{"field": {"PackVoltage"}, "limit": {bad}}, now, testKnownTelemetryField); err == nil {
			t.Errorf("limit=%q 应报错", bad)
		}
	}
}

// TestTelemetryHistoryPointsOrderAndTruncate DESC 查出来的行 → 升序点；只保留最近 limit 条并标 truncated。
func TestTelemetryHistoryPointsOrderAndTruncate(t *testing.T) {
	base := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	v1, v2 := 1.0, 2.0
	rows := []telemetrySeriesRow{ // DESC：最新的在前
		{At: base.Add(3 * time.Minute), Num: &v2},
		{At: base.Add(2 * time.Minute), Num: &v1},
		{At: base.Add(time.Minute), Num: &v1},
	}
	pts, truncated := telemetryHistoryPoints(rows, 2)
	if !truncated {
		t.Errorf("3 条 > limit 2 ⇒ 应标 truncated")
	}
	if len(pts) != 2 {
		t.Fatalf("应保留 2 条，实际 %d", len(pts))
	}
	if !pts[0].At.Equal(base.Add(2*time.Minute)) || !pts[1].At.Equal(base.Add(3*time.Minute)) {
		t.Errorf("应保留最近 2 条并按时间升序：%v", pts)
	}

	pts2, truncated2 := telemetryHistoryPoints(rows, 10)
	if truncated2 {
		t.Errorf("未超限不应标 truncated")
	}
	if len(pts2) != 3 || !pts2[0].At.Equal(base.Add(time.Minute)) {
		t.Errorf("未超限应按时间升序返回全部 3 条：%v", pts2)
	}
}

// TestTelemetryHistoryPointTypes num / bool / text 三选一，不重复塞原始文本。
func TestTelemetryHistoryPointTypes(t *testing.T) {
	base := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	rows := []telemetrySeriesRow{
		{At: base.Add(3 * time.Minute), Text: "BMSStateStandby"},
		{At: base.Add(2 * time.Minute), Text: "true", Bool: boolp(true)},
		{At: base.Add(time.Minute), Text: "382.4", Num: f64(382.4)},
	}
	pts, _ := telemetryHistoryPoints(rows, 10)
	if pts[0].Num == nil || *pts[0].Num != 382.4 || pts[0].Text != "" {
		t.Errorf("数值点应只带 num：%+v", pts[0])
	}
	if pts[1].Bool == nil || !*pts[1].Bool || pts[1].Text != "" {
		t.Errorf("布尔点应只带 bool：%+v", pts[1])
	}
	if pts[2].Text != "BMSStateStandby" || pts[2].Num != nil || pts[2].Bool != nil {
		t.Errorf("文本点应只带 text：%+v", pts[2])
	}
}

// TestTelemetryHistoryResponseContract time_basis 明说服务端接收时间；单位未核对前 null。
func TestTelemetryHistoryResponseContract(t *testing.T) {
	resp := telemetryHistoryResponse{
		VIN:       "TESTVIN",
		TimeBasis: "server_received_at",
		Units:     map[string]*string{"PackVoltage": nil},
		Series:    map[string][]telemetryHistoryPoint{"PackVoltage": {}},
	}
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	s := string(b)
	for _, want := range []string{
		`"time_basis":"server_received_at"`,
		`"units":{"PackVoltage":null}`,
		`"PackVoltage":[]`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("响应 JSON 缺少 %s：%s", want, s)
		}
	}
}
