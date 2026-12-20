package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DirektorBani/datasafe/internal/api/s3"
	"github.com/DirektorBani/datasafe/internal/audit"
	"github.com/DirektorBani/datasafe/internal/auth"
	"github.com/DirektorBani/datasafe/internal/buildinfo"
	"github.com/DirektorBani/datasafe/internal/cluster/pki"
	"github.com/DirektorBani/datasafe/internal/events"
	"github.com/DirektorBani/datasafe/internal/ha"
	"github.com/DirektorBani/datasafe/internal/integrity"
	"github.com/DirektorBani/datasafe/internal/inventory"
	"github.com/DirektorBani/datasafe/internal/kms"
	"github.com/DirektorBani/datasafe/internal/metadata"
	_ "github.com/DirektorBani/datasafe/internal/metadata/postgres"
	pgmeta "github.com/DirektorBani/datasafe/internal/metadata/postgres"
	"github.com/DirektorBani/datasafe/internal/observability"
	"github.com/DirektorBani/datasafe/internal/openapi"
	"github.com/DirektorBani/datasafe/internal/policy"
	"github.com/DirektorBani/datasafe/internal/security/fieldenc"
	"github.com/DirektorBani/datasafe/internal/siem"
	"github.com/DirektorBani/datasafe/internal/storage"
	"github.com/DirektorBani/datasafe/internal/storage/erasure"
	"github.com/DirektorBani/datasafe/internal/tlsconfig"
)

type Config struct {
	DataDir         string
	Region          string
	AccessKey       string
	SecretKey       string
	AdminUser       string
	AdminPassword   string
	JWTSecret       string
	Metadata        metadata.Config
	SSEMasterKey    string
	ReadOnly        bool
	FieldEncryption *fieldenc.Service
	// NodeID overrides STORAGE_NODE_ID for this process. Empty keeps the environment value.
	NodeID string
	// TLSStatus returns the native TLS snapshot for GET /settings/security-status.
	TLSStatus func() tlsconfig.Status
}

type Server struct {
	cfg                   Config
	meta                  metadata.MetadataStore
	backend               storage.ObjectBackend
	svc                   *s3.Service
	s3                    *s3.Handler
	jwt                   *auth.JWTManager
	oidcSessions          *auth.OIDCSessionStore
	oidcExchange          *auth.OIDCExchangeStore
	loginRateLimit        *ipRateLimiter
	webauthnSessions      *webauthnSessionStore
	mux                   *http.ServeMux
	cluster               *clusterMonitor
	clusterPKI_           *pki.Manager
	trustedClusterW       *trustedClusterWorker
	eventDisp             *events.Dispatcher
	eventCfg              events.Config
	haLeader              *ha.Leader
	invJobs               *inventory.JobStore
	activityRetentionDays int
	auditSigner           *audit.Signer
	siemSink              *siem.Sink
	auditMu               sync.Mutex
	lastCheckpointSeq     int64
	gatewaySyncMu         sync.Mutex
	gatewaySyncing        map[string]struct{}
	vaultStop             chan struct{}
	vaultOnce             sync.Once
	vaultStopOnce         sync.Once
	vaultMu               sync.Mutex
	vaultFP               string
	vaultProbeSeq         uint64
	// bgMu keeps idle background polls from opening a second Postgres session.
	// A second session faults enough executable pages to exceed the single-node
	// RSS budget. Request handlers do not take this lock.
	bgMu             sync.Mutex
	replicaNonceOnce sync.Once
	replicaSeen      *replicaNonces
	scrubber         *integrity.Scrubber
	scrubCfg         integrity.Config
}

// withBackgroundDB runs one idle poll at a time so a quiet Postgres node keeps
// a single connection.
func (s *Server) withBackgroundDB(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	fn()
}

var corsAllowedOrigins []string

func NewServer(cfg Config) (*Server, error) {
	if cfg.DataDir == "" {
		cfg.DataDir = "./data"
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.AccessKey == "" {
		cfg.AccessKey = "datasafe"
	}
	if cfg.SecretKey == "" {
		cfg.SecretKey = "datasafesecret"
	}
	if cfg.AdminUser == "" {
		cfg.AdminUser = "admin"
	}
	if cfg.AdminPassword == "" {
		cfg.AdminPassword = "admin"
	}
	if !cfg.ReadOnly {
		cfg.ReadOnly = readOnlyFromEnv()
	}
	if !cfg.ReadOnly {
		if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
			return nil, err
		}
	}
	metaCfg := cfg.Metadata
	if metaCfg.DataDir == "" {
		metaCfg.DataDir = cfg.DataDir
	}
	if metaCfg.Backend == "" {
		metaCfg = metadata.ConfigFromEnv(cfg.DataDir)
	}
	if cfg.FieldEncryption != nil {
		metaCfg.FieldEncryption = cfg.FieldEncryption
	}
	meta, err := metadata.Open(metaCfg)
	if err != nil {
		return nil, err
	}
	sealWith := strings.TrimSpace(cfg.SSEMasterKey)
	if sealWith == "" {
		sealWith = cfg.JWTSecret
	}
	metadata.SetKMSSealMaterial(meta, sealWith)
	if cfg.FieldEncryption != nil {
		if err := metadata.BootstrapFieldEncryption(context.Background(), cfg.FieldEncryption, meta); err != nil {
			meta.Close()
			return nil, err
		}
	}
	obCfg := storage.ObjectBackendFromEnv(cfg.DataDir, cfg.ReadOnly)
	backend, err := openObjectBackend(obCfg)
	if err != nil {
		meta.Close()
		return nil, err
	}
	lookup := func(accessKey string) (auth.Credentials, bool) {
		if accessKey == cfg.AccessKey {
			return auth.Credentials{AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey}, true
		}
		rec, err := meta.GetAccessKey(accessKey)
		if err != nil {
			return auth.Credentials{}, false
		}
		if rec.ExpiresAt != nil && time.Now().UTC().After(*rec.ExpiresAt) {
			return auth.Credentials{}, false
		}
		if rec.OwnerID != "" || rec.Owner != "" {
			var user metadata.UserRecord
			var uerr error
			if rec.OwnerID != "" {
				user, uerr = meta.GetUser(rec.OwnerID)
			} else {
				user, uerr = meta.GetUserByUsername(rec.Owner)
			}
			if uerr != nil || user.Status != metadata.StatusActive {
				return auth.Credentials{}, false
			}
		}
		return auth.Credentials{
			AccessKey:    rec.AccessKey,
			SecretKey:    rec.SecretKey,
			SessionToken: rec.SessionToken,
		}, true
	}
	signer := auth.NewSigner(cfg.Region, lookup)
	signer.RootAccessKey = cfg.AccessKey
	_ = meta.PutAccessKey(metadata.AccessKeyRecord{
		AccessKey: cfg.AccessKey,
		SecretKey: cfg.SecretKey,
		Label:     "bootstrap",
		CreatedAt: time.Now().UTC(),
	})
	cfg.SSEMasterKey = strings.TrimSpace(cfg.SSEMasterKey)
	if err := s3.EnsureLocalKEK(meta, cfg.SSEMasterKey); err != nil {
		meta.Close()
		return nil, err
	}
	var localKMS *kms.Local
	if cfg.SSEMasterKey != "" {
		localKMS, err = kms.NewLocal(cfg.SSEMasterKey)
		if err != nil {
			meta.Close()
			return nil, err
		}
	}
	svc := s3.NewService(backend, meta, signer, cfg.Region, cfg.AccessKey)
	svc.LifecycleDryRun = envTruthy("STORAGE_LIFECYCLE_DRY_RUN")
	svc.FederationPeers = func() ([]metadata.FederationCluster, error) {
		return meta.ListFederationClusters()
	}
	svc.SetLocalKMS(localKMS)
	scrubCfg := integrity.ConfigFromEnv()
	svc.ReadVerify = scrubCfg.ReadVerify
	svc.AutoHeal = scrubCfg.AutoHeal
	s3h := s3.NewHandler(svc)
	s := &Server{
		cfg:                   cfg,
		meta:                  meta,
		backend:               backend,
		svc:                   svc,
		s3:                    s3h,
		jwt:                   auth.NewJWTManager(cfg.JWTSecret, 24*time.Hour),
		oidcSessions:          auth.NewOIDCSessionStore(),
		oidcExchange:          auth.NewOIDCExchangeStore(60 * time.Second),
		loginRateLimit:        newLoginRateLimiter(),
		webauthnSessions:      newWebAuthnSessionStore(),
		mux:                   http.NewServeMux(),
		invJobs:               inventory.NewJobStore(),
		activityRetentionDays: activityRetentionDaysFromEnv(),
		scrubCfg:              scrubCfg,
	}
	// S3 SigV4 path: retention/legal-hold delete blocks must appear in Activity (Admin path already logs).
	s3h.OnActivity = func(user, ip, action, resourceType, resourceName string) {
		s.logActivityAs(user, ip, action, resourceType, resourceName)
	}
	s3h.OnPresignDecrypt = s.notePresignDecrypt
	s3h.OnPublicRead = s.notePublicRead
	s3h.OnPresignBlocked = s.notePresignBlocked
	initCORSFromEnv()
	if err := s.seedAdminUser(); err != nil {
		meta.Close()
		return nil, err
	}
	if err := meta.EnsureDefaultTenant(); err != nil {
		meta.Close()
		return nil, err
	}
	sysCfg, _ := meta.GetSystemConfig()
	sysCfg = s.mergeEnvConfig(sysCfg)
	sysCfg = s.ensureSetupFlagsForExistingInstall(sysCfg)
	_ = meta.PutSystemConfig(sysCfg)
	observability.SetHostDataDir(cfg.DataDir)
	observability.GlobalSinkManager().Reconfigure(sysCfg.Logging)
	if signer, err := audit.LoadOrCreateSigner(cfg.DataDir); err != nil {
		meta.Close()
		return nil, err
	} else {
		s.auditSigner = signer
	}
	observability.SetStorageStats(s.storageStats)
	observability.SetExtendedStats(s.extendedStats)
	s.svc.HealCorruptObject = s.healCorruptObject
	s.scrubber = integrity.NewScrubber(s.meta, s.backend, healerFunc(s.healCorruptObject), scrubCfg)
	s.scrubber.NodeID = s.clusterNodeID()
	s.wireReplicationHooks()
	s.wireBucketReplication()
	if err := s.wireEventSinks(); err != nil {
		meta.Close()
		return nil, err
	}
	s.cluster = newClusterMonitor(s.meta)
	s.cluster.dbMu = &s.bgMu
	s.cluster.selfID = s.clusterNodeID
	haCfg := ha.ConfigFromEnv()
	if haCfg.Enabled {
		if pg, ok := meta.(*pgmeta.Store); ok {
			if cfg.NodeID != "" {
				haCfg.NodeID = cfg.NodeID
			}
			s.haLeader = ha.New(haCfg, pg)
			s.svc.ReplicateObject = s.replicateStoredObject
			s.svc.FetchStoredObject = s.fetchStoredObject
			if s.scrubber != nil {
				s.scrubber.IsLeader = s.haLeader.IsLeader
			}
			if s.eventDisp != nil {
				s.eventDisp.SetOnFence(s.haLeader.Resign)
				s.haLeader.SetOnAcquired(s.syncEventSinks)
			}
		}
	}
	s.svc.LifecycleLeader = s.lifecycleLeader
	s.routes()
	if auth.OperatorWriteAllEnabled() {
		slog.Warn("STORAGE_OPERATOR_WRITE_ALL is enabled: operators can write every bucket; this compatibility mode is removed in 1.7.0")
		s.logActivityAs("system", "", metadata.ActionOperatorWriteAll, "config", "STORAGE_OPERATOR_WRITE_ALL")
	}
	return s, nil
}

func (s *Server) Close() error {
	s.stopVaultLoop()
	// Drop the process-wide gauges before the pool is closed. The next
	// server in this process installs its own callback.
	observability.SetExtendedStats(nil)
	if s.eventDisp != nil {
		_ = s.eventDisp.Close()
	}
	return s.meta.Close()
}

// Meta exposes the metadata store for integration tests.
func (s *Server) Meta() metadata.MetadataStore {
	return s.meta
}

// Svc exposes the S3 service for integration tests.
func (s *Server) Svc() *s3.Service {
	return s.svc
}

// DataDir is the object and metadata directory for this process.
func (s *Server) DataDir() string {
	return s.cfg.DataDir
}

func (s *Server) StartBackground(ctx context.Context) {
	go s.svc.RunLifecycle(ctx, time.Minute)
	go s.runInventoryScheduler(ctx)
	go s.runScheduledDeleteWorker(ctx)
	go s.runTrashPurgeWorker(ctx)
	go s.runActivityRetentionWorker(ctx)
	go s.runAuditCheckpointWorker(ctx)
	go s.runReplicationWorker(ctx)
	go s.runReplicationFullSyncWorker(ctx)
	go s.runScheduledGatewaySync(ctx)
	go s.runSiteReplicationWorker(ctx)
	go s.runTrustedClusterWorker(ctx)
	go s.runClusterCertRotator(ctx)
	go s.runLDAPSyncWorker(ctx)
	go s.runMFATokenPurge(ctx)
	// Bolt with no master key stays quiet (single-node RSS budget). A Postgres
	// or HA node still advertises 1.6.0 so a 1.5.0 leader lease is not mistaken
	// for this process.
	if s.advertiseClusterVersion() {
		s.withBackgroundDB(func() { s.writeClusterHeartbeat() })
		go s.runKMSHeartbeat(ctx)
	}
	// Classification exits when the unmarked set is done. An empty key does
	// not start it: that process has nothing to authenticate.
	if s.svc.LocalKMSConfigured() {
		go s.svc.RunLegacyClassify(ctx)
	}
	if eb, ok := s.backend.(*erasure.Backend); ok {
		healEvery := storage.ObjectBackendFromEnv(s.cfg.DataDir, s.cfg.ReadOnly).HealEvery
		go erasure.RunHealWorker(ctx, eb, healEvery)
		go erasure.RunHealthMonitor(ctx, eb, healEvery)
	}
	if s.scrubber != nil {
		go s.scrubber.Run(ctx)
	}
	if s.haLeader != nil {
		go func() {
			if err := s.haLeader.Start(ctx); err != nil {
				slog.Error("ha leader loop stopped", "err", err)
			}
		}()
	}
	if s.cluster != nil {
		go s.cluster.Run(ctx)
	}
	if s.eventDisp != nil {
		go s.runEventSinkRefresh(ctx)
		go s.eventDisp.Run(ctx)
	}
	// Vault stays off unless provider and address are set. This read does not
	// open a client when they are empty. A shared metadata node polls for a
	// console save from another node; a single Bolt node does not.
	s.withBackgroundDB(func() { s.refreshVaultFromMeta() })
	if _, ok := s.meta.(*pgmeta.Store); ok {
		go s.watchVaultConfig(ctx)
	}
	go s.runKMSJobs(ctx)
}

// runEventSinkRefresh reloads webhook and bucket-notification sinks from the
// database. A follower that started before a webhook was created otherwise
// never registers it, and after takeover those rows fail with "sink not registered".
func (s *Server) runEventSinkRefresh(ctx context.Context) {
	ticker := time.NewTicker(eventSinkRefreshInterval)
	defer ticker.Stop()
	wasLeader := false
	for {
		leader := s.isEventLeader(ctx)
		if leader && !wasLeader {
			s.withBackgroundDB(func() { s.syncEventSinks() })
		}
		wasLeader = leader
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.withBackgroundDB(func() { s.syncEventSinks() })
		}
	}
}

func (s *Server) runTrashPurgeWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg, err := s.meta.GetSystemConfig()
			if err != nil || !cfg.SoftDeleteEnabled {
				continue
			}
			purged := s.svc.PruneTrashOnce(ctx, cfg.TrashRetentionDays)
			for _, tr := range purged {
				s.logActivityAs("system", "", metadata.ActionTrashPurged, "object", tr.OriginalBucket+"/"+tr.OriginalKey)
			}
		}
	}
}

func (s *Server) runActivityRetentionWorker(ctx context.Context) {
	s.withBackgroundDB(func() { s.purgeActivityOnce() })
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.withBackgroundDB(func() { s.purgeActivityOnce() })
		}
	}
}

func (s *Server) purgeActivityOnce() {
	days := s.activityRetentionDays
	if days <= 0 {
		return
	}
	if err := s.emitAuditCheckpoint(false); err != nil {
		slog.Warn("audit checkpoint before retention purge failed", "err", err)
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	n, err := s.meta.PurgeActivityBefore(cutoff)
	if err != nil {
		slog.Warn("activity retention purge failed", "err", err)
		return
	}
	if n > 0 {
		slog.Info("activity retention purge", "deleted", n, "retention_days", days)
	}
}

func (s *Server) runScheduledDeleteWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deleted := s.svc.PruneScheduledDeletesOnce(ctx)
			for _, obj := range deleted {
				if obj.Size > 0 {
					_ = s.meta.AddUsageBytes(0, obj.Size)
				}
				s.logActivityAs("system", "", metadata.ActionObjectDeleted, "object", obj.Bucket+"/"+obj.Key)
			}
		}
	}
}

func (s *Server) storageStats() (int, int64) {
	buckets, err := s.meta.ListBuckets()
	if err != nil {
		return 0, 0
	}
	bytes, err := s.meta.TotalObjectBytes()
	if err != nil {
		return len(buckets), 0
	}
	return len(buckets), bytes
}

func (s *Server) Handler() http.Handler {
	return tlsconfig.AttachIdentity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setCORS(w, r)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		path := r.URL.Path
		if path == "/healthz" || strings.HasPrefix(path, "/api/") || path == "/metrics" {
			if s.readOnlyGuard(w, r) {
				return
			}
			s.mux.ServeHTTP(w, r)
			return
		}
		if s.readOnlyGuard(w, r) {
			return
		}
		if s.proxyObjectRead(w, r) {
			return
		}
		s.s3.ServeHTTP(w, r)
	}))
}

func setCORS(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if len(corsAllowedOrigins) == 0 {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	} else if origin != "" {
		for _, allowed := range corsAllowedOrigins {
			if origin == allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				break
			}
		}
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Amz-Date, X-Amz-Content-Sha256, X-Amz-Security-Token, X-Amz-Credential, X-Amz-Algorithm, X-Amz-Signature")
}

func initCORSFromEnv() {
	corsAllowedOrigins = nil
	v := os.Getenv("STORAGE_CORS_ALLOWED_ORIGINS")
	if v == "" {
		return
	}
	for _, o := range strings.Split(v, ",") {
		o = strings.TrimSpace(o)
		if o != "" {
			corsAllowedOrigins = append(corsAllowedOrigins, o)
		}
	}
}

func newLoginRateLimiter() *ipRateLimiter {
	limit := 10
	if os.Getenv("STORAGE_RATE_LIMIT_LOGIN") == "" && storageDevMode() {
		// Dev/audit stacks issue many login calls (feature-audit-test.ps1); keep prod default strict.
		limit = 200
	}
	if v := os.Getenv("STORAGE_RATE_LIMIT_LOGIN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	window := time.Minute
	if v := os.Getenv("STORAGE_RATE_LIMIT_WINDOW"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			window = d
		}
	}
	return newIPRateLimiter(limit, window)
}

// schemaLocker is the Postgres migration advisory lock. Bolt has one process.
type schemaLocker interface {
	WithSchemaLock(ctx context.Context, fn func() error) error
}

func (s *Server) seedAdminUser() error {
	seed := func() error {
		n, err := s.meta.CountUsers()
		if err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		hash, err := auth.HashPassword(s.cfg.AdminPassword)
		if err != nil {
			return err
		}
		err = s.meta.PutUser(metadata.UserRecord{
			ID:           "admin-bootstrap",
			Username:     s.cfg.AdminUser,
			Email:        s.cfg.AdminUser + "@localhost",
			PasswordHash: hash,
			Role:         metadata.RoleAdministrator,
			Status:       metadata.StatusActive,
			TenantID:     metadata.DefaultTenantID,
			CreatedAt:    time.Now().UTC(),
		})
		if errors.Is(err, metadata.ErrUserExists) {
			return nil
		}
		return err
	}
	if locker, ok := s.meta.(schemaLocker); ok {
		return locker.WithSchemaLock(context.Background(), seed)
	}
	return seed()
}

// ensureSetupFlagsForExistingInstall skips the wizard on upgrades where admins
// have already logged in before initial_setup_completed existed in SystemConfig.
func (s *Server) ensureSetupFlagsForExistingInstall(cfg metadata.SystemConfig) metadata.SystemConfig {
	if cfg.InitialSetupCompleted {
		return cfg
	}
	users, err := s.meta.ListUsers()
	if err != nil {
		return cfg
	}
	for _, u := range users {
		if u.LastLogin != nil {
			cfg.AdminFirstLoginCompleted = true
			cfg.AdminPasswordChanged = true
			cfg.InitialSetupCompleted = true
			return cfg
		}
	}
	return cfg
}

func (s *Server) routes() {
	mux := s.mux
	openapi.Register(mux)
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":  "ok",
			"version": s3.HeartbeatVersion(buildinfo.Version),
			"commit":  buildinfo.Commit,
		})
	})
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("POST /api/v1/admin/login", rateLimitByIP(s.loginRateLimit, s.handleAdminLogin))
	mux.HandleFunc("POST /api/v1/mfa/login", rateLimitByIP(s.loginRateLimit, s.handleMFALogin))
	mux.HandleFunc("POST /api/v1/auth/login/mfa", rateLimitByIP(s.loginRateLimit, s.handleMFALogin))
	mux.HandleFunc("GET /api/v1/auth/oidc/config", s.handleOIDCPublicConfig)
	mux.HandleFunc("GET /api/v1/auth/oidc/login", s.handleOIDCLogin)
	mux.HandleFunc("GET /api/v1/auth/oidc/callback", s.handleOIDCCallback)
	mux.HandleFunc("POST /api/v1/auth/oidc/exchange", s.handleOIDCExchange)
	mux.HandleFunc("POST /api/v1/auth/oidc/password-login", s.handleOIDCPasswordLogin)
	mux.HandleFunc("GET /api/v1/auth/login-options", s.handleAuthLoginOptions)

	mux.HandleFunc("GET /api/v1/setup/status", s.handleSetupStatus)
	setupAdmin := s.requireAdmin
	authn := s.requireAuth
	adminOnly := func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAdmin(s.guardSetup(next))
	}
	allRoles := func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireRole(auth.RoleAdministrator, auth.RoleOperator, auth.RoleUser)(s.guardSetup(next))
	}

	mux.HandleFunc("POST /api/v1/setup/s3/test", setupAdmin(s.handleSetupS3Test))
	mux.HandleFunc("POST /api/v1/setup/s3/save", setupAdmin(s.handleSetupS3Save))
	mux.HandleFunc("POST /api/v1/setup/complete", setupAdmin(s.handleSetupComplete))

	mux.HandleFunc("GET /api/v1/me", authn(s.handleMe))
	mux.HandleFunc("PATCH /api/v1/me/locale", authn(s.handleUpdateLocale))
	mux.HandleFunc("POST /api/v1/me/password", authn(s.handleChangePassword))
	mux.HandleFunc("POST /api/v1/admin/logout", authn(s.handleLogout))

	mux.HandleFunc("GET /api/v1/buckets", allRoles(s.handleListBucketsJSON))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/access", allRoles(s.handleListBucketAccessByBucket))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/access", allRoles(s.handlePutBucketAccessByBucket))
	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}/access/{user_id}", allRoles(s.handleDeleteBucketAccessByBucket))
	mux.HandleFunc("GET /api/v1/shareable-users", allRoles(s.handleShareableUsers))
	mux.HandleFunc("GET /api/v1/notifications", allRoles(s.handleListNotifications))
	mux.HandleFunc("POST /api/v1/notifications/{id}/read", allRoles(s.handleMarkNotificationRead))
	mux.HandleFunc("POST /api/v1/notifications/read-all", allRoles(s.handleMarkAllNotificationsRead))
	mux.HandleFunc("GET /api/v1/recent", allRoles(s.handleListRecent))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}", allRoles(s.handleCreateBucketJSON))
	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}", allRoles(s.handleDeleteBucketJSON))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/objects", allRoles(s.handleListObjectsJSON))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/versions", allRoles(s.handleListObjectVersionsJSON))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/settings", allRoles(s.handleGetBucketSettingsJSON))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/object-meta", allRoles(s.handleObjectMetadataJSON))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/folders", allRoles(s.handleCreateFolderJSON))
	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}/folders", allRoles(s.handleDeleteFolderJSON))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/bulk-delete", allRoles(s.handleBulkDeleteObjectsJSON))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/object-actions", allRoles(s.handleObjectActionsJSON))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/objects/{key...}", allRoles(s.handleDownloadObjectJSON))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/objects/{key...}", allRoles(s.handleUploadObjectJSON))
	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}/objects/{key...}", allRoles(s.handleDeleteObjectJSON))
	mux.HandleFunc("POST /api/v1/presign", allRoles(s.handlePresign))
	mux.HandleFunc("GET /api/v1/keys", allRoles(s.handleListKeys))
	mux.HandleFunc("POST /api/v1/keys", allRoles(s.handleCreateKey))
	mux.HandleFunc("DELETE /api/v1/keys/{accessKey}", allRoles(s.handleDeleteKey))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/policy", adminOnly(s.handleGetPolicy))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/policy", adminOnly(s.handlePutPolicy))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/lifecycle", allRoles(s.handleGetLifecycle))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/lifecycle", allRoles(s.handlePutLifecycle))

	mux.HandleFunc("GET /api/v1/activity", adminOnly(s.handleListActivity))
	mux.HandleFunc("GET /api/v1/activity/export", adminOnly(s.handleExportActivity))
	mux.HandleFunc("GET /api/v1/audit/status", adminOnly(s.handleAuditStatus))
	mux.HandleFunc("GET /api/v1/audit/verify", adminOnly(s.handleAuditVerify))
	mux.HandleFunc("GET /api/v1/audit/checkpoints", adminOnly(s.handleAuditCheckpoints))
	mux.HandleFunc("GET /api/v1/audit/pubkey", adminOnly(s.handleAuditPubKey))
	mux.HandleFunc("POST /api/v1/audit/checkpoint", adminOnly(s.handleAuditCheckpointNow))
	mux.HandleFunc("POST /api/v1/evidence-pack", adminOnly(s.handleEvidencePack))
	mux.HandleFunc("GET /api/v1/siem/settings", adminOnly(s.handleGetSIEMSettings))
	mux.HandleFunc("PUT /api/v1/siem/settings", adminOnly(s.handlePutSIEMSettings))
	mux.HandleFunc("POST /api/v1/siem/test", adminOnly(s.handleSIEMTest))
	mux.HandleFunc("GET /api/v1/inventory/jobs", adminOnly(s.handleListInventoryJobs))
	mux.HandleFunc("POST /api/v1/inventory/jobs", adminOnly(s.handleCreateInventoryJob))
	mux.HandleFunc("GET /api/v1/inventory/jobs/{id}", adminOnly(s.handleGetInventoryJob))
	mux.HandleFunc("GET /api/v1/inventory/jobs/{id}/download", adminOnly(s.handleDownloadInventoryJob))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/inventory", adminOnly(s.handleListBucketInventoryConfigs))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/inventory", adminOnly(s.handlePutBucketInventoryConfig))
	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}/inventory/{id}", adminOnly(s.handleDeleteBucketInventoryConfig))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/select", allRoles(s.handleAdminSelectObject))
	mux.HandleFunc("GET /api/v1/usage", allRoles(s.handleUsage))
	mux.HandleFunc("GET /api/v1/scrub/status", adminOnly(s.handleScrubStatus))
	mux.HandleFunc("POST /api/v1/scrub/run", adminOnly(s.handleScrubRun))
	mux.HandleFunc("GET /api/v1/scrub/settings", adminOnly(s.handleScrubSettingsGet))
	mux.HandleFunc("PUT /api/v1/scrub/settings", adminOnly(s.handleScrubSettingsPut))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/verify", allRoles(s.handleVerifyBucket))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/verify/report", allRoles(s.handleVerifyBucketReport))

	mux.HandleFunc("GET /api/v1/users", allRoles(s.handleListUsers))
	mux.HandleFunc("POST /api/v1/users", adminOnly(s.handleCreateUser))
	mux.HandleFunc("PUT /api/v1/users/{id}", adminOnly(s.handleUpdateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", adminOnly(s.handleDeleteUser))
	mux.HandleFunc("POST /api/v1/users/{id}/reset-password", adminOnly(s.handleResetPassword))
	mux.HandleFunc("POST /api/v1/users/{id}/access-keys", adminOnly(s.handleImportAccessKey))

	mux.HandleFunc("GET /api/v1/settings/buckets", adminOnly(s.handleListBucketSettings))
	mux.HandleFunc("PUT /api/v1/settings/buckets/{name}", adminOnly(s.handleUpdateBucketSettings))

	mux.HandleFunc("GET /api/v1/kms/settings", adminOnly(s.handleGetKMSSettings))
	mux.HandleFunc("PUT /api/v1/kms/settings", adminOnly(s.handlePutKMSSettings))
	mux.HandleFunc("POST /api/v1/kms/test", adminOnly(s.handleTestKMS))
	mux.HandleFunc("GET /api/v1/kms/nodes", adminOnly(s.handleGetKMSNodes))
	mux.HandleFunc("GET /api/v1/settings/system", adminOnly(s.handleGetSystemConfig))
	mux.HandleFunc("PUT /api/v1/settings/system", adminOnly(s.handlePutSystemConfig))

	mux.HandleFunc("GET /api/v1/trash", allRoles(s.handleListTrash))
	mux.HandleFunc("POST /api/v1/trash/{id}/restore", allRoles(s.handleRestoreTrash))
	mux.HandleFunc("DELETE /api/v1/trash/{id}", allRoles(s.handlePurgeTrash))

	mux.HandleFunc("GET /api/v1/tokens", allRoles(s.handleListAPITokens))
	mux.HandleFunc("POST /api/v1/tokens", allRoles(s.handleCreateAPIToken))
	mux.HandleFunc("DELETE /api/v1/tokens/{id}", allRoles(s.handleDeleteAPIToken))

	mux.HandleFunc("GET /api/v1/events/delivery", adminOnly(s.handleEventDelivery))
	mux.HandleFunc("POST /api/v1/events/test", adminOnly(s.handleEventTest))

	mux.HandleFunc("GET /api/v1/webhooks", adminOnly(s.handleListWebhooks))
	mux.HandleFunc("POST /api/v1/webhooks", adminOnly(s.handleCreateWebhook))
	mux.HandleFunc("PUT /api/v1/webhooks/{id}", adminOnly(s.handleUpdateWebhook))
	mux.HandleFunc("DELETE /api/v1/webhooks/{id}", adminOnly(s.handleDeleteWebhook))
	mux.HandleFunc("GET /api/v1/webhooks/templates", adminOnly(s.handleWebhookTemplates))
	mux.HandleFunc("POST /api/v1/hooks/test", adminOnly(s.handleHooksTest))
	mux.HandleFunc("GET /api/v1/webhooks/{id}/deliveries", adminOnly(s.handleListWebhookDeliveries))
	mux.HandleFunc("POST /api/v1/webhooks/{id}/deliveries/{deliveryId}/retry", adminOnly(s.handleRetryWebhookDelivery))

	mux.HandleFunc("GET /api/v1/search", allRoles(s.handleSearch))
	mux.HandleFunc("GET /api/v1/favorites", allRoles(s.handleListFavorites))
	mux.HandleFunc("POST /api/v1/favorites", allRoles(s.handleCreateFavorite))
	mux.HandleFunc("DELETE /api/v1/favorites/{id}", allRoles(s.handleDeleteFavorite))

	mux.HandleFunc("GET /api/v1/buckets/{bucket}/tags", allRoles(s.handleGetBucketTags))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/tags", allRoles(s.handlePutBucketTags))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/object-tags", allRoles(s.handleGetObjectTags))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/object-tags", allRoles(s.handlePutObjectTags))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/object-meta", allRoles(s.handlePutObjectMeta))

	mux.HandleFunc("POST /api/v1/buckets/{bucket}/multipart", allRoles(s.handleInitiateMultipart))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/multipart/{uploadId}/parts/{partNumber}", allRoles(s.handleUploadMultipartPart))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/multipart/{uploadId}/complete", allRoles(s.handleCompleteMultipart))
	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}/multipart/{uploadId}", allRoles(s.handleAbortMultipart))

	// Enterprise features (blocks 16-25)
	mux.HandleFunc("POST /api/v1/settings/ldap/test", adminOnly(s.handleLDAPTest))
	mux.HandleFunc("POST /api/v1/settings/ldap/sync", adminOnly(s.handleLDAPSync))
	mux.HandleFunc("GET /api/v1/settings/security-status", adminOnly(s.handleSecurityStatus))
	mux.HandleFunc("POST /api/v1/mfa/enroll", authn(s.handleMFAEnroll))
	mux.HandleFunc("POST /api/v1/mfa/verify-enroll", authn(s.handleMFAVerifyEnroll))
	mux.HandleFunc("POST /api/v1/mfa/verify", authn(s.handleMFAVerifyEnroll))
	mux.HandleFunc("POST /api/v1/mfa/disable", authn(s.handleMFADisable))
	mux.HandleFunc("GET /api/v1/settings/mfa-policy", adminOnly(s.handleMFAPolicyGet))
	mux.HandleFunc("PUT /api/v1/settings/mfa-policy", adminOnly(s.handleMFAPolicyPut))
	mux.HandleFunc("POST /api/v1/auth/step-up", authn(s.handleStepUp))
	mux.HandleFunc("POST /api/v1/auth/step-up/webauthn/begin", authn(s.handleStepUpWebAuthnBegin))
	mux.HandleFunc("POST /api/v1/auth/step-up/webauthn/finish", authn(s.handleStepUpWebAuthnFinish))
	mux.HandleFunc("POST /api/v1/users/{id}/mfa/reset", adminOnly(s.handleMFAReset))
	mux.HandleFunc("POST /api/v1/me/mfa/webauthn/register/begin", authn(s.handleWebAuthnRegisterBegin))
	mux.HandleFunc("POST /api/v1/me/mfa/webauthn/register/finish", authn(s.handleWebAuthnRegisterFinish))
	mux.HandleFunc("POST /api/v1/auth/mfa/webauthn/begin", s.handleWebAuthnLoginBegin)
	mux.HandleFunc("POST /api/v1/auth/mfa/webauthn/finish", s.handleWebAuthnLoginFinish)
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/legal-hold", allRoles(s.handleSetLegalHold))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/shares", allRoles(s.handleListSharedLinks))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/shares", allRoles(s.handleCreateSharedLink))
	mux.HandleFunc("DELETE /api/v1/shares/{id}", allRoles(s.handleRevokeSharedLink))
	mux.HandleFunc("GET /api/v1/public/share/{token}", s.handlePublicShareInfo)
	mux.HandleFunc("GET /api/v1/public/share/{token}/download", s.handlePublicShareDownload)

	mux.HandleFunc("GET /api/v1/tenants/{id}/buckets", allRoles(s.handleListTenantBuckets))
	mux.HandleFunc("GET /api/v1/tenants/{id}/groups", allRoles(s.handleListTenantGroups))
	mux.HandleFunc("POST /api/v1/tenants/{id}/groups", allRoles(s.handleCreateTenantGroup))
	mux.HandleFunc("GET /api/v1/tenants/{id}/groups/{group_id}", allRoles(s.handleGetTenantGroup))
	mux.HandleFunc("PUT /api/v1/tenants/{id}/groups/{group_id}", allRoles(s.handleUpdateTenantGroup))
	mux.HandleFunc("DELETE /api/v1/tenants/{id}/groups/{group_id}", allRoles(s.handleDeleteTenantGroup))
	mux.HandleFunc("PUT /api/v1/tenants/{id}/groups/{group_id}/buckets", allRoles(s.handlePutTenantGroupBuckets))
	mux.HandleFunc("PUT /api/v1/tenants/{id}/members/{user_id}/groups", allRoles(s.handlePutMemberGroups))
	mux.HandleFunc("GET /api/v1/tenants/{id}/members", allRoles(s.handleListTenantMembers))
	mux.HandleFunc("POST /api/v1/tenants/{id}/users", allRoles(s.handleCreateTenantUser))
	mux.HandleFunc("POST /api/v1/tenants/{id}/members", allRoles(s.handleAddTenantMember))
	mux.HandleFunc("PUT /api/v1/tenants/{id}/members/{userId}", allRoles(s.handleUpdateTenantMember))
	mux.HandleFunc("DELETE /api/v1/tenants/{id}/members/{userId}", allRoles(s.handleRemoveTenantMember))
	mux.HandleFunc("GET /api/v1/tenants/{tenant}/buckets/{bucket}/access", allRoles(s.handleListBucketAccess))
	mux.HandleFunc("PUT /api/v1/tenants/{tenant}/buckets/{bucket}/access", allRoles(s.handlePutBucketAccess))
	mux.HandleFunc("DELETE /api/v1/tenants/{tenant}/buckets/{bucket}/access/{user_id}", allRoles(s.handleDeleteBucketAccess))

	mux.HandleFunc("GET /api/v1/teams", adminOnly(s.handleListTeams))
	mux.HandleFunc("POST /api/v1/teams", adminOnly(s.handleCreateTeam))
	mux.HandleFunc("GET /api/v1/teams/{id}", adminOnly(s.handleGetTeam))
	mux.HandleFunc("PUT /api/v1/teams/{id}", adminOnly(s.handleUpdateTeam))
	mux.HandleFunc("DELETE /api/v1/teams/{id}", adminOnly(s.handleDeleteTeam))
	mux.HandleFunc("GET /api/v1/teams/{id}/members", adminOnly(s.handleListTeamMembers))
	mux.HandleFunc("PUT /api/v1/teams/{id}/members", adminOnly(s.handlePutTeamMembers))

	mux.HandleFunc("GET /api/v1/tenants", allRoles(s.handleListTenants))
	mux.HandleFunc("POST /api/v1/tenants", adminOnly(s.handleCreateTenant))
	mux.HandleFunc("DELETE /api/v1/tenants/{id}", adminOnly(s.handleDeleteTenant))
	mux.HandleFunc("GET /api/v1/gateway/connections", adminOnly(s.handleListGatewayConnections))
	mux.HandleFunc("POST /api/v1/gateway/connections", adminOnly(s.handleCreateGatewayConnection))
	mux.HandleFunc("DELETE /api/v1/gateway/connections/{id}", adminOnly(s.handleDeleteGatewayConnection))
	mux.HandleFunc("POST /api/v1/gateway/connections/{id}/test", adminOnly(s.handleTestGatewayConnection))
	mux.HandleFunc("GET /api/v1/gateway/replication", adminOnly(s.handleListReplicationRules))
	mux.HandleFunc("POST /api/v1/gateway/replication", adminOnly(s.handleCreateReplicationRule))
	mux.HandleFunc("PATCH /api/v1/gateway/replication/{id}", adminOnly(s.handlePatchReplicationRule))
	mux.HandleFunc("DELETE /api/v1/gateway/replication/{id}", adminOnly(s.handleDeleteReplicationRule))
	mux.HandleFunc("POST /api/v1/gateway/replication/{id}/sync", adminOnly(s.handleTriggerSyncJob))
	mux.HandleFunc("GET /api/v1/gateway/sync-jobs", adminOnly(s.handleListSyncJobs))
	mux.HandleFunc("GET /api/v1/gateway/health", adminOnly(s.handleGatewayHealth))
	mux.HandleFunc("GET /api/v1/gateway/replication/queue", adminOnly(s.handleListReplicationQueue))
	mux.HandleFunc("POST /api/v1/gateway/replication/retry-failed", adminOnly(s.handleRetryFailedReplication))
	mux.HandleFunc("POST /api/v1/gateway/replication/clear-errors", adminOnly(s.handleClearReplicationErrors))
	mux.HandleFunc("GET /api/v1/site-replication/peers", adminOnly(s.handleListSiteReplicationPeers))
	mux.HandleFunc("POST /api/v1/site-replication/peers", adminOnly(s.handleCreateSiteReplicationPeer))
	mux.HandleFunc("DELETE /api/v1/site-replication/peers/{id}", adminOnly(s.handleDeleteSiteReplicationPeer))
	mux.HandleFunc("GET /api/v1/site-replication/rules", adminOnly(s.handleListSiteReplicationRules))
	mux.HandleFunc("POST /api/v1/site-replication/rules", adminOnly(s.handleCreateSiteReplicationRule))
	mux.HandleFunc("DELETE /api/v1/site-replication/rules/{id}", adminOnly(s.handleDeleteSiteReplicationRule))
	mux.HandleFunc("POST /api/v1/site-replication/rules/{id}/sync", adminOnly(s.handleTriggerSiteReplicationSync))
	mux.HandleFunc("GET /api/v1/site-replication/status", adminOnly(s.handleSiteReplicationStatus))
	mux.HandleFunc("GET /api/v1/replication/rpo", adminOnly(s.handleReplicationRPO))
	mux.HandleFunc("POST /api/v1/replication/diff", adminOnly(s.handleReplicationDiff))
	mux.HandleFunc("POST /api/v1/replication/repair", adminOnly(s.handleReplicationRepair))
	mux.HandleFunc("POST /api/v1/replication/failback", adminOnly(s.handleReplicationFailback))
	mux.HandleFunc("GET /api/v1/federation/clusters", adminOnly(s.handleListFederationClusters))
	mux.HandleFunc("POST /api/v1/federation/clusters", adminOnly(s.handleCreateFederationCluster))
	mux.HandleFunc("DELETE /api/v1/federation/clusters/{id}", adminOnly(s.handleDeleteFederationCluster))
	mux.HandleFunc("POST /api/v1/federation/clusters/{id}/test", adminOnly(s.handleFederationTestConnectivity))
	mux.HandleFunc("GET /api/v1/cluster/status", adminOnly(s.handleClusterStatus))
	mux.HandleFunc("GET /api/v1/erasure/status", adminOnly(s.handleErasureStatus))
	mux.HandleFunc("POST /api/v1/erasure/heal", adminOnly(s.handleErasureHeal))
	mux.HandleFunc("POST /api/v1/erasure/rebalance", adminOnly(s.handleErasureRebalance))
	mux.HandleFunc("POST /api/v1/erasure/expand", adminOnly(s.handleErasureExpand))
	s.registerErasurePeerRoutes(mux)
	mux.HandleFunc("POST /api/v1/clusters/pairing-codes", adminOnly(s.handleCreateClusterPairingCode))
	mux.HandleFunc("POST /api/v1/clusters/pair/join", adminOnly(s.handleClusterPairJoin))
	mux.HandleFunc("POST /api/v1/clusters/pair/complete", s.handleClusterPairComplete)
	mux.HandleFunc("GET /api/v1/clusters", adminOnly(s.handleListTrustedClusters))
	mux.HandleFunc("GET /api/v1/clusters/{id}", adminOnly(s.handleGetTrustedCluster))
	mux.HandleFunc("POST /api/v1/clusters/{id}/revoke", adminOnly(s.handleRevokeTrustedCluster))
	mux.HandleFunc("GET /api/v1/clusters/{id}/replication-rules", adminOnly(s.handleListClusterReplicationRules))
	mux.HandleFunc("POST /api/v1/clusters/{id}/replication-rules", adminOnly(s.handleCreateClusterReplicationRule))
	mux.HandleFunc("DELETE /api/v1/clusters/{id}/replication-rules/{ruleId}", adminOnly(s.handleDeleteClusterReplicationRule))
	mux.HandleFunc("POST /api/v1/clusters/{id}/revoke-notify", s.requireClusterPeer(s.handleClusterRevokeNotify))
	mux.HandleFunc("POST /api/v1/clusters/{id}/rotate", s.requireClusterPeer(s.handleClusterRotate))
	mux.HandleFunc("GET /api/v1/settings/sharing", adminOnly(s.handleGetGlobalSharing))
	mux.HandleFunc("PUT /api/v1/settings/sharing", adminOnly(s.handlePutGlobalSharing))
	mux.HandleFunc("GET /api/v1/tenants/{id}/sharing", allRoles(s.handleGetTenantSharing))
	mux.HandleFunc("PUT /api/v1/tenants/{id}/sharing", allRoles(s.handlePutTenantSharing))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/sharing", allRoles(s.handleGetBucketSharing))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/sharing", allRoles(s.handlePutBucketSharing))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/encryption", allRoles(s.handleGetBucketEncryption))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/encryption", allRoles(s.handlePutBucketEncryption))
	mux.HandleFunc("DELETE /api/v1/buckets/{bucket}/encryption", allRoles(s.handleDeleteBucketEncryption))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/encryption/rewrap", allRoles(s.handleRewrapBucket))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/encryption/destroy", allRoles(s.handleDestroyBucketKey))
	mux.HandleFunc("POST /api/v1/kms/keys/{id}/rotate", allRoles(s.handleRotateKMSKey))
	mux.HandleFunc("GET /api/v1/kms/jobs", allRoles(s.handleListKMSJobs))
	mux.HandleFunc("GET /api/v1/kms/jobs/{id}/report", allRoles(s.handleKMSJobReport))
	mux.HandleFunc("GET /api/v1/kms/jobs/{id}", allRoles(s.handleGetKMSJob))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/shares/revoke-all", allRoles(s.handleRevokeAllSharedLinks))
	mux.HandleFunc("POST /api/v1/sts/assume-role", allRoles(s.handleAssumeRole))
	mux.HandleFunc("POST /api/v1/buckets/{bucket}/objects/transition-storage-class", allRoles(s.handleTransitionStorageClass))
	mux.HandleFunc("PUT /api/v1/buckets/{bucket}/object-retention", allRoles(s.handlePutObjectRetention))
	mux.HandleFunc("GET /api/v1/buckets/{bucket}/object-retention", allRoles(s.handleGetObjectRetention))

	mux.Handle("GET /metrics", observability.MetricsAuthHandler(
		observability.MetricsTokenFromEnv(),
		observability.MetricsHandler(s.storageStats),
	))
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if !localLoginEnabled() {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "local login disabled"})
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		MFACode  string `json:"mfa_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	user, err := s.meta.GetUserByUsername(req.Username)
	if err != nil {
		cfg, _ := s.meta.GetSystemConfig()
		if cfg.LDAP.Enabled {
			user, err = s.tryLDAPLogin(req.Username, req.Password)
		}
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid credentials"})
			return
		}
	} else {
		if user.Status != metadata.StatusActive {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "account suspended"})
			return
		}
		if !auth.CheckPassword(user.PasswordHash, req.Password) {
			cfg, _ := s.meta.GetSystemConfig()
			if cfg.LDAP.Enabled {
				user, err = s.tryLDAPLogin(req.Username, req.Password)
				if err != nil {
					writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid credentials"})
					return
				}
			} else {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid credentials"})
				return
			}
		}
	}
	if user.Status != metadata.StatusActive {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "account suspended"})
		return
	}
	sysCfg, _ := s.meta.GetSystemConfig()
	hasWebAuthn := userHasWebAuthn(user)
	needMFA := user.MFAEnabled || hasWebAuthn
	adminNeedsMFASetup := false
	if sysCfg.MFA.RequireAdminMFA && user.Role == metadata.RoleAdministrator {
		hasMFA := user.MFAEnabled || hasWebAuthn
		if !hasMFA {
			adminNeedsMFASetup = true
		} else {
			needMFA = true
		}
	}
	if needMFA && !adminNeedsMFASetup {
		mfaToken, err := s.jwt.IssueMFAToken(user.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "mfa token issue failed"})
			return
		}
		resp := map[string]any{
			"mfa_required": true,
			"mfa_token":    mfaToken,
		}
		if hasWebAuthn {
			resp["webauthn_available"] = true
		}
		if !user.MFAEnabled && hasWebAuthn {
			resp["webauthn_required"] = true
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	now := time.Now().UTC()
	user.LastLogin = &now
	_ = s.meta.UpdateUser(user)
	s.markAdminFirstLoginIfNeeded(user)
	tokenInfo := auth.TokenInfo{
		Username: user.Username,
		UserID:   user.ID,
		Role:     user.Role,
	}
	s.ensureHomeBucket(tokenInfo)
	token, err := s.jwt.Issue(tokenInfo)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "token issue failed"})
		return
	}
	s.logActivityAs(user.Username, clientIP(r), metadata.ActionLogin, "session", user.Username)
	resp := map[string]any{
		"token":       token,
		"expires_in":  86400,
		"username":    user.Username,
		"role":        user.Role,
		"user_id":     user.ID,
		"mfa_enabled": user.MFAEnabled,
	}
	if adminNeedsMFASetup {
		resp["mfa_setup_required"] = true
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateBucketJSON(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	bucket := r.PathValue("bucket")
	owner := info.Username
	if auth.CanSeeAllBuckets(info.Role) && r.URL.Query().Get("owner") != "" {
		owner = r.URL.Query().Get("owner")
	}
	var req struct {
		Visibility string `json:"visibility"`
		TeamID     string `json:"team_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	vis := req.Visibility
	if vis == "" {
		vis = "private"
	}
	if vis == "public-read" {
		if !s.mayCreatePublicRead(info) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "public_read_forbidden"})
			return
		}
		if s.publicAccessBlockedForNewBucket(info) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "public_access_blocked"})
			return
		}
	}
	var evPtr *events.OutboxRecord
	if evs := s.outboxRecords(metadata.EventBucketCreated, bucket, "", "", "", map[string]any{"bucket": bucket, "owner": owner}); len(evs) == 1 {
		evPtr = &evs[0]
	}
	dropped, err := s.svc.CreateBucketNotifying(r.Context(), bucket, owner, evPtr)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, metadata.ErrBucketExists) {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]any{"error": err.Error()})
		return
	}
	s.noteOutboxDropped(dropped)
	s.stampBucketOwnership(bucket, info)
	if vis == "private" || vis == "public-read" {
		if err := s.applyBucketVisibilityPolicy(info, bucket, vis); err != nil {
			if errors.Is(err, errPublicKMS) {
				writeJSON(w, http.StatusConflict, map[string]any{"error": "public_kms_conflict", "message": s3.MsgPublicKMS})
				return
			}
			writeJSON(w, http.StatusForbidden, map[string]any{"error": err.Error()})
			return
		}
	}
	if req.TeamID != "" && auth.CanSeeAllBuckets(info.Role) {
		if rec, err := s.resolveBucketForUser(info, bucket); err == nil {
			if _, err := s.meta.GetTeam(req.TeamID); err == nil {
				rec.TeamID = req.TeamID
				_ = s.meta.UpdateBucket(rec)
			}
		}
	}
	if ownerUser, oerr := s.meta.GetUserByUsername(owner); oerr == nil {
		s.noteBucketAdmin(ownerUser.ID)
	}
	s.logActivity(r, metadata.ActionBucketCreated, "bucket", bucket)
	writeJSON(w, http.StatusCreated, map[string]any{"bucket": bucket, "visibility": vis})
}

func (s *Server) handleDeleteBucketJSON(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	brec, err := s.resolveBucketForUser(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	if !s.isBucketAdmin(info, brec) && !auth.CanWriteAllBuckets(info.Role) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	if !s.allowDangerous(w, r, auth.ActionBucketDelete, bucket) {
		return
	}
	sk, _, err := s.bucketStorageKey(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	evs := s.outboxRecords(metadata.EventBucketDeleted, bucket, "", "", "", map[string]any{"bucket": bucket})
	dropped, err := s.svc.DeleteBucketNotifying(r.Context(), sk, evs)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error()})
		return
	}
	s.noteOutboxDropped(dropped)
	s.logActivity(r, metadata.ActionBucketDeleted, "bucket", bucket)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUploadObjectJSON(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")
	if err := storage.ValidateObjectKey(key); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	info, _ := authFrom(r)
	if !s.canWriteObjectKey(info, bucket, key) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	sk, _, err := s.bucketStorageKey(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	var prevSize int64
	if prev, err := s.meta.GetObject(sk, key); err == nil && !prev.IsDeleteMarker {
		prevSize = prev.Size
	}
	rec, _, err := s.svc.PutObjectNotifying(r.Context(), sk, key, r.Body, r.ContentLength, contentType, nil, func(obj metadata.ObjectRecord) []events.OutboxRecord {
		return s.outboxRecords(metadata.EventObjectCreated, bucket, key, obj.VersionID, "", objectEventFields(bucket, key, obj, nil))
	})
	if err != nil {
		writeObjectStoreErr(w, err)
		return
	}
	uploadDelta := rec.Size - prevSize
	if uploadDelta > 0 {
		_ = s.meta.AddUsageBytes(uploadDelta, 0)
	} else if uploadDelta < 0 {
		_ = s.meta.AddUsageBytes(0, -uploadDelta)
	}
	s.logActivity(r, metadata.ActionObjectUploaded, "object", bucket+"/"+key)
	writeJSON(w, http.StatusOK, map[string]any{"object": rec})
}

func (s *Server) handleDeleteObjectJSON(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	key := r.PathValue("key")
	info, _ := authFrom(r)
	if !s.canWriteObjectKey(info, bucket, key) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	sk, _, err := s.bucketStorageKey(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	obj, err := s.meta.GetObject(sk, key)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	schedule := r.URL.Query().Get("schedule")
	if schedule != "" {
		deleteAt, err := parseScheduledDelete(schedule)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		obj.ScheduledDeleteAt = &deleteAt
		if err := s.meta.PutObject(obj); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.logActivity(r, metadata.ActionObjectScheduledDelete, "object", bucket+"/"+key)
		writeJSON(w, http.StatusOK, map[string]any{
			"scheduled_delete_at": deleteAt.UTC().Format(time.RFC3339),
		})
		return
	}
	s.deleteObjectNow(w, r, bucket, sk, key, r.URL.Query().Get("versionId"), obj)
}

func (s *Server) deleteObjectNow(w http.ResponseWriter, r *http.Request, logicalBucket, storageKey, key, versionID string, obj metadata.ObjectRecord) {
	if err := s.checkObjectDeletable(storageKey, key, versionID); err != nil {
		if err == metadata.ErrLegalHold {
			s.logActivity(r, metadata.ActionObjectDeleteBlocked, "object", logicalBucket+"/"+key)
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "object is under legal hold"})
			return
		}
		if err == metadata.ErrRetentionLocked {
			s.logActivity(r, metadata.ActionObjectDeleteBlocked, "object", logicalBucket+"/"+key)
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "retention period has not expired"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	delEv := s.outboxRecords(metadata.EventObjectDeleted, logicalBucket, key, versionID, "", map[string]any{"bucket": logicalBucket, "key": key})
	if moved, tr, _, err := s.maybeSoftDelete(r, storageKey, key, versionID, delEv); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	} else if moved {
		s.logActivity(r, metadata.ActionObjectDeleted, "object", logicalBucket+"/"+key)
		writeJSON(w, http.StatusOK, map[string]any{"trashed": true, "trash_id": tr.ID})
		return
	}
	_, err := s.svc.DeleteObjectNotifying(r.Context(), storageKey, key, versionID, delEv)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	if obj.Size > 0 {
		_ = s.meta.AddUsageBytes(0, obj.Size)
	}
	s.logActivity(r, metadata.ActionObjectDeleted, "object", logicalBucket+"/"+key)
	w.WriteHeader(http.StatusNoContent)
}

func parseScheduledDelete(schedule string) (time.Time, error) {
	now := time.Now().UTC()
	switch schedule {
	case "1d":
		return now.Add(24 * time.Hour), nil
	case "1w":
		return now.Add(7 * 24 * time.Hour), nil
	case "1m":
		return now.AddDate(0, 1, 0), nil
	default:
		return time.Time{}, errors.New("schedule must be 1d, 1w, or 1m")
	}
}

func (s *Server) handleListBucketsJSON(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	buckets, err := s.meta.ListBucketsFiltered(s.bucketListFilter(info))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	filter := strings.TrimSpace(r.URL.Query().Get("filter"))
	type bucketItem struct {
		metadata.BucketRecord
		Access bucketAccessInfo `json:"access"`
	}
	out := make([]bucketItem, 0, len(buckets))
	for _, b := range buckets {
		access := s.bucketAccessForUser(info, b)
		if filter != "" && filter != "all" && access.Ownership != filter {
			continue
		}
		out = append(out, bucketItem{BucketRecord: b, Access: access})
	}
	writeJSON(w, http.StatusOK, map[string]any{"buckets": out})
}

func (s *Server) handleListObjectsJSON(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	if !s.canAccessBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	sk := rec.EffectiveStorageKey()
	prefix := r.URL.Query().Get("prefix")
	if eff, ok := s.allowedListPrefix(info, rec, prefix); !ok {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	} else {
		prefix = eff
	}
	_ = s.meta.TouchRecentItem(info.UserID, bucket, prefix)
	delimiter := r.URL.Query().Get("delimiter")
	startAfter := r.URL.Query().Get("start_after")
	maxKeys := parseMaxKeys(r, 100, 1000)
	if delimiter != "" {
		all, err := s.meta.ListObjects(sk, prefix, 0)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
			return
		}
		all = s.filterObjectsForPrefixAccess(info, rec, all)
		if prefix == "" {
			if roots := s.prefixGrantFolderRoots(info, rec); len(roots) > 0 {
				writeJSON(w, http.StatusOK, map[string]any{
					"folders": roots, "objects": []metadata.ObjectRecord{},
					"truncated": false, "next_marker": "",
				})
				return
			}
		}
		folders, files, truncated, nextMarker := paginateDelimitedListing(all, prefix, startAfter, maxKeys)
		writeJSON(w, http.StatusOK, map[string]any{
			"folders": folders, "objects": files,
			"truncated": truncated, "next_marker": nextMarker,
		})
		return
	}
	objs, truncated, nextMarker, err := s.meta.ListObjectsPage(sk, prefix, startAfter, maxKeys)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "bucket not found"})
		return
	}
	objs = s.filterObjectsForPrefixAccess(info, rec, objs)
	writeJSON(w, http.StatusOK, map[string]any{
		"objects": objs, "truncated": truncated, "next_marker": nextMarker,
	})
}

func (s *Server) handlePresign(w http.ResponseWriter, r *http.Request) {
	info, ok := authFrom(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	var req struct {
		Method   string `json:"method"`
		Bucket   string `json:"bucket"`
		Key      string `json:"key"`
		Expires  int    `json:"expires_seconds"`
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodHead:
		if !s.canAccessBucket(info, req.Bucket) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
			return
		}
	case http.MethodPut:
		if !s.canWriteBucket(info, req.Bucket) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
			return
		}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "method not allowed"})
		return
	}
	brec, err := s.resolveBucketForUser(info, req.Bucket)
	if err != nil && auth.CanSeeAllBuckets(info.Role) {
		brec, err = s.meta.GetBucket(req.Bucket)
	}
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	eff := s.effectiveSharingForRecord(brec)
	if !eff.ShareLinksAllowed {
		s.noteShareDenied(r, req.Bucket, "presign_blocked")
		writeJSON(w, http.StatusForbidden, sharingDisabledBody())
		return
	}
	if !eff.PresignAllowed {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "presign_disabled", "message": "Presigned URLs are disabled for this bucket"})
		return
	}
	if req.Expires <= 0 {
		req.Expires = 3600
	}
	maxTTL := eff.MaxPresignTTLSec
	if maxTTL <= 0 || maxTTL > auth.MaxPresignSeconds {
		maxTTL = auth.MaxPresignSeconds
	}
	if int64(req.Expires) > maxTTL {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "max_presign_ttl", "max_presign_ttl_sec": maxTTL})
		return
	}
	if req.Endpoint == "" {
		req.Endpoint = "http://" + r.Host
	}
	accessKey := "AKIA" + randomHex(8)
	secretKey := randomHex(20)
	exp := time.Now().UTC().Add(time.Duration(req.Expires) * time.Second)
	if err := s.meta.PutAccessKey(metadata.AccessKeyRecord{
		AccessKey: accessKey,
		SecretKey: secretKey,
		Label:     "presign",
		OwnerID:   info.UserID,
		Owner:     info.Username,
		ExpiresAt: &exp,
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	creds := auth.Credentials{AccessKey: accessKey, SecretKey: secretKey}
	url, err := s.svc.Signer.PresignURL(method, req.Endpoint, req.Bucket, req.Key, creds, time.Duration(req.Expires)*time.Second)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.logActivity(r, metadata.ActionPresignIssued, "object", req.Bucket+"/"+req.Key)
	s.publishEvent(r.Context(), "PresignIssued", req.Bucket, req.Key, "", brec.EffectiveTenantID(), map[string]any{
		"actor": info.Username, "method": method, "expires_seconds": req.Expires,
		"bucket": req.Bucket, "key": req.Key, "client_ip": clientIP(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{"url": url, "expires_at": exp})
}

func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	keys, err := s.meta.ListAccessKeys()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	type safe struct {
		AccessKey      string     `json:"access_key"`
		Label          string     `json:"label"`
		Owner          string     `json:"owner,omitempty"`
		CreatedAt      time.Time  `json:"created_at"`
		ExpiresAt      *time.Time `json:"expires_at,omitempty"`
		CreatedWithMFA bool       `json:"created_with_mfa"`
	}
	var out []safe
	for _, k := range keys {
		if !auth.IsAdmin(info.Role) {
			if k.Owner != "" && k.Owner != info.Username && k.OwnerID != info.UserID {
				continue
			}
			if k.Owner == "" && k.OwnerID == "" {
				continue
			}
		}
		out = append(out, safe{AccessKey: k.AccessKey, Label: k.Label, Owner: k.Owner, CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt, CreatedWithMFA: k.CreatedWithMFA})
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": out})
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	if !s.allowDangerous(w, r, auth.ActionAccessKeyCreate, info.UserID) {
		return
	}
	var req struct {
		Label string `json:"label"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	accessKey := "AKIA" + randomHex(8)
	secretKey := randomHex(16)
	rec := metadata.AccessKeyRecord{
		AccessKey:      accessKey,
		SecretKey:      secretKey,
		Label:          req.Label,
		OwnerID:        info.UserID,
		Owner:          info.Username,
		CreatedWithMFA: s.accessKeyMFAFlag(info.UserID),
		CreatedAt:      time.Now().UTC(),
	}
	if err := s.meta.PutAccessKey(rec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.logActivity(r, metadata.ActionAccessKeyCreated, "access_key", accessKey)
	writeJSON(w, http.StatusCreated, map[string]any{
		"access_key": accessKey,
		"secret_key": secretKey,
		"label":      req.Label,
	})
}

func (s *Server) handleImportAccessKey(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	id := r.PathValue("id")
	if !s.allowDangerous(w, r, auth.ActionAccessKeyCreate, id) {
		return
	}
	user, err := s.meta.GetUser(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	var req struct {
		AccessKey string `json:"access_key"`
		SecretKey string `json:"secret_key"`
		Label     string `json:"label"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	req.AccessKey = strings.TrimSpace(req.AccessKey)
	req.SecretKey = strings.TrimSpace(req.SecretKey)
	if req.AccessKey == "" || len(req.SecretKey) < 16 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "access_key and secret_key are required"})
		return
	}
	if _, err := s.meta.GetAccessKey(req.AccessKey); err == nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "access key exists"})
		return
	}
	if req.Label == "" {
		req.Label = "minio-import"
	}
	var expires *time.Time
	if strings.TrimSpace(req.ExpiresAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(req.ExpiresAt))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "expires_at must be RFC3339"})
			return
		}
		parsed = parsed.UTC()
		expires = &parsed
	}
	rec := metadata.AccessKeyRecord{
		AccessKey:      req.AccessKey,
		SecretKey:      req.SecretKey,
		Label:          req.Label,
		OwnerID:        user.ID,
		Owner:          user.Username,
		ExpiresAt:      expires,
		CreatedWithMFA: s.accessKeyMFAFlag(info.UserID),
		CreatedAt:      time.Now().UTC(),
	}
	if err := s.meta.PutAccessKey(rec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.logActivity(r, metadata.ActionAccessKeyCreated, "access_key", req.AccessKey)
	writeJSON(w, http.StatusCreated, map[string]any{"access_key": req.AccessKey, "label": req.Label})
}

func (s *Server) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	info, _ := authFrom(r)
	accessKey := r.PathValue("accessKey")
	if accessKey == s.cfg.AccessKey {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "cannot delete bootstrap key"})
		return
	}
	rec, err := s.meta.GetAccessKey(accessKey)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	if !auth.IsAdmin(info.Role) && rec.Owner != info.Username && rec.OwnerID != info.UserID {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	if err := s.meta.DeleteAccessKey(accessKey); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	s.logActivity(r, metadata.ActionAccessKeyDeleted, "access_key", accessKey)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	if !s.canAccessBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": rec.Policy})
}

func (s *Server) handlePutPolicy(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	if !s.canWriteBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	var req struct {
		Policy string `json:"policy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if err := policy.Validate(req.Policy); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if s.effectiveSharingForRecord(rec).PublicAccessBlocked && policy.Evaluate(req.Policy, "s3:GetObject", policy.ObjectARN(bucket, "object"), "") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "public_access_blocked"})
		return
	}
	if err := s.meta.SetBucketPolicy(rec.EffectiveStorageKey(), req.Policy); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	s.logActivity(r, metadata.ActionPolicyChanged, "bucket", bucket)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetLifecycle(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	if !s.canAccessBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rec.LifecycleRules})
}

func (s *Server) handlePutLifecycle(w http.ResponseWriter, r *http.Request) {
	bucket := r.PathValue("bucket")
	info, _ := authFrom(r)
	if !s.canWriteBucket(info, bucket) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden"})
		return
	}
	rec, err := s.resolveBucketForUser(info, bucket)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	var req struct {
		Rules []metadata.LifecycleRule `json:"rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if err := s.svc.SetBucketLifecycle(rec.EffectiveStorageKey(), req.Rules); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.logActivity(r, metadata.ActionBucketUpdated, "bucket", bucket)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)[:n*2]
}

// AdminToken issues a JWT for tests.
func (s *Server) AdminToken() (string, error) {
	return s.jwt.Issue(auth.TokenInfo{
		Username: s.cfg.AdminUser,
		UserID:   "admin-bootstrap",
		Role:     auth.RoleAdministrator,
	})
}

func (s *Server) lifecycleLeader(ctx context.Context) bool {
	if s.haLeader == nil || !s.haLeader.Enabled() {
		return true
	}
	return s.haLeader.IsLeader(ctx)
}

// PruneLifecycleOnce runs one lifecycle expiration sweep (for tests).
func (s *Server) PruneLifecycleOnce(ctx context.Context) {
	s.svc.PruneExpiredOnce(ctx)
}

// PruneScheduledDeletesOnce runs one scheduled-deletion sweep (for tests).
func (s *Server) PruneScheduledDeletesOnce(ctx context.Context) {
	deleted := s.svc.PruneScheduledDeletesOnce(ctx)
	for _, obj := range deleted {
		if obj.Size > 0 {
			_ = s.meta.AddUsageBytes(0, obj.Size)
		}
		s.logActivityAs("system", "", metadata.ActionObjectDeleted, "object", obj.Bucket+"/"+obj.Key)
	}
}

// SetObjectModified backdates object metadata (for tests).
func (s *Server) SetObjectModified(bucket, key string, mod time.Time) error {
	rec, err := s.meta.GetObject(bucket, key)
	if err != nil {
		return err
	}
	rec.LastModified = mod
	return s.meta.PutObject(rec)
}
