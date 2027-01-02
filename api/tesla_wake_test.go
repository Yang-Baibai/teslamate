package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// ⚠️ **v0.179.0：休眠唤醒队列的护栏。**
//
// 这些断言钉住几件事：
// ① 「车在休眠」的判据**只有一处**（isTeslaAsleepError）且**只认 HTTP 408**
//    （旧实现扫 body 子串 "408" 是漏判：proxy 408 信封里不含 "408"、500 透传也不含）。
// ② 500 透传（offline or asleep）**不触发自动唤醒**（fail-closed），只做文案归一化。
// ③ 手动 wake_up 不二次唤醒；重试失败不追加「（已唤醒）」。
// ④ 披露文案幂等且不许超宽（上限 44，api/app_copy.go 的 appCopyWidthLimit）。
// ⑤ 失败结果 Done 为空（失败不该带「完成后是什么样」）。

// 真实响应形态：2027-01-01 #7 实测 Fleet 500 透传体；proxy 自己映射的 408 用同一信封。
const (
	realAsleepEnvelope   = `{"response":null,"error":"vehicle unavailable: vehicle is offline or asleep","error_description":""}`
	realMaxRetryEnvelope = `{"response":null,"error":"max retry exhausted","error_description":""}`
)

func TestIsTeslaAsleepError(t *testing.T) {
	cases := []struct {
		name string
		res  *teslaCommandResult
		want bool
	}{
		{"proxy 408 真实信封", &teslaCommandResult{HTTPStatus: 408, Error: realAsleepEnvelope}, true},
		{"500 透传同一信封（不自动唤醒）", &teslaCommandResult{HTTPStatus: 500, Error: realAsleepEnvelope}, false},
		{"500 max retry exhausted", &teslaCommandResult{HTTPStatus: 500, Error: realMaxRetryEnvelope}, false},
		{"502 网关错误", &teslaCommandResult{HTTPStatus: 502, Error: "bad gateway"}, false},
		{"504 超时", &teslaCommandResult{HTTPStatus: 504, Error: "upstream timeout"}, false},
		{"body 含 408 但状态 500", &teslaCommandResult{HTTPStatus: 500, Error: "upstream said 408 vehicle is offline or asleep"}, false},
		{"body 含 408 但状态 200", &teslaCommandResult{HTTPStatus: 200, Error: `{"error":"408"}`}, false},
		{"Sent=true + 408（已发出去不算休眠）", &teslaCommandResult{Sent: true, HTTPStatus: 408}, false},
		{"没失败（空结果）", &teslaCommandResult{}, false},
		{"nil", nil, false},
	}
	for _, c := range cases {
		if got := isTeslaAsleepError(c.res); got != c.want {
			t.Errorf("%s: isTeslaAsleepError = %v，期望 %v", c.name, got, c.want)
		}
	}
}

func TestTeslaAsleepOrOfflineErrorText(t *testing.T) {
	// 正例：只归一化已知的休眠/离线错误字段。
	for _, body := range []string{
		realAsleepEnvelope,
		`{"response":null,"error":"vehicle unavailable: vehicle is offline or asleep","error_description":""}`,
		`{"response":null,"error":"vehicle unavailable: vehicle is offline","error_description":""}`,
		`{"error":"vehicle is offline"}`,
		`{"error":"vehicle is offline or asleep"}`,
	} {
		text, hint, ok := teslaAsleepOrOfflineErrorText(body)
		if !ok {
			t.Errorf("应命中休眠离线：%s", body)
			continue
		}
		if text != "车在休眠或离线 —— 命令没发出去，稍后再试一次" {
			t.Errorf("归一化文案不符：%q", text)
		}
		if hint != "车醒着的时候命令才发得出去；唤醒本身会耗电、可能计费" {
			t.Errorf("hint 不符：%q", hint)
		}
		if strings.Contains(text, "{") || strings.Contains(text, "vehicle is") {
			t.Errorf("归一化文案不该保留原始 JSON：%q", text)
		}
	}
	// 反例：未识别的错误保持原文，不编。
	for _, body := range []string{
		`{"error":"vehicle unavailable"}`,
		`{"error":"vehicle is online"}`,
		`{"error":"internal error"}`,
		`{"error":"max retry exhausted"}`,
		`{"error":"unauthorized"}`,
		`{"error":"vehicle is offline or asleep, but something else"}`,
		"not json",
		"",
	} {
		if text, hint, ok := teslaAsleepOrOfflineErrorText(body); ok {
			t.Errorf("不该命中：%q => text=%q hint=%q", body, text, hint)
		}
	}
}

func TestTeslaCommandResultPayloadNormalizesAsleepOnly(t *testing.T) {
	// 500 asleep 失败结果 ⇒ 归一化为人话（state=failed、sent/executed=false、hint 有值、无 done）。
	res := &teslaCommandResult{
		Action:      "door_lock",
		Risk:        teslaCmdRiskMedium,
		Description: "锁车",
		State:       teslaCmdStateFailed,
		Error:       realAsleepEnvelope,
		At:          time.Unix(0, 0),
	}
	b, err := json.Marshal(teslaCommandResultPayload(res))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out["state"] != teslaCmdStateFailed || out["sent"] != false || out["executed"] != false {
		t.Errorf("失败标记不对：%v", out)
	}
	if out["error"] != "车在休眠或离线 —— 命令没发出去，稍后再试一次" {
		t.Errorf("error 未归一化：%v", out["error"])
	}
	if out["hint"] != "车醒着的时候命令才发得出去；唤醒本身会耗电、可能计费" {
		t.Errorf("hint 不符：%v", out["hint"])
	}
	if _, has := out["done"]; has {
		t.Errorf("失败结果不该带 done：%v", out["done"])
	}
	if strings.Contains(string(b), "vehicle is offline") || strings.Contains(string(b), "http_status") || strings.Contains(string(b), "HTTPStatus") {
		t.Errorf("对外 JSON 不该含原始错误或内部状态码：%s", b)
	}

	// 未识别的错误 ⇒ 原样返回，不编、不补 hint。
	raw := &teslaCommandResult{Action: "door_lock", State: teslaCmdStateFailed, Error: `{"error":"internal error"}`}
	if _, ok := teslaCommandResultPayload(raw).(*teslaCommandResult); !ok {
		t.Errorf("未识别的错误应保持原结果")
	}
	if raw.Error != `{"error":"internal error"}` {
		t.Errorf("未识别的错误原文被改了：%q", raw.Error)
	}

	// 非失败结果不受影响（成功态 Done 保留）。
	okRes := &teslaCommandResult{State: teslaCmdStateExecuted, Done: "已锁车"}
	if _, isStruct := teslaCommandResultPayload(okRes).(*teslaCommandResult); !isStruct {
		t.Errorf("成功结果应原样返回")
	}
	if okRes.Done != "已锁车" {
		t.Errorf("成功结果 Done 被改了：%q", okRes.Done)
	}
}

func TestShouldAutoWake(t *testing.T) {
	asleep408 := &teslaCommandResult{HTTPStatus: 408, Error: realAsleepEnvelope}
	asleep500 := &teslaCommandResult{HTTPStatus: 500, Error: realAsleepEnvelope}
	cases := []struct {
		name   string
		action string
		res    *teslaCommandResult
		want   bool
	}{
		{"普通动作 408 触发", "door_lock", asleep408, true},
		{"普通动作 500 不触发", "door_lock", asleep500, false},
		{"手动 wake_up 408 不二次唤醒", "wake_up", asleep408, false},
		{"手动 wake_up 500 不触发", "wake_up", asleep500, false},
		{"nil 不触发", "door_lock", nil, false},
	}
	for _, c := range cases {
		if got := shouldAutoWake(c.action, c.res); got != c.want {
			t.Errorf("%s: shouldAutoWake = %v，期望 %v", c.name, got, c.want)
		}
	}
}

func TestTeslaCommandApplyHTTPFailureClearsDone(t *testing.T) {
	res := &teslaCommandResult{Action: "charge_port_close", Done: "充电口盖已关闭", VIN: "VIN"}
	teslaCommandApplyHTTPFailure(res, 500, "  "+realAsleepEnvelope+"  ")
	if res.HTTPStatus != 500 {
		t.Errorf("HTTPStatus = %d，期望 500", res.HTTPStatus)
	}
	if res.Done != "" {
		t.Errorf("失败时 Done 必须清空，得到 %q", res.Done)
	}
	if res.State != teslaCmdStateFailed {
		t.Errorf("State = %q，期望 failed", res.State)
	}
	if res.Error != realAsleepEnvelope {
		t.Errorf("Error 应 trim 后保存：%q", res.Error)
	}
	// 内部字段不进对外 JSON。
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "HTTPStatus") || strings.Contains(string(b), "http_status") {
		t.Errorf("HTTPStatus 不应被序列化：%s", b)
	}
}

func TestTeslaWakeRetryResult(t *testing.T) {
	// ① 重试仍 408 ⇒ 如实说没醒、done 清空。
	r408 := &teslaCommandResult{HTTPStatus: 408, Error: realAsleepEnvelope, Done: "充电口盖已关闭"}
	got := teslaWakeRetryResult(r408)
	if got.State != teslaCmdStateFailed || got.Error != teslaWakeNotReadyText || got.Done != "" {
		t.Errorf("408 重试结果不对：state=%q error=%q done=%q", got.State, got.Error, got.Done)
	}

	// ② 唤醒成功但重试失败（500 asleep 体）⇒ 不追加「（已唤醒）」。
	r500 := &teslaCommandResult{HTTPStatus: 500, Error: realAsleepEnvelope, State: teslaCmdStateFailed, Done: ""}
	got = teslaWakeRetryResult(r500)
	if got.State != teslaCmdStateFailed {
		t.Errorf("500 重试失败 state 应保持 failed，得到 %q", got.State)
	}
	if strings.Contains(got.Done, teslaWakeDoneSuffix) {
		t.Errorf("重试失败不该追加「已唤醒」：%q", got.Done)
	}
	if got.Done != "" {
		t.Errorf("失败结果 Done 应为空：%q", got.Done)
	}

	// ③ 重试成功 ⇒ 追加「（已唤醒）」披露。
	rOK := &teslaCommandResult{HTTPStatus: 200, State: teslaCmdStateExecuted, Done: "已锁车"}
	got = teslaWakeRetryResult(rOK)
	if got.Done != "已锁车（已唤醒）" {
		t.Errorf("成功应披露已唤醒：%q", got.Done)
	}

	// ④ nil 原样。
	if teslaWakeRetryResult(nil) != nil {
		t.Errorf("nil 应返回 nil")
	}
}

func TestWakeAndRetrySkipsWakeUp(t *testing.T) {
	var calls []string
	orig := teslaWakeSendCommand
	defer func() { teslaWakeSendCommand = orig }()
	teslaWakeSendCommand = func(c *teslaClient, ctx context.Context, action string, params map[string]any) (*teslaCommandResult, error) {
		calls = append(calls, action)
		return nil, errors.New("发送器不该被调用")
	}
	c := &teslaClient{}
	if got := c.wakeAndRetry(context.Background(), "wake_up", map[string]any{}); got != nil {
		t.Fatalf("手动 wake_up 不该触发自动唤醒，得到 %+v", got)
	}
	if len(calls) != 0 {
		t.Fatalf("内层 wake_up 守卫失效：wakeAndRetry 不应调用发送器，实际调用 %v", calls)
	}
	// 正向对照：普通动作确实会先经发送器发 wake_up（证明钩子接在真实路径上）。
	teslaWakeSendCommand = func(c *teslaClient, ctx context.Context, action string, params map[string]any) (*teslaCommandResult, error) {
		calls = append(calls, action)
		return &teslaCommandResult{Sent: false}, nil
	}
	_ = c.wakeAndRetry(context.Background(), "door_lock", map[string]any{})
	if len(calls) == 0 || calls[0] != "wake_up" {
		t.Fatalf("普通动作应经发送器先发 wake_up，实际 %v", calls)
	}
}

// TestWokeDoneDiscloses 唤醒后必须在完成态文案里**披露**。
//
// ⚠️ 为什么必须披露：唤醒会耗电、可能计费 ⇒ 用户有权知道车被叫醒了。
func TestWokeDoneDiscloses(t *testing.T) {
	if got := wokeDone("已锁车"); got != "已锁车（已唤醒）" {
		t.Errorf("唤醒后应披露，得到 %q", got)
	}
	// 幂等：重复调用不许叠成「（已唤醒）（已唤醒）」。
	once := wokeDone("已锁车")
	if twice := wokeDone(once); twice != once {
		t.Errorf("披露应幂等，%q => %q", once, twice)
	}
	// 没有完成态文案时也要给出披露。
	if got := wokeDone(""); got != "（已唤醒）" {
		t.Errorf("空文案时也应披露，得到 %q", got)
	}
}

// TestWokeDoneWidth 披露后的文案不许超宽（上限 44，同 appCopyWidthLimit）。
func TestWokeDoneWidth(t *testing.T) {
	for _, done := range []string{"已锁车", "空调已开启", "已解锁", "充电上限已设定", "车窗已关好"} {
		full := wokeDone(done)
		if w := copyVisualWidth(full); w > appCopyWidthLimit {
			t.Errorf("唤醒披露后宽度 %d > %d：%q", w, appCopyWidthLimit, full)
		}
	}
}

// TestTeslaWakeNotReadyTextHonest 尝试唤醒后还没醒 ⇒ **不许**报成功，也不许声称车已唤醒。
func TestTeslaWakeNotReadyTextHonest(t *testing.T) {
	if !strings.Contains(teslaWakeNotReadyText, "还没醒") {
		t.Errorf("没醒的提示要说清「还没醒」：%q", teslaWakeNotReadyText)
	}
	if !strings.Contains(teslaWakeNotReadyText, "已尝试唤醒") {
		t.Errorf("措辞应诚实（已尝试唤醒）：%q", teslaWakeNotReadyText)
	}
	for _, bad := range []string{"已完成", "已锁车", "成功", "已唤醒"} {
		if strings.Contains(teslaWakeNotReadyText, bad) {
			t.Errorf("没醒的提示里不该出现成功/已唤醒字样 %q：%q", bad, teslaWakeNotReadyText)
		}
	}
}

// TestTeslaWakeWaitWithinAppTimeout 唤醒等待必须**短于** App 的读超时。
//
// ⚠️ App 的 OkHttp readTimeout = 30 秒（app-android/.../Api.kt 的
// READ_TIMEOUT_SECONDS = 30；旧断言写 20 秒已过期，2027-01-02 订正）。
// ⇒ 服务端阻塞超过它 ⇒ App 先超时，用户看到「服务器响应太慢」（方向错的提示）。
func TestTeslaWakeWaitWithinAppTimeout(t *testing.T) {
	const appReadTimeout = 30 * time.Second
	if teslaWakeWait >= appReadTimeout {
		t.Fatalf("唤醒等待 %v 必须短于 App 的读超时 %v", teslaWakeWait, appReadTimeout)
	}
	// 还要给「唤醒命令 + 重试命令」的往返留出余量。
	if teslaWakeWait > appReadTimeout-8*time.Second {
		t.Fatalf("唤醒等待 %v 离 App 的读超时 %v 太近，来回命令就没余量了", teslaWakeWait, appReadTimeout)
	}
}
