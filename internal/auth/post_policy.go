package auth

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// POSTPolicy is the decoded browser-upload policy document.
type POSTPolicy struct {
	Expiration string `json:"expiration"`
	Conditions []any  `json:"conditions"`
}

// SignPOSTPolicy returns the hex SigV4 signature of a Base64 policy document.
// Unlike header SigV4, the string-to-sign is the policy itself.
func SignPOSTPolicy(secret, dateStamp, region, policyB64 string) string {
	return sign(secret, dateStamp, region, "s3", policyB64)
}

// VerifyPOSTPolicy checks expiration, field conditions, and the SigV4 signature.
func (s *Signer) VerifyPOSTPolicy(fields map[string]string, fileSize int64) (Credentials, error) {
	policyB64 := fields["policy"]
	if policyB64 == "" {
		policyB64 = fields["Policy"]
	}
	if policyB64 == "" {
		return Credentials{}, ErrInvalidAuth
	}
	raw, err := base64.StdEncoding.DecodeString(policyB64)
	if err != nil {
		return Credentials{}, ErrInvalidAuth
	}
	var pol POSTPolicy
	if err := json.Unmarshal(raw, &pol); err != nil {
		return Credentials{}, ErrInvalidAuth
	}
	if pol.Expiration == "" {
		return Credentials{}, ErrInvalidAuth
	}
	exp, err := parsePolicyExpiration(pol.Expiration)
	if err != nil {
		return Credentials{}, ErrInvalidAuth
	}
	if time.Now().UTC().After(exp) {
		return Credentials{}, ErrExpired
	}

	algo := firstField(fields, "x-amz-algorithm", "X-Amz-Algorithm")
	cred := firstField(fields, "x-amz-credential", "X-Amz-Credential")
	date := firstField(fields, "x-amz-date", "X-Amz-Date")
	sig := firstField(fields, "x-amz-signature", "X-Amz-Signature")
	if algo != "" && algo != "AWS4-HMAC-SHA256" {
		return Credentials{}, ErrInvalidAuth
	}
	if cred == "" || date == "" || sig == "" {
		return Credentials{}, ErrMissingAuth
	}
	credFields := strings.Split(cred, "/")
	if len(credFields) != 5 {
		return Credentials{}, ErrInvalidAuth
	}
	accessKey := credFields[0]
	creds, ok := s.Lookup(accessKey)
	if !ok {
		return Credentials{}, ErrInvalidAuth
	}
	expected := SignPOSTPolicy(creds.SecretKey, credFields[1], s.Region, policyB64)
	if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected)) {
		return Credentials{}, ErrSignatureMismatch
	}

	if err := matchPOSTConditions(pol.Conditions, fields, fileSize); err != nil {
		return Credentials{}, err
	}
	return creds, nil
}

func parsePolicyExpiration(s string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.000Z",
		"2006-01-02T15:04:05Z",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("bad expiration")
}

func firstField(fields map[string]string, names ...string) string {
	for _, n := range names {
		if v, ok := fields[n]; ok && v != "" {
			return v
		}
		for k, v := range fields {
			if strings.EqualFold(k, n) && v != "" {
				return v
			}
		}
	}
	return ""
}

func matchPOSTConditions(conds []any, fields map[string]string, fileSize int64) error {
	covered := map[string]struct{}{}
	for _, c := range conds {
		switch v := c.(type) {
		case map[string]any:
			for k, raw := range v {
				want := fmt.Sprint(raw)
				got := fieldValue(fields, k)
				if got != want {
					return fmt.Errorf("policy condition failed")
				}
				covered[strings.ToLower(k)] = struct{}{}
			}
		case []any:
			if len(v) < 2 {
				return fmt.Errorf("policy condition failed")
			}
			op := strings.ToLower(fmt.Sprint(v[0]))
			switch op {
			case "eq":
				if len(v) != 3 {
					return fmt.Errorf("policy condition failed")
				}
				name := strings.TrimPrefix(fmt.Sprint(v[1]), "$")
				if fieldValue(fields, name) != fmt.Sprint(v[2]) {
					return fmt.Errorf("policy condition failed")
				}
				covered[strings.ToLower(name)] = struct{}{}
			case "starts-with":
				if len(v) != 3 {
					return fmt.Errorf("policy condition failed")
				}
				name := strings.TrimPrefix(fmt.Sprint(v[1]), "$")
				if !strings.HasPrefix(fieldValue(fields, name), fmt.Sprint(v[2])) {
					return fmt.Errorf("policy condition failed")
				}
				covered[strings.ToLower(name)] = struct{}{}
			case "content-length-range":
				if len(v) != 3 {
					return fmt.Errorf("policy condition failed")
				}
				min, err1 := toInt64(v[1])
				max, err2 := toInt64(v[2])
				if err1 != nil || err2 != nil || fileSize < min || fileSize > max {
					return fmt.Errorf("policy condition failed")
				}
			default:
				return fmt.Errorf("policy condition failed")
			}
		default:
			return fmt.Errorf("policy condition failed")
		}
	}
	ignore := map[string]struct{}{
		"file": {}, "policy": {}, "x-amz-signature": {},
		"x-amz-algorithm": {}, "x-amz-credential": {}, "x-amz-date": {},
		"x-amz-security-token": {},
	}
	for k := range fields {
		lk := strings.ToLower(k)
		if _, ok := ignore[lk]; ok {
			continue
		}
		if strings.HasPrefix(lk, "x-ignore-") {
			continue
		}
		if _, ok := covered[lk]; !ok {
			return fmt.Errorf("policy condition failed")
		}
	}
	return nil
}

func fieldValue(fields map[string]string, name string) string {
	if v, ok := fields[name]; ok {
		return v
	}
	for k, v := range fields {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func toInt64(v any) (int64, error) {
	switch n := v.(type) {
	case float64:
		return int64(n), nil
	case json.Number:
		return n.Int64()
	case string:
		return strconv.ParseInt(n, 10, 64)
	case int:
		return int64(n), nil
	case int64:
		return n, nil
	default:
		return 0, fmt.Errorf("not a number")
	}
}
