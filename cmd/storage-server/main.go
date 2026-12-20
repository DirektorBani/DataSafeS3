package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/DirektorBani/datasafe/internal/api"
	"github.com/DirektorBani/datasafe/internal/metadata"
	_ "github.com/DirektorBani/datasafe/internal/metadata/postgres"
	"github.com/DirektorBani/datasafe/internal/observability"
	"github.com/DirektorBani/datasafe/internal/security"
	"github.com/DirektorBani/datasafe/internal/security/fieldenc"
	"github.com/DirektorBani/datasafe/internal/tlsconfig"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate-boltdb" {
		if err := runMigrateBolt(os.Args[2:]); err != nil {
			slog.Error("migrate-boltdb failed", "err", err)
			os.Exit(1)
		}
		return
	}

	addr := envOr("STORAGE_ADDR", ":9000")
	logLevel := envOr("STORAGE_LOG_LEVEL", "info")
	dataDir := envOr("STORAGE_DATA_DIR", "./data")
	region := envOr("STORAGE_REGION", "us-east-1")
	accessKey := envOr("STORAGE_ACCESS_KEY", "datasafe")
	secretKey := envOr("STORAGE_SECRET_KEY", "datasafesecret")
	adminUser := envOr("STORAGE_ADMIN_USER", "admin")
	adminPassword := envOr("STORAGE_ADMIN_PASSWORD", "admin")
	jwtSecret := envOr("STORAGE_JWT_SECRET", "datasafe-jwt-secret")
	sseKey := envOr("STORAGE_SSE_MASTER_KEY", "")

	logger := observability.NewJSONLogger(observability.LoggerOptions{Level: logLevel})
	slog.SetDefault(logger)
	security.ValidateStartupSecrets(logger)

	tlsCfg, err := tlsconfig.LoadFromEnv(dataDir)
	if err != nil {
		logger.Error("tls config", "err", err)
		os.Exit(1)
	}
	tlsMgr := tlsconfig.New(tlsCfg, logger)

	fieldEnc, err := fieldenc.NewFromEnv()
	if err != nil {
		logger.Error("field encryption config", "err", err)
		os.Exit(1)
	}

	metaCfg := metadata.ConfigFromEnv(dataDir)
	logger.Info("metadata backend", "backend", metaCfg.Backend)
	if strings.TrimSpace(os.Getenv("STORAGE_KMS_PROVIDER")) == "vault-transit" {
		logger.Info("kms", "provider", "vault-transit", "address_set", strings.TrimSpace(os.Getenv("STORAGE_KMS_VAULT_ADDR")) != "")
	}

	srv, err := api.NewServer(api.Config{
		DataDir:         dataDir,
		Region:          region,
		AccessKey:       accessKey,
		SecretKey:       secretKey,
		AdminUser:       adminUser,
		AdminPassword:   adminPassword,
		JWTSecret:       jwtSecret,
		Metadata:        metaCfg,
		SSEMasterKey:    sseKey,
		FieldEncryption: fieldEnc,
		TLSStatus:       tlsMgr.Status,
	})
	if err != nil {
		logger.Error("failed to start server", "err", err)
		os.Exit(1)
	}
	defer srv.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := tlsMgr.Start(ctx); err != nil {
		logger.Error("tls start", "err", err)
		os.Exit(1)
	}
	defer tlsMgr.Close()
	srv.StartBackground(ctx)

	handler := tlsconfig.AttachIdentity(withRequestLogging(logger, observability.MetricsMiddleware(srv.Handler())))

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig:         tlsMgr.TLSConfig(),
	}

	go func() {
		logger.Info("http server listening",
			"addr", addr,
			"tls", tlsMgr.Enabled(),
			"tls_mode", tlsCfg.Mode,
			"data_dir", dataDir,
			"region", region,
			"admin_user", adminUser,
			"metadata_backend", metaCfg.Backend,
		)
		if err := tlsconfig.ListenAndServe(httpSrv, tlsMgr); err != nil && err != http.ErrServerClosed {
			logger.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()

	var consoleSrv *http.Server
	if tlsCfg.ConsoleEnabled() {
		consoleHandler := tlsconfig.ConsoleHandler(handler, tlsCfg.ConsoleDir)
		consoleSrv = &http.Server{
			Addr:              tlsCfg.ConsoleAddr,
			Handler:           consoleHandler,
			ReadHeaderTimeout: 5 * time.Second,
			TLSConfig:         tlsMgr.TLSConfig(),
		}
		go func() {
			logger.Info("console/admin listener",
				"addr", tlsCfg.ConsoleAddr,
				"tls", tlsMgr.Enabled() && tlsCfg.ConsoleTLS,
				"static_dir", tlsCfg.ConsoleDir,
			)
			var serveErr error
			if tlsMgr.Enabled() && tlsCfg.ConsoleTLS {
				serveErr = tlsconfig.ListenAndServe(consoleSrv, tlsMgr)
			} else {
				serveErr = consoleSrv.ListenAndServe()
			}
			if serveErr != nil && serveErr != http.ErrServerClosed {
				logger.Error("console listener", "err", serveErr)
				os.Exit(1)
			}
		}()
	}

	var internalSrv *http.Server
	if internalAddr := api.InternalAddr(); internalAddr != "" {
		internalSrv = &http.Server{
			Addr:              internalAddr,
			Handler:           srv.InternalHandler(),
			ReadHeaderTimeout: 5 * time.Second,
		}
		go func() {
			logger.Info("internal peer listener", "addr", internalAddr)
			if err := internalSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				logger.Error("internal peer listener", "err", err)
				os.Exit(1)
			}
		}()
	}

	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			if !tlsMgr.Enabled() {
				continue
			}
			if err := tlsMgr.Reload(); err != nil {
				logger.Error("tls SIGHUP reload", "err", err)
				continue
			}
			logger.Info("tls certificates reloaded after SIGHUP")
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	logger.Info("shutting down")
	_ = httpSrv.Shutdown(shutdownCtx)
	if consoleSrv != nil {
		_ = consoleSrv.Shutdown(shutdownCtx)
	}
	if internalSrv != nil {
		_ = internalSrv.Shutdown(shutdownCtx)
	}
}

func withRequestLogging(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(ww, r)
		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote", r.RemoteAddr,
		}
		if id, ok := tlsconfig.IdentityFromRequest(r); ok {
			attrs = append(attrs, "client_cert_cn", id.CommonName, "client_cert_san", strings.Join(id.SANs(), ","))
		}
		logger.Info("request", attrs...)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(statusCode int) {
	w.status = statusCode
	w.ResponseWriter.WriteHeader(statusCode)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
