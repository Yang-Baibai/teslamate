package com.teslamate.app.ui

import com.teslamate.app.AppSettings
import com.teslamate.app.VehicleCommand
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 阶段⑦-A：车控「常用动作」排序/置顶的纯逻辑回归测试。
 *
 * 钉住：只改展示顺序；高危与锁车主块不参与置顶；未知/重复 id 自动丢弃。
 */
class PinnedCommandsTest {

    private fun cmd(action: String, risk: String = "medium", label: String = action) =
        VehicleCommand(action = action, description = label, label = label, risk = risk)

    private val catalog = listOf(
        cmd("set_climate_on", "medium", "开启空调"),
        cmd("charge_start", "medium", "开始充电"),
        cmd("honk_horn", "low", "鸣笛"),
        cmd("actuate_trunk", "high", "打开尾门"),
        cmd("door_lock", "medium", "锁车"),
        cmd("door_unlock", "high", "解锁车门"),
    )

    @Test
    fun `高危与锁车主块不可置顶`() {
        assertTrue(isPinnable(cmd("charge_start")))
        assertTrue(isPinnable(cmd("honk_horn", "low")))
        assertFalse(isPinnable(cmd("actuate_trunk", "high")))
        assertFalse(isPinnable(cmd("door_lock")))
        assertFalse(isPinnable(cmd("door_unlock", "high")))
    }

    @Test
    fun `清洗未知 高危 锁车与重复项并保持顺序`() {
        val raw = listOf(
            "charge_start", "unknown", "actuate_trunk", "charge_start",
            "door_lock", "honk_horn",
        )
        assertEquals(listOf("charge_start", "honk_horn"), sanitizePinnedActions(raw, catalog))
    }

    @Test
    fun `置顶动作按用户保存顺序输出`() {
        val list = pinnedCommandsInOrder(catalog, listOf("honk_horn", "charge_start"))
        assertEquals(listOf("honk_horn", "charge_start"), list.map { it.action })
    }

    @Test
    fun `切换置顶追加到末尾并可从末尾取消`() {
        var pinned = togglePinnedAction(catalog, emptyList(), "charge_start")
        assertEquals(listOf("charge_start"), pinned)
        pinned = togglePinnedAction(catalog, pinned, "honk_horn")
        assertEquals(listOf("charge_start", "honk_horn"), pinned)
        pinned = togglePinnedAction(catalog, pinned, "charge_start")
        assertEquals(listOf("honk_horn"), pinned)
    }

    @Test
    fun `不可置顶动作不进入列表`() {
        val pinned = togglePinnedAction(catalog, listOf("honk_horn"), "actuate_trunk")
        assertEquals(listOf("honk_horn"), pinned)
        assertEquals(listOf("honk_horn"), togglePinnedAction(catalog, pinned, "door_lock"))
    }

    @Test
    fun `上移下移在边界处不动`() {
        val base = listOf("charge_start", "honk_horn", "set_climate_on")
        assertEquals(listOf("honk_horn", "charge_start", "set_climate_on"), movePinnedAction(base, "charge_start", 1))
        assertEquals(listOf("honk_horn", "charge_start", "set_climate_on"), movePinnedAction(base, "honk_horn", -1))
        assertEquals(listOf("charge_start", "set_climate_on", "honk_horn"), movePinnedAction(base, "honk_horn", 1))
        assertEquals(base, movePinnedAction(base, "charge_start", -1))
        assertEquals(base, movePinnedAction(base, "set_climate_on", 1))
        assertEquals(base, movePinnedAction(base, "unknown", 1))
    }

    @Test
    fun `编辑弹窗已置顶在前 未置顶按目录顺序在后`() {
        val ordered = editorCommandOrder(catalog, listOf("honk_horn", "charge_start"))
        assertEquals(
            listOf("honk_horn", "charge_start", "set_climate_on"),
            ordered.map { it.action },
        )
    }

    @Test
    fun `按车读取常用偏好 默认空`() {
        assertTrue(AppSettings().pinnedCommandsFor(1).isEmpty())
        val s = AppSettings(
            pinnedCommands = mapOf(
                1 to listOf("honk_horn", "charge_start"),
                2 to listOf("set_climate_on"),
            ),
        )
        assertEquals(listOf("honk_horn", "charge_start"), s.pinnedCommandsFor(1))
        assertEquals(listOf("set_climate_on"), s.pinnedCommandsFor(2))
        assertTrue(s.pinnedCommandsFor(3).isEmpty())
    }
}
