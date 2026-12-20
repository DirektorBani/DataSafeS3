package observability

import (
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	siteReplicationLag = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_site_replication_lag_seconds",
		Help: "Seconds since last successful site replication task.",
	})
	siteReplicationQueue = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_site_replication_queue_depth",
		Help: "Pending site replication tasks.",
	})
	replicationRPO = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "datasafe_replication_rpo_seconds",
		Help: "Current replication RPO (lag) in seconds per bucket and site.",
	}, []string{"bucket", "site", "engine"})
	replicationPendingObjects = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "datasafe_replication_pending_objects",
		Help: "Pending replication objects per bucket and site.",
	}, []string{"bucket", "site", "engine"})
	replicationPendingBytes = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "datasafe_replication_pending_bytes",
		Help: "Pending replication bytes per bucket and site.",
	}, []string{"bucket", "site", "engine"})
	replicationFailedObjects = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "datasafe_replication_failed_objects",
		Help: "Failed replication objects per bucket and site.",
	}, []string{"bucket", "site", "engine"})
	replicationFailures = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "datasafe_replication_failures_total",
		Help: "Replication task failures per bucket and site.",
	}, []string{"bucket", "site", "engine"})

	rpoMu       sync.Mutex
	rpoLabelSet = map[string][]string{}
)

func SetSiteReplicationMetrics(pending int, lagSeconds float64) {
	siteReplicationQueue.Set(float64(pending))
	siteReplicationLag.Set(lagSeconds)
}

// ReplicationRPOSample is one labeled RPO observation.
type ReplicationRPOSample struct {
	Bucket         string
	Site           string
	Engine         string
	LagSeconds     float64
	PendingObjects int
	PendingBytes   int64
	FailedObjects  int
}

func SetReplicationRPOMetrics(samples []ReplicationRPOSample) {
	rpoMu.Lock()
	defer rpoMu.Unlock()
	seen := map[string]struct{}{}
	for _, s := range samples {
		key := s.Bucket + "\x00" + s.Site + "\x00" + s.Engine
		seen[key] = struct{}{}
		rpoLabelSet[key] = []string{s.Bucket, s.Site, s.Engine}
		replicationRPO.WithLabelValues(s.Bucket, s.Site, s.Engine).Set(s.LagSeconds)
		replicationPendingObjects.WithLabelValues(s.Bucket, s.Site, s.Engine).Set(float64(s.PendingObjects))
		replicationPendingBytes.WithLabelValues(s.Bucket, s.Site, s.Engine).Set(float64(s.PendingBytes))
		replicationFailedObjects.WithLabelValues(s.Bucket, s.Site, s.Engine).Set(float64(s.FailedObjects))
	}
	for key, labels := range rpoLabelSet {
		if _, ok := seen[key]; ok {
			continue
		}
		replicationRPO.DeleteLabelValues(labels...)
		replicationPendingObjects.DeleteLabelValues(labels...)
		replicationPendingBytes.DeleteLabelValues(labels...)
		replicationFailedObjects.DeleteLabelValues(labels...)
		delete(rpoLabelSet, key)
	}
}

func IncReplicationFailure(bucket, site, engine string) {
	replicationFailures.WithLabelValues(bucket, site, engine).Inc()
}
