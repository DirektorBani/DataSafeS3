package integrity

import (
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	StatusOK          = "ok"
	StatusCorrupt     = "corrupted"
	StatusQuarantined = "quarantined"
	StatusRepaired    = "repaired"
	StatusMissing     = "missing"
)

// Config controls the background scrubber and optional GET verification.
type Config struct {
	Enabled      bool
	Interval     time.Duration
	BytesPerSec  int64
	ReadVerify   bool
	AutoHeal     bool
	ReportSecret string
}

// ConfigFromEnv reads STORAGE_SCRUB_* variables.
// Defaults: enabled, 6h interval, 32 MiB/s, read verify off, auto-heal on.
func ConfigFromEnv() Config {
	cfg := Config{
		Enabled:      true,
		Interval:     6 * time.Hour,
		BytesPerSec:  32 << 20,
		ReadVerify:   false,
		AutoHeal:     true,
		ReportSecret: strings.TrimSpace(os.Getenv("STORAGE_SCRUB_REPORT_KEY")),
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_SCRUB_ENABLED")); v != "" {
		cfg.Enabled = envTruthy(v)
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_SCRUB_INTERVAL")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.Interval = d
		}
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_SCRUB_BYTES_PER_SEC")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.BytesPerSec = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_SCRUB_READ_VERIFY")); v != "" {
		cfg.ReadVerify = envTruthy(v)
	}
	if v := strings.TrimSpace(os.Getenv("STORAGE_SCRUB_AUTO_HEAL")); v != "" {
		cfg.AutoHeal = envTruthy(v)
	}
	return cfg
}

func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
