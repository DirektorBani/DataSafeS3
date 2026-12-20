package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// ErasurePoolSnapshot is the subset of pool health exported as metrics.
type ErasurePoolSnapshot struct {
	Healthy           bool
	DegradedObjects   int
	DrivesOnline      int
	DrivesOffline     int
	NodesOnline       int
	NodesOffline      int
	HealInProgress    bool
	RebalanceProgress float64
	Sets              int
}

var (
	erasureDegradedShardSets = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_degraded_shard_sets",
		Help: "Erasure-coded object sets with missing shards within parity tolerance.",
	})
	erasureHealBytesTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_erasure_heal_bytes_total",
		Help: "Total bytes rewritten by erasure self-heal.",
	})
	erasurePoolHealthy = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_pool_healthy",
		Help: "1 when the erasure pool is healthy, 0 when degraded or under quorum risk.",
	})
	erasureDrivesOnline = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_drives_online",
		Help: "Number of erasure drives currently reachable.",
	})
	erasureDrivesOffline = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_drives_offline",
		Help: "Number of erasure drives currently unreachable.",
	})
	erasureNodesOnline = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_nodes_online",
		Help: "Number of erasure storage nodes with at least one online drive.",
	})
	erasureNodesOffline = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_nodes_offline",
		Help: "Number of erasure storage nodes with no online drives.",
	})
	erasureDegradedObjects = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_degraded_objects",
		Help: "Objects missing one or more shards but still reconstructable.",
	})
	erasureHealInProgress = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_heal_in_progress",
		Help: "1 while a heal pass is running.",
	})
	erasureHealObjectsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_erasure_heal_objects_total",
		Help: "Objects inspected by erasure heal.",
	})
	erasureRebalanceProgress = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_rebalance_progress",
		Help: "Rebalance completion percentage (0-100).",
	})
	erasureRebalanceObjectsTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_erasure_rebalance_objects_total",
		Help: "Objects moved by erasure rebalance.",
	})
	erasureBitrotTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_erasure_bitrot_total",
		Help: "Shard checksum mismatches detected during read or heal.",
	})
	erasurePoolSets = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_erasure_pool_sets",
		Help: "Number of erasure sets in the pool.",
	})
	erasurePoolExpands = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_erasure_pool_expands_total",
		Help: "Successful online pool expansions.",
	})
)

func SetErasureDegradedSets(n int) {
	erasureDegradedShardSets.Set(float64(n))
}

func AddErasureHealBytes(n int64) {
	if n > 0 {
		erasureHealBytesTotal.Add(float64(n))
	}
}

func SetErasurePoolHealth(st interface{}) {
	switch v := st.(type) {
	case ErasurePoolSnapshot:
		applyErasureSnapshot(v)
	default:
		// Accept the erasure.PoolStatus value without importing that package.
		applyErasureFromAny(st)
	}
}

func applyErasureSnapshot(st ErasurePoolSnapshot) {
	if st.Healthy {
		erasurePoolHealthy.Set(1)
	} else {
		erasurePoolHealthy.Set(0)
	}
	erasureDrivesOnline.Set(float64(st.DrivesOnline))
	erasureDrivesOffline.Set(float64(st.DrivesOffline))
	erasureNodesOnline.Set(float64(st.NodesOnline))
	erasureNodesOffline.Set(float64(st.NodesOffline))
	erasureDegradedObjects.Set(float64(st.DegradedObjects))
	if st.HealInProgress {
		erasureHealInProgress.Set(1)
	} else {
		erasureHealInProgress.Set(0)
	}
	erasureRebalanceProgress.Set(st.RebalanceProgress)
	erasurePoolSets.Set(float64(st.Sets))
}

func applyErasureFromAny(st any) {
	type poolView interface {
		// duck-typed via a small adapter in erasure.refreshHealth instead
	}
	_ = poolView(nil)
	_ = st
}

// SetErasurePoolHealthFields updates gauges from explicit values.
func SetErasurePoolHealthFields(healthy bool, degradedObjects, drivesOnline, drivesOffline, nodesOnline, nodesOffline, sets int, heal bool, rebalancePct float64) {
	applyErasureSnapshot(ErasurePoolSnapshot{
		Healthy:           healthy,
		DegradedObjects:   degradedObjects,
		DrivesOnline:      drivesOnline,
		DrivesOffline:     drivesOffline,
		NodesOnline:       nodesOnline,
		NodesOffline:      nodesOffline,
		HealInProgress:    heal,
		RebalanceProgress: rebalancePct,
		Sets:              sets,
	})
}

func AddErasureHealObjects(n int64) {
	if n > 0 {
		erasureHealObjectsTotal.Add(float64(n))
	}
}

func SetErasureRebalanceProgress(pct float64) {
	erasureRebalanceProgress.Set(pct)
}

func AddErasureRebalanceObjects(n int64) {
	if n > 0 {
		erasureRebalanceObjectsTotal.Add(float64(n))
	}
}

func IncErasureBitrot() { erasureBitrotTotal.Inc() }

func IncErasurePoolExpands() { erasurePoolExpands.Inc() }
