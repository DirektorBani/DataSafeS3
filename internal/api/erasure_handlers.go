package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/DirektorBani/datasafe/internal/storage"
	"github.com/DirektorBani/datasafe/internal/storage/erasure"
)

func (s *Server) erasureBackend() *erasure.Backend {
	if s == nil {
		return nil
	}
	eb, _ := s.backend.(*erasure.Backend)
	return eb
}

func (s *Server) handleErasureStatus(w http.ResponseWriter, r *http.Request) {
	eb := s.erasureBackend()
	if eb == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled": false,
			"backend": storage.ObjectBackendFromEnv(s.cfg.DataDir, s.cfg.ReadOnly).Backend,
		})
		return
	}
	st := eb.Status(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true,
		"pool":    st,
	})
}

func (s *Server) handleErasureHeal(w http.ResponseWriter, r *http.Request) {
	eb := s.erasureBackend()
	if eb == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "erasure backend is not enabled"})
		return
	}
	n, err := eb.HealOnce(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"healed_bytes": n, "pool": eb.Status(r.Context())})
}

func (s *Server) handleErasureRebalance(w http.ResponseWriter, r *http.Request) {
	eb := s.erasureBackend()
	if eb == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "erasure backend is not enabled"})
		return
	}
	n, err := eb.Rebalance(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moved": n, "pool": eb.Status(r.Context())})
}

func (s *Server) handleErasureExpand(w http.ResponseWriter, r *http.Request) {
	eb := s.erasureBackend()
	if eb == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "erasure backend is not enabled"})
		return
	}
	var req struct {
		SetID  string   `json:"set_id"`
		Drives []string `json:"drives"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if len(req.Drives) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "drives required"})
		return
	}
	if err := eb.Expand(r.Context(), strings.TrimSpace(req.SetID), req.Drives); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pool": eb.Status(r.Context())})
}

func (s *Server) registerErasurePeerRoutes(mux *http.ServeMux) {
	eb := s.erasureBackend()
	if eb == nil {
		return
	}
	h := eb.PeerHandler()
	mux.Handle("/internal/erasure/v1/", h)
}
