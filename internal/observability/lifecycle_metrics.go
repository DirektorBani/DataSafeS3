package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	lifecycleSweeps = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "datasafe_lifecycle_sweeps_total",
		Help: "Lifecycle worker sweeps by result.",
	}, []string{"result"})
	lifecycleActions = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "datasafe_lifecycle_actions_total",
		Help: "Lifecycle actions applied or planned, by action.",
	}, []string{"action"})
	lifecycleErrors = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_lifecycle_errors_total",
		Help: "Lifecycle actions that failed.",
	})
	lifecycleSkippedLocked = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_lifecycle_skipped_locked_total",
		Help: "Lifecycle expirations skipped because Object Lock or legal hold is active.",
	})
	lifecycleDryRun = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_lifecycle_dry_run",
		Help: "1 when the lifecycle worker logs actions without applying them.",
	})
)

// IncLifecycleSweep records one worker pass.
func IncLifecycleSweep(result string) {
	lifecycleSweeps.WithLabelValues(result).Inc()
}

// IncLifecycleAction records one applied or dry-run lifecycle action.
func IncLifecycleAction(action string) {
	lifecycleActions.WithLabelValues(action).Inc()
}

// IncLifecycleError records a failed lifecycle action.
func IncLifecycleError() {
	lifecycleErrors.Inc()
}

// IncLifecycleSkippedLocked records an expiration blocked by Object Lock.
func IncLifecycleSkippedLocked() {
	lifecycleSkippedLocked.Inc()
}

// SetLifecycleDryRun publishes whether the worker is in dry-run mode.
func SetLifecycleDryRun(on bool) {
	if on {
		lifecycleDryRun.Set(1)
		return
	}
	lifecycleDryRun.Set(0)
}
