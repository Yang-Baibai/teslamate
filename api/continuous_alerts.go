package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ══════════════════════════════════════════════════════════════════════
// 持续状态告警（未锁车 / 车窗未关）—— **判定只在服务端一处**（ADR #153）
// ══════════════════════════════════════════════════════════════════════
//
// ## 这一轮把什么搬回了服务端
//
// 推送脚本（scripts/watch-car.ps1）原来自己算这两条：
//
//	「已解锁超过 30 分钟」
//	「车窗未关超过 30 分钟」
//
// 那两个 30 是**写死在脚本里**的（UnlockTimeoutMinutes / WindowTimeoutMinutes）
// ⇒ 同一个阈值有两处（服务端的判定 ＋ 脚本的判定）⇒ 改一处就打架
// ⇒ 那正是 ADR #38「判定只在服务端一处」的老毛病。
//
// ⇒ 现在：**脚本只报观测、只读结论**：
//
//	脚本 POST 一次观测（锁车 / 车窗 / 在不在动 ＋ 各自的 stale）
//	  → 服务端按**同一套规则**推进计时器、给出结论
//	  → 脚本照结论推，**不再自己比任何阈值**
//
// ## 三条不可破的规矩
//
// ① **计时器状态落库**（tm_continuous_alert_state）—— 不是内存。
//
//	原来计时器在**脚本的状态文件**里，理由是「服务端重启会让内存里的计时归零」
//	⇒ 搬回服务端就必须落库，否则容器一重启告警反复重来（同一个坑换了个地方）。
//
// ② **读不到 ≠ 已经好了**（ADR #104 / #105 / #106 的那条规矩，判定搬过来）：
//
//	锁车状态读不到（null）或陈旧（stale）⇒ 计时器**保持不动**；
//	车窗状态读不到 / 陈旧 ⇒ 同样保持不动；
//	「在不在动」不知道 ⇒ 车窗计时器保持不动 **且跳过整条判定**。
//
// ③ **在动 ⇒ 打断并跳过**（ADR #128 的那条规矩，判定搬过来）：
//
//	行驶中开着窗是常态 ⇒ 车窗计时只数「停着开着」的时间；
//	在动 ⇒ 计时**清零**（停车后重新起算）＋ **跳过整条判定**；
//	⇒ 「清零」不会推出假的「已关好」（判定被跳过 ⇒ 条件不翻转）。

// ---------- 观测（事实，不是判定） ----------

// ContinuousFacts 持续状态的事实（**观测**，不是判定）。
type ContinuousFacts struct {
	// Locked 锁车状态：true=已上锁 / false=未上锁 / nil=**不知道**。
	Locked *bool
	// LockedStale 这个锁车状态是不是「车断线前的最后已知值」。
	LockedStale bool
	// OpenWindows 开着哪几扇窗：nil=**不知道** / 空切片=全关着 / 非空=开着这些。
	OpenWindows []string
	// OpenWindowsStale 车窗结论是不是旧值。
	OpenWindowsStale bool
	// Moving 车在动吗：true=在动 / false=停着 / nil=**不知道**。
	Moving *bool
}

// ---------- 计时器状态（落库，重启不丢） ----------

// ContinuousState 两条计时器的起点（**落库**，不是内存）。
type ContinuousState struct {
	// UnlockedSince 「一直没上锁」从什么时候起算（nil = 没在计时）。
	UnlockedSince *time.Time
	// WindowOpenSince 「停着开着窗」从什么时候起算（nil = 没在计时）。
	WindowOpenSince *time.Time
}

// ---------- 结论（脚本与 MCP 只读它） ----------

// ContinuousConclusions 服务端对这两条告警的结论。
//
// ⚠️ **结论与判定阈值都在这里** ⇒ 脚本只要照着推，不必再自己算一遍。
type ContinuousConclusions struct {
	// UnlockTimeoutMinutes 未锁车多久算问题（**服务端那份**，脚本不许自己写死）。
	UnlockTimeoutMinutes int `json:"unlock_timeout_minutes"`
	// UnlockedTimeout 现在算不算「未锁车超时」。
	UnlockedTimeout bool `json:"unlocked_timeout"`
	// UnlockedSince 这次「一直没上锁」从什么时候起算（nil = 没在计时）。
	UnlockedSince *time.Time `json:"unlocked_since"`
	// UnlockedMinutes 已经持续多少分钟（没在计时 = 0）。
	UnlockedMinutes float64 `json:"unlocked_minutes"`
	// WindowTimeoutMinutes 车窗未关多久算问题（**服务端那份**）。
	WindowTimeoutMinutes int `json:"window_timeout_minutes"`
	// WindowOpenTimeout 现在算不算「车窗未关超时」。
	WindowOpenTimeout bool `json:"window_open_timeout"`
	// WindowOpenSince 这次「停着开着窗」从什么时候起算（nil = 没在计时）。
	WindowOpenSince *time.Time `json:"window_open_since"`
	// WindowOpenMinutes 已经持续多少分钟（没在计时 = 0）。
	WindowOpenMinutes float64 `json:"window_open_minutes"`
	// WindowJudgementSkipped 车窗这条**整条判定被跳过**了
	// （车在动 / 不知道在不在动）⇒ 脚本**既不推告警、也不推「已关好」**。
	//
	// ⚠️ 为什么要有这个标志：ADR #128 —— 行驶中开着窗是常态，
	// 跳过判定是为了不推噪音；而「清零」若同时推出「已关好」就是**假成功**
	// （条件翻转 ≠ 事实恢复，v0.78.0 修过的那类）。
	WindowJudgementSkipped bool `json:"window_judgement_skipped"`
	// StateKnown 计时器状态**读到了没有**。
	//
	// ⚠️ false = 数据库读不到 ⇒ 这次**给不出结论**（不是「没问题」）
	// ⇒ 脚本照旧不推，并在日志里说明（宁可说不知道，不可编）。
	StateKnown bool `json:"state_known"`
	// ObservedAt 服务端处理这次观测的时刻（UTC）。
	ObservedAt time.Time `json:"observed_at"`
}

// ---------- 判定（纯函数 ⇒ 单测钉得住） ----------

// EvaluateContinuousAlerts 判「未锁车超时」与「车窗未关超时」。
//
// ⚠️ **纯函数**：输入是「事实 ＋ 上一次的计时器状态 ＋ 现在几点」，
//
//	输出是「结论 ＋ 新的计时器状态」⇒ 单测能逐条钉住，
//	推送脚本那边只剩「照结论推」这一件事。
//
// 参数：
//   - f：这一轮观测到的事实（锁车 / 车窗 / 在不在动 ＋ 各自的 stale）；
//   - st：上一次的计时器状态（从库里读的）；
//   - now：现在几点（UTC）；
//   - th：这一轮生效的阈值（**v0.241.0 起那两个 30 分钟可配置** · ADR #155）
//     ⇒ 判定读的是传进来的那份，**不读全局常量**（否则配置改了判定不跟着改）。
func EvaluateContinuousAlerts(f ContinuousFacts, st ContinuousState, now time.Time,
	th Thresholds) (ContinuousConclusions, ContinuousState) {
	out := ContinuousConclusions{
		UnlockTimeoutMinutes: th.UnlockTimeoutMinutes,
		WindowTimeoutMinutes: th.WindowTimeoutMinutes,
		ObservedAt:           now,
		StateKnown:           true,
	}
	next := st

	// ── 未锁车 ──────────────────────────────────────────────
	//
	// 三态：事实成立 ⇒ 开始 / 继续；事实不成立 ⇒ 清零；读不到 ⇒ **保持不动**。
	if f.Locked != nil && !f.LockedStale {
		if *f.Locked {
			next.UnlockedSince = nil // 锁好了 ⇒ 计时清零
		} else if next.UnlockedSince == nil {
			next.UnlockedSince = &now // 开始计时
		}
	}
	// 锁车状态为 null（不知道）或 stale（旧值）⇒ 计时器**保持不动**
	// （读不到 ≠ 已经好了 —— ADR #104 / #105 的那条规矩）。
	if next.UnlockedSince != nil {
		m := now.Sub(*next.UnlockedSince).Minutes()
		if m < 0 {
			m = 0
		}
		out.UnlockedMinutes = m
		out.UnlockedTimeout = m >= float64(th.UnlockTimeoutMinutes)
	}
	out.UnlockedSince = next.UnlockedSince

	// ── 车窗未关 ────────────────────────────────────────────
	//
	// ⚠️ 这里比「未锁车」多一条：**在动 ⇒ 打断并跳过整条判定**（ADR #128）。
	switch {
	case f.Moving == nil:
		// 不知道在不在动 ⇒ 计时保持不动 ＋ **跳过整条判定**（不猜）。
		out.WindowJudgementSkipped = true
	case *f.Moving:
		// 在动 ⇒ 这段「停着开着」被打断 ⇒ 计时清零（停车后重新起算）
		// ＋ **跳过整条判定**（不推噪音、也不推假恢复）。
		next.WindowOpenSince = nil
		out.WindowJudgementSkipped = true
	default:
		// 停着 ⇒ 正常起算 / 全关上了就清零。
		//
		// ⚠️ 车窗状态读不到（null）或陈旧（stale）⇒ 计时保持不动（不猜）。
		if !f.OpenWindowsStale && f.OpenWindows != nil {
			if len(f.OpenWindows) == 0 {
				next.WindowOpenSince = nil // 全关上了 ⇒ 计时清零
			} else if next.WindowOpenSince == nil {
				next.WindowOpenSince = &now // 开始计时
			}
		}
	}
	if next.WindowOpenSince != nil {
		m := now.Sub(*next.WindowOpenSince).Minutes()
		if m < 0 {
			m = 0
		}
		out.WindowOpenMinutes = m
		// ⚠️ 判定被跳过时**不给结论**（不是「没问题」，是「这一轮不判」）。
		if !out.WindowJudgementSkipped {
			out.WindowOpenTimeout = m >= float64(th.WindowTimeoutMinutes)
		}
	}
	out.WindowOpenSince = next.WindowOpenSince

	return out, next
}

// ---------- 落库 ----------

// sqlEnsureContinuousAlertStateTable 建我们自己的表（**不动 TeslaMate 的 schema**）。
const sqlEnsureContinuousAlertStateTable = `
CREATE TABLE IF NOT EXISTS tm_continuous_alert_state (
    car_id            int             PRIMARY KEY,
    unlocked_since    timestamptz,
    window_open_since timestamptz,
    updated_at        timestamptz     NOT NULL DEFAULT now()
)`

// sqlSelectContinuousAlertState 读计时器状态。
//
// ⚠️ 时间戳取成 **UTC 墙钟文本**（to_char ＋ AT TIME ZONE 'UTC'）：
//
//	① 会话时区不一定是 UTC ⇒ 直接 to_char(timestamptz) 可能差几小时；
//	② COALESCE(..., '') 让「这一项还没开始计时」变成**空串**而不是 NULL
//	   ⇒ 扫描时不必赌驱动对可空时间戳的支持（**没开始计时**是常态，不是异常）。
const sqlSelectContinuousAlertState = `
SELECT COALESCE(to_char(unlocked_since    AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'), ''),
       COALESCE(to_char(window_open_since AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'), '')
FROM tm_continuous_alert_state
WHERE car_id = $1`

// sqlUpsertContinuousAlertState 写回计时器状态（**一次落库** ⇒ 两行一起写）。
const sqlUpsertContinuousAlertState = `
INSERT INTO tm_continuous_alert_state (car_id, unlocked_since, window_open_since, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (car_id) DO UPDATE
   SET unlocked_since    = EXCLUDED.unlocked_since,
       window_open_since = EXCLUDED.window_open_since,
       updated_at        = now()`

// contTimestampLayout 上面那个 UTC 墙钟文本的格式。
const contTimestampLayout = "2006-01-02 15:04:05.999999"

// ensureContinuousAlertStateTable 建表（启动时调用一次）。
//
// ⚠️ 建表失败**不致命** —— 只是这两条告警给不出结论（脚本不推），
// 其余端点照常工作（自建表失败不致命是本项目的一贯做法）。
func ensureContinuousAlertStateTable(ctx context.Context) {
	if db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := db.Exec(ctx, sqlEnsureContinuousAlertStateTable); err != nil {
		log.Printf("⚠️  建 tm_continuous_alert_state 失败：%v（未锁车 / 车窗未关这两条告警将给不出结论）", err)
		return
	}
	log.Printf("✅ tm_continuous_alert_state 就绪（未锁车 / 车窗未关的判定已在服务端）")
}

// parseContTimestamp 解析上面那个 UTC 墙钟文本（空串 = 没在计时）。
func parseContTimestamp(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	t, err := time.ParseInLocation(contTimestampLayout, s, time.UTC)
	if err != nil {
		return nil
	}
	return &t
}

// readContinuousAlertState 读计时器状态。
//
// 返回：(状态, 读到了没有, 错误)
//
// ⚠️ **读不到就说读不到** —— 不拿一份空状态当「没在计时」
// （那会让计时器每次都从头开始 ⇒ 「持续 30 分钟」永远不成立 ⇒ 告警静默失效）。
func readContinuousAlertState(ctx context.Context, carID int) (ContinuousState, bool, error) {
	var st ContinuousState
	if db == nil {
		return st, false, fmt.Errorf("没有数据库连接")
	}
	var unlocked, window string
	err := db.QueryRow(ctx, sqlSelectContinuousAlertState, carID).Scan(&unlocked, &window)
	if err != nil {
		// 没有这一行 = 还没开始计时（**正常**）⇒ 状态已知（空状态）。
		if errors.Is(err, pgx.ErrNoRows) {
			return st, true, nil
		}
		return st, false, err
	}
	st.UnlockedSince = parseContTimestamp(unlocked)
	st.WindowOpenSince = parseContTimestamp(window)
	return st, true, nil
}

// writeContinuousAlertState 写回计时器状态。
func writeContinuousAlertState(ctx context.Context, carID int, st ContinuousState) error {
	if db == nil {
		return fmt.Errorf("没有数据库连接")
	}
	_, err := db.Exec(ctx, sqlUpsertContinuousAlertState, carID, st.UnlockedSince, st.WindowOpenSince)
	return err
}

// ---------- HTTP ----------

// continuousObserveInput 推送脚本报告的**观测**（事实，不是判定）。
//
// ⚠️ 用 *bool 表达三态（true / false / **不知道**）：
//
//	「不知道」与「不是」是两件事（ADR #25：拿到 null 很容易被说成「正常」）。
type continuousObserveInput struct {
	// Locked 锁车状态：true / false / null（null = 不知道）。
	Locked *bool `json:"locked"`
	// LockedStale 锁车状态是不是旧值。
	LockedStale bool `json:"locked_stale"`
	// OpenWindows 开着哪几扇窗：null（不知道）/ []（全关）/ 非空（开着这些）。
	//
	// ⚠️ 用 *[]string 而不是 []string：**null 与空数组是两件事**
	//（空数组 = 全关着；null = 不知道 ⇒ 计时器保持不动）。
	OpenWindows *[]string `json:"open_windows"`
	// OpenWindowsStale 车窗结论是不是旧值。
	OpenWindowsStale bool `json:"open_windows_stale"`
	// MovingNow 车在动吗：true / false / null（null = 不知道）。
	MovingNow *bool `json:"moving_now"`
}

// continuousAlertsResponse 这个端点的响应。
type continuousAlertsResponse struct {
	// CarId 这台车。
	CarId int `json:"car_id"`
	// Conclusions 判定结论（**脚本与 MCP 只读它**）。
	Conclusions ContinuousConclusions `json:"conclusions"`
}

// handleContinuousAlertsObserve 收一次观测、给结论（**推进一次计时器**）。
//
// POST /api/v1/cars/{id}/continuous_alerts
//
// ⚠️ **这是个「有副作用的读」**：调用它 = 报告一次观测 ⇒ 推进一次计时器。
//
//	⇒ 只有推送脚本会调它（每轮一次）；
//	⇒ MCP **不**调（否则飞书随口一问就改了计时器）。
func handleContinuousAlertsObserve(w http.ResponseWriter, r *http.Request) {
	carID, err := strconv.Atoi(strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "车号不是数字")
		return
	}
	var in continuousObserveInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法的 JSON")
		return
	}
	facts := ContinuousFacts{
		Locked:           in.Locked,
		LockedStale:      in.LockedStale,
		OpenWindowsStale: in.OpenWindowsStale,
		Moving:           in.MovingNow,
	}
	if in.OpenWindows != nil {
		facts.OpenWindows = *in.OpenWindows
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	now := time.Now().UTC()
	st, known, err := readContinuousAlertState(ctx, carID)
	if err != nil {
		log.Printf("⚠️  读持续状态计时器失败（车 %d）：%v ⇒ 这两条告警这轮给不出结论", carID, err)
	}
	// 阈值**现读**（改完立刻生效，不用重启容器）—— 与告警阈值同一个取数入口。
	conclusions, next := EvaluateContinuousAlerts(facts, st, now, effectiveThresholds(ctx))
	conclusions.StateKnown = known
	if known {
		if err := writeContinuousAlertState(ctx, carID, next); err != nil {
			log.Printf("⚠️  写持续状态计时器失败（车 %d）：%v", carID, err)
			conclusions.StateKnown = false
		}
	}
	writeJSON(w, continuousAlertsResponse{CarId: carID, Conclusions: conclusions})
}
