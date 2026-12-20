package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestErasurePeerRoutesStayOnInternalListener(t *testing.T) {
	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "d0"),
		filepath.Join(dir, "d1"),
		filepath.Join(dir, "d2"),
	}
	t.Setenv("STORAGE_AUTO_HOME_BUCKET", "false")
	t.Setenv("STORAGE_OBJECT_BACKEND", "erasure")
	t.Setenv("STORAGE_ERASURE_LAYOUT", "2+1")
	t.Setenv("STORAGE_ERASURE_DATA_PATHS", strings.Join(paths, ","))
	t.Setenv("STORAGE_ERASURE_PEER_TOKEN", "peer-token")
	t.Setenv("STORAGE_ERASURE_PEERS", "n1=http://127.0.0.1:9002")
	t.Setenv("STORAGE_HA_ENABLED", "")
	t.Setenv("STORAGE_INTERNAL_ADDR", "")

	if got := InternalAddr(); got != DefaultInternalAddr {
		t.Fatalf("erasure peers enable internal listener: want %q, got %q", DefaultInternalAddr, got)
	}

	s, err := NewServer(Config{
		DataDir: dir, AdminUser: "admin", AdminPassword: "admin",
		JWTSecret: "erasure-secret", AccessKey: "datasafe", SecretKey: "datasafesecret",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	req := httptest.NewRequest(http.MethodGet, "/internal/erasure/v1/health", nil)
	req.Header.Set("X-DataSafe-Erasure-Token", "peer-token")

	pub := httptest.NewRecorder()
	s.Handler().ServeHTTP(pub, req)
	if pub.Code == http.StatusOK {
		t.Fatalf("public listener served erasure peer route: %d %s", pub.Code, pub.Body.String())
	}

	internal := httptest.NewRecorder()
	s.InternalHandler().ServeHTTP(internal, req)
	if internal.Code != http.StatusOK {
		t.Fatalf("internal listener %d %s", internal.Code, internal.Body.String())
	}
}
