package com.teslamate.app

import kotlinx.serialization.Serializable

/**
 * 电池深度分析 v1 的一个分节（服务端已渲染好 summary/meta/details）。
 *
 * ⚠️ 客户端只渲染、不自己算任何指标；status 是服务端的口径状态枚举
 * （ok / low_confidence / insufficient_data / unknown）。
 */
@Serializable
data class BatteryAnalysisSection(
    val key: String = "",
    val title: String = "",
    val status: String = "",
    val summary: String = "",
    val meta: String = "",
    val details: List<String> = emptyList(),
)

/** 尚未实车验真的新遥测状态（服务端给；App 不展示无单位数值）。 */
@Serializable
data class BatteryAnalysisPending(
    val status: String = "",
    val fields_with_sample: Int = 0,
    val note: String = "",
)

/** GET /api/v1/cars/{id}/battery_analysis 的响应。 */
@Serializable
data class BatteryAnalysis(
    val car_name: String = "",
    val server_timezone: String = "",
    val generated_at: String = "",
    val sections: List<BatteryAnalysisSection> = emptyList(),
    val telemetry_pending: BatteryAnalysisPending? = null,
)
