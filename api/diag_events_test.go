package main

import (
	"bytes"
	"log"
	"strings"
	"testing"
	"time"
)

// captureLogs 把 log 输出接到 buffer 上（测完还原）。
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	oldWriter := log.Writer()
	oldFlags := log.Flags()
	log.SetOutput(buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(oldWriter)
		log.SetFlags(oldFlags)
	})
	return buf
}

// ⚠️ **v0.209.0**：同一件事连报三次 ⇒ **只记一条**（这是本轮的核心判据）。
func TestDiagEventSameThingLoggedOnce(t *testing.T) {
	buf := captureLogs(t)
	r := newDiagEventRecorder()
	for i := 0; i < 3; i++ {
		r.report("车窗口径", "轮询=[] 遥测=[左前窗]", "⚠️ 车窗口径冲突：%s", "轮询=[] 遥测=[左前窗]")
	}
	got := buf.String()
	if n := strings.Count(got, "车窗口径冲突"); n != 1 {
		t.Fatalf("同一件事报了 3 次 ⇒ 应该只记 1 条，实际 %d 条：%q", n, got)
	}
}

// ⚠️ **v0.209.0**：内容变了 ⇒ 旧的记「已恢复」、新的记「开始」。
func TestDiagEventContentChanged(t *testing.T) {
	buf := captureLogs(t)
	r := newDiagEventRecorder()
	r.report("车窗口径", "轮询=[] 遥测=[左前窗]", "⚠️ 车窗口径冲突：%s", "A")
	r.report("车窗口径", "轮询=[] 遥测=[右前窗]", "⚠️ 车窗口径冲突：%s", "B")
	got := buf.String()
	if !strings.Contains(got, "已恢复") {
		t.Fatalf("内容变了 ⇒ 旧的那条应该记「已恢复」，实际：%q", got)
	}
	if !strings.Contains(got, "B") {
		t.Fatalf("新的内容应该记一条，实际：%q", got)
	}
}

// ⚠️ **v0.209.0**：分歧消失 ⇒ 记一条「已恢复（持续 X）」。
func TestDiagEventResolved(t *testing.T) {
	buf := captureLogs(t)
	r := newDiagEventRecorder()
	r.report("车窗口径", "轮询=[] 遥测=[左前窗]", "⚠️ 车窗口径冲突：%s", "A")
	r.report("车窗口径", "", "")
	got := buf.String()
	if !strings.Contains(got, "已恢复") {
		t.Fatalf("分歧消失 ⇒ 应该记「已恢复」，实际：%q", got)
	}
	if strings.Count(got, "已恢复") != 1 {
		t.Fatalf("「已恢复」应该只记一条，实际：%q", got)
	}
}

// ⚠️ **v0.209.0**：**不同 kind 互不影响**（车窗的分歧不会把车门的「已恢复」吃掉）。
func TestDiagEventKindsAreIndependent(t *testing.T) {
	buf := captureLogs(t)
	r := newDiagEventRecorder()
	r.report("车窗口径", "A", "⚠️ 车窗口径冲突：%s", "A")
	r.report("车门口径", "B", "⚠️ 车门口径冲突：%s", "B")
	r.report("车窗口径", "", "")
	got := buf.String()
	if !strings.Contains(got, "车门口径冲突") {
		t.Fatalf("车门的分歧不该被车窗的「已恢复」吃掉：%q", got)
	}
	if strings.Count(got, "已恢复") != 1 {
		t.Fatalf("只该有一条「已恢复」（车窗那条）：%q", got)
	}
}

// ⚠️ **v0.209.0**：时长要说人话。
func TestHumanDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "30 秒"},
		{5 * time.Minute, "5 分钟"},
		{107 * time.Minute, "1 小时 47 分钟"},
	}
	for _, c := range cases {
		if got := humanDuration(c.d); got != c.want {
			t.Errorf("humanDuration(%s) = %q，期望 %q", c.d, got, c.want)
		}
	}
}

// ⚠️ **v0.209.0**：**接线**也钉住 —— 真的 pickNewerWindows 连报三次同样的冲突
// ⇒ 判定不变（仍以遥测为准）＋ 日志**只记一条**。
//
// ⚠️ 为什么要有这条：上面的用例测的是记录器本身；这条测的是
// 「取值的纯逻辑 → 把分歧内容交给记录器」这条**接线**没断。
func TestPickNewerWindowsConflictIsLoggedOnceAndStillPrefersTelemetry(t *testing.T) {
	buf := captureLogs(t)
	old := diagEvents
	diagEvents = newDiagEventRecorder()
	t.Cleanup(func() { diagEvents = old })

	at := time.Now()
	for i := 0; i < 3; i++ {
		got, src := pickNewerWindows([]string{}, &at, []string{"左前窗"}, &at)
		if len(got) != 1 || got[0] != "左前窗" {
			t.Fatalf("冲突时应当取遥测那份，得到 %v", got)
		}
		if src != "telemetry" {
			t.Fatalf("冲突时来源应是 telemetry，得到 %q", src)
		}
	}
	if n := strings.Count(buf.String(), "车窗口径冲突"); n != 1 {
		t.Fatalf("三次同样的冲突应该只记一条，实际 %d 条：%q", n, buf.String())
	}
}
