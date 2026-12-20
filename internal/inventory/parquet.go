package inventory

import (
	"bytes"
	"fmt"
	"io"
	"time"

	"github.com/parquet-go/parquet-go"
)

// ParquetRow is the on-disk inventory schema (AWS-compatible names).
type ParquetRow struct {
	Bucket           string `parquet:"bucket"`
	Key              string `parquet:"key"`
	VersionID        string `parquet:"version_id,optional"`
	IsLatest         bool   `parquet:"is_latest"`
	IsDeleteMarker   bool   `parquet:"is_delete_marker"`
	Size             int64  `parquet:"size"`
	LastModifiedDate string `parquet:"last_modified_date"`
	ETag             string `parquet:"e_tag,optional"`
	StorageClass     string `parquet:"storage_class,optional"`
}

// WriteParquet writes inventory rows as an Apache Parquet file.
func WriteParquet(w io.Writer, rows []Row) error {
	pw := parquet.NewGenericWriter[ParquetRow](w)
	batch := make([]ParquetRow, 0, len(rows))
	for _, r := range rows {
		batch = append(batch, ParquetRow{
			Bucket:           r.Bucket,
			Key:              r.Key,
			VersionID:        r.VersionID,
			IsLatest:         true,
			Size:             r.Size,
			LastModifiedDate: r.LastModified.UTC().Format(time.RFC3339),
			ETag:             r.ETag,
			StorageClass:     r.StorageClass,
		})
	}
	if len(batch) == 0 {
		batch = []ParquetRow{}
	}
	if _, err := pw.Write(batch); err != nil {
		_ = pw.Close()
		return fmt.Errorf("parquet write: %w", err)
	}
	return pw.Close()
}

// WriteParquetBytes is a helper for tests and dest-bucket writes.
func WriteParquetBytes(rows []Row) ([]byte, error) {
	var buf bytes.Buffer
	if err := WriteParquet(&buf, rows); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ReadParquetRows reads a Parquet inventory file (used by tests and S3 Select).
func ReadParquetRows(data []byte) ([]ParquetRow, error) {
	r := parquet.NewGenericReader[ParquetRow](bytes.NewReader(data))
	defer r.Close()
	out := make([]ParquetRow, r.NumRows())
	n, err := r.Read(out)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return out[:n], nil
}
