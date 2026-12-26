package com.teslamate.app.ui

import com.teslamate.app.ApiErrorKind
import com.teslamate.app.RangeEstimate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class StatusSnapshotTest {

    @Test
    fun `无数据加载中_显示骨架屏`() {
        val s = snapshotUiState(hasStatus = false, fromCache = false, loading = true, hasError = false)
        assertEquals(SnapshotUiState.LOADING, s)
        assertTrue(showSnapshotSkeleton(s))
    }

    @Test
    fun `无数据但还没开始请求_仍按加载中处理`() {
        assertEquals(
            SnapshotUiState.LOADING,
            snapshotUiState(hasStatus = false, fromCache = false, loading = false, hasError = false),
        )
    }

    @Test
    fun `无数据失败_明确空状态_不再画骨架屏`() {
        val s = snapshotUiState(hasStatus = false, fromCache = false, loading = false, hasError = true)
        assertEquals(SnapshotUiState.EMPTY, s)
        assertFalse(showSnapshotSkeleton(s))
        assertNull(noteSnapshotBanner(s, "3 小时前"))
        assertNotNull(hintEmptySnapshot(ApiErrorKind.NETWORK))
        assertNotNull(hintEmptySnapshot(ApiErrorKind.AUTH))
        assertNotNull(hintEmptySnapshot(ApiErrorKind.SERVER))
        assertNull(hintEmptySnapshot(ApiErrorKind.NO_DATA))
    }

    @Test
    fun `缓存加后台刷新_标正在刷新且绝不说连不上`() {
        val s = snapshotUiState(hasStatus = true, fromCache = true, loading = true, hasError = false)
        assertEquals(SnapshotUiState.CACHED_REFRESHING, s)
        val banner = noteSnapshotBanner(s, "3 小时前")!!
        assertTrue(banner.contains("正在刷新"))
        assertTrue(banner.contains("3 小时前"))
        assertFalse(banner.contains("连不上"))
        assertFalse(banner.contains("离线"))
    }

    @Test
    fun `缓存刷新失败_标离线并带数据时间`() {
        val s = snapshotUiState(hasStatus = true, fromCache = true, loading = false, hasError = true)
        assertEquals(SnapshotUiState.CACHED_OFFLINE, s)
        val banner = noteSnapshotBanner(s, "3 小时前")!!
        assertTrue(banner.contains("离线"))
        assertTrue(banner.contains("3 小时前"))
    }

    @Test
    fun `缓存待刷新_标非实时快照`() {
        val s = snapshotUiState(hasStatus = true, fromCache = true, loading = false, hasError = false)
        assertEquals(SnapshotUiState.CACHED_PENDING, s)
        val banner = noteSnapshotBanner(s, "1 天前")!!
        assertTrue(banner.contains("非实时"))
        assertTrue(banner.contains("1 天前"))
    }

    @Test
    fun `内存旧数据刷新失败_也不能冒充实时`() {
        val s = snapshotUiState(hasStatus = true, fromCache = false, loading = false, hasError = true)
        assertEquals(SnapshotUiState.MEMORY_OFFLINE, s)
        val banner = noteSnapshotBanner(s, "2 小时前")!!
        assertTrue(banner.contains("刷新失败"))
        assertTrue(banner.contains("2 小时前"))
    }

    @Test
    fun `新鲜数据与后台刷新不显示旧数据横幅`() {
        val fresh = snapshotUiState(hasStatus = true, fromCache = false, loading = false, hasError = false)
        assertEquals(SnapshotUiState.FRESH, fresh)
        assertNull(noteSnapshotBanner(fresh, "刚刚"))
        val refreshing = snapshotUiState(hasStatus = true, fromCache = false, loading = true, hasError = false)
        assertEquals(SnapshotUiState.FRESH, refreshing)
        assertNull(noteSnapshotBanner(refreshing, "刚刚"))
    }

    @Test
    fun `新状态到达后丢弃缓存续航_避免新旧混拼`() {
        val r = RangeEstimate(true_range_km = 400.0)
        assertNull(rangeAfterStatusRefresh(r, fromCache = true))
        assertSame(r, rangeAfterStatusRefresh(r, fromCache = false))
    }

    @Test
    fun `电量环与能量条的 null 不能显示成 0`() {
        assertEquals("—", socRingLabel(null, 0))
        assertEquals("42%", socRingLabel(42, 42))
        assertEquals("电量 未知", energyBarSocLabel(null))
        assertEquals("电量 42%", energyBarSocLabel(42))
    }
}
