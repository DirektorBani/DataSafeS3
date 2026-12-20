package s3select

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Request is a parsed SelectObjectContent call.
type Request struct {
	SQL        string
	Input      Input
	OutputCSV  bool
	OutputJSON bool
	Progress   bool
}

// Result is the evaluated query output plus stats.
type Result struct {
	Payload        []byte
	BytesScanned   int64
	BytesProcessed int64
	BytesReturned  int64
}

// Run evaluates SQL over object bytes.
func Run(data []byte, key string, req Request) (Result, error) {
	raw := data
	decoded, err := maybeGunzip(data, req.Input.Compression, key)
	if err != nil {
		return Result{}, err
	}
	rows, err := loadRows(decoded, req.Input)
	if err != nil {
		return Result{}, err
	}
	q, err := parseSQL(req.SQL)
	if err != nil {
		return Result{}, err
	}
	filtered := rows[:0]
	if q.where == nil {
		filtered = rows
	} else {
		filtered = make([]map[string]string, 0, len(rows))
		for _, row := range rows {
			ok, err := evalBool(q.where, row)
			if err != nil {
				return Result{}, err
			}
			if ok {
				filtered = append(filtered, row)
			}
		}
	}
	if q.limit >= 0 && q.limit < len(filtered) && !q.aggs {
		filtered = filtered[:q.limit]
	}
	var payload []byte
	if q.aggs {
		payload, err = formatAgg(q, filtered, req)
	} else {
		payload, err = formatRows(q, filtered, req)
	}
	if err != nil {
		return Result{}, err
	}
	if q.aggs && q.limit == 0 {
		payload = nil
	}
	return Result{
		Payload:        payload,
		BytesScanned:   int64(len(raw)),
		BytesProcessed: int64(len(decoded)),
		BytesReturned:  int64(len(payload)),
	}, nil
}

func formatRows(q *query, rows []map[string]string, req Request) ([]byte, error) {
	var buf bytes.Buffer
	if req.OutputJSON {
		for _, row := range rows {
			obj := projectRow(q, row)
			b, err := json.Marshal(obj)
			if err != nil {
				return nil, err
			}
			buf.Write(b)
			buf.WriteByte('\n')
		}
		return buf.Bytes(), nil
	}
	w := csv.NewWriter(&buf)
	for _, row := range rows {
		obj := projectRow(q, row)
		rec := projectRecord(q, obj)
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func projectRow(q *query, row map[string]string) map[string]string {
	out := map[string]string{}
	for _, p := range q.proj {
		if p.star {
			for k, v := range row {
				if strings.HasPrefix(k, "_") || k != strings.ToLower(k) || row[k] == v {
					if k == strings.ToLower(k) || !hasLowerDup(row, k) {
						out[k] = v
					}
				}
			}
			// Prefer original keys: copy everything that is not a lowercase duplicate.
			out = map[string]string{}
			for k, v := range row {
				if k != strings.ToLower(k) {
					out[k] = v
					continue
				}
				if _, ok := row[strings.ToUpper(k[:1])+k[1:]]; ok && k != strings.ToUpper(k[:1])+k[1:] {
					continue
				}
				out[k] = v
			}
			continue
		}
		name := p.as
		if name == "" {
			name = p.col
		}
		out[name] = lookup(row, p.col)
	}
	return out
}

func hasLowerDup(row map[string]string, k string) bool {
	return false
}

func projectRecord(q *query, obj map[string]string) []string {
	var rec []string
	for _, p := range q.proj {
		if p.star {
			// stable-ish: emit values in projection order of keys
			keys := make([]string, 0, len(obj))
			for k := range obj {
				keys = append(keys, k)
			}
			// keep insertion by sorting for determinism
			for i := 0; i < len(keys); i++ {
				for j := i + 1; j < len(keys); j++ {
					if keys[j] < keys[i] {
						keys[i], keys[j] = keys[j], keys[i]
					}
				}
			}
			for _, k := range keys {
				rec = append(rec, obj[k])
			}
			return rec
		}
		name := p.as
		if name == "" {
			name = p.col
		}
		rec = append(rec, obj[name])
	}
	return rec
}

func formatAgg(q *query, rows []map[string]string, req Request) ([]byte, error) {
	obj := map[string]string{}
	var rec []string
	for _, p := range q.proj {
		name := p.as
		if name == "" {
			name = strings.ToLower(p.agg)
			if p.col != "" && p.col != "*" {
				name += "_" + p.col
			}
		}
		val := aggregate(p, rows)
		obj[name] = val
		rec = append(rec, val)
	}
	if req.OutputJSON {
		b, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		return append(b, '\n'), nil
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(rec)
	w.Flush()
	return buf.Bytes(), w.Error()
}

func aggregate(p proj, rows []map[string]string) string {
	switch p.agg {
	case "COUNT":
		if p.col == "*" || p.col == "" {
			return strconv.Itoa(len(rows))
		}
		n := 0
		for _, row := range rows {
			if lookup(row, p.col) != "" {
				n++
			}
		}
		return strconv.Itoa(n)
	case "SUM", "AVG", "MIN", "MAX":
		var sum float64
		var n int
		var min, max float64
		for _, row := range rows {
			v := lookup(row, p.col)
			if v == "" {
				continue
			}
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				continue
			}
			if n == 0 || f < min {
				min = f
			}
			if n == 0 || f > max {
				max = f
			}
			sum += f
			n++
		}
		if n == 0 {
			return ""
		}
		switch p.agg {
		case "SUM":
			return trimFloat(sum)
		case "AVG":
			return trimFloat(sum / float64(n))
		case "MIN":
			return trimFloat(min)
		case "MAX":
			return trimFloat(max)
		}
	}
	return ""
}

func trimFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func lookup(row map[string]string, name string) string {
	name = strings.TrimSpace(name)
	if v, ok := row[name]; ok {
		return v
	}
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	if v, ok := row[name]; ok {
		return v
	}
	if v, ok := row[strings.ToLower(name)]; ok {
		return v
	}
	for k, v := range row {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func evalBool(e expr, row map[string]string) (bool, error) {
	switch t := e.(type) {
	case binExpr:
		switch t.op {
		case "AND":
			a, err := evalBool(t.left, row)
			if err != nil || !a {
				return a, err
			}
			return evalBool(t.right, row)
		case "OR":
			a, err := evalBool(t.left, row)
			if err != nil {
				return false, err
			}
			if a {
				return true, nil
			}
			return evalBool(t.right, row)
		default:
			lv := evalVal(t.left, row)
			rv := evalVal(t.right, row)
			return compare(lv, rv, t.op), nil
		}
	case notExpr:
		v, err := evalBool(t.inner, row)
		return !v, err
	case likeExpr:
		v := evalVal(t.left, row)
		ok := likeMatch(v, t.pattern)
		if t.not {
			ok = !ok
		}
		return ok, nil
	case nullExpr:
		v := evalVal(t.inner, row)
		isNull := v == ""
		if t.not {
			return !isNull, nil
		}
		return isNull, nil
	case inExpr:
		v := evalVal(t.left, row)
		found := false
		for _, x := range t.vals {
			if compare(v, evalVal(x, row), "=") {
				found = true
				break
			}
		}
		if t.not {
			return !found, nil
		}
		return found, nil
	default:
		return evalVal(e, row) != "", nil
	}
}

func evalVal(e expr, row map[string]string) string {
	switch t := e.(type) {
	case colExpr:
		return lookup(row, t.name)
	case litExpr:
		return t.val
	default:
		return ""
	}
}

func compare(a, b, op string) bool {
	af, aerr := strconv.ParseFloat(a, 64)
	bf, berr := strconv.ParseFloat(b, 64)
	numeric := aerr == nil && berr == nil
	switch op {
	case "=":
		if numeric {
			return af == bf
		}
		return a == b
	case "!=":
		if numeric {
			return af != bf
		}
		return a != b
	case "<":
		if numeric {
			return af < bf
		}
		return a < b
	case ">":
		if numeric {
			return af > bf
		}
		return a > b
	case "<=":
		if numeric {
			return af <= bf
		}
		return a <= b
	case ">=":
		if numeric {
			return af >= bf
		}
		return a >= b
	}
	return false
}

func likeMatch(s, pattern string) bool {
	// SQL LIKE: % any, _ one char. Case-sensitive.
	return likeRec(s, pattern)
}

func likeRec(s, p string) bool {
	for len(p) > 0 {
		switch p[0] {
		case '%':
			for i := 0; i <= len(s); i++ {
				if likeRec(s[i:], p[1:]) {
					return true
				}
			}
			return false
		case '_':
			if len(s) == 0 {
				return false
			}
			s, p = s[1:], p[1:]
		default:
			if len(s) == 0 || s[0] != p[0] {
				return false
			}
			s, p = s[1:], p[1:]
		}
	}
	return len(s) == 0
}

// StatsXML is the payload of a Stats event.
func StatsXML(r Result) []byte {
	return []byte(fmt.Sprintf("<Stats><BytesScanned>%d</BytesScanned><BytesProcessed>%d</BytesProcessed><BytesReturned>%d</BytesReturned></Stats>",
		r.BytesScanned, r.BytesProcessed, r.BytesReturned))
}

// ProgressXML is the payload of a Progress event.
func ProgressXML(r Result) []byte {
	return []byte(fmt.Sprintf("<Progress><BytesScanned>%d</BytesScanned><BytesProcessed>%d</BytesProcessed><BytesReturned>%d</BytesReturned></Progress>",
		r.BytesScanned, r.BytesProcessed, r.BytesReturned))
}
