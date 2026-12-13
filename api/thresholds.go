package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ══════════════════════════════════════════════════════════════════════
// 可配置的告警阈值 —— **阈值仍然只在服务端一处**（ADR #150）
// ══════════════════════════════════════════════════════════════════════
//
// ## 这一轮把什么变成了「可配置」
//
// 只有 api/alerts.go 里那 **8 个告警阈值**（它们是 App 与飞书**共用**的判定口径）：
//
//	胎压：正常下限 2.5 bar / 正常上限 3.3 bar / 单胎离群差 0.2 bar
//	数据新鲜度：注意 6 小时 / 过期 24 小时
//	低电量：低 20% / 严重低 10% / 「停着不动」的数据年龄 2 小时
//
// ## 三条不可破的规矩
//
// ① **判定仍在服务端**（ADR #38）：App / MCP / 推送脚本只读服务端结论，
//
//	不自己拿阈值比 —— 本轮**没有动任何客户端代码**。
//
// ② **默认值 = 现行阈值**（默认值的事实源就是 api/alerts.go 里那几个常量）
//
//	⇒ **不改配置时线上行为与现在完全一致**（这一条有单测钉住）。
//
// ③ **存的是阈值，不是结论**：结论永远由服务端现算（阈值只是判据的输入）。
//
// ## 存储与生效
//
//   - 存：服务端自己的表 `tm_alert_thresholds`（key / value / updated_at）
//     —— 不动 TeslaMate 的 schema（与 tm_maintenance_baselines 同款做法）。
//   - 生效：**每次判定现读**（不缓存）⇒ 改完**立刻生效**，不用重启容器。
//   - 读不到（表不存在 / DB 异常）⇒ **回落默认值**并记日志
//     ⇒ 阈值功能不可用时，告警判定照常工作（**不致命**）。
//
// ## 为什么是「全局一份」而不是「按车隔离」
//
// 本项目是**长期单用户自用、一台车**（ADR #17）⇒ 阈值是**策略**（多严），
// 不是**这辆车的事实**（上次保养到哪儿了 —— 那个才按车隔离，见 tm_maintenance_baselines）。
// ⇒ 存成一张全局表；将来真出现第二台车，给这张表加 car_id 列即可（本轮不做）。

// ---------- 阈值清单 ----------

// thresholdSpec 一个阈值的**元信息**（默认值的事实源在 api/alerts.go）。
type thresholdSpec struct {
	// Key 存储键（DB 的 key、API 的字段名、路径参数）。
	Key string
	// Label 中文名（未来 App 设置页显示）。
	Label string
	// Note 一句话说明这个阈值管什么。
	Note string
	// Unit 单位（bar / 小时 / %）。
	Unit string
	// Default 默认值 —— **等于现行阈值**（来自 api/alerts.go 的常量）。
	Default float64
	// Min / Max 允许写入的取值范围（越界一律拒绝，不静默截断）。
	Min float64
	Max float64
	// Integer 取值必须是整数（小时 / 百分比）。
	Integer bool
}

// 存储键（**同时**是 API 的字段名）。
const (
	thresholdKeyTpmsMinBar               = "tpms_min_bar"
	thresholdKeyTpmsMaxBar               = "tpms_max_bar"
	thresholdKeyTpmsOutlierDelta         = "tpms_outlier_delta"
	thresholdKeyDataStaleHours           = "data_stale_hours"
	thresholdKeyDataWarnHours            = "data_warn_hours"
	thresholdKeyLowBatterySoc            = "low_battery_soc"
	thresholdKeyLowBatterySevereSoc      = "low_battery_severe_soc"
	thresholdKeyLowBatteryParkedAgeHours = "low_battery_parked_age_hours"
	// ⚠️ v0.241.0：这两个原来只是「服务端固定值」（只读透出）⇒ 现在**进可配置表**
	//（ADR #155）⇒ 车主能在 App 的「告警阈值」页改「未锁车提醒多久 / 车窗未关多久」。
	thresholdKeyUnlockTimeoutMinutes = "unlock_timeout_minutes"
	thresholdKeyWindowTimeoutMinutes = "window_timeout_minutes"
)

// thresholdSpecs 全部可配置阈值（**顺序 = 响应里的顺序** ⇒ 稳定）。
//
// ⚠️ Default 一律引用 api/alerts.go 的常量 ⇒ 默认值只有**一处**事实源。
var thresholdSpecs = []thresholdSpec{
	{
		Key:     thresholdKeyTpmsMinBar,
		Label:   "胎压正常下限",
		Note:    "低于这个值算胎压偏低",
		Unit:    "bar",
		Default: TpmsMinBar,
		Min:     1.0,
		Max:     3.5,
	},
	{
		Key:     thresholdKeyTpmsMaxBar,
		Label:   "胎压正常上限",
		Note:    "高于这个值算胎压偏高",
		Unit:    "bar",
		Default: TpmsMaxBar,
		Min:     1.5,
		Max:     5.0,
	},
	{
		Key:     thresholdKeyTpmsOutlierDelta,
		Label:   "单胎离群差",
		Note:    "比四轮中位数低这么多算漏气",
		Unit:    "bar",
		Default: TpmsOutlierDelta,
		Min:     0.05,
		Max:     1.0,
	},
	{
		Key:     thresholdKeyDataStaleHours,
		Label:   "数据过期（小时）",
		Note:    "超过这么久没更新算过期",
		Unit:    "小时",
		Default: DataStaleHours,
		Min:     1,
		Max:     720,
		Integer: true,
	},
	{
		Key:     thresholdKeyDataWarnHours,
		Label:   "数据注意（小时）",
		Note:    "超过这么久没更新该提醒",
		Unit:    "小时",
		Default: DataWarnHours,
		Min:     1,
		Max:     720,
		Integer: true,
	},
	{
		Key:     thresholdKeyLowBatterySoc,
		Label:   "低电量阈值（%）",
		Note:    "电量低于这个值算低电量",
		Unit:    "%",
		Default: LowBatterySoc,
		Min:     1,
		Max:     100,
		Integer: true,
	},
	{
		Key:     thresholdKeyLowBatterySevereSoc,
		Label:   "严重偏低阈值（%）",
		Note:    "电量低于这个值算严重偏低",
		Unit:    "%",
		Default: LowBatterySevereSoc,
		Min:     1,
		Max:     100,
		Integer: true,
	},
	{
		Key:     thresholdKeyLowBatteryParkedAgeHours,
		Label:   "停着不动判定（小时）",
		Note:    "数据这么久没更新算停着",
		Unit:    "小时",
		Default: LowBatteryParkedAgeHours,
		Min:     0,
		Max:     72,
		Integer: true,
	},
	// ⚠️ **v0.241.0（ADR #155）**：这两个原来是推送侧那两个 30 分钟（只读透出），
	// 现在**同一张表里可配置** ⇒ 「未锁车提醒多久」由车主定，判定仍在服务端一处。
	//
	// Max 取 1440（24 小时）：再长就等于「关掉这两条提醒」，而**关掉**应该走
	// 「把值调大」之外的显式开关（本轮没有那个开关 ⇒ 不许用 0 表示关）。
	{
		Key:     thresholdKeyUnlockTimeoutMinutes,
		Label:   "未锁车提醒（分钟）",
		Note:    "这么久没上锁就提醒",
		Unit:    "分钟",
		Default: UnlockTimeoutMinutes,
		Min:     1,
		Max:     1440,
		Integer: true,
	},
	{
		Key:     thresholdKeyWindowTimeoutMinutes,
		Label:   "车窗未关提醒（分钟）",
		Note:    "停着开着窗这么久就提醒",
		Unit:    "分钟",
		Default: WindowTimeoutMinutes,
		Min:     1,
		Max:     1440,
		Integer: true,
	},
}

// thresholdSpecFor 按键取清单项（找不到 = nil）。
func thresholdSpecFor(key string) *thresholdSpec {
	for i := range thresholdSpecs {
		if thresholdSpecs[i].Key == key {
			return &thresholdSpecs[i]
		}
	}
	return nil
}

// ---------- 生效阈值（一次判定的输入） ----------

// Thresholds 一次判定要用的**全部阈值**（服务端一处）。
//
// ⚠️ 这是**结构体**而不是散落的常量 ⇒ 判定函数可以接收一份快照，
//
//	于是「同一个数用哪份阈值」永远是显式的（不会在函数里偷偷读全局）。
type Thresholds struct {
	TpmsMinBar               float64
	TpmsMaxBar               float64
	TpmsOutlierDelta         float64
	DataStaleHours           int
	DataWarnHours            int
	LowBatterySoc            int
	LowBatterySevereSoc      int
	LowBatteryParkedAgeHours int
	// UnlockTimeoutMinutes / WindowTimeoutMinutes 推送侧那两条「持续状态」
	// 的提醒时长（v0.241.0 起可配置 · ADR #155）。
	UnlockTimeoutMinutes int
	WindowTimeoutMinutes int
}

// defaultThresholds 现行阈值（**默认值的事实源 = api/alerts.go 的常量**）。
//
// ⚠️ 不改配置时判定用的就是这一份 ⇒ **线上行为与现在完全一致**。
func defaultThresholds() Thresholds {
	return Thresholds{
		TpmsMinBar:               TpmsMinBar,
		TpmsMaxBar:               TpmsMaxBar,
		TpmsOutlierDelta:         TpmsOutlierDelta,
		DataStaleHours:           DataStaleHours,
		DataWarnHours:            DataWarnHours,
		LowBatterySoc:            LowBatterySoc,
		LowBatterySevereSoc:      LowBatterySevereSoc,
		LowBatteryParkedAgeHours: LowBatteryParkedAgeHours,
		UnlockTimeoutMinutes:     UnlockTimeoutMinutes,
		WindowTimeoutMinutes:     WindowTimeoutMinutes,
	}
}

// get 读某个键的值（键不存在 = 0；只用于内部已知键）。
func (t Thresholds) get(key string) float64 {
	switch key {
	case thresholdKeyTpmsMinBar:
		return t.TpmsMinBar
	case thresholdKeyTpmsMaxBar:
		return t.TpmsMaxBar
	case thresholdKeyTpmsOutlierDelta:
		return t.TpmsOutlierDelta
	case thresholdKeyDataStaleHours:
		return float64(t.DataStaleHours)
	case thresholdKeyDataWarnHours:
		return float64(t.DataWarnHours)
	case thresholdKeyLowBatterySoc:
		return float64(t.LowBatterySoc)
	case thresholdKeyLowBatterySevereSoc:
		return float64(t.LowBatterySevereSoc)
	case thresholdKeyLowBatteryParkedAgeHours:
		return float64(t.LowBatteryParkedAgeHours)
	case thresholdKeyUnlockTimeoutMinutes:
		return float64(t.UnlockTimeoutMinutes)
	case thresholdKeyWindowTimeoutMinutes:
		return float64(t.WindowTimeoutMinutes)
	}
	return 0
}

// set 写某个键的值（键不存在 = 不写，返回 false）。
func (t *Thresholds) set(key string, v float64) bool {
	switch key {
	case thresholdKeyTpmsMinBar:
		t.TpmsMinBar = v
	case thresholdKeyTpmsMaxBar:
		t.TpmsMaxBar = v
	case thresholdKeyTpmsOutlierDelta:
		t.TpmsOutlierDelta = v
	case thresholdKeyDataStaleHours:
		t.DataStaleHours = int(v)
	case thresholdKeyDataWarnHours:
		t.DataWarnHours = int(v)
	case thresholdKeyLowBatterySoc:
		t.LowBatterySoc = int(v)
	case thresholdKeyLowBatterySevereSoc:
		t.LowBatterySevereSoc = int(v)
	case thresholdKeyLowBatteryParkedAgeHours:
		t.LowBatteryParkedAgeHours = int(v)
	case thresholdKeyUnlockTimeoutMinutes:
		t.UnlockTimeoutMinutes = int(v)
	case thresholdKeyWindowTimeoutMinutes:
		t.WindowTimeoutMinutes = int(v)
	default:
		return false
	}
	return true
}

// thresholdsMap 把生效阈值摊成 map（给 API 响应 / 单测比对）。
func thresholdsMap(t Thresholds) map[string]float64 {
	m := make(map[string]float64, len(thresholdSpecs))
	for _, sp := range thresholdSpecs {
		m[sp.Key] = t.get(sp.Key)
	}
	return m
}

// ---------- 校验 ----------

// thresholdNumText 阈值的数字写法（去掉多余的 0：2.5 / 9 / 30）。
//
// ⚠️ 用 `-1` 精度（最短往返）而不是 `%g`：%g 会把 1440 印成 1440、但把 0.05 印成
// 0.05 也可能变成科学计数法（看数值）⇒ 车主读不懂的那种写法。
func thresholdNumText(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// thresholdLabel 键 → 中文名（**拒收文案必须说人话**）。
//
// ⚠️ **v0.241.0（ADR #155）**：拒收文案原来印的是**英文键名**（如 tpms_min_bar）
// ⇒ 车主在 App 的「告警阈值」页看到的是「tpms_min_bar 的取值 9 超出允许范围」
// ⇒ 他根本不知道那是哪一项 ⇒ 所以改用服务端自己那份中文名（元信息的**同一份**）。
func thresholdLabel(key string) string {
	if sp := thresholdSpecFor(key); sp != nil {
		return sp.Label
	}
	return key
}

// validateThresholdValue 单个值的合法性（范围 + 整数性）。
//
// ⚠️ **不许静默截断**：越界就是越界 ⇒ 写入时直接拒绝（400）。
// ⚠️ 文案里只说**中文名**，不出现英文键名（车主看不懂键名）。
func validateThresholdValue(sp thresholdSpec, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("「%s」的取值不是一个有限的数", sp.Label)
	}
	if v < sp.Min || v > sp.Max {
		return fmt.Errorf("「%s」的取值 %s 超出允许范围 %s~%s",
			sp.Label, thresholdNumText(v), thresholdNumText(sp.Min), thresholdNumText(sp.Max))
	}
	if sp.Integer && v != math.Trunc(v) {
		return fmt.Errorf("「%s」的取值 %s 必须是整数", sp.Label, thresholdNumText(v))
	}
	return nil
}

// validateThresholdSet 跨字段的一致性（**组合起来才不荒谬**的那些关系）。
//
//	· 胎压下限 < 上限（否则每一胎都「越界」⇒ 告警风暴）
//	· 数据注意 < 数据过期（否则「注意」永远不会先于「过期」出现）
//	· 严重偏低 < 低电量（否则「严重」永远不成立）
func validateThresholdSet(t Thresholds) error {
	if t.TpmsMinBar >= t.TpmsMaxBar {
		return fmt.Errorf("「%s」必须小于「%s」（现在是 %s 与 %s）",
			thresholdLabel(thresholdKeyTpmsMinBar), thresholdLabel(thresholdKeyTpmsMaxBar),
			thresholdNumText(t.TpmsMinBar), thresholdNumText(t.TpmsMaxBar))
	}
	if t.DataWarnHours >= t.DataStaleHours {
		return fmt.Errorf("「%s」必须小于「%s」（现在是 %d 与 %d）",
			thresholdLabel(thresholdKeyDataWarnHours), thresholdLabel(thresholdKeyDataStaleHours),
			t.DataWarnHours, t.DataStaleHours)
	}
	if t.LowBatterySevereSoc >= t.LowBatterySoc {
		return fmt.Errorf("「%s」必须小于「%s」（现在是 %d 与 %d）",
			thresholdLabel(thresholdKeyLowBatterySevereSoc), thresholdLabel(thresholdKeyLowBatterySoc),
			t.LowBatterySevereSoc, t.LowBatterySoc)
	}
	return nil
}

// ---------- 落库 ----------

// sqlEnsureThresholdsTable 建我们自己的表（**不动 TeslaMate 的 schema**）。
const sqlEnsureThresholdsTable = `
CREATE TABLE IF NOT EXISTS tm_alert_thresholds (
    key        text             PRIMARY KEY,
    value      double precision NOT NULL,
    updated_at timestamptz      NOT NULL DEFAULT now()
)`

const sqlListThresholds = `SELECT key, value FROM tm_alert_thresholds`

const sqlUpsertThreshold = `
INSERT INTO tm_alert_thresholds (key, value, updated_at)
VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE
   SET value = EXCLUDED.value, updated_at = now()`

const sqlDeleteThreshold = `DELETE FROM tm_alert_thresholds WHERE key = $1`

// sqlUpsertThresholdsBatch 一次写多项（**一条语句 ⇒ 原子**，ADR #155）。
//
// ⚠️ 为什么不是「把单条 upsert 循环放进一个事务」：一条语句本身就是原子的，
// 还少一层事务管理（少一类「忘了 rollback」的坑）。
const sqlUpsertThresholdsBatch = `
INSERT INTO tm_alert_thresholds (key, value, updated_at)
SELECT k, v, now() FROM unnest($1::text[], $2::double precision[]) AS t(k, v)
ON CONFLICT (key) DO UPDATE
   SET value = EXCLUDED.value, updated_at = now()`

// ensureThresholdsTable 建表（启动时调用一次）。
//
// ⚠️ 建表失败**不致命** —— 那样只是「阈值不可配置」，
// 告警判定仍然用**默认值**工作（不会让整个 API 起不来）。
func ensureThresholdsTable(ctx context.Context) {
	if db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := db.Exec(ctx, sqlEnsureThresholdsTable); err != nil {
		log.Printf("⚠️  建 tm_alert_thresholds 失败：%v（阈值将用默认值）", err)
		return
	}
	log.Printf("✅ tm_alert_thresholds 就绪（告警阈值可配置）")
}

// applyThresholdOverrides 把 DB 里的覆盖值套到默认值上（**纯函数** ⇒ 单测钉得住）。
//
// 三条规矩：
//
//	① 未知键 → 忽略（表里可能有别的东西，不许因此报错）；
//	② 越界 / 非整数 → **忽略这一条并记进 rejected**（其余照用）；
//	③ 组合出来不成立（下限 ≥ 上限等）⇒ **这一对退回默认值**。
//
// ⚠️ rejected 会写进日志并出现在接口响应里 ⇒ 不做「悄悄丢掉」这种事。
func applyThresholdOverrides(base Thresholds, overrides map[string]float64) (Thresholds, []string) {
	th := base
	var rejected []string
	for key, v := range overrides {
		sp := thresholdSpecFor(key)
		if sp == nil {
			rejected = append(rejected, key+"（不是认识的阈值）")
			continue
		}
		if err := validateThresholdValue(*sp, v); err != nil {
			// ⚠️ err 里已经是**中文名**（车主看得懂）⇒ 不再前缀英文键名。
			rejected = append(rejected, err.Error())
			continue
		}
		th.set(key, v)
	}
	// 跨字段：不合法的**那一对**退回默认值（其余保留）。
	switch {
	case th.TpmsMinBar >= th.TpmsMaxBar:
		th.TpmsMinBar = base.TpmsMinBar
		th.TpmsMaxBar = base.TpmsMaxBar
		rejected = append(rejected, thresholdLabel(thresholdKeyTpmsMinBar)+" / "+
			thresholdLabel(thresholdKeyTpmsMaxBar)+"（下限不小于上限 ⇒ 这一对已退回默认值）")
	case th.DataWarnHours >= th.DataStaleHours:
		th.DataWarnHours = base.DataWarnHours
		th.DataStaleHours = base.DataStaleHours
		rejected = append(rejected, thresholdLabel(thresholdKeyDataWarnHours)+" / "+
			thresholdLabel(thresholdKeyDataStaleHours)+"（注意不小于过期 ⇒ 这一对已退回默认值）")
	case th.LowBatterySevereSoc >= th.LowBatterySoc:
		th.LowBatterySevereSoc = base.LowBatterySevereSoc
		th.LowBatterySoc = base.LowBatterySoc
		rejected = append(rejected, thresholdLabel(thresholdKeyLowBatterySevereSoc)+" / "+
			thresholdLabel(thresholdKeyLowBatterySoc)+"（严重偏低不小于低电量 ⇒ 这一对已退回默认值）")
	}
	return th, rejected
}

// loadThresholds 读生效阈值（默认值 ＋ DB 覆盖）。
//
// ⚠️ 出错时返回**默认值**（不是零值）⇒ 调用方不会拿到一份「全 0」的阈值
// （那会让每一胎都越界、每一档都算过期 ⇒ 告警风暴）。
func loadThresholds(ctx context.Context) (Thresholds, error) {
	base := defaultThresholds()
	if db == nil {
		return base, nil
	}
	rows, err := db.Query(ctx, sqlListThresholds)
	if err != nil {
		return base, err
	}
	defer rows.Close()
	overrides := map[string]float64{}
	for rows.Next() {
		var key string
		var v float64
		if err := rows.Scan(&key, &v); err != nil {
			return base, err
		}
		overrides[key] = v
	}
	if err := rows.Err(); err != nil {
		return base, err
	}
	th, rejected := applyThresholdOverrides(base, overrides)
	for _, r := range rejected {
		log.Printf("⚠️  告警阈值 %s 不合法 ⇒ 已按默认值处理", r)
	}
	return th, nil
}

// effectiveThresholds 取判定用的生效阈值（**永不失败**）。
//
// ⚠️ 读不到就回落默认值 ⇒ 阈值功能坏了**不会**连累告警判定本身。
func effectiveThresholds(ctx context.Context) Thresholds {
	th, err := loadThresholds(ctx)
	if err != nil {
		log.Printf("⚠️  读告警阈值失败（回落默认值）：%v", err)
		return defaultThresholds()
	}
	return th
}

// ---------- HTTP ----------

// thresholdView 一个阈值在接口里的样子（给未来的 App 设置页）。
type thresholdView struct {
	Key        string     `json:"key"`
	Label      string     `json:"label"`
	Note       string     `json:"note"`
	Unit       string     `json:"unit"`
	Value      float64    `json:"value"`
	Default    float64    `json:"default"`
	Min        float64    `json:"min"`
	Max        float64    `json:"max"`
	Overridden bool       `json:"overridden"`
	UpdatedAt  *time.Time `json:"updated_at"`
}

// thresholdsResponse 阈值全量视图。
type thresholdsResponse struct {
	// Thresholds 生效值（key → 值）。
	Thresholds map[string]float64 `json:"thresholds"`
	// Defaults 默认值（key → 值）—— **不配置时就等于生效值**。
	Defaults map[string]float64 `json:"defaults"`
	// Items 逐项元信息（含中文名、单位、范围、是否被覆盖）。
	Items []thresholdView `json:"items"`
	// UpdatedAt 最后一次写入的时刻（nil = 从没写过）。
	UpdatedAt *time.Time `json:"updated_at"`
	// Rejected 被拒绝/被丢弃的覆盖（**不悄悄丢掉**）。
	Rejected []string `json:"rejected"`
	// PushTimeouts 推送侧那两个时间阈值（未锁车 / 车窗未关，单位：分钟）的**生效值**。
	//
	// ⚠️ 为什么混在这个响应里：它们也是「告警阈值」的一部分
	//（车主会问「未锁车提醒是多久」）⇒ 让飞书**只读**能答这件事。
	// ⚠️ **v0.241.0（ADR #155）起它们也在 items 里**（可配置 ＋ App 能改）
	// ⇒ 这两处必须是**同一个生效值**（都从传进来的 Thresholds 取，不各读一处）。
	PushTimeouts map[string]int `json:"push_timeouts"`
}

// buildThresholdsResponse 组装视图（纯函数 ⇒ 单测钉得住）。
func buildThresholdsResponse(th Thresholds, updated map[string]time.Time, rejected []string) thresholdsResponse {
	base := defaultThresholds()
	resp := thresholdsResponse{
		Thresholds: thresholdsMap(th),
		Defaults:   thresholdsMap(base),
		Items:      []thresholdView{},
		Rejected:   []string{},
		PushTimeouts: map[string]int{
			"unlock_minutes": th.UnlockTimeoutMinutes,
			"window_minutes": th.WindowTimeoutMinutes,
		},
	}
	var latest *time.Time
	for _, sp := range thresholdSpecs {
		v := th.get(sp.Key)
		item := thresholdView{
			Key:        sp.Key,
			Label:      sp.Label,
			Note:       sp.Note,
			Unit:       sp.Unit,
			Value:      v,
			Default:    sp.Default,
			Min:        sp.Min,
			Max:        sp.Max,
			Overridden: v != sp.Default,
		}
		if at, ok := updated[sp.Key]; ok {
			t := at
			item.UpdatedAt = &t
			if latest == nil || t.After(*latest) {
				latest = &t
			}
		}
		resp.Items = append(resp.Items, item)
	}
	if len(rejected) > 0 {
		resp.Rejected = rejected
	}
	resp.UpdatedAt = latest
	return resp
}

// handleThresholdsGet 返回**生效阈值**（+ 默认值 + 元信息）。
func handleThresholdsGet(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	th, updated, rejected := readThresholdsView(ctx)
	writeJSON(w, buildThresholdsResponse(th, updated, rejected))
}

// readThresholdsView 读生效阈值 ＋ 每项最后写入时刻 ＋ 被拒绝的覆盖。
func readThresholdsView(ctx context.Context) (Thresholds, map[string]time.Time, []string) {
	base := defaultThresholds()
	updated := map[string]time.Time{}
	if db == nil {
		return base, updated, nil
	}
	rows, err := db.Query(ctx, "SELECT key, value, updated_at FROM tm_alert_thresholds")
	if err != nil {
		log.Printf("⚠️  读告警阈值失败（回落默认值）：%v", err)
		return base, updated, nil
	}
	defer rows.Close()
	overrides := map[string]float64{}
	var rejected []string
	for rows.Next() {
		var key string
		var v float64
		var at time.Time
		if err := rows.Scan(&key, &v, &at); err != nil {
			log.Printf("⚠️  读告警阈值失败（回落默认值）：%v", err)
			return base, updated, nil
		}
		overrides[key] = v
		updated[key] = at
	}
	if err := rows.Err(); err != nil {
		log.Printf("⚠️  读告警阈值失败（回落默认值）：%v", err)
		return base, updated, nil
	}
	th, bad := applyThresholdOverrides(base, overrides)
	for _, r := range bad {
		rejected = append(rejected, r)
	}
	return th, updated, rejected
}

// thresholdSetInput 「写一个阈值」的请求体。
type thresholdSetInput struct {
	Value *float64 `json:"value"`
}

// handleThresholdsSet 写一个阈值（PUT /api/v1/thresholds/{key}）。
//
// ⚠️ **不接受「静默截断」**：越界 / 组合不成立 ⇒ 直接 400 并说清原因。
func handleThresholdsSet(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	sp := thresholdSpecFor(key)
	if sp == nil {
		writeErr(w, http.StatusNotFound, "没有这个阈值："+key)
		return
	}
	var in thresholdSetInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法的 JSON")
		return
	}
	if in.Value == nil {
		writeErr(w, http.StatusBadRequest, "请求体里没有 value")
		return
	}
	if err := validateThresholdValue(*sp, *in.Value); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	cur, _, _ := readThresholdsView(ctx)
	next := cur
	next.set(key, *in.Value)
	if err := validateThresholdSet(next); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if db == nil {
		writeErr(w, http.StatusServiceUnavailable, "阈值功能不可用（没有数据库连接）")
		return
	}
	if _, err := db.Exec(ctx, sqlUpsertThreshold, key, *in.Value); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	th, updated, rejected := readThresholdsView(ctx)
	writeJSON(w, buildThresholdsResponse(th, updated, rejected))
}

// thresholdBatchInput 「一次写多项」的请求体。
type thresholdBatchInput struct {
	Values map[string]*float64 `json:"values"`
}

// handleThresholdsSetBatch 一次写多项阈值（PUT /api/v1/thresholds）。
//
// ⚠️ **v0.241.0（ADR #155）**：原来只有「一次一个键」的写入口 ⇒ 改一对互相约束的
// 阈值（胎压下限 / 上限）时，第一笔落在「暂时不成立」的状态里会被拒 ⇒ App 只能
// 「先写别的、再回来重试」（两轮请求，而 App 并不知道哪两项是一对）。
// ⇒ 现在 **一次判定、一次落库**：整批先按**合并后的状态**校验，全部合法才写；
// 任何一项不合法 ⇒ **一项都不写**（400 ＋ 中文原因，不出现半套阈值）。
func handleThresholdsSetBatch(w http.ResponseWriter, r *http.Request) {
	var in thresholdBatchInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法的 JSON")
		return
	}
	if len(in.Values) == 0 {
		writeErr(w, http.StatusBadRequest, "请求体里没有 values（要一次写至少一项）")
		return
	}
	// 键名排序 ⇒ 报错与落库的顺序都稳定（map 的遍历顺序是随机的）。
	keys := make([]string, 0, len(in.Values))
	for k := range in.Values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// ① 逐项校验：键必须认识；值必须有限、在范围内、整数。
	for _, key := range keys {
		sp := thresholdSpecFor(key)
		if sp == nil {
			writeErr(w, http.StatusBadRequest, "没有这个阈值："+key)
			return
		}
		vp := in.Values[key]
		if vp == nil {
			writeErr(w, http.StatusBadRequest, "「"+sp.Label+"」的值为空")
			return
		}
		if err := validateThresholdValue(*sp, *vp); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	// ② 合并后整体校验（组合关系只在服务端一处）。
	cur, _, _ := readThresholdsView(ctx)
	next := cur
	for _, key := range keys {
		next.set(key, *in.Values[key])
	}
	if err := validateThresholdSet(next); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if db == nil {
		writeErr(w, http.StatusServiceUnavailable, "阈值功能不可用（没有数据库连接）")
		return
	}
	// ③ 一次落库（一条语句 ⇒ 原子）。
	vals := make([]float64, 0, len(keys))
	for _, key := range keys {
		vals = append(vals, *in.Values[key])
	}
	if _, err := db.Exec(ctx, sqlUpsertThresholdsBatch, keys, vals); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	th, updated, rejected := readThresholdsView(ctx)
	writeJSON(w, buildThresholdsResponse(th, updated, rejected))
}

// handleThresholdsReset 把一个阈值**恢复默认**（DELETE /api/v1/thresholds/{key}）。
func handleThresholdsReset(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if thresholdSpecFor(key) == nil {
		writeErr(w, http.StatusNotFound, "没有这个阈值："+key)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if db == nil {
		writeErr(w, http.StatusServiceUnavailable, "阈值功能不可用（没有数据库连接）")
		return
	}
	if _, err := db.Exec(ctx, sqlDeleteThreshold, key); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	th, updated, rejected := readThresholdsView(ctx)
	writeJSON(w, buildThresholdsResponse(th, updated, rejected))
}
