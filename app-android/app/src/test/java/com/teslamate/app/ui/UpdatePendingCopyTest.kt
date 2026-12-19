package com.teslamate.app.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 阶段⑦-A：软件更新待装提示的纯文案回归测试。
 */
class UpdatePendingCopyTest {

    @Test
    fun `没有待装结论或缺版本号都不显示`() {
        assertNull(updatePendingHeadline(false, "2026.44.30.1"))
        assertNull(updatePendingHeadline(true, ""))
        assertNull(updatePendingHeadline(true, "   "))
    }

    @Test
    fun `有待装结论时给出具体版本号`() {
        assertEquals("软件更新 2026.44.30.1 待安装", updatePendingHeadline(true, " 2026.44.30.1 "))
        assertTrue(noteVisualWidth(updatePendingHeadline(true, "2026.44.30.1")!!) <= 44)
    }

    @Test
    fun `说明写清当前与待装版本及安装入口`() {
        val note = updatePendingNote("2026.44.25", "2026.44.30.1")
        assertTrue(note.contains("当前 2026.44.25"))
        assertTrue(note.contains("待安装 2026.44.30.1"))
        assertTrue(note.contains("车机屏幕或 Tesla App"))
        assertFalse(note.contains("?"))
    }

    @Test
    fun `当前版本未知或相同就不重复提`() {
        val a = updatePendingNote("", "2026.44.30.1")
        val b = updatePendingNote("2026.44.30.1", "2026.44.30.1")
        assertEquals(a, b)
        assertFalse(a.contains("当前 "))
    }

    @Test
    fun `说明每行与整段都在既有 ⓘ 宽度上限内`() {
        val note = updatePendingNote("2026.44.25", "2026.44.30.1")
        note.split('\n').forEach { line ->
            assertTrue("一行超宽：" + line, noteVisualWidth(line) <= NOTE_LINE_LIMIT)
        }
        assertTrue(noteVisualWidth(note) <= NOTE_WIDTH_LIMIT)
    }
}
