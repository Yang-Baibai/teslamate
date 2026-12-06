package main

import (
	"testing"
	"time"
)

// ⚠️ **v0.218.0**：行程残留守卫的单测（与 api/charge_active_test.go 同型）。
//
// 守的是一条**静默失效**的坑：残留行程 ⇒ 服务端永远说「在行驶」
// ⇒ 推送侧「停着才提醒」的判据永远成立 ⇒ 「车窗未关超过 30 分钟」再也不响，
// 而且**界面上看不出任何异常**（没有报错、没有红）。
func TestIsDriveActive(t *testing.T) {
	at := func(h, m int) *time.Time {
		v := time.Date(2026, 12, 6, h, m, 0, 0, time.UTC)
		return &v
	}
	cases := []struct {
		name  string
		facts DriveActiveFacts
		want  bool
	}{
		{"没有未闭合行程 ⇒ 没在行驶", DriveActiveFacts{nil, nil}, false},
		{"未闭合的那趟就是最新 ⇒ 在行驶", DriveActiveFacts{at(11, 59), at(11, 59)}, true},
		{"未闭合的比最新更早 ⇒ 残留 ⇒ 不算在行驶", DriveActiveFacts{at(9, 20), at(11, 59)}, false},
		{"一趟行程都没有但有未闭合 ⇒ 那就是最新 ⇒ 在行驶", DriveActiveFacts{at(11, 59), nil}, true},
		{"未闭合的不早于最新 ⇒ 在行驶", DriveActiveFacts{at(12, 10), at(11, 59)}, true},
	}
	for _, c := range cases {
		if got := IsDriveActive(c.facts); got != c.want {
			t.Errorf("[%s] IsDriveActive 应为 %v，实际 %v", c.name, c.want, got)
		}
	}
}
