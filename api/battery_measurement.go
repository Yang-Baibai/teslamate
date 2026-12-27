package main

// ---------- 电池健康度的「时间诚实性」 ----------
//
// ## 为什么要这个文件
//
// 「现在还能装 65.3 度」「当前 83.3%」这两个说法，都**没有说是哪一次充电测的**。
//
// 而它们的来源是明确的：sqlBattery 取**所有充到 90% 以上**的充电会话，
// 最后一个有容量的点就是「现在还能装」那个数（见 computeBatteryHealth）。
//
// ⇒ 那个数其实是**上一次充电**的折算满电容量，不是「此刻」的读数。
// ⇒ 车停着不动、用户两个月没充电时，「现在还能装」就是把**旧值当现在讲**
//    （项目红线第 2 条：宁可说「不知道」，不可编）。
//
// ## 分工（ADR #38 / #41）
//
//   · **服务端**算「这个数有多旧」并**生成中文口径**（本文件）；
//   · App / Hermes / 简报**只读**那一句，不自己算日期、不自己拼措辞。
//
// ⚠️ 阈值只在这里出现一次（客户端不许抄 —— Hermes 闸门 14 机器核对）。

import (
	"fmt"
	"time"
)

const (
	// batteryMeasurementFreshDays 「新鲜期」：测出来多少天之内还算「刚测的」。
	//
	// ⚠️ 取 7 天：本机实测满充间隔在 2~7 天之间（2026-10-22 / 10-24 / 10-31 三次），
	// 7 天之内说明用户在正常用车 ⇒ 这个数确实代表「车现在的状态」。
	batteryMeasurementFreshDays = 7

	// batteryMeasurementRefreshDays 超过这个天数，口径里**建议**再充一次刷新。
	//
	// ⚠️ 为什么 30 天：一个月不充电 ⇒ 那个数几乎肯定已经不代表现在的状态，
	// ⚠️ 2026-12-28 就地订正：原来这里要求「明说满充一次可刷新」，与
	// 「不引导刻意满充」的采纳裁决冲突（docs/38）⇒ 现在只标「数据偏旧」，
	// 不再给任何满充引导；本常量保留但不再进入任何文案。
	batteryMeasurementRefreshDays = 30
)

// batteryLocation 服务端时区（默认 Asia/Shanghai）。
//
// ⚠️ **为什么不用 time.Local**：容器里 time.Local 是 UTC
// （alpine 没有 /etc/localtime）⇒ 「几天前」会按 UTC 日历算，
// 与用户看到的日期差一天（v0.98.0 的 8 小时同款坑）。
func batteryLocation() *time.Location {
	// ⚠️ **v0.127.0**：时区只有一个事实源（[serverLocation]）——
	// 电池口径与里程表口径都用它 ⇒ 两处的日期不会差一天。
	return serverLocation()
}

// calendarDaysBetween 两个时刻在给定时区里的**日历日差**（纯函数，可单测）。
//
// ⚠️ 两个日期都归零到同一天再相减 ⇒ 结果是整数天，
// 且与用户在心里数的「10-31 到 11-04 = 4 天」一致。
func calendarDaysBetween(from, to time.Time, loc *time.Location) int {
	f := from.In(loc)
	t := to.In(loc)
	fd := time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, loc)
	td := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	return int(td.Sub(fd).Hours() / 24)
}

// batteryMeasurement 算「这个数是什么时候测的」（纯函数，可单测）。
//
// 参数：
//   - at：那一次充电的结束时刻（nil = 没有测量点 ⇒ 不知道，不编）
//   - now：当前时刻
//
// ⚠️ **返回 nil 时调用方必须当成「不知道」** —— 不是「正常」，
// 更不能当成「新鲜」（那是把缺数据当好消息，v0.9.2 踩过同款坑）。
func batteryMeasurement(at *time.Time, now time.Time, loc *time.Location) *BatteryMeasurement {
	if at == nil {
		return nil
	}
	if loc == nil {
		loc = batteryLocation()
	}
	m := &BatteryMeasurement{At: at}

	// ⚠️ 用**日历日差**，不用「经过时长 ÷ 24」。
	//
	// 为什么：后者会出现「昨天 23:50 充的、今天 00:10 看到」被说成「今天」——
	// 而日历上那是**昨天**。⇒ 文案里的「10-31」与「几天前」会互相打架。
	// ⚠️ 日历日差也**更保守**（说得更旧）⇒ 合「宁可说旧，不可说新」。
	age := calendarDaysBetween(*at, now, loc)
	// ⚠️ 负数（时钟回拨 / 数据来自未来）⇒ 当作 0 天，不说「负 1 天」。
	if age < 0 {
		age = 0
	}
	m.AgeDays = &age

	// ⚠️ 跨年时写完整日期 —— 只写「10-31」会让人以为是**今年**的 10-31。
	// ⚠️ 年份/日期都按**服务端时区**看（at 存的是 UTC 时刻）。
	day := at.In(loc).Format("01-02")
	if at.In(loc).Year() != now.In(loc).Year() {
		day = at.In(loc).Format("2006-01-02")
	}

	switch {
	case age == 0:
		m.Note = "基于今天那次充电实测"
	case age <= batteryMeasurementFreshDays:
		m.Note = fmt.Sprintf("基于 %s 那次充电实测（%d 天前）", day, age)
	default:
		// ⚠️ 2026-12-28（docs/38）：不再写「满充一次可刷新」——
		// 口径采纳裁决是「不引导刻意满充」⇒ 只陈述数据日期与偏旧事实。
		m.Note = fmt.Sprintf("基于 %s 那次充电实测（%d 天前）· 数据偏旧", day, age)
	}
	m.Stale = age > batteryMeasurementFreshDays

	// ⚠️ 短版给简报正文与 App 的副标题行 —— 长版太长，那两处放不下。
	//    短版**只保留事实**（哪天测的 + 偏不偏旧），不含建议。
	m.NoteShort = day + " 实测"
	if m.Stale {
		m.NoteShort += " · 数据偏旧"
	}
	return m
}
