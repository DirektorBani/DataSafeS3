package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/DirektorBani/datasafe/internal/integrity"
	"github.com/DirektorBani/datasafe/internal/metadata"
)

func TestScrubDetectsBitrotAndSignedReport(t *testing.T) {
	s := testServer(t)
	tok := loginToken(t, s, "admin", "admin")

	req := authReq(http.MethodPost, "/api/v1/buckets/scrub-demo", tok, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create bucket %d %s", rec.Code, rec.Body.String())
	}

	put := authReq(http.MethodPut, "/api/v1/buckets/scrub-demo/objects/hello.txt", tok, []byte("hello-integrity"))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("put %d %s", rec.Code, rec.Body.String())
	}

	obj, err := s.Meta().GetObject("scrub-demo", "hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	if obj.ChecksumSHA256 == "" {
		t.Fatal("put should record sha256")
	}

	path := findObjectFile(t, s.DataDir(), "hello.txt")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[0] ^= 0xff
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	run := authReq(http.MethodPost, "/api/v1/scrub/run", tok, []byte(`{"bucket":"scrub-demo"}`))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, run)
	if rec.Code != http.StatusOK {
		t.Fatalf("scrub run %d %s", rec.Code, rec.Body.String())
	}

	obj, err = s.Meta().GetObject("scrub-demo", "hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	if obj.IntegrityStatus != integrity.StatusQuarantined {
		t.Fatalf("status %q want quarantined", obj.IntegrityStatus)
	}

	verify := authReq(http.MethodPost, "/api/v1/buckets/scrub-demo/verify", tok, []byte("{}"))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, verify)
	if rec.Code != http.StatusOK {
		t.Fatalf("verify %d %s", rec.Code, rec.Body.String())
	}
	var report integrity.SignedReport
	if err := json.Unmarshal(rec.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if err := integrity.VerifyReport("test", report); err != nil {
		t.Fatal(err)
	}
	if report.Manifest.Summary.Quarantined+report.Manifest.Summary.Corrupt == 0 {
		t.Fatalf("report did not record corruption: %+v", report.Manifest.Summary)
	}

	dl := authReq(http.MethodGet, "/api/v1/buckets/scrub-demo/verify/report?download=1", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, dl)
	if rec.Code != http.StatusOK {
		t.Fatalf("download %d %s", rec.Code, rec.Body.String())
	}

	metrics := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, metrics)
	body, _ := io.ReadAll(rec.Body)
	for _, name := range []string{
		"datasafe_scrub_objects_scanned_total",
		"datasafe_scrub_bytes_scanned_total",
		"datasafe_scrub_corruptions_detected_total",
		"datasafe_scrub_auto_healed_total",
		"datasafe_scrub_last_run_duration_seconds",
		"datasafe_scrub_last_run_timestamp_seconds",
	} {
		if !bytes.Contains(body, []byte(name)) {
			t.Fatalf("missing metric %s", name)
		}
	}
}

func TestReadVerifyAndAutoHeal(t *testing.T) {
	s := testServer(t)
	tok := loginToken(t, s, "admin", "admin")
	req := authReq(http.MethodPost, "/api/v1/buckets/heal-demo", tok, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create bucket %d %s", rec.Code, rec.Body.String())
	}
	payload := []byte("heal-me-please")
	put := authReq(http.MethodPut, "/api/v1/buckets/heal-demo/objects/obj.bin", tok, payload)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("put %d %s", rec.Code, rec.Body.String())
	}

	path := findObjectFile(t, s.DataDir(), "obj.bin")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bad := append([]byte{}, good...)
	bad[0] ^= 0xff
	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatal(err)
	}

	settings := authReq(http.MethodPut, "/api/v1/settings/buckets/heal-demo", tok, []byte(`{"description":"","read_verify":true}`))
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, settings)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings %d %s", rec.Code, rec.Body.String())
	}

	s.Svc().AutoHeal = true
	s.Svc().HealCorruptObject = func(ctx context.Context, rec metadata.ObjectRecord) error {
		return os.WriteFile(path, good, 0o644)
	}

	get := authReq(http.MethodGet, "/api/v1/buckets/heal-demo/objects/obj.bin", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, get)
	if rec.Code != http.StatusOK {
		t.Fatalf("healed get %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != string(payload) {
		t.Fatalf("body %q", rec.Body.String())
	}

	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	s.Svc().HealCorruptObject = nil
	get = authReq(http.MethodGet, "/api/v1/buckets/heal-demo/objects/obj.bin", tok, nil)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, get)
	if rec.Code == http.StatusOK {
		t.Fatal("corrupt GET with read verify must fail")
	}
}

func findObjectFile(t *testing.T, dataDir, name string) string {
	t.Helper()
	var found string
	_ = filepath.Walk(dataDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if info.Name() == name {
			found = path
		}
		return nil
	})
	if found == "" {
		t.Fatalf("object file %s not found under %s", name, dataDir)
	}
	return found
}
