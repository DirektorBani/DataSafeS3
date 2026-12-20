package api

import (
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/observability"
)

func replicationRPOTarget() float64 {
	if v := os.Getenv("STORAGE_REPLICATION_RPO_SECONDS"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
			return n
		}
	}
	return metadata.DefaultReplicationRPOSeconds
}

func (s *Server) replicationRPOStatus() metadata.ReplicationRPOStatus {
	target := replicationRPOTarget()
	now := time.Now().UTC()
	type agg struct {
		pending int
		bytes   int64
		failed  int
		oldest  time.Time
		site    string
		engine  string
	}
	byBucket := map[string]*agg{}
	add := func(bucket, site, engine, status string, bytes int64, created time.Time) {
		a := byBucket[bucket]
		if a == nil {
			a = &agg{site: site, engine: engine}
			byBucket[bucket] = a
		}
		switch status {
		case metadata.SiteReplTaskPending:
			a.pending++
			a.bytes += bytes
			if a.oldest.IsZero() || created.Before(a.oldest) {
				a.oldest = created
			}
		case metadata.SiteReplTaskFailed:
			a.failed++
		}
	}

	siteTasks, _ := s.meta.ListSiteReplicationTasks()
	siteRules, _ := s.meta.ListSiteReplicationRules()
	ruleSite := map[string]metadata.SiteReplicationRule{}
	for _, r := range siteRules {
		ruleSite[r.ID] = r
	}
	for _, t := range siteTasks {
		rule := ruleSite[t.RuleID]
		site := "local"
		engine := "site"
		if rule.Local {
			engine = "local"
			site = "local"
		} else if rule.TrustedClusterID != "" {
			engine = "cluster"
			site = rule.TrustedClusterID
		} else if rule.PeerID != "" {
			site = rule.PeerID
		}
		bytes := t.Bytes
		if bytes == 0 {
			if obj, err := s.meta.GetObject(s.storageKeyForLogicalBucket(t.SourceBucket), t.Key); err == nil {
				bytes = obj.Size
			}
		}
		add(t.SourceBucket, site, engine, t.Status, bytes, t.CreatedAt)
	}

	gwTasks, _ := s.meta.ListReplicationTasks("", 0)
	gwRules, _ := s.meta.ListReplicationRules()
	gwByID := map[string]metadata.ReplicationRule{}
	for _, r := range gwRules {
		gwByID[r.ID] = r
	}
	for _, t := range gwTasks {
		rule := gwByID[t.RuleID]
		site := rule.DestConnection
		if site == "" {
			site = "gateway"
		}
		bytes := t.Bytes
		if bytes == 0 {
			if obj, err := s.meta.GetObject(s.storageKeyForLogicalBucket(t.SourceBucket), t.Key); err == nil {
				bytes = obj.Size
			}
		}
		add(t.SourceBucket, site, "gateway", t.Status, bytes, t.CreatedAt)
	}

	st := metadata.ReplicationRPOStatus{RPOSeconds: target}
	siteSt, _ := s.meta.SiteReplicationStatus()
	st.LastError = siteSt.LastError
	st.LastProcessedAt = siteSt.LastProcessedAt
	var samples []observability.ReplicationRPOSample
	for bucket, a := range byBucket {
		lag := 0.0
		if !a.oldest.IsZero() {
			lag = now.Sub(a.oldest).Seconds()
		}
		row := metadata.ReplicationRPOBucket{
			Bucket: bucket, Site: a.site, Engine: a.engine,
			LagSeconds: lag, PendingObjects: a.pending, PendingBytes: a.bytes,
			FailedObjects: a.failed, RPOSeconds: target, Breached: lag > target || a.failed > 0,
		}
		st.Buckets = append(st.Buckets, row)
		st.PendingCount += a.pending
		st.PendingBytes += a.bytes
		st.FailedCount += a.failed
		if lag > st.LagSeconds {
			st.LagSeconds = lag
		}
		if row.Breached {
			st.Breached = true
		}
		samples = append(samples, observability.ReplicationRPOSample{
			Bucket: bucket, Site: a.site, Engine: a.engine,
			LagSeconds: lag, PendingObjects: a.pending, PendingBytes: a.bytes, FailedObjects: a.failed,
		})
	}
	if st.LagSeconds == 0 {
		st.LagSeconds = siteSt.LagSeconds
	}
	observability.SetReplicationRPOMetrics(samples)
	observability.SetSiteReplicationMetrics(siteSt.PendingCount, st.LagSeconds)
	return st
}

func (s *Server) refreshReplicationRPOMetrics() {
	_ = s.replicationRPOStatus()
}

func (s *Server) handleReplicationRPO(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.replicationRPOStatus())
}

func (s *Server) handleSiteReplicationStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.replicationRPOStatus())
}
