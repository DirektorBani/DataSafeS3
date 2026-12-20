package s3

import (
	"encoding/xml"
	"io"
	"net/http"
	"strings"

	"github.com/DirektorBani/datasafe/internal/observability"
	"github.com/DirektorBani/datasafe/internal/s3select"
)

type selectRequestXML struct {
	XMLName            xml.Name `xml:"SelectObjectContentRequest"`
	Expression         string   `xml:"Expression"`
	ExpressionType     string   `xml:"ExpressionType"`
	InputSerialization struct {
		CompressionType string `xml:"CompressionType"`
		CSV             *struct {
			FileHeaderInfo             string `xml:"FileHeaderInfo"`
			FieldDelimiter             string `xml:"FieldDelimiter"`
			RecordDelimiter            string `xml:"RecordDelimiter"`
			QuoteCharacter             string `xml:"QuoteCharacter"`
			AllowQuotedRecordDelimiter string `xml:"AllowQuotedRecordDelimiter"`
		} `xml:"CSV"`
		JSON *struct {
			Type string `xml:"Type"`
		} `xml:"JSON"`
		Parquet *struct{} `xml:"Parquet"`
	} `xml:"InputSerialization"`
	OutputSerialization struct {
		CSV *struct {
			FieldDelimiter string `xml:"FieldDelimiter"`
		} `xml:"CSV"`
		JSON *struct {
			RecordDelimiter string `xml:"RecordDelimiter"`
		} `xml:"JSON"`
	} `xml:"OutputSerialization"`
	RequestProgress *struct {
		Enabled bool `xml:"Enabled"`
	} `xml:"RequestProgress"`
}

func (h *Handler) selectObjectContent(w http.ResponseWriter, r *http.Request, bucket, key string) {
	if !h.validObjectKey(w, r, key) {
		return
	}
	creds, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if !h.authorize(w, r, creds, bucket, key, "s3:GetObject") {
		return
	}
	sk, ok := h.storageBucket(w, r, creds, bucket)
	if !ok {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "MalformedXML", "invalid xml")
		return
	}
	var req selectRequestXML
	if err := xml.Unmarshal(raw, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "MalformedXML", "invalid xml")
		return
	}
	if strings.TrimSpace(req.Expression) == "" {
		writeError(w, r, http.StatusBadRequest, "InvalidRequest", "Expression is required")
		return
	}
	if req.ExpressionType != "" && !strings.EqualFold(req.ExpressionType, "SQL") {
		writeError(w, r, http.StatusBadRequest, "InvalidRequest", "ExpressionType must be SQL")
		return
	}

	in := s3select.Input{Format: "CSV", Compression: req.InputSerialization.CompressionType, FileHeaderInfo: "USE"}
	switch {
	case req.InputSerialization.Parquet != nil:
		in.Format = "PARQUET"
	case req.InputSerialization.JSON != nil:
		in.Format = "JSON"
		in.JSONType = req.InputSerialization.JSON.Type
	case req.InputSerialization.CSV != nil:
		in.Format = "CSV"
		if req.InputSerialization.CSV.FileHeaderInfo != "" {
			in.FileHeaderInfo = req.InputSerialization.CSV.FileHeaderInfo
		}
		if d := req.InputSerialization.CSV.FieldDelimiter; d != "" {
			in.Delimiter = []rune(d)[0]
		}
	default:
		// Infer from key suffix when the client omitted InputSerialization.
		lk := strings.ToLower(key)
		switch {
		case strings.HasSuffix(lk, ".parquet") || strings.HasSuffix(lk, ".pq"):
			in.Format = "PARQUET"
		case strings.HasSuffix(lk, ".json") || strings.HasSuffix(lk, ".jsonl"):
			in.Format = "JSON"
			if strings.HasSuffix(lk, ".jsonl") {
				in.JSONType = "LINES"
			} else {
				in.JSONType = "DOCUMENT"
			}
		}
	}

	rc, rec, err := h.Svc.GetObject(r.Context(), sk, key, r.URL.Query().Get("versionId"))
	if err != nil {
		mapErr(w, r, err)
		return
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "InternalError", "read failed")
		return
	}

	sel := s3select.Request{
		SQL:        req.Expression,
		Input:      in,
		OutputJSON: req.OutputSerialization.JSON != nil,
		OutputCSV:  req.OutputSerialization.CSV != nil || req.OutputSerialization.JSON == nil,
		Progress:   req.RequestProgress != nil && req.RequestProgress.Enabled,
	}
	result, err := s3select.Run(data, key, sel)
	w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
	w.WriteHeader(http.StatusOK)
	if err != nil {
		_ = s3select.WriteError(w, "ParseSelectFailure", err.Error())
		_ = s3select.WriteEvent(w, "End", "application/xml", nil)
		return
	}
	if sel.Progress {
		_ = s3select.WriteEvent(w, "Progress", "application/xml", s3select.ProgressXML(result))
	}
	if len(result.Payload) > 0 {
		ct := "application/octet-stream"
		_ = s3select.WriteEvent(w, "Records", ct, result.Payload)
	}
	_ = s3select.WriteEvent(w, "Stats", "application/xml", s3select.StatsXML(result))
	_ = s3select.WriteEvent(w, "End", "application/xml", nil)
	_ = rec
	observability.IncS3ReadOps(bucket)
}

// SelectBytes runs S3 Select for the Admin/console path and returns decoded records.
func SelectBytes(data []byte, key, sql, format, jsonType, header string) (s3select.Result, error) {
	in := s3select.Input{Format: format, FileHeaderInfo: header, JSONType: jsonType}
	if in.Format == "" {
		in.Format = "CSV"
	}
	if in.FileHeaderInfo == "" {
		in.FileHeaderInfo = "USE"
	}
	return s3select.Run(data, key, s3select.Request{SQL: sql, Input: in, OutputCSV: true})
}
