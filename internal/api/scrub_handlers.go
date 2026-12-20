package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/integrity"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/storage/erasure"
)

func (s *Server) scrubSecret() string {
	if s.scrubCfg.ReportSecret != "" {
		return s.scrubCfg.ReportSecret
	}
	return s.cfg.JWTSecret
}

func (s *Server) reportPath(bucket string) string {
	safe := strings.ReplaceAll(bucket, "/", "_")
	return filepath.Join(s.cfg.DataDir, "scrub", "reports", safe+".json")
}

func (s *Server) saveReport(bucket string, rep integrity.SignedReport) error {
	path := s.reportPath(bucket)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func (s *Server) loadReport(bucket string) (integrity.SignedReport, error) {
	raw, err := os.ReadFile(s.reportPath(bucket))
	if err != nil {
		return integrity.SignedReport{}, err
	}
	var rep integrity.SignedReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return integrity.SignedReport{}, err
	}
	return rep, nil
}

func (s *Server) healCorruptObject(ctx context.Context, rec metadata.ObjectRecord) error {
	if eb, ok := s.backend.(*erasure.Backend); ok {
		if err := eb.HealCorruptObject(rec.Bucket, rec.Key, rec.VersionID, rec.ChecksumSHA256, rec.ChecksumCRC64NVME, rec.ETag); err == nil {
			return nil
		}
	}
	if s.svc != nil && s.svc.FetchStoredObject != nil {
		return s.svc.FetchStoredObject(ctx, rec.Bucket, rec.Key, rec.VersionID)
	}
	return os.ErrNotExist
}

type healerFunc func(ctx context.Context, rec metadata.ObjectRecord) error

func (f healerFunc) HealCorrupt(ctx context.Context, rec metadata.ObjectRecord) error {
	return f(ctx, rec)
}

func (s *Server) handleScrubStatus(w http.ResponseWriter, r *http.Request) {
	if s.scrubber == nil {
		writeJSON(w, http.StatusOK, integrity.Status{Enabled: false})
		return
	}
	st := s.scrubber.Snapshot()
	if s.haLeader != nil {
		st.Leader = s.haLeader.IsLeader(r.Context())
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleScrubRun(w http.ResponseWriter, r *http.Request) {
	if s.scrubber == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "scrubber unavailable"})
		return
	}
	var req struct {
		Bucket string `json:"bucket"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	bucketKey := ""
	if req.Bucket != "" {
		rec, err := s.meta.GetBucket(req.Bucket)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
			return
		}
		bucketKey = rec.EffectiveStorageKey()
	}
	st, err := s.scrubber.RunOnce(r.Context(), bucketKey)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "status": st})
		return
	}
	s.logActivity(r, "scrub.run", "scrub", req.Bucket)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleScrubSettingsGet(w http.ResponseWriter, r *http.Request) {
	cfg := s.scrubCfg
	if s.scrubber != nil {
		cfg = s.scrubber.Config
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":       cfg.Enabled,
		"interval":      cfg.Interval.String(),
		"bytes_per_sec": cfg.BytesPerSec,
		"read_verify":   cfg.ReadVerify,
		"auto_heal":     cfg.AutoHeal,
	})
}

func (s *Server) handleScrubSettingsPut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled     *bool   `json:"enabled"`
		Interval    *string `json:"interval"`
		BytesPerSec *int64  `json:"bytes_per_sec"`
		ReadVerify  *bool   `json:"read_verify"`
		AutoHeal    *bool   `json:"auto_heal"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	cfg := s.scrubCfg
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.Interval != nil {
		d, err := time.ParseDuration(*req.Interval)
		if err != nil || d <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "interval must be a duration"})
			return
		}
		cfg.Interval = d
	}
	if req.BytesPerSec != nil && *req.BytesPerSec > 0 {
		cfg.BytesPerSec = *req.BytesPerSec
	}
	if req.ReadVerify != nil {
		cfg.ReadVerify = *req.ReadVerify
	}
	if req.AutoHeal != nil {
		cfg.AutoHeal = *req.AutoHeal
	}
	s.scrubCfg = cfg
	if s.scrubber != nil {
		s.scrubber.SetConfig(cfg)
	}
	if s.svc != nil {
		s.svc.ReadVerify = cfg.ReadVerify
		s.svc.AutoHeal = cfg.AutoHeal
	}
	s.logActivity(r, "scrub.settings", "scrub", "")
	s.handleScrubSettingsGet(w, r)
}

func (s *Server) verifyBucket(ctx context.Context, bucketName string) (integrity.SignedReport, error) {
	rec, err := s.meta.GetBucket(bucketName)
	if err != nil {
		return integrity.SignedReport{}, err
	}
	key := rec.EffectiveStorageKey()
	vers, err := s.meta.ListObjectVersions(key, "", 0)
	if err != nil {
		return integrity.SignedReport{}, err
	}
	manifest := integrity.Manifest{
		Version:     integrity.ReportVersion,
		Bucket:      rec.Name,
		StorageKey:  key,
		GeneratedAt: time.Now().UTC(),
		NodeID:      s.clusterNodeID(),
		Algorithm:   "HMAC-SHA256",
	}
	for _, obj := range vers {
		if obj.IsDeleteMarker {
			continue
		}
		res, n, _ := s.scrubber.CheckObject(ctx, obj, true)
		manifest.Objects = append(manifest.Objects, res)
		manifest.Summary.Objects++
		manifest.Summary.Bytes += n
		switch res.Status {
		case integrity.StatusOK:
			manifest.Summary.OK++
		case integrity.StatusRepaired:
			manifest.Summary.Repaired++
		case integrity.StatusQuarantined:
			manifest.Summary.Quarantined++
			manifest.Summary.Corrupt++
		case integrity.StatusMissing:
			manifest.Summary.Missing++
		default:
			manifest.Summary.Corrupt++
		}
	}
	signed, err := integrity.SignReport(s.scrubSecret(), manifest)
	if err != nil {
		return integrity.SignedReport{}, err
	}
	if err := s.saveReport(rec.Name, signed); err != nil {
		return signed, err
	}
	return signed, nil
}

func (s *Server) handleVerifyBucket(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	if !s.canAccessBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	if s.scrubber == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "scrubber unavailable"})
		return
	}
	rep, err := s.verifyBucket(r.Context(), bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
		return
	}
	s.logActivity(r, "bucket.verify", "bucket", bucket)
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleVerifyBucketReport(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	if !s.canAccessBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rep, err := s.loadReport(bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no verification report"})
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="`+bucket+`-verification.json"`)
	}
	writeJSON(w, http.StatusOK, rep)
}
