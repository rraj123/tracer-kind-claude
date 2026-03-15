package config

import (
	"flag"
	"fmt"
	"os"
)

type Config struct {
	Addr     string // proxy listen address
	Upstream string // upstream service URL
	LogFile  string // path to NDJSON trace log
}

func Load() (*Config, error) {
	c := &Config{}

	flag.StringVar(&c.Addr, "addr", envOr("PROXY_ADDR", ":9090"),
		"proxy listen address  [env: PROXY_ADDR]")
	flag.StringVar(&c.Upstream, "upstream", envOr("PROXY_UPSTREAM", "https://api.anthropic.com"),
		"upstream service URL  [env: PROXY_UPSTREAM]")
	flag.StringVar(&c.LogFile, "log-file", envOr("LOG_FILE", "trace.log"),
		"NDJSON trace log path [env: LOG_FILE]")

	flag.Parse()

	if c.Upstream == "" {
		return nil, fmt.Errorf("upstream URL is required")
	}

	return c, nil
}

func (c *Config) Print() {
	fmt.Printf("tracer-proxy\n")
	fmt.Printf("  listen    %s\n", c.Addr)
	fmt.Printf("  upstream  %s\n", c.Upstream)
	fmt.Printf("  log-file  %s\n", c.LogFile)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
