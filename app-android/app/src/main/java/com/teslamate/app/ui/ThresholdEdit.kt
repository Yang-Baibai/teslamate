package com.teslamate.app.ui

import com.teslamate.app.ThresholdItem
import java.math.BigDecimal

/**
 * ⚠️ **v0.237.0（阶段④第 2 轮 · ADR #152）：告警阈值的编辑逻辑（纯函数 ⇒ JVM 单测钉得住）**。
 *
 * ## 这一层只做三件事
 *
 * ① 把**服务端给的元信息**变成界面上的字（格式化）；
 * ② 算出**哪些要提交**（草稿与服务端当前值不同才算）；
 * ③ 写失败时**换个顺序再试**（见 [applyThresholdEdits]）。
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
    /** 服务端给的中文名（失败时用来指认是哪一项）。 */
    val label: String,
    /** 用户填的新值。 */
    val value: Double,
)

/** 一次写入尝试的结果。 */
data class ThresholdAttempt(
    /** 写成功了吗。 */
    val applied: Boolean,
    /** 服务端给的原因（**逐字**）；成功时为 null。 */
    val reason: String? = null,
)

/** 一条没写进去的改动。 */
data class ThresholdFailure(
    val key: String,
    val label: String,
    /** 原因原文（服务端给的就**逐字**用，不改写）。 */
    val reason: String,
    /** true = **服务端**拒绝的；false = 客户端根本没发出去（填的不是数字）。 */
    val fromServer: Boolean,
)

/** 一次「保存」的结果。 */
data class ThresholdSaveResult(
    /** 写成功了的改动。 */
    val applied: List<ThresholdEdit> = emptyList(),
    /** 没写进去的改动（含原因）。 */
    val failures: List<ThresholdFailure> = emptyList(),
) {
    /** 全都写进去了吗。 */
    val allApplied: Boolean get() = failures.isEmpty()
}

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
 * 最多写几轮（第一轮 ＋ 一轮重试）。
 *
 * ⚠️ 两轮够用的理由：服务端的阈值是**三对互相独立**的关系
 * （下限/上限、注意/过期、严重偏低/低电量）⇒ 一轮落地之后，第二轮必然能成。
 */
const val MAX_WRITE_PASSES = 2

/**
 * 把改动写回去：**写失败的不立刻放弃，换个顺序再试一轮**。
 *
 * ## 为什么需要它
 *
 * 服务端的阈值之间有**组合关系**（例：胎压下限必须小于上限）⇒
 * 一次改一对时，先写的那一笔可能落在「暂时不成立」的状态里而被拒
 * （例：下限 2.5→3.5、上限 3.3→4.0 ⇒ 先写下限会被拒）。
 *
 * ## 关键：**App 不知道**那些组合规则
 *
 * ⚠️ 组合规则**只在服务端一处**（ADR #38 / #150）⇒
 * App **不许**把「哪些键是一对」抄一份（抄了就漂 ⇒ 两端口径打架）。
 * ⇒ 这里用的是**与规则无关**的办法：**先写别的，再回来重试**。
 *
 * @param attempt 真正写一笔（由调用方注入网络实现；纯函数 ⇒ 单测可钉）。
 */
fun applyThresholdEdits(
    edits: List<ThresholdEdit>,
    attempt: (ThresholdEdit) -> ThresholdAttempt,
): ThresholdSaveResult {
    val applied = mutableListOf<ThresholdEdit>()
    val reasons = mutableMapOf<String, String>()
    val pending = edits.toMutableList()
    var pass = 0
    while (pending.isNotEmpty() && pass < MAX_WRITE_PASSES) {
        pass++
        var progressed = false
        val iterator = pending.iterator()
        while (iterator.hasNext()) {
            val edit = iterator.next()
            val res = attempt(edit)
            if (res.applied) {
                applied += edit
                iterator.remove()
                progressed = true
            } else {
                reasons[edit.key] = res.reason ?: "服务端没说明原因"
            }
        }
        if (!progressed) break
    }
    val failures = pending.map { e ->
        ThresholdFailure(e.key, e.label, reasons[e.key] ?: "服务端没说明原因", true)
    }
    return ThresholdSaveResult(applied, failures)
}
