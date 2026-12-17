// Command server runs the grove-api HTTP server.
//
// main stays tiny and calls run, which returns an error. That way every
// failure goes through one place, and run can use defer for cleanup (os.Exit
// would skip deferred calls).
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"grove-api/internal/auth"
	"grove-api/internal/httpapi"
	"grove-api/internal/store"
)

// defaultOrigin is the only origin allowed when ALLOWED_ORIGINS is unset:
// the GitHub Pages site. Local dev origins come from .env instead.
const defaultOrigin = "https://duykhang132005.github.io"

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

// config holds every setting, all read from environment variables.
type config struct {
	Host           string   // HOST, default "" (all interfaces; Render needs this)
	Port           string   // PORT, default 8080 (Render sets PORT for you)
	DatabasePath   string   // DATABASE_PATH, default grove.db
	GoogleClientID string   // GOOGLE_CLIENT_ID, your OAuth client id
	AllowedOrigins []string // ALLOWED_ORIGINS, comma separated
	TrustProxy     bool     // TRUST_PROXY, default false; set to 1 on Render
	TursoURL       string   // TURSO_DATABASE_URL, empty means use the local DATABASE_PATH file
	TursoToken     string   // TURSO_AUTH_TOKEN, secret; never log it
}

func loadConfig() config {
	return config{
		Host:           os.Getenv("HOST"),
		Port:           getenv("PORT", "8080"),
		DatabasePath:   getenv("DATABASE_PATH", "grove.db"),
		GoogleClientID: os.Getenv("GOOGLE_CLIENT_ID"),
		AllowedOrigins: splitOrigins(getenv("ALLOWED_ORIGINS", defaultOrigin)),
		TrustProxy:     parseBool(os.Getenv("TRUST_PROXY")),
		TursoURL:       strings.TrimSpace(os.Getenv("TURSO_DATABASE_URL")),
		TursoToken:     strings.TrimSpace(os.Getenv("TURSO_AUTH_TOKEN")),
	}
}

func run() error {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// A missing .env is fine (Render uses real env vars), any other error is not.
	if err := loadDotEnv(".env"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read .env: %w", err)
	}
	cfg := loadConfig()

	// ctx is cancelled on Ctrl+C (os.Interrupt) or SIGTERM (what Render sends
	// before stopping the service). Everything below watches it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// store.Open uses Turso when TURSO_DATABASE_URL is set, otherwise the
	// local SQLite file. dbDesc is safe to log: it never includes the token.
	st, dbDesc, err := store.Open(ctx, store.DBConfig{
		Path:       cfg.DatabasePath,
		TursoURL:   cfg.TursoURL,
		TursoToken: cfg.TursoToken,
	})
	if err != nil {
		return err
	}
	defer st.Close()
	logger.Info("database ready", "db", dbDesc)

	var verifier auth.Verifier = auth.DisabledVerifier{}
	if cfg.GoogleClientID == "" {
		logger.Warn("GOOGLE_CLIENT_ID is not set: sign-in is disabled, only /healthz works")
	} else if verifier, err = auth.NewGoogleVerifier(cfg.GoogleClientID); err != nil {
		return err
	}

	srv := &http.Server{
		Addr: net.JoinHostPort(cfg.Host, cfg.Port),
		Handler: httpapi.NewHandler(httpapi.Options{
			Store:          st,
			Verifier:       verifier,
			AllowedOrigins: cfg.AllowedOrigins,
			Logger:         logger,
			TrustProxy:     cfg.TrustProxy,
		}),
		// Timeouts stop slow or stuck clients from holding connections open
		// forever. The zero value means "no timeout", which is risky online.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// ListenAndServe blocks, so it runs in its own goroutine. The buffered
	// channel (size 1) lets that goroutine send its error and exit even if
	// nobody is receiving anymore.
	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", srv.Addr, "origins", cfg.AllowedOrigins, "trustProxy", cfg.TrustProxy)
		errCh <- srv.ListenAndServe()
	}()

	// select waits for whichever happens first: the server fails to start,
	// or we are asked to stop.
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}
		return nil
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	// Graceful shutdown: stop accepting new requests and give in-flight ones
	// up to 10 seconds to finish.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// getenv returns the variable's value, or def when it is unset or empty.
func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// parseBool treats "1", "true", "yes" and "on" (any case) as true and
// everything else, including unset, as false. Off is the safe default.
func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// splitOrigins turns "a, b,c/" into ["a" "b" "c"]. Browsers send origins
// without a trailing slash, so we strip one if present.
func splitOrigins(s string) []string {
	var out []string
	for _, o := range strings.Split(s, ",") {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if o != "" {
			out = append(out, o)
		}
	}
	return out
}

// loadDotEnv reads simple KEY=VALUE lines from path into the environment.
// Real environment variables win, so a stray .env never overrides settings
// on Render. Go has no built-in .env support; this small loader avoids
// adding a dependency for it.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text()) // also drops the \r of CRLF lines
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, val); err != nil {
				return fmt.Errorf("set %s: %w", key, err)
			}
		}
	}
	return sc.Err()
}
