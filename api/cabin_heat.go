package main

// ---------- 座舱闷热：判定与文案都在服务端（v0.129.0） ----------
//
// ## 为什么有这个
//
// 本机实测（2026-11-04 查库，71 天有采样的日子）：
//
//   · 座舱峰值 ≥ 45℃ 的有 **17 天（24%）**；
//   · 最高 **62.4℃**（2026-09-29，**车外才 34.0℃**）。
//
// ⇒ 暴晒后车内比车外高 20~30℃ 是这台车的**常态**，不是偶发。
//
// ## 为什么**不做主动推送**
//
// 暴晒后的座舱温度**只有在车被唤醒时才能读到**（车睡着时传感器不报）
// ⇒ 能读到的那一刻，**用户已经在车旁边了**
// ⇒ 「提前预警」没有数据源；而 App / 飞书正好在那一刻能被打开
// ⇒ 正确的出口是 **App 的座舱卡**（上车前那一秒），不是推送。
//
// ## 分工（ADR #38 / #41）
//
//   · **服务端**判「闷不闷热」并**生成中文文案**（本文件）；
//   · App / Hermes **只透传**（不许自己比阈值、不许自己写文案）。

import (
	"fmt"
	"strconv"
	"time"
)

// cabinHotC 「座舱闷热」的阈值（℃）。
//
// ⚠️ 依据是**本机实测**，不是拍的：71 天里有 **17 天（24%）**座舱峰值 ≥ 45℃，
// 最高 62.4℃（车外 34.0℃）⇒ 这是常态 ⇒ 取 45℃：
// 既覆盖「明显闷热」，又不会天天都在报（实测 ≥ 50℃ 的只有 9 天）。
const cabinHotC = 45.0

// CabinHeat 座舱闷热的**服务端结论**。
type CabinHeat struct {
	// Hot 现在闷不闷热。
	Hot bool `json:"hot"`
	// InsideC 车内温度（℃）；nil = 没读到。
	InsideC *float64 `json:"inside_c"`
	// OutsideC 车外温度（℃）；nil = 没读到。
	OutsideC *float64 `json:"outside_c"`
	// Text 闷热时的那句**中文原文**（服务端唯一一份，ADR #41）；不闷热时为空。
	Text string `json:"text"`
	// At 读数时刻（车况数据的时间）。
	At *time.Time `json:"at"`
}

// cabinReadingCurrent 车端读数（车内温度）是不是「现在的」。
//
// ⚠️ **判据只有一个**：车醒着没有（[pollSnapshotStale]）——
// 「同一份 positions 数据是不是当前的」只能有一个答案（ADR #38 的同一条纪律）。
//
// ⚠️ **为什么不用「超过 N 小时」**：
//
//	positions.inside_temp 是**车醒着时才更新**的稀疏列（实测非空率仅 3.5%）
//	⇒ 车睡着后它停在**停车那一刻**的值；
//	「停多久」与「读数是不是现在的」是**两件事** ——
//	停 1 小时（刚暴晒）读数可能 55℃，停 22 小时（夜里）读数可能 25.8℃。
//	⇒ 任何「N 小时」门槛都会在**两个方向**上说错话：
//	  门槛太长 ⇒ 停车一整天的暴晒读数被当成「现在」（**假安全**）；
//	  门槛太短 ⇒ 车刚停 10 分钟就说「读不到」。
//
// ⚠️ 未知（states 里没有状态 / 状态不认识）⇒ 当陈旧（宁可说不知道，不可编）。
//
// ⚠️ **v0.142.0**：它现在**同时**管**车内与车外**两个温度 ——
//
//	两者在 positions 表里是**同一批行**（实测非空数完全相同：61709 行，
//	最后一条读数的时刻也相同）⇒ 同一个判据、同一份新鲜度。
//	⇒ 顶层 inside_temp 与 outside_temp 的新鲜度**必然一致**，
//	  不会出现「车内说读不到、车外却报 22.5℃」这种自相矛盾。
func cabinReadingCurrent(pollState string) bool {
	return !pollSnapshotStale(pollState)
}

// rangeOutsideTemp 车外温度读数 → 「**当前**读到的车外温度」（纯函数，可单测）。
//
// ⚠️ **v0.142.0**：判据与顶层 /status **同一个**（[cabinReadingCurrent]）——
//
//	「同一份 positions 数据是不是当前的」只能有一个答案（ADR #38）。
//
//	⇒ **顶层 /status 与续航 /range_estimate 都调这一个函数**
//	  ⇒ 两个出口的「车外温度」必然**同时为空或同时有值**
//	    （契约自检逐条比对；同一个事实不许有两个出口各说各话）。
//
// ⚠️ 读数陈旧（车睡着 ⇒ positions.outside_temp 停在停车那一刻）⇒
//
//	**当前读数给 nil** ⇒ 续航模型**不拿旧气温做温度修正**
//	（宁可不做，不可编 —— 28 小时前的 22.5℃ 不是今天的气温）。
//
// ⚠️ 但**信息不丢**：上次读到的值与它的时刻照样给（last / readAt）。
func rangeOutsideTemp(v *float64, at *time.Time, state string) (cur *float64, last *float64, readAt *time.Time, stale bool) {
	stale = !cabinReadingCurrent(state)
	last = v
	readAt = at
	if !stale {
		cur = v
	}
	return
}

// cabinHeat 判「座舱闷热」并出文案（纯函数，可单测）。
//
// 参数：
//   - insideC：车内温度（℃）
//   - outsideC：车外温度（℃），可 nil（没读到）
//   - at：读数时刻（车端采集时刻，不是落地时刻）
//   - stale：这个读数**是不是当前的**（不是「数据多久没更新」）
//     判据见 [cabinReadingCurrent]（车醒着没有）。
//
// ⚠️ **v0.137.0**：这里原来收的是 `s.DataStale`（**24 小时**门槛），
// 而同一 handler 里空调那一侧用的是 pollSnapshotStale ⇒
// 同一份 positions 数据、**两个口径**、可能给出**相反**的答案。
//
// ⚠️ **不暗示方向**（趋势 / ↑ ↓ →）—— 这里只报事实与该做的事。
// ⚠️ **温度读数差 0.1℃ 就换算成「度」**（不是「°C」）：界面那一行用「℃」，
//
//	这里跟着同一口径，别一处一种写法。
func cabinHeat(insideC, outsideC *float64, at *time.Time, stale bool) *CabinHeat {
	if insideC == nil || stale {
		// 读不到 / 数据太旧 ⇒ **不知道**（红线第 2 条：宁可说不知道，不可编）。
		return nil
	}
	ch := &CabinHeat{
		Hot:      *insideC >= cabinHotC,
		InsideC:  insideC,
		OutsideC: outsideC,
		At:       at,
	}
	if !ch.Hot {
		return ch
	}
	// ⚠️ **v0.204.0**：措辞搬进 api/app_copy.go（唯一定义处）⇒
	//   宽度受闸门 26 约束（原来这句 **47 宽** ⇒ 超上限 ⇒ 字墙风险）。
	if outsideC != nil {
		ch.Text = fmt.Sprintf(appCopyCabinHeatBothTmpl,
			strconv.FormatFloat(*insideC, 'f', 1, 64), strconv.FormatFloat(*outsideC, 'f', 1, 64))
	} else {
		ch.Text = fmt.Sprintf(appCopyCabinHeatOneTmpl, strconv.FormatFloat(*insideC, 'f', 1, 64))
	}
	return ch
}
