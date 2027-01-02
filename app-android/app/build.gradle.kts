import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

// ⚠️ **v0.255.0**：默认服务器地址不进公开仓库 ⇒ 由构建机上的
//    `app-android/local.properties`（gitignored）注入 `BuildConfig.DEFAULT_SERVER_URL`；
//    没配就是空串（公开仓库自建行为与旧版一致）。
val localProps = Properties().apply {
    val f = rootProject.file("local.properties")
    if (f.exists()) f.inputStream().use { load(it) }
}
val defaultServerUrl = localProps.getProperty("teslamate.defaultServerUrl")?.trim().orEmpty()

android {
    namespace = "com.teslamate.app"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.teslamate.app"
        minSdk = 26
        targetSdk = 35
        // ⚠️ v0.255.0：默认入口在构建时注入（私有地址不进公开仓库）
        buildConfigField(
            "String",
            "DEFAULT_SERVER_URL",
            "\"${defaultServerUrl.replace("\\", "\\\\").replace("\"", "\\\"")}\"",
        )
        // ⚠️ **v0.119.0**：App 改了（续航结论改读服务端）⇒ 版本号要涨。
        //    ⚠️ **必须单调递增、不能跳号**（App 的更新判定是 remote > 本地 code
        //    ⇒ 跳过的号用户永远收不到）：120 → 121 → 122 → 123 → 124 → 125 → 126 → 127 → 128，八个是
        //    并行会话与我按序发的，**没有跳号**。
        // ⚠️ **v0.122.0**：接着 130 之后是 **131**（充电详情「实测到 80% 用了多久」改 KV 行）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.124.0**：接着 132 之后是 **133**（「全程最低」只渲染一处）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.125.0**：接着 133 之后是 **134**（电池健康度带上「哪一次充电测的」）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.127.0**：接着 135 之后是 **136**（车端里程表的单位：官方给的是英里，我们当成公里）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.128.0**：接着 136 之后是 **137**（能耗画像卡主角标签改用「毛耗电」）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.130.0**：接着 138 之后是 **139**（充电列表页「共 N 次」改「· 平行并列」）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.162.0**：接着 150 之后是 **151**（「低电量」的判定与阈值收归服务端一份，
        //    App 的电量环/能量条改读服务端结论 ＋ 飞书多了「停着不动还低电量」提醒）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.177.0**：接着 157 之后是 **158**（段明细第一行补列间距
        //   ⇒ 200% 字号下日期与电量不再粘在一起）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.230.0**：接着 182 之后是 **183**（阶段①「能耗的时间段结论」收口发版：
        //   记录页多一张「这段时间开得费不费电」卡 ＋ 飞书每周一条 ＋ 飞书里能问）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.239.0**：接着 184 之后是 **185**（阶段④「可配置的告警阈值」收口发版：
        //   设置页新增「告警阈值」页 ＋ 飞书里能只读查阈值 ＋ 「未锁车 / 车窗未关」判定收回服务端）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.246.0**：接着 187 之后是 **188**（App 更名为「毛豆车况」）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.247.0**：接着 188 之后是 **189**（公网入口超时修复：连接 6→15s、读取 20→30s、GET 重试一次）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.248.0**：接着 189 之后是 **190**（收口发版：遥测扩面 16 字段 + 时序落盘；弱网离线快照 + 记录页并行去重）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.249.0**：接着 190 之后是 **191**（收口发版：电池深度分析 v1 —— 服务端 /battery_analysis + App 电池详情页）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.252.0**：接着 191 之后是 **192**（App 零功能改动，只发新版本号 + 更新说明：并入 v1.1 高电量静置与遥测时间戳/陈旧口径修复）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.255.0**：接着 194 之后是 **195**（默认入口切到 SakuraFrp 公网地址：
        //    构建时注入默认地址；已装设备首次启动把旧 Funnel 地址自动迁到新默认地址，可在设置里改回）
        //    ⇒ 仍然**没有跳号**。
        // ⚠️ **v0.256.0**：接着 195 之后是 **196**（用户反馈 #322：去掉底栏上方 28dp 空白条；
        //    首页补回「最近动态」与「最近 30 天」两张信息卡）
        //    ⇒ 仍然**没有跳号**。
        versionCode = 198
        versionName = "0.190.0"
    }

    buildTypes {
        release {
            isMinifyEnabled = false
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
    buildFeatures {
        compose = true
        buildConfig = true
    }
    // ⚠️ **v0.37.0：JVM 单元测试**（`src/test`）。
    //
    // 以前客户端**没有任何单测** —— 文案与几何全靠人眼评审，
    // 连续三轮评审都只能靠「读源码 + 算」发现问题
    //（比如 v0.36.0 那个「上次实测取错场次」的 P0，
    //  如果当时有单测，第一版就能挡住）。
    //
    // `isReturnDefaultValues = true`：`android.jar` 的桩方法默认抛异常，
    // 而纯逻辑测试偶尔会碰到它们（比如 `TextUtils`）。
    testOptions {
        unitTests.isReturnDefaultValues = true
    }
    packaging {
        resources.excludes += "/META-INF/{AL2.0,LGPL2.1}"
    }
}

dependencies {
    // 阿里云镜像对 compose-bom 的 POM 代理不完整（tooling-preview 约束丢失），
    // 因此不用 BOM，直接锁定版本（对应官方 BOM 2024.12.01 的版本组合）。
    val composeUi = "1.7.6"
    implementation("androidx.compose.ui:ui:$composeUi")
    implementation("androidx.compose.ui:ui-tooling-preview:$composeUi")
    implementation("androidx.compose.material3:material3:1.3.1")
    implementation("androidx.compose.material:material-icons-extended:$composeUi")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.datastore:datastore-preferences:1.1.1")
    // 毛玻璃（真实 RenderEffect 模糊，API 31+；以下自动退化为半透明）
    implementation("dev.chrisbanes.haze:haze-android:1.0.0")
    // 不再引入 WorkManager：后台推送与提醒改由本机的 Hermes 负责
    // （项目根 scripts/watch-car.ps1 + Windows 计划任务），App 只做查看。
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.7.3")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.9.0")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("io.coil-kt:coil-compose:2.7.0")
    debugImplementation("androidx.compose.ui:ui-tooling:$composeUi")
    // ⚠️ **v0.37.0：JVM 单测**（junit 4.13.2 已在 Gradle 缓存里，离线可跑）。
    testImplementation("junit:junit:4.13.2")
}
