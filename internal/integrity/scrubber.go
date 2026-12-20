package integrity

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/observability"
	"github.com/DirektorBani/datasafe/internal/storage"
)

// ObjectStore is the metadata surface the scrubber needs.
type ObjectStore interface {
	ListBuckets() ([]metadata.BucketRecord, error)
	ListObjectVersions(bucket, prefix string, maxKeys int) ([]metadata.ObjectRecord, error)
	GetObjectVersion(bucket, key, versionID string) (metadata.ObjectRecord, error)
	PutObject(rec metadata.ObjectRecord) error
	PutObjectVersioned(rec metadata.ObjectRecord) error
	GetBucketByKey(storageKey string) (metadata.BucketRecord, error)
}

// ByteStore reads stored object bytes.
type ByteStore interface {
	GetObjectVersion(ctx context.Context, bucket, key, versionID string) (io.ReadCloser, storage.ObjectInfo, error)
}

// Healer attempts to restore a corrupt local copy.
type Healer interface {
	HealCorrupt(ctx context.Context, rec metadata.ObjectRecord) error
}

// LeaderFunc reports whether this node should run cluster scrub metadata updates.
// A nil func means this process is the only node.
type LeaderFunc func(ctx context.Context) bool

// Status is the last scrubber run snapshot.
type Status struct {
	Running         bool       `json:"running"`
	Enabled         bool       `json:"enabled"`
	Leader          bool       `json:"leader"`
	ReadVerify      bool       `json:"read_verify"`
	AutoHeal        bool       `json:"auto_heal"`
	Interval        string     `json:"interval"`
	BytesPerSec     int64      `json:"bytes_per_sec"`
	LastStartedAt   *time.Time `json:"last_started_at,omitempty"`
	LastFinishedAt  *time.Time `json:"last_finished_at,omitempty"`
	LastDurationMS  int64      `json:"last_duration_ms"`
	LastObjects     int        `json:"last_objects"`
	LastBytes       int64      `json:"last_bytes"`
	LastCorruptions int        `json:"last_corruptions"`
	LastHealed      int        `json:"last_healed"`
	LastQuarantined int        `json:"last_quarantined"`
	LastError       string     `json:"last_error,omitempty"`
	CurrentBucket   string     `json:"current_bucket,omitempty"`
}

// Scrubber walks stored objects, recomputes checksums, and optionally heals.
type Scrubber struct {
	Meta     ObjectStore
	Bytes    ByteStore
	Healer   Healer
	IsLeader LeaderFunc
	Config   Config
	NodeID   string

	mu      sync.Mutex
	running bool
	status  Status
	trigger chan struct{}
}

func NewScrubber(meta ObjectStore, bytes ByteStore, healer Healer, cfg Config) *Scrubber {
	s := &Scrubber{
		Meta:    meta,
		Bytes:   bytes,
		Healer:  healer,
		Config:  cfg,
		trigger: make(chan struct{}, 1),
	}
	s.status = Status{
		Enabled:     cfg.Enabled,
		ReadVerify:  cfg.ReadVerify,
		AutoHeal:    cfg.AutoHeal,
		Interval:    cfg.Interval.String(),
		BytesPerSec: cfg.BytesPerSec,
		Leader:      true,
	}
	return s
}

func (s *Scrubber) Snapshot() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	st.Running = s.running
	st.Enabled = s.Config.Enabled
	st.ReadVerify = s.Config.ReadVerify
	st.AutoHeal = s.Config.AutoHeal
	st.Interval = s.Config.Interval.String()
	st.BytesPerSec = s.Config.BytesPerSec
	return st
}

func (s *Scrubber) SetConfig(cfg Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Config = cfg
}

// Trigger asks the worker to start a run soon. Extra triggers while a run is
// queued are dropped.
func (s *Scrubber) Trigger() {
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

// Run loops until ctx is cancelled. Followers skip scheduled runs.
func (s *Scrubber) Run(ctx context.Context) {
	interval := s.Config.Interval
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.Config.Enabled {
				continue
			}
			if !s.leader(ctx) {
				continue
			}
			if _, err := s.RunOnce(ctx, ""); err != nil {
				slog.Warn("scrubber run", "err", err)
			}
		case <-s.trigger:
			if _, err := s.RunOnce(ctx, ""); err != nil {
				slog.Warn("scrubber trigger", "err", err)
			}
		}
	}
}

func (s *Scrubber) leader(ctx context.Context) bool {
	if s.IsLeader == nil {
		return true
	}
	return s.IsLeader(ctx)
}

// RunOnce scans every bucket, or one bucket when bucketKey is set.
func (s *Scrubber) RunOnce(ctx context.Context, bucketKey string) (Status, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return s.Snapshot(), nil
	}
	s.running = true
	nowStart := time.Now().UTC()
	s.status.LastStartedAt = &nowStart
	s.status.LastError = ""
	s.status.Leader = s.leader(ctx)
	s.mu.Unlock()

	start := time.Now()
	var objects int
	var bytesN int64
	var corrupt, healed, quarantined int
	var runErr error

	defer func() {
		dur := time.Since(start)
		s.mu.Lock()
		s.running = false
		nowFinish := time.Now().UTC()
		s.status.LastFinishedAt = &nowFinish
		s.status.LastDurationMS = dur.Milliseconds()
		s.status.LastObjects = objects
		s.status.LastBytes = bytesN
		s.status.LastCorruptions = corrupt
		s.status.LastHealed = healed
		s.status.LastQuarantined = quarantined
		s.status.CurrentBucket = ""
		if runErr != nil {
			s.status.LastError = runErr.Error()
		}
		s.mu.Unlock()
		observability.SetScrubLastRun(dur, time.Now().UTC())
	}()

	buckets, err := s.Meta.ListBuckets()
	if err != nil {
		runErr = err
		return s.Snapshot(), err
	}
	limiter := newRateLimiter(s.Config.BytesPerSec)
	for _, b := range buckets {
		key := b.EffectiveStorageKey()
		if bucketKey != "" && key != bucketKey && b.Name != bucketKey {
			continue
		}
		s.mu.Lock()
		s.status.CurrentBucket = b.Name
		s.mu.Unlock()
		vers, err := s.Meta.ListObjectVersions(key, "", 0)
		if err != nil {
			runErr = err
			return s.Snapshot(), err
		}
		for _, rec := range vers {
			if rec.IsDeleteMarker {
				continue
			}
			select {
			case <-ctx.Done():
				runErr = ctx.Err()
				return s.Snapshot(), ctx.Err()
			default:
			}
			res, n, herr := s.CheckObject(ctx, rec, true)
			objects++
			bytesN += n
			observability.AddScrubObjectsScanned(1)
			observability.AddScrubBytesScanned(n)
			limiter.wait(n)
			if herr != nil {
				slog.Warn("scrub object", "bucket", rec.Bucket, "key", rec.Key, "err", herr)
			}
			switch res.Status {
			case StatusCorrupt, StatusQuarantined:
				corrupt++
			case StatusRepaired:
				healed++
				corrupt++
			}
			if res.Status == StatusQuarantined {
				quarantined++
			}
		}
	}
	return s.Snapshot(), nil
}

// CheckObject hashes stored bytes and compares them with metadata.
// When persist is true the object row is updated with the outcome.
func (s *Scrubber) CheckObject(ctx context.Context, rec metadata.ObjectRecord, persist bool) (ObjectResult, int64, error) {
	res := ObjectResult{
		Key:               rec.Key,
		VersionID:         rec.VersionID,
		Size:              rec.Size,
		ETag:              rec.ETag,
		ChecksumSHA256:    rec.ChecksumSHA256,
		ChecksumCRC64NVME: rec.ChecksumCRC64NVME,
		LegacyETag:        UsedLegacyETag(rec.ChecksumSHA256),
	}
	rc, _, err := s.Bytes.GetObjectVersion(ctx, rec.Bucket, rec.Key, rec.VersionID)
	if err != nil {
		res.Status = StatusMissing
		res.Detail = err.Error()
		return res, 0, err
	}
	sums, err := HashReader(rc)
	_ = rc.Close()
	if err != nil {
		res.Status = StatusCorrupt
		res.Detail = err.Error()
		return res, sums.Size, err
	}
	res.ComputedSHA256 = sums.SHA256
	if Match(sums, rec.ChecksumSHA256, rec.ChecksumCRC64NVME, rec.ETag) {
		res.Status = StatusOK
		if persist {
			s.persistOutcome(rec, sums, StatusOK)
		}
		return res, sums.Size, nil
	}
	observability.IncScrubCorruptions()
	if s.Config.AutoHeal && s.Healer != nil {
		if herr := s.Healer.HealCorrupt(ctx, rec); herr == nil {
			rc2, _, err2 := s.Bytes.GetObjectVersion(ctx, rec.Bucket, rec.Key, rec.VersionID)
			if err2 == nil {
				sums2, err3 := HashReader(rc2)
				_ = rc2.Close()
				if err3 == nil && Match(sums2, rec.ChecksumSHA256, rec.ChecksumCRC64NVME, rec.ETag) {
					observability.IncScrubAutoHealed()
					res.Status = StatusRepaired
					res.ComputedSHA256 = sums2.SHA256
					res.Detail = "restored from replica or erasure reconstruction"
					if persist {
						s.persistOutcome(rec, sums2, StatusRepaired)
					}
					return res, sums.Size + sums2.Size, nil
				}
			}
		}
	}
	res.Status = StatusQuarantined
	res.Detail = "checksum mismatch; no healthy replica or shard set restored the object"
	if persist {
		s.persistOutcome(rec, sums, StatusQuarantined)
	}
	return res, sums.Size, nil
}

func (s *Scrubber) persistOutcome(rec metadata.ObjectRecord, sums Sums, status string) {
	now := time.Now().UTC()
	rec.IntegrityStatus = status
	rec.IntegrityCheckedAt = &now
	if rec.ChecksumSHA256 == "" && (status == StatusOK || status == StatusRepaired) {
		rec.ChecksumSHA256 = sums.SHA256
		rec.ChecksumCRC64NVME = sums.CRC64NVME
	}
	var err error
	if rec.VersionID != "" {
		err = s.Meta.PutObjectVersioned(rec)
	} else {
		err = s.Meta.PutObject(rec)
	}
	if err != nil {
		slog.Warn("scrub persist", "bucket", rec.Bucket, "key", rec.Key, "err", err)
	}
}

type rateLimiter struct {
	bytesPerSec int64
	start       time.Time
	sent        int64
}

func newRateLimiter(bps int64) *rateLimiter {
	return &rateLimiter{bytesPerSec: bps, start: time.Now()}
}

func (r *rateLimiter) wait(n int64) {
	if r == nil || r.bytesPerSec <= 0 || n <= 0 {
		return
	}
	r.sent += n
	need := time.Duration(float64(r.sent) / float64(r.bytesPerSec) * float64(time.Second))
	elapsed := time.Since(r.start)
	if need > elapsed {
		time.Sleep(need - elapsed)
	}
}
