package tlsconfig

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ConsoleHandler serves the admin API and optional static console files.
// /api, /healthz, and /metrics go to api. Other paths are static files from dir
// with an index.html fallback for the SPA. /metrics is served only when the
// caller hits this listener; production proxies should still keep it private.
func ConsoleHandler(api http.Handler, dir string) http.Handler {
	dir = strings.TrimSpace(dir)
	fileServer := http.Handler(nil)
	if dir != "" {
		fileServer = http.FileServer(http.Dir(dir))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/healthz" || p == "/metrics" || strings.HasPrefix(p, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		if fileServer == nil {
			api.ServeHTTP(w, r)
			return
		}
		clean := path.Clean("/" + p)
		full := filepath.Join(dir, filepath.FromSlash(clean))
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}
