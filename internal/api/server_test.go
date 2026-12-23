// HTTP-layer tests for the api package: every route is exercised through
// net/http/httptest against the real mux, with nil dependencies standing in
// for absent services (the 503 paths) and doubles for live ones. DB-touching
// tests are build-tagged + env-gated like internal/db.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/5731la/blinkenlite-webscale/internal/config"
	"github.com/5731la/blinkenlite-webscale/internal/llm"
)

func testConfig() *config.Config {
	return &config.Config{
		Port:               8080,
		DataDir:            os.TempDir(),
		DeviceAddr:         "192.0.2.1:1234",
		SendMaxDuration:    0,
		MaxConcurrentSends: 4,
		AltchaEnabled:      true,
		LLMEnabled:         true,
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	static := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html>test</html>")}}
	srv := New(testConfig(), log, static)
	srv.SetStore(nil) // exercises 503 paths unless a test replaces it
	return srv
}

func doRequest(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		r = httptest.NewRequest(method, path, strings.NewReader(string(b)))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// --- health & config ---

func TestHandleHealth(t *testing.T) {
	srv := newTestServer(t)
	w := doRequest(t, srv.Handler(), http.MethodGet, "/healthz", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("expected status=ok, got %v", body["status"])
	}
	if body["version"] != Version {
		t.Errorf("expected version=%q, got %v", Version, body["version"])
	}
}

func TestHandleConfig(t *testing.T) {
	srv := newTestServer(t)
	srv.cfg.AltchaEnabled = true
	srv.cfg.LLMEnabled = false
	srv.cfg.DeviceAddr = "10.0.0.5:9999"

	w := doRequest(t, srv.Handler(), http.MethodGet, "/api/config", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["altchaEnabled"] != true {
		t.Error("expected altchaEnabled=true")
	}
	if body["llmEnabled"] != false {
		t.Error("expected llmEnabled=false")
	}
	if body["deviceAddr"] != "10.0.0.5:9999" {
		t.Errorf("unexpected deviceAddr: %v", body["deviceAddr"])
	}
	gd, ok := body["gridDefaults"].(map[string]any)
	if !ok {
		t.Fatal("missing gridDefaults object")
	}
	if gd["width"] != float64(56) || gd["pixels"] != float64(1032) {
		t.Errorf("unexpected gridDefaults: %v", gd)
	}
}

// --- preset CRUD nil-store guards ---

func TestPresetNilStoreReturns503(t *testing.T) {
	srv := newTestServer(t) // store == nil
	h := srv.Handler()

	tests := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/presets", nil},
		{http.MethodGet, "/api/presets/anything", nil},
		{http.MethodPost, "/api/presets", map[string]string{"name": "x", "code": "r=1;"}},
		{http.MethodPut, "/api/presets/x", map[string]string{"name": "x"}},
		{http.MethodDelete, "/api/presets/x", nil},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := doRequest(t, h, tc.method, tc.path, tc.body)
			if w.Code != http.StatusServiceUnavailable {
				t.Errorf("expected 503, got %d: %s", w.Code, w.Body.String())
			}
			var body map[string]any
			json.Unmarshal(w.Body.Bytes(), &body)
			errObj, _ := body["error"].(map[string]any)
			msg, _ := errObj["message"].(string)
			if !strings.Contains(msg, "database unavailable") {
				t.Errorf("expected 'database unavailable' message, got %q", msg)
			}
		})
	}
}

// --- send nil-manager guard ---

func TestSendNilManagerReturns503(t *testing.T) {
	srv := newTestServer(t) // mgr == nil
	h := srv.Handler()

	w := doRequest(t, h, http.MethodPost, "/api/send", map[string]any{"code": "r=1;"})
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("send: expected 503, got %d", w.Code)
	}

	w = doRequest(t, h, http.MethodGet, "/api/sends", nil)
	if w.Code != http.StatusOK {
		t.Errorf("list sends should return empty array even without manager, got %d", w.Code)
	}
	var arr []any
	json.Unmarshal(w.Body.Bytes(), &arr)
	if len(arr) != 0 {
		t.Errorf("expected empty array, got %v", arr)
	}

	w = doRequest(t, h, http.MethodDelete, "/api/sends/abc", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("stop send: expected 503, got %d", w.Code)
	}
}

// --- compose-preview (no external deps needed) ---

func TestComposePreviewHappyPath(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	body := map[string]any{
		"code":       "r = x;\ng = y;\nb = time;",
		"mode":       "scroll_right",
		"grid_width": 56,
		"speed":      2.0,
	}
	w := doRequest(t, h, http.MethodPost, "/api/compose-preview", body)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp composePreviewResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(resp.ComposedCode, "OFF") && !strings.Contains(resp.ComposedCode, "SHIM") {
		t.Error("composed output missing transform prologue")
	}
	if !strings.Contains(resp.ComposedCode, "r = x;") {
		t.Error("user code not preserved in composed output")
	}
}

func TestComposePreviewInvalidJSON(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/compose-preview", strings.NewReader("{bad json"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestComposePreviewDefaultSpeed(t *testing.T) {
	srv := newTestServer(t)
	// speed omitted → server defaults to 1.0
	body := map[string]any{"code": "r=1;", "mode": "repeat", "grid_width": 56}
	w := doRequest(t, srv.Handler(), http.MethodPost, "/api/compose-preview", body)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp composePreviewResponse
	json.Unmarshal(w.Body.Bytes(), &resp)
	if !strings.Contains(resp.ComposedCode, "TIME = (time * 1) / 27.0;") {
		t.Errorf("expected default speed=1 in TIME formula, got:\n%s", resp.ComposedCode)
	}
}

// --- LLM generate nil-generator guard ---

func TestLLMGenerateNilGenReturns503(t *testing.T) {
	srv := newTestServer(t) // gen == nil
	w := doRequest(t, srv.Handler(), http.MethodPost, "/api/llm/generate", map[string]string{"prompt": "rainbow"})
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
}

func TestLLMGenerateEmptyPromptReturns400(t *testing.T) {
	srv := newTestServer(t)
	srv.SetGenerator(llm.NewDisabled()) // must be non-nil to reach prompt validation
	w := doRequest(t, srv.Handler(), http.MethodPost, "/api/llm/generate", map[string]string{"prompt": "   "})
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for blank prompt, got %d: %s", w.Code, w.Body.String())
	}
}

// --- SPA fallback routing ---

func TestSPAFallback(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()

	// httptest.NewRequest omits Host when not set; FileServerFS redirects
	// Host-less requests with 301. Set it explicitly.
	newReq := func(method, path string) *http.Request {
		r := httptest.NewRequest(method, path, nil)
		r.Host = "localhost"
		return r
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, newReq(http.MethodGet, "/"))
	if w.Code != http.StatusOK {
		t.Fatalf("root: expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "<html>") {
		t.Error("root did not serve index.html content")
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, newReq(http.MethodGet, "/edit/some-preset"))
	if w.Code != http.StatusOK {
		t.Fatalf("spa fallback: expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "<html>") {
		t.Error("spa fallback did not serve index.html")
	}
}
