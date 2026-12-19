package com.teslamate.app.ui

import com.teslamate.app.VehicleCommand

/**
 * 车控「常用动作」的排序/置顶（纯逻辑，可单测）。
 *
 * ## 边界（安全底线不动）
 * - `door_lock` / `door_unlock` 固定在顶部锁车主块（状态驱动的唯一主按钮）；
 * - `risk == "high"` 的高危动作固定在「高危动作」区 ⇒ **不参与置顶**；
 * - 确认逻辑、风险分级、参数校验全部来自服务端（`commandNeedsConfirm` /
 *   `cmd.risk` 不在这里改一个字）。
 *
 * 本地偏好只保存一组动作 id（按用户排列的顺序），未知/已下线的 id 在读取时自动丢弃。
 */

/** 这个动作能不能进「常用」区。 */
internal fun isPinnable(cmd: VehicleCommand): Boolean =
    cmd.risk != "high" && cmd.action != "door_lock" && cmd.action != "door_unlock"

/** 丢掉未知 id、不可置顶的动作与重复项，保持原顺序。 */
internal fun sanitizePinnedActions(
    pinned: List<String>,
    actions: List<VehicleCommand>,
): List<String> {
    val allowed = actions.filter(::isPinnable).map { it.action }.toSet()
    val out = mutableListOf<String>()
    for (a in pinned) {
        if (a in allowed && a !in out) out += a
    }
    return out
}

/** 按用户保存的顺序取置顶动作（未知 id 忽略）。 */
internal fun pinnedCommandsInOrder(
    actions: List<VehicleCommand>,
    pinned: List<String>,
): List<VehicleCommand> {
    val byAction = actions.associateBy { it.action }
    return sanitizePinnedActions(pinned, actions).mapNotNull { byAction[it] }
}

/** 切换一个动作的置顶状态：未置顶 ⇒ 追加到末尾；已置顶 ⇒ 取消。 */
internal fun togglePinnedAction(
    actions: List<VehicleCommand>,
    pinned: List<String>,
    action: String,
): List<String> {
    val current = sanitizePinnedActions(pinned, actions)
    val cmd = actions.firstOrNull { it.action == action }
    if (cmd == null || !isPinnable(cmd)) return current
    return if (action in current) current.filterNot { it == action } else current + action
}

/** 置顶列表内上移/下移（delta = -1 / +1）；越界时保持不变。 */
internal fun movePinnedAction(
    pinned: List<String>,
    action: String,
    delta: Int,
): List<String> {
    val i = pinned.indexOf(action)
    if (i < 0 || delta == 0) return pinned
    val j = (i + delta).coerceIn(0, pinned.lastIndex)
    if (j == i) return pinned
    val out = pinned.toMutableList()
    val moved = out.removeAt(i)
    out.add(j, moved)
    return out
}

/** 「常用动作」编辑弹窗的列表顺序：已置顶按用户顺序在前，未置顶按服务端目录顺序在后。 */
internal fun editorCommandOrder(
    actions: List<VehicleCommand>,
    pinned: List<String>,
): List<VehicleCommand> {
    val allowed = actions.filter(::isPinnable)
    val valid = sanitizePinnedActions(pinned, actions)
    val byAction = allowed.associateBy { it.action }
    val pinnedCmds = valid.mapNotNull { byAction[it] }
    return pinnedCmds + allowed.filter { it.action !in valid }
}
