package com.teslamate.app.ui

import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Duration
import java.time.Instant

/**
 * ⚠️ **v0.171.0**：车况页那条灰横幅不许再出现**自相矛盾**的话。
 *
 * 屏幕上真的出现过「—— 上面显示的是**刚刚**读到的**旧值**。」
 * ⇒ 既「刚刚」又「旧」⇒ 根因是**判断与措辞用了两个不同的时钟**：
 *   判断看 @BT@locked_at@BT@（这个值的采集时间），措辞印 @BT@fleet_last_ok@BT@（另一次成功获取的时间）。
 *
 * ⇒ 现在判断与措辞**同源** ⇒ 这条不变量在结构上就成立。
 *
 * ⚠️ **v0.232.0（阶段②减法）**：横幅拆成「表层一行 ＋ ⓘ 详情」⇒ 新增两条不变量：
 *   ④ 表层那一行**不许长**（否则「折成一行」只是纸上的说法）；
 *   ⑤ 运维状态（授权过期 / 云端不可达）**不许被藏进详情** ⇒ 它必须在表层说清。
 */
class FleetNoticeTest {

    private val now: Instant = Instant.parse("2026-11-18T02:00:00Z")

    private fun ago(minutes: Long): Instant = now.minus(Duration.ofMinutes(minutes))

    /** 表层那一行 ＋ 详情（用来断言「整体说过什么」）。 */
    private fun all(n: FleetNotice): String = n.headline + " " + (n.detail ?: "")

    /**
     * ⚠️ **形态无关**的不变量：横幅里**永远不出现**「刚刚」和「旧值」同句。
     *
     * ⇒ 不是「不许出现某个词」，而是「两个互斥的说法不许同时出现」
     * ⇒ 换个措辞照样被抓住。
     */
    @Test
    fun `横幅里不许同时出现刚刚和旧值`() {
        // 值很旧（判断说「旧」），但服务端刚成功拉过一次（措辞会说「刚刚」）
        val n = fleetNotice(
            locked = true,
            lockedAt = ago(30),
            fleetError = "",
            fleetLastOk = now,
            fleetState = "ok",
            now = now,
        )
        assertNotNull("这个组合应该有横幅", n)
        val t = all(n!!)
        // 值确实旧（30 分钟）⇒ 「旧值」是**该说的**；
        // 不许的是「刚刚」与它**同句**（⇒ 两句话不许互相打架）。
        assertTrue("该说「旧值」：" + t, t.contains("旧值"))
        assertFalse("既「刚刚」又「旧值」：" + t, t.contains("刚刚"))
    }

    @Test
    fun `值新鲜时不提旧`() {
        val n = fleetNotice(
            locked = true,
            lockedAt = ago(1),
            fleetError = "",
            fleetLastOk = ago(1),
            fleetState = "ok",
            now = now,
        )
        assertTrue("新鲜时不该有横幅：" + n, n == null)
    }

    @Test
    fun `值旧时说的是它自己的采集时间`() {
        val n = fleetNotice(
            locked = true,
            lockedAt = ago(30),
            fleetError = "",
            fleetLastOk = now,
            fleetState = "ok",
            now = now,
        )
        assertNotNull(n)
        val t = all(n!!)
        assertTrue("该说「30 分钟前」：" + t, t.contains("30 分钟前"))
        assertTrue("该说「旧值」：" + t, t.contains("旧值"))
        assertTrue("要有指代锚点（说清是顶部那行的锁车状态）：" + t, t.contains("顶部那行的锁车状态"))
    }

    @Test
    fun `采集时间读不到就整句不说`() {
        val n = fleetNotice(
            locked = true,
            lockedAt = null,
            fleetError = "",
            fleetLastOk = now,
            fleetState = "ok",
            now = now,
        )
        assertTrue("不知道采集时间就不该说「旧值」：" + n, n == null)
    }

    @Test
    fun `没读到锁车状态时说清楚是哪种情况`() {
        val disabled = fleetNotice(null, null, "", null, "disabled", now)
        assertNotNull(disabled)
        assertTrue(
            "要说是「没连实时状态源」：" + all(disabled!!),
            all(disabled).contains("没连实时状态源"),
        )

        val asleep = fleetNotice(null, null, "", null, "asleep", now)
        assertNotNull(asleep)
        assertTrue(
            "要说是「等它醒来」：" + all(asleep!!),
            all(asleep).contains("实时胎压要等它醒来"),
        )

        val other = fleetNotice(null, null, "", null, "whatever", now)
        assertNotNull(other)
        assertTrue(
            "要说是「没读到」：" + all(other!!),
            all(other).contains("没读到车机的锁车状态"),
        )
    }

    @Test
    fun `没读到锁车状态时才说最后一次成功获取`() {
        val unknown = fleetNotice(null, null, "", ago(3), "whatever", now)
        assertNotNull(unknown)
        assertTrue(
            "要说最后一次成功获取：" + all(unknown!!),
            all(unknown).contains("最后一次成功获取：3 分钟前"),
        )

        val known = fleetNotice(true, ago(30), "", ago(3), "ok", now)
        assertNotNull(known)
        assertFalse(
            "读到锁车状态时不该说「最后一次成功获取」：" + all(known!!),
            all(known).contains("最后一次成功获取"),
        )
    }

    /**
     * ⚠️ **v0.232.0**：表层**只有一行**。
     *
     * 新增的不变量：表层那一行**不许长** ⇒ 否则「折成一行」只是纸上的说法。
     * 判据用**字符数**（≤ 16 个全角字）⇒ 一行放得下（横幅内宽 ≈ 296dp，
     * 13sp 全角字 ≈ 13dp ⇒ 16 字 ≈ 208dp ⇒ 放得下）。
     */
    @Test
    fun `表层只有一行`() {
        val n = fleetNotice(true, ago(30), "", now, "ok", now)
        assertNotNull(n)
        val len = n!!.headline.length
        assertTrue("表层一行太长（" + len + " 字）：" + n.headline, len <= 16)
    }

    /**
     * ⚠️ **v0.232.0**：**运维告警不许被藏进详情**。
     *
     * 「授权过期」与「云端不可达」是服务端判好的运维状态 ⇒ 它必须在**表层那一行**说清；
     * 只放进详情的话，折叠区不点开就看不见 ⇒ 那条告警等于消失（ADR #146 不许）。
     */
    @Test
    fun `授权过期必须在表层说清`() {
        val err = "Tesla 授权已过期，需要在服务器上重新授权（scripts/tesla-authorize.ps1）"
        val n = fleetNotice(null, null, err, null, "unauthorized", now)
        assertNotNull("授权过期必须有横幅：" + n, n)
        assertTrue("表层要说「授权已过期」：" + n!!.headline, n.headline.contains("授权已过期"))
        assertTrue("服务端的原文要在详情里：" + n.detail, (n.detail ?: "").contains("tesla-authorize.ps1"))
    }

    @Test
    fun `云端不可达也必须在表层说清`() {
        val n = fleetNotice(null, null, "", null, "unreachable", now)
        assertNotNull(n)
        assertTrue("表层要说「连不上」：" + n!!.headline, n.headline.contains("连不上"))
    }
}
