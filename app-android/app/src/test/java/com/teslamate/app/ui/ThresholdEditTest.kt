package com.teslamate.app.ui

import com.teslamate.app.ThresholdItem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * ⚠️ **v0.237.0（阶段④第 2 轮 · ADR #152）：告警阈值的编辑逻辑**。
 *
 * ## 盯住三件事
 *
 * ① **客户端不预判阈值**：越界不越界、组合不组合 ⇒ **只有服务端知道**（ADR #38 / #150）
 *    ⇒ App 原样提交、原样显示服务端给的原因。
 * ② **成对的改动要能写进去**：服务端的组合规则（例：下限 < 上限）**只在服务端一处**
 *    ⇒ App 不知道「哪些键是一对」⇒ 用「先写别的、再回来重试」这种**与规则无关**的办法。
 * ③ **失败原因逐字来自服务端**：不改写、不自己另写一套说法。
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
     * ⚠️ **成对的改动要能写进去**：
     * 下限 2.5→3.5、上限 3.3→4.0 ⇒ 先写下限会被拒（3.5 ≥ 3.3），
     * 但**先写上限**之后，下限就能写进去 ⇒ 「先写别的、再回来重试」成立。
     */
    @Test
    fun `成对改动先写别的再重试就都能写进去`() {
        val server = FakeServer()
        val edits = listOf(
            ThresholdEdit("lower", "胎压正常下限", 3.5),
            ThresholdEdit("upper", "胎压正常上限", 4.0),
        )
        val result = applyThresholdEdits(edits) { server.write(it) }
        assertTrue("两笔都该写进去", result.allApplied)
        assertEquals(3.5, server.lower, 1e-9)
        assertEquals(4.0, server.upper, 1e-9)
        assertEquals(
            "下限第一轮被拒、第二轮成功",
            listOf("lower=3.5", "upper=4.0", "lower=3.5"),
            server.attempts,
        )
    }

    /** 写不进去 ⇒ 原因与服务端给的**逐字**一致。 */
    @Test
    fun `写不进去时原因与服务端给的逐字一致`() {
        val server = FakeServer()
        val result = applyThresholdEdits(listOf(ThresholdEdit("lower", "胎压正常下限", 9.9))) { server.write(it) }
        assertFalse(result.allApplied)
        assertEquals(1, result.failures.size)
        assertEquals("胎压正常下限 9.9 必须小于上限 3.3", result.failures[0].reason)
        assertTrue("是服务端拒绝的", result.failures[0].fromServer)
    }

    /** 写不进去且**没有别的改动能落地** ⇒ 不做无谓的重试（只试一轮）。 */
    @Test
    fun `写不进去又没有别的改动能落地时不重试`() {
        var calls = 0
        val result = applyThresholdEdits(listOf(ThresholdEdit("k", "x", 1.0))) {
            calls++
            ThresholdAttempt(applied = false, reason = "服务端拒绝")
        }
        assertEquals("只试一轮（没有进展就不重试）", 1, calls)
        assertEquals(1, result.failures.size)
        assertEquals("服务端拒绝", result.failures[0].reason)
    }

    /**
     * 一个**假的服务端**：记住当前上下限，组合不成立就拒绝（理由**逐字**）。
     *
     * ⚠️ 它的行为刻意与服务端 `api/thresholds.go` 的 `validateThresholdSet` 同型
     * ⇒ 单测能证明「换顺序再试」这条路走得通。
     */
    private class FakeServer(var lower: Double = 2.5, var upper: Double = 3.3) {
        val attempts = mutableListOf<String>()

        fun write(edit: ThresholdEdit): ThresholdAttempt {
            attempts += edit.key + "=" + edit.value
            return when (edit.key) {
                "lower" -> if (edit.value >= upper) {
                    ThresholdAttempt(
                        applied = false,
                        reason = "胎压正常下限 " + edit.value + " 必须小于上限 " + upper,
                    )
                } else {
                    lower = edit.value
                    ThresholdAttempt(applied = true)
                }
                "upper" -> if (edit.value <= lower) {
                    ThresholdAttempt(
                        applied = false,
                        reason = "胎压正常上限 " + edit.value + " 必须大于下限 " + lower,
                    )
                } else {
                    upper = edit.value
                    ThresholdAttempt(applied = true)
                }
                else -> ThresholdAttempt(applied = true)
            }
        }
    }
}
