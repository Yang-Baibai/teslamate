package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ⚠️ v0.243.0（docs/29 IPv6 直连）：/apk/ 公网暴露前改为短时效签名 URL。
//
// 为什么不能走 Authorization 头：Android DownloadManager 不能加自定义 header。
// 所以由 /api/v1/app/latest 下发带 exp + sig 的 apk_url（旧版 App 直接用这个地址，兼容）；
// /apk/ 校验签名与过期时间，不合法一律 403。
//
// 密钥：优先 APK_SIGN_SECRET（可独立轮换），否则回退 API_TOKEN（48 位十六进制随机串）。
// 两个都没有时返回 503（fail closed，不默默放行）。
// 签名覆盖「路径 + 过期时间」：改路径或改 exp 都无法复用同一个 sig。

const (
	apkURLTTLSeconds    = 15 * 60
	apkSignedPathPrefix = "/apk/"
)

func apkSigningSecret() string {
	if s := strings.TrimSpace(os.Getenv("APK_SIGN_SECRET")); s != "" {
		return s
	}
	return strings.TrimSpace(os.Getenv("API_TOKEN"))
}

// signApkPath 对「路径 + 换行 + 过期时间戳」做 HMAC-SHA256，返回十六进制串。
func signApkPath(path, expStr, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(path))
	mac.Write([]byte("\n"))
	mac.Write([]byte(expStr))
	return hex.EncodeToString(mac.Sum(nil))
}

// signAppApkURL 给 /apk/ 地址追加 exp + sig；其它地址原样返回。
// 支持相对形态（/apk/...）和经转发头解析后的绝对形态（https://host/apk/...）。
func signAppApkURL(raw string, now time.Time) string {
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(u.Path, apkSignedPathPrefix) {
		return raw
	}
	secret := apkSigningSecret()
	if secret == "" {
		// 没有密钥时不伪造签名；真正的下载端会 fail-closed 503
		return raw
	}
	expStr := strconv.FormatInt(now.Add(apkURLTTLSeconds*time.Second).Unix(), 10)
	q := u.Query()
	q.Set("exp", expStr)
	q.Set("sig", signApkPath(u.Path, expStr, secret))
	u.RawQuery = q.Encode()
	return u.String()
}

// verifyApkSignature 校验路径/过期时间/HMAC。过期判定：now > exp。
func verifyApkSignature(path, expStr, sigHex, secret string, now time.Time) bool {
	if secret == "" || expStr == "" || sigHex == "" {
		return false
	}
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return false
	}
	if now.Unix() > exp {
		return false
	}
	got, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(signApkPath(path, expStr, secret))
	if err != nil {
		return false
	}
	return hmac.Equal(got, want)
}

// apkDownloadHandler 返回 /apk/ 的签名校验下载处理器。
// 只允许 GET/HEAD 与单段文件名（拒绝目录、尾部斜杠、隐藏文件、路径分隔符）。
func apkDownloadHandler(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeErr(w, http.StatusMethodNotAllowed, "只支持 GET/HEAD")
			return
		}
		name := strings.TrimPrefix(r.URL.Path, apkSignedPathPrefix)
		if !strings.HasPrefix(r.URL.Path, apkSignedPathPrefix) || name == "" ||
			strings.ContainsAny(name, "/\\") || name == "." || name == ".." || strings.HasPrefix(name, ".") {
			writeErr(w, http.StatusNotFound, "文件不存在")
			return
		}
		secret := apkSigningSecret()
		if secret == "" {
			writeErr(w, http.StatusServiceUnavailable, "服务端未配置 APK 签名密钥")
			return
		}
		q := r.URL.Query()
		if !verifyApkSignature(r.URL.Path, q.Get("exp"), q.Get("sig"), secret, time.Now()) {
			writeErr(w, http.StatusForbidden, "下载链接无效或已过期")
			return
		}
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, filepath.Join(dir, name))
	}
}
