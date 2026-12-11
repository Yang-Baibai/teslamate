package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

// TestCopyVisualWidthSameAsClient 宽度口径与客户端棘轮一致（汉字/全角=2，半角=1，空格不计）。
// TestTripEnergyCopyWithinWidth 「这一趟为什么费电」的常驻文案：**极端值**也不许超宽。
//
// ⚠️ 数字位数会变（百分比 12 → 999、爬升 93 → 9999 米、度数 0.9 → 9999.9 度）
// ⇒ 一律用极端值渲染一遍（与 app_copy_test.go 的老规矩同款）。
func TestTripEnergyCopyWithinWidth(t *testing.T) {
	for _, s := range []string{
		fmt.Sprintf(appCopyTripEnergyHighTmpl, 999),
		fmt.Sprintf(appCopyTripEnergyLowTmpl, 999),
		fmt.Sprintf(appCopyTripEnergyEvenTmpl, 999),
		fmt.Sprintf(appCopyTripEnergyHighClimbTmpl, 999, 9999),
		fmt.Sprintf(appCopyTripEnergyLowClimbTmpl, 999, 9999),
		fmt.Sprintf(appCopyTripEnergyClimbUpTmpl, 9999.9),
		fmt.Sprintf(appCopyTripEnergyClimbDownTmpl, 9999.9),
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("常驻文案宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
	// 口径说明：ⓘ 里**逐行**印 ⇒ 每行 ≤ noteLineWidthLimit。
	note := tripInsightNote("130 km/h 以上", 999, 0.064, []float64{0.01, 0.118})
	for _, line := range strings.Split(note, "\n") {
		if w := copyVisualWidth(line); w > noteLineWidthLimit {
			t.Errorf("口径行宽度 %d > %d：%q", w, noteLineWidthLimit, line)
		}
	}
}

// TestEnergyPeriodCopyWithinWidth 「这段时间开得费不费电」的常驻文案：**极端值**也不许超宽。
//
// ⚠️ 数字位数会变（趟数 27 → 999、公里 345 → 9999、度数 61 → 9999、百分比 3 → 999）
// ⇒ 一律用极端值渲染一遍 ⇒ 宽度留足余量（与老规矩同款）。
func TestEnergyPeriodCopyWithinWidth(t *testing.T) {
	for _, s := range []string{
		fmt.Sprintf(appCopyEnergyPeriodSummaryTmpl, appCopyEnergyPeriodLabelWeek, 999, 9999, 9999),
		fmt.Sprintf(appCopyEnergyPeriodSummaryHotTmpl, appCopyEnergyPeriodLabelWeek, 999, 9999, 9999, 999),
		fmt.Sprintf(appCopyEnergyPeriodSummaryCoolTmpl, appCopyEnergyPeriodLabelMonth, 999, 9999, 9999, 999),
		fmt.Sprintf(appCopyEnergyPeriodScopeTmpl, 999, 999),
		fmt.Sprintf(appCopyEnergyPeriodHighTmpl, 999),
		fmt.Sprintf(appCopyEnergyPeriodLowTmpl, 999),
		fmt.Sprintf(appCopyEnergyPeriodEvenTmpl, 999),
		fmt.Sprintf(appCopyEnergyPeriodHighClimbTmpl, 999, 9999),
		fmt.Sprintf(appCopyEnergyPeriodLowClimbTmpl, 999, 9999),
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("常驻文案宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
}

// TestChargePlaceSubtitleWithinWidth 「常充地点」事实行：**极端值**也不许超宽。
//
// ⚠️ **v0.228.0 补的欠账**：这行原来是 charge_places.go 里 fmt.Sprintf 拼的
// ⇒ 不在宽度管辖里 ⇒ 极端值下能到 45 宽（> 44）。
func TestChargePlaceSubtitleWithinWidth(t *testing.T) {
	p := ChargePlace{
		Sessions:   999,
		Kwh:        9999.9,
		AvgMinutes: placeIntPtr(999),
		AvgPowerKw: placeIntPtr(999),
		Kind:       chargePlaceKindMixed,
	}
	s := chargePlaceSubtitle(p)
	if w := copyVisualWidth(s); w > appCopyWidthLimit {
		t.Errorf("「常充地点」事实行宽度 %d > %d：%q", w, appCopyWidthLimit, s)
	}
}
func TestCopyVisualWidthSameAsClient(t *testing.T) {
	cases := []struct {
		s    string
		want int
	}{
		{"", 0},
		{"车内", 4},
		{"a b", 2}, // 空格不算
		{"50.0", 4},
		{"℃", 1}, // U+2103 不在汉字/全角区间 ⇒ 按半角算（客户端同）
		{"，", 2}, // 全角标点
		{"⇒", 1}, // U+21D2 同上
		{"·", 1}, // U+00B7 同上
	}
	for _, c := range cases {
		if got := copyVisualWidth(c.s); got != c.want {
			t.Fatalf("copyVisualWidth(%q) = %d，期望 %d", c.s, got, c.want)
		}
	}
}

// TestAppVisibleCopyWithinWidthLimit 服务端**常驻**印在 App 上的文案不许超宽。
//
// ⚠️ 这正是 v0.142.0 那条 78 宽度长句溜过去的地方：
// 客户端啰嗦棘轮只扫 .kt ⇒ 服务端拼出来的超长文案没人拦。
func TestAppVisibleCopyWithinWidthLimit(t *testing.T) {
	// ① 座舱闷热文案（App 座舱卡常驻渲染）
	inside := 50.0
	outside := 30.0
	ch := cabinHeat(&inside, &outside, nil, false)
	if ch == nil || ch.Text == "" {
		t.Fatalf("座舱闷热文案不该为空：%+v", ch)
	}
	if w := copyVisualWidth(ch.Text); w > appCopyWidthLimit {
		t.Fatalf("座舱闷热文案宽度 %d > %d：%q", w, appCopyWidthLimit, ch.Text)
	}

	// ② 车外温度读不到时的那句（App 续航卡常驻渲染，v0.144.0 收窄过）
	if w := copyVisualWidth(staleOutsideTempCaveat); w > appCopyWidthLimit {
		t.Fatalf("车外温度口径宽度 %d > %d：%q", w, appCopyWidthLimit, staleOutsideTempCaveat)
	}

	// ③ 低温分支的口径（同样会常驻印出来）
	m := &rangeModel{LowTempSamples: 3}
	low := 5.0
	cav := m.tempCaveat(&low)
	if w := copyVisualWidth(cav); w > appCopyWidthLimit {
		t.Fatalf("低温口径宽度 %d > %d：%q", w, appCopyWidthLimit, cav)
	}
}

// TestBatteryResidentLinesWithinWidth App **常驻**印的电池句子：渲染出来也不许超宽。
//
// ⚠️ **v0.197.0 的实测**（模拟器 1440×3200@600，车况页电池卡）：
//
//	「充电习惯：平均从 36% 开始充 · 12 次从 10% 以下开始充 · 上次充电是今天」= **60 宽**
//	⇒ App 用独立 Text(...) 常驻印出来 ⇒ **折成两行**；
//	衰减结论（**55 宽**）折行后还留下「过 0)」的**孤字尾行**。
//
// ⇒ 根因：**服务端拼出来的句子没人管宽度** —— Hermes 闸门 26 的判据②
//
//	只查 app_copy.go 里**声明的常量**，fmt.Sprintf 拼出来的句子一个判据都没有
//	（ADR #83 的盲区）⇒ v0.197.0 把骨架搬进 app_copy.go（判据②自动盖住），
//	**这条单测**管的是「**填上数字之后**」的那一步。
//
// ⚠️ 数字位数会变（场次 88 → 9999、百分比 36 → 100、速率 -0.052 → -99.999）
// ⇒ 这里一律用**极端值**渲染一遍 ⇒ 宽度留足了余量。
func TestBatteryResidentLinesWithinWidth(t *testing.T) {
	// ① 充电习惯短句（App 常驻层印它）
	for _, v := range []float64{0, 36, 100} {
		s := fmt.Sprintf(appCopyUsageHeadlineTmpl, int(math.Round(v)))
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("充电习惯短句（%v%%）宽度 %d > %d：%q", v, w, appCopyWidthLimit, s)
		}
	}
	// ② 衰减结论的三种分支 + 兜底（headline 只说结论）
	for _, c := range []struct {
		name string
		d    *BatteryDecay
	}{
		{"检得出衰减", &BatteryDecay{Conclusion: DecayDetectable, NaivePer1000Km: -99.999}},
		{"与 0 区分不开", &BatteryDecay{Conclusion: DecayWeak, UnderlyingPer1000Km: -99.999}},
		{"检不出趋势", &BatteryDecay{Conclusion: DecayNotDetectable}},
		{"样本不足", &BatteryDecay{Conclusion: DecayInsufficient}},
	} {
		s := decayHeadline(c.d)
		if s == "" {
			t.Fatalf("[%s] 衰减结论不该为空", c.name)
		}
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("[%s] 衰减结论宽度 %d > %d：%q", c.name, w, appCopyWidthLimit, s)
		}
	}
	// ③ 骨架逐条点名（app_copy.go 的每条文案都得过宽度；这里也算一份「不许空壳」）
	for _, s := range []string{
		appCopyUsageHeadlineTmpl,
		appCopyDecayDetectableTmpl,
		appCopyDecayWeak,
		appCopyDecayNotDetectable,
		appCopyDecayNoSamples,
		appCopyDecayCiTmpl,
		appCopyDecayCiCrossZeroTmpl,
		appCopyDecayWeakEvidenceTmpl,
		// ⚠️ **v0.198.0**：当前充电状态的文案零件（状态结论 + 数字零件）。
		appCopyChargeStateCharging,
		appCopyChargeStateComplete,
		appCopyChargeStateStopped,
		appCopyChargeStateNoPower,
		appCopyChargeStateDisconnected,
		appCopyChargeStateUnknown,
		appCopyChargeSocTmpl,
		appCopyChargeSocLastTmpl,
		appCopyChargeLimitTmpl,
		appCopyChargePowerTmpl,
		appCopyChargeRemainTmpl,
		// ⚠️ **v0.198.0**：**读不到**时的那三句（车在休眠 / 车离线 / 还没拿到过）。
		appCopyChargeUnavailableAsleep,
		appCopyChargeUnavailableOffline,
		appCopyChargeUnavailableNoData,
		// ⚠️ **v0.213.0**：充电结局的 8 条结论词（App 结局卡常驻印的那一句）。
		appCopyOutcomeCharging,
		appCopyOutcomeComplete,
		appCopyOutcomeTapered,
		appCopyOutcomeEndedEarly,
		appCopyOutcomeInterrupted,
		appCopyOutcomeNoPower,
		appCopyOutcomeUnknown,
		// ⚠️ **v0.222.0**：「充电停住了」的结论与事实零件（App 常驻印 verdict）。
		appCopyStallInterrupted,
		appCopyStallNoPower,
		appCopyStallStalledTmpl,
		appCopyStallSocTmpl,
		appCopyStallAddedTmpl,
		appCopyStallAdvice,
		// ⚠️ **v0.204.0**：车况页那两组常驻文案（座舱闷热 / 里程表限定语）。
		appCopyCabinHeatBothTmpl,
		appCopyCabinHeatOneTmpl,
		appCopyOdometerGpsEstimate,
		appCopyOdometerSourceOnly,
		appCopyOdometerWithDayTmpl,
		// ⚠️ **v0.230.0**：「这段时间开得费不费电」的常驻文案（时段结论）。
		appCopyEnergyPeriodLabelWeek,
		appCopyEnergyPeriodLabelLastWeek,
		appCopyEnergyPeriodLabelMonth,
		appCopyEnergyPeriodSummaryTmpl,
		appCopyEnergyPeriodSummaryHotTmpl,
		appCopyEnergyPeriodSummaryCoolTmpl,
		appCopyEnergyPeriodScopeTmpl,
		appCopyEnergyPeriodHighTmpl,
		appCopyEnergyPeriodLowTmpl,
		appCopyEnergyPeriodEvenTmpl,
		appCopyEnergyPeriodHighClimbTmpl,
		appCopyEnergyPeriodLowClimbTmpl,
		// ⚠️ **v0.231.0**：阶段③「充电成本账单」的常驻文案。
		appCopyChargeCostLabelLastMonth,
		appCopyChargeCostSummaryTmpl,
		appCopyChargeCostSummaryEmptyTmpl,
		appCopyChargeCostSummaryUnknownTmpl,
		appCopyChargeCostCaveatPartialTmpl,
		appCopyChargeCostCaveatNoneTmpl,
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("常驻句子的骨架宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
	// ④ 依据行（ⓘ / 体检报告正文）⇒ 受 noteLineWidthLimit 管（不是常驻层的 44）
	for _, c := range []struct {
		name string
		d    *BatteryDecay
	}{
		{"检得出衰减", &BatteryDecay{Conclusion: DecayDetectable, NaiveCiLo: -99.999, NaiveCiHi: -99.999}},
		{"与 0 区分不开", &BatteryDecay{Conclusion: DecayWeak, UnderlyingPer1000Km: -99.999, UnderlyingCiLo: -99.999, UnderlyingCiHi: 99.999}},
		{"检不出趋势", &BatteryDecay{Conclusion: DecayNotDetectable, NaiveCiLo: -99.999, NaiveCiHi: 99.999}},
	} {
		ev := decayEvidenceLine(c.d)
		if ev == "" {
			t.Fatalf("[%s] 依据行不该为空", c.name)
		}
		if w := copyVisualWidth(ev); w > noteLineWidthLimit {
			t.Errorf("[%s] 依据行宽度 %d > %d：%q", c.name, w, noteLineWidthLimit, ev)
		}
	}
}

// TestChargeCostCopyWithinWidth 「充电成本账单」的常驻文案：**极端值**也不许超宽。
//
// ⚠️ 数字位数会变（12.34 度 → 9999.99 度；费用同理）⇒ 一律用极端值渲染一遍。
func TestChargeCostCopyWithinWidth(t *testing.T) {
	for _, s := range []string{
		fmt.Sprintf(appCopyChargeCostSummaryTmpl, appCopyChargeCostLabelLastMonth, "9999.99", "9999.99"),
		fmt.Sprintf(appCopyChargeCostSummaryEmptyTmpl, appCopyChargeCostLabelLastMonth),
		fmt.Sprintf(appCopyChargeCostSummaryUnknownTmpl, appCopyChargeCostLabelLastMonth),
		fmt.Sprintf(appCopyChargeCostCaveatPartialTmpl, 999),
		fmt.Sprintf(appCopyChargeCostCaveatNoneTmpl, 999),
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("常驻文案宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
}

// ⚠️ **v0.204.0**：车况页那两组常驻文案**渲染后**也不许超宽。
//
// ⚠️ 座舱那句搬进定义处时**实测 47 宽**（超上限 3 ⇒ 字墙风险）⇒ 收短成 39。
func TestCarStatusResidentCopyWithinWidth(t *testing.T) {
	inside, outside := 61.5, 34.0
	s1 := fmt.Sprintf(appCopyCabinHeatBothTmpl,
		strconv.FormatFloat(inside, 'f', 1, 64), strconv.FormatFloat(outside, 'f', 1, 64))
	s2 := fmt.Sprintf(appCopyCabinHeatOneTmpl, strconv.FormatFloat(inside, 'f', 1, 64))
	// ⚠️ 里程表的日期最坏是「2025-11-27」（跨年时会带年份）。
	s3 := fmt.Sprintf(appCopyOdometerWithDayTmpl, "2025-11-27")
	for _, c := range []struct {
		name string
		s    string
	}{
		{"座舱·两个温度", s1},
		{"座舱·一个温度", s2},
		{"里程表·带日期", s3},
		{"里程表·只有来源", appCopyOdometerSourceOnly},
		{"里程表·GPS 估算", appCopyOdometerGpsEstimate},
	} {
		if w := copyVisualWidth(c.s); w > appCopyWidthLimit {
			t.Errorf("[%s] 宽度 %d > %d：%q", c.name, w, appCopyWidthLimit, c.s)
		}
	}
	// ⚠️ 事实不许丢（收短措辞不许把关键信息删掉）
	for _, must := range []string{"车内", "车外", "上车前", "开门窗"} {
		if !strings.Contains(s1, must) {
			t.Errorf("座舱文案里少了 %q：%q", must, s1)
		}
	}
}

// TestStaleCaveatKeepsKeyFacts 收窄**不许**丢事实（宁可短，不可没说清）。
func TestStaleCaveatKeepsKeyFacts(t *testing.T) {
	for _, must := range []string{"读不到", "气温修正", "偏乐观"} {
		if !strings.Contains(staleOutsideTempCaveat, must) {
			t.Fatalf("收窄后丢了关键事实 %q：%q", must, staleOutsideTempCaveat)
		}
	}
}

// TestTempCaveatTemplatesMatchThresholds 模板里写死的阈值不许与判据漂移。
//
// ⚠️ v0.146.0：模板搬进 app_copy.go 后，里面的「≤10°C」是**写死的**
// （要能跨文件逐字比对，就不能是 fmt 出来的）⇒ 得钉住它与 rangeTempLowC 一致。
func TestTempCaveatTemplatesMatchThresholds(t *testing.T) {
	want := fmt.Sprintf("≤%.0f°C", rangeTempLowC)
	for _, tmpl := range []string{tempCaveatLowUntrustedTmpl, tempCaveatNoLowCorrectionTmpl} {
		if !strings.Contains(tmpl, want) {
			t.Fatalf("温度口径模板里的阈值与判据不一致（模板写死 %q、判据 %v）：%q", want, rangeTempLowC, tmpl)
		}
		if w := copyVisualWidth(tmpl); w > appCopyWidthLimit {
			t.Fatalf("温度口径模板宽度 %d > %d：%q", w, appCopyWidthLimit, tmpl)
		}
	}
}

// TestTempCaveatRenderedWithinWidth 渲染出来（含样本条数）也不许超宽。
//
// ⚠️ 模板宽度是「样本条数按 %d 算」的 ⇒ 真填上数字可能更宽
// ⇒ 这里按真实的条数渲染一遍再量（低温条数实测只有个位数，128 是留给未来的余量）。
func TestTempCaveatRenderedWithinWidth(t *testing.T) {
	for _, n := range []int{1, 3, 128} {
		s := fmt.Sprintf(tempCaveatLowUntrustedTmpl, n)
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Fatalf("低温口径（%d 条样本）宽度 %d > %d：%q", n, w, appCopyWidthLimit, s)
		}
		s2 := fmt.Sprintf(tempCaveatNoLowCorrectionTmpl, n)
		if w := copyVisualWidth(s2); w > appCopyWidthLimit {
			t.Fatalf("未做低温修正口径（%d 条样本）宽度 %d > %d：%q", n, w, appCopyWidthLimit, s2)
		}
	}
}

// assertNoteLinesWithinWidth 量一段服务端下发文案的**每一行**（按「；」拆行，客户端同规则）。
//
// ⚠️ 客户端拆行用的也是「；」（ui/BatteryDecay.kt 的 detailLines）⇒ 两端同一个拆法。
// ⚠️ 用 Errorf 不用 Fatalf ⇒ 一次把所有超限的行都报出来（不是一个一个试）。
func assertNoteLinesWithinWidth(t *testing.T, name, text string) {
	t.Helper()
	if strings.TrimSpace(text) == "" {
		return
	}
	for _, c := range strings.Split(text, "；") {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if w := copyVisualWidth(c); w > noteLineWidthLimit {
			t.Errorf("[%s] 分句宽度 %d > %d：%q", name, w, noteLineWidthLimit, c)
		}
	}
}

// TestDecayNoteLinesWithinWidth 服务端下发的 ⓘ 文案：每一行一个事实、每行不许超宽。
//
// ⚠️ v0.147.0 实测：caveat 整段 **750** 宽（12 个话题用「；」挤成一段）⇒ 展开是一堵字墙；
//
//	而客户端的 ⓘ 预算只扫客户端调用点的字面量 ⇒ 服务端这一半没人管 ⇒ 这道单测补上。
//
// ⚠️ **v0.169.0：这一版从「一条路径」扩到「每一条条件分支」。**
//
//	v0.147.0 那版只摆了一个样本（有落差 / 落差显著）⇒ decayCaveat 的**其余分支**
//	（没有落差 / 落差不显著 / 不触发高估 / 区间上界贴着 0 / 没有气温样本 /
//	  气温样本不足 / 没有留一法 / 没有空会话 / 字段最少）
//	**从没被任何判据跑过** ⇒ 「闸门跑绿 ≠ 它在检查东西」（与 ADR #69 的盲区同一类）。
//	⇒ 现在把每一条条件分支都摆出来逐条量。
//
// ⚠️ **顺带把 analyzeBatteryDecay 的两条提前返回也钉上** ——
//
//	那两句（点数不足 / 线性拟合失败）也是**服务端下发**的 caveat，
//	同样会进 App 的 ⓘ ⇒ 同样要守行宽。
func TestDecayNoteLinesWithinWidth(t *testing.T) {
	// 基准值取**线上真实形状**（2026-11-12 那份）：改动会让某个分支不触发。
	base := func() *BatteryDecay {
		return &BatteryDecay{
			N: 18, StrictN: 18, ExcludedN: 12, DroppedEmpty: 1,
			SpanKm: 10104.457, SpanDays: 90,
			NaivePer1000Km: -0.104, NaiveCiLo: -0.162, NaiveCiHi: -0.047,
			NaiveSignificant: true, R2Linear: 0.478,
			HasStep: true, StepKm: 96791.508598, StepDate: "2026-09-28",
			StepKwh: -0.7, StepCiLo: -1.078, StepCiHi: -0.323, StepSignificant: true,
			R2Step: 0.744, NaiveOverstate: 5.446,
			UnderlyingPer1000Km: -0.019, UnderlyingCiLo: -0.081, UnderlyingCiHi: 0.043,
			UnderlyingSignificant: false,
			TempPerC:              0.011, TempR2: 0.151, TempN: 18,
			AdjustedPer1000Km: -0.023, AdjustedCiLo: -0.083, AdjustedCiHi: 0.037,
			AdjustedSignificant: false,
			LeaveOneOutMin:      -0.037, LeaveOneOutMax: -0.004,
			LeaveOneOutSignificant: 0, LeaveOneOutTotal: 18,
		}
	}
	mut := func(f func(*BatteryDecay)) *BatteryDecay {
		d := base()
		f(d)
		return d
	}

	cases := []struct {
		name string
		d    *BatteryDecay
	}{
		{"线上真实形状", base()},
		{"没有落差", mut(func(d *BatteryDecay) { d.HasStep = false })},
		{"落差存在但不显著", mut(func(d *BatteryDecay) { d.StepSignificant = false })},
		{"落差没被高估（不触发那条）", mut(func(d *BatteryDecay) { d.NaiveOverstate = 1.05 })},
		{"区间上界贴着 0", mut(func(d *BatteryDecay) {
			d.UnderlyingCiHi = -0.0056
			d.UnderlyingCiLo = -0.08
		})},
		{"没有气温样本", mut(func(d *BatteryDecay) {
			d.TempN = 0
			d.TempPerC = 0
			d.TempR2 = 0
		})},
		{"气温样本不足 5 条", mut(func(d *BatteryDecay) { d.TempN = 3 })},
		{"没有留一法", mut(func(d *BatteryDecay) {
			d.LeaveOneOutTotal = 0
			d.LeaveOneOutSignificant = 0
		})},
		{"没有空会话", mut(func(d *BatteryDecay) { d.DroppedEmpty = 0 })},
		{"字段最少", &BatteryDecay{N: 8, StrictN: 8}},
	}
	for _, c := range cases {
		assertNoteLinesWithinWidth(t, c.name, decayCaveat(c.d))
	}

	// ⚠️ analyzeBatteryDecay 的两条提前返回（也是服务端下发的 caveat）
	assertNoteLinesWithinWidth(t, "点数不足", analyzeBatteryDecay(nil, 0, 0, 0, 0).Caveat)
	collinear := make([]decayPoint, 8)
	for i := range collinear {
		collinear[i] = decayPoint{date: "2026-01-01", km: 100, kwh: 60}
	}
	assertNoteLinesWithinWidth(t, "线性拟合失败", analyzeBatteryDecay(collinear, 0, 0, 10, 0).Caveat)

	// 方法说明（也是服务端下发、进 App ⓘ 的那一行）
	assertNoteLinesWithinWidth(t, "方法说明", decayMethodTmpl)
}

// TestTripEnergyCaveatCopyWithinWidth 「这一趟为什么费电」的 caveat（**常驻** ⇒ ≤ 44）。
//
// ⚠️ 这几条是服务端**直接下发**给 App 常驻印的 ⇒ 必须在宽度管辖里（ADR #83）。
func TestTripEnergyCaveatCopyWithinWidth(t *testing.T) {
	for _, s := range []string{
		appCopyTripEnergyCaveatNoWh,
		appCopyTripEnergyCaveatNoBaseline,
		appCopyTripEnergyCaveatShortTrip,
		appCopyTripEnergyCaveatFewSamples,
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("caveat 宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
}

// TestTripRankSummaryWithinWidth 「哪几趟比平时费电」那张卡的摘要句（**常驻** ⇒ ≤ 44）。
func TestTripRankSummaryWithinWidth(t *testing.T) {
	for _, s := range []string{
		fmt.Sprintf(appCopyTripRankSummaryTmpl, 999, 999, 999),
		fmt.Sprintf(appCopyTripRankSummaryNoneTmpl, 999),
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("摘要句宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
}

// TestChargePlaceSubtitleTemplatesWithinWidth 「常充地点」事实行的三个模板。
//
// ⚠️ **v0.228.0**：这三个模板搬进 app_copy.go ⇒ 从此**受宽度管辖**
//
//	（此前它们是 charge_places.go 里 fmt.Sprintf 拼的 ⇒ 极端值能到 45 宽）。
func TestChargePlaceSubtitleTemplatesWithinWidth(t *testing.T) {
	for _, s := range []string{
		fmt.Sprintf(appCopyChargePlaceSessionsTmpl, 999, "9999.9"),
		fmt.Sprintf(appCopyChargePlaceAvgMinutesTmpl, 999),
		fmt.Sprintf(appCopyChargePlaceAvgPowerTmpl, 999),
	} {
		if w := copyVisualWidth(s); w > appCopyWidthLimit {
			t.Errorf("模板宽度 %d > %d：%q", w, appCopyWidthLimit, s)
		}
	}
}
