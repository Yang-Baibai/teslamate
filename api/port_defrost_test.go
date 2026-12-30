package main

// ---------- 充电口盖开合态 ＋ 除霜态（/status `port_defrost`）的单测 ----------
//
// ⚠️ 这里钉的是四件事：
//
//  1. **官方键名逐字一致** —— 键名写错不报错，只是永远读不到（静默失效）；
//  2. **「没读到」≠「关着」** —— nil 绝不能被压成 false（ADR #25）；
//  3. **defrost_mode 只透出原值** —— 编码未核实 ⇒ 不生成中文结论；
//  4. **新鲜度用同一条判据**（车醒着没有 ⇒ 当作上次已知值，ADR #38）。

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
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
		{"只读到前除霜", nil, boolPtr(true), nil, appCopyPortDoorUnknown, appCopyDefrostFront},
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

// TestPortDefrostKeepsRawDefrostMode defrost_mode **只透出原值**，不生成中文结论。
//
// ⚠️ 轮询侧 `climate_state.defrost_mode` 的整数编码是否与官方 `DefrostModeState`
// 逐字相同**未核实**（官方「Vehicle Data Equivalent」列只说明「是哪个字段」，
// 没说两边编码相同 —— 本项目在车窗上已经踩过这个坑）
// ⇒ 本轮**不许**按枚举把 0 说成「关闭」/ 把 3 说成「最大除霜」。
func TestPortDefrostKeepsRawDefrostMode(t *testing.T) {
	raw := portDefrostRaw(nil, map[string]any{"defrost_mode": float64(3)})
	pd := currentPortDefrost(raw, "online")
	if pd == nil {
		t.Fatal("应当给出结论")
	}
	if pd.DefrostMode == nil || *pd.DefrostMode != 3 {
		t.Errorf("defrost_mode 应当原样透出 3，实际 %v", pd.DefrostMode)
	}
	// ⚠️ 两个除霜布尔都没读到 ⇒ 结论只能是「状态未知」，不能按 defrost_mode 猜。
	if pd.DefrostText != appCopyDefrostUnknown {
		t.Errorf("没读到前后除霜布尔时结论应为 %q，实际 %q", appCopyDefrostUnknown, pd.DefrostText)
	}
}

// TestPortDefrostStale 新鲜度用**同一条**判据（车醒着没有，ADR #38）。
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
		pd := currentPortDefrost(raw, c.state)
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
		PortDoorOpen:   &open,
		PortDoorText:   appCopyPortDoorOpen,
		DefrostMode:    &mode,
		FrontDefrostOn: &front,
		RearDefrostOn:  &rear,
		DefrostText:    appCopyDefrostFront,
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
