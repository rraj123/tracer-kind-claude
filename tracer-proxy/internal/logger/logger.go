package logger

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
)

// TraceEntry is the full record written once per proxied request.
type TraceEntry struct {
	TraceID   string        `json:"trace_id"`
	Timestamp string        `json:"timestamp"`
	LatencyMs float64       `json:"latency_ms"`
	Request   TraceRequest  `json:"request"`
	Response  TraceResponse `json:"response"`
}

type TraceRequest struct {
	Method     string            `json:"method"`
	Path       string            `json:"path"`
	RemoteAddr string            `json:"remote_addr"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

type TraceResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// Writer writes trace entries to a JSON file and pretty stdout.
type Writer struct {
	mu   sync.Mutex
	file *os.File
}

func NewWriter(path string) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("open log file %q: %w", path, err)
	}
	return &Writer{file: f}, nil
}

func (w *Writer) Close() error {
	return w.file.Close()
}

func (w *Writer) Write(e TraceEntry) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	// NDJSON — one JSON object per line
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w.file, "%s\n", line); err != nil {
		return err
	}

	printPretty(e)
	return nil
}

// ── pretty stdout ────────────────────────────────────────────────────────────

const (
	colReset  = "\033[0m"
	colCyan   = "\033[36m"
	colGreen  = "\033[32m"
	colYellow = "\033[33m"
	colRed    = "\033[31m"
	colGray   = "\033[90m"
	colBold   = "\033[1m"
)

func statusColor(code int) string {
	switch {
	case code < 300:
		return colGreen
	case code < 400:
		return colYellow
	default:
		return colRed
	}
}

func printPretty(e TraceEntry) {
	sep := strings.Repeat("─", 72)

	fmt.Printf("\n%s%s%s\n", colCyan, sep, colReset)
	fmt.Printf("  %s▶ TRACE%s  %s%s%s   %s%s%s\n",
		colBold, colReset,
		colGray, e.Timestamp, colReset,
		colCyan, e.TraceID, colReset,
	)
	fmt.Printf("%s%s%s\n", colCyan, sep, colReset)

	fmt.Printf("  %s[REQ]%s  %s %s   from %s\n",
		colBold, colReset, e.Request.Method, e.Request.Path, e.Request.RemoteAddr)
	printHeaders(e.Request.Headers)
	if e.Request.Body != "" {
		fmt.Printf("  %sbody:%s  %s\n", colGray, colReset, truncate(e.Request.Body, 300))
	}

	fmt.Printf("  %s[RES]%s  %s%d%s   %.2f ms\n",
		colBold, colReset,
		statusColor(e.Response.Status), e.Response.Status, colReset,
		e.LatencyMs,
	)
	printHeaders(e.Response.Headers)
	if e.Response.Body != "" {
		fmt.Printf("  %sbody:%s  %s\n", colGray, colReset, truncate(e.Response.Body, 300))
	}

	fmt.Printf("%s%s%s\n\n", colCyan, sep, colReset)
}

func printHeaders(h map[string]string) {
	for k, v := range h {
		fmt.Printf("         %s%-30s%s %s\n", colGray, k+":", colReset, v)
	}
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + " …"
}
