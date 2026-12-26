package com.teslamate.app.ui

import com.teslamate.app.ApiErrorKind
import com.teslamate.app.RangeEstimate

/**
 * 首屏快照状态（纯函数映射 ⇒ JVM 单测钉得住）。
 *
 * 原则：来自缓存或刷新失败的数据永远带「非实时」标识；
 * 请求进行中绝不再断言「服务器连不上」；无数据且失败要给明确空状态。
 */
internal enum class SnapshotUiState {
    /** 无数据，请求进行中（骨架屏）。 */
    LOADING,
    /** 无数据，请求结束但有错误 / 无数据（错误横幅 + 空状态提示）。 */
    EMPTY,
    /** 网络新鲜数据。 */
    FRESH,
    /** 落盘缓存 + 后台刷新中。 */
    CACHED_REFRESHING,
    /** 落盘缓存 + 刷新失败（离线快照）。 */
    CACHED_OFFLINE,
    /** 落盘缓存，尚未刷新（非实时快照）。 */
    CACHED_PENDING,
    /** 内存数据（非缓存）+ 刷新失败：旧数据也不能冒充实时。 */
    MEMORY_OFFLINE,
}

internal fun snapshotUiState(
    hasStatus: Boolean,
    fromCache: Boolean,
    loading: Boolean,
    hasError: Boolean,
): SnapshotUiState = when {
    !hasStatus && loading -> SnapshotUiState.LOADING
    !hasStatus && hasError -> SnapshotUiState.EMPTY
    !hasStatus -> SnapshotUiState.LOADING
    fromCache && loading -> SnapshotUiState.CACHED_REFRESHING
    fromCache && hasError -> SnapshotUiState.CACHED_OFFLINE
    fromCache -> SnapshotUiState.CACHED_PENDING
    hasError -> SnapshotUiState.MEMORY_OFFLINE
    else -> SnapshotUiState.FRESH
}

internal fun showSnapshotSkeleton(state: SnapshotUiState): Boolean =
    state == SnapshotUiState.LOADING

/** 缓存 / 离线 / 刷新中的横幅文案；null = 不显示。 */
internal fun noteSnapshotBanner(state: SnapshotUiState, timeText: String): String? = when (state) {
    SnapshotUiState.CACHED_REFRESHING -> "上次数据（$timeText）· 正在刷新…"
    SnapshotUiState.CACHED_OFFLINE -> "离线 · 显示上次数据（$timeText）"
    SnapshotUiState.CACHED_PENDING -> "非实时快照 · 上次数据（$timeText）"
    SnapshotUiState.MEMORY_OFFLINE -> "刷新失败 · 显示上次数据（$timeText）"
    else -> null
}

/** 无缓存且失败时的空状态提示；NO_DATA 已有中性横幅，不再重复。 */
internal fun hintEmptySnapshot(errorKind: ApiErrorKind?): String? = when (errorKind) {
    null, ApiErrorKind.NO_DATA -> null
    else -> "当前没有本地缓存；连上服务器后会自动加载。"
}

/** 新 /status 到达后，缓存里那份旧 serverRange 不再属于同一批数据 ⇒ 丢弃。 */
internal fun rangeAfterStatusRefresh(current: RangeEstimate?, fromCache: Boolean): RangeEstimate? =
    if (fromCache) null else current

/** 电量环文字：null 必须是「—」，不能显示成 0%。 */
internal fun socRingLabel(soc: Int?, shown: Int): String =
    if (soc == null) "—" else "$shown%"

/** 能量条语义标签：null 是「未知」，不能显示成 0%。 */
internal fun energyBarSocLabel(soc: Int?): String =
    if (soc == null) "电量 未知" else "电量 $soc%"
