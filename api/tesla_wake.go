package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

// ⚠️ **v0.179.0：车在休眠时的「唤醒 → 等 → 重试」队列。**
//
// ## 为什么要有
//
// 原来车睡着（Tesla 回 **408** `vehicle is offline or asleep`）时，
// 命令**直接失败**，接口回 409 ＋「先唤醒再试」⇒
// 用户在飞书里说「开空调」会**断成两步**（先发「唤醒」，再发「开空调」），
// 而唤醒**本身会耗电、可能计费**（官方把 wake_up 单列为 10 个单位）。
//
// ⇒ 现在：**自动唤醒 → 等它醒 → 重试原命令一次** ⇒ 一次交互就完成。
//
// ## 为什么这样是安全的
//
// ⚠️ **408 ⇒ 车根本没醒 ⇒ 绝对没执行过** ⇒ 所以重试**不会**重复执行。
//
//	（这与「2xx 但响应丢了」的情形不同 —— 那种不能盲目重试。）
//
// ## ⚠️ 等待时长是**超时上限**，不是「唤醒要多久」的断言
//
// 我们**不**知道这台车唤醒要几秒（那取决于车况、网络、温度），
// ⇒ 不编一个「通常要 N 秒」⇒ 只给一个**等不到就如实说**的上限。
//
// ⚠️ **上限取 10 秒**的理由：App 的 OkHttp `readTimeout` 是 **30 秒**
//
//	（app-android/.../Api.kt 的 `READ_TIMEOUT_SECONDS = 30`；旧注释写 20 秒已过期）
//	⇒ 服务端阻塞的时间必须留出「唤醒命令 + 重试命令」的往返 ⇒ 10 秒是**贴着**上限选的，
//	再长 App 会先超时，用户看到的是「服务器响应太慢」（方向完全错的提示）。
//
// ⇒ 没醒就**如实说**「已尝试唤醒，但车还没醒 —— 请稍后再试一次」
//
//	（wake_up 返回 200 并不证明车已 online —— proxy 在 state≠online 时也会直接回成功。）
//	（用户稍后再点一次时，车通常已经醒了 ⇒ 那次就会直接成功）。
const teslaWakeWait = 10 * time.Second

// teslaWakeDoneSuffix 唤醒后追加在「完成态文案」后面的说明。
//
// ⚠️ **为什么不加新字段**：加字段会让**旧版 App 解析失败**
//
//	（kotlinx.serialization 遇到未知字段默认抛异常 ⇒ 整个车控结果读不出来）
//	⇒ 而 `done` 这个字段**本来就有**、App 已经在渲染它 ⇒ 追加一句最省事。
//
// ⚠️ **宽度**：`done` 是服务端下发的常驻文案 ⇒ 受 appCopyWidthLimit（44）约束
//
//	⇒ 「已锁车（已唤醒）」= 18 宽 ⇒ 最长的「空调已开启（已唤醒）」= 22 宽 ⇒ 都够。
const teslaWakeDoneSuffix = "（已唤醒）"

// teslaWakeNotReadyText 尝试唤醒后还没醒时的那句话（不声称车已唤醒）。
const teslaWakeNotReadyText = "已尝试唤醒，但车还没醒 —— 请稍后再试一次"

// teslaAsleepOfflineErrorText / Hint 代理/Fleet 的休眠离线错误体归一化文案。
const (
	teslaAsleepOfflineErrorText = "车在休眠或离线 —— 命令没发出去，稍后再试一次"
	teslaAsleepOfflineHintText  = "车醒着的时候命令才发得出去；唤醒本身会耗电、可能计费"
)

// isTeslaAsleepError 判断这次失败是不是「proxy 映射的 HTTP 408（车在休眠）」。
//
// ⚠️ **只认 HTTP 状态码**：proxy 自己把 ErrVehicleNotAwake 映射成 408，
// 但它的 JSON 信封里**不含字面量 "408"** —— 旧实现扫 `res.Error` 子串是漏判。
// ⚠️ **500 透传（Fleet 原样返回的 offline or asleep）不算**：fail-closed，
// 真离线与睡着无法区分 ⇒ 不自动发 wake_up（只做文案归一化，见下）。
func isTeslaAsleepError(res *teslaCommandResult) bool {
	if res == nil || res.Sent {
		return false
	}
	return res.HTTPStatus == http.StatusRequestTimeout
}

// shouldAutoWake 是否对这次失败触发「自动唤醒并重试」。
//
// ⚠️ 手动 `wake_up` 不再二次唤醒（防「唤醒→等→再 wake_up」自我包装）。
func shouldAutoWake(action string, res *teslaCommandResult) bool {
	return action != "wake_up" && isTeslaAsleepError(res)
}

// teslaAsleepOrOfflineErrorText 把代理/Fleet 透传的休眠离线错误体翻成人话。
//
// ⚠️ **只做文案，不参与自动唤醒决策**（500 不触发 wake_up）。
// 仅精确命中已知错误字段（去掉 "vehicle unavailable: " 前缀后为
// "vehicle is offline or asleep" / "vehicle is offline"）才归一化；
// 未识别的错误返回 ok=false ⇒ 调用方保持原文，不编。
func teslaAsleepOrOfflineErrorText(body string) (text, hint string, ok bool) {
	var env struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &env); err != nil {
		return "", "", false
	}
	msg := strings.TrimSpace(env.Error)
	msg = strings.TrimPrefix(msg, "vehicle unavailable: ")
	switch msg {
	case "vehicle is offline or asleep", "vehicle is offline":
		return teslaAsleepOfflineErrorText, teslaAsleepOfflineHintText, true
	}
	return "", "", false
}

// teslaCommandResultPayload 决定交给 App/MCP 的最终 JSON 形态。
//
// 失败 + 休眠离线透传体 ⇒ 归一化成人话（state=failed、sent/executed=false、
// error=人话、hint=现有休眠提示）；其余原样返回（未识别的错误保留原文）。
// 不新增对外字段、不调用 wake_up。
func teslaCommandResultPayload(res *teslaCommandResult) any {
	if res != nil && res.State == teslaCmdStateFailed {
		if text, hint, ok := teslaAsleepOrOfflineErrorText(res.Error); ok {
			return map[string]any{
				"action":      res.Action,
				"risk":        res.Risk,
				"description": res.Description,
				"sent":        false,
				"executed":    false,
				"state":       teslaCmdStateFailed,
				"error":       text,
				"hint":        hint,
				"at":          res.At,
			}
		}
	}
	return res
}

// teslaWakeRetryResult 把「唤醒后重试原命令」的结果折算成最终结果（纯函数）。
//
//	仍 408 ⇒ 如实说没醒（teslaWakeNotReadyText，done 清空）；
//	其他失败 ⇒ 原样返回，不追加「（已唤醒）」也不声称已先唤醒再执行；
//	其余 ⇒ 追加「（已唤醒）」披露。
func teslaWakeRetryResult(res *teslaCommandResult) *teslaCommandResult {
	if res == nil {
		return nil
	}
	if isTeslaAsleepError(res) {
		// 唤醒了但还没醒 ⇒ 如实说，不假装成功。
		res.State = teslaCmdStateFailed
		res.Error = teslaWakeNotReadyText
		res.Done = ""
		return res
	}
	if res.State == teslaCmdStateFailed {
		return res
	}
	res.Done = wokeDone(res.Done)
	return res
}

// wokeDone 在完成态文案后面追加「（已唤醒）」。
//
// ⚠️ 已经追加过就**不再追加**（幂等）—— 否则重复调用会叠成「（已唤醒）（已唤醒）」。
func wokeDone(done string) string {
	if done == "" {
		return teslaWakeDoneSuffix
	}
	if strings.Contains(done, teslaWakeDoneSuffix) {
		return done
	}
	return done + teslaWakeDoneSuffix
}

// teslaWakeSendCommand 唤醒流程调用命令发送器的入口。
//
// ⚠️ 单测用它替换发送器：验证 `wake_up` 守卫**不动网络**（删掉内层守卫 ⇒ 测试报红）。
var teslaWakeSendCommand = func(c *teslaClient, ctx context.Context, action string, params map[string]any) (*teslaCommandResult, error) {
	return c.sendTeslaCommand(ctx, action, params)
}

// wakeAndRetry 车在休眠时：**唤醒 → 等 → 重试原命令一次**。
//
// @return 新的结果（已带上唤醒披露）；nil = 唤醒这条路走不通
//
//	（唤醒命令本身失败 ⇒ 车大概率离线 ⇒ 交回调用方走原来的 409 提示）。
//
// ⚠️ **幂等**：408 ⇒ 车没醒 ⇒ 原命令**确定没执行** ⇒ 重试安全。
func (c *teslaClient) wakeAndRetry(ctx context.Context, action string, params map[string]any) *teslaCommandResult {
	// ⚠️ 手动 wake_up 不二次唤醒（防「唤醒→等→再 wake_up」自我包装）。
	if action == "wake_up" {
		return nil
	}
	// ① 唤醒
	wakeRes, err := teslaWakeSendCommand(c, ctx, "wake_up", map[string]any{})
	if err != nil || wakeRes == nil || !wakeRes.Sent {
		log.Printf("ℹ️  车在休眠，唤醒未成功 ⇒ 交回调用方（可能离线）：%v", err)
		return nil
	}

	// ② 等它醒（**超时上限**，不是唤醒时长的断言）。
	select {
	case <-time.After(teslaWakeWait):
	case <-ctx.Done():
		return nil
	}

	// ③ 重试原命令一次。
	res, err := teslaWakeSendCommand(c, ctx, action, params)
	if err != nil || res == nil {
		return nil
	}
	res = teslaWakeRetryResult(res)
	if res.State == teslaCmdStateFailed {
		log.Printf("⚠️ 车在休眠，唤醒后重试仍未成功：action=%s state=%s", action, res.State)
		return res
	}
	// 成功 ⇒ 披露「顺带把车叫醒了」。
	log.Printf("🚗 车在休眠，已先唤醒再执行：action=%s state=%s", action, res.State)
	return res
}
