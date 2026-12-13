package com.teslamate.app.ui

import com.teslamate.app.ThresholdItem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * ⚠️ **v0.241.0（ADR #155）：告警阈值的编辑逻辑**。
 *
 * ## 盯住三件事
 *
 * ① **客户端不预判阈值**：越界不越界、组合不组合 ⇒ **只有服务端知道**（ADR #38 / #150）
 *    ⇒ App 原样提交、原样显示服务端给的原因。
 * ② **一次批量提交**：成对的改动（下限 ＋ 上限）现在**一次交出**，
 *    由服务端一次判定、一次落库 ⇒ App 不需要知道哪两项是一对（也就不必重试）。
 * ③ **载荷是原样的**：不排序、不分组、不夹到 min/max 之间。
 */
class ThresholdEditTest {

    /** 数字显示：去掉多余的 0、也不出现科学计数法。 */
    @Test
    fun `数字显示去掉多余的零`() {
        assertEquals("2.5", formatThresholdNumber(2.5))
        assertEquals("6", formatThresholdNumber(6.0))
        assertEquals("0.05", formatThresholdNumber(0.05))
        assertEquals("0.2", formatThresholdNumber(0.2))
        assertEquals("0", formatThresholdNumber(0.0))
    }

    /** 范围 / 默认值 / 当前生效值：全部按服务端给的字段显示。 */
    @Test
    fun `范围与默认值按服务端给的显示`() {
        val item = ThresholdItem(
            key = "tpms_min_bar",
            label = "胎压正常下限",
            unit = "bar",
            value = 2.8,
            default = 2.5,
            min = 1.0,
            max = 3.5,
        )
        assertEquals("范围 1~3.5 bar", thresholdRangeText(item))
        assertEquals("默认 2.5 bar", thresholdDefaultText(item))
        assertEquals("当前生效 2.8 bar", thresholdEffectiveText(item))
    }

    /** 没改过的项不提交（省一次没必要的写入）。 */
    @Test
    fun `没改过的项不提交`() {
        val item = ThresholdItem(key = "k", value = 2.5, default = 2.5, min = 1.0, max = 3.5)
        val plan = planThresholdEdits(listOf(item), mapOf("k" to "2.5"))
        assertTrue(plan.edits.isEmpty())
        assertTrue(plan.invalid.isEmpty())
    }

    /** 改过的项会提交。 */
    @Test
    fun `改过的项会提交`() {
        val item = ThresholdItem(key = "k", value = 2.5, default = 2.5, min = 1.0, max = 3.5)
        val plan = planThresholdEdits(listOf(item), mapOf("k" to "2.8"))
        assertEquals(1, plan.edits.size)
        assertEquals(2.8, plan.edits[0].value, 1e-9)
    }

    /**
     * ⚠️ **客户端不拿服务端的上下限拦用户** —— 越界不越界**只有服务端知道**
     * ⇒ 超范围的草稿**照提交**（服务端会 400 并说明原因）。
     */
    @Test
    fun `客户端不拿服务端给的上下限拦用户`() {
        val item = ThresholdItem(key = "k", value = 2.5, default = 2.5, min = 1.0, max = 3.5)
        val plan = planThresholdEdits(listOf(item), mapOf("k" to "9.9"))
        assertEquals("超范围的草稿也要提交给服务端判定", 1, plan.edits.size)
        assertEquals(9.9, plan.edits[0].value, 1e-9)
        assertTrue("不该有本地格式问题", plan.invalid.isEmpty())
    }

    /** 填的不是数字 ⇒ 不提交（服务端也收不了），但要报出来。 */
    @Test
    fun `填的不是数字不会被提交给服务端`() {
        val item = ThresholdItem(
            key = "k",
            label = "胎压正常下限",
            value = 2.5,
            default = 2.5,
            min = 1.0,
            max = 3.5,
        )
        val plan = planThresholdEdits(listOf(item), mapOf("k" to "两点五"))
        assertTrue("没提交", plan.edits.isEmpty())
        assertEquals(1, plan.invalid.size)
        assertFalse("这是输入格式问题、不是服务端拒绝", plan.invalid[0].fromServer)
    }

    /** 清空一项 ⇒ 报出来（不是「悄悄当成没改」）。 */
    @Test
    fun `清空一项会被报出来`() {
        val item = ThresholdItem(key = "k", label = "胎压正常下限", value = 2.5, default = 2.5)
        val plan = planThresholdEdits(listOf(item), mapOf("k" to "  "))
        assertTrue(plan.edits.isEmpty())
        assertEquals(1, plan.invalid.size)
    }

    /**
     * ⚠️ **成对的改动一次交出**：下限 2.5→3.5、上限 3.3→4.0。
     * 这两个值单独看都合法，合起来才成立 ⇒ 必须**同一个载荷**送到服务端
     * （服务端一次判定、一次落库 · ADR #155）⇒ 载荷里就是两项，不分轮。
     */
    @Test
    fun `成对改动进同一个批量载荷`() {
        val items = listOf(
            ThresholdItem(key = "tpms_min_bar", label = "胎压正常下限", value = 2.5, default = 2.5, min = 1.0, max = 3.5),
            ThresholdItem(key = "tpms_max_bar", label = "胎压正常上限", value = 3.3, default = 3.3, min = 1.5, max = 5.0),
        )
        val plan = planThresholdEdits(
            items,
            mapOf("tpms_min_bar" to "3.5", "tpms_max_bar" to "4"),
        )
        assertEquals(2, plan.edits.size)
        val batch = thresholdBatch(plan.edits)
        assertEquals("一次载荷就带两项（不分轮）", 2, batch.size)
        assertEquals(3.5, batch.getValue("tpms_min_bar"), 1e-9)
        assertEquals(4.0, batch.getValue("tpms_max_bar"), 1e-9)
    }

    /** 载荷里的值**原样**（越界就带着越界值去，让服务端拒收并点名）。 */
    @Test
    fun `批量载荷原样带越界值`() {
        val batch = thresholdBatch(listOf(ThresholdEdit("tpms_min_bar", "胎压正常下限", 9.9)))
        assertEquals(9.9, batch.getValue("tpms_min_bar"), 1e-9)
    }
}