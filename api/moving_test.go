package main

import (
	"testing"
	"time"
)

// ⚠️ **v0.218.0**：「车在动吗」的单测。
//
// 守的是**两件相反的错**，少一件都会出事：
//
//	· 判成「在动」⇒ 车窗提醒永远不响（静默失效，没有任何报错）；
//	· 判成「停着」⇒ 行驶中开着窗也会被算进 30 分钟 ⇒ 推一条噪音告警。
func TestEvaluateMoving(t *testing.T) {
	at := func(h, m int) *time.Time {
		v := time.Date(2026, 12, 6, h, m, 0, 0, time.UTC)
		return &v
	}
	sp := func(v int) *int { return &v }
	now := time.Date(2026, 12, 6, 12, 10, 0, 0, time.UTC)

	cases := []struct {
		name  string
		facts MovingFacts
		want  *bool
	}{
		{"最新一条速度 0 ⇒ 停着", MovingFacts{sp(0), at(12, 9), now}, movingBoolPtr(false)},
		{"最新一条速度为空 ⇒ 停着（停车后补的那条）", MovingFacts{nil, at(12, 9), now}, movingBoolPtr(false)},
		{"最新一条速度 60 且新鲜 ⇒ 在动", MovingFacts{sp(60), at(12, 9), now}, movingBoolPtr(true)},
		{"速度 60 但记录很旧 ⇒ 不知道（采集器中途断了）", MovingFacts{sp(60), at(4, 7), now}, nil},
		{"速度 60 但不知道什么时候记的 ⇒ 不知道", MovingFacts{sp(60), nil, now}, nil},
		{"停着很久以前的那条记录（速度 0）⇒ 仍是停着", MovingFacts{sp(0), at(4, 7), now}, movingBoolPtr(false)},
		{"速度为负（不可能）⇒ 按停着处理", MovingFacts{sp(-1), at(12, 9), now}, movingBoolPtr(false)},
	}
	for _, c := range cases {
		got := EvaluateMoving(c.facts)
		if c.want == nil {
			if got != nil {
				t.Errorf("[%s] 应为「不知道」，实际 %v", c.name, *got)
			}
			continue
		}
		if got == nil {
			t.Errorf("[%s] 应为 %v，实际「不知道」", c.name, *c.want)
			continue
		}
		if *got != *c.want {
			t.Errorf("[%s] 应为 %v，实际 %v", c.name, *c.want, *got)
		}
	}
}

func movingBoolPtr(v bool) *bool { return &v }
