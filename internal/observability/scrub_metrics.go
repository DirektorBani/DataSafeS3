package observability

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	scrubObjectsScanned = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_scrub_objects_scanned_total",
		Help: "Objects whose stored bytes were checksummed by the bit-rot scrubber.",
	})
	scrubBytesScanned = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_scrub_bytes_scanned_total",
		Help: "Stored object bytes read by the bit-rot scrubber.",
	})
	scrubCorruptions = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_scrub_corruptions_detected_total",
		Help: "Checksum mismatches detected by the scrubber or optional GET verification.",
	})
	scrubAutoHealed = promauto.NewCounter(prometheus.CounterOpts{
		Name: "datasafe_scrub_auto_healed_total",
		Help: "Corrupt objects restored from a healthy replica or erasure reconstruction.",
	})
	scrubLastRunDuration = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_scrub_last_run_duration_seconds",
		Help: "Duration of the last completed scrubber run.",
	})
	scrubLastRunTimestamp = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "datasafe_scrub_last_run_timestamp_seconds",
		Help: "Unix timestamp of the last completed scrubber run.",
	})
)

func AddScrubObjectsScanned(n int) {
	if n > 0 {
		scrubObjectsScanned.Add(float64(n))
	}
}

func AddScrubBytesScanned(n int64) {
	if n > 0 {
		scrubBytesScanned.Add(float64(n))
	}
}

func IncScrubCorruptions() { scrubCorruptions.Inc() }

func IncScrubAutoHealed() { scrubAutoHealed.Inc() }

func SetScrubLastRun(duration time.Duration, at time.Time) {
	scrubLastRunDuration.Set(duration.Seconds())
	if !at.IsZero() {
		scrubLastRunTimestamp.Set(float64(at.Unix()))
	}
}
