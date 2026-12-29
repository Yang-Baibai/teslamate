package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func bigJSON() []byte {
	var b strings.Builder
	b.WriteString("[\n")
	for i := 0; i < 80; i++ {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString(`{"id":` + strconv.Itoa(i) + `,"distance_km":123.45,"duration_min":67,"note":"trip"}`)
	}
	b.WriteString("\n]")
	return []byte(b.String())
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer r.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	return out
}

func serveGzip(t *testing.T, method, accept string, handler func(http.ResponseWriter)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/x", nil)
	if accept != "" {
		req.Header.Set("Accept-Encoding", accept)
	}
	rec := httptest.NewRecorder()
	gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler(w) })).ServeHTTP(rec, req)
	return rec
}

func TestGzipMiddlewareCompressesLargeJSON(t *testing.T) {
	body := bigJSON()
	rec := serveGzip(t, "GET", "gzip", func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write(body)
	})
	if rec.Code != 200 {
		t.Fatalf("code = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q", got)
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("Vary = %q", rec.Header().Get("Vary"))
	}
	if bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatal("响应体未被压缩")
	}
	if !bytes.Equal(gunzip(t, rec.Body.Bytes()), body) {
		t.Fatal("解压后与原文不一致")
	}
}

func TestGzipMiddlewarePlainWithoutAcceptEncoding(t *testing.T) {
	body := bigJSON()
	rec := serveGzip(t, "GET", "", func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("Content-Encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("未带 gzip 的 JSON 也要 Vary，实得 %q", rec.Header().Get("Vary"))
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatal("明文响应体被改动")
	}
}

func TestGzipMiddlewareQGzipZero(t *testing.T) {
	body := bigJSON()
	rec := serveGzip(t, "GET", "gzip;q=0", func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("gzip;q=0 仍被压缩：Content-Encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatal("明文响应体被改动")
	}
}

func TestGzipMiddlewareSkipsSmallJSON(t *testing.T) {
	body := []byte(`{"ok":true}`)
	rec := serveGzip(t, "GET", "gzip", func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("小体不应压缩：Content-Encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatal("Vary 缺失")
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatal("响应体被改动")
	}
}

func TestGzipMiddlewareSkipsNonJSON(t *testing.T) {
	body := bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 500)
	rec := serveGzip(t, "GET", "gzip", func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(body)
	})
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("非 JSON 不应压缩：Content-Encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Vary") != "" {
		t.Fatalf("非 JSON 不该加 Vary：%q", rec.Header().Get("Vary"))
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatal("二进制响应体被改动")
	}
}

func TestGzipMiddlewareRemovesContentLength(t *testing.T) {
	body := bigJSON()
	rec := serveGzip(t, "GET", "gzip", func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body) // 不显式调 WriteHeader（隐式 200）
	})
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q", rec.Header().Get("Content-Encoding"))
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Fatalf("压缩后 Content-Length 应为空，实得 %q", got)
	}
	if !bytes.Equal(gunzip(t, rec.Body.Bytes()), body) {
		t.Fatal("解压后与原文不一致")
	}
}

func TestGzipMiddlewareKeepsErrorStatus(t *testing.T) {
	body := []byte(`{"error":"token 无效"}`)
	rec := serveGzip(t, "GET", "gzip", func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write(body)
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("错误小体不应压缩：%q", rec.Header().Get("Content-Encoding"))
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatal("错误体被改动")
	}
}

func TestGzipMiddlewarePanicLeavesResponseForRecoverLogger(t *testing.T) {
	req := httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h := recoverLogger(gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"a":1}`))
		panic("boom")
	})))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("panic 后 code = %d，期望 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `{"a":1}`) {
		t.Fatal("panic 前写出的半截缓冲泄露到了响应里")
	}
}

func TestAcceptsGzip(t *testing.T) {
	cases := map[string]bool{
		"":                    false,
		"gzip":                true,
		"GZIP":                true,
		"deflate":             false,
		"x-gzip":              false,
		"br, gzip;q=0.5":      true,
		"gzip;q=0":            false,
		"gzip ; q=0.0":        false,
		"identity":            false,
		"deflate, gzip;q=1.0": true,
	}
	for in, want := range cases {
		if got := acceptsGzip(in); got != want {
			t.Errorf("acceptsGzip(%q) = %v，期望 %v", in, got, want)
		}
	}
}
