package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DirektorBani/datasafe/internal/audit"
)

func TestAuditChainVerifyAndCheckpoint(t *testing.T) {
	s := testServer(t)
	tok := loginToken(t, s, "admin", "admin")

	req := authReq(http.MethodPost, "/api/v1/buckets/audit-b", tok, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("bucket %d %s", rec.Code, rec.Body.String())
	}

	req = authReq(http.MethodPost, "/api/v1/audit/checkpoint", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("checkpoint %d %s", rec.Code, rec.Body.String())
	}

	req = authReq(http.MethodGet, "/api/v1/audit/verify", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify %d %s", rec.Code, rec.Body.String())
	}
	var res audit.VerifyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Records == 0 {
		t.Fatalf("verify %+v", res)
	}

	req = authReq(http.MethodGet, "/api/v1/audit/pubkey", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "public_key") {
		t.Fatalf("pubkey %d %s", rec.Code, rec.Body.String())
	}
}

func TestEvidencePackSignedZip(t *testing.T) {
	s := testServer(t)
	tok := loginToken(t, s, "admin", "admin")

	req := authReq(http.MethodPost, "/api/v1/buckets/ev-pack", tok, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("bucket %d %s", rec.Code, rec.Body.String())
	}
	req = authReq(http.MethodPut, "/api/v1/buckets/ev-pack/objects/a.txt", tok, []byte("hello"))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("put %d %s", rec.Code, rec.Body.String())
	}

	body, _ := json.Marshal(map[string]string{"bucket": "ev-pack", "period": "all"})
	req = authReq(http.MethodPost, "/api/v1/evidence-pack", tok, body)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pack %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "zip") {
		t.Fatalf("content-type %s", ct)
	}
	manifest, err := audit.VerifyEvidencePack(rec.Body.Bytes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) < 6 {
		t.Fatalf("manifest files %d", len(manifest.Files))
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	need := map[string]bool{
		"audit/activity.json": false, "audit/checkpoints.json": false,
		"inventory/snapshot.csv": false, "lock/retention.json": false,
		"sbom/reference.json": false, "manifest.json": false,
	}
	for _, f := range zr.File {
		if _, ok := need[f.Name]; ok {
			need[f.Name] = true
		}
		if f.Name == "sbom/reference.json" {
			rc, _ := f.Open()
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			if !bytes.Contains(raw, []byte("gitverse.ru/DirektorBani/DataSafeS3")) {
				t.Fatalf("sbom reference %s", raw)
			}
		}
	}
	for name, ok := range need {
		if !ok {
			t.Fatalf("missing %s", name)
		}
	}
}

func TestSIEMSettingsAndTCPDelivery(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 4096)
			n, _ := conn.Read(buf)
			_ = conn.Close()
			if n > 0 {
				got <- string(buf[:n])
			}
		}
	}()

	s := testServer(t)
	tok := loginToken(t, s, "admin", "admin")
	payload, _ := json.Marshal(map[string]any{
		"enabled":  true,
		"address":  ln.Addr().String(),
		"protocol": "tcp",
		"format":   "cef",
	})
	req := authReq(http.MethodPut, "/api/v1/siem/settings", tok, payload)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("siem put %d %s", rec.Code, rec.Body.String())
	}

	req = authReq(http.MethodPost, "/api/v1/siem/test", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("siem test %d %s", rec.Code, rec.Body.String())
	}
	select {
	case line := <-got:
		if !strings.Contains(line, "CEF:0|DataSafeS3") {
			t.Fatalf("frame %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no SIEM frame")
	}

	req = authReq(http.MethodGet, "/api/v1/events/delivery", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"siem"`) {
		t.Fatalf("delivery %d %s", rec.Code, rec.Body.String())
	}
}
