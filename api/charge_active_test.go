package main

import (
	"testing"
	"time"
)

func ts(t *testing.T, s string) *time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("时间解析失败 %q：%v", s, err)
	}
	return &v
}

// ⚠️ **v0.208.0**：这条判据的钉子 —— 「残留的未闭合会话」不许冒充「正在充电」。
func TestIsChargeActive(t *testing.T) {
	cases := []struct {
		name string
		f    ChargeActiveFacts
		want bool
	}{
		{
			"库里没有未闭合会话 ⇒ 没在充",
			ChargeActiveFacts{},
			false,
		},
		{
			"未闭合、且它就是最新那场 ⇒ 在充",
			ChargeActiveFacts{
				UnclosedStart: ts(t, "2026-11-28T04:43:38Z"),
				LatestStart:   ts(t, "2026-11-28T04:43:38Z"),
			},
			true,
		},
		{
			"未闭合、但比最新那场更早 ⇒ 是残留 ⇒ 不算在充",
			ChargeActiveFacts{
				UnclosedStart: ts(t, "2026-11-17T15:43:00Z"),
				LatestStart:   ts(t, "2026-11-28T04:43:38Z"),
			},
			false,
		},
		{
			"库里只有这一场（没有更晚的）⇒ 在充",
			ChargeActiveFacts{
				UnclosedStart: ts(t, "2026-11-17T15:43:00Z"),
			},
			true,
		},
		{
			"未闭合的更晚 ⇒ 在充（更新的那场才是当前）",
			ChargeActiveFacts{
				UnclosedStart: ts(t, "2026-11-29T09:00:00Z"),
				LatestStart:   ts(t, "2026-11-29T09:00:00Z"),
			},
			true,
		},
	}
	for _, c := range cases {
		if got := IsChargeActive(c.f); got != c.want {
			t.Errorf("%s：IsChargeActive = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// ⚠️ **v0.208.0**：本机真实数据（2026-11-30 查库）——
// 5 条未闭合的残留会话（全是 2026-11-17），而 11-28 那场正常闭合。
// ⇒ 旧判据会一直说「正在充电」；新判据必须说「没在充」。
func TestIsChargeActiveRealWorldResidues(t *testing.T) {
	residue := ts(t, "2026-11-17T15:43:00Z")
	latestClosed := ts(t, "2026-11-28T04:43:38Z")
	if IsChargeActive(ChargeActiveFacts{UnclosedStart: residue, LatestStart: latestClosed}) {
		t.Fatal("11-17 的残留会话被判成「正在充电」⇒ 正是 v0.208.0 要修的那个假事实")
	}
}
