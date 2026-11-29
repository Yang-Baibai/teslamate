package com.teslamate.app.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * ⚠️ **v0.205.0**：锁车状态那一句（**车况页与车控页共用这一份**）。
 *
 * ## 为什么要有这个纯函数
 *
 * 实测（模拟器）：同一时刻，车况页顶部写「上次已知：已上锁」，
 * 车控页的主角块却写「锁车状态未知」⇒ **同一个事实，两个说法**。
 *
 * ⇒ 本文件钉住四件事：
 *   ① **没读到**（locked == null）⇒ 没有一句话可说（null）；
 *   ② **陈旧** ⇒ 说「上次已知：…」（不当现状）；
 *   ③ **当前** ⇒ 「已上锁」/「未上锁」；
 *   ④ 两页共用 ⇒ 措辞**只有一份**（客户端闸门 58 钉住那个字面只许出现在一个文件里）。
 */
class LockedPhraseTest {

    @Test
    fun notReadGivesNoPhrase() {
        assertNull(lockedPhrase(null, stale = false))
        assertNull(lockedPhrase(null, stale = true))
    }

    @Test
    fun currentStateIsPlain() {
        assertEquals("已上锁", lockedPhrase(true, stale = false))
        assertEquals("未上锁", lockedPhrase(false, stale = false))
    }

    @Test
    fun staleStateIsMarkedAsLastKnown() {
        assertEquals("上次已知：已上锁", lockedPhrase(true, stale = true))
        assertEquals("上次已知：未上锁", lockedPhrase(false, stale = true))
    }
}
