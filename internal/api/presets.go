// Preset CRUD HTTP handlers. Routes registered on the mux; mutating routes
// gain Altcha gating in phase 8 (middleware wrapper around these handlers).
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/5731la/blinkenlite-webscale/internal/db"
)

// presetDetail is the full JSON shape for a single preset.
type presetDetail struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Tags      string `json:"tags"`
	Mode      string `json:"mode"`
	GridWidth int    `json:"grid_width"`
	Code      string `json:"code"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func detailOf(p *db.Preset) presetDetail {
	return presetDetail{
		Slug:      p.Slug,
		Name:      p.Name,
		Tags:      p.Tags,
		Mode:      string(p.Mode),
		GridWidth: p.GridWidth,
		Code:      p.Code,
		CreatedAt: p.CreatedAt.Format(time.RFC3339),
		UpdatedAt: p.UpdatedAt.Format(time.RFC3339),
	}
}

// registerPresetRoutes attaches preset endpoints to the mux.
func (s *Server) registerPresetRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/presets", s.handleListPresets)
	mux.HandleFunc("GET /api/presets/{slug}", s.handleGetPreset)
	mux.HandleFunc("POST /api/presets", s.handleCreatePreset)
	mux.HandleFunc("PUT /api/presets/{slug}", s.handleUpdatePreset)
	mux.HandleFunc("DELETE /api/presets/{slug}", s.handleDeletePreset)
}

func (s *Server) handleListPresets(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("database unavailable"))
		return
	}
	rows, err := s.store.List(r.Context())
	if err != nil {
		s.serverError(w, "list presets", err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleGetPreset(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("database unavailable"))
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	p, err := s.store.Get(r.Context(), slug)
	if err != nil {
		if errors.Is(err, db.ErrPresetNotFound) {
			writeJSON(w, http.StatusNotFound, apiError("preset not found"))
			return
		}
		s.serverError(w, "get preset", err)
		return
	}
	writeJSON(w, http.StatusOK, detailOf(p))
}

type createPresetRequest struct {
	Name      string `json:"name"`
	Code      string `json:"code"`
	Tags      string `json:"tags"`
	Mode      string `json:"mode"`
	GridWidth int    `json:"grid_width"`
}

func (s *Server) handleCreatePreset(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("database unavailable"))
		return
	}
	var req createPresetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid JSON body"))
		return
	}
	in := db.NewPresetInput{Name: req.Name, Code: req.Code, Tags: req.Tags, GridWidth: req.GridWidth}
	if req.Mode != "" {
		in.Mode = db.Mode(req.Mode)
	}
	p, err := s.store.Create(r.Context(), in)
	if err != nil {
		s.writePresetError(w, "create preset", err)
		return
	}
	writeJSON(w, http.StatusCreated, detailOf(p))
}

func (s *Server) handleUpdatePreset(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("database unavailable"))
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	var req createPresetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, apiError("invalid JSON body"))
		return
	}
	in := db.NewPresetInput{Name: req.Name, Code: req.Code, Tags: req.Tags, GridWidth: req.GridWidth}
	if req.Mode != "" {
		in.Mode = db.Mode(req.Mode)
	}
	p, err := s.store.Update(r.Context(), slug, in)
	if err != nil {
		s.writePresetError(w, "update preset", err)
		return
	}
	writeJSON(w, http.StatusOK, detailOf(p))
}

func (s *Server) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, apiError("database unavailable"))
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	if err := s.store.Delete(r.Context(), slug); err != nil {
		if errors.Is(err, db.ErrPresetNotFound) {
			writeJSON(w, http.StatusNotFound, apiError("preset not found"))
			return
		}
		s.serverError(w, "delete preset", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) writePresetError(w http.ResponseWriter, op string, err error) {
	var invalid *db.ErrInvalidPreset
	switch {
	case errors.As(err, &invalid):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]any{"message": invalid.Error(), "details": invalid.Details}})
	case errors.Is(err, db.ErrPresetNotFound):
		writeJSON(w, http.StatusNotFound, apiError("preset not found"))
	default:
		s.serverError(w, op, err)
	}
}

func (s *Server) serverError(w http.ResponseWriter, op string, err error) {
	s.log.Error("api error", "op", op, "err", err)
	writeJSON(w, http.StatusInternalServerError, apiError("internal error"))
}

func apiError(msg string) map[string]any {
	return map[string]any{"error": map[string]string{"message": msg}}
}