package main

import "time"

// ⚠️ **v0.218.0**：「车现在真的在行驶吗」—— 判定**只此一份**。
//
// ## 为什么不能只看「有没有没闭合的行程」
//
// 旧判据是「DB 里存在 end_date IS NULL 的行程 ⇒ 车在行驶」。
// 它**假设**了「没闭合 = 还在开」—— 而 TeslaMate 偶尔会留下一条**永远不闭合**的行程
// （车或采集器当天重启 / 断网，结束那一笔没写进去）。
//
// ⚠️ 本项目有**同型的实测**（v0.208.0）：charging_processes 里躺着 **5 条**未闭合会话
// （全是 2026-11-17 那天）⇒ 旧判据从那天起**一直**说「正在充电」
// ⇒ App 显示「正在充电」、飞书的「充电完成」提醒 13 天没响过。
//
// ⚠️ **行程残留的后果更隐蔽**：它不会把界面染绿，但会让「**停着才提醒**」那条判据
// **永久失效**（车其实停着，服务端却一直说「在行驶」）
// ⇒ 「车窗未关超过 30 分钟」会**静默地再也不响**（提醒消失，没有任何报错）。
//
// ## 判据：物理不变量
//
// **一次行驶没结束，就不会有下一次行驶开始。**
//
// ⇒ 只有「库里**最新**那一趟」且「它还没闭合」才算真在行驶；
// ⇒ 任何比最新那趟更早的未闭合行程 ⇒ 是**残留**（漏闭合），**不算**。
//
// ⚠️ 这条规则**只此一份**（与充电那条同型、同理，见 api/charge_active.go）：
// /status 的 active_drive 与推送脚本的「停着才提醒」判据都用它 ⇒ 不可能再分叉。
type DriveActiveFacts struct {
	// UnclosedStart 库里那条「没闭合」行程的开始时刻（nil = 没有未闭合行程）。
	UnclosedStart *time.Time
	// LatestStart 库里最新那一趟行程的开始时刻（nil = 一趟行程都没有）。
	LatestStart *time.Time
}

// IsDriveActive 判定「车现在真的在行驶」。
func IsDriveActive(f DriveActiveFacts) bool {
	// 没有未闭合的行程 ⇒ 显然没在开。
	if f.UnclosedStart == nil {
		return false
	}
	// 一趟行程都没有 ⇒ 那条「未闭合」就是唯一一趟 ⇒ 它就是最新。
	if f.LatestStart == nil {
		return true
	}
	// 比最新那趟更早 ⇒ 它是**残留**（漏闭合）⇒ 不算在开。
	return !f.UnclosedStart.Before(*f.LatestStart)
}
