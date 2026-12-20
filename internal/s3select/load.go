package s3select

import (
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/parquet-go/parquet-go"
)

// Input describes how to read the object.
type Input struct {
	Format         string // CSV, JSON, Parquet
	Compression    string // NONE, GZIP
	FileHeaderInfo string // USE, IGNORE, NONE
	JSONType       string // DOCUMENT, LINES
	Delimiter      rune
}

func maybeGunzip(data []byte, compression, key string) ([]byte, error) {
	gz := strings.EqualFold(compression, "GZIP") || strings.HasSuffix(strings.ToLower(key), ".gz")
	if !gz {
		return data, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func loadRows(data []byte, in Input) ([]map[string]string, error) {
	switch strings.ToUpper(in.Format) {
	case "JSON":
		return loadJSON(data, in.JSONType)
	case "PARQUET":
		return loadParquet(data)
	default:
		return loadCSV(data, in)
	}
}

func loadCSV(data []byte, in Input) ([]map[string]string, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	if in.Delimiter != 0 {
		r.Comma = in.Delimiter
	}
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, nil
	}
	headerInfo := strings.ToUpper(in.FileHeaderInfo)
	if headerInfo == "" {
		headerInfo = "NONE"
	}
	var header []string
	start := 0
	switch headerInfo {
	case "USE":
		header = recs[0]
		start = 1
	case "IGNORE":
		start = 1
		header = numberedHeader(len(recs[0]))
	default:
		header = numberedHeader(maxCols(recs))
	}
	var rows []map[string]string
	for _, rec := range recs[start:] {
		row := map[string]string{}
		for i, h := range header {
			if i < len(rec) {
				row[h] = rec[i]
				row[strings.ToLower(h)] = rec[i]
			}
		}
		// positional aliases
		for i, v := range rec {
			row["_"+strconv.Itoa(i+1)] = v
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func numberedHeader(n int) []string {
	h := make([]string, n)
	for i := 0; i < n; i++ {
		h[i] = "_" + strconv.Itoa(i+1)
	}
	return h
}

func maxCols(recs [][]string) int {
	n := 0
	for _, r := range recs {
		if len(r) > n {
			n = len(r)
		}
	}
	return n
}

func loadJSON(data []byte, jsonType string) ([]map[string]string, error) {
	jsonType = strings.ToUpper(jsonType)
	if jsonType == "" || jsonType == "LINES" {
		var rows []map[string]string
		for _, line := range bytes.Split(data, []byte("\n")) {
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}
			row, err := jsonObjectRow(line)
			if err != nil {
				if jsonType == "LINES" {
					return nil, err
				}
				// DOCUMENT fallback
				return loadJSONDocument(data)
			}
			rows = append(rows, row)
		}
		if jsonType == "LINES" {
			return rows, nil
		}
		if len(rows) > 1 {
			return rows, nil
		}
	}
	return loadJSONDocument(data)
}

func loadJSONDocument(data []byte) ([]map[string]string, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, nil
	}
	if data[0] == '[' {
		var arr []json.RawMessage
		if err := json.Unmarshal(data, &arr); err != nil {
			return nil, err
		}
		var rows []map[string]string
		for _, raw := range arr {
			row, err := jsonObjectRow(raw)
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	row, err := jsonObjectRow(data)
	if err != nil {
		return nil, err
	}
	return []map[string]string{row}, nil
}

func jsonObjectRow(raw []byte) (map[string]string, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	row := map[string]string{}
	flattenJSON("", v, row)
	return row, nil
}

func flattenJSON(prefix string, v any, row map[string]string) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			name := k
			if prefix != "" {
				name = prefix + "." + k
			}
			flattenJSON(name, child, row)
			if prefix == "" {
				flattenJSON(k, child, row)
			}
		}
	case []any:
		b, _ := json.Marshal(t)
		if prefix != "" {
			row[prefix] = string(b)
		}
	case nil:
		if prefix != "" {
			row[prefix] = ""
		}
	default:
		if prefix != "" {
			row[prefix] = fmt.Sprint(t)
			row[strings.ToLower(prefix)] = fmt.Sprint(t)
		}
	}
}

func loadParquet(data []byte) ([]map[string]string, error) {
	f, err := parquet.OpenFile(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	r := parquet.NewReader(f)
	defer r.Close()
	cols := f.Schema().Columns()
	buf := make([]parquet.Row, 32)
	var rows []map[string]string
	for {
		n, err := r.ReadRows(buf)
		for i := 0; i < n; i++ {
			m := map[string]string{}
			for _, val := range buf[i] {
				idx := val.Column()
				name := fmt.Sprintf("_%d", idx+1)
				if idx >= 0 && idx < len(cols) && len(cols[idx]) > 0 {
					name = strings.Join(cols[idx], ".")
				}
				m[name] = val.String()
				m[strings.ToLower(name)] = val.String()
			}
			rows = append(rows, m)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			break
		}
	}
	return rows, nil
}
