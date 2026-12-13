package com.teslamate.app.ui

import com.teslamate.app.ThresholdItem
import java.math.BigDecimal

/**
 * ⚠️ **v0.241.0（ADR #155）：告警阈值的编辑逻辑（纯函数 ⇒ JVM 单测钉得住）**。
 *
 * ## 这一层只做三件事
 *
 * ① 把**服务端给的元信息**变成界面上的字（格式化）；
 * ② 算出**哪些要提交**（草稿与服务端当前值不同才算）；
 * ③ 把要提交的改动摊成**一次批量请求的载荷**（见 [thresholdBatch]）。
 *
 * ## 为什么是「一次批量」而不是「逐项写」
 *
 * 服务端的阈值之间有**组合关系**（例：胎压下限必须小于上限）⇒ 逐项写时，
 * 先写的那一笔会落在「暂时不成立」的状态里被拒（v0.237.0 只能靠「换顺序再试」，
 * 两轮请求、而 App 并不知道哪两项是一对）。
 * v0.241.0 起服务端有**批量写入端点**（一次判定、一次落库 · ADR #155）
 * ⇒ App 把改动**一次交出**，成对改动不再需要重试。
 *
 * ## 明确**不做**的事（ADR #38 / #150 的老规矩）
 *
 * ⚠️ **不在客户端校验范围、不算告警**：阈值是不是越界、两个阈值组不组合 ⇒
 * **只有服务端知道** ⇒ App **原样提交、原样显示服务端给的原因**。
 * ⇒ 这一层里**没有任何一行**拿 [ThresholdItem.min] / [ThresholdItem.max]
 * 去比较用户填的值 —— 单测里有一条专门钉这件事。
 */

/** 一次待提交的阈值改动。 */
data class ThresholdEdit(
    val key: String,
    /** 服务端给的中文名（服务端拒收时**它自己**会点名，这里只用于本地格式报错）。 */
    val label: String,
    /** 用户填的新值（**原样**，不经客户端夹取）。 */
    val value: Double,
)

/** 一条没提交的改动。 */
data class ThresholdFailure(
    val key: String,
    val label: String,
    /** 原因原文（服务端给的就**逐字**用，不改写）。 */
    val reason: String,
    /** true = **服务端**拒绝的；false = 客户端根本没发出去（填的不是数字）。 */
    val fromServer: Boolean,
)

/**
 * 阈值的数字：去掉多余的 0、不出现科学计数法。
 *
 * ⚠️ 用 [BigDecimal.valueOf]（走 `Double.toString`）而不是 `BigDecimal(double)`：
 * 后者是**二进制精确值** ⇒ 0.2 会变成 0.200000000000000011102230246251565404236316680908203125。
 */
fun formatThresholdNumber(v: Double): String {
    if (v.isNaN() || v.isInfinite()) return v.toString()
    return BigDecimal.valueOf(v).stripTrailingZeros().toPlainString()
}

/** 允许范围（服务端给的 min / max）。 */
fun thresholdRangeText(item: ThresholdItem): String =
    "范围 " + formatThresholdNumber(item.min) + "~" + formatThresholdNumber(item.max) + " " + item.unit

/** 默认值（服务端给的默认值）。 */
fun thresholdDefaultText(item: ThresholdItem): String =
    "默认 " + formatThresholdNumber(item.default) + " " + item.unit

/** **当前生效**的值（服务端给的）。 */
fun thresholdEffectiveText(item: ThresholdItem): String =
    "当前生效 " + formatThresholdNumber(item.value) + " " + item.unit

/** 一次「保存」要提交哪些改动。 */
data class ThresholdEditPlan(
    /** 要提交给服务端的改动。 */
    val edits: List<ThresholdEdit> = emptyList(),
    /** **填的不是数字**的项（**没有**提交给服务端）。 */
    val invalid: List<ThresholdFailure> = emptyList(),
)

/**
 * 算出要提交的改动。
 *
 * ⚠️ **不拿 min / max 去比较用户填的值** —— 越界不越界**只有服务端知道**
 * ⇒ 这里只判断「草稿与服务端当前值是不是不一样」。
 * ⇒ 填的不是数字的项**不提交**（服务端也收不了），而是作为 [ThresholdEditPlan.invalid]
 * 报给界面（那是**输入格式**问题，不是阈值判定）。
 */
fun planThresholdEdits(
    items: List<ThresholdItem>,
    drafts: Map<String, String>,
): ThresholdEditPlan {
    val edits = mutableListOf<ThresholdEdit>()
    val invalid = mutableListOf<ThresholdFailure>()
    for (item in items) {
        val raw = drafts[item.key] ?: continue
        val text = raw.trim()
        if (text.isEmpty()) {
            invalid += ThresholdFailure(item.key, item.label, "这一项不能为空", false)
            continue
        }
        val parsed = text.toDoubleOrNull()
        if (parsed == null) {
            invalid += ThresholdFailure(item.key, item.label, "「" + item.label + "」填的不是数字", false)
            continue
        }
        if (parsed == item.value) continue // 没改过 ⇒ 不提交
        edits += ThresholdEdit(item.key, item.label, parsed)
    }
    return ThresholdEditPlan(edits, invalid)
}

/**
 * 把改动摊成**一次批量请求**的载荷（键 → 值）。
 *
 * ⚠️ 只做「摊平」这一件事：**不排序、不分组、不拆对** —— 哪些键互相约束
 * **只有服务端知道**（ADR #38 / #150）⇒ App 一次全交出，由服务端一次判定、一次落库。
 * ⚠️ 值**原样**放进载荷（不夹到 min/max 之间）⇒ 越界由服务端拒收并说明原因。
 */
fun thresholdBatch(edits: List<ThresholdEdit>): Map<String, Double> =
    edits.associate { it.key to it.value }
