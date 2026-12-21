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
	Code        string  `json:"code"`
	PresetSlug  string  `json:"preset_slug"`
	Mode        string  `json:"mode"`
	GridWidth   int     `json:"grid_width"`
	Speed       float64 `json:"speed"`
	DeviceAddr  string  `json:"device"`
}

type sendResponse struct {
	ID         string `json:"id"`
	DeviceAddr string `json:"device_addr"`
	Status     string `json:"status"`
}

func (s *Server) registerSendRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/send", s.handleSend)
	mux.HandleFunc("GET /api/sends", s.handleListSends)
	mux.HandleFunc("DELETE /api/sends/{id}", s.handleStopSend)
	mux.HandleFunc("GET /api/send/{id}/stream", s.handleStreamSend)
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

	// Resolve code from preset if provided instead of raw code.
	code := strings.TrimSpace(req.Code)
	if code == "" && req.PresetSlug != "" {
		if s.store == nil {
			writeJSON(w, http.StatusServiceUnavailable, apiError("database unavailable for preset lookup"))
			return
		}
		p, err := s.store.Get(r.Context(), req.PresetSlug)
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
		case errors.Is(err, sender.ErrConcurrencyCap):
			w.Header().Set("Retry-After", "5")
			writeJSON(w, http.StatusTooManyRequests, apiError("concurrent send limit reached"))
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

// SSE stream endpoint. Emits periodic status until the send completes or client disconnects.
// Note: actual frame data is NOT relayed here (the CLI writes directly to device TCP);
// this provides lifecycle visibility only. For real-time pixel telemetry, see phase 6+ extension.
func (s *Server) handleStreamSend(w http.ResponseWriter, r *http.Request) {
	if s.mgr == nil {
		http.Error(w, "sender unavailable", http.StatusServiceUnavailable)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	sendInfo := findSend(s.mgr.Active(), id)
	if sendInfo == nil {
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

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			current := findSend(s.mgr.Active(), id)
			if current == nil {
				fmt.Fprintf(w, "event: done\ndata: {\"id\":%q,\"status\":\"completed\"}\n\n", id)
				flusher.Flush()
				return
			}
			fmt.Fprintf(w, "event: status\ndata: {\"id\":%q,\"active\":true,\"started_at\":%q}\n\n",
				current.ID, current.StartedAt.Format(time.RFC3339))
			flusher.Flush()
		}
	}
}

func findSend(list []sender.Info, id string) *sender.Info {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}