package main

import "testing"

// --------------------------------------------------------------------------
// 地点兜底解析的**纯函数**测试（v0.219.0）
// --------------------------------------------------------------------------
//
// ⚠️ 这里**只测纯函数**，不碰数据库、不打高德
//
//	（打高德的路径要么在 worker 里，要么要网络 ⇒ 单测里测它 = 假绿）。

// TestParseAmapPlaceText 高德反查响应 → 地址文本。
func TestParseAmapPlaceText(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
		ok   bool
	}{
		{
			name: "正常：取 formatted_address",
			body: `{"status":"1","info":"OK","regeocode":{"formatted_address":"广东省深圳市光明区公明街道马田路101号",` +
				`"addressComponent":{"city":"深圳市","district":"光明区","township":"公明街道"}}}`,
			want: "广东省深圳市光明区公明街道马田路101号",
			ok:   true,
		},
		{
			name: "status 不是 1 ⇒ 没有地名（不许拿半截数据凑）",
			body: `{"status":"0","info":"CUQPS_HAS_EXCEEDED_THE_LIMIT","regeocode":{"formatted_address":"不该被用"}}`,
			want: "",
			ok:   false,
		},
		{
			name: "有 regeocode 但没有 formatted_address ⇒ 没有地名",
			body: `{"status":"1","info":"OK","regeocode":{"addressComponent":{"city":"深圳市"}}}`,
			want: "",
			ok:   false,
		},
		{
			name: "formatted_address 只有空白 ⇒ 没有地名",
			body: `{"status":"1","info":"OK","regeocode":{"formatted_address":"   "}}`,
			want: "",
			ok:   false,
		},
		{
			name: "脏 JSON ⇒ 没有地名（不能崩，也不能瞎猜）",
			body: `{"status":"1","regeocode":`,
			want: "",
			ok:   false,
		},
		{
			name: "空响应 ⇒ 没有地名",
			body: ``,
			want: "",
			ok:   false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := parseAmapPlaceText([]byte(c.body))
			if ok != c.ok {
				t.Fatalf("ok = %v，期望 %v（拿到 %q）", ok, c.ok, got)
			}
			if got != c.want {
				t.Fatalf("地名 = %q，期望 %q", got, c.want)
			}
		})
	}
}

// TestPickFirst 地名与身份键的来源优先级：**TeslaMate 优先，兜底只在没有时补上**。
//
// ⚠️ 这条判据是「不许拿兜底覆盖已有名字」的**唯一**实现点（api/place_cache.go）
// ⇒ 单测钉住它，改坏了这里会当场红。
func TestPickFirst(t *testing.T) {
	sp := func(s string) *string { return &s }
	cases := []struct {
		name     string
		primary  *string
		fallback *string
		want     *string
	}{
		{
			name:     "两边都有 ⇒ 取 TeslaMate 的（围栏 > 地址 > 兜底 的前两级）",
			primary:  sp("家"),
			fallback: sp("广东省深圳市光明区公明街道马田路101号"),
			want:     sp("家"),
		},
		{
			name:     "只有兜底 ⇒ 用兜底（这正是 TeslaMate 地理编码断了时的情形）",
			primary:  nil,
			fallback: sp("广东省深圳市光明区公明街道马田路101号"),
			want:     sp("广东省深圳市光明区公明街道马田路101号"),
		},
		{
			name:     "TeslaMate 给的是空串 ⇒ 当作没有 ⇒ 用兜底",
			primary:  sp(""),
			fallback: sp("兜底地名"),
			want:     sp("兜底地名"),
		},
		{
			name:     "TeslaMate 给的是空白 ⇒ 当作没有 ⇒ 用兜底",
			primary:  sp("   "),
			fallback: sp("兜底地名"),
			want:     sp("兜底地名"),
		},
		{
			name:     "兜底是空白 ⇒ 当作没有",
			primary:  nil,
			fallback: sp("  "),
			want:     nil,
		},
		{
			name:     "两边都没有 ⇒ 没有（不知道就写不知道）",
			primary:  nil,
			fallback: nil,
			want:     nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := pickFirst(c.primary, c.fallback)
			switch {
			case c.want == nil && got != nil:
				t.Fatalf("期望没有地名，却拿到 %q", *got)
			case c.want != nil && got == nil:
				t.Fatalf("期望地名 %q，却是空", *c.want)
			case c.want != nil && *got != *c.want:
				t.Fatalf("地名 = %q，期望 %q", *got, *c.want)
			}
		})
	}
}
