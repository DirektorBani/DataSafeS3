package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/audit"
	"github.com/DirektorBani/datasafe/internal/buildinfo"
	"github.com/DirektorBani/datasafe/internal/events"
	"github.com/DirektorBani/datasafe/internal/inventory"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/siem"
)

func (s *Server) currentSIEMConfig() siem.Config {
	saved := metadata.SIEMConfig{}
	if s != nil && s.meta != nil {
		if cfg, err := s.meta.GetSystemConfig(); err == nil {
			saved = cfg.SIEM
		}
	}
	return siem.Merge(saved, siem.ConfigFromEnv())
}

func (s *Server) siemConfigured() bool {
	return s.currentSIEMConfig().EnabledTarget()
}

func (s *Server) syncSIEMSink() {
	if s == nil || s.eventDisp == nil {
		return
	}
	cfg := s.currentSIEMConfig()
	if !cfg.EnabledTarget() {
		s.eventDisp.Unregister("siem")
		if s.siemSink != nil {
			_ = s.siemSink.Close()
			s.siemSink = nil
		}
		return
	}
	if s.siemSink == nil {
		s.siemSink = siem.NewSink(cfg)
	} else {
		s.siemSink.Reconfigure(cfg)
	}
	if !s.eventDisp.HasSink("siem") {
		s.eventDisp.Register(s.siemSink)
	}
}

func (s *Server) forwardActivityToSIEM(rec metadata.ActivityRecord) {
	if s == nil || !s.siemConfigured() {
		return
	}
	if s.siemSink == nil {
		s.syncSIEMSink()
	}
	if s.siemSink == nil {
		return
	}
	// Prefer the sealed row so SIEM sees seq/hash.
	if chain, err := s.meta.ListActivityChain(); err == nil && len(chain) > 0 {
		last := chain[len(chain)-1]
		if last.Action == rec.Action && last.User == rec.User {
			rec = last
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.siemSink.DeliverActivity(ctx, siem.Event{
			ID:           rec.ID,
			Timestamp:    rec.Timestamp,
			User:         rec.User,
			Action:       rec.Action,
			ResourceType: rec.ResourceType,
			ResourceName: rec.ResourceName,
			IPAddress:    rec.IPAddress,
			Seq:          rec.Seq,
			Hash:         rec.Hash,
			Severity:     6,
		})
	}()
}

func (s *Server) runAuditCheckpointWorker(ctx context.Context) {
	interval := auditCheckpointInterval()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	s.withBackgroundDB(func() { _ = s.emitAuditCheckpoint(false) })
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.withBackgroundDB(func() { _ = s.emitAuditCheckpoint(false) })
		}
	}
}

func auditCheckpointInterval() time.Duration {
	if v := strings.TrimSpace(os.Getenv("STORAGE_AUDIT_CHECKPOINT_INTERVAL")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return time.Hour
}

func auditCheckpointEvery() int64 {
	if v := strings.TrimSpace(os.Getenv("STORAGE_AUDIT_CHECKPOINT_EVERY")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 500
}

func (s *Server) auditWORMBucket() string {
	if v := strings.TrimSpace(os.Getenv("STORAGE_AUDIT_WORM_BUCKET")); v != "" {
		return v
	}
	if cfg, err := s.meta.GetSystemConfig(); err == nil {
		return strings.TrimSpace(cfg.Audit.WORMBucket)
	}
	return ""
}

func (s *Server) emitAuditCheckpoint(force bool) error {
	if s == nil || s.auditSigner == nil {
		return nil
	}
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	seq, hash, count, err := s.meta.AuditChainHead()
	if err != nil {
		return err
	}
	if seq <= 0 {
		return nil
	}
	if !force && seq == s.lastCheckpointSeq {
		return nil
	}
	if !force && s.lastCheckpointSeq > 0 && seq-s.lastCheckpointSeq < auditCheckpointEvery() {
		// Still emit on the timer even if fewer records arrived; the worker
		// calls this on the interval. Skip only when nothing new exists.
		if seq == s.lastCheckpointSeq {
			return nil
		}
	}
	prevHash := ""
	if latest, err := s.meta.LatestAuditCheckpoint(); err == nil {
		if latest.Seq == seq && !force {
			s.lastCheckpointSeq = seq
			return nil
		}
		prevHash = latest.Hash
	}
	cp := audit.Checkpoint{
		ID:                 fmt.Sprintf("cp-%d-%d", seq, time.Now().UTC().UnixNano()),
		Seq:                seq,
		LastHash:           hash,
		RecordCount:        count,
		CreatedAt:          time.Now().UTC(),
		PrevCheckpointHash: prevHash,
	}
	if err := audit.SealCheckpoint(&cp, s.auditSigner); err != nil {
		return err
	}
	if err := s.meta.PutAuditCheckpoint(auditCheckpointToMeta(cp)); err != nil {
		return err
	}
	s.lastCheckpointSeq = seq
	if err := s.storeCheckpointWORM(cp); err != nil {
		slog.Warn("audit checkpoint WORM store failed", "err", err, "bucket", s.auditWORMBucket())
	}
	s.logActivityAs("system", "", metadata.ActionAuditCheckpoint, "audit", cp.ID)
	return nil
}

func (s *Server) storeCheckpointWORM(cp audit.Checkpoint) error {
	bucket := s.auditWORMBucket()
	if bucket == "" || s.svc == nil {
		return nil
	}
	rec, err := s.meta.GetBucket(bucket)
	if err != nil {
		return err
	}
	body, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return err
	}
	key := fmt.Sprintf("audit/checkpoints/%s.json", cp.ID)
	_, err = s.svc.PutObject(context.Background(), rec.EffectiveStorageKey(), key, bytes.NewReader(body), int64(len(body)), "application/json", nil)
	return err
}

func (s *Server) handleAuditStatus(w http.ResponseWriter, r *http.Request) {
	seq, hash, count, err := s.meta.AuditChainHead()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	cps, _ := s.meta.ListAuditCheckpoints()
	writeJSON(w, http.StatusOK, map[string]any{
		"seq":          seq,
		"hash":         hash,
		"count":        count,
		"checkpoints":  len(cps),
		"public_key":   s.auditPublicKey(),
		"worm_bucket":  s.auditWORMBucket(),
		"siem_enabled": s.siemConfigured(),
	})
}

func (s *Server) handleAuditVerify(w http.ResponseWriter, r *http.Request) {
	res, err := s.verifyAuditChain()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	status := http.StatusOK
	if !res.OK {
		status = http.StatusConflict
	}
	writeJSON(w, status, res)
}

func (s *Server) handleAuditCheckpoints(w http.ResponseWriter, r *http.Request) {
	cps, err := s.meta.ListAuditCheckpoints()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if cps == nil {
		cps = []metadata.AuditCheckpoint{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoints": cps, "public_key": s.auditPublicKey()})
}

func (s *Server) handleAuditPubKey(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"public_key": s.auditPublicKey(), "alg": "Ed25519"})
}

func (s *Server) handleAuditCheckpointNow(w http.ResponseWriter, r *http.Request) {
	if err := s.emitAuditCheckpoint(true); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	cp, err := s.meta.LatestAuditCheckpoint()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	writeJSON(w, http.StatusOK, cp)
}

func (s *Server) verifyAuditChain() (audit.VerifyResult, error) {
	recs, err := s.meta.ListActivityChain()
	if err != nil {
		return audit.VerifyResult{}, err
	}
	cps, err := s.meta.ListAuditCheckpoints()
	if err != nil {
		return audit.VerifyResult{}, err
	}
	var pub []byte
	if s.auditSigner != nil {
		pub = s.auditSigner.PublicKey()
	}
	return audit.VerifyChain(recordsFromActivity(recs), checkpointsFromMeta(cps), pub), nil
}

func (s *Server) auditPublicKey() string {
	if s.auditSigner == nil {
		return ""
	}
	return s.auditSigner.PublicKeyHex()
}

func (s *Server) handleGetSIEMSettings(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentSIEMConfig()
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":       cfg.Enabled,
		"address":       cfg.Address,
		"protocol":      cfg.Protocol,
		"format":        cfg.Format,
		"tls_ca_file":   cfg.TLSCAFile,
		"tls_cert_file": cfg.TLSCertFile,
		"tls_key_file":  cfg.TLSKeyFile,
		"hostname":      cfg.Hostname,
		"app_name":      cfg.AppName,
		"env_locked":    strings.TrimSpace(os.Getenv("STORAGE_SIEM_ADDRESS")) != "",
	})
}

func (s *Server) handlePutSIEMSettings(w http.ResponseWriter, r *http.Request) {
	var body metadata.SIEMConfig
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	cfg, err := s.meta.GetSystemConfig()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	cfg.SIEM = body
	if err := s.meta.PutSystemConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.syncSIEMSink()
	s.logActivity(r, metadata.ActionSIEMConfigChanged, "siem", body.Address)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSIEMTest(w http.ResponseWriter, r *http.Request) {
	if !s.siemConfigured() {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "SIEM sink is not configured"})
		return
	}
	s.syncSIEMSink()
	if s.siemSink == nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "SIEM sink is not configured"})
		return
	}
	err := s.siemSink.DeliverActivity(r.Context(), siem.Event{
		ID:        events.NewULID(time.Now().UTC()),
		Timestamp: time.Now().UTC(),
		User:      "admin",
		Action:    "siem_test",
		Severity:  6,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleEvidencePack(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bucket string `json:"bucket"`
		Prefix string `json:"prefix"`
		Period string `json:"period"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Period == "" {
		req.Period = "all"
	}
	zipBytes, err := s.buildEvidencePack(r.Context(), req.Bucket, req.Prefix, req.Period)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.logActivity(r, metadata.ActionEvidencePackCreated, "audit", "evidence-pack")
	filename := fmt.Sprintf("evidence-pack-%s.zip", time.Now().UTC().Format("20060102T150405Z"))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBytes)
}

func (s *Server) buildEvidencePack(ctx context.Context, bucket, prefix, period string) ([]byte, error) {
	if s.auditSigner == nil {
		return nil, fmt.Errorf("audit signer is not configured")
	}
	_ = s.emitAuditCheckpoint(true)
	recs, err := s.meta.ListActivityChain()
	if err != nil {
		return nil, err
	}
	cps, err := s.meta.ListAuditCheckpoints()
	if err != nil {
		return nil, err
	}
	activityJSON, err := json.MarshalIndent(map[string]any{
		"events":      recs,
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"period":      period,
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	cpJSON, err := json.MarshalIndent(map[string]any{
		"checkpoints": cps,
		"public_key":  s.auditPublicKey(),
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	invCSV, err := s.evidenceInventoryCSV(bucket, prefix)
	if err != nil {
		return nil, err
	}
	lockJSON, err := s.evidenceRetentionJSON(bucket)
	if err != nil {
		return nil, err
	}
	sbom, err := json.MarshalIndent(map[string]any{
		"product":     "DataSafeS3",
		"version":     buildinfo.Version,
		"commit":      buildinfo.Commit,
		"sbom":        "CycloneDX SBOM is published on the GitVerse release page as sbom-<tag>.tgz",
		"release_url": "https://gitverse.ru/DirektorBani/DataSafeS3/releases",
		"note":        "Verify release artifacts by digest and SHA256SUMS.txt. See SECURITY.md.",
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	readme := []byte("DataSafeS3 signed evidence pack\n\n" +
		"Contents:\n" +
		"- audit/activity.json — hash-chained activity log\n" +
		"- audit/checkpoints.json — signed checkpoint manifests\n" +
		"- inventory/snapshot.csv — bucket inventory snapshot\n" +
		"- lock/retention.json — Object Lock and retention configuration\n" +
		"- sbom/reference.json — SBOM reference for the running build\n" +
		"- manifest.json / manifest.sig — Ed25519 signature over every file digest\n")
	zipBytes, _, err := audit.BuildEvidencePack(audit.PackFiles{
		ActivityJSON:      activityJSON,
		CheckpointsJSON:   cpJSON,
		InventoryCSV:      invCSV,
		RetentionJSON:     lockJSON,
		SBOMReferenceJSON: sbom,
		Readme:            readme,
	}, s.auditSigner)
	return zipBytes, err
}

func (s *Server) evidenceInventoryCSV(bucket, prefix string) ([]byte, error) {
	var buckets []metadata.BucketRecord
	if strings.TrimSpace(bucket) != "" {
		rec, err := s.meta.GetBucket(bucket)
		if err != nil {
			return nil, err
		}
		buckets = []metadata.BucketRecord{rec}
	} else {
		list, err := s.meta.ListBuckets()
		if err != nil {
			return nil, err
		}
		buckets = list
	}
	var rows []inventory.Row
	for _, src := range buckets {
		lock := inventory.BucketLockMeta{ObjectLock: src.ObjectLock, RetentionDays: src.RetentionDays, RetentionMode: src.RetentionMode}
		var objs []inventory.ObjectMeta
		startAfter := ""
		for {
			page, hasMore, next, err := s.meta.ListObjectsPage(src.EffectiveStorageKey(), prefix, startAfter, 1000)
			if err != nil {
				return nil, err
			}
			for _, o := range page {
				if o.IsDeleteMarker {
					continue
				}
				objs = append(objs, inventory.ObjectMeta{
					Key: o.Key, Size: o.Size, LastModified: o.LastModified, StorageClass: o.StorageClass,
					VersionID: o.VersionID, LegalHold: o.LegalHold, RetentionUntil: o.RetentionUntil,
				})
				if len(rows)+len(objs) >= inventory.DefaultMaxObjects {
					break
				}
			}
			if !hasMore || next == "" || len(rows)+len(objs) >= inventory.DefaultMaxObjects {
				break
			}
			startAfter = next
		}
		rows = append(rows, inventory.BuildRows(src.Name, lock, objs)...)
	}
	var buf bytes.Buffer
	if err := inventory.WriteCSV(&buf, rows); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Server) evidenceRetentionJSON(bucket string) ([]byte, error) {
	var buckets []metadata.BucketRecord
	if strings.TrimSpace(bucket) != "" {
		rec, err := s.meta.GetBucket(bucket)
		if err != nil {
			return nil, err
		}
		buckets = []metadata.BucketRecord{rec}
	} else {
		list, err := s.meta.ListBuckets()
		if err != nil {
			return nil, err
		}
		buckets = list
	}
	type lockView struct {
		Name          string `json:"name"`
		ObjectLock    bool   `json:"object_lock_enabled"`
		RetentionDays int    `json:"retention_days"`
		RetentionMode string `json:"retention_mode,omitempty"`
		Versioning    bool   `json:"versioning_enabled"`
	}
	out := make([]lockView, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, lockView{
			Name: b.Name, ObjectLock: b.ObjectLock, RetentionDays: b.RetentionDays,
			RetentionMode: b.RetentionMode, Versioning: b.Versioning,
		})
	}
	return json.MarshalIndent(map[string]any{"buckets": out}, "", "  ")
}

func recordsFromActivity(in []metadata.ActivityRecord) []audit.Record {
	out := make([]audit.Record, len(in))
	for i, rec := range in {
		out[i] = audit.Record{
			ID: rec.ID, Seq: rec.Seq, Timestamp: rec.Timestamp, User: rec.User, Action: rec.Action,
			ResourceType: rec.ResourceType, ResourceName: rec.ResourceName, IPAddress: rec.IPAddress,
			ClientCertCN: rec.ClientCertCN, ClientCertSAN: rec.ClientCertSAN,
			PrevHash: rec.PrevHash, Hash: rec.Hash,
		}
	}
	return out
}

func checkpointsFromMeta(in []metadata.AuditCheckpoint) []audit.Checkpoint {
	out := make([]audit.Checkpoint, len(in))
	for i, cp := range in {
		out[i] = audit.Checkpoint{
			ID: cp.ID, Seq: cp.Seq, LastHash: cp.LastHash, RecordCount: cp.RecordCount,
			CreatedAt: cp.CreatedAt, PrevCheckpointHash: cp.PrevCheckpointHash,
			Hash: cp.Hash, PublicKey: cp.PublicKey, Signature: cp.Signature,
		}
	}
	return out
}

func auditCheckpointToMeta(cp audit.Checkpoint) metadata.AuditCheckpoint {
	return metadata.AuditCheckpoint{
		ID: cp.ID, Seq: cp.Seq, LastHash: cp.LastHash, RecordCount: cp.RecordCount,
		CreatedAt: cp.CreatedAt, PrevCheckpointHash: cp.PrevCheckpointHash,
		Hash: cp.Hash, PublicKey: cp.PublicKey, Signature: cp.Signature,
	}
}
