package main

import (
	"strings"
	"testing"
	"time"
)

// chargeCostTestLoc 测试用的服务器时区（与线上 TZ_NAME 同值）。
func chargeCostTestLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		// 没有 tzdata 时退成固定 +8（口径仍然是「东八区」）。
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// TestChargeCostWindowBoundaries 四个窗口的边界（**自然周 / 自然月**，服务器时区）。
//
// ⚠️ 「上周 / 上月」是**已经走完**的窗口 ⇒ 终点是固定边界（不是「现在」）。
func TestChargeCostWindowBoundaries(t *testing.T) {
	loc := chargeCostTestLoc(t)
	// 2026-12-12 是周六 ⇒ 本周一 = 2026-12-07。
	now := time.Date(2026, 12, 12, 10, 30, 0, 0, loc)

	cases := []struct {
		key       string
		wantStart string
		wantEnd   string
	}{
		{"week", "2026-12-07 00:00", "2026-12-12 10:30"},
		{"last_week", "2026-11-30 00:00", "2026-12-07 00:00"},
		{"month", "2026-12-01 00:00", "2026-12-12 10:30"},
		{"last_month", "2026-11-01 00:00", "2026-12-01 00:00"},
	}
	for _, c := range cases {
		spec, ok := chargeCostWindowSpecByKey(c.key)
		if !ok {
			t.Fatalf("窗口 %s 不被认", c.key)
		}
		ws := spec.start(loc, now)
		we := now
		if spec.end != nil {
			we = spec.end(loc, now)
		}
		if got := ws.Format("2006-01-02 15:04"); got != c.wantStart {
			t.Errorf("窗口 %s 的起点 = %s，期望 %s", c.key, got, c.wantStart)
		}
		if got := we.Format("2006-01-02 15:04"); got != c.wantEnd {
			t.Errorf("窗口 %s 的终点 = %s，期望 %s", c.key, got, c.wantEnd)
		}
	}
}

// TestChargeCostWindowsMatchEnergyPeriod 充电成本的窗口与阶段①**同一套**。
//
// ⚠️ 这是「口径不分叉」的护栏：同一个「上周」在两个端点里必须指向**同一段时间**。
func TestChargeCostWindowsMatchEnergyPeriod(t *testing.T) {
	loc := chargeCostTestLoc(t)
	now := time.Date(2026, 12, 12, 10, 30, 0, 0, loc)
	for _, key := range []string{"week", "last_week", "month", "last_month"} {
		cs, ok1 := chargeCostWindowSpecByKey(key)
		es, ok2 := energyPeriodWindowSpecByKey(key)
		if !ok1 || !ok2 {
			t.Fatalf("窗口 %s 有一边不认（charge_cost=%v energy_period=%v）", key, ok1, ok2)
		}
		if got, want := cs.start(loc, now), es.start(loc, now); !got.Equal(want) {
			t.Errorf("窗口 %s 的起点两边不一致：charge_cost=%s energy_period=%s",
				key, got.Format("2006-01-02 15:04"), want.Format("2006-01-02 15:04"))
		}
		if cs.end != nil && es.end != nil {
			if got, want := cs.end(loc, now), es.end(loc, now); !got.Equal(want) {
				t.Errorf("窗口 %s 的终点两边不一致：charge_cost=%s energy_period=%s",
					key, got.Format("2006-01-02 15:04"), want.Format("2006-01-02 15:04"))
			}
		}
	}
	// 「上月」由「本月」推一个月 ⇒ 自然月（v0.254.0 起两边都有这一档）。
	cs, _ := chargeCostWindowSpecByKey("last_month")
	if got := cs.start(loc, now).Format("2006-01-02 15:04"); got != "2026-11-01 00:00" {
		t.Errorf("「上月」的起点 = %s，期望 2026-11-01 00:00", got)
	}
}

// TestChargeCostWindowWhitelist 未知窗口一律不认（**不默默夹到本周**）。
func TestChargeCostWindowWhitelist(t *testing.T) {
	for _, key := range []string{"", "7d", "30d", "calendar_month", "all", "year", "lastweek"} {
		if _, ok := chargeCostWindowSpecByKey(key); ok {
			t.Errorf("窗口 %q 不该被认（白名单要严）", key)
		}
	}
	for _, key := range []string{"week", "last_week", "month", "last_month"} {
		if _, ok := chargeCostWindowSpecByKey(key); !ok {
			t.Errorf("窗口 %q 该被认", key)
		}
	}
}

// TestChargeCostPriceFixed 电价**钉死**在 1 元/度（车主 2026-12-12 定）。
//
// ⚠️ 这是**账单的事实源** ⇒ 有人改它 ⇒ 必须先改 ADR #147。
func TestChargeCostPriceFixed(t *testing.T) {
	if chargeCostPriceYuanPerKwh != 1.0 {
		t.Fatalf("电价 = %v，期望 1.0（车主定的是固定 1 元/度）", chargeCostPriceYuanPerKwh)
	}
	if chargeCostCurrency != "CNY" {
		t.Fatalf("币种 = %q，期望 CNY", chargeCostCurrency)
	}
}

// TestChargeCostBillableKwh 结算度数的**三条规则**（ADR #147）。
func TestChargeCostBillableKwh(t *testing.T) {
	f := func(v float64) *float64 { return &v }

	// ① 网侧送出有值 ⇒ 用它。
	if kwh, ok := chargeCostBillableKwh(chargeCostRow{energyUsed: f(61.5), energyAdded: f(58.2)}); !ok || kwh != 61.5 {
		t.Errorf("网侧送出有值时结算度数 = %v（ok=%v），期望 61.5", kwh, ok)
	}
	// ② 网侧没记、电池实充明确是 0 ⇒ 0 度（必为 0 元，**不是「不知道」**）。
	if kwh, ok := chargeCostBillableKwh(chargeCostRow{energyAdded: f(0)}); !ok || kwh != 0 {
		t.Errorf("电池实充为 0 时结算度数 = %v（ok=%v），期望 0（确定值）", kwh, ok)
	}
	// ③ 网侧没记、电池实充 > 0 ⇒ **不知道**（不许拿另一个口径顶上来）。
	if _, ok := chargeCostBillableKwh(chargeCostRow{energyAdded: f(58.2)}); ok {
		t.Error("网侧没记时不该拿电池实充结算（那是另一个口径）")
	}
	// ④ 两个都没记 ⇒ 不知道。
	if _, ok := chargeCostBillableKwh(chargeCostRow{}); ok {
		t.Error("两个口径都没记时不该算得出费用")
	}
	// ⑤ 出现负数 ⇒ 不知道（不写负电费）。
	if _, ok := chargeCostBillableKwh(chargeCostRow{energyUsed: f(-1)}); ok {
		t.Error("负的网侧送出不该算得出费用")
	}
}

// TestChargeCostAggregate 聚合：合计 / 平均 / 最贵 / 算不出的场次（**纯函数**）。
func TestChargeCostAggregate(t *testing.T) {
	loc := chargeCostTestLoc(t)
	ws := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	we := time.Date(2026, 12, 12, 10, 0, 0, 0, loc)
	f := func(v float64) *float64 { return &v }
	i := func(v int) *int { return &v }

	rows := []chargeCostRow{
		{sessionID: 1, startDate: ws.Add(2 * time.Hour), durationMin: i(60),
			energyUsed: f(61.5), energyAdded: f(58.2), cost: nil, startSoc: i(30), endSoc: i(80)},
		{sessionID: 2, startDate: ws.Add(3 * time.Hour), durationMin: i(30),
			energyUsed: f(10.5), energyAdded: f(10.0), cost: nil, startSoc: i(50), endSoc: i(60)},
		{sessionID: 3, startDate: ws.Add(4 * time.Hour), durationMin: i(0),
			energyUsed: nil, energyAdded: nil, cost: nil, startSoc: nil, endSoc: nil},
	}
	spec, _ := chargeCostWindowSpecByKey("month")
	out := buildChargeCost(spec, ws, we, loc, "Asia/Shanghai", rows)

	if out.Sessions != 3 {
		t.Errorf("窗口内场次 = %d，期望 3", out.Sessions)
	}
	if out.BillableSessions != 2 {
		t.Errorf("可结算场次 = %d，期望 2", out.BillableSessions)
	}
	if out.UnknownSessions != 1 {
		t.Errorf("算不出度数的场次 = %d，期望 1（必须明说）", out.UnknownSessions)
	}
	if out.TotalKwh == nil || *out.TotalKwh != 72.0 {
		t.Errorf("结算度数合计 = %v，期望 72", out.TotalKwh)
	}
	if out.TotalCostYuan == nil || *out.TotalCostYuan != 72.0 {
		t.Errorf("总花费 = %v，期望 72（1 元/度）", out.TotalCostYuan)
	}
	if out.TotalAddedKwh == nil || *out.TotalAddedKwh != 68.2 {
		t.Errorf("电池实充合计 = %v，期望 68.2", out.TotalAddedKwh)
	}
	if out.AvgCostPerSessionYuan == nil || *out.AvgCostPerSessionYuan != 36.0 {
		t.Errorf("每场平均 = %v，期望 36", out.AvgCostPerSessionYuan)
	}
	if out.MaxCostPerSessionYuan == nil || *out.MaxCostPerSessionYuan != 61.5 {
		t.Errorf("最贵一场 = %v，期望 61.5", out.MaxCostPerSessionYuan)
	}
	if out.MaxCostSessionID == nil || *out.MaxCostSessionID != 1 {
		t.Errorf("最贵那场的 id = %v，期望 1", out.MaxCostSessionID)
	}
	// 算不出度数的那场 ⇒ **不许**给 0 元（那是假数字）。
	for _, s := range out.SessionList {
		if s.SessionID == 3 && s.CostYuan != nil {
			t.Errorf("算不出度数的场次不该有费用：%v", *s.CostYuan)
		}
	}
	// 摘要与 caveat：服务端文案（常驻 ≤ 44，由 app_copy_test.go 钉宽度）。
	if !strings.Contains(out.Summary, "72.00") {
		t.Errorf("摘要句里没有合计度数：%q", out.Summary)
	}
	if !strings.Contains(out.Caveat, "1 场") {
		t.Errorf("caveat 没有明说那 1 场算不出：%q", out.Caveat)
	}
}

// TestChargeCostEmptyWindow 窗口内**一场充电都没有** ⇒ 不写「0 度 0 元」。
func TestChargeCostEmptyWindow(t *testing.T) {
	loc := chargeCostTestLoc(t)
	ws := time.Date(2026, 12, 7, 0, 0, 0, 0, loc)
	we := time.Date(2026, 12, 12, 10, 0, 0, 0, loc)
	spec, _ := chargeCostWindowSpecByKey("week")
	out := buildChargeCost(spec, ws, we, loc, "Asia/Shanghai", nil)

	if out.TotalKwh != nil || out.TotalCostYuan != nil {
		t.Errorf("没有充电时不该给数：kwh=%v cost=%v", out.TotalKwh, out.TotalCostYuan)
	}
	if out.Sessions != 0 || out.UnknownSessions != 0 {
		t.Errorf("场次统计不对：sessions=%d unknown=%d", out.Sessions, out.UnknownSessions)
	}
	if out.Summary != "本周没有充电记录" {
		t.Errorf("摘要句 = %q，期望「本周没有充电记录」", out.Summary)
	}
	if out.Caveat != "" {
		t.Errorf("没有充电时不该有 caveat：%q", out.Caveat)
	}
}

// TestChargeCostAllUnknown 窗口内**全部**算不出度数 ⇒ 摘要明说「算不出费用」。
func TestChargeCostAllUnknown(t *testing.T) {
	loc := chargeCostTestLoc(t)
	ws := time.Date(2026, 11, 1, 0, 0, 0, 0, loc)
	we := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	f := func(v float64) *float64 { return &v }
	rows := []chargeCostRow{{sessionID: 9, startDate: ws.Add(time.Hour), energyAdded: f(12.3)}}
	spec, _ := chargeCostWindowSpecByKey("last_month")
	out := buildChargeCost(spec, ws, we, loc, "Asia/Shanghai", rows)

	if out.TotalCostYuan != nil {
		t.Errorf("全部算不出时不该给费用：%v", *out.TotalCostYuan)
	}
	if !strings.Contains(out.Summary, "算不出费用") {
		t.Errorf("摘要句没有明说算不出：%q", out.Summary)
	}
	if !strings.Contains(out.Caveat, "算不出费用") {
		t.Errorf("caveat 没有明说算不出：%q", out.Caveat)
	}
}

// TestChargeCostNoteWidths ⓘ 里的口径说明**逐行**不许超宽（≤ noteLineWidthLimit）。
func TestChargeCostNoteWidths(t *testing.T) {
	loc := chargeCostTestLoc(t)
	ws := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	we := time.Date(2026, 12, 12, 10, 0, 0, 0, loc)
	f := func(v float64) *float64 { return &v }
	rows := []chargeCostRow{
		{sessionID: 1, startDate: ws, energyUsed: f(61.5), energyAdded: f(58.2)},
		{sessionID: 2, startDate: ws, energyUsed: nil, energyAdded: nil},
	}
	spec, _ := chargeCostWindowSpecByKey("month")
	out := buildChargeCost(spec, ws, we, loc, "Asia/Shanghai", rows)

	lines := strings.Split(out.Note, "\n")
	if len(lines) < 4 {
		t.Fatalf("口径说明只有 %d 行，太少了：%q", len(lines), out.Note)
	}
	for _, line := range lines {
		if w := copyVisualWidth(line); w > noteLineWidthLimit {
			t.Errorf("口径行宽度 %d > %d：%q", w, noteLineWidthLimit, line)
		}
	}
	// 推送标题与正文行（服务端渲染 ⇒ 宽度也有上限）。
	if w := copyVisualWidth(out.Title); w > appCopyWidthLimit {
		t.Errorf("推送标题宽度 %d > %d：%q", w, appCopyWidthLimit, out.Title)
	}
	for _, line := range strings.Split(out.Body, "\n") {
		if w := copyVisualWidth(line); w > noteLineWidthLimit {
			t.Errorf("推送正文行宽度 %d > %d：%q", w, noteLineWidthLimit, line)
		}
	}
}

// TestChargeCostPushTopSessions 推送正文里的「最贵的几场」是**服务端挑的**。
func TestChargeCostPushTopSessions(t *testing.T) {
	loc := chargeCostTestLoc(t)
	f := func(v float64) *float64 { return &v }
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, loc)
	sessions := []ChargeCostSession{
		{SessionID: 1, StartDate: base, BillKwh: f(10), CostYuan: f(10)},
		{SessionID: 2, StartDate: base.Add(time.Hour), BillKwh: f(60), CostYuan: f(60)},
		{SessionID: 3, StartDate: base.Add(2 * time.Hour), BillKwh: f(30), CostYuan: f(30)},
		{SessionID: 4, StartDate: base.Add(3 * time.Hour), BillKwh: f(40), CostYuan: f(40)},
	}
	lines := chargeCostPushTopSessions(sessions, loc)
	if len(lines) != chargeCostMaxPushSessions {
		t.Fatalf("挑了 %d 行，期望 %d 行", len(lines), chargeCostMaxPushSessions)
	}
	if !strings.Contains(lines[0], "60.00") {
		t.Errorf("第一行不是最贵的那场：%q", lines[0])
	}
}

// TestChargeCostAddedOnlySameSessions 「电池实充」只算**与结算同一批**场次。
//
// ⚠️ 为什么：若把「算不出度数的场次」的电池实充也加进来 ⇒ 「两个口径差多少」
//
//	就是拿两批场次相减 ⇒ 没有意义（ADR #147）。
func TestChargeCostAddedOnlySameSessions(t *testing.T) {
	loc := chargeCostTestLoc(t)
	ws := time.Date(2026, 11, 1, 0, 0, 0, 0, loc)
	we := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	f := func(v float64) *float64 { return &v }
	rows := []chargeCostRow{
		{sessionID: 1, startDate: ws, energyUsed: f(10), energyAdded: f(9)},
		// 网侧没记、电池实充有值 ⇒ 这一场**算不出费用** ⇒ 不进任何合计。
		{sessionID: 2, startDate: ws.Add(time.Hour), energyUsed: nil, energyAdded: f(30)},
	}
	spec, _ := chargeCostWindowSpecByKey("last_month")
	out := buildChargeCost(spec, ws, we, loc, "Asia/Shanghai", rows)

	if out.TotalAddedKwh == nil || *out.TotalAddedKwh != 9.0 {
		t.Errorf("电池实充合计 = %v，期望 9（只算与结算同一批的场次）", out.TotalAddedKwh)
	}
	if out.TotalKwh == nil || *out.TotalKwh != 10.0 {
		t.Errorf("结算度数合计 = %v，期望 10", out.TotalKwh)
	}
	if out.UnknownSessions != 1 {
		t.Errorf("算不出度数的场次 = %d，期望 1", out.UnknownSessions)
	}
}

// TestChargeCostRounded 合计**不许**留下浮点尾数（542.8899999999999 那类）。
func TestChargeCostRounded(t *testing.T) {
	loc := chargeCostTestLoc(t)
	ws := time.Date(2026, 11, 1, 0, 0, 0, 0, loc)
	we := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	f := func(v float64) *float64 { return &v }
	rows := []chargeCostRow{
		{sessionID: 1, startDate: ws, energyUsed: f(33.33), energyAdded: f(31.11)},
		{sessionID: 2, startDate: ws.Add(time.Hour), energyUsed: f(22.22), energyAdded: f(20.02)},
		{sessionID: 3, startDate: ws.Add(2 * time.Hour), energyUsed: f(11.11), energyAdded: f(10.03)},
	}
	spec, _ := chargeCostWindowSpecByKey("last_month")
	out := buildChargeCost(spec, ws, we, loc, "Asia/Shanghai", rows)

	if out.TotalKwh == nil || *out.TotalKwh != 66.66 {
		t.Errorf("结算度数合计 = %v，期望 66.66（不许有浮点尾数）", out.TotalKwh)
	}
	if out.TotalCostYuan == nil || *out.TotalCostYuan != 66.66 {
		t.Errorf("总花费 = %v，期望 66.66", out.TotalCostYuan)
	}
	if !strings.Contains(out.Summary, "66.66") {
		t.Errorf("摘要句里应出现 66.66：%q", out.Summary)
	}
}
