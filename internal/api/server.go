// Package api wires the HTTP surface of blinkenlite-webscale.
package api

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	pathpkg "path"
	"strings"
	"time"

	"github.com/5731la/blinkenlite-webscale/internal/altcha"
	"github.com/5731la/blinkenlite-webscale/internal/config"
	"github.com/5731la/blinkenlite-webscale/internal/db"
	"github.com/5731la/blinkenlite-webscale/internal/llm"
	"github.com/5731la/blinkenlite-webscale/internal/ratelimit"
	"github.com/5731la/blinkenlite-webscale/internal/sender"
)

// Server holds shared dependencies for the API handlers.
type Server struct {
	cfg         *config.Config
	log         *slog.Logger
	start       time.Time
	static      fs.FS
	store       *db.Store
	mgr         *sender.Manager
	altcha      *altcha.Middleware
	rateLimiter *ratelimit.Limiter
	gen         llm.Generator
}

// New builds the Server. static should be the embedded frontend FS.
func New(cfg *config.Config, log *slog.Logger, static fs.FS) *Server {
	return &Server{cfg: cfg, log: log, start: time.Now(), static: static}
}

// SetStore attaches the preset store after construction (called by main).
func (s *Server) SetStore(store *db.Store) { s.store = store }

// SetAltcha attaches the ALTCHA middleware after construction (called by main).
func (s *Server) SetAltcha(mw *altcha.Middleware) { s.altcha = mw }

// SetRateLimiter attaches the per-IP rate limiter after construction.
func (s *Server) SetRateLimiter(rl *ratelimit.Limiter) { s.rateLimiter = rl }

// Handler returns the root HTTP handler with middleware and routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	s.registerPresetRoutes(mux)
	s.registerSendRoutes(mux)
	s.registerLLMRoutes(mux)
	if s.altcha != nil {
		mux.HandleFunc("GET /api/altcha/challenge", s.altcha.Handler())
	}

	// Static frontend (SPA fallback to index.html for unknown paths).
	mux.Handle("/", spaHandler(s.static))

	var handler http.Handler = withMiddleware(s.log, mux)
	if s.rateLimiter != nil {
		handler = s.rateLimiter.Middleware(handler)
	}
	return handler
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"uptime":  time.Since(s.start).Seconds(),
		"version": Version,
	})
}

// handleConfig exposes public client configuration.
func (s *Server) handleConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"altchaEnabled": s.cfg.AltchaEnabled,
		"llmEnabled":    s.cfg.LLMEnabled,
		"deviceAddr":    s.cfg.DeviceAddr,
		"gridDefaults": map[string]any{
			"width":  56,
			"height": 19,
			"pixels": 1032,
		},
	})
}

// Version is set at build time via -ldflags; empty in dev.
var Version = "dev"

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// spaHandler serves static files, falling back to index.html for SPA routes.
// Deliberately NOT built on http.FileServerFS: ServeFile issues a 301 to "./"
// for any path ending in /index.html and cleans relative paths, which turns
// deep links (/edit/<slug>) and SPA fallback into redirect loops. Serving the
// bytes directly with ServeContent has no such path rewriting. Unknown paths
// (including directories and invalid fs paths, which fs.ReadFile rejects)
// fall through to index.html so client-side routing takes over.
func spaHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		data, err := fs.ReadFile(fsys, name)
		if err != nil || name == "" {
			data, err = fs.ReadFile(fsys, "index.html")
			if err != nil {
				http.Error(w, "frontend assets missing", http.StatusInternalServerError)
				return
			}
			name = "index.html"
		}
		if ct := mime.TypeByExtension(pathpkg.Ext(name)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	})
}

func withMiddleware(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.code,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote", r.RemoteAddr,
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush passes through so SSE handlers keep working behind the recorder.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
