package main

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

// gzipMiddleware 按需压缩 JSON 响应（评估与评审见 docs/41）。
//
// 规矩：
//   - 只压 Content-Type 含 "json" 的响应（图片 / APK 已是压缩格式，不压）；
//   - 小于 gzipMinBytes 的响应明文输出（小体收益约 0）；
//   - 所有 JSON 响应都带 Vary: Accept-Encoding（本次压没压都带）；
//   - WriteHeader 延迟到底层：先缓冲，超阈值或 handler 正常结束才真正写头
//     （底层 WriteHeader 一旦调用，之后删 Content-Length / 加 Content-Encoding 会被静默忽略）；
//   - handler panic 时不刷缓冲 —— 交给外层 recoverLogger 完整写 500。
//   - 只用标准库；不加开关（回滚靠镜像标签）。
const gzipMinBytes = 1024

// acceptsGzip 解析 Accept-Encoding：按逗号拆 token，gzip 且 q != 0 才算接受
// （gzip;q=0 表示明确拒绝）。
func acceptsGzip(ae string) bool {
	for _, part := range strings.Split(ae, ",") {
		fields := strings.Split(part, ";")
		if !strings.EqualFold(strings.TrimSpace(fields[0]), "gzip") {
			continue
		}
		q := 1.0
		for _, kv := range fields[1:] {
			p := strings.SplitN(strings.TrimSpace(kv), "=", 2)
			if len(p) == 2 && strings.EqualFold(strings.TrimSpace(p[0]), "q") {
				if v, err := strconv.ParseFloat(strings.TrimSpace(p[1]), 64); err == nil {
					q = v
				}
			}
		}
		return q > 0
	}
	return false
}

const (
	gzipUndecided = iota
	gzipBuffered
	gzipPlain
	gzipOn
)

type gzipResponseWriter struct {
	http.ResponseWriter
	acceptGzip  bool
	head        bool
	wroteHeader bool
	status      int
	mode        int
	varyAdded   bool
	buf         []byte
	gz          *gzip.Writer
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = code
	// 不向下写头：见类型注释（延迟写头）。
}

// decide 首次写出前判断走哪条路：压缩 / 明文 / 先缓冲。
func (w *gzipResponseWriter) decide() {
	h := w.ResponseWriter.Header()
	isJSON := strings.Contains(strings.ToLower(h.Get("Content-Type")), "json")
	if isJSON && !w.varyAdded {
		h.Add("Vary", "Accept-Encoding")
		w.varyAdded = true
	}
	noBody := w.head || w.status < 200 || w.status == http.StatusNoContent || w.status == http.StatusNotModified
	if isJSON && w.acceptGzip && !noBody && h.Get("Content-Encoding") == "" {
		w.mode = gzipBuffered
		return
	}
	w.mode = gzipPlain
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *gzipResponseWriter) startGzip() {
	h := w.ResponseWriter.Header()
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	w.mode = gzipOn
	w.ResponseWriter.WriteHeader(w.status)
	w.gz = gzip.NewWriter(w.ResponseWriter)
	if len(w.buf) > 0 {
		w.gz.Write(w.buf)
	}
	w.buf = nil
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.wroteHeader = true
		w.status = http.StatusOK
	}
	if w.mode == gzipUndecided {
		w.decide()
	}
	switch w.mode {
	case gzipOn:
		return w.gz.Write(p)
	case gzipPlain:
		return w.ResponseWriter.Write(p)
	}
	// gzipBuffered：先攒着，超阈值再开压。
	w.buf = append(w.buf, p...)
	if len(w.buf) > gzipMinBytes {
		w.startGzip()
	}
	return len(p), nil
}

// finish 只在 handler 正常返回后调用（panic 时不刷缓冲，让外层写 500）。
func (w *gzipResponseWriter) finish(normal bool) {
	if !normal || !w.wroteHeader {
		return
	}
	if w.mode == gzipUndecided {
		w.decide()
	}
	switch w.mode {
	case gzipBuffered:
		// 体量 <= 阈值：明文写出。
		w.ResponseWriter.WriteHeader(w.status)
		if len(w.buf) > 0 {
			w.ResponseWriter.Write(w.buf)
		}
	case gzipOn:
		w.gz.Close()
	}
}

// Flush 缓冲期被调用时立即按明文提交；压缩后转给 gzip.Writer。
func (w *gzipResponseWriter) Flush() {
	if w.mode == gzipUndecided && w.wroteHeader {
		w.decide()
	}
	switch w.mode {
	case gzipBuffered:
		w.ResponseWriter.WriteHeader(w.status)
		if len(w.buf) > 0 {
			w.ResponseWriter.Write(w.buf)
			w.buf = nil
		}
		w.mode = gzipPlain
	case gzipOn:
		w.gz.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap 让 http.ResponseController 能拿到底层 ResponseWriter。
func (w *gzipResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gw := &gzipResponseWriter{
			ResponseWriter: w,
			acceptGzip:     acceptsGzip(r.Header.Get("Accept-Encoding")),
			head:           r.Method == http.MethodHead,
		}
		normal := false
		defer func() { gw.finish(normal) }()
		next.ServeHTTP(gw, r)
		normal = true
	})
}
