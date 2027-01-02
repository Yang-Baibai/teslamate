package main

// ---------- 充电口盖开合态 ＋ 除霜态（/status 透出） ----------
//
// ## 为什么有它
//
// 阶段 3 车控首批（充电口盖开/关、最大除霜开/关）已经能**发指令**，
// 但 /status **读不回**这两件事的状态 ⇒「能发指令、看不到状态」的盲操作缺口
// （docs/42 §6 第 7 条）。
//
// ## 官方依据（逐字，不是推断）
//
// ① 遥测字段名与枚举：teslamotors/fleet-telemetry → protos/vehicle_data.proto
//
//	ChargePortDoorOpen = 183  boolean
//	DefrostMode        = 188  DefrostModeState enum
//	DefrostModeState：Unknown=0 / Off=1 / Normal=2 / Max=3 / AutoDefog=4
//	RearDefrostEnabled = 255  boolean
//
// ② 官方 Fleet Telemetry「Available Data」表的 **Vehicle Data Equivalent** 列
//	（developer.tesla.com/docs/fleet-api/fleet-telemetry/available-data）：
//
//	ChargePortDoorOpen ↔ charge_state.charge_port_door_open
//	    "Indicates whether the charge port door is open based only on the door potentiometer."
//	DefrostMode        ↔ climate_state.defrost_mode
//	    "The state of the vehicle defrost."
//	RearDefrostEnabled ↔ climate_state.is_rear_defroster_on
//	    "If rear defrost is enabled."
//
// ③ 本车实测（2026-12-31 回读线上 vehicle_data）：
//
//	charge_state.charge_port_door_open = false
//	climate_state.defrost_mode          = 0
//	climate_state.is_front_defroster_on = false
//	climate_state.is_rear_defroster_on  = false
//
// ## 数据来源：轮询缓存的 Fleet API vehicle_data
//
// ⚠️ **遥测侧本轮没有订阅这三个字段**（telemetryFields 里没有 ChargePortDoorOpen /
//   DefrostMode / RearDefrostEnabled）⇒ 数据只能来自轮询缓存
//   ⇒ **车睡着时读数停更** ⇒ 新鲜度用**同一条**判据（[cabinReadingCurrent]，ADR #38）。
//
// ## ⚠️ defrost_mode 的整数编码**不生成中文结论**
//
// 官方 proto 给的 `DefrostModeState`（Unknown/Off/Normal/Max/AutoDefog）是**遥测侧**的编码；
// 轮询侧 `climate_state.defrost_mode` 是**整数**，两边是否逐字同编码**未核实**
// ⇒ 本轮**只透出原值**，**不据此生成中文**；
//   中文结论只由两个**布尔**（前后除霜）给出（布尔没有编码歧义）。
//
// ⚠️ **为什么不能默认两边编码相同**：官方「Vehicle Data Equivalent」列只说明
//   「**是哪个字段**」，**没说两边编码相同** —— 本项目在车窗上已经踩过这个坑
//   （轮询 fd_window 全 0 =「关」，遥测同刻给 WindowStateClosed = 枚举 1
//   ⇒ 见 api/tesla.go 的 windowFields 注释）。
//
// ⇒ 待真车验证：`max_defrost_on` 之后 defrost_mode 取什么值 ⇒ 再补中文映射。

import (
	"time"
)

// PortDefrost 充电口盖与除霜的当下状态（服务端唯一一份口径）。
//
// ⚠️ **每个可空字段都是刻意的**（ADR #25）：
//
//	nil = **没读到**（车没推 / 轮询缓存停更 / 值认不出来）
//	≠「关着」。
//
// ⇒ 「读不到」绝不能被说成「关着」（那是假安全）。
type PortDefrost struct {
	// PortDoorOpen 充电口盖是否打开（官方 charge_state.charge_port_door_open）。
	PortDoorOpen *bool `json:"port_door_open"`
	// PortDoorText 充电口盖的中文结论（服务端唯一一份，ADR #41）。
	PortDoorText string `json:"port_door_text"`
	// DefrostMode 官方 climate_state.defrost_mode 的**原值**（整数）。
	//
	// ⚠️ 编码口径见文件头 ⇒ 本轮**不**据此生成中文结论。
	DefrostMode *int `json:"defrost_mode"`
	// FrontDefrostOn 前除霜是否开着（官方 climate_state.is_front_defroster_on）。
	FrontDefrostOn *bool `json:"front_defrost_on"`
	// RearDefrostOn 后除霜是否开着（官方 climate_state.is_rear_defroster_on）。
	RearDefrostOn *bool `json:"rear_defrost_on"`
	// DefrostText 除霜的中文结论（只由上面两个布尔推出 ⇒ 没有编码歧义）。
	DefrostText string `json:"defrost_text"`
	// Stale 这份读数是不是「车断线前的最后已知值」（车睡着 ⇒ true）。
	Stale bool `json:"stale"`
	// At 这份读数的**车端时刻**（官方 charge_state.timestamp）。
	At *time.Time `json:"at"`
}

// portDefrostFromRaw 从缓存的原始 vehicle_data 里取充电口盖与除霜（纯函数，可单测）。
//
// ⚠️ 没读到的字段一律 nil，**不压成 false** ——
// 「没读到」与「盖子是关着的」是完全不同的两件事。
func portDefrostFromRaw(raw map[string]any) (PortDefrost, bool) {
	if raw == nil {
		return PortDefrost{}, false
	}
	cs, _ := raw["charge_state"].(map[string]any)
	cl, _ := raw["climate_state"].(map[string]any)
	pd := PortDefrost{}
	if cs != nil {
		if v, ok := cs["charge_port_door_open"].(bool); ok {
			pd.PortDoorOpen = &v
		}
	}
	if cl != nil {
		pd.DefrostMode = numIntField(cl, "defrost_mode")
		if v, ok := cl["is_front_defroster_on"].(bool); ok {
			pd.FrontDefrostOn = &v
		}
		if v, ok := cl["is_rear_defroster_on"].(bool); ok {
			pd.RearDefrostOn = &v
		}
	}
	// 一个字段都没读到 ⇒ 当作「不知道」。
	if pd.PortDoorOpen == nil && pd.DefrostMode == nil &&
		pd.FrontDefrostOn == nil && pd.RearDefrostOn == nil {
		return PortDefrost{}, false
	}
	// 车端时刻（官方 charge_state.timestamp，**毫秒**）。
	if cs != nil {
		if ts, ok := cs["timestamp"].(float64); ok && ts > 0 {
			t := time.UnixMilli(int64(ts)).UTC()
			pd.At = &t
		}
	}
	return pd, true
}

// renderPortDoorText 充电口盖的中文结论（服务端唯一一份）。
func renderPortDoorText(open *bool) string {
	if open == nil {
		return appCopyPortDoorUnknown
	}
	if *open {
		return appCopyPortDoorOpen
	}
	return appCopyPortDoorClosed
}

// renderDefrostText 除霜的中文结论（只由两个布尔推出）。
//
// ⚠️ 两边都没读到 ⇒ 「状态未知」（**不是**「都没开」—— 那是假安全）。
func renderDefrostText(front, rear *bool) string {
	if front == nil && rear == nil {
		return appCopyDefrostUnknown
	}
	f := front != nil && *front
	r := rear != nil && *rear
	switch {
	case f && r:
		return appCopyDefrostFrontRear
	case f:
		return appCopyDefrostFront
	case r:
		return appCopyDefrostRear
	default:
		return appCopyDefrostOff
	}
}

// currentPortDefrost 充电口盖与除霜的当下状态（全局入口）。
//
// ⚠️ pollState = 车端 state（online / asleep / offline）⇒
//
//	「这份读数是不是当前的」用 [cabinReadingCurrent] 判
//	（与充电状态、车内外温度同一个答案，ADR #38）。
func currentPortDefrost(raw map[string]any, pollState string) *PortDefrost {
	pd, ok := portDefrostFromRaw(raw)
	if !ok {
		return nil
	}
	pd.Stale = !cabinReadingCurrent(pollState)
	pd.PortDoorText = renderPortDoorText(pd.PortDoorOpen)
	pd.DefrostText = renderDefrostText(pd.FrontDefrostOn, pd.RearDefrostOn)
	return &pd
}
