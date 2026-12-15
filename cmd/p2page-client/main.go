// Command p2page-client connects to a p2page server using only the server URL
// and a client access token, then exposes configured upstream apps to browsers
// over WebRTC data channels.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"p2page/internal/client"
)

var version = "1.0.0"

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func main() {
	var (
		showVersion = flag.Bool("version", false, "print version and exit")
		serverURL   = flag.String("server", envOr("P2PAGE_SERVER", ""), "public p2page server URL, e.g. https://example.com")
		token       = flag.String("token", envOr("P2PAGE_TOKEN", ""), "client access token from the dashboard")
		logLevel    = flag.String("log-level", envOr("P2PAGE_LOG_LEVEL", "info"), "log level: debug, info, warn, error")
	)
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "p2page-client %s\n\n", version)
		fmt.Fprintf(flag.CommandLine.Output(), "Usage:\n  p2page-client --server https://example.com --token p2p_xxx\n\n")
		fmt.Fprintf(flag.CommandLine.Output(), "Environment variables P2PAGE_SERVER and P2PAGE_TOKEN can be used instead of flags.\n\nOptions:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("p2page-client", version)
		return
	}
	if strings.TrimSpace(*serverURL) == "" || strings.TrimSpace(*token) == "" {
		flag.Usage()
		fmt.Fprintln(os.Stderr, "\nerror: --server and --token are required")
		os.Exit(2)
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

	cfg := client.Config{
		ServerURL:                  *serverURL,
		Token:                      *token,
		Version:                    version,
		ServerInsecureSkipVerify:   envBool("P2PAGE_CLIENT_INSECURE_SERVER"),
		UpstreamInsecureSkipVerify: envBool("P2PAGE_CLIENT_INSECURE_UPSTREAM"),
	}
	agent, err := client.New(cfg, logger)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logger.Info("starting p2page-client", "server", *serverURL, "version", version)
	if err := agent.Run(ctx); err != nil {
		logger.Error("client stopped with error", "error", err)
		os.Exit(1)
	}
	logger.Info("p2page-client stopped")
}
