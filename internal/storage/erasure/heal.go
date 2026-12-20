package erasure

import (
	"context"
	"log/slog"
	"time"
)

// RunHealWorker periodically rebuilds missing erasure shards.
func RunHealWorker(ctx context.Context, b *Backend, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := b.HealOnce(ctx)
			if err != nil {
				slog.Warn("erasure heal", "err", err)
				continue
			}
			if n > 0 {
				slog.Info("erasure heal complete", "bytes", n)
			}
		}
	}
}

// RunHealthMonitor watches drive availability and triggers heal when a drive returns.
func RunHealthMonitor(ctx context.Context, b *Backend, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	if interval > 30*time.Second {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	prevOffline := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			st := b.Status(ctx)
			recovered := false
			nowOffline := map[string]bool{}
			for _, d := range st.Drives {
				if !d.Online {
					nowOffline[d.ID] = true
					continue
				}
				if prevOffline[d.ID] {
					recovered = true
				}
			}
			prevOffline = nowOffline
			if recovered {
				if n, err := b.HealOnce(ctx); err != nil {
					slog.Warn("erasure heal after recovery", "err", err)
				} else if n > 0 {
					slog.Info("erasure heal after recovery", "bytes", n)
				}
			}
		}
	}
}
