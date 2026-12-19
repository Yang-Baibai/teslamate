package com.teslamate.app.ui

import android.app.Activity
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import java.net.URLEncoder
import java.util.Locale

/**
 * 位置卡的两个外跳动作：导航到车 / 复制坐标或地点。
 *
 * ## 坐标系（服务端契约）
 * - `map_lat/map_lng` 是 **GCJ-02**（服务端从 WGS-84 纠偏，供高德底图/国内地图使用）；
 * - `lat/lng` 是 **WGS-84** 原始坐标。
 * ⇒ 高德 URI 优先传 GCJ-02 并带 `dev=0`；只有原始坐标时才带 `dev=1`。
 * ⇒ `geo:` 交给系统地图时同样优先传服务端的 `map_lat/map_lng`
 *   （服务端只在国内纠偏、国外原值返回，与既有「在地图里打开」一致）。
 *
 * 纯字符串构造与坐标选择放在这里（JVM 单测可覆盖）；真正起 Intent / 写剪贴板
 * 的薄壳也放在同一文件，界面层只负责按钮与反馈。
 */
internal data class LocationPoint(
    val lat: Double,
    val lng: Double,
    /** true = GCJ-02（map_lat/map_lng）；false = WGS-84（lat/lng）。 */
    val gcj02: Boolean,
)

private fun six(v: Double): String = String.format(Locale.US, "%.6f", v)

internal fun formatCoordinatePair(point: LocationPoint): String =
    six(point.lat) + "," + six(point.lng)

/**
 * 高德导航用的目标点：优先 GCJ-02（国内高德坐标），没有才退回 WGS-84。
 */
internal fun amapPoint(
    lat: Double?,
    lng: Double?,
    mapLat: Double?,
    mapLng: Double?,
): LocationPoint? = when {
    mapLat != null && mapLng != null -> LocationPoint(mapLat, mapLng, gcj02 = true)
    lat != null && lng != null -> LocationPoint(lat, lng, gcj02 = false)
    else -> null
}

/**
 * 系统 `geo:` 用的目标点：优先与服务端地图同源的 `map_lat/map_lng`（国内 GCJ-02、国外原值），
 * 没有纠偏坐标才退回 WGS-84 原始坐标。
 */
internal fun geoPoint(
    lat: Double?,
    lng: Double?,
    mapLat: Double?,
    mapLng: Double?,
): LocationPoint? = when {
    mapLat != null && mapLng != null -> LocationPoint(mapLat, mapLng, gcj02 = true)
    lat != null && lng != null -> LocationPoint(lat, lng, gcj02 = false)
    else -> null
}

/**
 * 「复制坐标」写入剪贴板的字符串：`lat,lng`（6 位小数）。
 *
 * 优先 GCJ-02 —— 国内直接粘进高德/百度不会偏几百米；没有纠偏坐标才回退原始坐标。
 */
internal fun coordinateTextToCopy(
    lat: Double?,
    lng: Double?,
    mapLat: Double?,
    mapLng: Double?,
): String? = amapPoint(lat, lng, mapLat, mapLng)?.let(::formatCoordinatePair)

/** 「复制地点」写入剪贴板的字符串；服务端没给地点名就不提供这个动作。 */
internal fun placeTextToCopy(locationName: String?): String? =
    locationName?.trim()?.takeIf { it.isNotEmpty() }

/**
 * 高德地图 URI：路径规划到车（t=0 驾车；slat/slon 留空 ⇒ 自动以用户当前位置为起点）。
 * 依据高德开放平台 Android 路径规划 URI 文档：`amapuri://route/plan/`，
 * `dev` 0 = 已加密坐标（GCJ-02），1 = 需要国测加密（WGS-84）。
 */
internal fun amapNavigationUri(point: LocationPoint, placeName: String?): String {
    val name = placeName?.trim()?.takeIf { it.isNotEmpty() } ?: "车辆位置"
    val encoded = URLEncoder.encode(name, "UTF-8").replace("+", "%20")
    val dev = if (point.gcj02) "0" else "1"
    return "amapuri://route/plan/?sourceApplication=TeslaMate" +
        "&dlat=" + six(point.lat) + "&dlon=" + six(point.lng) +
        "&dname=" + encoded + "&dev=" + dev + "&t=0"
}

/** 系统地图 / Google Maps 兜底的 `geo:` URI（与行程地图的「在地图里打开」同形）。 */
internal fun geoNavigationUri(point: LocationPoint): String {
    val pair = formatCoordinatePair(point)
    return "geo:" + pair + "?q=" + pair
}

/** 位置卡上的读数时刻行（时间来自服务端车况 `updated_at`，即最新一条定位的时间）。 */
internal fun locationReadingLine(relTime: String?): String =
    if (relTime.isNullOrBlank()) "位置来自服务端读数"
    else "位置来自服务端读数 · " + relTime

/**
 * 先试高德（显式包名），失败再交给系统默认地图（`geo:`）。
 * 两者都起不来才返回 false，由界面给「没有可用的地图应用」+ 重试。
 */
internal fun launchCarNavigation(ctx: Context, amapUri: String, geoUri: String): Boolean {
    val amap = Intent(Intent.ACTION_VIEW, Uri.parse(amapUri)).setPackage("com.autonavi.minimap")
    if (startExternal(ctx, amap)) return true
    return startExternal(ctx, Intent(Intent.ACTION_VIEW, Uri.parse(geoUri)))
}

private fun startExternal(ctx: Context, intent: Intent): Boolean {
    val ready = if (ctx is Activity) intent else intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    return runCatching { ctx.startActivity(ready) }.isSuccess
}

/** 写剪贴板（`label` 是系统剪贴板提示里的来源名）。 */
internal fun copyLocationText(ctx: Context, label: String, text: String): Boolean = runCatching {
    val cm = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    cm.setPrimaryClip(ClipData.newPlainText(label, text))
}.isSuccess
