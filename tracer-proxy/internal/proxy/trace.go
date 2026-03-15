package proxy

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/raj/tracer-proxy/internal/logger"
)

// responseRecorder wraps ResponseWriter to capture status code and body.
type responseRecorder struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (r *responseRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	r.buf.Write(b)
	return r.ResponseWriter.Write(b)
}

// TraceLogger is a middleware that:
//  1. Injects X-Trace-Id if not present
//  2. Captures the full request body (restoring it for the next handler)
//  3. Captures the full response body and status
//  4. Writes a TraceEntry to the log writer
func TraceLogger(lw *logger.Writer, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// Honour existing trace ID or generate a fresh one
		traceID := r.Header.Get("X-Trace-Id")
		if traceID == "" {
			traceID = newUUID()
			r.Header.Set("X-Trace-Id", traceID)
		}

		// Capture request body, restore for downstream
		reqBody, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewBuffer(reqBody))

		reqHeaders := flattenHeaders(r.Header)

		// Wrap ResponseWriter to intercept the response
		rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		latencyMs := float64(time.Since(start).Microseconds()) / 1000.0

		// Decompress response body for logging if gzip-encoded.
		// The compressed bytes are already written to the client via rec.ResponseWriter,
		// so we only need readable content for the log.
		// respBody := rec.buf.String()
		// if rec.Header().Get("Content-Encoding") == "gzip" {
		// 	if decoded, err := gunzip(rec.buf.Bytes()); err == nil {
		// 		respBody = decoded
		// 	}
		// }

		entry := logger.TraceEntry{
			TraceID:   traceID,
			Timestamp: start.UTC().Format(time.RFC3339Nano),
			LatencyMs: latencyMs,
			Request: logger.TraceRequest{
				Method:     r.Method,
				Path:       r.URL.Path,
				RemoteAddr: r.RemoteAddr,
				Headers:    reqHeaders,
				Body:       string(reqBody),
			},
			Response: logger.TraceResponse{
				Status:  rec.status,
				Headers: flattenHeaders(rec.Header()),
				Body:    rec.buf.String(),
			},
		}

		if err := lw.Write(entry); err != nil {
			fmt.Printf("[tracer] log write error: %v\n", err)
		}
	})
}

func flattenHeaders(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for k, v := range h {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	return out
}

// gunzip decompresses gzip bytes and returns the plain text string.
func gunzip(b []byte) (string, error) {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	defer r.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// newUUID returns a random UUID v4 string (crypto/rand, no external deps).
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant bits
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
