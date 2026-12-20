package s3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"github.com/DirektorBani/datasafe/internal/integrity"
	"github.com/DirektorBani/datasafe/internal/metadata"
	"github.com/DirektorBani/datasafe/internal/observability"
)

// ErrObjectCorrupt is returned when optional GET verification finds a checksum mismatch
// that auto-heal could not repair.
var ErrObjectCorrupt = errors.New("stored object failed checksum verification")

func (s *Service) fillStoredChecksums(rec *metadata.ObjectRecord) {
	if s == nil || rec == nil || rec.IsDeleteMarker {
		return
	}
	rc, _, err := s.Backend.GetObjectVersion(context.Background(), rec.Bucket, rec.Key, rec.VersionID)
	if err != nil {
		return
	}
	sums, err := integrity.HashReader(rc)
	_ = rc.Close()
	if err != nil {
		return
	}
	rec.ChecksumSHA256 = sums.SHA256
	rec.ChecksumCRC64NVME = sums.CRC64NVME
	now := time.Now().UTC()
	rec.IntegrityStatus = integrity.StatusOK
	rec.IntegrityCheckedAt = &now
}

func (s *Service) readVerifyEnabled(bucket string) bool {
	if s.ReadVerify {
		return true
	}
	rec, err := s.Meta.GetBucketByKey(bucket)
	if err != nil {
		return false
	}
	return rec.ReadVerify
}

func (s *Service) verifyStoredObject(ctx context.Context, rc io.ReadCloser, rec metadata.ObjectRecord) (io.ReadCloser, metadata.ObjectRecord, error) {
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		return nil, rec, err
	}
	sums := integrity.HashBytes(data)
	if integrity.Match(sums, rec.ChecksumSHA256, rec.ChecksumCRC64NVME, rec.ETag) {
		if rec.ChecksumSHA256 == "" {
			s.backfillChecksums(rec, sums, integrity.StatusOK)
		}
		return io.NopCloser(bytes.NewReader(data)), rec, nil
	}
	observability.IncScrubCorruptions()
	if s.AutoHeal && s.HealCorruptObject != nil {
		if herr := s.HealCorruptObject(ctx, rec); herr == nil {
			rc2, _, err2 := s.Backend.GetObjectVersion(ctx, rec.Bucket, rec.Key, rec.VersionID)
			if err2 == nil {
				data2, err3 := io.ReadAll(rc2)
				_ = rc2.Close()
				if err3 == nil {
					sums2 := integrity.HashBytes(data2)
					if integrity.Match(sums2, rec.ChecksumSHA256, rec.ChecksumCRC64NVME, rec.ETag) {
						observability.IncScrubAutoHealed()
						s.backfillChecksums(rec, sums2, integrity.StatusRepaired)
						return io.NopCloser(bytes.NewReader(data2)), rec, nil
					}
				}
			}
		}
	}
	s.markIntegrity(rec, integrity.StatusQuarantined)
	return nil, rec, ErrObjectCorrupt
}

func (s *Service) backfillChecksums(rec metadata.ObjectRecord, sums integrity.Sums, status string) {
	now := time.Now().UTC()
	if rec.ChecksumSHA256 == "" {
		rec.ChecksumSHA256 = sums.SHA256
		rec.ChecksumCRC64NVME = sums.CRC64NVME
	}
	rec.IntegrityStatus = status
	rec.IntegrityCheckedAt = &now
	if rec.VersionID != "" {
		_ = s.Meta.PutObjectVersioned(rec)
		return
	}
	_ = s.Meta.PutObject(rec)
}

func (s *Service) markIntegrity(rec metadata.ObjectRecord, status string) {
	now := time.Now().UTC()
	rec.IntegrityStatus = status
	rec.IntegrityCheckedAt = &now
	if rec.VersionID != "" {
		_ = s.Meta.PutObjectVersioned(rec)
		return
	}
	_ = s.Meta.PutObject(rec)
}

// HashStoredObject reads stored bytes without decrypting and returns checksums.
func (s *Service) HashStoredObject(ctx context.Context, bucket, key, versionID string) (integrity.Sums, error) {
	rc, _, err := s.Backend.GetObjectVersion(ctx, bucket, key, versionID)
	if err != nil {
		return integrity.Sums{}, err
	}
	defer rc.Close()
	return integrity.HashReader(rc)
}
