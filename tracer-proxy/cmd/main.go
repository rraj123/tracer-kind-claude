package main

import (
	"log"
	"net/http"

	"github.com/raj/tracer-proxy/config"
	"github.com/raj/tracer-proxy/internal/logger"
	"github.com/raj/tracer-proxy/internal/proxy"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	cfg.Print()

	lw, err := logger.NewWriter(cfg.LogFile)
	if err != nil {
		log.Fatalf("logger: %v", err)
	}
	defer lw.Close()

	rp, err := proxy.New(cfg.Upstream)
	if err != nil {
		log.Fatalf("proxy: %v", err)
	}

	// Middleware chain: TraceLogger → ReverseProxy → upstream
	handler := proxy.TraceLogger(lw, rp)

	if err := http.ListenAndServe(cfg.Addr, handler); err != nil {
		log.Fatalf("server: %v", err)
	}
}
