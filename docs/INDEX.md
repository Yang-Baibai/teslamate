# 项目索引（teslamate · 自托管车况系统）

> **这份文档是给「刚接手 / 换了 agent / 隔了很久回来」的人看的**：
> 读完这一页，你就知道**东西在哪、怎么跑、哪些规矩不能破**。
>
> ⚠️ **维护规则**：新增目录、新增工作流、文件改名 ⇒ **回来更新这一页**。
> 否则索引本身就会过期 —— 而一份过期的索引比没有更坏（它会让人信错）。

---

## 0. 这是什么

把三样东西拼成一套**只给自己用**的车况系统：

```
TeslaMate（开源采集）→ PostgreSQL → 自写 Go API → 自写 Android App
                            ↓                  ↓
                     Fleet Telemetry      Hermes → 飞书 / 微信
```

- 车端数据由 **TeslaMate** 落库；车控走 Tesla 官方 `vehicle-command` sidecar。
- **判定口径只有服务端一处** —— App 与 Hermes/MCP 都只读服务端结果，
  绝不在客户端各算一套阈值（详见 §6）。
- 这不是给多租户用的产品：**一个车主、一台车、一套自托管后端**（远程访问：App 默认公网入口 = SakuraFrp 免费档（2026-12-29 起，App 195+ 构建时注入默认地址，见 docs/37 §7），Tailscale Funnel 保留为回退入口与 Tesla 公钥/8443 遥测（手机均无需装额外 App）；IPv6 直连等网关口令、未启用，见 [docs/29](29-独立远程访问方案.md) §13 / §13.7）。
- ⚠️ **本项目明确不做适老化 / 无障碍**（2026-11-13 起，用户明确指示）⇒
  不新增任何以无障碍为目标的改动；已有的适配**保留但不投入**；**200% 字号不再算「系统级项」**。
  详见 AGENTS.md 的「明确不做的事」那一节与 ADR #76。

---

## 1. 目录地图

| 路径 | 是什么 | 先看这几个文件 |
|---|---|---|
| `api/` | **Go 服务**（唯一的判定与聚合层） | `main.go`（路由表）· `handlers.go`（端点）· `models.go`（响应结构）· `queries.go`（SQL）· `alerts.go`（阈值判定）· `thresholds.go`（**阈值可配置**：默认值 ＋ 服务端表里的覆盖；v0.241.0 起 **10 项**、支持批量写入 · ADR #155）· `vehicle_safety.go` + `telemetry_vehicle.go`（车窗/车门/哨兵）· `battery_decay.go`（电池衰减）· `battery_analysis.go`（**电池深度分析 v1**：服务端分节结论 + 状态枚举，阶段 2）· `battery_high_soc.go`（**电池深度分析 v1.1**：高电量静置分节，阶段 2 非遥测补齐）· `charge_outcome.go`（充电结局）· `charge_brief.go`（充电简报：服务端渲染好的标题+正文）· `tesla_command.go`（车控）· `feedback.go`（用户反馈 + 截图） |
| `app-android/` | **Android App**（Compose，Kotlin） | `Api.kt`（所有 HTTP 与数据类）· `ui/AppRoot.kt`（导航与 App 级状态）· `ui/StatusScreen.kt`（车况页）· `ui/RecordsScreen.kt` · `ui/ChargeListPage.kt`（充电列表页）· `ui/ChargeComponents.kt`（充电/行程组件，**没有顶层屏**）· `ui/StatsScreen.kt`（用量页）· `ui/BatteryDetailScreen.kt`（电池深度分析详情页，从车况页电池卡进入）· `ui/SettingsScreen.kt`（设置 + 大部分二级页）· `ui/ThresholdsPage.kt`（设置页「告警阈值」二级页 · 阶段④第 2 轮）· `ui/Theme.kt`（颜色/字阶令牌）· `ui/Motion.kt`（动效令牌）· `ui/Widgets.kt`（共用组件） |
| `mcp/` | **MCP 服务**（给 Hermes / minimaxcode / 任意 agent 用的工具集） | `teslamate_mcp.py`（**31 个工具 ＋ 3 个 resources ＋ 双传输**）· `check_tool_fields.py`（**字段映射自检**）· `check_hermes_config.py`（Hermes 配置体检）· `selftest_mcp.py`（四步自检） |
| `scripts/` | **运维与发版脚本** | `watch-car.ps1`（主动通知引擎）· `watch-car-selftest.ps1`（它的自测）· `release.sh`（一键发版）· `release-feedback-gate.sh`（**发版前的用户反馈闸门**）· `smoke.sh`（冒烟）· `client-gates.sh` / `server-gates.sh`（门禁）· `hermes-gates.sh`（**Hermes 链路**门禁：服务端↔MCP↔推送脚本）· `probe-run.sh`（**负向探针**助手：在隔离副本里改坏源码 ⇒ 闸门必须报红）· `unit-tests.sh`（JVM 单测）· `backup-db.sh` / `backup-weekly.sh` · `tesla-authorize.ps1`（Tesla 授权）＋ `tesla-authorize-selftest.ps1`（它的自测）/ `tesla-partner.ps1`（车控签名） |
python mcp/check_tool_fields.py         # MCP 字段映射自检（0 项不合规 = 通过）
python mcp/selftest_mcp.py              # MCP 四步自检（直调/握手/Hermes 配置/字段）
| `docs/` | **文档**（先读 `INDEX.md` 再读别的） | `CHANGELOG.md`（**改动史与决策记录**）· `api-spec.md`（接口）· `architecture.md` · `data-dictionary.md` · `operations.md`（运维手册）· `adr.md`（架构决策）· `手机客户端使用说明.md`（给车主看的）· `真机复核清单.md` · `开源发布清单.md`（**公开到 GitHub 之前**逐项过的清单）· `29-独立远程访问方案.md`（远程访问 · 现行默认公网入口 = SakuraFrp §13.7；Tailscale Funnel 回退入口 §13；IPv6 直连未启用）· `30-TeslaApp对标与迭代清单.md`（Tesla App 对标与迭代计划）· `31-公网入口移动网络稳定性.md` · `32-毛豆车况-新方向规划与差距盘点.md` · `33-公网入口备选方案评估.md` · `34-遥测扩面与时序落盘.md` · `35-收口轮-v0.248.0-合并发版与遥测实车验真.md` · `36-SakuraFrp免费档可行性核实.md` · `37-SakuraFrp隧道接入与验证.md` · `38-电池深度分析v1.md`（阶段 2：/battery_analysis + App 详情页 + Gemini 双身份评审 · v0.249.0 已发版）· `39-电池深度分析v1.1-高电量静置.md`（阶段 2 非遥测补齐：高电量静置分节 + telemetry_pending 口径修正 + 文档对齐 · v0.250.0 已发版（纯服务端，App 仍 191 / 0.183.0））· `40-遥测时间戳污染修复与异常样本核查.md`（阶段 1 数据质量：retained 不落最新值表 + 离线 stale 语义订正 + PackVoltage/Lifetime 核查 · v0.251.0 已发版（纯服务端，App 仍 191 / 0.183.0））· `41-服务端Gzip中间件评估与方案.md`（现状/实测收益 79.4%/影响/风险/实施方案 · 评估，未实施）· `42-阶段3车控调研-充电口盖与最大除霜.md`（官方 proxy/proto 核对 + 4 动作落地 + 真车验收记录 + `/status` `port_defrost` 状态回读 · v0.258.0 已上线；遥测订阅 / 双源合并 / App / MCP 补齐见 §9.5，v0.260.0 已上线（App 199 / 0.191.0）） |
| `apk/` | 发版产物（APK，由 API 静态分发） | — |
| `database/` `grafana/` `mosquitto/` `fleet-telemetry/` | 运行数据与配套服务 | — |
| `compose.yaml` `.env` | 编排与配置（**`.env` 不进版本库**） | — |

---

## 2. 数据流（谁产生什么，谁说了算）

| 数据 | 来源 | 谁解释 |
|---|---|---|
| 行程/充电/位置 | TeslaMate → PostgreSQL | `api/queries.go` |
| 锁车 / 实时胎压 / 遥测故障码 | Fleet API + Fleet Telemetry | `api/tesla.go` · `api/telemetry*.go` |
| 车窗 / 车门 / 哨兵 | **双源合并**（轮询 + 遥测），冲突时以**遥测**（官方消息）为准 | `api/vehicle_safety.go` |
| 告警阈值（胎压/数据过期…） | 服务端一处（**默认值在代码、生效值可配置** ⇒ 判定仍只在服务端） | `api/alerts.go` ＋ `api/thresholds.go` |
| 充电结局（充到上限 / 中断 / 没供电） | 服务端按**收尾曲线**判定 | `api/charge_outcome.go` |
| 用户反馈（含截图） | App 提交 → `tm_user_feedback` | `api/feedback.go` |

---

## 3. 三条主线工作流

### 3.1 迭代（改代码 → 验证）

```bash
# ① 读用户反馈（**每次迭代的第一件事**）
python mcp/check_tool_fields.py        # 顺带确认工具字段没漂
#    或直接：GET /api/v1/feedback?status=new
#    逐条评估并写下结论（要处理 / 不处理+理由 / 已修好）：
#    MCP 的 teslamate_feedback_decision，或 POST /api/v1/feedback/{id}/status

# ② 改代码（服务端在 api/，App 在 app-android/）

# ③ 验证（**全绿才发版**）
bash scripts/server-gates.sh            # Go 语法 / 密钥扫描 / 仓库卫生
bash scripts/client-gates.sh            # 客户端 60 道闸门
bash scripts/smoke.sh                   # 冒烟（61 项）
bash scripts/hermes-gates.sh           # Hermes 链路闸门（服务端↔MCP↔推送脚本）
python mcp/check_tool_fields.py         # MCP 字段自检
bash scripts/probe-run.sh hermes-gates.sh /path/to/probe.py  # 负向探针：隔离副本里改坏 ⇒ 闸门必须报红

# ④ 构建 App（**必须走 ASCII 路径**，见 §5）
gradle -p C:/tm-ws/app-android assembleDebug --console=plain --offline
```

### 3.2 发版

```bash
bash scripts/release.sh "更新说明一句话"
```

它依次做：**用户反馈闸门** → 构建 App → 部署 APK → 同步源码 → 升 `.env` 版本号
→ 重建 API 镜像 → 冒烟验证。

⚠️ **改了 `.env` 之后，`docker compose restart` 不算数** ——
容器持有的是**创建时**的环境变量快照 ⇒ 必须 `docker compose up -d --force-recreate api`。

### 3.3 运维

- 车况告警由 **Hermes** 推飞书/微信（`scripts/watch-car.ps1`，Windows 计划任务每 5 分钟跑）。
  - **周期性充电简报**（v0.111.0）：同一脚本里按 `.env` 的 `WATCH_BRIEF_WEEKDAY` /
    `WATCH_BRIEF_HOUR`（默认每周一 09:00）推一条简报；**正文由服务端渲染**
    （`/api/v1/cars/{id}/charge_brief`）⇒ 脚本只转述，同一周只推一次。
  - **周期性电池体检报告**（v0.191.0）：同一脚本里按 `WATCH_BATTERY_BRIEF_DAY` /
    `WATCH_BATTERY_BRIEF_HOUR`（默认**每月 1 号 09:00**）推一条体检报告；**正文由服务端渲染**
    （`/api/v1/cars/{id}/battery_report`）⇒ 脚本只转述，同一月只推一次。
    ⚠️ **月度**而不是周度：电池健康一个月才动一点 ⇒ 每周推是噪音（告警风暴同款）。
  ⚠️ 改了它 ⇒ 跑 `pwsh -File scripts/watch-car-selftest.ps1`（引擎有 69 条断言）。
- 数据库备份：`scripts/backup-db.sh`（每天）/ `backup-weekly.sh`（每周）。
- Tesla 授权过期（一次性 refresh_token）：`scripts/tesla-authorize.ps1`。
- 详见 `docs/operations.md`。

---

## 4. 接手先读这 6 个文件

1. `docs/CHANGELOG.md` 顶部 3 条 —— 知道最近改了什么、为什么这么改。
2. `api/main.go` 的路由表 —— 知道服务端能干什么。
3. `app-android/app/src/main/java/com/teslamate/app/Api.kt` —— 知道 App 能取什么。
4. `scripts/release.sh` —— 知道一次发版到底经过哪些步骤。
5. `docs/adr.md` —— 知道哪些事**已经决定过**，别再讨论一遍。
6. `scripts/client-gates.sh` —— 知道客户端的规矩（尤其「啰嗦棘轮」）。

---

## 4.5 接进任何 agent（MCP）

本项目把**车况查询 + 车控**做成了一个标准 **MCP 服务**（协议 2025-06-18）：

- **两种传输**：stdio（本地客户端，Hermes 用它）＋ **Streamable HTTP**（远程/别的机器）；
- **31 个工具**（查询 + 21 个车控动作）＋ **3 个 resources**；
- 每个工具带 **annotations**（客户端据此决定要不要弹确认框）；
- **server instructions** 把「判定只在服务端 / 宁可说不知道 / 车控不可逆」写进了协议。

⇒ **接入步骤 + 安全边界 + 排障表**：见 **[`docs/mcp-接入指南.md`](mcp-接入指南.md)**。

⚠️ **改了 `mcp/teslamate_mcp.py` ⇒ 必须重启 Hermes 网关**（MCP 是网关的子进程）。
## 5. 常用命令

```bash
# 门禁与冒烟
bash scripts/server-gates.sh
bash scripts/client-gates.sh
bash scripts/smoke.sh

# 单测
docker run --rm -v "$(pwd -W)/api:/src" -w /src golang:1.23-alpine sh -c 'gofmt -l .; go test ./...'
# ⚠️ 必须走 ASCII junction 路径 + 固定 GRADLE_USER_HOME（2026-11-02 实测能跑）
cd /c/tm-ws && export JAVA_HOME='C:\Program Files\Eclipse Adoptium\jdk-17.0.20.101-hotspot' \
 && export GRADLE_USER_HOME='C:\gradle\gradle-home' \
 && /c/gradle/gradle-8.10.2/bin/gradle.bat -p /c/tm-ws/app-android testDebugUnitTest --console=plain --offline

# 构建 App（**走 ASCII junction 路径**）
# ⚠️ 直接用仓库路径会失败：Gradle 拒绝含非 ASCII 字符的项目路径
#    （「Your project path contains non-ASCII characters」）。
gradle -p C:/tm-ws/app-android assembleDebug --console=plain --offline

# 若要用 ASCII 的**构建目录**（C:\tm-app\teslamate-app）：先同步
bash scripts/sync-app-build-dir.sh   # 仓库 → 构建目录（方向唯一）
# ⚠️ 那份副本会被写旧（2026-11-04 实测差 17 个版本）⇒
#    绝不要在它里面改代码，也绝不要把它同步回仓库（= 旧副本覆盖新代码）。

# ⚠️ 写/删文件（拷 APK、删临时文件）必须用**真实路径** + **单条顶层命令**：
#    C:\tm-ws 会被判成「工作区外」，`cd ... && cp ...` 复合命令也会被拦。
#    （只读与构建走 ASCII 路径没问题。）
Copy-Item 'C:\Users\<用户名>\OneDrive\文档\teslamate\app-android\app\build\outputs\apk\debug\app-debug.apk' `
          'C:\Users\<用户名>\OneDrive\文档\teslamate\apk\teslamate-app.apk' -Force

# 服务端
docker compose build api && docker compose up -d --force-recreate api
docker logs -f teslamate-api-1
```

---

## 6. 红线（破了就是事故）

| # | 红线 | 为什么 |
|---|---|---|
| 1 | **判定只在服务端做** | App / MCP / 推送脚本各自算阈值 ⇒ 三处漂移，用户看到互相矛盾的数字 |
| 2 | **反幻觉：宁可说「不知道」，不可编** | 遥测没接上 ≠ 车没故障；查不到上限 ≠ 现在的上限 |
| 3 | **阈值只在服务端一处，且要有单测钉住** | v0.98.0 踩过：计时器被时区吃掉 8 小时，而旧断言只钉「有没有超过阈值」⇒ 绿灯放行 |
| 4 | **改动既有端点的行为要慎重** | App 与 Hermes 都吃这些端点 ⇒ 改字段名 = 静默变 null |
| 5 | **中文窄栏里「限定语」独立成段** | 中文可在任意两字间断行 ⇒ 括号说明会被劈成两半 |
| 6 | **界面文案不许出现 Markdown `**`** | Compose 不解析 ⇒ 会原样印出星号（客户端闸门 1 会拦） |
| 7 | **常驻长说明块要么短，要么折进 ⓘ** | 「啰嗦棘轮」：新增的长说明必须登记进基线并写明理由 |
| 8 | **密钥不进版本库** | `.env` 与证书**不在** OneDrive 同步目录里 |
| 9 | **明确不做：适老化 / 无障碍** | 用户 2026-11-13 明确指示：这是**个人自用**的一台车，不面向公众 ⇒ 无障碍投入没有受益人；已有的适配**保留但不新增**（ADR #76） |

---

## 7. 相关文档

- 接口细节 → `docs/api-spec.md`
- 字段与口径 → `docs/data-dictionary.md`
- 运维手册 → `docs/operations.md`
- 架构决策 → `docs/adr.md`
- 给车主看的用法 → `docs/手机客户端使用说明.md`
- 改动史 → `docs/CHANGELOG.md`
- 开源发布 → `docs/开源发布清单.md`（公开到 GitHub 之前逐项过）
- 开源发布 → `docs/开源发布清单.md`（公开到 GitHub 之前逐项过）
