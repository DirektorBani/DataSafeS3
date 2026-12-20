package tlsconfig

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/DirektorBani/datasafe/internal/cluster/pki"
	"github.com/fsnotify/fsnotify"
	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

// Status is a non-secret snapshot for the admin API and console.
type Status struct {
	Enabled       bool      `json:"enabled"`
	Mode          string    `json:"mode"`
	MinVersion    string    `json:"min_version"`
	ClientAuth    string    `json:"client_auth"`
	CertFile      string    `json:"cert_file,omitempty"`
	KeyFile       string    `json:"key_file,omitempty"`
	Subject       string    `json:"subject,omitempty"`
	DNSNames      []string  `json:"dns_names,omitempty"`
	NotAfter      time.Time `json:"not_after,omitempty"`
	HotReload     bool      `json:"hot_reload"`
	ACMEDirectory string    `json:"acme_directory,omitempty"`
	ConsoleAddr   string    `json:"console_addr,omitempty"`
	ConsoleTLS    bool      `json:"console_tls"`
	LastReload    time.Time `json:"last_reload,omitempty"`
	LastReloadOK  bool      `json:"last_reload_ok"`
	ReloadError   string    `json:"reload_error,omitempty"`
	NativeGoTLS   bool      `json:"native_go_tls"`
	GOSTProxyMode bool      `json:"gost_proxy_mode"`
}

// Manager terminates TLS for one or more HTTP servers and reloads certificates
// without closing the listener.
type Manager struct {
	cfg    Config
	logger *slog.Logger
	pki    *pki.Manager

	mu           sync.RWMutex
	cert         tls.Certificate
	leaf         *x509.Certificate
	clientCAs    *x509.CertPool
	clientAuth   tls.ClientAuthType
	lastReload   time.Time
	lastReloadOK bool
	reloadErr    string

	acmeMgr   *autocert.Manager
	httpACME  *httpServer
	watchOnce sync.Once
	stopWatch context.CancelFunc
}

type httpServer struct {
	close func()
}

// New builds a manager. Call Start before serving.
func New(cfg Config, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	return &Manager{cfg: cfg, logger: logger, lastReloadOK: true}
}

// Config returns a copy of the loaded configuration.
func (m *Manager) Config() Config {
	if m == nil {
		return Config{Mode: ModeOff}
	}
	return m.cfg
}

// Enabled reports whether native TLS is active.
func (m *Manager) Enabled() bool {
	return m != nil && m.cfg.Enabled
}

// Start loads certificates, optionally issues from the internal CA, and starts
// file watching plus ACME HTTP-01 when configured.
func (m *Manager) Start(ctx context.Context) error {
	if m == nil || !m.cfg.Enabled {
		return nil
	}
	auth, err := clientAuthType(m.cfg.ClientAuth)
	if err != nil {
		return err
	}
	m.clientAuth = auth
	if m.cfg.InternalCADir != "" {
		m.pki = pki.NewManager(m.cfg.InternalCADir)
	}
	switch m.cfg.Mode {
	case ModeInternalCA, ModeSelfSigned:
		if err := m.ensureIssuedCert(); err != nil {
			return err
		}
	case ModeACME:
		if err := m.startACME(ctx); err != nil {
			return err
		}
	}
	if m.cfg.Mode != ModeACME {
		if err := m.Reload(); err != nil {
			return err
		}
	} else if m.cfg.ClientCAFile != "" || m.cfg.Mode == ModeInternalCA {
		if err := m.reloadClientCA(); err != nil {
			return err
		}
	}
	if m.cfg.ClientCAFile != "" {
		if err := m.reloadClientCA(); err != nil {
			return err
		}
	} else if (m.cfg.Mode == ModeInternalCA || m.cfg.Mode == ModeSelfSigned) && m.pki != nil &&
		(m.cfg.ClientAuth == ClientAuthVerifyIfGiven || m.cfg.ClientAuth == ClientAuthRequireAndVerify) {
		if err := m.reloadClientCA(); err != nil {
			return err
		}
	}
	watchCtx, cancel := context.WithCancel(ctx)
	m.stopWatch = cancel
	if m.cfg.Watch {
		go m.watchLoop(watchCtx)
	}
	if m.cfg.Mode == ModeInternalCA || m.cfg.Mode == ModeSelfSigned {
		go m.rotateLoop(watchCtx)
	}
	return nil
}

// Close stops watchers and the ACME HTTP-01 listener.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	if m.stopWatch != nil {
		m.stopWatch()
	}
	if m.httpACME != nil && m.httpACME.close != nil {
		m.httpACME.close()
	}
}

// Reload re-reads certificate, key, and client CA files. The listener stays open.
func (m *Manager) Reload() error {
	if m == nil || !m.cfg.Enabled {
		return nil
	}
	if m.cfg.Mode == ModeACME {
		if err := m.reloadClientCA(); err != nil {
			m.setReloadErr(err)
			return err
		}
		m.mu.Lock()
		m.lastReload = time.Now().UTC()
		m.lastReloadOK = true
		m.reloadErr = ""
		m.mu.Unlock()
		return nil
	}
	certFile, keyFile := m.certPaths()
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		m.setReloadErr(err)
		return fmt.Errorf("load TLS cert: %w", err)
	}
	var leaf *x509.Certificate
	if len(pair.Certificate) > 0 {
		leaf, err = x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			m.setReloadErr(err)
			return err
		}
		pair.Leaf = leaf
	}
	if err := m.reloadClientCA(); err != nil {
		m.setReloadErr(err)
		return err
	}
	m.mu.Lock()
	m.cert = pair
	m.leaf = leaf
	m.lastReload = time.Now().UTC()
	m.lastReloadOK = true
	m.reloadErr = ""
	m.mu.Unlock()
	m.logger.Info("tls certificate loaded",
		"mode", m.cfg.Mode,
		"cert", certFile,
		"subject", leafSubject(leaf),
		"not_after", leafNotAfter(leaf),
	)
	return nil
}

func (m *Manager) setReloadErr(err error) {
	m.mu.Lock()
	m.lastReload = time.Now().UTC()
	m.lastReloadOK = false
	if err != nil {
		m.reloadErr = err.Error()
	}
	m.mu.Unlock()
	if err != nil {
		m.logger.Error("tls reload failed; keeping previous certificate", "err", err)
	}
}

func (m *Manager) certPaths() (string, string) {
	if m.cfg.CertFile != "" && m.cfg.KeyFile != "" {
		return m.cfg.CertFile, m.cfg.KeyFile
	}
	return pki.DefaultServerCertPaths(m.cfg.CertDir)
}

func (m *Manager) reloadClientCA() error {
	needPool := m.clientAuth == tls.VerifyClientCertIfGiven || m.clientAuth == tls.RequireAndVerifyClientCert
	if !needPool {
		m.mu.Lock()
		m.clientCAs = nil
		m.mu.Unlock()
		return nil
	}
	pool := x509.NewCertPool()
	loaded := false
	if m.cfg.ClientCAFile != "" {
		pemBytes, err := os.ReadFile(m.cfg.ClientCAFile)
		if err != nil {
			return fmt.Errorf("client CA: %w", err)
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return fmt.Errorf("client CA: no certificates in %s", m.cfg.ClientCAFile)
		}
		loaded = true
	}
	if !loaded && m.pki != nil {
		caPEM, err := m.pki.CACertPEM()
		if err != nil {
			return err
		}
		if !pool.AppendCertsFromPEM(caPEM) {
			return fmt.Errorf("internal CA: invalid PEM")
		}
		loaded = true
	}
	if !loaded {
		return fmt.Errorf("client CA pool is empty")
	}
	m.mu.Lock()
	m.clientCAs = pool
	m.mu.Unlock()
	return nil
}

// TLSConfig returns a server config whose GetCertificate/GetConfigForClient
// always read the latest material.
func (m *Manager) TLSConfig() *tls.Config {
	if m == nil || !m.cfg.Enabled {
		return nil
	}
	cfg := m.baseConfig()
	cfg.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return m.baseConfig(), nil
	}
	return cfg
}

func (m *Manager) baseConfig() *tls.Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg := &tls.Config{
		MinVersion:               m.cfg.MinVersion,
		CipherSuites:             ModernCipherSuites(),
		PreferServerCipherSuites: true,
		ClientAuth:               m.clientAuth,
		ClientCAs:                m.clientCAs,
		NextProtos:               []string{"h2", "http/1.1"},
	}
	if m.acmeMgr != nil {
		acmeCfg := m.acmeMgr.TLSConfig()
		cfg.GetCertificate = acmeCfg.GetCertificate
		cfg.NextProtos = append([]string{acme.ALPNProto}, cfg.NextProtos...)
	} else {
		cert := m.cert
		cfg.Certificates = []tls.Certificate{cert}
		cfg.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			m.mu.RLock()
			defer m.mu.RUnlock()
			c := m.cert
			return &c, nil
		}
	}
	return cfg
}

// GetCertificate implements tls.Config.GetCertificate for tests.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	return m.baseConfig().GetCertificate(hello)
}

// Status returns a non-secret snapshot.
func (m *Manager) Status() Status {
	if m == nil || !m.cfg.Enabled {
		st := Status{Enabled: false, Mode: ModeOff, NativeGoTLS: true, HotReload: false}
		if m != nil {
			st.ConsoleAddr = m.cfg.ConsoleAddr
			st.ConsoleTLS = false
		}
		return st
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	st := Status{
		Enabled:       true,
		Mode:          m.cfg.Mode,
		MinVersion:    minVersionString(m.cfg.MinVersion),
		ClientAuth:    m.cfg.ClientAuth,
		HotReload:     true,
		ConsoleAddr:   m.cfg.ConsoleAddr,
		ConsoleTLS:    m.cfg.ConsoleTLS && m.cfg.ConsoleAddr != "",
		LastReload:    m.lastReload,
		LastReloadOK:  m.lastReloadOK,
		ReloadError:   m.reloadErr,
		NativeGoTLS:   true,
		GOSTProxyMode: false,
	}
	certFile, keyFile := m.certPaths()
	if m.cfg.Mode != ModeACME {
		st.CertFile = certFile
		st.KeyFile = keyFile
	} else {
		st.ACMEDirectory = m.cfg.ACMEDirectoryURL
		st.DNSNames = append([]string{}, m.acmeDomains()...)
	}
	if m.leaf != nil {
		st.Subject = m.leaf.Subject.String()
		st.DNSNames = append([]string{}, m.leaf.DNSNames...)
		st.NotAfter = m.leaf.NotAfter
	}
	return st
}

func (m *Manager) acmeDomains() []string {
	if len(m.cfg.ACMEDomains) > 0 {
		return m.cfg.ACMEDomains
	}
	return m.cfg.Hosts
}

func minVersionString(v uint16) string {
	if v == tls.VersionTLS13 {
		return "1.3"
	}
	return "1.2"
}

func leafSubject(c *x509.Certificate) string {
	if c == nil {
		return ""
	}
	return c.Subject.String()
}

func leafNotAfter(c *x509.Certificate) time.Time {
	if c == nil {
		return time.Time{}
	}
	return c.NotAfter
}

func (m *Manager) watchLoop(ctx context.Context) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		m.logger.Error("tls fsnotify", "err", err)
		m.pollLoop(ctx)
		return
	}
	defer watcher.Close()
	for _, p := range m.watchPaths() {
		_ = os.MkdirAll(p, 0o700)
		if err := watcher.Add(p); err != nil {
			m.logger.Info("tls watch skip", "path", p, "err", err)
		}
	}
	debounce := time.NewTimer(time.Hour)
	debounce.Stop()
	poll := time.NewTicker(30 * time.Second)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-watcher.Events:
			if !ok {
				return
			}
			if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) != 0 {
				debounce.Reset(250 * time.Millisecond)
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			m.logger.Error("tls watch", "err", err)
		case <-debounce.C:
			if err := m.Reload(); err != nil {
				m.logger.Error("tls watch reload", "err", err)
			}
		case <-poll.C:
			_ = m.Reload()
		}
	}
}

func (m *Manager) pollLoop(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = m.Reload()
		}
	}
}

func (m *Manager) watchPaths() []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		dir := p
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			dir = filepath.Dir(p)
		} else if filepath.Ext(p) != "" {
			dir = filepath.Dir(p)
		}
		if _, ok := seen[dir]; ok {
			return
		}
		seen[dir] = struct{}{}
		out = append(out, dir)
	}
	cert, key := m.certPaths()
	add(cert)
	add(key)
	add(m.cfg.ClientCAFile)
	add(m.cfg.CertDir)
	return out
}
