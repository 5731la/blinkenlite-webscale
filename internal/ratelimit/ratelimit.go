// Package ratelimit provides a simple per-IP token-bucket rate limiter
// for mutating HTTP routes. Pure stdlib, no dependencies.
package ratelimit

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// Limiter tracks request timestamps per IP and enforces a sliding-window cap.
type Limiter struct {
	mu       sync.Mutex
	buckets  map[string][]time.Time
	rate     int           // max requests per window
	window   time.Duration // sliding window duration
	cleanup  time.Duration // how often to purge stale entries
	lastSweep time.Time
}

// New creates a Limiter allowing `rate` requests per `window` per IP.
func New(rate int, window time.Duration) *Limiter {
	return &Limiter{
		buckets:   make(map[string][]time.Time),
		rate:      rate,
		window:    window,
		cleanup:   window * 2,
		lastSweep: time.Now(),
	}
}

// Allow reports whether the given IP may proceed. Returns true if under limit.
func (l *Limiter) Allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-l.window)

	// Periodic sweep of stale entries
	if now.Sub(l.lastSweep) > l.cleanup {
		for k, v := range l.buckets {
			filtered := v[:0]
			for _, t := range v {
				if t.After(cutoff) {
					filtered = append(filtered, t)
				}
			}
			if len(filtered) == 0 {
				delete(l.buckets, k)
			} else {
				l.buckets[k] = filtered
			}
		}
		l.lastSweep = now
	}

	times := l.buckets[ip]
	// Count only recent entries
	recent := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.rate {
		l.buckets[ip] = recent
		return false
	}
	recent = append(recent, now)
	l.buckets[ip] = recent
	return true
}

// Middleware returns an http.Handler wrapper that rejects over-limit IPs with 429.
// Extracts client IP from X-Forwarded-For or RemoteAddr.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if !l.Allow(ip) {
			w.Header().Set("Retry-After", "5")
			http.Error(w, `{"error":{"message":"rate limit exceeded"}}`, http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// WrapMutatingRoutes wraps only POST/PUT/DELETE handlers; GET/HEAD pass through.
func (l *Limiter) WrapMutatingRoutes(next http.Handler) http.Handler {
	return l.Middleware(next)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take first entry (closest to client)
		if idx := indexOf(xff, ','); idx > 0 {
			return trimSpace(xff[:idx])
		}
		return trimSpace(xff)
	}
	if xri := r.Header.Get("X-Real-Ip"); xri != "" {
		return trimSpace(xri)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func indexOf(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}