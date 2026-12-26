package main

// ---------- Fleet Telemetry 时序落盘（tm_telemetry_series）----------
//
// 为什么需要它：
//
//	`tm_telemetry_vehicle_data` 只存每个字段的**最新值**（UPSERT），
//	做不了趋势/会话分析；本轮按 Gemini 三身份评审裁决新增单表时序落盘。
//
// ⚠️ **三道防线**（缺一不可，全部在消费端）：
//
//	1. retained 拦截 —— broker 重放的 retained 是**旧值**，绝不写时序表；
//	2. 在线闸门 —— 车离线时收到的任何消息都丢弃（不知道在线就不写）；
//	3. 精确值变化去重 —— 值没变不写（拦住车重连时的全量推送）。
//
// ⚠️ **不做死区阈值**：官方 proto 没写这些字段的单位 ⇒ 任何「<0.5」之类的阈值
//	都是猜单位（Gemini 第二轮订正）。车端 interval_seconds 已经限制了频率。
//
// ⚠️ 保留策略：热数据 90 天（每日清理一次）。本轮不做按月分区与会话聚合
//	（单车 90 天不足百万行；Gemini 裁决砍掉过度设计）。

import (
	"context"
	"database/sql"
	"log"
	"strconv"
	"sync"
	"time"
)

const (
	// telemetrySeriesRetentionDays 时序表热数据保留天数（Gemini 裁决：90 天）。
	telemetrySeriesRetentionDays = 90
	// telemetrySeriesCleanupInterval 清理任务间隔（每日一次）。
	telemetrySeriesCleanupInterval = 24 * time.Hour
)

// telemetrySeriesState 时序落盘的内存去重缓存（(vin, field) → 上次落盘值指纹）。
//
// ⚠️ 启动时从 tm_telemetry_series 的最后一行回填 ⇒ 进程重启后第一次收到同值
// 也不会重复写一行。
type telemetrySeriesState struct {
	mu   sync.Mutex
	last map[string]string
}

var telemetrySeries telemetrySeriesState

func telemetrySeriesKey(vin, field string) string { return vin + "\x00" + field }

// seed 用库里最后一行回填缓存。
func (s *telemetrySeriesState) seed(vin, field, fingerprint string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[string]string{}
	}
	s.last[telemetrySeriesKey(vin, field)] = fingerprint
}

// allow 判这一条该不该落盘（**原子**：查 + 写在同一把锁里）。
//
// 返回 true 时顺手把缓存更新成当前指纹；返回 false 时缓存不动
// （例如 retained/离线被挡下的值不该污染「上次落盘的值」）。
func (s *telemetrySeriesState) allow(vin, field, fingerprint string, retained, carOnline bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[string]string{}
	}
	key := telemetrySeriesKey(vin, field)
	if !telemetrySeriesDecision(retained, carOnline, s.last[key], fingerprint) {
		return false
	}
	s.last[key] = fingerprint
	return true
}

// forget 写入失败时撤销缓存（下次同值还能重试落盘）。
func (s *telemetrySeriesState) forget(vin, field string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.last, telemetrySeriesKey(vin, field))
}

// telemetryValueFingerprint 把一个遥测值压成用于去重的指纹。
//
// 纯函数（可单测）：同值（含类型漂移 "1" vs 1）→ 同指纹；不同值 → 不同指纹。
func telemetryValueFingerprint(v telemetryFieldValue) string {
	num := "n"
	if v.Num != nil {
		num = strconv.FormatFloat(*v.Num, 'g', -1, 64)
	}
	b := "b"
	if v.Bool != nil {
		b = strconv.FormatBool(*v.Bool)
	}
	return v.Text + "\x1f" + num + "\x1f" + b
}

// telemetrySeriesDecision 时序落盘的三道防线（纯函数，可单测）。
//
//	retained  —— 这条是 broker 重放的 retained（旧值）⇒ 不写
//	carOnline —— 车此刻在线吗（不知道 = 不在线）⇒ 不在线不写
//	prev/cur  —— 上次落盘的值指纹 / 这次的值指纹 ⇒ 相同不写
func telemetrySeriesDecision(retained, carOnline bool, prev, cur string) bool {
	if retained || !carOnline || prev == cur {
		return false
	}
	return true
}

// telemetryStoreSeries 落一条时序点（三道防线都在这里）。
func telemetryStoreSeries(vin, field string, payload []byte, retained bool) {
	if db == nil {
		return
	}
	online := telemetryState.carOnlineNow()
	v := parseTelemetryValue(payload)
	fp := telemetryValueFingerprint(v)
	if !telemetrySeries.allow(vin, field, fp, retained, online) {
		return
	}
	_, err := db.Exec(context.Background(), `
INSERT INTO tm_telemetry_series (vin, field, value_text, value_num, value_bool, received_at)
VALUES ($1,$2,$3,$4,$5, now())`,
		vin, field, v.Text, v.Num, v.Bool)
	if err != nil {
		telemetrySeries.forget(vin, field)
		log.Printf("⚠️  落遥测时序失败 %s/%s：%v", vin, field, err)
	}
}

// carOnlineNow 车此刻在线吗（内存态：**未知 ⇒ 不在线**）。
func (s *telemetryStreamState) carOnlineNow() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.carStatusKnown && s.carOnline
}

// seedTelemetryCarStatus 启动时从 tm_telemetry_connectivity 恢复车端在线状态。
//
// ⚠️ 内存态在进程重启后归零；不恢复的话，车在线时也会因为「不知道在线」
// 把第一批真实消息挡在时序表外（保守没错，但重启会白白丢一批）。
func seedTelemetryCarStatus(ctx context.Context) {
	if db == nil {
		return
	}
	var status string
	var at sql.NullTime
	err := db.QueryRow(ctx, `
SELECT status, COALESCE(created_at, first_seen_at)
FROM tm_telemetry_connectivity
ORDER BY COALESCE(created_at, first_seen_at) DESC
LIMIT 1`).Scan(&status, &at)
	if err != nil {
		log.Printf("ℹ️  读遥测连接状态失败（时序闸门按离线起步）：%v", err)
		return
	}
	ev := carStatusEvent{Status: status}
	if at.Valid {
		t := at.Time
		ev.At = &t
	}
	telemetryState.noteCarStatusEvent(ev)
}

// seedTelemetrySeriesCache 启动时用每个 (vin, field) 的最后一行回填去重缓存。
func seedTelemetrySeriesCache(ctx context.Context) {
	if db == nil {
		return
	}
	rows, err := db.Query(ctx, `
SELECT DISTINCT ON (vin, field) vin, field, value_text, value_num, value_bool
FROM tm_telemetry_series
ORDER BY vin, field, received_at DESC, id DESC`)
	if err != nil {
		log.Printf("ℹ️  读遥测时序缓存失败（按空缓存起步）：%v", err)
		return
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var vin, field, text string
		var num *float64
		var b *bool
		if err := rows.Scan(&vin, &field, &text, &num, &b); err != nil {
			continue
		}
		telemetrySeries.seed(vin, field, telemetryValueFingerprint(telemetryFieldValue{Text: text, Num: num, Bool: b}))
		n++
	}
	if n > 0 {
		log.Printf("ℹ️  遥测时序去重缓存已回填 %d 项", n)
	}
}

// purgeTelemetrySeries 删掉超过保留期的时序点。
//
// ⚠️ 走 received_at 索引；单车量级单次几千行，无锁表风险。
func purgeTelemetrySeries(ctx context.Context) {
	if db == nil {
		return
	}
	tag, err := db.Exec(ctx, `
DELETE FROM tm_telemetry_series
WHERE received_at < now() - ($1 * interval '1 day')`, telemetrySeriesRetentionDays)
	if err != nil {
		log.Printf("⚠️  清理遥测时序失败：%v", err)
		return
	}
	if n := tag.RowsAffected(); n > 0 {
		log.Printf("🧹 清理遥测时序 %d 行（保留 %d 天）", n, telemetrySeriesRetentionDays)
	}
}

// startTelemetrySeriesCleanup 启动每日清理（启动时先跑一次）。
func startTelemetrySeriesCleanup(ctx context.Context) {
	purgeTelemetrySeries(ctx)
	go func() {
		ticker := time.NewTicker(telemetrySeriesCleanupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				purgeTelemetrySeries(ctx)
			}
		}
	}()
}
