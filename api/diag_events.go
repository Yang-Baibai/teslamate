package main

import (
	"fmt"
	"log"
	"sync"
	"time"
)

// ⚠️ **v0.209.0**：诊断事件日志 —— 同一件事**只记「开始」与「结束」**。
//
// ## 为什么（2026-11-30 实测）
//
// 「两个来源口径不一致」这类诊断信息**每次请求**都会重算一遍
// ⇒ App 每 15 秒轮询一次 ⇒ 每 15 秒就有一条同样的日志。
// 本机实测（回读 api 容器 6 小时的日志）：
//
//	车窗口径冲突 105 条 ＋ 车门口径冲突 32 条 ＋ 锁车口径冲突 21 条
//	＋「门位字段取值不在 legacy 编码内」136 条
//	= **273 条**同一件事的重复
//
// ⇒ 真正的异常会被**淹没**在里面（出事了翻日志，先看到两百多条噪音）。
//
// ⚠️ 而这些分歧是**结构性**的：中国区轮询侧的门位编码**不透明**
// （实测出现过 8、32 这种不在 legacy {0,1,2} 里的值）⇒ 分歧**必然**反复发生。
//
// ## 规矩
//
//   - 同一件事（kind ＋ 内容）**开始时**记一条；
//   - **持续中不记**（哪怕重复了一千次）；
//   - **内容变了** ⇒ 旧的记「已恢复（持续 X）」、新的记「开始」
//     （口径变了本身就是信息）；
//   - 消失 ⇒ 记一条「已恢复（持续 X）」⇒ **持续时长留在日志里**。
//
// ⚠️ 这只改**诊断日志的节奏**，**不改变任何判定**：
// 冲突时仍然以官方编码那份为准（ADR #24）。
type diagEventRecorder struct {
	mu     sync.Mutex
	active map[string]map[string]time.Time // kind → 内容 → 开始时刻
	noted  map[string]time.Time            // kind → 上次「note」的时刻（心跳式限流）
}

// diagNoteCooldown 同一 kind 的「心跳式」诊断至少隔这么久才记一条。
const diagNoteCooldown = 5 * time.Minute

// diagEvents 全局唯一的那一个记录器（按 kind 分开计数）。
var diagEvents = newDiagEventRecorder()

func newDiagEventRecorder() *diagEventRecorder {
	return &diagEventRecorder{active: map[string]map[string]time.Time{}}
}

// report 报本轮某个 kind 的事件。
//
//   - key 非空且**这一类分歧还没在报** ⇒ 记一条 format 拼出来的日志（事件的「开始」）；
//   - key 非空但**这一类分歧已经在报** ⇒ **不记**
//     （⚠️ **v0.210.0**：分歧是「一件事」，**内容变只是它的样子** ——
//     实测车开着窗时两边反复跳（内容每分钟换一次）⇒ 旧规则会每分钟记一条
//     ⇒ 15 分钟 11 条噪音。⇒ **持续期间内容怎么变都不再记**，
//     只在**彻底结束**时记一条「已恢复（持续 X）」）；
//   - key 为空 ⇒ 本轮没有该事件 ⇒ 之前活跃的记「已恢复（持续 X）」。
func (r *diagEventRecorder) report(kind, key, format string, args ...any) {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil {
		r.active = map[string]map[string]time.Time{}
	}
	cur := r.active[kind]
	if cur == nil {
		cur = map[string]time.Time{}
		r.active[kind] = cur
	}
	// ① 本轮没有这个事件 ⇒ 之前活跃的都算「已恢复」
	if key == "" {
		for k, started := range cur {
			log.Printf("✅ %s 分歧已恢复（持续 %s）", kind, humanDuration(now.Sub(started)))
			delete(cur, k)
		}
		return
	}
	// ② 这一类分歧**已经在报** ⇒ 持续中（内容变不算新事）⇒ 不记
	if len(cur) > 0 {
		return
	}
	// ③ 第一次出现 ⇒ 记「开始」
	cur[key] = now
	log.Printf(format, args...)
}

// note 记一条**周期性**诊断（心跳式）。
//
// ⚠️ 与 report 的区别：report 记的是「事件的开始与结束」（同一件事只说一次），
// 而 note 记的是「**每轮都在发生**的状态」（例如某条静默路径的每一步结论）
// ⇒ 同一个 kind 最多每 [diagNoteCooldown] 一条 ⇒ 安静但一直能看出「它还活着、在哪一步」。
func (r *diagEventRecorder) note(kind, format string, args ...any) {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.noted == nil {
		r.noted = map[string]time.Time{}
	}
	if last, ok := r.noted[kind]; ok && now.Sub(last) < diagNoteCooldown {
		return
	}
	r.noted[kind] = now
	log.Printf(format, args...)
}

// humanDuration 把时长说成人话（诊断日志要能一眼看出「持续了多久」）。
func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d 小时 %d 分钟", int(d.Hours()), int(d.Minutes())%60)
	}
}
