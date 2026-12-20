package inventory

import (
	"strings"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
)

// Due reports whether a scheduled inventory config should run at now.
func Due(cfg metadata.InventoryConfig, now time.Time) bool {
	if !cfg.Enabled {
		return false
	}
	freq := strings.ToLower(strings.TrimSpace(cfg.Schedule))
	var wait time.Duration
	switch freq {
	case "daily":
		wait = 24 * time.Hour
	case "weekly":
		wait = 7 * 24 * time.Hour
	default:
		return false
	}
	if cfg.LastRunAt == nil || cfg.LastRunAt.IsZero() {
		return true
	}
	return !now.Before(cfg.LastRunAt.Add(wait))
}

// NormalizeFormat maps csv/parquet/CSV/Parquet onto the stored form.
func NormalizeFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "parquet":
		return "Parquet"
	default:
		return "CSV"
	}
}

// NormalizeSchedule maps daily/weekly onto AWS frequency names.
func NormalizeSchedule(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "weekly":
		return "Weekly"
	default:
		return "Daily"
	}
}
