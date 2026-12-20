package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DirektorBani/datasafe/internal/api"
	"github.com/DirektorBani/datasafe/internal/tlsconfig"
)

func TestSecurityStatusIncludesTLS(t *testing.T) {
	s := testServer(t)
	tok := loginToken(t, s, "admin", "admin")
	req := authReq(http.MethodGet, "/api/v1/settings/security-status", tok, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var resp struct {
		TLS struct {
			Enabled     bool   `json:"enabled"`
			Mode        string `json:"mode"`
			NativeGoTLS bool   `json:"native_go_tls"`
		} `json:"tls"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.TLS.Enabled {
		t.Fatal("expected tls disabled without runtime status")
	}
	if resp.TLS.Mode != "off" {
		t.Fatalf("mode %s", resp.TLS.Mode)
	}
	if !resp.TLS.NativeGoTLS {
		t.Fatal("native_go_tls")
	}
}

func TestSecurityStatusTLSEnabledSnapshot(t *testing.T) {
	t.Setenv("STORAGE_AUTO_HOME_BUCKET", "false")
	dir := t.TempDir()
	s, err := api.NewServer(api.Config{
		DataDir:   dir,
		JWTSecret: "test",
		TLSStatus: func() tlsconfig.Status {
			return tlsconfig.Status{
				Enabled:     true,
				Mode:        "pem",
				MinVersion:  "1.2",
				ClientAuth:  "require-and-verify",
				HotReload:   true,
				NativeGoTLS: true,
				Subject:     "CN=s3.example.com",
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	cfg, err := s.Meta().GetSystemConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.InitialSetupCompleted = true
	cfg.AdminFirstLoginCompleted = true
	if err := s.Meta().PutSystemConfig(cfg); err != nil {
		t.Fatal(err)
	}
	tok := loginToken(t, s, "admin", "admin")
	req := authReq(http.MethodGet, "/api/v1/settings/security-status", tok, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		TLS struct {
			Enabled    bool   `json:"enabled"`
			Mode       string `json:"mode"`
			ClientAuth string `json:"client_auth"`
			HotReload  bool   `json:"hot_reload"`
		} `json:"tls"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.TLS.Enabled || resp.TLS.Mode != "pem" || !resp.TLS.HotReload {
		t.Fatalf("%+v", resp.TLS)
	}
	if resp.TLS.ClientAuth != "require-and-verify" {
		t.Fatalf("client auth %s", resp.TLS.ClientAuth)
	}
}
