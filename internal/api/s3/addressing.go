package s3

import (
	"net"
	"net/http"
	"os"
	"strings"
)

// DomainsFromEnv reads STORAGE_S3_DOMAIN (comma-separated). STORAGE_DOMAIN is
// accepted as an alias. Empty means path-style only, plus the implicit
// ".localhost" suffix used by local virtual-hosted tests.
func DomainsFromEnv() []string {
	raw := strings.TrimSpace(os.Getenv("STORAGE_S3_DOMAIN"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("STORAGE_DOMAIN"))
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		p = strings.TrimPrefix(p, ".")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func hostWithoutPort(host string) string {
	host = strings.TrimSpace(host)
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		return strings.ToLower(h)
	}
	return strings.ToLower(host)
}

func addressingDomains(configured []string) []string {
	seen := map[string]struct{}{"localhost": {}}
	out := []string{"localhost"}
	for _, d := range configured {
		d = strings.ToLower(strings.TrimSpace(d))
		d = strings.TrimPrefix(d, ".")
		if d == "" {
			continue
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	// Longest suffix first so "s3.example.com" wins over "example.com".
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if len(out[j]) > len(out[i]) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// SplitVirtualHost returns the bucket encoded in Host when it matches a
// configured base domain (or ".localhost"). Path-style requests return "".
func SplitVirtualHost(host string, domains []string) (bucket string, virtual bool) {
	h := hostWithoutPort(host)
	if h == "" {
		return "", false
	}
	for _, domain := range addressingDomains(domains) {
		if h == domain {
			return "", false
		}
		suffix := "." + domain
		if strings.HasSuffix(h, suffix) {
			b := strings.TrimSuffix(h, suffix)
			if b == "" || strings.Contains(b, "..") {
				return "", false
			}
			return b, true
		}
	}
	return "", false
}

// ResolveRequest maps path-style and virtual-hosted requests onto bucket/key.
// The URL path is left unchanged so SigV4 still hashes the original canonical URI.
func ResolveRequest(r *http.Request, domains []string) (bucket, key string, virtual bool) {
	host := r.Host
	if host == "" {
		host = r.URL.Host
	}
	if b, ok := SplitVirtualHost(host, domains); ok {
		path := strings.TrimPrefix(r.URL.Path, "/")
		return b, path, true
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		return "", "", false
	}
	parts := strings.SplitN(path, "/", 2)
	bucket = parts[0]
	if len(parts) == 2 {
		key = parts[1]
	}
	return bucket, key, false
}

// VirtualHostedObjectRead reports whether this GET/HEAD is an object fetch
// under virtual-hosted addressing (path is /key, not /bucket/key).
func VirtualHostedObjectRead(r *http.Request, domains []string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	_, key, virtual := ResolveRequest(r, domains)
	return virtual && key != ""
}
