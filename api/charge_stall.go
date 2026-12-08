package main

import (
	"fmt"
	"strings"
	"time"
)

// ---------- 「充电停住了」判定（**进行中**的那场会话） ----------
//
// ## 为什么需要它（v0.222.0）
//
// ADR #133（v0.220.0）把「车端 charging_state」从**已结束**会话的结局判定里拿掉，
// 并把 `interrupted` / `no_power` 两个结局值**保留**下来，
// 明写它们真正可行动的场景是「**DB 会话还开着**、而车端说停了」
// ⇒ 那就是**本文件**。
//
// ## 现状的洞（实测）
//
// 「还在充吗」历来只看 **DB 里那条会话闭没闭合**（[IsChargeActive]，api/charge_active.go）
// ⇒ **不看车端在不在充** ⇒ 于是同一屏会出现：
//
//	车况页绿色卡：「充电中 · 功率 0 kW · 已充入 62 度」
//	「电池状态」卡：「已停止充电（枪还插着）」
//
// ⇒ **同一件事两个说法**，而且绿色那张是**假现状**（车端早就不充了）。
//
// ## 判据（每一条都必须成立，缺一不可）
//
//	① DB 说这场会话**还开着**（不是 TeslaMate 的残留 ⇒ 走 [IsChargeActive]）
//	② 车端 `charging_state` ∈ {Stopped, NoPower}（**官方枚举**，其余一律不判）
//	③ 这份车端读数**是现在的**（车醒着 ⇒ 不许拿「上次已知」当现状）
//	④ `charge_port_latch` = true（**枪还插着**）
//	⑤ `scheduled_charging_pending` ≠ true（**不是预约等待**）
//	⑥ 我们**看着**它没在充：最新那条采样**够新**且**功率为 0**
//	⑦ 「停了多久」≥ [chargeStallMinMinutes]（抖动不算）
//
// ⚠️ ④ 为什么必须：枪没插 ⇒ 车端说「停止」只是**正常**（拔枪走了）
//   ⇒ 那是采集里的残留会话，不是什么故障 ⇒ 不归这条判据管。
// ⚠️ ⑤ 为什么必须：**预约充电等待**时车端也说「停止」⇒ 那是**正常**。
// ⚠️ ⑥ 为什么必须：采集器停更时我们**看不见**车
//   ⇒ 「没在充」是**不知道**，不是「停了」（宁可说不知道，不可编）。
// ⚠️ ⑦ 为什么必须：实测 2026-11-20 会话 99 有一段「插着但 0 kW」只持续 **74 秒**
//   ⇒ 少于 5 分钟的一律当抖动，不报。
//
// ⚠️ **阈值是「按抖动定的」，不是按真故障定的** ——
// 本机历史上**没有**「持续停住」的样本（唯一一段 0 kW 只有 74 秒）
// ⇒ 下次真出现时**回读确认**这条阈值合不合适（与 v0.220.0 那条窄带同理）。

const (
	// chargeStallMinMinutes 「停了多久」才算停住（分钟）。
	//
	// ⚠️ 依据：实测 2026-11-20 会话 99 有 **74 秒**的「插着但 0 kW」（真·抖动）
	// ⇒ 5 分钟能把抖动挡在外面，又不至于让真故障拖太久才报。
	chargeStallMinMinutes = 5
	// chargeStallSampleFreshMinutes 最新采样必须有多新，才算「我们看着它没在充」（分钟）。
	//
	// ⚠️ 采集器停更（重启 / 断网）时采样会停 ⇒ 那时我们**看不见**车
	// ⇒ 不能拿「我们没看见它在充」说「它停了」。
	chargeStallSampleFreshMinutes = 15
)

// ChargeStallFacts 判定「充电停住了」所需的全部事实。
type ChargeStallFacts struct {
	// ActiveCharging DB 说这场会话**还开着**（[IsChargeActive] 的结论）。
	ActiveCharging bool
	// FleetState 车端**此刻**的 charging_state（官方枚举，空 = 没读到）。
	FleetState string
	// FleetFresh 这份车端读数**是现在的**（车醒着；车睡着 ⇒ 只是上次已知值）。
	FleetFresh bool
	// PortLatched 官方 charge_port_latch：**枪还插着**吗（nil = 没读到）。
	PortLatched *bool
	// ScheduledPend 官方 scheduled_charging_pending：**预约等待**吗（nil = 没读到）。
	ScheduledPend *bool
	// LastChargingAt 最后一次看到「真在充」（采样里 charger_power > 0 的最后一格）。
	LastChargingAt *time.Time
	// LastSampleAt 最新一条采样的时刻（判断我们还看不看得见车）。
	LastSampleAt *time.Time
	// LastSampleKW 最新那条采样的充电功率（kW）。0 = 我们看着它没在充。
	LastSampleKW *int
	// Now 判定时刻。
	Now time.Time
	// Soc 当前电量（%）。
	Soc *int
	// EnergyAdded 本次已充入（kWh）。
	EnergyAdded *float64
}

// ChargeStall 「充电停住了」这个结论（服务端算好；App / 推送 / Hermes 都只读它）。
type ChargeStall struct {
	// Stalled 是不是真的停住了（false = 没有这回事，别显示）。
	Stalled bool `json:"stalled"`
	// Outcome 枚举：interrupted（枪插着、车端停了）/ no_power（枪插着、桩没供电）。
	//
	// ⚠️ 复用**既有**的两个结局值（ADR #133 保留的那两个）⇒ 契约不许无声新增。
	Outcome string `json:"outcome"`
	// Verdict 一句结论（**服务端唯一一份**，ADR #41；App 常驻印它）。
	Verdict string `json:"verdict"`
	// Detail 事实行（充到多少 / 充了多少 / 停了多久）。
	Detail string `json:"detail"`
	// Advice 给用户的**下一步**（推送正文里那一句；也是服务端一份）。
	Advice string `json:"advice"`
	// Minutes 已经停了多久（分钟）。
	Minutes int `json:"minutes"`
	// Since 从什么时候开始停的（= 最后一次看到真在充的时刻）。
	Since *time.Time `json:"since"`
}

// EvaluateChargeStall 判定「充电停住了」（纯函数，可单测）。
//
// ⚠️ 判不出来 ⇒ 返回零值（Stalled=false）⇒ **不显示、不推送**
// （宁可不说，也不说错 —— 这是本项目的底线）。
func EvaluateChargeStall(f ChargeStallFacts) ChargeStall {
	out := ChargeStall{}

	// ① 会话还开着？
	if !f.ActiveCharging {
		return out
	}

	// ② 车端说「停了」/「桩没供电」？（**官方枚举**；其余一律不判）
	var outcome string
	switch f.FleetState {
	case ChargeStateStopped:
		outcome = OutcomeInterrupted
	case ChargeStateNoPower:
		outcome = OutcomeNoPower
	default:
		return out
	}

	// ③ 读数是现在的？（车睡着 ⇒ 上次已知值不能当现状）
	if !f.FleetFresh {
		return out
	}

	// ④ 枪还插着？（没插 ⇒ 拔枪走了，是正常，不是故障）
	if f.PortLatched == nil || !*f.PortLatched {
		return out
	}

	// ⑤ 不是预约等待？（预约时车端也说「停止」⇒ 正常）
	if f.ScheduledPend != nil && *f.ScheduledPend {
		return out
	}

	// ⑥ 我们**看着**它没在充：最新采样够新，且那一格的功率是 0。
	if f.LastSampleAt == nil {
		return out
	}
	if f.Now.Sub(*f.LastSampleAt) > chargeStallSampleFreshMinutes*time.Minute {
		return out
	}
	if f.LastSampleKW == nil || *f.LastSampleKW > 0 {
		return out
	}

	// ⑦ 停了多久？≥ 阈值（抖动不算）
	if f.LastChargingAt == nil {
		return out
	}
	minutes := int(f.Now.Sub(*f.LastChargingAt).Minutes())
	if minutes < chargeStallMinMinutes {
		return out
	}

	out.Stalled = true
	out.Outcome = outcome
	out.Minutes = minutes
	out.Since = f.LastChargingAt
	if outcome == OutcomeNoPower {
		out.Verdict = appCopyStallNoPower
	} else {
		out.Verdict = appCopyStallInterrupted
	}
	out.Detail = chargeStallDetail(out.Minutes, f.Soc, f.EnergyAdded)
	out.Advice = appCopyStallAdvice
	return out
}

// chargeStallDetail 拼「事实行」（≤ noteLineWidthLimit = 96）。
//
// ⚠️ 缺哪个数就少说哪个，**不填占位数字**（与 chargeDetail 同款规矩）。
func chargeStallDetail(minutes int, soc *int, energyAdded *float64) string {
	parts := []string{fmt.Sprintf(appCopyStallStalledTmpl, minutes)}
	if soc != nil {
		parts = append(parts, fmt.Sprintf(appCopyStallSocTmpl, *soc))
	}
	if energyAdded != nil {
		parts = append(parts, fmt.Sprintf(appCopyStallAddedTmpl, *energyAdded))
	}
	return strings.Join(parts, " · ")
}
