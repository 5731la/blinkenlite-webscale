package altcha

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDisabledMiddlewarePassesThrough(t *testing.T) {
	m := NewMiddleware(Options{Enabled: false}, slog.Default())
	called := false
	h := m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/presets", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !called {
		t.Error("disabled middleware should pass through")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestEnabledMiddlewareRejectsMissingPayload(t *testing.T) {
	m := NewMiddleware(Options{Enabled: true, HMACSecret: "***"}, slog.Default())
	h := m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/presets", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 for missing payload, got %d", rec.Code)
	}
}

func TestEnabledMiddlewareRejectsBadPayload(t *testing.T) {
	m := NewMiddleware(Options{Enabled: true, HMACSecret: "***"}, slog.Default())
	h := m.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/presets", nil)
	req.Header.Set("X-Altcha-Payload", `{"garbage":true}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 for bad payload, got %d", rec.Code)
	}
}

func TestChallengeGenerationAndVerification(t *testing.T) {
	m := NewMiddleware(Options{
		Enabled:    true,
		HMACSecret: "test-secret-key-for-unit-tests-only",
		Cost:       100, // low cost for fast test
		MaxTimeSec: 60,
		Algorithm:  "PBKDF2-SHA256",
	}, slog.Default())

	chal, err := m.GenerateChallenge()
	if err != nil {
		t.Fatalf("GenerateChallenge: %v", err)
	}
	if chal.Parameters.Nonce == "" {
		t.Fatal("challenge has empty nonce")
	}

	// Verify that a nonsense solution is rejected
	badPayload := map[string]any{
		"challenge": *chal,
		"solution":  map[string]any{"counter": 99999, "derivedKey": "wrong"},
	}
	body, _ := json.Marshal(badPayload)
	if err := m.VerifyPayload(string(body)); err == nil {
		t.Error("expected error for invalid solution")
	}
}
func TestHandlerServesChallengeWhenEnabled(t *testing.T) {
	m := NewMiddleware(Options{Enabled: true, HMACSecret: "***"}, slog.Default())
	h := m.Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/altcha/challenge", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
	var chal struct {
		Parameters struct {
			Nonce string `json:"nonce"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &chal); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if chal.Parameters.Nonce == "" {
		t.Error("empty nonce in challenge response")
	}
}

func TestHandlerReturns503WhenDisabled(t *testing.T) {
	m := NewMiddleware(Options{Enabled: false}, slog.Default())
	h := m.Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/altcha/challenge", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503 when disabled, got %d", rec.Code)
	}
}