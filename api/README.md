# TeslaMate 手机 API 服务

Go 1.23 编写的只读 REST API，是 Android 客户端（`../app-android/`）的唯一后端。
容器名 `teslamate-api-1`，端口 8090。现行经 Tailscale 接入手机；车主已选定零成本 **IPv6 直连**方案（DuckDNS + Caddy 443 + 8443 透传），见
[`docs/29-独立远程访问方案.md`](../docs/29-独立远程访问方案.md)（`APP_APK_URL` 支持相对路径并按转发头拼绝对地址；v0.243.0 起 `/apk/` 为短时效签名 URL）。

## 文件职责（含 v0.243.0 的 `apk_signed.go` 等）

| 文件 | 职责 | 改动频率 |
|---|---|---|
| `main.go` | 配置读取、pgx 连接池、路由注册、Bearer 鉴权中间件、panic 恢复 | 低（加端点才动） |
| `handlers.go` | 全部 HTTP 处理器 + 数据清洗（sanitizeCharge）+ 静态图代理 + LRU 缓存 | 高（加字段就动） |
| `apk_signed.go` | `/apk/` 短时效签名 URL（exp+sig HMAC-SHA256）与下载校验（v0.243.0） | 低 |
| `queries.go` | **全部 SQL 常量**。想改查询口径只看这一个文件 | 高 |
| `models.go` | 全部响应结构体（json tag 即对 App 的契约） | 高 |
| `tesla.go` | **Tesla Fleet API 只读客户端**（锁车状态）：换 token、拉车辆列表、拉 `lock_state`、refresh_token 轮换回写 `.env` | 低 |
| `alerts.go` | 胎压/告警判定等纯计算逻辑 | 中 |
| `tesla_test.go` | `tesla.go` 的单元测试（`.env` 回写、响应解析、token 轮换） | 跟 `tesla.go` 一起改 |
| `route_profile_test.go` | 路线剖面端点的入参解析单元测试 | 跟 `handlers.go` 一起改 |
| `Dockerfile` | 多阶段构建（goproxy.cn 拉依赖 → alpine 运行，产物 ~15MB） | 极低 |

## 端点总览

完整字段说明见 [`../docs/api-spec.md`](../docs/api-spec.md)。速查：

```
GET /healthz                       健康检查（免鉴权）
GET /api/v1/cars                   车辆列表
GET /api/v1/cars/{id}/status       实时车况（四轮胎压 + 服务端算好的告警判定）
GET /api/v1/cars/{id}/drives       行程列表
GET /api/v1/drives/{id}/track      行程轨迹（≤1500 点降采样）
GET /api/v1/drives/{id}/soc_profile 单趟行程的逐公里 SOC 剖面
GET /api/v1/cars/{car_id}/route_profile
                                   整条路线（多趟行程拼成一条）的逐公里 SOC 剖面
                                   ?drive_ids=1,2,3（有序，最多 400 段）&step_km=5
GET /api/v1/cars/{id}/charges      充电列表（含损耗率/桩型）
GET /api/v1/charges/{id}/curve     充电曲线
GET /api/v1/cars/{id}/stats        周/月/年聚合
GET /api/v1/cars/{id}/battery      电池健康（铭牌容量口径）
GET /api/v1/app/latest             App 自更新元数据
GET /api/v1/app/staticmap          高德静态图中转（LRU 缓存 30min）
GET /apk/…                         APK 下载（免鉴权，DownloadManager 无法带 header）
```

## 关键设计约束（改代码前必读）

1. **只读**：本服务对数据库只有 SELECT。任何写操作都属于越界。
2. **时间**：PostgreSQL 全部 `timestamp without time zone`，存 UTC。SQL 里聚合用
   `(ts AT TIME ZONE 'UTC') AT TIME ZONE 'Asia/Shanghai'`。出参 ISO-8601 带 Z。
3. **坐标双轨**：出参同时给 `lat/lng`（WGS-84 原始）与 `map_lat/map_lng`（GCJ-02 纠偏，
   由 TeslaMate 中文仪表盘装的 SQL 函数 `wgs84_to_gcj02_*` 计算）。地图类消费 map_*，
   两套不可混用（~500m 偏移）。
4. **高德的坑**：静态图参数错时高德返回 **HTTP 200 + JSON body**。handler 用 `buf[0]=='{'`
   嗅探并转 502。别把这种响应体当 PNG 缓存。
5. ** correlated subquery 陷阱**：PG 对含参数的关联子查询会报 `42P18 could not determine
   data type`。聚合一律用 CTE + JOIN（见 `sqlCharges` 的 `ch_agg`）。
6. **占位值清洗**：非超充直流桩的电压/电流是特斯拉 API 的握手占位（2V/0A），
   `sanitizeCharge` 把 V<10、A<1 归 nil，App 显示"—"。**绝不向客户端返回疑似错误的真值。**
7. **充电发生在行程结束之后**：到达服务区 → 结束行程 → 开始充电。
   所以「这趟行程有没有去充电」**不能用时间窗关联**（`charges.date` 落在
   `drives.start_date..end_date` 之间），那条判据恒为 false。
   现在 `sqlDrives` 按里程关联：`|充电起始里程 − 行程结束里程| < 2 km`。
   取里程的路径是 `charging_processes.position_id → positions.odometer`
   （`charging_processes` **没有** `start_odo` 列），
   对面是 `drives.end_km`（`drives` 也**没有** `odometer_start/end` 列，
   `start_km`/`end_km` 本身就是里程表读数）。
8. **快慢充判定别用品牌**：本机 `charges.fast_charger_brand` 86.7% 是 `'<invalid>'`，
   判直流要看 `charger_phases`（直流为 NULL）+ `fast_charger_type`，
   且必须与 `sqlCharges.is_dc` 用同一条判据，否则两个接口会打架。
9. **锁车状态不在数据库里**：`locked` / `locked_at` 来自 Tesla Fleet API（`tesla.go` 的后台轮询），
   不是 TeslaMate 的表。没配 `TESLA_CLIENT_ID` / `TESLA_REFRESH_TOKEN` 时恒为 `null`（未知）——
   **别把 `null` 当成 `false`**，那会把「不知道」显示成「没锁」。
   `refresh_token` 是一次性的（刷新即轮换、有效期 3 个月），服务端会原子回写 `.env`，
   写失败只降级不崩。
10. **路线剖面（`route_profile`）的两个性能坑**：这条查询一次要扫几十万个 positions 采样点，
    所以 handler 里必须开事务 + 两个 `SET LOCAL`：
    - `work_mem = '128MB'`：默认 4MB 时排序会**溢写到磁盘**（27 MB external sort）→ 2609 ms，
      调大后 350 ms。
    - `plan_cache_mode = force_custom_plan`：PG 对同一个 prepared statement 执行 5 次后会切
      「通用计划」，那时优化器不知道数组里有哪些 drive_id，索引搜索次数从 200 涨到 **40000**
      → 3850 ms（慢 11 倍，而且**第 6 次调用才开始慢**，压测极易漏掉）。

## 构建与部署

```bash
docker compose build api && docker compose up -d api   # 重建
docker compose logs -f api                              # 每请求都有耗时日志
```

## 冒烟测试（改完必跑）

```bash
TOKEN=$(grep '^API_TOKEN=' ../.env | cut -d= -f2)
B=http://localhost:8090

curl -s $B/healthz                                                # 期望 {"status":"ok"}
curl -s $B/api/v1/cars | grep -o error                            # 期望 {"error":"token 无效"}
curl -s -H "Authorization: Bearer $TOKEN" $B/api/v1/cars/1/status | python -m json.tool | head
curl -s -o /tmp/m.png -w "%{http_code} %{content_type} %{size_download}\n" \
  -H "Authorization: Bearer $TOKEN" \
  "$B/api/v1/app/staticmap?points=113.86%2C22.58%3B113.8674%2C22.572459"
# 期望 200 image/png 数万字节；若是 502，看 body 里高德的 info/infocode
```

更多端点示例与字段契约：[`../docs/api-spec.md`](../docs/api-spec.md)。
