# 41 · 服务端 HTTP Gzip 中间件 —— 现状、收益、影响、风险与实施方案

> 日期：2026-12-29
> 状态：**已上线**（2026-12-30 部署：master `b5447a0` → `docker compose build api` → `up -d --force-recreate api`，App 号不动 196 / 0.188.0，验收见 §3 / §8）。⚠️ 就地订正：本行原写「**评估 + 方案**；尚未实施、未改任何服务端代码、未发版、未动线上容器」——那是 2026-12-29 落库时的事实（保留痕迹）；随后已实施（§8）并于 2026-12-30 部署上线。
> 前置：`docs/32` §4 阶段 3/4 之间的底座项；`docs/39` §1.1 四席评审（系统架构师 P0 = Gzip，其余三席 P2/P3）。
> 脱敏：不含 VIN、主机名、内网地址、令牌、口令、密钥与真实车名。

---

## 0. 一页结论

1. **现状：服务端没有任何压缩**。`api/main.go` 的处理器链只有 `recoverLogger(mux)`（main.go:279 / 286），全部 JSON 走 `json.NewEncoder(w).Encode(...)` 明文写出；仓库 `api/*.go` 里没有 `compress/gzip` / `Accept-Encoding` 任何引用。
2. **实测收益（线上 v0.254.0，2026-12-29 本机回环）**：挑 10 个 200 的 JSON 接口取样，原始合计 **148.0 KB**，gzip（Default/Optimal 档）后 **30.5 KB**，**总体减少 79.4%**。大列表最明显：`/drives?limit=50` 43,374→7,510（82.7%）、`/charges?limit=50` 53,737→8,493（84.2%）、`/charge_stats` 18,077→3,063（83.1%）、`/telemetry_state` 7,685→1,481（80.7%）；小响应（`/cars` 210 B、`/app/latest` 403 B）几乎无收益（≤4%）⇒ **要按体积阈值跳过**。
3. **对客户端零改动**：App 统一走 OkHttp 单例（`Api.kt` 2515 / 2528），代码里**没有**手动设 `Accept-Encoding` ⇒ OkHttp 自动带 `Accept-Encoding: gzip` 并**透明解压**；MCP（Python `requests`）同样自动协商与解压。⇒ 服务端开启即可生效，不需要发 App 版本。
4. **判断：值得做，低风险**。只用标准库 `compress/gzip`（**不加依赖**），预计新增 `api/gzip.go`（约 90 行）+ 单测约 6 条 + `main.go` 一行接线；不改任何业务 handler。建议**交 Gemini 多身份评审后另开分支实施**（见 §1、§5），不随本轮发版。（2026-12-30 订正：已实施并上线，见 §8。）
5. **不压缩的对象（明确排除）**：`/apk/`（`application/vnd.android.package-archive`，APK 本身是 zip）、`/app/staticmap` 与 `feedback` 截图（image/*）、以及任何小于阈值的响应。三者按 **Content-Type 白名单**（只压 `application/json`）自动排除。

---

## 1. Gemini 多身份评审

（见 §7；本节在评审完成后回填，**未回填即表示评审尚未进行**。）

---

## 2. 现状（代码证据）

| 位置 | 事实 |
|---|---|
| `api/main.go:277-283` | `http.Server{Handler: recoverLogger(mux)}`，`ReadTimeout 15s` / `WriteTimeout 30s`，**无压缩、无缓存头** |
| `api/main.go:286-298` | `recoverLogger` 只做 panic 兜底与访问日志，不包装 ResponseWriter |
| `api/handlers.go:3109`、`main.go:326` | JSON 响应 `Content-Type: application/json; charset=utf-8` |
| `api/*.go` 全量 grep | 无 `Flusher` / `Flush()` / `ServeContent` / `io.Copy` ⇒ **没有任何流式响应**，缓冲式压缩不会破坏实时性 |
| `api/apk_signed.go:95-119` | APK 下载设 `application/vnd.android.package-archive`（**已被压缩的 zip**） |
| `api/handlers.go:1467`、`feedback.go:602-610` | 静态图 / 截图是 `image/png` / `image/jpeg` 等（**已压缩**） |
| App `Api.kt:2515/2528` | 全局唯一 `OkHttpClient` 单例，未手动设置 `Accept-Encoding` ⇒ 自动协商 + 透明解压 |

## 3. 实测数据（线上 v0.254.0 · 2026-12-29 · `curl` 无 `Accept-Encoding` 取原文，本机 .NET `GZipStream Optimal` 估算压缩后体积）

| 接口 | 状态 | 原始 B | gzip B | 减少 |
|---|---|---|---|---|
| `/api/v1/cars` | 200 | 210 | 202 | 3.8% |
| `/api/v1/cars/1/status` | 200 | 4,035 | 1,680 | 58.4% |
| `/api/v1/cars/1/drives?limit=50` | 200 | 43,374 | 7,510 | 82.7% |
| `/api/v1/cars/1/charges?limit=50` | 200 | 53,737 | 8,493 | 84.2% |
| `/api/v1/cars/1/battery` | 200 | 16,823 | 4,638 | 72.4% |
| `/api/v1/cars/1/battery_analysis` | 200 | 5,665 | 2,911 | 48.6% |
| `/api/v1/cars/1/charge_stats` | 200 | 18,077 | 3,063 | 83.1% |
| `/api/v1/cars/1/energy_period?window=week` | 200 | 1,546 | 889 | 42.5% |
| `/api/v1/cars/1/telemetry_state` | 200 | 7,685 | 1,481 | 80.7% |
| `/api/v1/app/latest` | 200 | 403 | 395 | 2.0% |
| **合计（仅 200）** | | **151,555** | **31,262** | **79.4%** |

> 抽样里的 400（`telemetry_history` / `stats` 缺参数）与 503（`vehicle_snapshot` 车离线）是错误体（32~74 B），已从合计中剔除；它们更说明「小体要跳过」。
> 参照：`docs/36` 记录 App 前台流量约 **0.93 GB / 30 天**；按 79% 压缩率估，公网出口（Tailscale Funnel 跨境）月流量可从 ~0.93 GB 降到 ~0.2 GB 量级，同时大列表首屏等待时间受益（跨境 RTT 固定，字节数减少 5 倍）。**该月流量估算是按实测压缩率外推，未做真实计费回读。**
> ⚠️ **2026-12-30 上线后 Go 实测（本机 8090，`curl -w %{size_download}`）**：`/api/v1/cars/1/drives?limit=50` 明文 **43,361 B** → gzip **7,215 B（-83.4%）**；`/api/v1/cars/1/charge_stats` 明文 **17,828 B** → gzip **3,024 B（-83.0%）**；Sakura 入口 `/drives?limit=50` 同为 gzip **7,215 B**（`Transfer-Encoding: chunked`）；小响应 `/app/latest` 340 B、`/cars` 210 B 跳过压缩；非 JSON（APK）不压。以下 2026-12-29 表格为 .NET 估算，口径保留。
> ⚠️ **2026-12-29 Gemini 评审就地订正**：上句「0.93 GB → ~0.2 GB」的外推**过于乐观** —— 79.4% 被 43 KB / 53 KB 的 50 条大列表拉高，真实前台流量混有高频小包（`/status` 仅降 58.4%）、静态图 `/app/staticmap` 与 `/apk/`（均不压）⇒ 只能说「**大列表收益最高（80%+）**，整月降幅取决于小包与图片占比」，不要再引用「0.2 GB」这个数。另：本表压缩后体积是 .NET `GZipStream Optimal` 估算，线上是 Go `compress/gzip`，**实施后须以 Go 实测字节为准**。

## 4. 影响与风险

| 项 | 评估 |
|---|---|
| App / MCP 兼容 | OkHttp 与 Python `requests` 均自动协商 + 透明解压，**无需改客户端**；`curl` 需加 `--compressed`（不影响线上功能，只影响手测脚本） |
| 正确性要点 | ① 只在请求头含 `gzip` 时压缩；② 未压缩路径也回 `Vary: Accept-Encoding`（防缓存串版本；当前无 CDN 缓存，属正确性兜底）；③ 压缩时**删除 handler 可能设过的 `Content-Length`**（否则长度不符 ⇒ 客户端截断/报错）；④ 保留 `WriteHeader` 状态码（4xx/5xx 的 JSON 小体会被阈值跳过，原样输出） |
| 不压缩 | 按 `Content-Type` 白名单：只压 `application/json`（近似 `strings.Contains(ct, "json")`）；二进制/图片/APK 自动跳过；再按体积阈值（见下）跳过小体 |
| 流式 | `api/*.go` 无 Flusher / `ServeContent` / `io.Copy`（§2 已核实）⇒ 缓冲压缩不会破坏任何端点；若未来加 SSE 需在此中间件显式放行 |
| 性能 | 单次压缩 10~50 KB JSON 在毫秒级；单用户系统，CPU 可忽略；压缩池 `sync.Pool` 可省可不省（Ponytail：先不加，等有压力再加） |
| 安全 | 响应体不含与攻击者输入混排的秘密（Token 在请求头、响应仅车况数据），BREACH 类不适用；`/apk/`、截图不压 |
| 回滚 | 中间件挂在 `recoverLogger` 内层/外层一行；回滚 = 还原镜像标签（发版前打 `teslamate-api:rollback-pre-*`），无数据迁移、无 schema 变更 |

## 5. 实施方案（另开分支 `feat/gzip-middleware`，不合 master、不发版）⚠️ 已订正：分支已合入 master（`b5447a0`）并部署上线（2026-12-30，见 §8）

1. **新文件 `api/gzip.go`**（只用标准库 `compress/gzip`）—— **以下为 2026-12-29 评审就地订正后的版本**（原草案写「WriteHeader 时判断 Content-Type、超过阈值再删 Content-Length、只在压缩时设 Vary」，被两席点出三处硬伤，见 §7）：
   - **延迟写头**：包装 `http.ResponseWriter` 时，`WriteHeader(code)` **只记录状态码与头、不向下调用底层 `WriteHeader`**；直到「缓冲超过阈值决定压缩」或「handler 正常结束且 ≤ 阈值决定明文」时，才真正向下写头（Go 里底层 `WriteHeader` 一旦调用，之后再删 `Content-Length`/加 `Content-Encoding` 会被静默忽略 ⇒ 会发出无标头的压缩乱码）。handler 不显式调 `WriteHeader`（`json.NewEncoder().Encode` 走隐式 200）时走同一懒初始化路径。
   - **判定**：`Content-Type` 含 `json` 才可能压缩；非 JSON（图片/APK 等）、已有 `Content-Encoding`、状态 204/304、`HEAD` ⇒ 透传不压。阈值 **1024 B**（依据：`/cars` 210 B、`/app/latest` 403 B 已接近无收益；真正可能负压缩的是 §3 表格外被剔除的 32~74 B 错误体 —— 原草案写「见 §3 负压缩行」有误，就地订正）。
   - **`Vary` 口径统一**（原草案 §4 与 §5 自相矛盾，现以 §4 为准）：**所有 JSON 响应**（无论本次是否压缩、客户端是否带 gzip）都用 `Header().Add("Vary", "Accept-Encoding")`。
   - **`Accept-Encoding` 按 token 解析**：按逗号拆分，`gzip` 且 `q` 不为 0 才算支持（`gzip;q=0` = 明确拒绝 ⇒ 不压）。
   - **缓冲超过阈值** ⇒ 删除 `Content-Length`、设 `Content-Encoding: gzip`、`Header().Add("Vary", ...)`，向下写头并建 `gzip.Writer` 写出缓冲后继续流式写；`handler` 正常结束仍 ≤ 阈值 ⇒ 原样明文写出。
   - **panic 安全**：记录「正常完成」标志，**只在 handler 正常返回时**刷出缓冲与 `gzip.Writer.Close()`；handler panic 时不刷半截缓冲，让外层 `recoverLogger` 完整接管写成 500。
   - **接口透传**：实现 `Unwrap() http.ResponseWriter`；缓冲期若被 `Flush()` ⇒ 立即按明文提交（不等阈值）；压缩后 `Flush` 转发给 `gzip.Writer`。
2. **`api/main.go` 一行接线**：`Handler: recoverLogger(gzipMiddleware(mux))`（压缩在日志/panic 内层，访问日志仍只打一次）。
3. **单测 `api/gzip_test.go`**（`httptest` + 纯标准库）：
   - JSON > 1 KB + `Accept-Encoding: gzip` ⇒ `Content-Encoding: gzip`、`Vary` 含 `Accept-Encoding`、无错误 `Content-Length`、解压后字节**逐字节等于**原文；
   - 不带 `gzip` ⇒ 明文、无 `Content-Encoding`；
   - JSON < 1 KB ⇒ 明文（阈值跳过）；
   - 非 JSON（`image/png` / APK 类型）⇒ 明文；
   - 4xx JSON 错误体 ⇒ 明文（小体跳过）且状态码保留；
   - handler 显式设过 `Content-Length` ⇒ 压缩时该头被删（或未被写成错值）；
   - **评审增补 4 条**：① `Accept-Encoding: gzip;q=0` 不压缩；② 未带 gzip 的 JSON 响应仍返回 `Vary: Accept-Encoding`；③ handler 先设 `Content-Length` 且**不显式调 `WriteHeader`**直接写 >1 KB JSON 时，最终头含 `Content-Encoding: gzip` 且无错值 `Content-Length`；④ 内层 handler 写少量字节后 **panic**，外层 `recoverLogger` 仍返回 500（不泄露半截 200）。
4. **验证**：`docker run --rm ... go test ./...`、`gofmt -l .` 空、`server-gates.sh`、`smoke.sh`（本机起容器或仅静态检查）；**负向探针**：在隔离副本里把阈值改错 / 去掉 `Delete("Content-Length")` ⇒ 对应单测必须精确报红。
5. **上线验收（留到允许发版的那一轮）**：`curl -H 'Accept-Encoding: gzip' -o /dev/null -w '%{size_download}' ...` 对比实测字节数下降；模拟器复核记录页/用量页正常加载；回滚标签预打。

## 6. 未决/待定

- 阈值取 1024 B 还是 512 B：按 §3 实测，512 B 时 `/app/latest`(403) 仍跳过、`/energy_period`(1546) 已压 ⇒ 两者都可；方案取 **1024 B**（更保守，只压真正有收益的）。
- 是否需要环境变量开关：**不加**（单用户自用，回滚靠镜像标签即可；加开关 = 多一条没人测的分支）。
- 评审后已核实的信息缺口（2026-12-29）：① `api/` 全量 grep **无 ETag / If-None-Match** ⇒ 无强 ETag 降级问题；② 脚本调用方（`scripts/funnel-public-entry.ps1` 用 `curl.exe` 不带 `--compressed`、`smoke.sh` 等）不带 `Accept-Encoding` ⇒ 不压缩照旧可用；Python `requests` / PowerShell 7 自动协商解压；③ 经公网入口实测（`curl -H 'Accept-Encoding: gzip'` 到 Tailscale Funnel）：响应 `HTTP/1.1 200` + `Transfer-Encoding: chunked`，**无 `Content-Encoding`、无 `Vary`、无 `Server`** ⇒ Funnel 当前不做压缩、不注入压缩头（中间件上线后仍须复验 Funnel 下的 `Content-Encoding` 与解压正确性）。

## 7. Gemini 评审记录（2026-12-29）

- 模式：网页版 Gemini · 任务模式 · 更深入的分析 Neon（Neon checked）；共享锁 `gemini-browser.lock` 串行（已释放）；Edge 保持登录。
- 材料包（原文打包，脱敏）：`gemini-neon-package-gzip-stage3-20261229-1501.md`（任务 artifacts，24045 字节；含 docs/41 与 docs/42 全文）。
- 同一包分别请两个身份独立评审（各自独立对话，复用既有专属对话）：

| 身份 | key | 对话 | 新建/复用 | 回答原文（任务 artifacts） |
|---|---|---|---|---|
| 系统架构师 | `teslamate/系统架构师` | https://gemini.google.com/app/14f8fe79c071b3ef | 复用（第 3 轮，含前轮上下文） | `20261229-architect-answer.md`（5606 字） |
| 挑剔车主 | `teslamate/挑剔车主` | https://gemini.google.com/app/dd8276fe8b3af0ca | 复用（第 5 轮，含前轮上下文） | `20261229-picky-owner-answer.md`（3803 字） |

### 7.1 两席结论与采纳

- **两席都赞成做**：架构师「方案方向成立、投入产出比高（标准库零依赖）…同意另开 feat/gzip-middleware 分支实施」；挑剔车主「赞成做，风险低、对 App 零改动…蜂窝弱网/跨境链路下大列表体感提速」。
- **必改项（已就地订正到 §5）**：
  1. **延迟写头**：缓冲型中间件不能先把 `WriteHeader` 透传到底层（否则后续删 `Content-Length` / 加 `Content-Encoding` 被静默忽略 ⇒ 无标头压缩乱码）；
  2. **panic 安全**：仅正常完成才刷缓冲，panic 留给外层 `recoverLogger` 写 500；
  3. **`Accept-Encoding` 按 token 解析**（`gzip;q=0` 不得压）；
  4. **`Vary: Accept-Encoding` 统一**：JSON 响应无论是否压缩都加（去掉原 §5 的「简化」写法，该简化被两席同时指出与 §4 矛盾）；
  5. 修正 §5 引用的「§3 负压缩行」（不存在；小接口是微弱正压缩，真正可能变大的是 32~74 B 错误体）；
  6. **信息缺口补核**：ETag（无）、脚本调用方（不带 gzip 头）、公网入口 Funnel（实测不压缩，上线后复验透传）；
  7. 单测增补 4 条边界（q=0 / 未压缩 JSON 也回 Vary / 隐式 200 且显式设过 Content-Length / handler panic 后仍 500）。
- **未采纳 / 保留**：`sync.Pool` 仍不加（架构师认可「单用户先不加」的取舍，前提是单测确认 `gzip.Writer` 正确 `Close()`）；月流量外推不采用「0.93→0.2 GB」，改为只陈述「大列表收益最高（80%+）」。
- **实施后注意**：评审约定「.NET 估算 ≠ Go 实测 ⇒ 发版验收按 Go / Funnel 实测字节回读更新本节」。

## 8. 实施记录（2026-12-29）

- 分支 `feat/gzip-middleware`（commit `6ee657e`），基于 master `a5212a6`：新增 `api/gzip.go`、`api/gzip_test.go`（9 个测试函数），`api/main.go` 一行接线 `recoverLogger(gzipMiddleware(mux))`。
- 设计要点全部按 §7 评审订正版落代码（延迟写头 / panic 不刷缓冲 / `gzip;q=0` 拒绝 / JSON 统一 `Vary` / 删 `Content-Length` / 1024 B 阈值 / 非 JSON 不压 / `Unwrap` + `Flush`）。
- 验证：`gofmt -l .` 空、`go vet ./...` 过、`go test ./...` ok（`TestGzip*` 9 个全过）、`scripts/server-gates.sh` 10 过 / 0 败。
- 负向探针：把 `h.Del("Content-Length")` 注释掉 ⇒ `TestGzipMiddlewareRemovesContentLength` 精确报红（实得 `5112`）⇒ 已还原。
- **状态**：分支已提交、**未合并 master、未构建/重建容器、未发版、未 push 分支**（按要求不影响线上）。上线前还需：合并 → `docker compose build api` → `up -d --force-recreate api` → 经 Funnel 实测 `Content-Encoding` / 字节数（Go 实际压缩率）并更新 §3 / §7。
- **2026-12-30 更新**：已 `--no-ff` 合入 master（`b5447a0`）并 push origin；合并结果上服务端闸门 10/0、客户端闸门 60/0、`gofmt -l` 空、`go vet` / `go test ./...` 通过（`TestGzip*` 9 条全过）。**仍未构建/重建容器、未部署、未发版** ⇒ 线上继续运行 App 196 / 0.188.0 的无 gzip 镜像；上线验收留到下一次发版。⚠️ **2026-12-30 订正**：该安排已被本轮部署取代（保留原文痕迹）—— 2026-12-30 已构建并 `up -d --force-recreate api` 上线（不改 App 号、不发 App 包）：回滚标签 `teslamate-api:rollback-pre-gzip-20261230`（旧镜像 `6b82e6219816`），`compose.yaml` / `.env` 未改；上线前 `server-gates 10/0`、`client-gates 60/0`、`go test ./...` ok，上线后 `verify-release.sh` 通过、`smoke.sh 61/0`；本机 8090 与 Sakura 入口 `/app/latest` 仍 196 / 0.188.0、`/healthz` ok；大 JSON 返回 `Content-Encoding: gzip` 且 `Vary: Accept-Encoding`（字节数见 §3），不带 `Accept-Encoding` 不压，小响应 / 非 JSON 不压，Python `requests` 透明解压正常。**回滚**：`docker tag teslamate-api:rollback-pre-gzip-20261230 teslamate-api:latest` → `docker compose up -d --force-recreate api` → `bash scripts/verify-release.sh`。
