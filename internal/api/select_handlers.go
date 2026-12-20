package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/DirektorBani/datasafe/internal/api/s3"
	"github.com/DirektorBani/datasafe/internal/metadata"
)

func (s *Server) handleListBucketInventoryConfigs(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	name := r.PathValue("bucket")
	if !s.canAccessBucket(info, name) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configurations": rec.InventoryConfigs})
}

func (s *Server) handlePutBucketInventoryConfig(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	name := r.PathValue("bucket")
	var cfg metadata.InventoryConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	cfg.ID = strings.TrimSpace(cfg.ID)
	if cfg.ID == "" || strings.TrimSpace(cfg.DestBucket) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "id and dest_bucket are required"})
		return
	}
	if !s.canWriteBucket(info, name) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
		return
	}
	if cfg.Schedule == "" {
		cfg.Schedule = "Daily"
	}
	if cfg.DestFormat == "" {
		cfg.DestFormat = "CSV"
	}
	if cfg.IncludedObjectVersions == "" {
		cfg.IncludedObjectVersions = "Current"
	}
	cfg.Enabled = true
	replaced := false
	for i, existing := range rec.InventoryConfigs {
		if existing.ID == cfg.ID {
			cfg.LastRunAt = existing.LastRunAt
			rec.InventoryConfigs[i] = cfg
			replaced = true
			break
		}
	}
	if !replaced {
		rec.InventoryConfigs = append(rec.InventoryConfigs, cfg)
	}
	if err := s.meta.SetBucketInventory(rec.EffectiveStorageKey(), rec.InventoryConfigs); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleDeleteBucketInventoryConfig(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	name := r.PathValue("bucket")
	id := r.PathValue("id")
	rec, err := s.resolveBucketForUser(info, name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
		return
	}
	kept := rec.InventoryConfigs[:0]
	for _, cfg := range rec.InventoryConfigs {
		if cfg.ID != id {
			kept = append(kept, cfg)
		}
	}
	if err := s.meta.SetBucketInventory(rec.EffectiveStorageKey(), kept); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminSelectObject(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	bucket := r.PathValue("bucket")
	if !s.canAccessBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	var req struct {
		Key            string `json:"key"`
		SQL            string `json:"sql"`
		Format         string `json:"format"`
		JSONType       string `json:"json_type"`
		FileHeaderInfo string `json:"file_header_info"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	rec, err := s.resolveBucketForUser(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
		return
	}
	rc, _, err := s.svc.GetObject(r.Context(), rec.EffectiveStorageKey(), req.Key, "")
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "object not found"})
		return
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "read failed"})
		return
	}
	result, err := s3.SelectBytes(data, req.Key, req.SQL, req.Format, req.JSONType, req.FileHeaderInfo)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"records":         string(result.Payload),
		"bytes_scanned":   result.BytesScanned,
		"bytes_processed": result.BytesProcessed,
		"bytes_returned":  result.BytesReturned,
	})
}
