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
//	⚠️ 官方遥测**没有前除霜布尔字段**（Available Data 除霜相关只有
//	DefrostForPreconditioning / DefrostMode / RearDefrostEnabled）
//	⇒ front_defrost_on **只能**来自轮询 climate_state.is_front_defroster_on；
//	  遥测没有就是「不知道」，不拿 DefrostMode 推。
//
// ③ 本车实测：
//   - 2026-12-31 回读线上 vehicle_data：
//     charge_state.charge_port_door_open=false、climate_state.defrost_mode=0、
//     is_front_defroster_on=false、is_rear_defroster_on=false
//   - 2026-12-30 max_defrost_on → defrost_mode=2、前后除霜=true（docs/42 §8）
//     max_defrost_off → defrost_mode 2→0、前后除霜=false（空调仍在运行）
//     ⇒ **轮询整数编码实测 0=关闭、2=最大除霜**，与官方遥测枚举
//     （Off=1 / Normal=2 / Max=3）**不是同一套编码**；1/3/4 轮询侧未验证。
//
// ## 数据来源：轮询 ＋ 遥测（按采集时刻取更新者）
//
// ⚠️ **本轮之前的结论（已就地订正，保留痕迹）**：
//
//	原文：「遥测侧本轮没有订阅这三个字段 ⇒ 数据只能来自轮询缓存」
//	⇒ **已订正**：telemetryFields 现已订阅 ChargePortDoorOpen / DefrostMode /
//	RearDefrostEnabled ⇒ 车睡着时遥测也能给「断线前的最后已知值」。
//	/status 现在把**轮询与遥测**两份按采集时刻取更新者（缺一边用另一边），
//	每个被选中的字段各自带 At/Stale ⇒ 块级 stale 保守取「任一被选中字段旧即旧」，
//	At 取被选中字段里**最旧**的那个（与门窗/座舱同一套口径）。
//
// ## ⚠️ defrost_mode 中文按**来源编码**分别映射（2027-01-02 订正）
//
//	原文：「defrost_mode 只透出原值，不生成中文结论」（当时两边编码未核实）
//	⇒ **已就地订正**：§8 实测已给出轮询编码 0=关闭、2=最大除霜，且与遥测官方
//	枚举不同 ⇒ 现在按来源分别映射，并用 defrost_mode_source 明示原始值属于哪套编码：
//
//	  轮询（climate_state.defrost_mode）：0=除霜已关闭、2=最大除霜；其余值（1/3/4…）
//	    **未验证** ⇒「除霜模式未知」，原值仍透出，不猜。
//	  遥测（官方 DefrostModeState）：0 Unknown→未知、1 Off→关闭、2 Normal→普通除霜、
//	    3 Max→最大除霜、4 AutoDefog→自动除雾；认不出的值/枚举名按「没读到」。
//
//	⇒ 两套编码**绝不互套**：同一个整数 2 在轮询是「最大除霜」、在遥测是「普通除霜」。

import (
	"strconv"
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
	// PortDoorOpen 充电口盖是否打开（官方 charge_state.charge_port_door_open /
	// 遥测 ChargePortDoorOpen）。
	PortDoorOpen *bool `json:"port_door_open"`
	// PortDoorText 充电口盖的中文结论（服务端唯一一份，ADR #41）。
	PortDoorText string `json:"port_door_text"`
	// DefrostMode 除霜模式的**原值**（整数）。
	//
	// ⚠️ 编码随来源不同：轮询实测 0=关闭 / 2=最大除霜（1/3/4 未验证）；
	// 遥测是官方 DefrostModeState 0..4。来源见 DefrostModeSource。
	DefrostMode *int `json:"defrost_mode"`
	// DefrostModeText 除霜模式的中文结论（按来源编码映射；未验证/读不到 ⇒「除霜模式未知」）。
	DefrostModeText string `json:"defrost_mode_text"`
	// DefrostModeSource DefrostMode 原始值属于哪套编码（"telemetry" / "poll" / ""）。
	DefrostModeSource string `json:"defrost_mode_source"`
	// FrontDefrostOn 前除霜是否开着（官方 climate_state.is_front_defroster_on）。
	//
	// ⚠️ 官方遥测**没有**前除霜布尔字段 ⇒ 这一项只能来自轮询；遥测不参与。
	FrontDefrostOn *bool `json:"front_defrost_on"`
	// RearDefrostOn 后除霜是否开着（climate_state.is_rear_defroster_on /
	// 遥测 RearDefrostEnabled）。
	RearDefrostOn *bool `json:"rear_defrost_on"`
	// DefrostText 除霜的中文结论（只由上面两个布尔推出 ⇒ 没有编码歧义）。
	DefrostText string `json:"defrost_text"`
	// Stale 这份读数是不是「车断线前的最后已知值」（车睡着/离线 ⇒ true）。
	Stale bool `json:"stale"`
	// At 这份读数的采集时刻（取被选中字段里最旧的那个）。
	At *time.Time `json:"at"`
}

// ---------- defrost_mode 中文映射（按来源分表，绝不互套） ----------

// pollDefrostModeText 轮询 climate_state.defrost_mode 整数 → 中文结论。
//
// ⚠️ 只映射**实测验证过**的编码：0=关闭、2=最大除霜（docs/42 §8）。
// 1/3/4 等其他值在轮询侧未验证 ⇒ 一律「除霜模式未知」，原值照旧透出。
func pollDefrostModeText(mode int) string {
	switch mode {
	case 0:
		return appCopyDefrostModeOff
	case 2:
		return appCopyDefrostModeMax
	default:
		return appCopyDefrostModeUnknown
	}
}

// telemetryDefrostModeStateNames 官方 DefrostModeState 枚举名 → 规范编号。
//
// ⚠️ 编号来自官方 proto：Unknown=0 / Off=1 / Normal=2 / Max=3 / AutoDefog=4。
// 同时收带前缀的官方名与裸名（固件偶尔省掉前缀，与其他枚举同一套做法）。
var telemetryDefrostModeStateNames = map[string]string{
	"DefrostModeStateUnknown":   "0",
	"DefrostModeStateOff":       "1",
	"DefrostModeStateNormal":    "2",
	"DefrostModeStateMax":       "3",
	"DefrostModeStateAutoDefog": "4",
	"Unknown":                   "0",
	"Off":                       "1",
	"Normal":                    "2",
	"Max":                       "3",
	"AutoDefog":                 "4",
}

// telemetryDefrostModeStates 官方 DefrostModeState 编号 → 中文。
var telemetryDefrostModeStates = map[string]string{
	"0": appCopyDefrostModeUnknown,
	"1": appCopyDefrostModeOff,
	"2": appCopyDefrostModeNormal,
	"3": appCopyDefrostModeMax,
	"4": appCopyDefrostModeAutoDefog,
}

// ---------- 轮询候选 ----------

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

// ---------- 遥测候选 ----------

// telemetryPortDefrost 遥测侧解析出的候选（每个字段各自带采集时刻/陈旧度）。
type telemetryPortDefrost struct {
	PortDoorOpen  *bool
	PortDoorAt    *time.Time
	PortDoorStale bool

	DefrostMode      *int
	DefrostModeText  string
	DefrostModeAt    *time.Time
	DefrostModeStale bool

	// ⚠️ 没有 FrontDefrostOn：官方遥测没有前除霜布尔字段。
	RearDefrostOn    *bool
	RearDefrostAt    *time.Time
	RearDefrostStale bool
}

// portDefrostFromTelemetry 从遥测字段索引里解析充电口盖/除霜（纯函数，可单测）。
//
// ⚠️ 认不出来的一律当「没读到」（不压成 false / 不猜模式）。
func portDefrostFromTelemetry(idx map[string]telemetryFieldView) telemetryPortDefrost {
	var out telemetryPortDefrost
	if f, ok := idx["ChargePortDoorOpen"]; ok {
		if b, known := telemetryPortDefrostBool(f); known {
			v := b
			out.PortDoorOpen = &v
			out.PortDoorAt, out.PortDoorStale = f.At, f.Stale
		}
	}
	if f, ok := idx["DefrostMode"]; ok {
		if code, text, known := telemetryParseState(f.Text,
			telemetryDefrostModeStateNames, telemetryDefrostModeStates); known {
			if n, err := strconv.Atoi(code); err == nil {
				v := n
				out.DefrostMode = &v
				out.DefrostModeText = text
				out.DefrostModeAt, out.DefrostModeStale = f.At, f.Stale
			}
		}
	}
	if f, ok := idx["RearDefrostEnabled"]; ok {
		if b, known := telemetryPortDefrostBool(f); known {
			v := b
			out.RearDefrostOn = &v
			out.RearDefrostAt, out.RearDefrostStale = f.At, f.Stale
		}
	}
	return out
}

// telemetryPortDefrostBool 把遥测字段文本/布尔值当布尔看（类型漂移三种形态都认）。
//
// ⚠️ 认不出来 ⇒ known=false（调用方按「没读到」处理，不当成 false）。
func telemetryPortDefrostBool(f telemetryFieldView) (bool, bool) {
	if f.Bool != nil {
		return *f.Bool, true
	}
	if b, ok := cabinBoolFromText(f.Text); ok {
		return b, true
	}
	if n, ok := cabinIntFromText(f.Text); ok {
		switch n {
		case 0:
			return false, true
		case 1:
			return true, true
		}
	}
	return false, false
}

// ---------- 结论渲染 ----------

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
//
// ⚠️ 只读到一边且那一边是**关闭**时，不许说成「前后除霜都已关闭」
// （未读到的另一边可能开着）⇒ 只说读到的这一边。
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
	case front != nil && !*front && rear != nil && !*rear:
		return appCopyDefrostOff
	case front != nil && !*front:
		return appCopyDefrostFrontOff
	default:
		return appCopyDefrostRearOff
	}
}

// pickNewerPortDefrostField 在轮询与遥测两份候选里选采集时刻**更新**的那份。
//
// 规则与既有 pickNewer* 一致：
//   - 一边没有 ⇒ 直接用另一边（不把「读不到」当「关」）；
//   - 两边都有 ⇒ 遥测时刻更晚（严格晚于）用遥测，否则用轮询。
func pickNewerPortDefrostField(
	pollOK bool, pollAt *time.Time, pollStale bool,
	telOK bool, telAt *time.Time, telStale bool,
) (useTelemetry bool, at *time.Time, stale bool, ok bool) {
	switch {
	case !pollOK && !telOK:
		return false, nil, false, false
	case !telOK:
		return false, pollAt, pollStale, true
	case !pollOK:
		return true, telAt, telStale, true
	}
	if telAt != nil && (pollAt == nil || telAt.After(*pollAt)) {
		return true, telAt, telStale, true
	}
	return false, pollAt, pollStale, true
}

// currentPortDefrost 充电口盖与除霜的当下状态（全局入口）。
//
// 双源合并（轮询 + 遥测），每个字段按采集时刻取更新者；块级 stale 保守取
// 「任一被选中字段旧即旧」，At 取被选中字段里最旧的那个。
//
// ⚠️ pollState = 车端 state（online / asleep / offline）⇒ 轮询侧新鲜度用
// [cabinReadingCurrent] 判（与充电状态、车内外温度同一个答案，ADR #38）。
func currentPortDefrost(
	raw map[string]any,
	pollState string,
	pollAt *time.Time,
	tel telemetryPortDefrost,
) *PortDefrost {
	poll, pollOK := portDefrostFromRaw(raw)
	pAt := poll.At
	if pAt == nil {
		pAt = pollAt
	}
	pollStale := !cabinReadingCurrent(pollState)

	var out PortDefrost
	var selectedAt []*time.Time
	anySelected := false
	anyStale := false
	take := func(at *time.Time, stale bool) {
		anySelected = true
		selectedAt = append(selectedAt, at)
		if stale {
			anyStale = true
		}
	}

	// ── 充电口盖 ──────────────────────────────────────────
	useTel, at, stale, ok := pickNewerPortDefrostField(
		pollOK && poll.PortDoorOpen != nil, pAt, pollStale,
		tel.PortDoorOpen != nil, tel.PortDoorAt, tel.PortDoorStale)
	if ok {
		if useTel {
			v := *tel.PortDoorOpen
			out.PortDoorOpen = &v
		} else {
			v := *poll.PortDoorOpen
			out.PortDoorOpen = &v
		}
		take(at, stale)
	}

	// ── 除霜模式（两套编码分别映射，source 明示来源）────────
	useTel, at, stale, ok = pickNewerPortDefrostField(
		pollOK && poll.DefrostMode != nil, pAt, pollStale,
		tel.DefrostMode != nil, tel.DefrostModeAt, tel.DefrostModeStale)
	out.DefrostModeText = appCopyDefrostModeUnknown
	if ok {
		if useTel {
			v := *tel.DefrostMode
			out.DefrostMode = &v
			out.DefrostModeText = tel.DefrostModeText
			out.DefrostModeSource = "telemetry"
		} else {
			v := *poll.DefrostMode
			out.DefrostMode = &v
			out.DefrostModeText = pollDefrostModeText(v)
			out.DefrostModeSource = "poll"
		}
		take(at, stale)
	}

	// ── 前除霜（遥测没有官方字段 ⇒ 只来自轮询）────────────
	if pollOK && poll.FrontDefrostOn != nil {
		v := *poll.FrontDefrostOn
		out.FrontDefrostOn = &v
		take(pAt, pollStale)
	}

	// ── 后除霜 ─────────────────────────────────────────────
	useTel, at, stale, ok = pickNewerPortDefrostField(
		pollOK && poll.RearDefrostOn != nil, pAt, pollStale,
		tel.RearDefrostOn != nil, tel.RearDefrostAt, tel.RearDefrostStale)
	if ok {
		if useTel {
			v := *tel.RearDefrostOn
			out.RearDefrostOn = &v
		} else {
			v := *poll.RearDefrostOn
			out.RearDefrostOn = &v
		}
		take(at, stale)
	}

	if !anySelected {
		return nil
	}
	out.Stale = anyStale
	out.At = oldestTime(selectedAt...)
	out.PortDoorText = renderPortDoorText(out.PortDoorOpen)
	out.DefrostText = renderDefrostText(out.FrontDefrostOn, out.RearDefrostOn)
	return &out
}
