// Send API: HTTP/SSE layer over the hardened sender.Manager.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/5731la/blinkenlite-webscale/internal/db"
	"github.com/5731la/blinkenlite-webscale/internal/sender"
)

// SetSender attaches the sender manager after construction (called by main).
func (s *Server) SetSender(mgr *sender.Manager) { s.mgr = mgr }

type sendRequest struct {
	Code       string  `json:"code"`
	PresetSlug string  `json:"preset_slug"`
	Mode       string  `json:"mode"`
	GridWidth  int     `json:"grid_width"`
	Speed      float64 `json:"speed"`
	DeviceAddr string  `json:"device"`
}

type sendResponse struct {
	ID         string `json:"id"`
	DeviceAddr string `json:"device_addr"`
	Status     string `json:"status"`
}

// sendEvent is one SSE payload; fields are optional per the event kind.
type sendEvent struct {
	Event   string `json:"event"` // "frame" | "done" | "error"
	Frame   int    `json:"frame,omitempty"`
	Tms     int64  `json:"t_ms,omitempty"`
	Message string `json:"message,omitempty"`
}

func (s *Server) registerSendRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/send", s.handleSend)
	mux.HandleFunc("GET /api/sends", s.handleListSends)
	mux.HandleFunc("DELETE /api/sends/{id}", s.handleStopSend)
	mux.HandleFunc("GET /api/send/{id}/stream", s.handleStreamSend)
	mux.HandleFunc("POST /api/compose-preview", s.handleComposePreview)
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if s.mgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("sender not available"))
		return
	}
	var req sendRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid JSON body"))
		return
	}

	// Exactly one of code / preset_slug must be supplied.
	code := strings.TrimSpace(req.Code)
	slug := strings.TrimSpace(req.PresetSlug)
	if code != "" && slug != "" {
		writeJSON(w, http.StatusBadRequest, apiError("provide exactly one of code or preset_slug"))
		return
	}
	if slug != "" {
		if s.store == nil {
			writeJSON(w, http.StatusServiceUnavailable, apiError("database unavailable for preset lookup"))
			return
		}
		p, err := s.store.Get(r.Context(), slug)
		if err != nil {
			if errors.Is(err, db.ErrPresetNotFound) {
				writeJSON(w, http.StatusNotFound, apiError("preset not found"))
				return
			}
			s.serverError(w, "get preset for send", err)
			return
		}
		code = p.Code
	}
	if code == "" {
		writeJSON(w, http.StatusBadRequest, apiError("either code or preset_slug is required"))
		return
	}

	mode := sender.Mode(req.Mode)
	if mode == "" {
		mode = sender.ModeRepeat
	}
	gw := req.GridWidth
	if gw == 0 {
		gw = 56
	}
	speed := req.Speed
	if speed <= 0 {
		speed = 8.0
	}

	sd, err := s.mgr.Start(sender.Request{
		Code:        code,
		Mode:        mode,
		GridWidth:   gw,
		Speed:       speed,
		DeviceAddr:  req.DeviceAddr,
		DefaultAddr: s.cfg.DeviceAddr,
	})
	if err != nil {
		switch {
		case errors.Is(err, sender.ErrInvalidAddr),
			errors.Is(err, sender.ErrCodeTooLarge),
			errors.Is(err, sender.ErrCodeHasNUL),
			errors.Is(err, sender.ErrBadGridWidth):
			writeJSON(w, http.StatusBadRequest, apiError(err.Error()))
		default:
			s.serverError(w, "start send", err)
		}
		return
	}

	writeJSON(w, http.StatusAccepted, sendResponse{
		ID:         sd.ID,
		DeviceAddr: sd.DeviceAddr,
		Status:     "streaming",
	})
}

func (s *Server) handleListSends(w http.ResponseWriter, _ *http.Request) {
	if s.mgr == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, s.mgr.Active())
}

func (s *Server) handleStopSend(w http.ResponseWriter, r *http.Request) {
	if s.mgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("sender not available"))
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.mgr.Stop(id); err != nil {
		if errors.Is(err, sender.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, apiError("send not found"))
			return
		}
		s.serverError(w, "stop send", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleStreamSend relays the send's lifecycle as SSE: periodic frame heartbeat
// (with t_ms) until completion, then a terminal done/error event carrying the
// subprocess exit status and any stderr diagnostics. The CLI writes device
// frames directly to the device socket, so heartbeats report liveness + elapsed
// time rather than pixel data.
func (s *Server) handleStreamSend(w http.ResponseWriter, r *http.Request) {
	if s.mgr == nil {
		http.Error(w, "sender unavailable", http.StatusServiceUnavailable)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	sd, ok := s.mgr.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, apiError("send not found"))
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	start := time.Now()
	emit := func(ev sendEvent) {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, b)
		flusher.Flush()
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	// Capture the line channel once: each select iteration that re-invoked
	// Lines() would spawn a fresh reader goroutine. Draining keeps the pipes
	// flowing so the child never blocks on a full buffer.
	lines := sd.Lines()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sd.Done():
			err := sd.Err()
			if err != nil {
				emit(sendEvent{Event: "error", Tms: time.Since(start).Milliseconds(), Message: err.Error()})
			} else {
				emit(sendEvent{Event: "done", Tms: time.Since(start).Milliseconds(), Message: "stream ended"})
			}
			return
		case <-lines:
			// Drain subprocess output; only terminal events are surfaced.
		case <-ticker.C:
			emit(sendEvent{Event: "frame", Tms: time.Since(start).Milliseconds()})
		}
	}
}

type composePreviewRequest struct {
	Code      string  `json:"code"`
	Mode      string  `json:"mode"`
	GridWidth int     `json:"grid_width"`
	Speed     float64 `json:"speed"`
}

type composePreviewResponse struct {
	ComposedCode string `json:"composed_code"`
}

func (s *Server) handleComposePreview(w http.ResponseWriter, r *http.Request) {
	var req composePreviewRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid JSON body"))
		return
	}
	mode := sender.Mode(req.Mode)
	if mode == "" {
		mode = sender.ModeRepeat
	}
	gw := req.GridWidth
	if gw <= 0 {
		gw = 56
	}
	speed := req.Speed
	if speed <= 0 {
		speed = 1.0
	}
	composed := sender.ComposeProgram(req.Code, mode, gw, speed)
	writeJSON(w, http.StatusOK, composePreviewResponse{ComposedCode: composed})
}
