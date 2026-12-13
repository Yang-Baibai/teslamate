package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// ══════════════════════════════════════════════════════════════════════
// 可配置的告警阈值（ADR #150）—— 单测
// ══════════════════════════════════════════════════════════════════════
//
// ## 这组单测钉什么
//
//  ① **默认值 = 现行阈值**（10 个数逐个钉死）
//     ⇒ 「不改配置时线上行为与现在完全一致」不是一句承诺，是断言。
//  ② **覆盖真的生效**（改阈值 ⇒ 判定跟着变）。
//  ③ **坏配置不许悄悄生效**：越界 / 非整数 / 未知键 / 组合不成立
//     ⇒ 一律**拒绝或回落默认**，并**说出来**（不静默丢弃）。
//  ④ 标签宽度受 appCopyWidthLimit 管（App 设置页将来要印它）。

// TestDefaultThresholdsMatchCurrentConstants 默认阈值必须**等于现行阈值**。
//
// ⚠️ 这是「不改配置时线上行为与现在完全一致」那条承诺的**唯一护栏**。
//
//	改了默认值 ⇒ 这条断言立刻红 ⇒ 必须在 CHANGELOG 里写清为什么。
func TestDefaultThresholdsMatchCurrentConstants(t *testing.T) {
	th := defaultThresholds()
	cases := []struct {
		key  string
		got  float64
		want float64
	}{
		{thresholdKeyTpmsMinBar, th.TpmsMinBar, 2.5},
		{thresholdKeyTpmsMaxBar, th.TpmsMaxBar, 3.3},
		{thresholdKeyTpmsOutlierDelta, th.TpmsOutlierDelta, 0.2},
		{thresholdKeyDataStaleHours, float64(th.DataStaleHours), 24},
		{thresholdKeyDataWarnHours, float64(th.DataWarnHours), 6},
		{thresholdKeyLowBatterySoc, float64(th.LowBatterySoc), 20},
		{thresholdKeyLowBatterySevereSoc, float64(th.LowBatterySevereSoc), 10},
		{thresholdKeyLowBatteryParkedAgeHours, float64(th.LowBatteryParkedAgeHours), 2},
		// ⚠️ v0.241.0（ADR #155）：这两个原来只是「只读透出」的固定值 ⇒ 现在进可配置表。
		{thresholdKeyUnlockTimeoutMinutes, float64(th.UnlockTimeoutMinutes), 30},
		{thresholdKeyWindowTimeoutMinutes, float64(th.WindowTimeoutMinutes), 30},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("默认阈值 %s = %g，必须是 %g", c.key, c.got, c.want)
		}
	}
	// 默认值也必须等于 alerts.go 里的常量（**唯一事实源**）。
	if th.LowBatterySoc != LowBatterySoc || th.LowBatterySevereSoc != LowBatterySevereSoc ||
		th.LowBatteryParkedAgeHours != LowBatteryParkedAgeHours {
		t.Fatalf("低电量三个默认值与 alerts.go 的常量对不上：%+v", th)
	}
	if th.TpmsMinBar != TpmsMinBar || th.TpmsMaxBar != TpmsMaxBar || th.TpmsOutlierDelta != TpmsOutlierDelta {
		t.Fatalf("胎压三个默认值与 alerts.go 的常量对不上：%+v", th)
	}
	if th.DataStaleHours != DataStaleHours || th.DataWarnHours != DataWarnHours {
		t.Fatalf("数据新鲜度两个默认值与 alerts.go 的常量对不上：%+v", th)
	}
	if th.UnlockTimeoutMinutes != UnlockTimeoutMinutes || th.WindowTimeoutMinutes != WindowTimeoutMinutes {
		t.Fatalf("未锁车 / 车窗未关的默认值与 alerts.go 的常量对不上：%+v", th)
	}
}

// TestDefaultThresholdsAreValid 默认值本身必须**通过跨字段校验**。
func TestDefaultThresholdsAreValid(t *testing.T) {
	if err := validateThresholdSet(defaultThresholds()); err != nil {
		t.Fatalf("默认值不该违反跨字段规则：%v", err)
	}
}

// TestThresholdSpecsAreConsistent 清单里的每个键都要能被 get/set 覆盖。
//
// ⚠️ 这是**清单与实现的对账**：少写一个 switch 分支 ⇒ 这里立刻红。
func TestThresholdSpecsAreConsistent(t *testing.T) {
	if len(thresholdSpecs) != 10 {
		t.Fatalf("可配置阈值应该是 10 个（8 个告警 ＋ 未锁车 / 车窗未关两个提醒时长），现在是 %d", len(thresholdSpecs))
	}
	seen := map[string]bool{}
	th := defaultThresholds()
	for _, sp := range thresholdSpecs {
		if seen[sp.Key] {
			t.Fatalf("阈值键重复：%s", sp.Key)
		}
		seen[sp.Key] = true
		if sp.Default != th.get(sp.Key) {
			t.Errorf("%s 的清单默认值 %g 与结构体默认值 %g 对不上", sp.Key, sp.Default, th.get(sp.Key))
		}
		// 取一个**在范围内**的别的值 ⇒ set 之后 get 必须读得回来。
		probe := sp.Default
		if sp.Min <= sp.Max {
			probe = sp.Min
			if probe == sp.Default {
				probe = sp.Max
			}
		}
		copied := th
		if !copied.set(sp.Key, probe) {
			t.Fatalf("%s 没有实现 set", sp.Key)
		}
		if got := copied.get(sp.Key); got != probe {
			t.Errorf("%s set 之后 get 出来是 %g", sp.Key, got)
		}
	}
}

// TestDefaultThresholdsBehaviorUnchanged 用**默认阈值**跑判定，
//
// 结果必须与「现行阈值」逐条一致（越界 / 离群 / 数据年龄 / 低电量）。
func TestDefaultThresholdsBehaviorUnchanged(t *testing.T) {
	th := defaultThresholds()
	f := func(v float64) *float64 { return &v }
	i := func(v int) *int { return &v }

	// 胎压：2.4 越界 ⇒ 报；2.6 在范围内 ⇒ 不报。
	if r := EvaluateTpms(th, f(2.4), nil, nil, nil); !r.Alerting {
		t.Fatalf("2.4 bar 低于下限 2.5 ⇒ 必须报：%+v", r)
	}
	if r := EvaluateTpms(th, f(2.6), nil, nil, nil); r.Alerting {
		t.Fatalf("2.6 bar 在范围内 ⇒ 不该报：%+v", r)
	}
	// 单胎离群：2.9 / 2.9 / 2.9 / 2.6 ⇒ 中位数 2.9，差 0.3 > 0.2 ⇒ 右后报。
	if r := EvaluateTpms(th, f(2.9), f(2.9), f(2.9), f(2.6)); !r.Alerting || r.Wheels[0] != "右后" {
		t.Fatalf("单胎离群 0.3 bar ⇒ 右后必须报：%+v", r)
	}
	// 离群差刚好等于阈值 0.2 ⇒ 不报（阈值是「超过」而不是「达到」）。
	if r := EvaluateTpms(th, f(2.9), f(2.9), f(2.9), f(2.7)); r.Alerting {
		t.Fatalf("离群差刚好 0.2 bar ⇒ 不该报：%+v", r)
	}

	// 数据新鲜度：6 小时 = 注意（未过期）；24 小时 = 过期。
	now := time.Now()
	if a := EvaluateDataAge(th, now.Add(-6*time.Hour)); !a.Warn || a.Stale {
		t.Fatalf("6 小时 ⇒ 该注意但不该过期：%+v", a)
	}
	if a := EvaluateDataAge(th, now.Add(-24*time.Hour)); !a.Warn || !a.Stale {
		t.Fatalf("24 小时 ⇒ 该过期：%+v", a)
	}

	// 低电量：20% 恰好等于阈值 ⇒ 不报；19% ⇒ 报。
	if r := EvaluateLowBattery(th, i(20), false, false, 0); r.Low {
		t.Fatalf("20%% 恰好等于阈值 ⇒ 不该报：%+v", r)
	}
	if r := EvaluateLowBattery(th, i(19), false, false, 0); !r.Low || r.Severe {
		t.Fatalf("19%% ⇒ 该报低电量：%+v", r)
	}
}

// TestApplyThresholdOverrides 覆盖生效 + 坏配置被拒。
func TestApplyThresholdOverrides(t *testing.T) {
	base := defaultThresholds()

	// ① 合法覆盖 ⇒ 生效。
	th, rejected := applyThresholdOverrides(base, map[string]float64{
		thresholdKeyTpmsMinBar: 2.8,
	})
	if len(rejected) != 0 {
		t.Fatalf("合法覆盖不该被拒：%v", rejected)
	}
	if th.TpmsMinBar != 2.8 {
		t.Fatalf("覆盖没生效：%g", th.TpmsMinBar)
	}
	// 覆盖真的改变判定：2.7 bar 在默认阈值下正常，在 2.8 的下限下越界。
	f := func(v float64) *float64 { return &v }
	if r := EvaluateTpms(base, f(2.7), nil, nil, nil); r.Alerting {
		t.Fatalf("默认下限 2.5 下 2.7 bar 不该报：%+v", r)
	}
	if r := EvaluateTpms(th, f(2.7), nil, nil, nil); !r.Alerting {
		t.Fatalf("下限改成 2.8 后 2.7 bar 必须报：%+v", r)
	}

	// ② 未知键 ⇒ 忽略并**说出来**。
	th2, rejected2 := applyThresholdOverrides(base, map[string]float64{"not_a_threshold": 1})
	if len(rejected2) != 1 {
		t.Fatalf("未知键必须被记下来：%v", rejected2)
	}
	if th2 != base {
		t.Fatalf("未知键不该改动阈值：%+v", th2)
	}

	// ③ 越界 ⇒ 忽略这一条，其余照用。
	th3, rejected3 := applyThresholdOverrides(base, map[string]float64{
		thresholdKeyTpmsMaxBar: 99,
		thresholdKeyTpmsMinBar: 2.6,
	})
	if len(rejected3) != 1 {
		t.Fatalf("越界值必须被记下来：%v", rejected3)
	}
	if th3.TpmsMaxBar != base.TpmsMaxBar {
		t.Fatalf("越界值不该生效：%g", th3.TpmsMaxBar)
	}
	if th3.TpmsMinBar != 2.6 {
		t.Fatalf("合法的覆盖不该被牵连：%g", th3.TpmsMinBar)
	}

	// ④ 非整数（小时是整数键）⇒ 拒绝。
	_, rejected4 := applyThresholdOverrides(base, map[string]float64{
		thresholdKeyDataStaleHours: 12.5,
	})
	if len(rejected4) != 1 {
		t.Fatalf("非整数的取值必须被拒：%v", rejected4)
	}

	// ⑤ 组合不成立（下限 ≥ 上限）⇒ **这一对**退回默认，其余保留。
	th5, rejected5 := applyThresholdOverrides(base, map[string]float64{
		thresholdKeyTpmsMinBar:    3.5,
		thresholdKeyTpmsMaxBar:    3.0,
		thresholdKeyDataWarnHours: 8,
	})
	if len(rejected5) != 1 {
		t.Fatalf("组合不成立必须被记下来：%v", rejected5)
	}
	if th5.TpmsMinBar != base.TpmsMinBar || th5.TpmsMaxBar != base.TpmsMaxBar {
		t.Fatalf("不成立的胎压区间必须退回默认：%+v", th5)
	}
	if th5.DataWarnHours != 8 {
		t.Fatalf("不相关的阈值不该被牵连：%d", th5.DataWarnHours)
	}
}

// TestValidateThresholdValue 单值校验。
func TestValidateThresholdValue(t *testing.T) {
	sp := *thresholdSpecFor(thresholdKeyTpmsMinBar)
	if err := validateThresholdValue(sp, 2.8); err != nil {
		t.Fatalf("范围内的值不该被拒：%v", err)
	}
	if err := validateThresholdValue(sp, 0.1); err == nil {
		t.Fatal("低于下限的值必须被拒")
	}
	if err := validateThresholdValue(sp, 9); err == nil {
		t.Fatal("高于上限的值必须被拒")
	}
	spInt := *thresholdSpecFor(thresholdKeyDataStaleHours)
	if err := validateThresholdValue(spInt, 12.5); err == nil {
		t.Fatal("整数键不许小数")
	}
	if err := validateThresholdValue(spInt, 12); err != nil {
		t.Fatalf("整数不该被拒：%v", err)
	}
}

// TestRejectionMessagesUseChineseLabels 拒收文案必须是**车主看得懂的中文名**（ADR #155）。
//
// ⚠️ 为什么单钉这一条：App 的「告警阈值」页把服务端这句话**原样印在按钮下面** ——
// 印的是「tpms_min_bar 的取值 9 超出允许范围」时，车主根本不知道那是哪一项
// （他没见过键名，也不该需要见过）。
func TestRejectionMessagesUseChineseLabels(t *testing.T) {
	sp := *thresholdSpecFor(thresholdKeyTpmsMinBar)
	err := validateThresholdValue(sp, 9)
	if err == nil {
		t.Fatal("9 超出范围，必须被拒")
	}
	msg := err.Error()
	if !strings.Contains(msg, sp.Label) {
		t.Errorf("拒收文案里没有中文名 %q：%q", sp.Label, msg)
	}
	for _, key := range []string{thresholdKeyTpmsMinBar, thresholdKeyUnlockTimeoutMinutes} {
		if strings.Contains(msg, key) {
			t.Errorf("拒收文案里出现英文键名 %q：%q", key, msg)
		}
	}

	// 跨字段规则也一样（车主改一对的时候最容易撞上这条）。
	th := defaultThresholds()
	th.TpmsMinBar = th.TpmsMaxBar
	setErr := validateThresholdSet(th)
	if setErr == nil {
		t.Fatal("下限等于上限必须被拒")
	}
	if !strings.Contains(setErr.Error(), thresholdLabel(thresholdKeyTpmsMinBar)) ||
		!strings.Contains(setErr.Error(), thresholdLabel(thresholdKeyTpmsMaxBar)) {
		t.Errorf("跨字段的拒收文案必须点名是哪两项：%q", setErr.Error())
	}
	if strings.Contains(setErr.Error(), "tpms_") {
		t.Errorf("跨字段的拒收文案里不许出现英文键名：%q", setErr.Error())
	}
}

// TestValidateThresholdSet 三条跨字段规则。
func TestValidateThresholdSet(t *testing.T) {
	th := defaultThresholds()
	bad := th
	bad.TpmsMinBar = bad.TpmsMaxBar
	if err := validateThresholdSet(bad); err == nil {
		t.Fatal("胎压下限不小于上限必须被拒")
	}
	bad2 := th
	bad2.DataWarnHours = bad2.DataStaleHours
	if err := validateThresholdSet(bad2); err == nil {
		t.Fatal("注意不小于过期必须被拒")
	}
	bad3 := th
	bad3.LowBatterySevereSoc = bad3.LowBatterySoc
	if err := validateThresholdSet(bad3); err == nil {
		t.Fatal("严重偏低不小于低电量必须被拒")
	}
}

// TestEffectiveThresholdsWithoutDB 没有数据库时必须**回落默认值**。
//
// ⚠️ 单测里 db 是 nil（包级变量）⇒ 正好覆盖「表建不出来 / DB 异常」那条降级路径。
func TestEffectiveThresholdsWithoutDB(t *testing.T) {
	th := effectiveThresholds(context.Background())
	if th != defaultThresholds() {
		t.Fatalf("读不到阈值时必须回落默认值：%+v", th)
	}
}

// TestBuildThresholdsResponse 视图要**逐项**给出，且标出被覆盖的。
func TestBuildThresholdsResponse(t *testing.T) {
	th := defaultThresholds()
	th.TpmsMinBar = 2.8
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	resp := buildThresholdsResponse(th, map[string]time.Time{thresholdKeyTpmsMinBar: at}, nil)

	if len(resp.Items) != len(thresholdSpecs) {
		t.Fatalf("响应要逐项给出 %d 个阈值，实际 %d 个", len(thresholdSpecs), len(resp.Items))
	}
	if resp.Thresholds[thresholdKeyTpmsMinBar] != 2.8 {
		t.Fatalf("生效值要给对：%v", resp.Thresholds)
	}
	if resp.Defaults[thresholdKeyTpmsMinBar] != 2.5 {
		t.Fatalf("默认值要给对：%v", resp.Defaults)
	}
	var overridden int
	for _, it := range resp.Items {
		if it.Overridden {
			overridden++
			if it.Key != thresholdKeyTpmsMinBar {
				t.Fatalf("不该被标成覆盖的：%s", it.Key)
			}
			if it.UpdatedAt == nil {
				t.Fatalf("被覆盖的项必须给写入时刻：%s", it.Key)
			}
		}
	}
	if overridden != 1 {
		t.Fatalf("被覆盖的项必须正好 1 个，实际 %d 个", overridden)
	}
}

// TestThresholdLabelsWidth 中文名与说明受**宽度上限**管（App 设置页要印它们）。
func TestThresholdLabelsWidth(t *testing.T) {
	for _, sp := range thresholdSpecs {
		if w := copyVisualWidth(sp.Label); w > appCopyWidthLimit {
			t.Errorf("阈值 %s 的中文名宽度 %d > %d：%q", sp.Key, w, appCopyWidthLimit, sp.Label)
		}
		if w := copyVisualWidth(sp.Note); w > appCopyWidthLimit {
			t.Errorf("阈值 %s 的说明宽度 %d > %d：%q", sp.Key, w, appCopyWidthLimit, sp.Note)
		}
		if sp.Label == "" || sp.Note == "" {
			t.Errorf("阈值 %s 必须有中文名与说明", sp.Key)
		}
	}
}
