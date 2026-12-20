package erasure

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// PeerHandler serves shard files for drives owned by this node.
// Authentication is a shared peer token and/or a verified TLS client certificate.
func (b *Backend) PeerHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(peerPrefix+"/health", b.peerAuth(b.handlePeerHealth))
	mux.HandleFunc(peerPrefix+"/file", b.peerAuth(b.handlePeerFile))
	mux.HandleFunc(peerPrefix+"/list", b.peerAuth(b.handlePeerList))
	return mux
}

func (b *Backend) peerAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if b.peerToken != "" {
			if r.Header.Get(peerHeaderToken) != b.peerToken {
				if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
			}
		}
		next(w, r)
	}
}

func (b *Backend) localDrive(id, path string) (Drive, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, d := range b.pool.AllDrives() {
		if id != "" && d.ID == id {
			if b.transport.isLocal(d) {
				return d, true
			}
			return Drive{}, false
		}
		if path != "" && filepath.Clean(d.Path) == filepath.Clean(path) && b.transport.isLocal(d) {
			return d, true
		}
	}
	if path != "" {
		return Drive{ID: id, NodeID: b.nodeID, Path: path}, true
	}
	return Drive{}, false
}

func (b *Backend) handlePeerHealth(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
		return
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		http.Error(w, "drive unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (b *Backend) handlePeerFile(w http.ResponseWriter, r *http.Request) {
	driveID := r.URL.Query().Get("drive")
	path := r.URL.Query().Get("path")
	rel := r.URL.Query().Get("rel")
	if rel == "" || strings.Contains(rel, "..") {
		http.Error(w, "bad rel", http.StatusBadRequest)
		return
	}
	d, ok := b.localDrive(driveID, path)
	if !ok {
		http.Error(w, "drive not local", http.StatusNotFound)
		return
	}
	full := filepath.Join(d.Path, filepath.FromSlash(rel))
	switch r.Method {
	case http.MethodGet:
		data, err := os.ReadFile(full)
		if err != nil {
			if os.IsNotExist(err) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)
	case http.MethodPut:
		if b.readOnly {
			http.Error(w, "read-only", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := writeShard(full, body); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		if b.readOnly {
			http.Error(w, "read-only", http.StatusForbidden)
			return
		}
		_ = os.Remove(full)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}

func (b *Backend) handlePeerList(w http.ResponseWriter, r *http.Request) {
	driveID := r.URL.Query().Get("drive")
	path := r.URL.Query().Get("path")
	d, ok := b.localDrive(driveID, path)
	if !ok {
		http.Error(w, "drive not local", http.StatusNotFound)
		return
	}
	list, err := listLocalMeta(d.Path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte(strings.Join(list, "\n")))
}
