package com.teslamate.app.ui

/**
 * 「软件更新待安装」提示的纯文案逻辑（可单测）。
 *
 * 服务端只在「当前版本与待装版本都拿到且不相等」时把 `update_pending` 置真
 * （见 `api/telemetry_update.go`）⇒ 客户端只透传结论：
 * - `pending=false` 或拿不到待装版本 ⇒ **整条不显示**（宁可不显示，也不说半句）；
 * - 安装要车主在车机屏幕或 Tesla App 里安排，本 App 不假装能远程触发（⑦-B 再评估）。
 */
internal fun updatePendingHeadline(pending: Boolean, pendingVersion: String): String? {
    val version = pendingVersion.trim()
    if (!pending || version.isEmpty()) return null
    return "软件更新 " + version + " 待安装"
}

/** 展开 ⓘ 后的说明；一行一个事实，行宽受 NOTE_LINE_LIMIT 约束。 */
internal fun updatePendingNote(currentVersion: String, pendingVersion: String): String {
    val current = currentVersion.trim()
    val pending = pendingVersion.trim()
    val install = "安装需在车机屏幕或 Tesla App 里安排；本 App 暂不能触发。"
    return if (current.isNotEmpty() && current != pending) {
        "当前 " + current + "，待安装 " + pending + "。\n" + install
    } else {
        install
    }
}
