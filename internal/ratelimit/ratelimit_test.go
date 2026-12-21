package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAllow_UnderLimit(t *testing.T) {
	l := New(3, time.Minute)
	for range 3 {
		if !l.Allow("1.2.3.4") {
			t.Fatal("expected allowed under limit")
		}
	}
}

func TestAllow_OverLimit(t *testing.T) {
	l := New(2, time.Minute)
	l.Allow("1.2.3.4")
	l.Allow("1.2.3.4")
	if l.Allow("1.2.3.4") {
		t.Fatal("expected blocked over limit")
	}
}

func TestAllow_DifferentIPsIndependent(t *testing.T) {
	l := New(1, time.Minute)
	l.Allow("1.1.1.1")
	if !l.Allow("2.2.2.2") {
		t.Fatal("different IPs should be independent")
	}
}

func TestAllow_WindowExpiry(t *testing.T) {
	l := New(1, 50*time.Millisecond)
	l.Allow("1.2.3.4")
	if l.Allow("1.2.3.4") {
		t.Fatal("should be blocked within window")
	}
	time.Sleep(60 * time.Millisecond)
	if !l.Allow("1.2.3.4") {
		t.Fatal("should be allowed after window expires")
	}
}

func TestMiddleware_Returns429(t *testing.T) {
	l := New(1, time.Minute)
	h := l.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/presets", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("first request should pass, got %d", rec.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/api/presets", nil)
	req2.RemoteAddr = "10.0.0.1:1234"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second request should get 429, got %d", rec2.Code)
	}
}

func TestClientIP_Extraction(t *testing.T) {
	cases := []struct{ header, addr, want string }{
		{"", "192.168.1.1:5000", "192.168.1.1"},
		{"10.0.0.1, 10.0.0.2", "192.168.1.1:5000", "10.0.0.1"},
		{"  172.16.0.1  ", "192.168.1.1:5000", "172.16.0.1"},
		{"", "", ""},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.addr
		if c.header != "" {
			r.Header.Set("X-Forwarded-For", c.header)
		}
		got := clientIP(r)
		if got != c.want {
			t.Errorf("clientIP(%q, %q) = %q, want %q", c.header, c.addr, got, c.want)
		}
	}
}