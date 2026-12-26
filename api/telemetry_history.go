package main

// ---------- 遥测时序查询（GET /api/v1/cars/{id}/telemetry_history）----------
//
// 本轮（Gemini 三身份评审裁决）只给只读查询：收口轮实车验真、脚本导出与
// 后续电池深度分析用；本轮 App 不调用。
//
// ⚠️ 时间基准是**服务端接收时间**（received_at）—— MQTT 载荷没有车端采集时刻，
// 不许把它说成「车端采样时间」。

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	telemetryHistoryDefaultLimit = 500
	telemetryHistoryMaxLimit     = 2000
	telemetryHistoryMaxFields    = 5
	telemetryHistoryDefaultSpan  = 24 * time.Hour
	telemetryHistoryMaxSpan      = 7 * 24 * time.Hour
)

// telemetryHistoryQuery 解析后的查询参数。
type telemetryHistoryQuery struct {
	Fields []string
	From   time.Time
	To     time.Time
	Limit  int
}

// parseTelemetryHistoryQuery 解析并校验查询参数（纯函数，可单测）。
//
// knownField 用于校验字段名（只认我们配置下发的遥测字段）。
func parseTelemetryHistoryQuery(raw url.Values, now time.Time, knownField func(string) bool) (telemetryHistoryQuery, error) {
	var q telemetryHistoryQuery
	rawFields := strings.TrimSpace(raw.Get("field"))
	if rawFields == "" {
		return q, fmt.Errorf("缺少 field 参数")
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(rawFields, ",") {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		if knownField != nil && !knownField(name) {
			return q, fmt.Errorf("不认识的遥测字段：%s", name)
		}
		seen[name] = true
		q.Fields = append(q.Fields, name)
	}
	if len(q.Fields) == 0 {
		return q, fmt.Errorf("缺少 field 参数")
	}
	if len(q.Fields) > telemetryHistoryMaxFields {
		return q, fmt.Errorf("field 最多 %d 个", telemetryHistoryMaxFields)
	}

	to := now
	if v := strings.TrimSpace(raw.Get("to")); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return q, fmt.Errorf("to 不是 RFC3339 时间：%s", v)
		}
		to = t
	}
	from := to.Add(-telemetryHistoryDefaultSpan)
	if v := strings.TrimSpace(raw.Get("from")); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return q, fmt.Errorf("from 不是 RFC3339 时间：%s", v)
		}
		from = t
	}
	if !from.Before(to) {
		return q, fmt.Errorf("from 必须早于 to")
	}
	if to.Sub(from) > telemetryHistoryMaxSpan {
		return q, fmt.Errorf("时间跨度最多 %d 天", int(telemetryHistoryMaxSpan/(24*time.Hour)))
	}
	q.From, q.To = from, to

	q.Limit = telemetryHistoryDefaultLimit
	if v := strings.TrimSpace(raw.Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return q, fmt.Errorf("limit 必须是正整数")
		}
		if n > telemetryHistoryMaxLimit {
			n = telemetryHistoryMaxLimit
		}
		q.Limit = n
	}
	return q, nil
}

// telemetrySeriesRow 时序表的一行（库里查出来的原始形态）。
type telemetrySeriesRow struct {
	At   time.Time
	Text string
	Num  *float64
	Bool *bool
}

// telemetryHistoryPoint 对外的一个时序点。
//
// ⚠️ 只带**类型化的那一个值**（num / bool / text 三选一），不把原始文本重复塞一遍。
type telemetryHistoryPoint struct {
	At   time.Time `json:"at"`
	Num  *float64  `json:"num,omitempty"`
	Text string    `json:"text,omitempty"`
	Bool *bool     `json:"bool,omitempty"`
}

// telemetryHistoryPoints 把 DESC 查出来的行（最多 limit+1 条）变成
// 时间升序的点，并判断是否被截断（只保留最近的 limit 条）。
func telemetryHistoryPoints(rows []telemetrySeriesRow, limit int) ([]telemetryHistoryPoint, bool) {
	truncated := false
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
		truncated = true
	}
	points := make([]telemetryHistoryPoint, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		p := telemetryHistoryPoint{At: r.At}
		switch {
		case r.Num != nil:
			p.Num = r.Num
		case r.Bool != nil:
			p.Bool = r.Bool
		default:
			p.Text = r.Text
		}
		points = append(points, p)
	}
	return points, truncated
}

// telemetryHistoryResponse GET /api/v1/cars/{id}/telemetry_history 的返回。
type telemetryHistoryResponse struct {
	VIN       string    `json:"vin"`
	TimeBasis string    `json:"time_basis"`
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	Truncated bool      `json:"truncated"`
	// Units 每个字段的单位 —— 官方 proto 没标单位 ⇒ 实车验真前一律 null（不知道）。
	Units  map[string]*string                 `json:"units"`
	Series map[string][]telemetryHistoryPoint `json:"series"`
}

// loadTelemetryHistory 读一个字段的时间段明细（DESC 取最近 limit+1 条）。
func loadTelemetryHistory(ctx context.Context, vin, field string, from, to time.Time, limit int) ([]telemetryHistoryPoint, bool, error) {
	if db == nil {
		return nil, false, fmt.Errorf("数据库未就绪")
	}
	rows, err := db.Query(ctx, `
SELECT received_at, value_text, value_num, value_bool
FROM tm_telemetry_series
WHERE vin = $1 AND field = $2 AND received_at >= $3 AND received_at <= $4
ORDER BY received_at DESC, id DESC
LIMIT $5`, vin, field, from, to, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var recs []telemetrySeriesRow
	for rows.Next() {
		var rec telemetrySeriesRow
		if err := rows.Scan(&rec.At, &rec.Text, &rec.Num, &rec.Bool); err != nil {
			return nil, false, err
		}
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	points, truncated := telemetryHistoryPoints(recs, limit)
	return points, truncated, nil
}

// handleTelemetryHistory GET /api/v1/cars/{id}/telemetry_history
func handleTelemetryHistory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "车 id 无效")
		return
	}
	ctx := r.Context()
	vin, err := carVIN(ctx, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	q, err := parseTelemetryHistoryQuery(r.URL.Query(), time.Now(), func(name string) bool {
		_, ok := telemetryFields[name]
		return ok
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out := telemetryHistoryResponse{
		VIN:       vin,
		TimeBasis: "server_received_at",
		From:      q.From,
		To:        q.To,
		Units:     map[string]*string{},
		Series:    map[string][]telemetryHistoryPoint{},
	}
	for _, field := range q.Fields {
		out.Units[field] = nil
		points, truncated, err := loadTelemetryHistory(ctx, vin, field, q.From, q.To, q.Limit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		out.Series[field] = points
		if truncated {
			out.Truncated = true
		}
	}
	writeJSON(w, out)
}
