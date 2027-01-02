package main

// ---------- 服务端「界面文案」的宽度口径（v0.144.0） ----------
//
// ## 为什么要有这个文件
//
// ⚠️ **啰嗦棘轮的「长度」判据只咬客户端 .kt** —— 服务端下发的中文文案**没人管长度**：
//
//	客户端闸门 5 扫的是 app-android 下 .kt 的字面量；
//	v0.90.0 只把「星号粗体漏到界面」那条补到了服务端 .go，**长度那条没有**。
//	⇒ ADR #41 把文案搬到服务端之后，啰嗦棘轮就**管不到它们了**（盲区）。
//
// ⚠️ **实证 = v0.142.0 自己造的那条**：车外温度的 caveat（原来在
//
//	api/range_estimate_http.go 里拼出来）视觉宽度 **78**
//	⇒ 由 App 的 StatusScreen.kt **常驻**印成一整行琥珀字
//	⇒ 用户看到的是一堵字墙，而 client-gates 34/0 全绿。
//
// ## 宽度口径（与客户端棘轮同一个数、同一套算法）
//
//	汉字 / 全角 = 2，半角（ASCII 数字、字母、标点）= 1，**空格不算**。
//	阈值 **44** = 22 个全角字（客户端 scripts/client-gates.sh 闸门 5 用的是同一个数）。
//
// ⚠️ **这个常量是唯一的真相**：客户端棘轮的 44 与它相等
//
//	（Hermes 闸门 26 跨文件比对）⇒ 谁想放宽服务端文案，都得同时改两个地方。
//
// ⚠️ **这里只放「常驻界面文案」**：App 用独立 Text(...) 直接印出来的那种。
//
//	折进 ⓘ 的长说明（电池衰减的 method、爬坡模型的口径…）走客户端的 ⓘ 预算（160），
//	**不在本轮范围内** ⇒ 已记进 CHANGELOG v0.144.0 段的「已知未收口」。
const appCopyWidthLimit = 44

// ⚠️ **v0.197.0**：**车外温度那三条口径**搬去了 **app_copy_temp.go** ——
//   客户端有一份**逐字副本**（TempCaveatCopy.kt）⇒ 客户端闸门 35 比对的是
//   「有副本的那一份」⇒ 服务端那一份必须**只装**它们 ⇒ 拆文件
//   （结构上精确，不依赖按名字筛选）。
// ⚠️ 其余常驻界面文案仍在本文件；宽度上限 appCopyWidthLimit 也在本文件
//   （Hermes 闸门 26 的判据②**两个文件一起扫**）。

// ── ⚠️ **v0.197.0**：App **常驻**印的服务端句子（骨架搬进这里）──────────────────
//
// ⚠️ **为什么这批骨架要进 app_copy.go**：
//
//	v0.196.0 实测（模拟器 1440×3200@600，车况页电池卡）：
//	「充电习惯：平均从 36% 开始充 · 12 次从 10% 以下开始充 · 上次充电是今天」
//	视觉宽度 **60** ⇒ App 用独立 Text(...) 常驻印出来 ⇒ **折成两行**；
//	同一张卡上的衰减结论（**55** 宽）折行后还留下「过 0)」的**孤字尾行**。
//
//	⇒ 根因：**服务端拼出来的句子没人管宽度** ——
//	  Hermes 闸门 26 的判据②只查 app_copy.go 里**声明的常量**，
//	  而 fmt.Sprintf 拼出来的句子（充电习惯 / 累计循环 / 衰减结论）
//	  **一个判据都没有**（ADR #83 的盲区）。
//
//	⇒ 修法（三件事）：
//	  ① **结论与依据分层** —— headline 只说结论（短）；
//	    依据（95% 区间 / 测到的值）挪进 note
//	    （ⓘ 与体检报告都印它 ⇒ **事实不丢**）；
//	  ② **短句另给一个字段**（usage_headline）⇒ App 常驻印短句、全文折进明细；
//	  ③ **骨架搬进 app_copy.go** ⇒ 闸门 26 的判据②**自动盖住**这些句子
//	    （它扫的就是这个文件里的中文文案 ⇒ 不依赖拼法）。
//
// ⚠️ **宽度按「最坏情况」留余量**：数字位数会变
//
//	（场次 88 → 9999、百分比 36 → 100、速率 -0.052 → -99.999）⇒
//	骨架留了余量，并由 api/app_copy_test.go 用**极端值**渲染一遍钉死。
const appCopyUsageHeadlineTmpl = "充电习惯：平均从 %d%% 开始充"

const appCopyDecayDetectableTmpl = "连续衰减：每 1000 公里 %s 度"

const appCopyDecayWeak = "连续衰减：与 0 区分不开"

const appCopyDecayNotDetectable = "连续衰减：检不出趋势"

const appCopyDecayNoSamples = "样本不足以判定衰减趋势"

const appCopyDecayCiTmpl = "95%% 区间 %s ~ %s"

const appCopyDecayCiCrossZeroTmpl = "95%% 区间 %s ~ %s，跨过 0"

const appCopyDecayWeakEvidenceTmpl = "测到 %s 度/1000 公里 · 95%% 区间 %s ~ %s"

// ── ⚠️ **v0.204.0**：车况页那两组常驻文案搬进这里（唯一定义处）──────────────
//
// ⚠️ **为什么要搬**：ADR #41「界面文案只有一份」+ ADR #83「App 常驻文案受宽度约束」
//
//	⇒ 这些句子是**车况页常驻**印出来的 ⇒ 它们的措辞与宽度都该在这里管。
//	⇒ 搬进来之后，Hermes 闸门 26 的判据②（不许超 44）与判据③（必须有单测）
//	**自动盖住**它们 —— 以前它们散在模块里，**一个判据都没有**。
//
// ⚠️ **搬进来就暴露了一个字墙**：座舱那句原来 **47 宽**（超上限 3）
//
//	⇒ 收短成 38 宽（「上车前」这个信息**保住了**：只把「先开门窗散热」换成「上车前开门窗」）。
const appCopyCabinHeatBothTmpl = "车内 %s℃ · 车外 %s℃ · 上车前开门窗"

const appCopyCabinHeatOneTmpl = "车内 %s℃ · 上车前开门窗"

// ⚠️ 里程表那一行的**限定语**（车况页常驻）。
const appCopyOdometerGpsEstimate = "（GPS 估算）"

const appCopyOdometerSourceOnly = "（车端）"

const appCopyOdometerWithDayTmpl = "（车端 · %s 读数）"

// ── ⚠️ **v0.228.0**：「常充地点」那条事实行（**搬进这里 ⇒ 受宽度管辖**）────────
//
// ⚠️ **v0.227.0 留下的欠账**：那行原来是 charge_places.go 里 fmt.Sprintf 拼的，
//
//	⇒ **不在宽度管辖里** ⇒ 极端数值下（999 场 / 9999.9 度）能超 44 宽（实测 45）。
//	⇒ 搬进来 ＋ 把功率那段的「平均」收成「均」⇒ 极端值 43 宽（≤ 44 ✔）。
const appCopyChargePlaceSessionsTmpl = "%d 场 · %s 度"

const appCopyChargePlaceAvgMinutesTmpl = "平均 %d 分钟"

const appCopyChargePlaceAvgPowerTmpl = "均 %d kW"

// ── ⚠️ **v0.228.0**：「这一趟为什么费电」的结论句（**常驻** ⇒ ≤ 44）────────
//
// ⚠️ **为什么放在服务端**：App 只透传（ADR #41）⇒ 飞书里说的也是同一句。
const appCopyTripEnergyHighTmpl = "这趟偏费电：比同档基线高 %d%%"

const appCopyTripEnergyLowTmpl = "这趟偏省电：比同档基线低 %d%%"

const appCopyTripEnergyEvenTmpl = "这趟与同档基线差不多（%d%%）"

const appCopyTripEnergyHighClimbTmpl = "这趟偏费电：比同档基线高 %d%%，多爬约 %d 米"

const appCopyTripEnergyLowClimbTmpl = "这趟偏省电：比同档基线低 %d%%，少爬约 %d 米"

const appCopyTripEnergyClimbUpTmpl = "爬升多耗约 %.1f 度"

const appCopyTripEnergyClimbDownTmpl = "下坡回充多约 %.1f 度"

// 算不出来时**明说**（不给数，不编）。
const appCopyTripEnergyCaveatNoWh = "这一趟算不出 Wh/km（标定续航没降，或缺里程）"

// ── ⚠️ **v0.229.0**：「哪几趟比平时费电」那张卡的摘要句（**常驻** ⇒ ≤ 44）────────
const appCopyTripRankSummaryTmpl = "最近 %d 趟里 %d 趟明显费电、%d 趟明显省电"

const appCopyTripRankSummaryNoneTmpl = "最近 %d 趟都在常态范围内"

const appCopyTripEnergyCaveatNoBaseline = "同速度档样本还不够 ⇒ 不给基线"

const appCopyTripEnergyCaveatShortTrip = "这一趟不到 20 公里 ⇒ 不跟长途基线比"

const appCopyTripEnergyCaveatFewSamples = "同速度档样本太少 ⇒ 不下结论（只给基线）"
const appCopyEnergyPeriodLabelWeek = "本周"

const appCopyEnergyPeriodLabelMonth = "本月"

// ⚠️ **v0.230.0**：「上周」= **上一个自然周**（上周一 00:00 → 本周一 00:00）。
//
// 每周一次的推送报**已经走完的那一周** ⇒ 周一早上推的时候窗口才刚开始（几小时）
// ⇒ 报「本周」多半是「没有可比行程」⇒ 等于没推。
const appCopyEnergyPeriodLabelLastWeek = "上周"

const appCopyEnergyPeriodSummaryTmpl = "%s %d 趟 %d 公里 · %d 度电"

const appCopyEnergyPeriodSummaryHotTmpl = "%s %d 趟 %d 公里 · %d 度电 · %d 趟明显费电"

const appCopyEnergyPeriodSummaryCoolTmpl = "%s %d 趟 %d 公里 · %d 度电 · %d 趟明显省电"

// 结论覆盖范围（免得把「窗口内 N 趟」当成「N 趟都进了结论」）。
const appCopyEnergyPeriodScopeTmpl = "结论覆盖 %d 趟（≥ %d 公里）"

const appCopyEnergyPeriodHighTmpl = "这段时间比同档基线高 %d%%"

const appCopyEnergyPeriodLowTmpl = "这段时间比同档基线低 %d%%"

const appCopyEnergyPeriodEvenTmpl = "这段时间与同档基线差不多（%d%%）"

const appCopyEnergyPeriodHighClimbTmpl = "这段时间比同档基线高 %d%%，多爬约 %d 米"

const appCopyEnergyPeriodLowClimbTmpl = "这段时间比同档基线低 %d%%，少爬约 %d 米"

// ── ⚠️ **v0.233.0**：阶段③「充电成本账单」的常驻文案（服务端唯一定义处）──────
//
// ⚠️ **「本周 / 上周 / 本月」三个标签直接复用上面那三条**（ADR #41：同一件事只有一份说法）
//
//	⇒ 这里只**新增**「上月」那一条 ⇒ 两处不会各写一遍窗口名。
const appCopyChargeCostLabelLastMonth = "上月"

// 事实摘要句（**服务端渲染** ⇒ App 与飞书同一句）。
const appCopyChargeCostSummaryTmpl = "%s充了 %s 度 · 花了 %s 元"

// 窗口内**一场充电都没有**。
const appCopyChargeCostSummaryEmptyTmpl = "%s没有充电记录"

// 窗口内有充电，但**全部**算不出度数 ⇒ 不给数（不写「0 度 0 元」冒充「没花钱」）。
const appCopyChargeCostSummaryUnknownTmpl = "%s的充电没有度数记录 ⇒ 算不出费用"

// 有一部分场次算不出（caveat；**必须明说**，不许默默少算）。
const appCopyChargeCostCaveatPartialTmpl = "%d 场充电没有度数记录 ⇒ 费用按可算的算"

// 全部场次都算不出（caveat）。
const appCopyChargeCostCaveatNoneTmpl = "%d 场充电没有度数记录 ⇒ 算不出费用"

// ── ⚠️ **v0.198.0**：当前充电状态（官方 charge_state）的文案零件 ───────────────
//
// ⚠️ 枚举**只认官方列出来的**（与 api/charge_outcome.go 同一份：
//
//	Charging / Complete / Stopped / NoPower / Disconnected / Unknown）
//	⇒ 不认识的**一律当 unknown**，**不猜**（反幻觉，ADR #46）。
//
// ⚠️ 「枪还插着」不是猜的：官方枚举里 Stopped / NoPower 说的就是
//
//	「枪还插着但没在充」（车端亲口说的）⇒ 写进文案里，用户才知道
//	**不是自己拔了枪**。
const appCopyChargeStateCharging = "正在充电"

const appCopyChargeStateComplete = "充电完成"

const appCopyChargeStateStopped = "已停止充电（枪还插着）"

const appCopyChargeStateNoPower = "充电桩没供电（枪还插着）"

const appCopyChargeStateDisconnected = "未插枪"

const appCopyChargeStateUnknown = "充电状态不明"

// 数字零件（拼成**明细行** ⇒ 整行 ≤ noteLineWidthLimit = 96）。
const appCopyChargeSocTmpl = "当前 %d%%"

// ⚠️ 车睡着时（读数是「断线前的最后已知值」）⇒ **不许说「当前」** ——
//
//	那是**事实错误**（用户会以为这是此刻的电量）。
const appCopyChargeSocLastTmpl = "上次 %d%%"

const appCopyChargeLimitTmpl = "上限 %d%%"

const appCopyChargePowerTmpl = "%s kW"

const appCopyChargeRemainTmpl = "剩 %d 分钟"

// ── ⚠️ **v0.198.0**：**读不到**时的那一句 ──────────────────────────────────
//
// ⚠️ 为什么要有这三句（而不是「整张卡不出现」）：
//
//	车离线 / 休眠时，车端**确实**没有任何实时数据（实测：Tesla 连 wake_up
//	都发不出去，vehicle_data 直接 408）⇒ 那是**真实状态**，不是故障。
//	⇒ 但如果界面**什么都不显示**，用户会以为「这个功能坏了」或者
//	「App 没装好」⇒ 不如明说「现在读不到，因为车在离线」。
//
//	⇒ 措辞在**服务端**（ADR #41）⇒ App 与飞书同一句。
const appCopyChargeUnavailableAsleep = "车在休眠，读不到充电状态"

const appCopyChargeUnavailableOffline = "车离线，读不到充电状态"

const appCopyChargeUnavailableNoData = "还没拿到实时数据"

// ── 充电口盖开合态 ＋ 除霜态（/status `port_defrost` 块的结论词）─────────
//
// ⚠️ 措辞在**服务端**（ADR #41）⇒ App 与 Hermes 同一句，客户端不自己拼。
//
// ⚠️ **「没读到」不许说成「关着」**（ADR #25）：
//
//	充电口盖读不到 ⇒ 「状态未知」；前后除霜都读不到 ⇒ 「状态未知」。
const (
	appCopyPortDoorOpen     = "充电口盖已打开"
	appCopyPortDoorClosed   = "充电口盖已关闭"
	appCopyPortDoorUnknown  = "充电口盖状态未知"
	appCopyDefrostFrontRear = "前后除霜都已开启"
	appCopyDefrostFront     = "前除霜开启"
	appCopyDefrostRear      = "后除霜开启"
	appCopyDefrostOff       = "前后除霜都已关闭"
	appCopyDefrostFrontOff  = "前除霜已关闭"
	appCopyDefrostRearOff   = "后除霜已关闭"
	appCopyDefrostUnknown   = "除霜状态未知"
	// ⚠️ 除霜模式的中文结论（按来源编码分别映射：轮询实测 0/2 与遥测官方枚举）。
	// 未验证/读不到 ⇒ 「除霜模式未知」，**不猜**。
	appCopyDefrostModeUnknown   = "除霜模式未知"
	appCopyDefrostModeOff       = "除霜已关闭"
	appCopyDefrostModeNormal    = "普通除霜"
	appCopyDefrostModeMax       = "最大除霜"
	appCopyDefrostModeAutoDefog = "自动除雾"
)

// ── ⚠️ **v0.213.0**：**充电结局**的结论词（App 结局卡**常驻印**的那一句）──────
//
// ⚠️ 为什么搬进来（ADR #115 的规矩）：
//
//	App 车况页的「上次充电」结局卡把 **verdict** 当**粗体标题**常驻印
//	（客户端 StatusScreen：Text(oc.verdict.ifBlank { oc.detail })）
//	⇒ 它是**服务端下发、App 常驻**的文案 ⇒ 属于「唯一定义处」的管辖范围。
//
// ⚠️ 之前它们在 api/charge_outcome.go 里 ⇒ **不受** appCopyWidthLimit（44）
// 与「必须有单测」两条判据保护 ⇒ 万一哪天某句变长 ⇒ 字墙（v0.142.0 的老坑）。
//
// ⚠️ **措辞只此一份**（ADR #41）⇒ App 与飞书（推送侧读同一份 outcome）同一句。
const (
	appCopyOutcomeCharging    = "正在充电"
	appCopyOutcomeComplete    = "充到上限了"
	appCopyOutcomeTapered     = "充到上限附近"
	appCopyOutcomeEndedEarly  = "没充到上限就结束了"
	appCopyOutcomeInterrupted = "枪还插着，但充不了了"
	appCopyOutcomeNoPower     = "充电桩没有供电"
	appCopyOutcomeUnknown     = "结束方式判断不了"
)

// ⚠️ **v0.222.0**：「充电停住了」的结论与事实零件（**服务端唯一定义处**）。
//
//	verdict = App **常驻**印的那一句（≤ appCopyWidthLimit = 44）；
//	detail  = 事实行（推送正文 / 明细区；≤ noteLineWidthLimit = 96）；
//	advice  = 给用户的**下一步**（推送正文里那一句）。
//
// ⚠️ 措辞只此一份（ADR #41）⇒ App 与飞书同一句，不各写一套。
const (
	appCopyStallInterrupted = "充电停住了：枪还插着但车端停了"
	appCopyStallNoPower     = "充电停住了：充电桩没供电"
	appCopyStallStalledTmpl = "车端已 %d 分钟没在充"
	appCopyStallSocTmpl     = "充到 %d%%"
	appCopyStallAddedTmpl   = "已充入 %.1f 度"
	appCopyStallAdvice      = "看一下充电桩是否断电，或换一根线再试"
)

// ── 2026-12-28：电池深度分析 v1 的常驻结论句（服务端唯一定义处，≤ 44）──────
//
// 口径与取舍见 docs/38：每条都是 App 常驻印的结论句（summary），
// 依据与不确定性进 details（每行 ≤ noteLineWidthLimit）。
const (
	appCopyBatteryAnalysisSohTmpl                = "健康度约 %.1f%%（续航推算）"
	appCopyBatteryAnalysisSohNoHealthTmpl        = "现在还能装 %.1f 度（续航推算）"
	appCopyBatteryAnalysisSohUnknown             = "没有满充记录，算不出健康度"
	appCopyBatteryAnalysisDecayInsufficient      = "满充点不够，暂不判定衰减"
	appCopyBatteryAnalysisRangeTmpl              = "表显满电续航 %d 公里"
	appCopyBatteryAnalysisRangeUnknown           = "还没有满电标定续航"
	appCopyBatteryAnalysisEfficiencyTmpl         = "约 %d%% 充进电池（%d 场）"
	appCopyBatteryAnalysisEfficiencyInsufficient = "有效充电记录不足，算不出损耗"
	appCopyBatteryAnalysisTempInsufficient       = "分箱样本不足，不下温度结论"
	appCopyBatteryAnalysisTempTmpl               = "按气温分箱：%d 档有样本"
	appCopyBatteryAnalysisUsageUnknown           = "还没有充电记录"
	appCopyBatteryAnalysisOutcomeTmpl            = "充电结局：到上限 %d · 没到 %d · 不知 %d"
	appCopyBatteryAnalysisOutcomeNone            = "还没有可判定的充电记录"
	appCopyBatteryAnalysisAlertsNone             = "暂未收到告警记录"
	appCopyBatteryAnalysisAlertsTmpl             = "收到 %d 条告警记录"
	appCopyBatteryAnalysisHighSocTmpl            = "高电量停放 ≥24 小时 %d 场（共 %d 场）"
	appCopyBatteryAnalysisHighSocNone            = "还没有充到 90% 及以上的记录"
	appCopyBatteryAnalysisHighSocInsufficient    = "高电量充电后还没有后续记录"
)

// copyVisualWidth 视觉宽度（与客户端 vwidth 同一口径：汉字/全角=2，半角=1，空格不计）。
func copyVisualWidth(s string) int {
	w := 0
	for _, c := range s {
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			// 空格不算
		case c >= '\u2e80' && c <= '\u9fff':
			w += 2
		case c >= '\uff00' && c <= '\uffef':
			w += 2
		default:
			w += 1
		}
	}
	return w
}

// noteLineWidthLimit ⓘ 里**一行**的宽度上限（ⓘ 是用户主动点开的详情，比常驻文案宽松）。
//
// ⚠️ **v0.147.0**：这是**服务端下发的 ⓘ 文案**（电池衰减的 caveat / method）的行宽上限。
//
//	实测（2026-11-12）：caveat 是服务端拼好下发的**整段**，视觉宽度 **750**
//	（12 个话题用「；」挤成一段）⇒ 展开就是一堵字墙；
//	而客户端的 ⓘ 预算（160）**只扫客户端调用点的字面量** ⇒ 服务端这一半**一个判据都没有**
//	⇒ 又一次「闸门跑绿 ≠ 它在检查东西」。
//	⇒ 现在服务端每个分句、客户端每一行都 ≤ 96；两端同一个数（客户端闸门 36 跨文件比对）。
const noteLineWidthLimit = 96
