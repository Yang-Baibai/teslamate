package main

import (
	"testing"
	"time"
)

// ══════════════════════════════════════════════════════════════════════
// 持续状态告警（未锁车 / 车窗未关）—— 单测（ADR #153）
// ══════════════════════════════════════════════════════════════════════
//
// ## 这组单测钉什么
//
// ① **默认阈值仍是 30 分钟** ⇒ 搬回服务端后**线上行为与现在完全一致**。
// ② **未锁车**的四态：成立 / 不成立 / 读不到 / 陈旧。
// ③ **车窗未关**的六态：成立 / 全关 / 读不到 / 陈旧 / 在动 / 不知道在不在动。
// ④ **在动 ⇒ 打断并跳过整条判定**（ADR #128）⇒ 不会推出假的「已关好」。
//
// ⚠️ 这组用例**搬自推送脚本的自测**（scripts/watch-car-selftest.ps1）：
//
//	判定搬回服务端 ⇒ 那些场景改由这里的纯函数断言
//	⇒ 脚本那边只剩「照服务端结论推」这一件事（那边另有自测钉住）。

// evalContDefault 用**默认阈值**判一次（绝大多数用例关心的是判定规则，不是阈值）。
//
// ⚠️ **v0.241.0**：那两个 30 分钟进了可配置表 ⇒ 判定函数改成**接收一份阈值**
// （ADR #155）⇒ 这里显式给默认值，别让「用哪份阈值」变成隐式的。
// 可配置这条路径本身由 [TestContinuousTimeoutsAreConfigurable] 钉住。
func evalContDefault(f ContinuousFacts, st ContinuousState, now time.Time) (ContinuousConclusions, ContinuousState) {
	return EvaluateContinuousAlerts(f, st, now, defaultThresholds())
}

// contBoolPtr 取一个 *bool（三态用）。
//
// ⚠️ 名字带 cont 前缀：既有测试文件里已经有一个 boolPtr（charge_outcome_test.go）⇒ 同名会编译不过。
func contBoolPtr(b bool) *bool { return &b }

// TestContinuousTimeoutDefaultsAre30Minutes 两个时间阈值必须是 30 分钟。
//
// ⚠️ 这是「搬回服务端但**行为不变**」这条承诺的护栏：
//
//	默认值一旦被改动 ⇒ 推送提醒的时间就变了 ⇒ 必须写进 CHANGELOG。
func TestContinuousTimeoutDefaultsAre30Minutes(t *testing.T) {
	if UnlockTimeoutMinutes != 30 {
		t.Errorf("未锁车的阈值 = %d，必须是 30（默认值不许被悄悄改）", UnlockTimeoutMinutes)
	}
	if WindowTimeoutMinutes != 30 {
		t.Errorf("车窗未关的阈值 = %d，必须是 30（默认值不许被悄悄改）", WindowTimeoutMinutes)
	}
}

// TestEvaluateContinuousAlertsUnlocked 「未锁车」的四种情形。
func TestEvaluateContinuousAlertsUnlocked(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	unlocked := ContinuousFacts{Locked: contBoolPtr(false)}

	// ① 第一次观测到「没锁」⇒ 开始计时，但**还没到阈值**。
	c, st := evalContDefault(unlocked, ContinuousState{}, now)
	if st.UnlockedSince == nil {
		t.Fatalf("第一次观测到没锁 ⇒ 计时器应该起算")
	}
	if c.UnlockedTimeout {
		t.Errorf("刚解锁就报超时（阈值 30 分钟不该这么急）")
	}
	if c.UnlockedMinutes != 0 {
		t.Errorf("刚解锁时的持续分钟数 = %g，应为 0", c.UnlockedMinutes)
	}
	if c.UnlockTimeoutMinutes != 30 {
		t.Errorf("结论里给的阈值 = %d，必须是 30（脚本照它印文案）", c.UnlockTimeoutMinutes)
	}

	// ② 29.9 分钟 ⇒ 还没到 30 分钟。
	c, _ = evalContDefault(unlocked, st, now.Add(1794*time.Second)) // 29.9 分钟
	if c.UnlockedTimeout {
		t.Errorf("29.9 分钟就报超时 ⇒ 阈值被悄悄改了")
	}

	// ③ 31 分钟 ⇒ 超时（钉具体数值，不只钉「有没有超过 N」）。
	c, _ = evalContDefault(unlocked, st, now.Add(31*time.Minute))
	if !c.UnlockedTimeout {
		t.Errorf("31 分钟了还没报超时 ⇒ 阈值判定坏了")
	}
	if c.UnlockedMinutes < 30.9 || c.UnlockedMinutes > 31.1 {
		t.Errorf("持续分钟数 = %g，应在 30.9~31.1 之间", c.UnlockedMinutes)
	}

	// ④ 锁好了 ⇒ 计时清零（下次再解锁重新起算）。
	c, st2 := evalContDefault(ContinuousFacts{Locked: contBoolPtr(true)}, st, now.Add(40*time.Minute))
	if st2.UnlockedSince != nil {
		t.Errorf("锁好了却没清零计时器")
	}
	if c.UnlockedTimeout {
		t.Errorf("锁好了还报超时")
	}

	// ⑤ 锁车状态**读不到**（null）⇒ 计时器**保持不动**（读不到 ≠ 已经好了）。
	_, st3 := evalContDefault(ContinuousFacts{Locked: nil}, st, now.Add(50*time.Minute))
	if st3.UnlockedSince == nil || !st3.UnlockedSince.Equal(*st.UnlockedSince) {
		t.Errorf("锁车状态未知 ⇒ 计时器必须保持不动，实际 %v", st3.UnlockedSince)
	}

	// ⑥ 锁车状态**陈旧**（stale）⇒ 同样保持不动。
	_, st4 := evalContDefault(ContinuousFacts{Locked: contBoolPtr(true), LockedStale: true}, st, now.Add(60*time.Minute))
	if st4.UnlockedSince == nil || !st4.UnlockedSince.Equal(*st.UnlockedSince) {
		t.Errorf("锁车状态是旧值 ⇒ 计时器必须保持不动，实际 %v", st4.UnlockedSince)
	}
	// ⑦ 陈旧状态下**不该**从零起算（读不到 ≠ 没锁）。
	_, st5 := evalContDefault(ContinuousFacts{Locked: contBoolPtr(false), LockedStale: true}, ContinuousState{}, now)
	if st5.UnlockedSince != nil {
		t.Errorf("陈旧的锁车状态不该启动计时器（实测踩过的假告警根因）")
	}
}

// TestEvaluateContinuousAlertsWindow 「车窗未关」的六种情形。
func TestEvaluateContinuousAlertsWindow(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	parked := ContinuousFacts{OpenWindows: []string{"左前窗"}, Moving: contBoolPtr(false)}

	// ① 停着开着窗 ⇒ 起算。
	c, st := evalContDefault(parked, ContinuousState{}, now)
	if st.WindowOpenSince == nil {
		t.Fatalf("停着开着窗 ⇒ 车窗计时器应该起算")
	}
	if c.WindowOpenTimeout {
		t.Errorf("刚开着窗就报超时")
	}
	if c.WindowJudgementSkipped {
		t.Errorf("停着的时候不该跳过车窗判定")
	}
	if c.WindowTimeoutMinutes != 30 {
		t.Errorf("结论里给的阈值 = %d，必须是 30", c.WindowTimeoutMinutes)
	}

	// ② 31 分钟 ⇒ 超时。
	c, _ = evalContDefault(parked, st, now.Add(31*time.Minute))
	if !c.WindowOpenTimeout {
		t.Errorf("停着开着 31 分钟还没报超时")
	}
	if c.WindowOpenMinutes < 30.9 || c.WindowOpenMinutes > 31.1 {
		t.Errorf("持续分钟数 = %g，应在 30.9~31.1 之间", c.WindowOpenMinutes)
	}

	// ③ 全关上了 ⇒ 计时清零。
	_, st2 := evalContDefault(ContinuousFacts{OpenWindows: []string{}, Moving: contBoolPtr(false)}, st, now.Add(40*time.Minute))
	if st2.WindowOpenSince != nil {
		t.Errorf("车窗全关 ⇒ 计时器必须清零")
	}

	// ④ 车窗状态**读不到**（null）⇒ 计时器保持不动。
	_, st3 := evalContDefault(ContinuousFacts{OpenWindows: nil, Moving: contBoolPtr(false)}, st, now.Add(50*time.Minute))
	if st3.WindowOpenSince == nil || !st3.WindowOpenSince.Equal(*st.WindowOpenSince) {
		t.Errorf("车窗状态未知 ⇒ 计时器必须保持不动，实际 %v", st3.WindowOpenSince)
	}

	// ⑤ 车窗状态**陈旧**（stale）⇒ 保持不动；且不该从零起算。
	_, st4 := evalContDefault(ContinuousFacts{OpenWindows: []string{"左前窗"}, OpenWindowsStale: true, Moving: contBoolPtr(false)}, st, now.Add(60*time.Minute))
	if st4.WindowOpenSince == nil || !st4.WindowOpenSince.Equal(*st.WindowOpenSince) {
		t.Errorf("车窗状态是旧值 ⇒ 计时器必须保持不动，实际 %v", st4.WindowOpenSince)
	}
	_, st5 := evalContDefault(ContinuousFacts{OpenWindows: []string{"左前窗"}, OpenWindowsStale: true, Moving: contBoolPtr(false)}, ContinuousState{}, now)
	if st5.WindowOpenSince != nil {
		t.Errorf("陈旧的车窗结论不该启动计时器（实测踩过的假告警根因）")
	}

	// ⑥ **在动** ⇒ 打断计时 ＋ **跳过整条判定**（ADR #128）。
	//
	// ⚠️ 跳过时**不给结论**（不是「没问题」）⇒ 脚本既不推告警、也不推「已关好」。
	c, st6 := evalContDefault(ContinuousFacts{OpenWindows: []string{"左前窗"}, Moving: contBoolPtr(true)}, st, now.Add(70*time.Minute))
	if st6.WindowOpenSince != nil {
		t.Errorf("在动 ⇒ 车窗计时器必须被打断（停车后重新起算）")
	}
	if !c.WindowJudgementSkipped {
		t.Errorf("在动 ⇒ 必须标记「整条判定跳过」")
	}
	if c.WindowOpenTimeout {
		t.Errorf("在动时不该给出「车窗未关超时」的结论")
	}

	// ⑦ **不知道在不在动**（nil）⇒ 计时保持不动 ＋ 跳过整条判定（不猜）。
	c, st7 := evalContDefault(ContinuousFacts{OpenWindows: []string{"左前窗"}, Moving: nil}, st, now.Add(80*time.Minute))
	if st7.WindowOpenSince == nil || !st7.WindowOpenSince.Equal(*st.WindowOpenSince) {
		t.Errorf("不知道在不在动 ⇒ 车窗计时器必须保持不动，实际 %v", st7.WindowOpenSince)
	}
	if !c.WindowJudgementSkipped {
		t.Errorf("不知道在不在动 ⇒ 必须标记「整条判定跳过」")
	}
	if c.WindowOpenTimeout {
		t.Errorf("不知道在不在动时不该给出超时结论")
	}
}

// TestEvaluateContinuousAlertsKeepsThresholdInConclusion 结论里必须带阈值。
//
// ⚠️ 脚本的推送文案里那个「超过 N 分钟」的 N **只能来自这里**
// ⇒ 服务端不下发阈值，脚本就只剩「写死一个数」这一条路（那就白搬了）。
func TestEvaluateContinuousAlertsKeepsThresholdInConclusion(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	c, _ := evalContDefault(ContinuousFacts{}, ContinuousState{}, now)
	if c.UnlockTimeoutMinutes != UnlockTimeoutMinutes || c.WindowTimeoutMinutes != WindowTimeoutMinutes {
		t.Errorf("结论里的阈值与服务端常量对不上：%+v", c)
	}
	if !c.StateKnown {
		t.Errorf("纯函数判定的结论必须标明状态已知")
	}
}

// TestContinuousTimeoutsAreConfigurable 改过的阈值必须**真的改变判定**（ADR #155）。
//
// ⚠️ 只断言「配置能存进表」不够 —— 判定若仍读全局常量，配置就是空转
// （「纯函数单测全绿 ≠ 功能上线」那一类坑）。这里钉两个时间段：
// 默认 30 分钟下成立、改到 120 / 90 分钟后在同一时刻**不**成立，到了才成立。
func TestContinuousTimeoutsAreConfigurable(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	th := defaultThresholds()
	th.UnlockTimeoutMinutes = 120
	th.WindowTimeoutMinutes = 90

	// ── 未锁车：31 分钟在默认阈值下成立；改到 120 分钟后不成立。 ──
	unlocked := ContinuousFacts{Locked: contBoolPtr(false)}
	_, stUnlock := EvaluateContinuousAlerts(unlocked, ContinuousState{}, now, defaultThresholds())
	if c, _ := EvaluateContinuousAlerts(unlocked, stUnlock, now.Add(31*time.Minute), th); c.UnlockedTimeout {
		t.Errorf("阈值改成 120 分钟后，31 分钟就报超时 ⇒ 判定没读配置")
	}
	if c, _ := EvaluateContinuousAlerts(unlocked, stUnlock, now.Add(119*time.Minute), th); c.UnlockedTimeout {
		t.Errorf("阈值 120 分钟，119 分钟就报超时 ⇒ 边界不对")
	}
	if c, _ := EvaluateContinuousAlerts(unlocked, stUnlock, now.Add(120*time.Minute), th); !c.UnlockedTimeout {
		t.Errorf("阈值 120 分钟，到 120 分钟却不报超时 ⇒ 判定没读配置")
	} else if c.UnlockTimeoutMinutes != 120 {
		t.Errorf("结论里的阈值 = %d，必须是 120（脚本照它印文案）", c.UnlockTimeoutMinutes)
	}

	// ── 车窗未关：停着开着窗 31 分钟在默认阈值下成立；改到 90 分钟后不成立。 ──
	parked := ContinuousFacts{OpenWindows: []string{"左前窗"}, Moving: contBoolPtr(false)}
	_, stWin := EvaluateContinuousAlerts(parked, ContinuousState{}, now, defaultThresholds())
	if c, _ := EvaluateContinuousAlerts(parked, stWin, now.Add(31*time.Minute), th); c.WindowOpenTimeout {
		t.Errorf("阈值改成 90 分钟后，31 分钟就报超时 ⇒ 判定没读配置")
	}
	if c, _ := EvaluateContinuousAlerts(parked, stWin, now.Add(90*time.Minute), th); !c.WindowOpenTimeout {
		t.Errorf("阈值 90 分钟，到 90 分钟却不报超时 ⇒ 判定没读配置")
	} else if c.WindowTimeoutMinutes != 90 {
		t.Errorf("结论里的阈值 = %d，必须是 90", c.WindowTimeoutMinutes)
	}
}
