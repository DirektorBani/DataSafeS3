package auth

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func TestVerifyPOSTPolicySigV4(t *testing.T) {
	lookup := func(ak string) (Credentials, bool) {
		if ak == "AKIA" {
			return Credentials{AccessKey: "AKIA", SecretKey: "secret"}, true
		}
		return Credentials{}, false
	}
	signer := NewSigner("us-east-1", lookup)
	exp := time.Now().UTC().Add(time.Hour).Format("2006-01-02T15:04:05.000Z")
	doc := map[string]any{
		"expiration": exp,
		"conditions": []any{
			map[string]string{"bucket": "photos"},
			[]any{"starts-with", "$key", "user/"},
			[]any{"content-length-range", 1, 1024},
			map[string]string{"x-amz-algorithm": "AWS4-HMAC-SHA256"},
			map[string]string{"x-amz-credential": "AKIA/20260101/us-east-1/s3/aws4_request"},
			map[string]string{"x-amz-date": "20260101T000000Z"},
		},
	}
	raw, _ := json.Marshal(doc)
	b64 := base64.StdEncoding.EncodeToString(raw)
	sig := SignPOSTPolicy("secret", "20260101", "us-east-1", b64)
	fields := map[string]string{
		"bucket":           "photos",
		"key":              "user/pic.jpg",
		"policy":           b64,
		"x-amz-algorithm":  "AWS4-HMAC-SHA256",
		"x-amz-credential": "AKIA/20260101/us-east-1/s3/aws4_request",
		"x-amz-date":       "20260101T000000Z",
		"x-amz-signature":  sig,
	}
	creds, err := signer.VerifyPOSTPolicy(fields, 12)
	if err != nil {
		t.Fatal(err)
	}
	if creds.AccessKey != "AKIA" {
		t.Fatalf("access key %s", creds.AccessKey)
	}
	fields["key"] = "other/pic.jpg"
	if _, err := signer.VerifyPOSTPolicy(fields, 12); err == nil {
		t.Fatal("expected starts-with failure")
	}
}

func TestVerifyPOSTPolicyExpired(t *testing.T) {
	lookup := func(ak string) (Credentials, bool) {
		return Credentials{AccessKey: "AKIA", SecretKey: "secret"}, true
	}
	signer := NewSigner("us-east-1", lookup)
	doc := map[string]any{
		"expiration": "2000-01-01T00:00:00Z",
		"conditions": []any{map[string]string{"bucket": "b"}},
	}
	raw, _ := json.Marshal(doc)
	b64 := base64.StdEncoding.EncodeToString(raw)
	sig := SignPOSTPolicy("secret", "20260101", "us-east-1", b64)
	_, err := signer.VerifyPOSTPolicy(map[string]string{
		"bucket": "b", "policy": b64,
		"x-amz-algorithm":  "AWS4-HMAC-SHA256",
		"x-amz-credential": "AKIA/20260101/us-east-1/s3/aws4_request",
		"x-amz-date":       "20260101T000000Z", "x-amz-signature": sig,
	}, 1)
	if err != ErrExpired {
		t.Fatalf("got %v", err)
	}
}
