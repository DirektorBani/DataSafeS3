package tlsconfig

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

func (m *Manager) startACME(ctx context.Context) error {
	domains := m.acmeDomains()
	if len(domains) == 0 {
		return fmt.Errorf("ACME requires STORAGE_TLS_ACME_DOMAINS")
	}
	if err := os.MkdirAll(m.cfg.ACMECacheDir, 0o700); err != nil {
		return err
	}
	mgr := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(m.cfg.ACMECacheDir),
		HostPolicy: autocert.HostWhitelist(domains...),
		Email:      m.cfg.ACMEEmail,
	}
	dir := strings.TrimSpace(m.cfg.ACMEDirectoryURL)
	if dir != "" && dir != LetsEncryptDirectoryURL {
		mgr.Client = &acme.Client{DirectoryURL: dir}
	}
	m.acmeMgr = mgr
	if m.cfg.ACMEHTTPAddr != "" && m.cfg.ACMEHTTPAddr != "off" {
		srv := &http.Server{
			Addr:              m.cfg.ACMEHTTPAddr,
			Handler:           mgr.HTTPHandler(nil),
			ReadHeaderTimeout: 5 * time.Second,
		}
		m.httpACME = &httpServer{close: func() {
			shCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = srv.Shutdown(shCtx)
		}}
		go func() {
			m.logger.Info("tls acme http-01 listener", "addr", m.cfg.ACMEHTTPAddr, "directory", dir)
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				m.logger.Error("tls acme http-01", "err", err)
			}
		}()
	}
	go func() {
		<-ctx.Done()
		m.Close()
	}()
	m.logger.Info("tls acme enabled", "domains", strings.Join(domains, ","), "directory", dir)
	return nil
}

// ACMEHTTPHandler returns the HTTP-01 challenge handler when ACME is active.
func (m *Manager) ACMEHTTPHandler() http.Handler {
	if m == nil || m.acmeMgr == nil {
		return nil
	}
	return m.acmeMgr.HTTPHandler(nil)
}
