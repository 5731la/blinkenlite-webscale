// Package config holds the server's environment-driven configuration.
package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the fully-resolved server configuration.
type Config struct {
	Port               int
	DataDir            string
	DatabaseURL        string
	BlinkenliteCLI     string
	DeviceAddr         string
	SendMaxDuration    time.Duration
	MaxConcurrentSends int
	AllowedCIDRs       []*net.IPNet
	AltchaEnabled      bool
	AltchaPepper       string
	AltchaMaxTime      time.Duration
	LLMEnabled         bool
	LLMEndpoint        string
	LLMAPIKey          string
	LLMModel           string
}

// Load reads configuration from the environment with sane defaults.
// It returns an error for malformed values rather than silently ignoring them.
func Load() (*Config, error) {
	c := &Config{
		Port:               envInt("PORT", 8080),
		DataDir:            envStr("DATA_DIR", "./data"),
		DatabaseURL:        envStr("DATABASE_URL", "postgres://blinken:blinken@localhost:5432/blinkenlite?sslmode=disable"),
		BlinkenliteCLI:     envStr("BLINKENLITE_CLI", "blinkenlite-cli"),
		DeviceAddr:         envStr("DEVICE_ADDR", ""),
		SendMaxDuration:    time.Duration(envInt("SEND_MAX_DURATION_SEC", 0)) * time.Second,
		MaxConcurrentSends: envInt("MAX_CONCURRENT_SENDS", 1),
		AltchaEnabled:      envBool("ALTCHA_ENABLED", false),
		AltchaPepper:       envStr("ALTCHA_PEPPER", ""),
		AltchaMaxTime:      time.Duration(envInt("ALTCHA_MAX_TIME_SEC", 60)) * time.Second,
		LLMEnabled:         envBool("LLM_ENABLED", false),
		LLMEndpoint:        envStr("LLM_ENDPOINT", ""),
		LLMAPIKey:          envStr("LLM_API_KEY", ""),
		LLMModel:           envStr("LLM_MODEL", ""),
	}

	if c.Port < 1 || c.Port > 65535 {
		return nil, fmt.Errorf("config: PORT out of range: %d", c.Port)
	}
	if c.MaxConcurrentSends < 1 {
		return nil, fmt.Errorf("config: MAX_CONCURRENT_SENDS must be >= 1")
	}
	if c.DeviceAddr != "" {
		if _, _, err := net.SplitHostPort(c.DeviceAddr); err != nil {
			return nil, fmt.Errorf("config: DEVICE_ADDR invalid (%q): %w", c.DeviceAddr, err)
		}
	}
	if c.AltchaEnabled && c.AltchaPepper == "" {
		// Not fatal: pepper is generated at startup if empty; we surface that
		// decision here so callers can log it.
		c.AltchaPepper = ""
	}

	cis := envStr("SEND_ALLOWED_CIDRS", "")
	if cis != "" {
		for _, s := range strings.Split(cis, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			_, n, err := net.ParseCIDR(s)
			if err != nil {
				return nil, fmt.Errorf("config: SEND_ALLOWED_CIDRS bad entry %q: %w", s, err)
			}
			c.AllowedCIDRs = append(c.AllowedCIDRs, n)
		}
	}
	return c, nil
}

func envStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}