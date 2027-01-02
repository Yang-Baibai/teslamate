package main

// ---------- 充电口盖开合态 ＋ 除霜态（/status `port_defrost`）的单测 ----------
//
// ⚠️ 这里钉的是六件事：
//
//  1. **官方键名逐字一致** —— 键名写错不报错，只是永远读不到（静默失效）；
//  2. **「没读到」≠「关着」** —— nil 绝不能被压成 false（ADR #25）；
//  3. **defrost_mode 中文按来源编码分别映射**（2027-01-02 订正：轮询实测 0/2 与
//     遥测官方枚举不同，绝不互套；未验证值摊「除霜模式未知」不猜）；
//  4. **双源合并取更新者** —— 缺一边用另一边，块级 stale 保守取「任一被选中旧即旧」；
//  5. **遥测侧 3 个字段真的订阅了** —— 没配 = 车不会推 = 永远读不到；
//  6. **新鲜度与旧服务端契约**（JSON 键永远存在、读不到为 null）。

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// portDefrostRaw 造一份车端 vehicle_data 的形状（真机实测 2026-12-31）。
func portDefrostRaw(cs, cl map[string]any) map[string]any {
	raw := map[string]any{}
	if cs != nil {
		raw["charge_state"] = cs
	}
	if cl != nil {
		raw["climate_state"] = cl
	}
	return raw
}

func ptTimePtr(t time.Time) *time.Time { return &t }

// TestPortDefrostFromRaw 读得出 / 读不出都要如实。
func TestPortDefrostFromRaw(t *testing.T) {
	cases := []struct {
		name string
		raw  map[string]any
		ok   bool
	}{
		{"没有原始数据", nil, false},
		{"只有 charge_state 且没有目标字段", map[string]any{"charge_state": map[string]any{"charging_state": "Disconnected"}}, false},
		{"charge_state 不是对象", map[string]any{"charge_state": "x"}, false},
		{"climate_state 不是对象", map[string]any{"climate_state": 7}, false},
		{"有充电口盖字段", portDefrostRaw(map[string]any{"charge_port_door_open": false}, nil), true},
		{"有除霜字段", portDefrostRaw(nil, map[string]any{"defrost_mode": 0.0}), true},
	}
	for _, c := range cases {
		_, ok := portDefrostFromRaw(c.raw)
		if ok != c.ok {
			t.Errorf("%s：期望「读到」=%v，实际 %v", c.name, c.ok, ok)
		}
	}
}

// TestPortDefrostOfficialFields 官方键名逐字一致（真机实测形状）。
func TestPortDefrostOfficialFields(t *testing.T) {
	raw := portDefrostRaw(
		map[string]any{
			"charge_port_door_open": true,
			"timestamp":             float64(1798636921302),
		},
		map[string]any{
			"defrost_mode":          float64(3),
			"is_front_defroster_on": true,
			"is_rear_defroster_on":  true,
		},
	)
	pd, ok := portDefrostFromRaw(raw)
	if !ok {
		t.Fatal("应当读得到")
	}
	if pd.PortDoorOpen == nil || !*pd.PortDoorOpen {
		t.Errorf("charge_port_door_open 应当是 true，实际 %v", pd.PortDoorOpen)
	}
	if pd.DefrostMode == nil || *pd.DefrostMode != 3 {
		t.Errorf("defrost_mode 应当是原值 3，实际 %v", pd.DefrostMode)
	}
	if pd.FrontDefrostOn == nil || !*pd.FrontDefrostOn {
		t.Errorf("is_front_defroster_on 应当是 true，实际 %v", pd.FrontDefrostOn)
	}
	if pd.RearDefrostOn == nil || !*pd.RearDefrostOn {
		t.Errorf("is_rear_defroster_on 应当是 true，实际 %v", pd.RearDefrostOn)
	}
	if pd.At == nil {
		t.Fatal("应当带上车端时刻")
	}
	if got := pd.At.UnixMilli(); got != 1798636921302 {
		t.Errorf("车端时刻应当是 1798636921302 毫秒，实际 %d", got)
	}
}

// TestPortDefrostMissingFieldsStayNil 没读到的字段**不许**被压成 false。
func TestPortDefrostMissingFieldsStayNil(t *testing.T) {
	raw := portDefrostRaw(map[string]any{"charge_port_door_open": false}, nil)
	pd, ok := portDefrostFromRaw(raw)
	if !ok {
		t.Fatal("应当读得到")
	}
	if pd.DefrostMode != nil {
		t.Errorf("没读到 defrost_mode 时应当是 nil，实际 %v", *pd.DefrostMode)
	}
	if pd.FrontDefrostOn != nil {
		t.Errorf("没读到 is_front_defroster_on 时应当是 nil，实际 %v", *pd.FrontDefrostOn)
	}
	if pd.RearDefrostOn != nil {
		t.Errorf("没读到 is_rear_defroster_on 时应当是 nil，实际 %v", *pd.RearDefrostOn)
	}
}

// TestPortDefrostTexts 结论文案（服务端唯一一份，ADR #41）。
func TestPortDefrostTexts(t *testing.T) {
	cases := []struct {
		name                  string
		open                  *bool
		front, rear           *bool
		wantDoor, wantDefrost string
	}{
		{"充电口盖开着", boolPtr(true), nil, nil, appCopyPortDoorOpen, appCopyDefrostUnknown},
		{"充电口盖关着", boolPtr(false), nil, nil, appCopyPortDoorClosed, appCopyDefrostUnknown},
		{"充电口盖没读到", nil, nil, nil, appCopyPortDoorUnknown, appCopyDefrostUnknown},
		{"前后除霜都开", nil, boolPtr(true), boolPtr(true), appCopyPortDoorUnknown, appCopyDefrostFrontRear},
		{"只有前除霜", nil, boolPtr(true), boolPtr(false), appCopyPortDoorUnknown, appCopyDefrostFront},
		{"只有后除霜", nil, boolPtr(false), boolPtr(true), appCopyPortDoorUnknown, appCopyDefrostRear},
		{"前后除霜都关", nil, boolPtr(false), boolPtr(false), appCopyPortDoorUnknown, appCopyDefrostOff},
		{"只读到前除霜开", nil, boolPtr(true), nil, appCopyPortDoorUnknown, appCopyDefrostFront},
		{"只读到前除霜关", nil, boolPtr(false), nil, appCopyPortDoorUnknown, appCopyDefrostFrontOff},
		{"只读到后除霜开", nil, nil, boolPtr(true), appCopyPortDoorUnknown, appCopyDefrostRear},
		{"只读到后除霜关", nil, nil, boolPtr(false), appCopyPortDoorUnknown, appCopyDefrostRearOff},
	}
	for _, c := range cases {
		if got := renderPortDoorText(c.open); got != c.wantDoor {
			t.Errorf("%s：充电口盖结论期望 %q，实际 %q", c.name, c.wantDoor, got)
		}
		if got := renderDefrostText(c.front, c.rear); got != c.wantDefrost {
			t.Errorf("%s：除霜结论期望 %q，实际 %q", c.name, c.wantDefrost, got)
		}
	}
}

// TestPortDefrostPollDefrostModeMapping 轮询整数编码**只映射实测验证过的**值：
// 0=关闭、2=最大除霜（docs/42 §8）；1/3/4 等未验证值 ⇒ 「除霜模式未知」，原值仍透出。
func TestPortDefrostPollDefrostModeMapping(t *testing.T) {
	cases := []struct {
		mode int
		want string
	}{
		{0, appCopyDefrostModeOff},
		{2, appCopyDefrostModeMax},
		{1, appCopyDefrostModeUnknown},
		{3, appCopyDefrostModeUnknown},
		{4, appCopyDefrostModeUnknown},
		{-1, appCopyDefrostModeUnknown},
		{99, appCopyDefrostModeUnknown},
	}
	for _, c := range cases {
		raw := portDefrostRaw(nil, map[string]any{"defrost_mode": float64(c.mode)})
		pd := currentPortDefrost(raw, "online", nil, telemetryPortDefrost{})
		if pd == nil {
			t.Fatalf("mode=%d 时应当给出结论", c.mode)
		}
		if pd.DefrostMode == nil || *pd.DefrostMode != c.mode {
			t.Errorf("mode=%d：原值应原样透出，实际 %v", c.mode, pd.DefrostMode)
		}
		if pd.DefrostModeText != c.want {
			t.Errorf("mode=%d：中文期望 %q，实际 %q", c.mode, c.want, pd.DefrostModeText)
		}
		if pd.DefrostModeSource != "poll" {
			t.Errorf("mode=%d：来源应为 poll，实际 %q", c.mode, pd.DefrostModeSource)
		}
	}
	// 没读到前后除霜布尔 ⇒ 结论只能是「状态未知」，不能按 defrost_mode 猜。
	raw := portDefrostRaw(nil, map[string]any{"defrost_mode": float64(2)})
	pd := currentPortDefrost(raw, "online", nil, telemetryPortDefrost{})
	if pd.DefrostText != appCopyDefrostUnknown {
		t.Errorf("没读到前后除霜布尔时结论应为 %q，实际 %q", appCopyDefrostUnknown, pd.DefrostText)
	}
}

// TestPortDefrostTelemetryParsing 遥测侧解析：官方枚举名 / 裸名 / 数字 / 带引号都认；
// 认不出的模式/布尔当「没读到」；官方枚举与轮询编码**不同**（2=普通除霜）。
func TestPortDefrostTelemetryParsing(t *testing.T) {
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	idx := map[string]telemetryFieldView{
		"ChargePortDoorOpen": {Text: "true", At: &at, Stale: false},
		"DefrostMode":        {Text: "DefrostModeStateMax", At: &at, Stale: true},
		"RearDefrostEnabled": {Text: "0", At: &at, Stale: false},
	}
	got := portDefrostFromTelemetry(idx)
	if got.PortDoorOpen == nil || !*got.PortDoorOpen || got.PortDoorAt == nil || !got.PortDoorAt.Equal(at) {
		t.Errorf("ChargePortDoorOpen 解析不对：%+v", got)
	}
	if got.DefrostMode == nil || *got.DefrostMode != 3 || got.DefrostModeText != appCopyDefrostModeMax {
		t.Errorf("DefrostMode=DefrostModeStateMax 应解析为 3/最大除霜，实际 %v/%q", got.DefrostMode, got.DefrostModeText)
	}
	if !got.DefrostModeStale {
		t.Error("DefrostMode 的 stale 应透传")
	}
	if got.RearDefrostOn == nil || *got.RearDefrostOn {
		t.Errorf("RearDefrostEnabled=0 应解析为 false，实际 %v", got.RearDefrostOn)
	}

	cases := []struct {
		text     string
		wantMode *int
		wantText string
	}{
		{"DefrostModeStateOff", intPtr(1), appCopyDefrostModeOff},
		{"Max", intPtr(3), appCopyDefrostModeMax},
		{"AutoDefog", intPtr(4), appCopyDefrostModeAutoDefog},
		{"2", intPtr(2), appCopyDefrostModeNormal},
		{"\"1\"", intPtr(1), appCopyDefrostModeOff},
		{"Unknown", intPtr(0), appCopyDefrostModeUnknown},
		{"9", nil, ""},
		{"NotAMode", nil, ""},
		{"", nil, ""},
	}
	for _, c := range cases {
		g := portDefrostFromTelemetry(map[string]telemetryFieldView{
			"DefrostMode": {Text: c.text, At: &at},
		})
		if c.wantMode == nil {
			if g.DefrostMode != nil {
				t.Errorf("DefrostMode=%q 应视为没读到，实际 %v", c.text, *g.DefrostMode)
			}
			continue
		}
		if g.DefrostMode == nil || *g.DefrostMode != *c.wantMode || g.DefrostModeText != c.wantText {
			t.Errorf("DefrostMode=%q 期望 %d/%q，实际 %v/%q",
				c.text, *c.wantMode, c.wantText, g.DefrostMode, g.DefrostModeText)
		}
	}

	for _, raw := range []string{"true", "\"false\"", "1", "maybe", "null"} {
		g := portDefrostFromTelemetry(map[string]telemetryFieldView{
			"ChargePortDoorOpen": {Text: raw, At: &at},
		})
		if raw == "maybe" || raw == "null" {
			if g.PortDoorOpen != nil {
				t.Errorf("ChargePortDoorOpen=%q 应视为没读到，实际 %v", raw, *g.PortDoorOpen)
			}
		} else if g.PortDoorOpen == nil {
			t.Errorf("ChargePortDoorOpen=%q 应能解析成布尔", raw)
		}
	}
}

// TestPortDefrostTelemetryFieldsSubscribed 遥测侧 3 个字段**真的**配进了下发配置 + 有中文标签。
func TestPortDefrostTelemetryFieldsSubscribed(t *testing.T) {
	for _, name := range []string{"ChargePortDoorOpen", "DefrostMode", "RearDefrostEnabled"} {
		cfg, ok := telemetryFields[name]
		if !ok {
			t.Errorf("遥测订阅里没有 %q ⇒ 车不会推这个字段", name)
			continue
		}
		m, _ := cfg.(map[string]any)
		if got, _ := m["interval_seconds"].(int); got != 300 {
			t.Errorf("%q 的 interval_seconds 期望 300，实际 %v", name, m["interval_seconds"])
		}
		if telemetryFieldNames[name] == "" {
			t.Errorf("%q 没有中文标签", name)
		}
	}
}

// TestPortDefrostMerge 双源合并：按采集时刻取更新者、缺一边用另一边、前除霜只来自轮询、
// 块级 stale 保守取「任一被选中旧即旧」、At 取被选中字段里最旧的。
func TestPortDefrostMerge(t *testing.T) {
	t1 := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)

	// 遥测更新（t2 > t1）：口盖/模式/后除霜取遥测；前除霜只有轮询（t1）⇒ 整块 At=t1。
	raw := portDefrostRaw(
		map[string]any{"charge_port_door_open": false, "timestamp": float64(t1.UnixMilli())},
		map[string]any{"defrost_mode": float64(2), "is_front_defroster_on": true, "is_rear_defroster_on": true},
	)
	tel := telemetryPortDefrost{
		PortDoorOpen: boolPtr(true), PortDoorAt: &t2,
		DefrostMode: intPtr(3), DefrostModeText: appCopyDefrostModeMax, DefrostModeAt: &t2,
		RearDefrostOn: boolPtr(false), RearDefrostAt: &t2,
	}
	pd := currentPortDefrost(raw, "online", nil, tel)
	if pd == nil {
		t.Fatal("应当给出结论")
	}
	if pd.PortDoorOpen == nil || !*pd.PortDoorOpen {
		t.Errorf("遥测更新 ⇒ 充电口盖应取遥测 true，实际 %v", pd.PortDoorOpen)
	}
	if pd.DefrostMode == nil || *pd.DefrostMode != 3 || pd.DefrostModeText != appCopyDefrostModeMax ||
		pd.DefrostModeSource != "telemetry" {
		t.Errorf("遥测更新 ⇒ 模式应取遥测 3/最大除霜/telemetry，实际 %v/%q/%q",
			pd.DefrostMode, pd.DefrostModeText, pd.DefrostModeSource)
	}
	if pd.FrontDefrostOn == nil || !*pd.FrontDefrostOn {
		t.Errorf("前除霜应来自轮询 true，实际 %v", pd.FrontDefrostOn)
	}
	if pd.RearDefrostOn == nil || *pd.RearDefrostOn {
		t.Errorf("遥测更新 ⇒ 后除霜应取遥测 false，实际 %v", pd.RearDefrostOn)
	}
	if pd.DefrostText != appCopyDefrostFront {
		t.Errorf("前开/后关 ⇒ 除霜结论应为 %q，实际 %q", appCopyDefrostFront, pd.DefrostText)
	}
	if pd.At == nil || !pd.At.Equal(t1) {
		t.Errorf("整块 At 应取被选中字段里最旧的 t1，实际 %v", pd.At)
	}
	if pd.Stale {
		t.Error("两边都新鲜 ⇒ Stale 应为 false")
	}

	// 轮询更新（轮询 t2 > 遥测 t1）：口盖/模式/后除霜全部取轮询；模式按轮询编码 2=最大除霜。
	raw2 := portDefrostRaw(
		map[string]any{"charge_port_door_open": true, "timestamp": float64(t2.UnixMilli())},
		map[string]any{"defrost_mode": float64(2), "is_front_defroster_on": false, "is_rear_defroster_on": true},
	)
	tel2 := telemetryPortDefrost{
		PortDoorOpen: boolPtr(false), PortDoorAt: &t1,
		DefrostMode: intPtr(1), DefrostModeText: appCopyDefrostModeOff, DefrostModeAt: &t1,
		RearDefrostOn: boolPtr(false), RearDefrostAt: &t1,
	}
	pd2 := currentPortDefrost(raw2, "online", nil, tel2)
	if pd2 == nil {
		t.Fatal("应当给出结论")
	}
	if pd2.PortDoorOpen == nil || !*pd2.PortDoorOpen {
		t.Errorf("轮询更新 ⇒ 充电口盖应取轮询 true，实际 %v", pd2.PortDoorOpen)
	}
	if pd2.DefrostMode == nil || *pd2.DefrostMode != 2 || pd2.DefrostModeText != appCopyDefrostModeMax ||
		pd2.DefrostModeSource != "poll" {
		t.Errorf("轮询更新 ⇒ 模式应取轮询 2/最大除霜/poll，实际 %v/%q/%q",
			pd2.DefrostMode, pd2.DefrostModeText, pd2.DefrostModeSource)
	}
	if pd2.RearDefrostOn == nil || !*pd2.RearDefrostOn {
		t.Errorf("轮询更新 ⇒ 后除霜应取轮询 true，实际 %v", pd2.RearDefrostOn)
	}
	if pd2.DefrostText != appCopyDefrostRear {
		t.Errorf("前关/后开 ⇒ 除霜结论应为 %q，实际 %q", appCopyDefrostRear, pd2.DefrostText)
	}
	if pd2.At == nil || !pd2.At.Equal(t2) {
		t.Errorf("整块 At 应为 t2，实际 %v", pd2.At)
	}

	// 只有遥测（轮询完全没有）：也要给出结论；前除霜为 nil，不许编。
	tel3 := telemetryPortDefrost{
		PortDoorOpen: boolPtr(true), PortDoorAt: &t1,
		DefrostMode: intPtr(1), DefrostModeText: appCopyDefrostModeOff, DefrostModeAt: &t1,
		RearDefrostOn: boolPtr(false), RearDefrostAt: &t1,
	}
	pd3 := currentPortDefrost(nil, "asleep", nil, tel3)
	if pd3 == nil {
		t.Fatal("只有遥测时也应给出结论")
	}
	if pd3.PortDoorText != appCopyPortDoorOpen {
		t.Errorf("遥测口盖 true ⇒ 文案应为 %q，实际 %q", appCopyPortDoorOpen, pd3.PortDoorText)
	}
	if pd3.FrontDefrostOn != nil {
		t.Errorf("遥测没有前除霜字段 ⇒ FrontDefrostOn 应为 nil，实际 %v", *pd3.FrontDefrostOn)
	}
	if pd3.DefrostText != appCopyDefrostRearOff {
		t.Errorf("只读到后除霜关 ⇒ 文案应为 %q（不能说前后都关），实际 %q",
			appCopyDefrostRearOff, pd3.DefrostText)
	}
	if pd3.DefrostModeSource != "telemetry" || pd3.DefrostModeText != appCopyDefrostModeOff {
		t.Errorf("遥测模式来源/文案不对：%q/%q", pd3.DefrostModeSource, pd3.DefrostModeText)
	}

	// 两边都没有 ⇒ nil（不是「关着」）。
	if pd4 := currentPortDefrost(nil, "online", nil, telemetryPortDefrost{}); pd4 != nil {
		t.Errorf("两边都没读到 ⇒ 应返回 nil，实际 %+v", pd4)
	}

	// stale 保守传播：被选中的遥测字段旧 ⇒ 整块旧。
	telStale := telemetryPortDefrost{
		PortDoorOpen: boolPtr(true), PortDoorAt: &t2, PortDoorStale: true,
	}
	pd5 := currentPortDefrost(portDefrostRaw(map[string]any{"charge_port_door_open": false,
		"timestamp": float64(t1.UnixMilli())}, nil), "online", nil, telStale)
	if pd5 == nil || !pd5.Stale {
		t.Fatalf("被选中的遥测字段 stale ⇒ 整块应 Stale=true，实际 %+v", pd5)
	}

	// 落选来源 stale 不污染：轮询更新且状态 online，遥测更旧但 stale ⇒ 整块应为新鲜。
	telOldStale := telemetryPortDefrost{
		PortDoorOpen: boolPtr(false), PortDoorAt: &t1, PortDoorStale: true,
	}
	pd6 := currentPortDefrost(portDefrostRaw(map[string]any{"charge_port_door_open": true,
		"timestamp": float64(t2.UnixMilli())}, nil), "online", nil, telOldStale)
	if pd6 == nil || pd6.Stale {
		t.Fatalf("落选来源 stale 不应污染整块：%+v", pd6)
	}
}

// TestPortDefrostStale 轮询侧新鲜度用**同一条**判据（车醒着没有，ADR #38）。
func TestPortDefrostStale(t *testing.T) {
	raw := portDefrostRaw(map[string]any{"charge_port_door_open": false}, nil)
	cases := []struct {
		state string
		want  bool
	}{
		{"online", false},
		{"asleep", true},
		{"offline", true},
		{"", true},
	}
	for _, c := range cases {
		pd := currentPortDefrost(raw, c.state, nil, telemetryPortDefrost{})
		if pd == nil {
			t.Fatalf("车状态 %q 时应当给出结论", c.state)
		}
		if pd.Stale != c.want {
			t.Errorf("车状态 %q 时 Stale 期望 %v，实际 %v", c.state, c.want, pd.Stale)
		}
	}
}

// TestCarStatusAlwaysHasPortDefrostKey ⚠️ 「port_defrost」这个键必须**永远**在。
//
// 少一次 ⇒ App / Hermes 分不清「没读到」（nil）与「键不存在」
// ⇒ 界面会以为「充电口盖没这个概念」＝ 盲操作缺口又回来了。
func TestCarStatusAlwaysHasPortDefrostKey(t *testing.T) {
	b, err := json.Marshal(CarStatus{})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["port_defrost"]; !ok {
		t.Fatalf("/status 的响应里必须有 port_defrost 键（哪怕是 null），实际 %s", string(b))
	}
}

// TestPortDefrostJSONShape 字段名要对得上客户端的解析。
func TestPortDefrostJSONShape(t *testing.T) {
	open := true
	front := true
	rear := false
	mode := 3
	block := &PortDefrost{
		PortDoorOpen:      &open,
		PortDoorText:      appCopyPortDoorOpen,
		DefrostMode:       &mode,
		DefrostModeText:   appCopyDefrostModeMax,
		DefrostModeSource: "telemetry",
		FrontDefrostOn:    &front,
		RearDefrostOn:     &rear,
		DefrostText:       appCopyDefrostFront,
	}
	b, err := json.Marshal(block)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"port_door_open", "port_door_text", "defrost_mode",
		"defrost_mode_text", "defrost_mode_source",
		"front_defrost_on", "rear_defrost_on", "defrost_text", "stale", "at"} {
		if _, ok := m[k]; !ok {
			t.Errorf("port_defrost 块缺字段 %q，实际 %s", k, string(b))
		}
	}
}

// TestPortDefrostWiredIntoStatus ⚠️ 纯函数单测全绿 **不等于** 接上了。
//
// 删掉 handlers.go 里那一行赋值 ⇒ 上面那些单测**照样全绿**，
// 而 /status 里**根本没有** port_defrost ⇒ 盲操作缺口原样留着。
// ⇒ 这条把「装配」也变成会红的断言。
func TestPortDefrostWiredIntoStatus(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatalf("读不到 handlers.go：%v", err)
	}
	if !strings.Contains(string(b), "s.PortDefrost = currentPortDefrost(") {
		t.Error("api/handlers.go 里没有装配 port_defrost ⇒ /status 不给这两个状态")
	}
}

// TestPortDefrostOfficialFieldNumbers 钉住官方编号（proto enum Field）。
//
// ⚠️ 抄错编号 ⇒ 以后有人按编号反查时对不上 ⇒ 变成会红的断言。
func TestPortDefrostOfficialFieldNumbers(t *testing.T) {
	want := map[string]int{
		"ChargePortDoorOpen": 183,
		"DefrostMode":        188,
		"RearDefrostEnabled": 255,
	}
	for name, num := range want {
		got, ok := telemetryOfficialFieldNumbers[name]
		if !ok {
			t.Errorf("官方字段 %q 不在权威名单里", name)
			continue
		}
		if got != num {
			t.Errorf("官方字段 %q 的编号应为 %d，实际 %d", name, num, got)
		}
	}
}

// TestPortDefrostCopyWithinWidth 充电口盖/除霜的常驻文案不许超宽（ADR #41/#83）。
func TestPortDefrostCopyWithinWidth(t *testing.T) {
	for _, s := range []string{
		appCopyPortDoorOpen, appCopyPortDoorClosed, appCopyPortDoorUnknown,
		appCopyDefrostFrontRear, appCopyDefrostFront, appCopyDefrostRear,
		appCopyDefrostOff, appCopyDefrostFrontOff, appCopyDefrostRearOff,
		appCopyDefrostUnknown,
		appCopyDefrostModeUnknown, appCopyDefrostModeOff, appCopyDefrostModeNormal,
		appCopyDefrostModeMax, appCopyDefrostModeAutoDefog,
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("常驻文案宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
}
