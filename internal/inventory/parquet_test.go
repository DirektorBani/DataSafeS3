package inventory

import (
	"testing"
	"time"

	"github.com/DirektorBani/datasafe/internal/metadata"
)

func TestWriteParquetReadable(t *testing.T) {
	rows := []Row{{
		Bucket:       "photos",
		Key:          "a.jpg",
		Size:         12,
		LastModified: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		ETag:         `"abc"`,
		StorageClass: "STANDARD",
		VersionID:    "v1",
	}}
	raw, err := WriteParquetBytes(rows)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadParquetRows(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Key != "a.jpg" || got[0].Size != 12 {
		t.Fatalf("got %+v", got)
	}
}

func TestDueDailyWeekly(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	cfg := metadata.InventoryConfig{Enabled: true, Schedule: "Daily"}
	if !Due(cfg, now) {
		t.Fatal("never-run daily should be due")
	}
	last := now.Add(-2 * time.Hour)
	cfg.LastRunAt = &last
	if Due(cfg, now) {
		t.Fatal("daily ran 2h ago should wait")
	}
	last = now.Add(-25 * time.Hour)
	cfg.LastRunAt = &last
	if !Due(cfg, now) {
		t.Fatal("daily ran 25h ago should be due")
	}
}
