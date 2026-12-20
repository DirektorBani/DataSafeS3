package erasure

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	peerDialTimeout           = 1 * time.Second
	peerTLSHandshakeTimeout   = 2 * time.Second
	peerResponseHeaderTimeout = 2 * time.Second
	peerRequestTimeout        = 15 * time.Second
	peerFailureTTL            = 2 * time.Second
)

const (
	peerHeaderToken = "X-DataSafe-Erasure-Token"
	peerPrefix      = "/internal/erasure/v1"
)

// Transport reads and writes shard files on local or remote drives.
type Transport interface {
	Put(ctx context.Context, d Drive, rel string, data []byte) error
	Get(ctx context.Context, d Drive, rel string) ([]byte, error)
	Delete(ctx context.Context, d Drive, rel string) error
	ListMeta(ctx context.Context, d Drive) ([]string, error)
	Ping(ctx context.Context, d Drive) error
	Ensure(ctx context.Context, d Drive) error
}

type hybridTransport struct {
	localNode string
	token     string
	client    *http.Client
	offline   map[string]bool
	failUntil map[string]time.Time
	mu        sync.RWMutex
}

func newHybridTransport(localNode, token string, tlsCfg *tls.Config) *hybridTransport {
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   peerDialTimeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:       tlsCfg,
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   peerTLSHandshakeTimeout,
		ResponseHeaderTimeout: peerResponseHeaderTimeout,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &hybridTransport{
		localNode: localNode,
		token:     token,
		client: &http.Client{
			Timeout:   peerRequestTimeout,
			Transport: tr,
		},
		offline:   map[string]bool{},
		failUntil: map[string]time.Time{},
	}
}

func (t *hybridTransport) setOffline(driveID string, offline bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if offline {
		t.offline[driveID] = true
		return
	}
	delete(t.offline, driveID)
	delete(t.failUntil, driveID)
}

func (t *hybridTransport) clearFailures() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failUntil = map[string]time.Time{}
}

func cacheablePeerFailure(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, os.ErrNotExist) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "i/o timeout") ||
		strings.Contains(msg, "Client.Timeout") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "network is unreachable")
}

func (t *hybridTransport) noteResult(d Drive, err error) {
	if err == nil {
		t.mu.Lock()
		delete(t.failUntil, d.ID)
		delete(t.failUntil, d.NodeID)
		t.mu.Unlock()
		return
	}
	if !cacheablePeerFailure(err) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	until := time.Now().Add(peerFailureTTL)
	if d.ID != "" {
		t.failUntil[d.ID] = until
	}
	if d.NodeID != "" {
		t.failUntil[d.NodeID] = until
	}
}

func (t *hybridTransport) isOffline(d Drive) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.offline[d.ID] || t.offline[d.NodeID] {
		return true
	}
	now := time.Now()
	if until, ok := t.failUntil[d.ID]; ok && now.Before(until) {
		return true
	}
	if until, ok := t.failUntil[d.NodeID]; ok && now.Before(until) {
		return true
	}
	return false
}

func (t *hybridTransport) isLocal(d Drive) bool {
	if t.localNode == "" || d.NodeID == "" || d.NodeID == "local" {
		return d.Endpoint == ""
	}
	return d.NodeID == t.localNode
}

func (t *hybridTransport) Put(ctx context.Context, d Drive, rel string, data []byte) error {
	if t.isOffline(d) {
		return fmt.Errorf("erasure: drive %s offline", d.ID)
	}
	if t.isLocal(d) {
		return writeShard(filepath.Join(d.Path, filepath.FromSlash(rel)), data)
	}
	return t.remote(ctx, http.MethodPut, d, rel, data)
}

func (t *hybridTransport) Get(ctx context.Context, d Drive, rel string) ([]byte, error) {
	if t.isOffline(d) {
		return nil, fmt.Errorf("erasure: drive %s offline", d.ID)
	}
	if t.isLocal(d) {
		return os.ReadFile(filepath.Join(d.Path, filepath.FromSlash(rel)))
	}
	return t.remoteGet(ctx, d, rel)
}

func (t *hybridTransport) Delete(ctx context.Context, d Drive, rel string) error {
	if t.isOffline(d) {
		return fmt.Errorf("erasure: drive %s offline", d.ID)
	}
	if t.isLocal(d) {
		err := os.Remove(filepath.Join(d.Path, filepath.FromSlash(rel)))
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return t.remote(ctx, http.MethodDelete, d, rel, nil)
}

func (t *hybridTransport) ListMeta(ctx context.Context, d Drive) ([]string, error) {
	if t.isOffline(d) {
		return nil, fmt.Errorf("erasure: drive %s offline", d.ID)
	}
	if t.isLocal(d) {
		return listLocalMeta(d.Path)
	}
	return t.remoteList(ctx, d)
}

func (t *hybridTransport) Ping(ctx context.Context, d Drive) error {
	if t.isOffline(d) {
		return fmt.Errorf("erasure: drive %s offline", d.ID)
	}
	if t.isLocal(d) {
		st, err := os.Stat(d.Path)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return fmt.Errorf("erasure: drive %s is not a directory", d.ID)
		}
		return nil
	}
	u := strings.TrimRight(d.Endpoint, "/") + peerPrefix + "/health?drive=" + url.QueryEscape(d.ID) + "&path=" + url.QueryEscape(d.Path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	t.auth(req)
	resp, err := t.client.Do(req)
	if err != nil {
		t.noteResult(d, err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("erasure: ping %s: HTTP %d", d.ID, resp.StatusCode)
		t.noteResult(d, err)
		return err
	}
	t.noteResult(d, nil)
	return nil
}

func (t *hybridTransport) Ensure(ctx context.Context, d Drive) error {
	if t.isLocal(d) {
		return os.MkdirAll(d.Path, 0o755)
	}
	return t.Ping(ctx, d)
}

func (t *hybridTransport) auth(req *http.Request) {
	if t.token != "" {
		req.Header.Set(peerHeaderToken, t.token)
	}
}

func (t *hybridTransport) remote(ctx context.Context, method string, d Drive, rel string, data []byte) error {
	u := t.objectURL(d, rel)
	var body io.Reader
	if data != nil {
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	t.auth(req)
	if data != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := t.client.Do(req)
	if err != nil {
		t.noteResult(d, err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		err := fmt.Errorf("erasure: %s %s: HTTP %d %s", method, d.ID, resp.StatusCode, bytes.TrimSpace(b))
		t.noteResult(d, err)
		return err
	}
	t.noteResult(d, nil)
	return nil
}

func (t *hybridTransport) remoteGet(ctx context.Context, d Drive, rel string) ([]byte, error) {
	u := t.objectURL(d, rel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	t.auth(req)
	resp, err := t.client.Do(req)
	if err != nil {
		t.noteResult(d, err)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		t.noteResult(d, nil)
		return nil, os.ErrNotExist
	}
	if resp.StatusCode >= 300 {
		err := fmt.Errorf("erasure: GET %s: HTTP %d", d.ID, resp.StatusCode)
		t.noteResult(d, err)
		return nil, err
	}
	data, err := io.ReadAll(resp.Body)
	t.noteResult(d, err)
	return data, err
}

func (t *hybridTransport) remoteList(ctx context.Context, d Drive) ([]string, error) {
	u := strings.TrimRight(d.Endpoint, "/") + peerPrefix + "/list?drive=" + url.QueryEscape(d.ID) + "&path=" + url.QueryEscape(d.Path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	t.auth(req)
	resp, err := t.client.Do(req)
	if err != nil {
		t.noteResult(d, err)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		err := fmt.Errorf("erasure: list %s: HTTP %d", d.ID, resp.StatusCode)
		t.noteResult(d, err)
		return nil, err
	}
	t.noteResult(d, nil)
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out, nil
}

func (t *hybridTransport) objectURL(d Drive, rel string) string {
	q := url.Values{}
	q.Set("drive", d.ID)
	q.Set("path", d.Path)
	q.Set("rel", rel)
	return strings.TrimRight(d.Endpoint, "/") + peerPrefix + "/file?" + q.Encode()
}

func listLocalMeta(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "meta.json" {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil || rel == "." {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	return out, err
}

// LoadTLSConfig builds an optional mTLS client config for peer shard transport.
func LoadTLSConfig(certFile, keyFile, caFile string) (*tls.Config, error) {
	if certFile == "" && caFile == "" {
		return nil, nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if certFile != "" && keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, err
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("erasure: invalid CA PEM")
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}
