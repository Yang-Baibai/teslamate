package main

import "testing"

// ⚠️ **v0.212.0**：VIN 的取法（纯函数 ⇒ 可单测）。
//
// ⚠️ 为什么重要：**Fleet 的车辆 id 与 TeslaMate 存的 cars.vid 是不同的 id 空间**
// ⇒ 拿前者去查后者 ⇒ 永远查不到 ⇒ 「当时的上限」一个月来一次都没记上。
// ⇒ 现在改按 VIN 找 ⇒ VIN 必须从车端原始数据里**取对**。
func TestVinFromRaw(t *testing.T) {
	cases := []struct {
		name string
		raw  map[string]any
		want string
	}{
		{"nil", nil, ""},
		{"没有 vin 字段", map[string]any{"charge_state": map[string]any{}}, ""},
		{"vin 不是字符串", map[string]any{"vin": 123}, ""},
		{"正常", map[string]any{"vin": "5YJ3E1EA7KF317000"}, "5YJ3E1EA7KF317000"},
		{"前后有空格", map[string]any{"vin": "  5YJ3E1EA7KF317000  "}, "5YJ3E1EA7KF317000"},
	}
	for _, c := range cases {
		if got := vinFromRaw(c.raw); got != c.want {
			t.Errorf("%s：vinFromRaw = %q，期望 %q", c.name, got, c.want)
		}
	}
}
