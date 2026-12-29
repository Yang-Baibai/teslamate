# 37 · SakuraFrp 免费档国内入口接入与验证（毛豆车况）

> 日期：2026-12-27 ｜ 任务：在 SakuraFrp 面板建隧道 + 绑 nyat.app 子域 + 本机 frpc 常驻 + 外网验证
> ⚠️ 本文件在仓库内，子域/UID/运行 ID/隧道 ID/远程端口/节点解析信息/Tailscale IP/真机序列号已脱敏为占位符；实际地址见私有 artifacts 同名报告（勿公开分享）。
> 状态：**2026-12-27 上线灰度 → 2026-12-29 起为 App 默认公网入口**（App 195 / 0.187.0）；Tailscale Funnel 全程保留作回退与 Tesla 公钥/8443 遥测。⚠️ 原写「已上线（灰度观察期）；App 的服务器地址暂未切换」（2026-12-27）已就地订正（见 §7）。
> 红线遵守：访问密钥只写进仓库外的 `%LOCALAPPDATA%\SakuraFrp\.env`（已配置，不回显）；未写入仓库 / artifacts / 报告 / 日志；未改路由器 / 光猫 / 电信网关 / 系统网络 / Tailscale Funnel / 其它容器与定时任务；未对外分享地址。
> 关联：`docs/36-SakuraFrp免费档可行性核实.md`（§4 步骤、§5.2 验收判据、§5.3 回退）

## 0. 结论（先看这里）

- **隧道 + 子域 + frpc 常驻全部完成**：隧道 #<隧道ID>（TCP，节点 东莞双线PLUS2，本地 127.0.0.1:8090，远程 <远程端口>，自动 HTTPS=自动）绑定子域 `<子域>.nyat.app`，完整地址 **`https://<子域>.nyat.app:<远程端口>`**（私有地址，勿公开分享）。
- **外网验证通过**：`/healthz` 200、`/api/v1/cars/1/status` 200、`/api/v1/app/latest` 200（无令牌 401）；`apk_url` 为 `https://<子域>.nyat.app:<远程端口>/apk/<APK 文件名>?...`（**https 且端口完整**），签名 APK 下载 200。
- **TLS 受信**：TLS 1.3；叶证书 `CN=*.<子域>.nyat.app`（SAN 含 `*.<子域>.nyat.app`、`<子域>.nyat.app`），签发者 ZeroSSL RSA DV SSL CA 2，根 Sectigo Public Server Authentication Root R46，`Verify return code: 0 (ok)`，有效期 2026-12-27 → 2027-03-27；小米 14 系统 CA 库（/apex/com.android.conscrypt/cacerts 与 /system/etc/security/cacerts）均含该根（`e071171e.0`）⇒ Android/OkHttp 默认可信。
- **性能实测（本机家宽上午，经公网域名到节点）**：`/healthz` 10 次 avg 75.2 ms（min 51 / max 231.6）；`/status` 5 次 avg 75.5 ms（min 65.4 / max 85.1）；APK 19,253,742 B / 13.91 s = **1.32 MiB/s（≈10.6 Mibit/s）**，与 10 Mibps 限速一致。
- **未做（2026-12-29 订正）**：手机蜂窝 + 晚高峰**定量**拨测仍未做（仅车主口头反馈「最近这两天用的都很稳定」）；App 服务器地址切换**已完成**（2026-12-29，见 §7）。

## 1. 隧道配置摘要（SakuraFrp 面板，车主账号 / 普通用户）

| 项 | 值 |
| --- | --- |
| 隧道 ID / 名称 | `<隧道ID>` / `<隧道名称>` |
| 备注 | 毛豆车况只读 API |
| 类型 | TCP（+ 自动 HTTPS = 自动 ⇒ 免 ICP 备案路径） |
| 节点 | 东莞双线PLUS2（双线，DNS 分流；frpc 经节点域名连接） |
| 本地 IP:端口 | 留空 = `127.0.0.1` : `8090`（宿主 `teslamate-api-1` 容器映射 0.0.0.0:8090） |
| 远程端口 | `<远程端口>`（面板自动分配，≥10240） |
| 自动 HTTPS | 自动（frpc 从服务端加载证书；面板选「自动」时的确认提示已确认） |
| 访问密码 / 访问认证 | 留空 / 未启用（App 无法过浏览器认证页） |
| 子域绑定 | `<子域>.nyat.app`（申请 UID 前缀 `<子域>.nyat.app` → 绑定第一段前缀 `<前缀>`；下一段留空） |
| 完整访问地址 | `https://<子域>.nyat.app:<远程端口>` |
| DNS | `<子域>.nyat.app` CNAME → `<节点域名>` → 解析 IP `<节点解析 IP>` |
| 免费档额度现状 | 隧道 1/2；可用流量 9.9 GiB（今日已签到，累计签到 1 天 / 累计获得 4.9 GiB）；限速 10 Mibit/s |

> 创建时面板弹出「公开游戏服务器穿透限制警告」：本隧道为只读 HTTP API、非公开游戏服务器，按提示确认「符合要求，继续创建」。

## 2. frpc 运行方式与常驻

- **方式**：Docker 官方镜像 `natfrp.com/frpc`（v0.51.0-sakura-15.1），未装 SakuraLauncher / 未装 GUI 启动器（`artifacts/prepared/SakuraLauncher-3.2.0.2.exe` 保持未运行）。
- **容器**：`sakurafrp-frpc`，`network_mode: host`（Docker Desktop 29.5.3 实测容器内可直连宿主 `127.0.0.1:8090`，`/healthz` 返回 `{"status":"ok"}`），`restart: always`，`TZ=Asia/Shanghai`，启动参数 `--disable_log_color -f ${SAKURA_TOKEN}:${SAKURA_TUNNEL_ID}`。
- **配置文件位置（仓库外）**：`%LOCALAPPDATA%\SakuraFrp\compose.yaml` + `%LOCALAPPDATA%\SakuraFrp\.env`；访问密钥**只**在 `.env`（已配置，不回显）；`compose.yaml` 里不含密钥。
- **常驻办法**：Docker Desktop 登录自启（`HKCU\...\Run` 有 `Docker Desktop` 项）+ 容器 `restart: always` ⇒ 登录后 Docker 启动即自动拉起 frpc；实测容器崩溃/重启策略 `restart=always`、`net=host`。
- **与现有服务**：独立容器、独立 compose 文件，不在 teslamate compose 项目内；未动任何其它容器 / 定时任务 / 网络设置。
- **frpc 日志关键行（已把令牌替换为 ***）**：
  - `frpc version: 0.51.0-sakura-15.1`
  - `连接节点成功, 运行 ID [<运行ID>]`
  - `限速已更新: 10 Mibit/s`
  - `已从服务器为 <子域>.nyat.app 加载证书 [CN = *.<子域>.nyat.app, 2026-12-27 - 2027-03-27]`
  - `TCP 隧道启动成功` / `使用 >><子域>.nyat.app:<远程端口><< 连接你的隧道`
  - 运行 6 分钟窗口内 `[E]` 错误行数 = 0。

## 3. 验证证据（2026-12-27 11:00–11:06 CST，本机 → 公网域名 → 节点 → 隧道 → 127.0.0.1:8090）

### 3.1 基础可达性

| 检查 | 结果 |
| --- | --- |
| DNS | `<子域>.nyat.app CNAME <节点域名>`（A 解析到 <节点解析 IP>） |
| `GET https://<子域>.nyat.app:<远程端口>/healthz` | **HTTP 200**，响应 `{"status":"ok"}`（16 B）；dns 52 ms / tcp 61 ms / tls 494 ms / ttfb 516 ms / total 516 ms（首次含完整 TLS 握手） |
| 无令牌 `GET /api/v1/app/latest` | **401**（鉴权生效） |

### 3.2 真实只读接口

| 接口 | 结果 |
| --- | --- |
| `GET /api/v1/cars/1/status`（Bearer） | HTTP 200；5 次耗时 65.4 / 75.5 / 85.1 ms（min/avg/max） |
| `GET /api/v1/app/latest`（Bearer） | HTTP 200；`version_code=190`、`version_name=0.182.0`；`apk_url=https://<子域>.nyat.app:<远程端口>/apk/<APK 文件名>?exp=…&sig=…`（**https、端口 <远程端口> 完整**，签名参数存在） |

### 3.3 TLS 证书链

- 协议/套件：**TLSv1.3** / TLS_AES_128_GCM_SHA256。
- 叶证书：`subject=CN=*.<子域>.nyat.app`；SAN：`DNS:*.<子域>.nyat.app, DNS:<子域>.nyat.app`；`notBefore=Dec 27 00:00:00 2026 GMT`，`notAfter=Mar 27 23:59:59 2027 GMT`（90 天）。
- 链：叶 → `ZeroSSL RSA DV SSL CA 2`（C=AT, O=ZeroSSL GmbH）→ `Sectigo Public Server Authentication Root R46`（C=GB, O=Sectigo Limited）。
- `openssl s_client` 校验：`Verify return code: 0 (ok)`。
- **Android/OkHttp 信任**：小米 14（adb <真机序列号>）系统 CA 库 `/apex/com.android.conscrypt/cacerts/` 与 `/system/etc/security/cacerts/` 均存在 `e071171e.0`（= 根证书 Sectigo R46 的 subject_hash_old）；OkHttp 默认走系统信任链 ⇒ 受信。
- 备注：实际签发者为 **ZeroSSL**（docs/36 当时按根域实测写的是 Let's Encrypt 预期；实际以 ZeroSSL 为准，链同样受 Android 信任）。

### 3.4 延迟与吞吐

| 测试 | 样本 | 结果 |
| --- | --- | --- |
| `/healthz` 连续请求 | 10 次 | min 51 ms / **avg 75.2 ms** / max 231.6 ms |
| `/api/v1/cars/1/status` | 5 次 | min 65.4 ms / **avg 75.5 ms** / max 85.1 ms |
| APK 下载（签名 URL，流到 NUL 不落盘） | 1 次 | HTTP 200；**19,253,742 B / 13.908 s = 1,384,375 B/s ≈ 1.32 MiB/s ≈ 10.6 Mibit/s**（10 Mibps 限速符合预期；19 MB APK 远低于 15 分钟签名有效期） |

### 3.5 容器 / 面板

- `docker ps`：`sakurafrp-frpc | Up | natfrp.com/frpc`；`restart=always`、`net=host`。
- 面板隧道列表：`1 / 2`，`<隧道ID> 毛豆车况只读 API (<隧道名称>) TCP <远程端口> 东莞双线PLUS2`；子域绑定列表 1 条：`#<隧道ID> → <子域>.nyat.app`。
- Tailscale Funnel 未动：`<Tailscale IP>:443` / `[fd7a:...]:443` 仍由原 PID 26844 监听。

## 4. 7 天晚高峰手机蜂窝拨测方法（待车主常用手机执行）

**设备**：车主平时有流量的手机（**不要用小米 14**——它没有移动网络，只能 Wi‑Fi）。测前**关闭 Wi‑Fi**，只走蜂窝。

**每天 19:00–22:30 测 3 次**（间隔 ≥30 分钟），连续 7 天（至少覆盖 5 个工作日 + 1 个周末）：

1. **App 连接测试**：设置 → 服务器地址填 `https://<子域>.nyat.app:<远程端口>`（令牌不变）→ 点测试连接；打开车况 / 记录 / 用量三页。记录：是否成功、首屏耗时（秒）、失败次数、是否出现证书警告。
2. **写操作（可选 1 次/天）**：车控页做一次只读安全的小操作（如闪灯/鸣笛，按可用项），记录是否一次成功（空闲后首个写请求可能因连接回收失败一次，重试即可；若每天必败则记录）。
3. **延迟测量**（任选其一）：
   - 手机浏览器开 `https://<子域>.nyat.app:<远程端口>/healthz` 看是否秒开（不能作为精确数值）；
   - 更准：用手机上的网络工具 / 另一台设备热点共享抓包，或让 Bunny 用手机 USB 共享网络（若支持）在电脑上跑 `curl.exe -w` 对 `/healthz` 连测 10 次取 P50/P95。
   - 记录：每次 10 个样本的 P50 / P95（ms）与成功率。
4. **APK 更新**：App 内检查更新 → 下载一次（约 19 MB），记录耗时（目标 <60 s）与安装校验是否通过。
5. **流量**：每天在 SakuraFrp 面板「首页 → 用量统计」记当日流量（GiB）；7 天累计反推月耗（目标 <2.5 GiB；单日 >500 MiB 需排查）。注意免费档 5 GiB/月 + 每日签到。
6. **证书**：第 1 / 4 / 7 天各看一次证书剩余有效期（当前到期 2027-03-27；观察自动续期是否正常）。
7. **记录模板**：

| 日期 | 时段 | 测次 | 连接成功 | 首屏耗时 | /healthz P50/P95 | 写操作 | 失败/备注 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 12-27 | 19:30 | 1 |  |  |  |  |  |

**验收判据（docs/36 §5.2）**：蜂窝晚高峰 `/status` 等常规接口 P50 < 150 ms、P95 < 500 ms，不触发 15 s 连接超时；7 天请求成功率 ≥ 99%、无连续 3 次以上轮询失败；车控写操作不因连接重置报错；OkHttp 原生信任链直接通过（当前已验证系统根存在）；`apk_url` https 且端口完整（已验证）；19 MB APK 蜂窝下 60 秒内下载；7 天实测反推月耗 < 2.5 GiB。

## 5. 回退与清理

- **立即停隧道（30 秒）**：
  ```powershell
  docker compose -f "$env:LOCALAPPDATA\SakuraFrp\compose.yaml" down
  ```
  或 `docker stop sakurafrp-frpc`（容器 restart=always ⇒ 停掉后不会被自动拉起，除非手动 start）。App 若已切到新地址，把服务器地址改回 Tailscale Funnel 地址（令牌不变）；**Funnel 全程保留，无需恢复**。
- **彻底清理**：
  1. 删除本地目录 `%LOCALAPPDATA%\SakuraFrp\`（含 `.env` 里的访问密钥；用可恢复删除 / 安全擦除，勿留在回收站外明文）；
  2. 面板「子域绑定」删除 `<子域>.nyat.app` 绑定（可选）；「隧道列表」删除隧道 #<隧道ID>（可选，释放 1 条免费额度）；
  3. 未装 SakuraLauncher，无需卸载；未改路由器/光猫/网关/系统网络/Tailscale，无需回滚网络配置。
- **访问密钥疑似泄露**：到 https://www.natfrp.com/user/profile 重置访问密钥 → 更新 `%LOCALAPPDATA%\SakuraFrp\.env` → `docker compose -f ... up -d --force-recreate`。
- **回退触发**（docs/36 §5.3）：连续 2 个晚高峰蜂窝明显卡顿/丢包/超时；证书续期失败/校验异常；`nyat.app` 在蜂窝解析异常/被拦截；单日异常流量 >500 MiB；免费档规则收紧影响使用。

## 6. 未做 / 未验证 / 注意

- **未做（2026-12-29 订正）**：手机蜂窝晚高峰定量拨测（需车主常用手机）；面板删除/修改操作；未对外分享地址。App 服务器地址切换已于 2026-12-29 完成（见 §7）。
- **未改**：Tailscale Funnel（443 仍 PID 26844 监听）、路由器/光猫/电信网关/系统网络、其它容器与定时任务、teslamate compose 项目。
- **注意**：
  - 免费节点官方明确「特定日期区间可能长期超载、晚高峰不保障体验」⇒ 7 天观察后再决定是否切 App 地址或换另一条免费节点/回退。
  - 节点「东莞双线PLUS2」为双线 DNS 分流，需通过节点域名连接（frpc 自动处理，勿用节点 IP 直连）。
  - 证书实际由 ZeroSSL 签发（非 Let's Encrypt），根 Sectigo R46 已在小米 14 系统信任库核对；到期前观察自动续期。
  - `/healthz` 免鉴权暴露（按现状），后续可考虑限流；API 仍靠 Bearer，无令牌 401 已验证。
  - 访问密钥位置：`%LOCALAPPDATA%\SakuraFrp\.env`（已配置，见路径，不回显）；不要把它复制进仓库/聊天/截图。

## 7. 2026-12-29 切换为 App 默认入口（App 195 / 0.187.0 · 服务端 v0.255.0）

### 7.1 判定依据与缺口

- 按 docs/36 §5.2：车主 2026-12-29 09:41 反馈「最近这两天用的都很稳定」→ 判为通过并切换默认入口。
- 本机只读复核（2026-12-29）：frpc 容器 Up 2 days（`restart: always`）；经 `https://<子域>.nyat.app:<远程端口>`：`/healthz` 200（55–135 ms）；`/api/v1/app/latest` 200（`version_code=194`、`apk_url` scheme=https、host `*.nyat.app`、端口完整、有签名）；`/api/v1/cars/1/status` 5 次 200（68–79 ms；本机直连基线 16–29 ms）。
- ⚠️ 缺口如实记录：没有手机蜂窝晚高峰 P50/P95 定量数据、没有 7 天成功率/流量统计、APK 蜂窝下载耗时未记 ⇒ 本次切换依据是「车主实际使用反馈 + 本机多日运行/只读复核」，不是完整的 7 天定量拨测。

### 7.2 切换方式（只改 App 默认入口，服务端零改动）

- 默认地址不写进公开仓库：构建机 `app-android/local.properties`（gitignored）里 `teslamate.defaultServerUrl=https://<子域>.nyat.app:<远程端口>` → `build.gradle.kts` 注入 `BuildConfig.DEFAULT_SERVER_URL`；公开仓库缺省空串（自建行为不变）。
- 已装设备首次启动一次性迁移：只迁 `*.ts.net` 旧默认地址；迁移后置 `default_entry_migrated_v1=true`（`saveSettings` 也置位）⇒ 手工改回 Funnel 不会被再次覆盖；局域网/其它地址不动。
- 未改：Funnel（443 路径挂载 + 8443 遥测 + 公钥）、Tesla 遥测配置、SakuraFrp compose/容器、数据库与 API 代码。

### 7.3 验证证据（2026-12-29）

- JVM 单测 `DefaultServerEntryTest` 7/7 通过；客户端闸门 60 过 / 0 败。
- 小米 14 真机（已存旧 Funnel 地址）：安装 195 首次启动后地址自动变为 `https://<子域>.nyat.app:<远程端口>`，令牌保留，车况页数据正常加载（已上锁 / 电量 47% / 行驶中）。
- 模拟器（已存局域网地址 `http://<LAN>:8090`）：升级启动后地址不变，仅置迁移标记。
- 迁移标记 `default_entry_migrated_v1` 已出现在模拟器与真机的 preferences 中。

### 7.4 回退（不想要 / 后续不达标）

1. `docker stop sakurafrp-frpc`（`restart: always` ⇒ 长期停用再加 `docker update --restart=no sakurafrp-frpc`）。
2. App → 设置 → 服务器地址改回 `https://<Tailscale 主机名>.ts.net` → 测试连接 → 保存（令牌不变；保存会置位 `default_entry_migrated_v1`，不会被再次自动迁走）。
3. Funnel 与 Tesla 公钥/8443 遥测全程未动，无需恢复。
