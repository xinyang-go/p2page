// Command p2page-server is the public control plane, dashboard and signaling
// server for p2page. Application traffic never flows through this process.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"p2page/internal/protocol"
	"p2page/internal/server"
	"p2page/internal/store"
)

var version = "1.0.0"

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func main() {
	var (
		showVersion = flag.Bool("version", false, "print version and exit")
		listen      = flag.String("listen", envOr("P2PAGE_LISTEN", "127.0.0.1:8000"), "HTTP listen address")
		domain      = flag.String("domain", envOr("P2PAGE_DOMAIN", ""), "base domain, e.g. example.com; apps are served at <app>-<user>.<domain> (required)")
		scheme      = flag.String("public-scheme", envOr("P2PAGE_PUBLIC_SCHEME", "https"), "public URL scheme (http or https)")
		publicPort  = flag.String("public-port", envOr("P2PAGE_PUBLIC_PORT", ""), "optional public port for non-default deployments")
		dataDir     = flag.String("data-dir", envOr("P2PAGE_DATA_DIR", "./data"), "directory for the SQLite database")
		adminUser   = flag.String("admin-username", envOr("P2PAGE_ADMIN_USERNAME", "admin"), "initial administrator username")
		adminPass   = flag.String("admin-password", envOr("P2PAGE_ADMIN_PASSWORD", ""), "initial administrator password (empty = generate random)")
		adminName   = flag.String("admin-display-name", envOr("P2PAGE_ADMIN_DISPLAY_NAME", "Administrator"), "initial administrator display name")
		logLevel    = flag.String("log-level", envOr("P2PAGE_LOG_LEVEL", "info"), "log level: debug, info, warn, error")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println("p2page-server", version)
		return
	}
	if strings.TrimSpace(*domain) == "" {
		fmt.Fprintln(os.Stderr, "error: --domain (or P2PAGE_DOMAIN) is required")
		os.Exit(2)
	}
	cfg := server.Config{
		Listen:           *listen,
		Domain:           *domain,
		PublicScheme:     *scheme,
		PublicPort:       *publicPort,
		DataDir:          *dataDir,
		AdminUsername:    *adminUser,
		AdminPassword:    *adminPass,
		AdminDisplayName: *adminName,
		Version:          version,
	}
	if err := cfg.Normalize(); err != nil {
		fmt.Fprintln(os.Stderr, "configuration error:", err)
		os.Exit(2)
	}
	if raw := strings.TrimSpace(os.Getenv("P2PAGE_BUILTIN_ICE")); raw != "" {
		var list []protocol.IceServer
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			fmt.Fprintln(os.Stderr, "invalid P2PAGE_BUILTIN_ICE JSON:", err)
			os.Exit(2)
		}
		normalized, err := protocol.NormalizeICEServers(list)
		if err != nil {
			fmt.Fprintln(os.Stderr, "invalid P2PAGE_BUILTIN_ICE:", err)
			os.Exit(2)
		}
		if len(normalized) > 0 {
			cfg.BuiltinICE = normalized
		}
	}
	level := slog.LevelInfo
	switch strings.ToLower(*logLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		logger.Error("cannot create data directory", "error", err)
		os.Exit(1)
	}
	dbPath := filepath.Join(cfg.DataDir, "p2page.db")
	st, err := store.Open(dbPath)
	if err != nil {
		logger.Error("cannot open database", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	username, password, created, err := server.EnsureInitialAdmin(ctx, cfg, st)
	cancel()
	if err != nil {
		logger.Error("cannot bootstrap administrator", "error", err)
		os.Exit(1)
	}
	if created {
		if cfg.AdminPassword == "" {
			logger.Warn("initial administrator account created; save these credentials now",
				"username", username, "password", password)
		} else {
			logger.Info("initial administrator account created from configured password", "username", username)
		}
	}

	app, err := server.New(cfg, st, logger)
	if err != nil {
		logger.Error("cannot initialise server", "error", err)
		os.Exit(1)
	}
	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	stopBackground := make(chan struct{})
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = st.PurgeExpiredSessions(c, time.Now().Unix())
				cancel()
			case <-stopBackground:
				return
			}
		}
	}()

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("p2page-server listening", "addr", cfg.Listen, "domain", cfg.Domain, "public_url", cfg.PublicURL(), "version", version)
		err := httpSrv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case sig := <-sigCh:
		logger.Info("shutting down", "signal", sig.String())
	case err := <-serveErr:
		if err != nil {
			logger.Error("http server error", "error", err)
			os.Exit(1)
		}
	}
	close(stopBackground)
	app.Shutdown()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("graceful shutdown timed out", "error", err)
		_ = httpSrv.Close()
	}
}
