package main

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ⚠️ **v0.242.0（去 Tailscale）**：APP_APK_URL 支持写成站内相对路径。
//
// 旧部署的 APP_APK_URL 是「Tailscale 主机名」的绝对地址；去 Tailscale 后
// 公网地址在家侧反代（docs/29 IPv6 直连里的 Caddy 443）终结 TLS，容器里的 Go 服务只看到明文 HTTP + 回环地址，
// 自己拼不出公网地址 ⇒ 相对路径 + 转发头（X-Forwarded-Proto / X-Forwarded-Host）。
//
// 这里逐分支钉住：
//   - 相对路径 + 反代头 → 生成公网 https 地址
//   - 多值转发头只取第一个值（链式代理）
//   - 非法协议头回退到请求本身（不能把 javascript: 之类拼进 apk_url）
//   - TLS / 直连 HTTP 请求
//   - 绝对地址 / 协议相对地址 / 不带前导斜杠 / 空串 / 无 Host → 一律原样返回
func TestResolveAppApkURL(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		target    string
		host      string // 非空时覆盖 r.Host（空串用于模拟没有 Host）
		setHost   bool
		forwarded map[string]string
		tls       bool
		want      string
	}{
		{
			name:   "相对路径加反代 HTTPS",
			raw:    "/apk/teslamate-app.apk",
			target: "http://127.0.0.1:8090/api/v1/app/latest",
			forwarded: map[string]string{
				"X-Forwarded-Proto": "https",
				"X-Forwarded-Host":  "api.example.com",
			},
			want: "https://api.example.com/apk/teslamate-app.apk",
		},
		{
			name:   "转发头多值只取第一个",
			raw:    "/apk/a.apk",
			target: "http://127.0.0.1:8090/x",
			forwarded: map[string]string{
				"X-Forwarded-Proto": "https, http",
				"X-Forwarded-Host":  "api.example.com, inner:8090",
			},
			want: "https://api.example.com/apk/a.apk",
		},
		{
			name:   "非法协议头回退到请求本身",
			raw:    "/apk/a.apk",
			target: "http://127.0.0.1:8090/x",
			forwarded: map[string]string{
				"X-Forwarded-Proto": "javascript",
				"X-Forwarded-Host":  "api.example.com",
			},
			want: "http://api.example.com/apk/a.apk",
		},
		{
			name:   "TLS 请求且无转发头",
			raw:    "/apk/a.apk",
			target: "https://api.example.com/x",
			tls:    true,
			want:   "https://api.example.com/apk/a.apk",
		},
		{
			name:   "直连 HTTP 请求",
			raw:    "/apk/a.apk",
			target: "http://192.168.1.10:8090/x",
			want:   "http://192.168.1.10:8090/apk/a.apk",
		},
		{
			name:   "绝对地址原样返回",
			raw:    "https://cdn.example.com/app.apk",
			target: "http://127.0.0.1:8090/x",
			forwarded: map[string]string{
				"X-Forwarded-Proto": "https",
				"X-Forwarded-Host":  "api.example.com",
			},
			want: "https://cdn.example.com/app.apk",
		},
		{
			name:   "协议相对地址不改写",
			raw:    "//evil.example.com/app.apk",
			target: "http://127.0.0.1:8090/x",
			forwarded: map[string]string{
				"X-Forwarded-Host": "api.example.com",
			},
			want: "//evil.example.com/app.apk",
		},
		{
			name:   "不带前导斜杠的相对路径不改写",
			raw:    "apk/a.apk",
			target: "http://127.0.0.1:8090/x",
			forwarded: map[string]string{
				"X-Forwarded-Host": "api.example.com",
			},
			want: "apk/a.apk",
		},
		{
			name:   "空配置原样返回",
			raw:    "",
			target: "http://127.0.0.1:8090/x",
			forwarded: map[string]string{
				"X-Forwarded-Host": "api.example.com",
			},
			want: "",
		},
		{
			name:    "没有 Host 时原样返回",
			raw:     "/apk/a.apk",
			target:  "http://placeholder/x",
			setHost: true,
			host:    "",
			want:    "/apk/a.apk",
		},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, c.target, nil)
		if c.setHost {
			req.Host = c.host
		}
		for k, v := range c.forwarded {
			req.Header.Set(k, v)
		}
		if c.tls {
			req.TLS = &tls.ConnectionState{}
		}
		if got := resolveAppApkURL(c.raw, req); got != c.want {
			t.Errorf("%s：期望 %q，实际 %q", c.name, c.want, got)
		}
	}
}

// ⚠️ 接线测试：handleAppLatest 真的把相对路径解析进了响应体（不是只测纯函数）。
func TestHandleAppLatestResolvesRelativeApkURL(t *testing.T) {
	t.Setenv("API_TOKEN", "test-api-token")
	t.Setenv("APK_SIGN_SECRET", "")
	t.Setenv("APP_APK_URL", "/apk/teslamate-app.apk")
	t.Setenv("APP_VERSION_CODE", "187")
	t.Setenv("APP_VERSION_NAME", "0.179.0")
	t.Setenv("APP_MANDATORY", "0")

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/api/v1/app/latest", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "api.example.com")
	w := httptest.NewRecorder()
	handleAppLatest(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", w.Code)
	}
	var got AppLatest
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("响应不是合法 JSON：%v", err)
	}
	// ⚠️ v0.243.0：apk_url 现在带 exp + sig（短时效签名），基础地址仍须是公网 https 域名。
	// 签名正确性由 apk_signed_test.go 的 TestHandleAppLatestSignsApkURL 钉住。
	if !strings.HasPrefix(got.ApkURL, "https://api.example.com/apk/teslamate-app.apk?") {
		t.Errorf("apk_url = %q", got.ApkURL)
	}
	if got.VersionCode != "187" || got.VersionName != "0.179.0" {
		t.Errorf("版本字段 = %q / %q", got.VersionCode, got.VersionName)
	}
}
