package main

import (
	"context"
	"encoding/json"
	"log"
	"net/url"
	"strings"
	"time"
)

// --------------------------------------------------------------------------
// 地点兜底解析（v0.219.0）
// --------------------------------------------------------------------------
//
// ## 为什么需要它
//
// TeslaMate 的地名来自 **OpenStreetMap Nominatim**（反向地理编码）。
// 2026-12-06 实测：nominatim.openstreetmap.org/reverse **整段超时**
// （`%Finch.TransportError{reason: :timeout}`，5s × 5 次全败）
// ⇒ 当天四趟行程（720~723）+ 一场充电会话（107）的
// `start_address_id` / `end_address_id` / `address_id` **全是 NULL**
// ⇒ App 的行程/充电列表**起终点地名显示不出来**（界面只显示「未知地点」）。
//
// ## 为什么不去修 TeslaMate
//
// 官方镜像 4.0.1 里**没有** `NOMINATIM_API_HOST`，但**有** `NOMINATIM_PROXY`
// （只给地址反查挂代理，不碰数据采集）—— 但本机实测宿主经代理访问 nominatim
// 同样失败 ⇒ **代理不是持久解法**，还会引入对宿主代理程序的运行期依赖。
// ⇒ 改由**服务端自己兜底**（高德反查）。
//
// ## 现在的做法
//
//	① 后台 worker **增量**解析「TeslaMate 没给出地名」的坐标 ⇒ 结果**落库**；
//	② `/drives` 与 `/charges` 的 SQL **LEFT JOIN** 这张表 ⇒ 响应是**纯 DB 读取**；
//	③ 优先级：**围栏 > TeslaMate 地址 > 高德兜底**
//	   （兜底**只在 TeslaMate 什么都没有时**才用）；
//	④ 解析不到就**保持空**（不知道就写不知道），绝不编。
//
// ⚠️ **为什么响应里不现算**：现算会让同一份数据的两次调用拿到**不同快照**
// （一次有兜底名、一次没有）⇒ MCP 契约自检会因此**假红**
// ⇒ 落库 + 纯 DB 读取 ⇒ 两次调用必然一致（v0.218.0 刚把那条判据改对）。
//
// ⚠️ **坐标键只在数据库里算**（`round(wgs84_to_gcj02_*()::numeric, 5)`）：
// Go 侧**不做**任何坐标换算 ⇒ 写入与 JOIN 用的**永远是同一个表达式**
// ⇒ 不会出现「写进去的键跟 JOIN 的键差一位小数」这种静默失效。

// 兜底解析的参数（都钉死具体值，不留「看着办」）。
const (
	// placeResolveInterval：多久跑一轮兜底解析。
	// ⚠️ 为什么要后台慢慢跑：① 高德 QPS 很低（实测连打 4 次就
	//    CUQPS_HAS_EXCEEDED_THE_LIMIT）；② 补的是**历史**地名，不急。
	placeResolveInterval = 10 * time.Minute
	// placeResolvePerRound：一轮最多解析几个坐标。
	// ⚠️ 上限是为了**一轮不跑太久**（每轮之间还查一次库）⇒ 剩下的下一轮继续。
	placeResolvePerRound = 10
	// placeResolveGap：两次高德调用之间的间隔（守 QPS）。
	placeResolveGap = 1500 * time.Millisecond
	// placeSourceAmap：兜底地名的来源标记（落库 ⇒ 出问题能查出来源）。
	placeSourceAmap = "amap_regeo"
)

// sqlEnsurePlaceCacheTable 建我们自己的表。
//
// ⚠️ 这是**本项目**的表，不动 TeslaMate 的 schema
//
//	（TeslaMate 升级可能重写它的表结构，我们的表要独立）。
//
// ⚠️ **坐标键是 (car_id, lat, lng)**，lat/lng 是 **WGS-84 原始坐标**
// （与 `positions.latitude/longitude` 同一套）且**取整到 5 位**（约 1.1 米）
// ⇒ 同一个停车点反复出现只会有一行。
//
// ⚠️ **为什么键用 WGS-84 而不是 GCJ-02**（v0.219.0 实测后改的）：
//
//	键若用 GCJ-02，`/drives` 的 JOIN 条件里就得调 `wgs84_to_gcj02_*()`
//	⇒ 那是**嵌套循环**（缓存表小、drives 表大）⇒ 换算函数被**反复调用**
//	⇒ 实测 `/drives` 从 **1138 ms 涨到 1343 ms（+205 ms）**。
//
//	⇒ 改成：键存 **WGS-84**（原始坐标，`round(...::numeric, 5)` 即可）
//	⇒ 热查询里**一次换算都不做**；换算只在上游 worker 里**算一次**（为了问高德）。
const sqlEnsurePlaceCacheTable = `
CREATE TABLE IF NOT EXISTS tm_place_cache (
    car_id      smallint    NOT NULL,
    lat         numeric(12,5) NOT NULL,
    lng         numeric(12,5) NOT NULL,
    place_text  text        NOT NULL,
    source      text        NOT NULL DEFAULT 'amap_regeo',
    observed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (car_id, lat, lng)
)`

// sqlPlaceCandidates 找「**TeslaMate 没给出地名**、但**坐标还在**」的地点。
//
// ⚠️ 三类来源（行程起点 / 行程终点 / 充电地点）都算。
// ⚠️ 判据是「**最终会显示的地名**为空」：有围栏名（"家"）的**不算**
//
//	⇒ 已经有名字的地方不必去问高德（省 QPS）。
//
// ⚠️ 已经在缓存里的**不再查**（缓存命中 ⇒ 零上游调用）。
const sqlPlaceCandidates = `
WITH RECURSIVE` + cteAddrNorm + `,
cand AS (
  SELECT d.car_id,
         round(sp.latitude::numeric, 5) AS lat,
         round(sp.longitude::numeric, 5) AS lng,
         round(wgs84_to_gcj02_lat(sp.latitude::float8, sp.longitude::float8)::numeric, 5) AS glat,
         round(wgs84_to_gcj02_lng(sp.latitude::float8, sp.longitude::float8)::numeric, 5) AS glng
  FROM drives d
  JOIN positions sp ON sp.id = d.start_position_id
  LEFT JOIN addr_norm an_s ON an_s.id = d.start_address_id
  LEFT JOIN addresses sa ON sa.id = an_s.canonical_id
  LEFT JOIN geofences sg ON sg.id = d.start_geofence_id
  WHERE d.car_id = $1 AND d.distance >= 0.1
    AND sp.latitude IS NOT NULL AND sp.longitude IS NOT NULL
    AND sg.name IS NULL AND sa.display_name IS NULL
  UNION
  SELECT d.car_id,
         round(ep.latitude::numeric, 5),
         round(ep.longitude::numeric, 5),
         round(wgs84_to_gcj02_lat(ep.latitude::float8, ep.longitude::float8)::numeric, 5),
         round(wgs84_to_gcj02_lng(ep.latitude::float8, ep.longitude::float8)::numeric, 5)
  FROM drives d
  JOIN positions ep ON ep.id = d.end_position_id
  LEFT JOIN addr_norm an_e ON an_e.id = d.end_address_id
  LEFT JOIN addresses ea ON ea.id = an_e.canonical_id
  LEFT JOIN geofences eg ON eg.id = d.end_geofence_id
  WHERE d.car_id = $1 AND d.distance >= 0.1
    AND ep.latitude IS NOT NULL AND ep.longitude IS NOT NULL
    AND eg.name IS NULL AND ea.display_name IS NULL
  UNION
  SELECT cp.car_id,
         round(sp.latitude::numeric, 5),
         round(sp.longitude::numeric, 5),
         round(wgs84_to_gcj02_lat(sp.latitude::float8, sp.longitude::float8)::numeric, 5),
         round(wgs84_to_gcj02_lng(sp.latitude::float8, sp.longitude::float8)::numeric, 5)
  FROM charging_processes cp
  JOIN positions sp ON sp.id = cp.position_id
  LEFT JOIN addr_norm an ON an.id = cp.address_id
  LEFT JOIN addresses a ON a.id = an.canonical_id
  LEFT JOIN geofences g ON g.id = cp.geofence_id
  WHERE cp.car_id = $1 AND cp.charge_energy_added > 0.01
    AND sp.latitude IS NOT NULL AND sp.longitude IS NOT NULL
    AND g.name IS NULL AND a.display_name IS NULL
)
SELECT c.car_id, c.lat::text AS lat, c.lng::text AS lng,
       c.glat::text AS glat, c.glng::text AS glng
FROM cand c
WHERE NOT EXISTS (
  SELECT 1 FROM tm_place_cache pc
  WHERE pc.car_id = c.car_id AND pc.lat = c.lat AND pc.lng = c.lng)
ORDER BY c.lat, c.lng
LIMIT $2`

// sqlUpsertPlaceCache 落一条兜底地名。
//
// ⚠️ 用 UPSERT：同一个坐标被解析多次（换地址、失败重试）⇒ 覆盖即可。
const sqlUpsertPlaceCache = `
INSERT INTO tm_place_cache (car_id, lat, lng, place_text, source, observed_at)
VALUES ($1, $2::numeric, $3::numeric, $4, $5, now())
ON CONFLICT (car_id, lat, lng) DO UPDATE
   SET place_text = EXCLUDED.place_text,
       source = EXCLUDED.source,
       observed_at = EXCLUDED.observed_at`

// sqlCarIDs 列出本项目的车（兜底解析逐台车跑）。
const sqlCarIDs = `SELECT id FROM cars ORDER BY id`

// ensurePlaceCacheTable 建表（启动时调用一次）。
//
// ⚠️ **与其它「建表失败不致命」的表不同**：这张表被 `/drives` 与 `/charges`
// 的 SQL **直接引用** ⇒ 建不出来那两个端点就是 **500**（不是「少个功能」）。
// ⇒ 与其起得来然后给 500，**宁可起不来**（起不来能看见，500 看不出来）。
func ensurePlaceCacheTable(ctx context.Context) {
	if db == nil {
		return
	}
	for i := 1; i <= 3; i++ {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := db.Exec(c, sqlEnsurePlaceCacheTable)
		cancel()
		if err == nil {
			log.Printf("✅ tm_place_cache 就绪（地名兜底解析：TeslaMate 解析不出时用高德反查补）")
			return
		}
		log.Printf("⚠️  建 tm_place_cache 失败（第 %d 次）：%v", i, err)
		time.Sleep(time.Second)
	}
	log.Fatalf("建 tm_place_cache 失败：地名兜底解析不可用，而 /drives 与 /charges 的 SQL 引用了它 ⇒ 拒绝以 500 的端点启动")
}

// startPlaceResolver 起后台兜底解析 worker。
//
// ⚠️ 没配 AMAP_KEY 就**不启用**（不是错误 ⇒ 地名仍由 TeslaMate 提供）。
func startPlaceResolver(ctx context.Context) {
	if getenv("AMAP_KEY", "") == "" {
		log.Printf("ℹ️  未配置 AMAP_KEY：地名兜底解析不启用（地名仍由 TeslaMate 提供；解析不到就是不知道）")
		return
	}
	go func() {
		t := time.NewTicker(placeResolveInterval)
		defer t.Stop()
		// ⚠️ 启动时先跑一轮：服务刚起来就把「缺地名的历史」补上，
		//    免得用户要点「刷新」才知道。
		resolveMissingPlaces(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				resolveMissingPlaces(ctx)
			}
		}
	}()
	log.Printf("地名兜底解析已启用（每 %s 一轮，每轮最多 %d 个坐标，间隔 %s）",
		placeResolveInterval, placeResolvePerRound, placeResolveGap)
}

// resolveMissingPlaces 跑一轮兜底解析。
//
// ⚠️ **拿不到就不写**（不知道就写不知道）⇒ 下一轮再试。
// ⚠️ 写库失败也**不重试**（下一轮自然重来）⇒ 不会把上游打爆。
func resolveMissingPlaces(ctx context.Context) {
	if db == nil {
		return
	}
	for _, carID := range placeCarIDs(ctx) {
		for _, c := range placeCandidates(ctx, carID, placeResolvePerRound) {
			select {
			case <-ctx.Done():
				return
			default:
			}
			// ⚠️ **问高德必须用 GCJ-02**（高德吃国内坐标系）⇒ 用 glat/glng；
			//    而**缓存键用 WGS-84**（lat/lng）⇒ 热查询里一次换算都不做。
			text, ok := amapReversePlace(c.glng, c.glat)
			if !ok {
				log.Printf("⚠️ 地点兜底解析失败（car=%d %s,%s）⇒ 这一条先不填（不知道就是不知道）", carID, c.lng, c.lat)
				time.Sleep(placeResolveGap)
				continue
			}
			if err := upsertPlaceCache(ctx, carID, c.lat, c.lng, text); err != nil {
				log.Printf("⚠️ 地点兜底写库失败（car=%d %s,%s）：%v", carID, c.lng, c.lat, err)
				time.Sleep(placeResolveGap)
				continue
			}
			log.Printf("✅ 地点兜底解析完成（car=%d %s,%s）⇒ %s", carID, c.lng, c.lat, text)
			// ⚠️ 守高德 QPS（实测连打 4 次就 CUQPS_HAS_EXCEEDED_THE_LIMIT）。
			time.Sleep(placeResolveGap)
		}
	}
}

// placeCandidate 一个待解析的坐标。
//
// ⚠️ **两套坐标各有各的用处**：
//
//	· lat/lng —— **WGS-84**（原始坐标）⇒ **缓存键**（热查询 JOIN 用它，零换算）；
//	· glat/glng —— **GCJ-02**（高德吃的那套）⇒ **只有问高德时**才用。
type placeCandidate struct {
	lat  string
	lng  string
	glat string
	glng string
}

// placeCarIDs 列出本项目的车。
func placeCarIDs(ctx context.Context) []int {
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := db.Query(c, sqlCarIDs)
	if err != nil {
		log.Printf("⚠️ 地点兜底：列出车失败：%v", err)
		return nil
	}
	defer rows.Close()
	ids := []int{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// placeCandidates 找这一轮要解析的坐标。
func placeCandidates(ctx context.Context, carID, limit int) []placeCandidate {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rows, err := db.Query(c, sqlPlaceCandidates, carID, limit)
	if err != nil {
		log.Printf("⚠️ 地点兜底：找候选坐标失败（car=%d）：%v", carID, err)
		return nil
	}
	defer rows.Close()
	out := []placeCandidate{}
	for rows.Next() {
		var id int
		var lat, lng, glat, glng string
		if err := rows.Scan(&id, &lat, &lng, &glat, &glng); err != nil {
			continue
		}
		out = append(out, placeCandidate{lat: lat, lng: lng, glat: glat, glng: glng})
	}
	return out
}

// upsertPlaceCache 落一条兜底地名。
func upsertPlaceCache(ctx context.Context, carID int, lat, lng, text string) error {
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := db.Exec(c, sqlUpsertPlaceCache, carID, lat, lng, text, placeSourceAmap)
	return err
}

// amapReversePlace 高德反查：坐标 → 地址文本。
//
// ⚠️ 高德吃 **GCJ-02**（国内坐标系）⇒ 传进来的**必须**已经是 GCJ-02。
// ⚠️ 日志里**不打 URL**（key 在 query 里）⇒ 只记错误本身。
func amapReversePlace(lng, lat string) (string, bool) {
	v := url.Values{}
	v.Set("location", lng+","+lat)
	v.Set("extensions", "base")
	body, err := amapGetRaw(amapRegeoURL, v)
	if err != nil {
		log.Printf("⚠️ 地点兜底：高德反查失败（err=%v）", err)
		return "", false
	}
	text, ok := parseAmapPlaceText(body)
	if !ok {
		log.Printf("⚠️ 地点兜底：高德没给出地址（%s,%s）", lng, lat)
	}
	return text, ok
}

// parseAmapPlaceText 从高德反查响应里取出地址文本（**纯函数** ⇒ 单测钉得住）。
//
// ⚠️ **只认 formatted_address**（完整地址）——
// 高德还会在 regeocode 里给一堆零碎字段（township / streetNumber / building），
// 那些**拼起来**才是完整地址 ⇒ 自己拼 = 自己编 ⇒ 不拼。
//
// ⚠️ **status != "1" 一律当作没解析出来**（含 QPS 超限、key 无效等）
// ⇒ 调用方保持「不知道」，绝不拿半截数据凑。
func parseAmapPlaceText(body []byte) (string, bool) {
	var resp struct {
		Status    string `json:"status"`
		Info      string `json:"info"`
		Regeocode struct {
			FormattedAddress string `json:"formatted_address"`
		} `json:"regeocode"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", false
	}
	if resp.Status != "1" {
		return "", false
	}
	txt := strings.TrimSpace(resp.Regeocode.FormattedAddress)
	if txt == "" {
		return "", false
	}
	return txt, true
}

// pickFirst 合并「TeslaMate 自己给的」与「高德兜底给的」（**纯函数** ⇒ 单测钉得住）。
//
// ⚠️ **优先级**：TeslaMate 优先（它有围栏名与 OSM 的 POI 名，比高德准），
// 兜底**只在 TeslaMate 什么都没有时**才用 ——
// 「不知道就写不知道」这条规矩**不允许**兜底去**覆盖**已有的东西。
//
// ⚠️ **地名与身份键（place_key）用的是同一个函数** ——
// 「有名字必有键」是 v0.160.0 定的不变式（名字与键不许半截）⇒
// 两边若各写一套优先级，迟早会漂 ⇒ 合并逻辑只有这一处。
func pickFirst(primary, fallback *string) *string {
	if s := trimmedNonEmpty(primary); s != nil {
		return s
	}
	return trimmedNonEmpty(fallback)
}

// trimmedNonEmpty 去掉空白；空串当**没有**。
func trimmedNonEmpty(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}
