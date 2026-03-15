package proxy

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

// New creates a reverse proxy targeting the given upstream URL.
// Supports both HTTP and HTTPS upstreams (e.g. https://api.anthropic.com).
// All headers — including Authorization, x-api-key, anthropic-version — are
// forwarded untouched.
func New(upstream string) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(upstream)
	if err != nil {
		return nil, fmt.Errorf("parse upstream URL %q: %w", upstream, err)
	}

	rp := httputil.NewSingleHostReverseProxy(target)

	// TLS-capable transport with sensible timeouts.
	rp.Transport = &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: false, // enforce cert validation
		},
		DisableCompression:    true,              // ← add this line
		ResponseHeaderTimeout: 120 * time.Second, // LLM responses can be slow
		IdleConnTimeout:       90 * time.Second,
	}

	// Extend the default Director: fix Host header for the upstream.
	// Do NOT strip or modify any other headers — pass everything through.
	base := rp.Director
	rp.Director = func(req *http.Request) {
		base(req)
		req.Host = target.Host
		// Remove Accept-Encoding so upstream returns plain uncompressed responses.
		// Anthropic's SSE streams use incremental gzip flushes which cannot be
		// buffered and decoded as a single gzip member.
		req.Header.Del("Accept-Encoding")
	}

	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		fmt.Printf("[proxy] upstream error (%s): %v\n", r.URL.Path, err)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}

	return rp, nil
}
