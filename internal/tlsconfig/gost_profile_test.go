package tlsconfig

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGOSTProfileConfigs(t *testing.T) {
	root := repoRoot(t)
	files := []string{
		filepath.Join(root, "deploy/gost-tls/nginx/nginx-gost.conf"),
		filepath.Join(root, "deploy/gost-tls/stunnel/stunnel-gost.conf"),
		filepath.Join(root, "deploy/gost-tls/openssl-gost.cnf.example"),
		filepath.Join(root, "deploy/gost-tls/docker-compose.gost-tls.yml"),
		filepath.Join(root, "deploy/gost-tls/helm/values-gost-tls.yaml"),
	}
	needCipher := []string{
		"GOST2012-GOST8912-GOST8912",
		"TLS_GOSTR341112_256_WITH_KUZNYECHIK_CTR_OMAC",
	}
	needEngine := []string{"cryptopro", "lissi", "gost"}
	for _, path := range files {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		text := string(body)
		lower := strings.ToLower(text)
		if strings.Contains(path, "nginx") || strings.Contains(path, "stunnel") || strings.Contains(path, "values-gost") {
			for _, c := range needCipher {
				if !strings.Contains(text, c) {
					t.Errorf("%s missing cipher %s", path, c)
				}
			}
		}
		if strings.Contains(path, "nginx") || strings.Contains(path, "stunnel") || strings.Contains(path, "openssl") || strings.Contains(path, "values-gost") {
			for _, e := range needEngine {
				if !strings.Contains(lower, e) {
					t.Errorf("%s missing engine plug-in %s", path, e)
				}
			}
		}
		for _, banned := range []string{"certified by fsb", "фсб сертифиц", "certificate of conformity issued"} {
			if strings.Contains(lower, banned) {
				t.Errorf("%s claims certification: %s", path, banned)
			}
		}
	}
	nginx, _ := os.ReadFile(filepath.Join(root, "deploy/gost-tls/nginx/nginx-gost.conf"))
	if !strings.Contains(string(nginx), "proxy_pass http://datasafe_s3") {
		t.Fatal("nginx profile must proxy to storage-server over HTTP on the private network")
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}
