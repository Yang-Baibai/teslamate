package main

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// ⚠️ **v0.164.0**：天气判定的护栏 —— 「什么条件下才值得打扰」的答案钉在这儿。

// TestWeatherThresholdsArePinned 两个阈值**不许悄悄改**。
func TestWeatherThresholdsArePinned(t *testing.T) {
	if WeatherHeatC != 40 {
		t.Fatalf("极端高温阈值必须是 40℃，现在是 %d（35℃ 是常态 ⇒ 天天推就是噪音）", WeatherHeatC)
	}
	if WeatherIceC != 0 {
		t.Fatalf("结冰阈值必须是 0℃，现在是 %d", WeatherIceC)
	}
}

// TestEvaluateWeatherRiskNoRisk 常态天气**不推**（这是「不打扰」的那一半）。
func TestEvaluateWeatherRiskNoRisk(t *testing.T) {
	casts := []WeatherCast{
		{Date: "2026-11-16", DayWeather: "多云", DayTemp: 26, NightWeather: "多云", NightTemp: 19},
		{Date: "2026-11-17", DayWeather: "多云", DayTemp: 27, NightWeather: "小雨", NightTemp: 18},
	}
	r := EvaluateWeatherRisk(casts, "惠阳区")
	if r == nil {
		t.Fatal("有预报就该给结论（nil 只能表示「不知道」）")
	}
	if r.Alert {
		t.Fatalf("常态天气不该打扰用户：%+v", r)
	}
	if r.Level != WeatherRiskNone {
		t.Fatalf("常态天气的档位应是 none：%+v", r)
	}
	if r.City != "惠阳区" || r.TempMin != 18 || r.TempMax != 27 {
		t.Fatalf("城市/温度区间应原样带出：%+v", r)
	}
}

// TestEvaluateWeatherRiskSevere 极端天气（台风 / 冰雹）⇒ 最优先。
func TestEvaluateWeatherRiskSevere(t *testing.T) {
	casts := []WeatherCast{
		{Date: "2026-11-16", DayWeather: "多云", DayTemp: 26, NightWeather: "多云", NightTemp: 19},
		{Date: "2026-11-17", DayWeather: "台风", DayTemp: 24, NightWeather: "大雨", NightTemp: 21},
	}
	r := EvaluateWeatherRisk(casts, "惠阳区")
	if r == nil || !r.Alert || r.Level != WeatherRiskSevere {
		t.Fatalf("台风必须报「极端天气」：%+v", r)
	}
	if r.What == "" || r.Advice == "" {
		t.Fatalf("结论与建议都不许为空：%+v", r)
	}
}

// TestEvaluateWeatherRiskRain 暴雨量级（≥50mm 那一档）。
func TestEvaluateWeatherRiskRain(t *testing.T) {
	casts := []WeatherCast{
		{Date: "2026-11-16", DayWeather: "多云", DayTemp: 26, NightWeather: "多云", NightTemp: 19},
		{Date: "2026-11-17", DayWeather: "暴雨", DayTemp: 24, NightWeather: "大雨", NightTemp: 21},
	}
	r := EvaluateWeatherRisk(casts, "惠阳区")
	if r == nil || !r.Alert || r.Level != WeatherRiskRain {
		t.Fatalf("暴雨必须报「暴雨」：%+v", r)
	}
}

// TestEvaluateWeatherRiskIce 结冰（≤0℃）。
func TestEvaluateWeatherRiskIce(t *testing.T) {
	casts := []WeatherCast{
		{Date: "2026-11-16", DayWeather: "晴", DayTemp: 5, NightWeather: "晴", NightTemp: -2},
	}
	r := EvaluateWeatherRisk(casts, "某区")
	if r == nil || !r.Alert || r.Level != WeatherRiskIce {
		t.Fatalf("≤0℃ 必须报「结冰」：%+v", r)
	}
}

// TestEvaluateWeatherRiskHeat 极端高温（≥40℃）；35℃ **不算**。
func TestEvaluateWeatherRiskHeat(t *testing.T) {
	casts := []WeatherCast{
		{Date: "2026-07-20", DayWeather: "晴", DayTemp: 35, NightWeather: "晴", NightTemp: 28},
	}
	if r := EvaluateWeatherRisk(casts, "某区"); r == nil || r.Alert {
		t.Fatalf("35℃ 是常态 ⇒ 不该推：%+v", r)
	}
	casts = []WeatherCast{
		{Date: "2026-07-20", DayWeather: "晴", DayTemp: 41, NightWeather: "晴", NightTemp: 30},
	}
	if r := EvaluateWeatherRisk(casts, "某区"); r == nil || !r.Alert || r.Level != WeatherRiskHeat {
		t.Fatalf("41℃ 必须报「极端高温」：%+v", r)
	}
}

// TestEvaluateWeatherRiskPriority 极端天气 > 暴雨 > 结冰 > 高温。
func TestEvaluateWeatherRiskPriority(t *testing.T) {
	casts := []WeatherCast{
		{Date: "2026-11-16", DayWeather: "暴雨", DayTemp: 41, NightWeather: "台风", NightTemp: -3},
	}
	if r := EvaluateWeatherRisk(casts, "某区"); r == nil || r.Level != WeatherRiskSevere {
		t.Fatalf("四档同时命中时必须是最高那档（极端天气）：%+v", r)
	}
	casts = []WeatherCast{
		{Date: "2026-11-16", DayWeather: "暴雨", DayTemp: 41, NightWeather: "多云", NightTemp: 30},
	}
	if r := EvaluateWeatherRisk(casts, "某区"); r == nil || r.Level != WeatherRiskRain {
		t.Fatalf("暴雨 + 41℃ ⇒ 暴雨优先（高温排最后）：%+v", r)
	}
}

// TestEvaluateWeatherRiskEmpty 没预报 ⇒ nil（「不知道」，不是「没问题」）。
func TestEvaluateWeatherRiskEmpty(t *testing.T) {
	if r := EvaluateWeatherRisk(nil, "某区"); r != nil {
		t.Fatalf("没有预报必须给 nil（不知道 ≠ 没问题）：%+v", r)
	}
}

// ---------------------------------------------------------------------------
// v0.214.0：天气块的**时间诚实性**（两处同源缺陷）
// ---------------------------------------------------------------------------

// TestForecastWindowCurrent 缓存里的预报跨过午夜后必须判「窗口已过期」——
// 否则判定窗口会从「今天 + 明天」变成「昨天 + 今天」
// （结论里印一个**已经过去**的日子，还**漏掉明天**）。
func TestForecastWindowCurrent(t *testing.T) {
	today := "2026-12-04"
	cases := []struct {
		name  string
		casts []WeatherCast
		want  bool
	}{
		{"没有数据 ⇒ 算成立（交给失败那条路，别循环重取）", nil, true},
		{"第一天是今天", []WeatherCast{{Date: "2026-12-04"}}, true},
		{"第一天是明天（上游深夜给明天）⇒ 不重取", []WeatherCast{{Date: "2026-12-05"}}, true},
		{"第一天是昨天 ⇒ 窗口已过期，必须重取", []WeatherCast{{Date: "2026-12-03"}}, false},
		{"日期为空 ⇒ 认不出来，不重取（防打爆）", []WeatherCast{{Date: ""}}, true},
		{"日期格式不对 ⇒ 认不出来，不重取", []WeatherCast{{Date: "12/04"}}, true},
	}
	for _, c := range cases {
		if got := forecastWindowCurrent(c.casts, today); got != c.want {
			t.Errorf("%s：期望 %v，得到 %v", c.name, c.want, got)
		}
	}
}

// TestWeatherAtIsFetchTimeNotRenderTime `at` 必须是**预报的取数时刻**，不是「渲染这一刻」。
//
// ⚠️ 预报缓存 30 分钟 ⇒ 原来填 time.Now() 会让每一轮 /status 都把
//
//	「这份天气有多新」刷成此刻（**假新鲜度**）。
//
// ⚠️ 这个用例**不碰网络**：直接把一份「20 分钟前取到的预报」摆进缓存，命中缓存即可。
func TestWeatherAtIsFetchTimeNotRenderTime(t *testing.T) {
	fetchedAt := time.Now().Add(-20 * time.Minute)
	lat, lng := 22.575583, 113.862535
	// 与 amapAdcodeLocked 同一个键的算法（取整到 0.1°）⇒ 缓存必然命中。
	geoKey := fmt.Sprintf("%.1f,%.1f", math.Round(lng*10)/10, math.Round(lat*10)/10)
	today := todayLocal()
	tomorrow := time.Now().In(serverLocation()).AddDate(0, 0, 1).Format("2006-01-02")

	weatherMu.Lock()
	oldGeoKey, oldAd, oldCity, oldGeoAt, oldGeoOK := weatherGeoKey, weatherGeoAd, weatherGeoCity, weatherGeoAt, weatherGeoOK
	oldCastKey, oldCastAt, oldCastOK, oldCasts := weatherCastKey, weatherCastAt, weatherCastOK, weatherCasts
	weatherGeoKey, weatherGeoAd, weatherGeoCity, weatherGeoAt, weatherGeoOK = geoKey, "440306", "宝安区", time.Now(), true
	weatherCastKey, weatherCastAt, weatherCastOK = "440306", fetchedAt, true
	weatherCasts = []WeatherCast{
		{Date: today, DayWeather: "多云", DayTemp: 26, NightWeather: "多云", NightTemp: 19},
		{Date: tomorrow, DayWeather: "多云", DayTemp: 27, NightWeather: "小雨", NightTemp: 18},
	}
	weatherMu.Unlock()
	t.Cleanup(func() {
		weatherMu.Lock()
		defer weatherMu.Unlock()
		weatherGeoKey, weatherGeoAd, weatherGeoCity, weatherGeoAt, weatherGeoOK = oldGeoKey, oldAd, oldCity, oldGeoAt, oldGeoOK
		weatherCastKey, weatherCastAt, weatherCastOK, weatherCasts = oldCastKey, oldCastAt, oldCastOK, oldCasts
	})

	r := currentWeatherRisk(&lat, &lng)
	if r == nil {
		t.Fatal("缓存里有预报 ⇒ 必须给结论（nil 只表示「不知道」）；这里失败多半是缓存键没对上而去打了网络")
	}
	if r.At == nil {
		t.Fatal("at 不许为空")
	}
	if !r.At.Equal(fetchedAt.UTC()) {
		t.Fatalf("at 必须是预报的「取数时刻」%s，不是渲染时刻 %s；得到 %s",
			fetchedAt.UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339), r.At.UTC().Format(time.RFC3339))
	}
	// 顺带钉住「不许拿渲染时刻冒充」：两者至少差十几分钟。
	if time.Since(*r.At) < 10*time.Minute {
		t.Fatalf("at 看起来是渲染时刻（距今 %s）⇒ 假新鲜度又回来了", time.Since(*r.At))
	}
}

// TestEvaluateWeatherRiskOnlyTwoDays 只看**今天 + 明天**（更远的不算）。
func TestEvaluateWeatherRiskOnlyTwoDays(t *testing.T) {
	casts := []WeatherCast{
		{Date: "2026-11-16", DayWeather: "多云", DayTemp: 26, NightWeather: "多云", NightTemp: 19},
		{Date: "2026-11-17", DayWeather: "多云", DayTemp: 27, NightWeather: "多云", NightTemp: 18},
		{Date: "2026-11-18", DayWeather: "台风", DayTemp: 24, NightWeather: "台风", NightTemp: 21},
	}
	if r := EvaluateWeatherRisk(casts, "某区"); r == nil || r.Alert {
		t.Fatalf("第三天的台风不在判定窗口内 ⇒ 不该推：%+v", r)
	}
}
