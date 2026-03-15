package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type Response struct {
	TraceID   string        `json:"trace_id,omitempty"`
	Timestamp string        `json:"timestamp"`
	Request   RequestDetail `json:"request"`
}

type RequestDetail struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

func Echo(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	defer r.Body.Close()

	headers := make(map[string]string)
	for k, v := range r.Header {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}

	resp := Response{
		TraceID:   r.Header.Get("X-Trace-Id"),
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Request: RequestDetail{
			Method:  r.Method,
			Path:    r.URL.Path,
			Headers: headers,
			Body:    string(bodyBytes),
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Trace-Id", resp.TraceID)
	json.NewEncoder(w).Encode(resp)
}
