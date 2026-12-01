// Package httpapi wires the HTTP routes and middleware for grove-api.
//
// Middleware in Go is just a function that takes an http.Handler and returns
// a new http.Handler wrapping it. Stacking them builds the request pipeline:
//
//	cors -> per-IP rate limit -> router -> auth -> per-user rate limit -> handler
package httpapi

import (
	"log/slog"
	"net/http"

	"grove-api/internal/auth"
	"grove-api/internal/store"
)

// Defaults used when an Options field is left at its zero value.
const (
	DefaultMaxBodyBytes = 1 << 20 // 1 MiB
)

var (
	DefaultIPRate   = RateConfig{PerSecond: 5, Burst: 30}
	DefaultUserRate = RateConfig{PerSecond: 1, Burst: 20}
)

// RateConfig is a token bucket: Burst requests at once, refilled at
// PerSecond tokens per second.
type RateConfig struct {
	PerSecond float64
	Burst     int
}

// Options configures NewHandler. Zero values fall back to the defaults, a
// common Go pattern that keeps call sites short.
type Options struct {
	Store          store.Store
	Verifier       auth.Verifier
	AllowedOrigins []string // exact origins, like "https://duykhang132005.github.io"
	Logger         *slog.Logger
	MaxBodyBytes   int64
	IPRate         RateConfig
	UserRate       RateConfig
	// TrustProxy reads the client IP from proxy headers (see clientIP).
	// Turn it on only behind Render's proxy; anywhere else a client could
	// fake those headers and dodge the per-IP rate limit.
	TrustProxy bool
}

// NewHandler builds the full http.Handler for the server.
func NewHandler(opts Options) http.Handler {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if opts.IPRate == (RateConfig{}) {
		opts.IPRate = DefaultIPRate
	}
	if opts.UserRate == (RateConfig{}) {
		opts.UserRate = DefaultUserRate
	}

	a := &api{store: opts.Store, log: opts.Logger, maxBody: opts.MaxBodyBytes}
	userLimits := newLimiterSet(opts.UserRate)

	// protect adds sign-in and the per-user rate limit to a handler.
	protect := func(h http.HandlerFunc) http.Handler {
		return requireAuth(opts.Verifier, opts.Logger, rateLimitByUser(userLimits, h))
	}

	// Go 1.22+ patterns: "METHOD /path". A wrong method gets 405 for free.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	mux.Handle("GET /api/sync", protect(a.getSync))
	mux.Handle("POST /api/sync", protect(a.postSync))
	mux.Handle("DELETE /api/account", protect(a.deleteAccount))

	// Wrap from the inside out. CORS is outermost so that even error
	// responses (401, 429) carry CORS headers and the browser can read them.
	var h http.Handler = mux
	h = rateLimitByIP(newLimiterSet(opts.IPRate), opts.TrustProxy, h)
	h = cors(opts.AllowedOrigins, h)
	return h
}
