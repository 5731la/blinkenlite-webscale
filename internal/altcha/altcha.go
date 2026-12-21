// Package altcha provides ALTCHA v2 proof-of-work challenge creation and
// verification middleware for blinkenlite-webscale.
package altcha

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	altcha "github.com/altcha-org/altcha-lib-go/v2"
)

// Options holds server-side ALTCHA configuration.
type Options struct {
	Enabled        bool
	HMACSecret     string // shared secret for signing challenges AND verifying solutions; generated randomly if empty when enabled
	Cost           int    // PoW difficulty exponent (default 16000)
	MaxTimeSec     int    // payload validity window in seconds (default 60)
	Algorithm      string // PBKDF2-SHA256 by default
}

// DefaultOptions returns sensible defaults with disabled state.
func DefaultOptions() Options {
	return Options{
		Enabled:   false,
		Cost:      16000,
		MaxTimeSec: 60,
		Algorithm: "PBKDF2/SHA-256",
	}
}

// Middleware wraps mutating HTTP handlers with ALTCHA verification.
// Reads the solution from X-Altcha-Payload header (JSON) or form field.
// When disabled, passes through unconditionally.
type Middleware struct {
	opts Options
	log  *slog.Logger
}

// NewMiddleware constructs a verification middleware.
func NewMiddleware(opts Options, log *slog.Logger) *Middleware {
	if opts.HMACSecret == "" && opts.Enabled {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		opts.HMACSecret = fmt.Sprintf("%x", b)
		log.Warn("altcha: no HMAC secret configured; generated ephemeral key (challenges invalidated on restart)")
	}
	if opts.Cost <= 0 {
		opts.Cost = 16000
	}
	if opts.MaxTimeSec <= 0 {
		opts.MaxTimeSec = 60
	}
	if opts.Algorithm == "" {
		opts.Algorithm = "PBKDF2/SHA-256"
	}
	return &Middleware{opts: opts, log: log}
}

// GenerateChallenge creates a fresh PoW challenge for client-side solving.
// Returns the Challenge struct directly (serialized as {parameters, signature})
// because the altcha JS widget expects the v2 format at the top level, NOT
// wrapped in a "challenge" key (which it misinterprets as a v1 challenge needing migration).
func (m *Middleware) GenerateChallenge() (*altcha.Challenge, error) {
	expires := time.Now().Add(time.Duration(m.opts.MaxTimeSec) * time.Second)
	chal, err := altcha.CreateChallenge(altcha.CreateChallengeOptions{
		Algorithm:              m.opts.Algorithm,
		Cost:                   m.opts.Cost,
		ExpiresAt:              &expires,
		HMACKeySignatureSecret: m.opts.HMACSecret,
		HMACSignatureSecret:    m.opts.HMACSecret,
	})
	if err != nil {
		return nil, fmt.Errorf("altcha: create challenge: %w", err)
	}
	return &chal, nil
}

// VerifyPayload validates a client-submitted solution.
// The altcha JS widget v3 sends the payload as a base64-encoded JSON string
// (btoa(JSON.stringify({challenge, solution}))), so we must decode before parsing.
func (m *Middleware) VerifyPayload(payloadJSON string) error {
	raw := []byte(payloadJSON)
	// Try base64 decode first; if it fails, treat as raw JSON.
	if decoded, err := base64.StdEncoding.DecodeString(payloadJSON); err == nil {
		raw = decoded
	}
	var p altcha.Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("altcha: invalid payload JSON: %w", err)
	}
	m.log.Info("altcha verify: challenge params", "algorithm", p.Challenge.Parameters.Algorithm, "keySig", len(p.Challenge.Parameters.KeySignature) > 0, "sig", len(p.Challenge.Signature) > 0, "counter", p.Solution.Counter, "derivedKeyLen", len(p.Solution.DerivedKey))
	result, err := altcha.VerifySolution(altcha.VerifySolutionOptions{
		Challenge:               p.Challenge,
		Solution:                p.Solution,
		HMACSignatureSecret:     m.opts.HMACSecret,
		HMACKeySignatureSecret:  m.opts.HMACSecret,
		DeriveKey:               altcha.DeriveKeyPBKDF2(),
	})
	if err != nil {
		m.log.Error("altcha verify error", "err", err)
		return fmt.Errorf("altcha: verify error: %w", err)
	}
	if result.InvalidSignature != nil && *result.InvalidSignature {
		m.log.Warn("altcha verify: invalid signature")
	}
	if result.InvalidSolution != nil && *result.InvalidSolution {
		m.log.Warn("altcha verify: invalid solution")
	}
	if !result.Verified {
		m.log.Warn("altcha verify: not verified", "expired", result.Expired, "invalidSig", result.InvalidSignature, "invalidSol", result.InvalidSolution)
		return errors.New("altcha: proof-of-work not verified")
	}
	return nil
}

// Handler returns an http.HandlerFunc that serves challenge generation (GET).
func (m *Middleware) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !m.opts.Enabled {
			writeJSONErr(w, http.StatusServiceUnavailable, "altcha is disabled on this instance")
			return
		}
		chal, err := m.GenerateChallenge()
		if err != nil {
			m.log.Error("altcha challenge generation failed", "err", err)
			writeJSONErr(w, http.StatusInternalServerError, "internal error")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chal)
	}
}

// Wrap protects a handler: requires valid X-Altcha-Payload header when enabled.
func (m *Middleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.opts.Enabled {
			next.ServeHTTP(w, r)
			return
		}
		// Only protect mutating methods. GET/HEAD/OPTIONS are always allowed
		// so the frontend can load config, fetch challenges, and serve static
		// assets without proof-of-work.
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		payload := r.Header.Get("X-Altcha-Payload")
		if payload == "" {
			if err := r.ParseForm(); err == nil {
				payload = r.FormValue("altcha_payload")
			}
		}
		if payload == "" {
			writeJSONErr(w, http.StatusForbidden, "missing ALTCHA proof-of-work payload")
			return
		}
		if err := m.VerifyPayload(payload); err != nil {
			m.log.Warn("altcha verification failed", "remote", r.RemoteAddr, "err", err)
			writeJSONErr(w, http.StatusForbidden, "invalid proof-of-work")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSONErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"message": msg},
	})
}

// ConfigFromEnv builds Options from config values (call in main).
func ConfigFromEnv(enabled bool, hmacSecret string, maxTimeSec int) Options {
	o := DefaultOptions()
	o.Enabled = enabled
	o.HMACSecret = hmacSecret
	if maxTimeSec > 0 {
		o.MaxTimeSec = maxTimeSec
	}
	return o
}