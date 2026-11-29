package main

import "time"

// ⚠️ **v0.208.0**：「车现在真的在充电吗」—— 判定**只此一份**。
//
// ## 为什么不能只看「有没有没闭合的充电会话」
//
// 旧判据是「DB 里存在 end_date IS NULL 的会话 ⇒ 正在充电」。
// 它**假设**了「没闭合 = 还在充」—— 而 TeslaMate 偶尔会留下一条**永远不闭合**的会话
// （车或采集器当天重启 / 断网，结束那一笔没写进去）。
//
// ⚠️ **本机实测（2026-11-30 回读线上接口 + 查库）**：库里躺着 **5 条**没闭合的会话
// （id 92~96，全是 2026-11-17 那天），而 11-20 之后的每一场都正常闭合
// ⇒ 旧判据从 11-17 起**一直**说「正在充电」：
//
//	· App 车况页 4 处显示「正在充电」＋充电绿（StatusScreen 里 active_charge != null）；
//	· 飞书推送脚本也当它在充电 ⇒ **「充电完成」提醒 13 天没响过**；
//	· 而车端明明说「未插枪 · 上次 68%」⇒ **同一件事两个说法**。
//
// ## 判据：物理不变量
//
// **一场充电没结束，就不会有下一场开始。**
//
// ⇒ 只有「库里**最新**那场」且「它还没闭合」才算真在充；
// ⇒ 任何比最新那场更早的未闭合会话 ⇒ 是**残留**（漏闭合），**不算**。
//
// ⚠️ 这条规则**只此一份**（ADR #38）：/status 的 active_charge、charge_outcome、
// 以及「记当时充电上限」那条路都用它 ⇒ 不可能再分叉。
type ChargeActiveFacts struct {
	// UnclosedStart 库里那条「没闭合」会话的开始时刻（nil = 没有未闭合会话）。
	UnclosedStart *time.Time
	// LatestStart 库里最新一场会话的开始时刻（nil = 一场会话都没有）。
	LatestStart *time.Time
}

// IsChargeActive 判定「车现在真的在充电」。
func IsChargeActive(f ChargeActiveFacts) bool {
	// 没有未闭合的会话 ⇒ 显然没在充。
	if f.UnclosedStart == nil {
		return false
	}
	// 一场会话都没有 ⇒ 那条「未闭合」就是唯一一场 ⇒ 它就是最新。
	if f.LatestStart == nil {
		return true
	}
	// 比最新那场更早 ⇒ 它是**残留**（漏闭合）⇒ 不算在充。
	return !f.UnclosedStart.Before(*f.LatestStart)
}
