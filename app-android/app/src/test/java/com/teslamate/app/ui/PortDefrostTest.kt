package com.teslamate.app.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 车控页「充电口盖与除霜」卡片：陈旧读数必须标「上次已知：…」，不许当现状。
 * 文案本身全由服务端给（ADR #41），客户端只负责这层陈旧标记。
 */
class PortDefrostTest {

    @Test
    fun freshValueStaysAsIs() {
        assertEquals("充电口盖已关闭", portDefrostValue("充电口盖已关闭", false))
        assertEquals("前后除霜都已开启", portDefrostValue("前后除霜都已开启", false))
    }

    @Test
    fun staleValueIsPrefixedAsLastKnown() {
        assertEquals("上次已知：最大除霜", portDefrostValue("最大除霜", true))
    }

    @Test
    fun blankValueGetsNoDanglingPrefix() {
        assertEquals("", portDefrostValue("", true))
    }
}
