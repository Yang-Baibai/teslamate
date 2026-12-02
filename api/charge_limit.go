package main

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"
)

// ---------- 「当时的上限」记录（v0.79.0） ----------
//
// ## 为什么需要它
//
// 「这次充电充满了吗？」这个问题，**只有一个**能精确回答它的依据：
// **结束电量 vs 那场会话当时的充电上限**。
//
// ⚠️ 为什么不能用「现在的上限」（`charge_limit_soc`）代替？
// 因为上限**会变**，而且**变化方向不确定**：
//
//	结束电量 92%、现在上限 95%  ⇒ 当时上限可能是 90%（当时到了）或 100%（当时没到）
//	结束电量 92%、现在上限 90%  ⇒ 当时上限可能是 90%（当时到了）或 80%（当时没到）
//
// ⇒ 两种情况都推不出来。**必须把当时的上限记下来。**
//
// v0.79.0 之前的历史会话没有这个记录 ⇒ 只能给「近似」结论或直说不知道。
// 从 v0.79.0 起，充电期间每轮轮询都会记一次 ⇒ 判定从此可靠。
//
// ## 数据从哪来
//
// TeslaMate 一直在把 `charge_limit_soc` 发到 MQTT
// （`teslamate/cars/1/charge_limit_soc`），
// 而我们自己的 Fleet API 轮询也能拿到同一份数据（`charge_state.charge_limit_soc`）。
// 这里走后者 —— 已经在轮询了，不额外占 API 额度。

// ensureChargeLimitTable 建我们自己的表。
//
// ⚠️ 这是**本项目**的表，不动 TeslaMate 的 schema
//
//	（TeslaMate 升级可能重写它的表结构，我们的表要独立）。
const sqlEnsureChargeLimitTable = `
CREATE TABLE IF NOT EXISTS tm_charge_limits (
    charge_id   integer     PRIMARY KEY,
    car_id      smallint    NOT NULL,
    limit_soc   smallint    NOT NULL,
    observed_at timestamptz NOT NULL DEFAULT now()
)`

// sqlUpsertChargeLimit 记一次「某场会话观测到的上限」。
//
// ⚠️ 用 UPSERT 覆盖：**用户在充电中途改上限时，后一次观测才是结束时的上限**。
const sqlUpsertChargeLimit = `
INSERT INTO tm_charge_limits (charge_id, car_id, limit_soc, observed_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (charge_id) DO UPDATE
   SET limit_soc = EXCLUDED.limit_soc,
       observed_at = EXCLUDED.observed_at`

// sqlActiveChargeFacts 取「正在充电」判定所需的**两个事实**：
//
//	· 那条**没闭合**的会话（id ＋ 开始时刻）
//	· 库里**最新**一场会话的开始时刻
//
// ⚠️ **v0.208.0**：原来这里只查「end_date IS NULL 的那条」⇒ TeslaMate 的**残留**会话
//
//	（本机实测 2026-11-17 留了 5 条）会被当成「正在充电的那场」
//	⇒ 「当时的上限」会记到**错的会话**上 ⇒ 结局判定拿不到精确判据。
//
// ⇒ 现在只取**事实**，由 api/charge_active.go 的**同一份**纯函数判定。
const sqlActiveChargeFacts = `
SELECT c.id AS charge_id, c.start_date, l.latest_start
FROM (SELECT id, start_date FROM charging_processes
       WHERE car_id = $1 AND end_date IS NULL
       ORDER BY start_date DESC LIMIT 1) c
LEFT JOIN (SELECT max(start_date) AS latest_start
             FROM charging_processes WHERE car_id = $1) l ON true`

// sqlCarIDByVIN 按 **VIN** 找本项目用的 car_id。
//
// ⚠️ **v0.212.0（修一个一个月没被发现的问题）**：
// 原来这里叫 sqlCarIDByVID，用的是「Fleet API 的车辆 id」去查 `cars.vid` ——
// 而 **那两个是不同 id 空间**（实测：Fleet 车辆列表里的 id = <fleet车辆ID>，
// 而 cars.vid = <TeslaMate存的车辆id>）⇒ 那条查询**永远查不到**（no rows）
// ⇒ 「记当时充电上限」**一次都没成功过** ⇒ `tm_charge_limits` 表一直是空的
// ⇒ 「结束电量 vs 当时的上限」这个**唯一精确**的判据从来没生效（一直退回曲线近似）。
//
// ⇒ 现在改按 **VIN** 找：VIN 是**两边都有**的车的唯一标识（17 位，不会变）。
const sqlCarIDByVIN = `SELECT id FROM cars WHERE vin = $1`

// vinFromRaw 从车端原始 vehicle_data 里取 VIN（纯函数 ⇒ 可单测）。
//
// ⚠️ **v0.212.0**：VIN 是两边都有的车的唯一标识；Fleet 的车辆 id 与 TeslaMate
// 存的 `cars.vid` 是**不同的 id 空间** ⇒ 不能拿来互查。
func vinFromRaw(raw map[string]any) string {
	if raw == nil {
		return ""
	}
	v, ok := raw["vin"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(v)
}

// sqlSessionChargeLimit 取某场会话**当时**记录的充电上限。
const sqlSessionChargeLimit = `
SELECT limit_soc FROM tm_charge_limits WHERE charge_id = $1`

// sessionChargeLimit 取某场会话当时记录的充电上限（%）。
//
// ⚠️ **独立查询，不进主查询的 CTE** ——
// 主查询里引用一张可能不存在的表，会让**整个 status 端点 500**。
// 独立查询则只影响这一项：查不到就当「没有记录」。
//
// ⚠️ 查不到时**绝不用现在的上限顶替** ——
// 现在的上限推不出当时的（上限会变且方向不确定），顶替就是造假。
func sessionChargeLimit(ctx context.Context, chargeID int) *int {
	if db == nil {
		return nil
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var v int
	if err := db.QueryRow(c, sqlSessionChargeLimit, chargeID).Scan(&v); err != nil {
		return nil
	}
	return &v
}

// ensureChargeLimitTable 建表（启动时调用一次）。
//
// ⚠️ 建表失败**不致命** —— 那样只是「判定退回近似」，不该让整个 API 起不来。
func ensureChargeLimitTable(ctx context.Context) {
	if db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := db.Exec(ctx, sqlEnsureChargeLimitTable); err != nil {
		log.Printf("⚠️  建 tm_charge_limits 失败：%v（充电结局将退回近似判定）", err)
		return
	}
	log.Printf("✅ tm_charge_limits 就绪（充电期间会记录当时的充电上限）")
}

// chargeLimitRecorder 负责把「观测到的充电上限」写进表。
//
// ⚠️ 单飞 + 限流：一轮轮询只记一次，且两次记录至少隔 30 秒 ——
// 2 分钟的轮询本来就不密，但万一以后调密了，别把 DB 写爆。
type chargeLimitRecorder struct {
	mu       sync.Mutex
	lastAt   time.Time
	lastSoc  int
	lastSeen bool
}

var limitRecorder = &chargeLimitRecorder{}

// recordChargeLimitIfCharging 在「正在充电」时记录当前观测到的上限。
//
// ⚠️ 只在**有进行中的会话**时记录 —— 上限只有绑到某场会话上才有意义。
// ⚠️ 不阻塞轮询：写库失败只记日志，绝不让车况采集因为它失败。
func recordChargeLimitIfCharging(ctx context.Context, vin string, limitSoc *int) {
	// ⚠️ **v0.211.0**：这条路径以前**全程静默** —— 每个失败出口都直接 return，
	// 一句日志都不留 ⇒ 「当时的上限」从 v0.79.0 至今**一次都没记上**
	//（表 tm_charge_limits 一直是空的 ⇒ 结局判定永远退回「曲线」近似），
	// 而**没有任何报错**。⇒ 现在每个出口都留一句诊断（心跳式，5 分钟一条）。
	if db == nil {
		diagEvents.note("记当时上限", "⚠️ 记当时充电上限：还没连上数据库 ⇒ 这轮不记")
		return
	}
	if limitSoc == nil {
		diagEvents.note("记当时上限", "⚠️ 记当时充电上限：车端没读到 charge_limit_soc ⇒ 这轮不记")
		return
	}
	if *limitSoc <= 0 {
		diagEvents.note("记当时上限", "⚠️ 记当时充电上限：读到上限 %d（不合理）⇒ 这轮不记", *limitSoc)
		return
	}
	limitRecorder.mu.Lock()
	if limitRecorder.lastSeen && time.Since(limitRecorder.lastAt) < 30*time.Second {
		limitRecorder.mu.Unlock()
		return
	}
	limitRecorder.lastAt = time.Now()
	limitRecorder.lastSoc = *limitSoc
	limitRecorder.lastSeen = true
	limitRecorder.mu.Unlock()

	go func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if vin == "" {
			diagEvents.note("记当时上限", "⚠️ 记当时充电上限：没有 VIN ⇒ 这轮不记")
			return
		}
		var carID int
		if err := db.QueryRow(c, sqlCarIDByVIN, vin).Scan(&carID); err != nil {
			diagEvents.note("记当时上限", "⚠️ 记当时充电上限：按 VIN 查不到这台车（%v）⇒ 这轮不记", err)
			return // 找不到车 ⇒ 不记（不是错误）
		}
		var chargeID int
		var unclosedStart, latestStart *time.Time
		if err := db.QueryRow(c, sqlActiveChargeFacts, carID).
			Scan(&chargeID, &unclosedStart, &latestStart); err != nil {
			diagEvents.note("记当时上限", "ℹ️ 记当时充电上限：库里没有未闭合的会话 ⇒ 这轮不记")
			return // 没有未闭合的会话 ⇒ 这轮不用记（不是错误）
		}
		// ⚠️ **v0.208.0**：用**同一份**判定 ⇒ 残留会话不算在充
		//    ⇒ 不把「当时的上限」记到错的会话上（那会让结局判定拿不到精确判据）。
		if !IsChargeActive(ChargeActiveFacts{UnclosedStart: unclosedStart, LatestStart: latestStart}) {
			diagEvents.note("记当时上限",
				"ℹ️ 记当时充电上限：候选会话 %d（%s）不是最新那场（%s）⇒ 它是「残留」⇒ 这轮不记",
				chargeID, fmtTime(unclosedStart), fmtTime(latestStart))
			return
		}
		if _, err := db.Exec(c, sqlUpsertChargeLimit, chargeID, carID, *limitSoc); err != nil {
			diagEvents.note("记当时上限", "⚠️ 记当时充电上限失败（会话 %d，上限 %d%%）：%v", chargeID, *limitSoc, err)
			return
		}
		diagEvents.note("记当时上限", "✅ 已记当时充电上限（会话 %d，上限 %d%%）", chargeID, *limitSoc)
	}()
}

// fmtTime 把一个可空时刻说成人话（诊断日志里「什么时候」最要紧）。
func fmtTime(t *time.Time) string {
	if t == nil {
		return "（没有）"
	}
	return t.UTC().Format("2006-01-02 15:04:05Z")
}
