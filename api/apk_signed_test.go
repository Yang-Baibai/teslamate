package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ⚠️ v0.243.0：/apk/ 短时效签名 URL 的单元测试。
// 覆盖：有效签名 200 / HEAD、过期 403、篡改 403、缺参 403、路径穿越 404、
// 非 GET/HEAD 405、无密钥 503、APK_SIGN_SECRET 覆盖 API_TOKEN、latest 真的下发签名 URL。

func testAPKHandler(t *testing.T) (http.HandlerFunc, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "teslamate-app.apk"), []byte("fake-apk-bytes"), 0o644); err != nil {
		t.Fatalf("写测试 APK 失败：%v", err)
	}
	return apkDownloadHandler(dir), dir
}

func signedQuery(path, secret string, exp int64) string {
	expStr := strconv.FormatInt(exp, 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(path))
	mac.Write([]byte("\n"))
	mac.Write([]byte(expStr))
	q := url.Values{}
	q.Set("exp", expStr)
	q.Set("sig", hex.EncodeToString(mac.Sum(nil)))
	return q.Encode()
}

func TestAPKDownloadSignedURL(t *testing.T) {
	t.Setenv("API_TOKEN", "test-api-token")
	t.Setenv("APK_SIGN_SECRET", "")
	h, _ := testAPKHandler(t)
	path := "/apk/teslamate-app.apk"
	future := time.Now().Add(10 * time.Minute).Unix()

	t.Run("有效签名 GET 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, path+"?"+signedQuery(path, "test-api-token", future), nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("状态码 = %d，期望 200，body=%s", w.Code, w.Body.String())
		}
		if w.Body.String() != "fake-apk-bytes" {
			t.Errorf("响应体 = %q", w.Body.String())
		}
		if got := w.Header().Get("Content-Type"); got != "application/vnd.android.package-archive" {
			t.Errorf("Content-Type = %q", got)
		}
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q", got)
		}
	})

	t.Run("有效签名 HEAD 200 且无响应体", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodHead, path+"?"+signedQuery(path, "test-api-token", future), nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("状态码 = %d，期望 200", w.Code)
		}
		if w.Body.Len() != 0 {
			t.Errorf("HEAD 响应体长度 = %d，期望 0", w.Body.Len())
		}
	})

	t.Run("缺少签名 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d，期望 403", w.Code)
		}
	})

	t.Run("签名错误 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, path+"?exp="+strconv.FormatInt(future, 10)+"&sig=deadbeef", nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d，期望 403", w.Code)
		}
	})

	t.Run("已过期 403", func(t *testing.T) {
		expired := time.Now().Add(-time.Second).Unix()
		req := httptest.NewRequest(http.MethodGet, path+"?"+signedQuery(path, "test-api-token", expired), nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d，期望 403", w.Code)
		}
	})

	t.Run("篡改 exp 后签名失效 403", func(t *testing.T) {
		q := signedQuery(path, "test-api-token", future)
		other := time.Now().Add(20 * time.Minute).Unix()
		req := httptest.NewRequest(http.MethodGet, path+"?exp="+strconv.FormatInt(other, 10)+"&"+q, nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d，期望 403", w.Code)
		}
	})

	t.Run("别路径的签名不能复用 403", func(t *testing.T) {
		q := signedQuery("/apk/other.apk", "test-api-token", future)
		req := httptest.NewRequest(http.MethodGet, path+"?"+q, nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d，期望 403", w.Code)
		}
	})

	t.Run("非数字 exp 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, path+"?exp=abc&sig=deadbeef", nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d，期望 403", w.Code)
		}
	})

	t.Run("POST 405", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, path+"?"+signedQuery(path, "test-api-token", future), nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("状态码 = %d，期望 405", w.Code)
		}
		if got := w.Header().Get("Allow"); got != "GET, HEAD" {
			t.Errorf("Allow = %q", got)
		}
	})

	t.Run("目录与隐藏文件 404", func(t *testing.T) {
		for _, p := range []string{"/apk/", "/apk/.env", "/apk/a/b", "/apk/.."} {
			req := httptest.NewRequest(http.MethodGet, p+"?"+signedQuery(p, "test-api-token", future), nil)
			w := httptest.NewRecorder()
			h(w, req)
			if w.Code != http.StatusNotFound {
				t.Errorf("%s：状态码 = %d，期望 404", p, w.Code)
			}
		}
	})

	t.Run("签名有效但文件不存在 404", func(t *testing.T) {
		p := "/apk/nope.apk"
		req := httptest.NewRequest(http.MethodGet, p+"?"+signedQuery(p, "test-api-token", future), nil)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("状态码 = %d，期望 404", w.Code)
		}
	})
}

func TestAPKSigningSecretSelection(t *testing.T) {
	t.Setenv("API_TOKEN", "token-a")
	t.Setenv("APK_SIGN_SECRET", "")
	if got := apkSigningSecret(); got != "token-a" {
		t.Errorf("未配 APK_SIGN_SECRET 时应回退 API_TOKEN，实际 %q", got)
	}
	t.Setenv("APK_SIGN_SECRET", "secret-b")
	if got := apkSigningSecret(); got != "secret-b" {
		t.Errorf("配置 APK_SIGN_SECRET 时应优先使用它，实际 %q", got)
	}
}

func TestAPKDownloadNoSecret503(t *testing.T) {
	t.Setenv("API_TOKEN", "")
	t.Setenv("APK_SIGN_SECRET", "")
	h, _ := testAPKHandler(t)
	path := "/apk/teslamate-app.apk"
	req := httptest.NewRequest(http.MethodGet, path+"?exp=9999999999&sig=00", nil)
	w := httptest.NewRecorder()
	h(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d，期望 503", w.Code)
	}
}

func TestAPKDownloadUsesAPKSignSecretWhenSet(t *testing.T) {
	t.Setenv("API_TOKEN", "token-a")
	t.Setenv("APK_SIGN_SECRET", "secret-b")
	h, _ := testAPKHandler(t)
	path := "/apk/teslamate-app.apk"
	future := time.Now().Add(5 * time.Minute).Unix()

	req := httptest.NewRequest(http.MethodGet, path+"?"+signedQuery(path, "token-a", future), nil)
	w := httptest.NewRecorder()
	h(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("用 API_TOKEN 签的 URL 在 APK_SIGN_SECRET 已设置时应 403，实际 %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, path+"?"+signedQuery(path, "secret-b", future), nil)
	w = httptest.NewRecorder()
	h(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("用 APK_SIGN_SECRET 签的 URL 应 200，实际 %d", w.Code)
	}
}

func TestSignAppApkURL(t *testing.T) {
	t.Setenv("API_TOKEN", "token-a")
	t.Setenv("APK_SIGN_SECRET", "")
	now := time.Unix(1700000000, 0)

	t.Run("相对路径加签名", func(t *testing.T) {
		got := signAppApkURL("/apk/teslamate-app.apk", now)
		u, err := url.Parse(got)
		if err != nil {
			t.Fatalf("URL 解析失败：%v", err)
		}
		if u.Path != "/apk/teslamate-app.apk" {
			t.Errorf("path = %q", u.Path)
		}
		exp := u.Query().Get("exp")
		if exp != strconv.FormatInt(now.Add(apkURLTTLSeconds*time.Second).Unix(), 10) {
			t.Errorf("exp = %q", exp)
		}
		if !verifyApkSignature(u.Path, exp, u.Query().Get("sig"), "token-a", now) {
			t.Errorf("生成的签名未通过校验：%q", got)
		}
	})

	t.Run("绝对 /apk/ 地址也加签名", func(t *testing.T) {
		raw := "https://api.example.com/apk/teslamate-app.apk"
		got := signAppApkURL(raw, now)
		u, _ := url.Parse(got)
		if u.Scheme != "https" || u.Host != "api.example.com" || u.Path != "/apk/teslamate-app.apk" {
			t.Errorf("基础地址被改坏：%q", got)
		}
		if u.Query().Get("sig") == "" {
			t.Errorf("没有 sig：%q", got)
		}
	})

	t.Run("非 /apk/ 地址原样返回", func(t *testing.T) {
		for _, raw := range []string{"", "https://cdn.example.com/app.apk", "apk/teslamate-app.apk"} {
			if got := signAppApkURL(raw, now); got != raw {
				t.Errorf("%q 应原样返回，实际 %q", raw, got)
			}
		}
	})
}

// ⚠️ 接线测试：handleAppLatest 真的把签名 URL 放进了响应体。
func TestHandleAppLatestSignsApkURL(t *testing.T) {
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
	u, err := url.Parse(got.ApkURL)
	if err != nil {
		t.Fatalf("apk_url 解析失败：%v", err)
	}
	if u.Scheme != "https" || u.Host != "api.example.com" || u.Path != "/apk/teslamate-app.apk" {
		t.Errorf("apk_url 基础地址 = %q", got.ApkURL)
	}
	expStr := u.Query().Get("exp")
	sig := u.Query().Get("sig")
	if expStr == "" || sig == "" {
		t.Fatalf("apk_url 缺少 exp/sig：%q", got.ApkURL)
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		t.Fatalf("exp 不是整数：%q", expStr)
	}
	delta := time.Until(time.Unix(exp, 0))
	if delta < 14*time.Minute || delta > 16*time.Minute {
		t.Errorf("exp 应在约 15 分钟后，实际剩余 %v", delta)
	}
	if !verifyApkSignature(u.Path, expStr, sig, "test-api-token", time.Now()) {
		t.Errorf("latest 返回的签名校验失败：%q", got.ApkURL)
	}
	if !strings.Contains(got.ApkURL, "sig=") {
		t.Errorf("apk_url 格式异常：%q", got.ApkURL)
	}
}

func TestHandleAppLatestOldAbsoluteNonApkURLUnchanged(t *testing.T) {
	t.Setenv("API_TOKEN", "test-api-token")
	t.Setenv("APK_SIGN_SECRET", "")
	t.Setenv("APP_APK_URL", "http://old-host.example.com:8090/legacy.apk")
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/api/v1/app/latest", nil)
	w := httptest.NewRecorder()
	handleAppLatest(w, req)
	var got AppLatest
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("响应不是合法 JSON：%v", err)
	}
	if got.ApkURL != "http://old-host.example.com:8090/legacy.apk" {
		t.Errorf("非 /apk/ 的旧绝对地址应原样返回，实际 %q", got.ApkURL)
	}
}
