package httpapi

import (
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"grove-api/internal/auth"
)

// cors allows browser calls only from the exact origins listed. Requests
// with no Origin header (curl, Render health checks) pass through, since
// CORS is a browser rule. A browser call from any other origin gets 403.
// No credentials (cookies) are allowed; the app sends a bearer token instead.
func cors(allowed []string, next http.Handler) http.Handler {
	// A map gives O(1) "is this allowed?" lookups. struct{} values take no memory.
	ok := make(map[string]struct{}, len(allowed))
	for _, o := range allowed {
		ok[o] = struct{}{}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		// Tell caches the response depends on Origin, so they never hand one
		// site's response to another.
		w.Header().Add("Vary", "Origin")
		if _, allowedOrigin := ok[origin]; !allowedOrigin {
			writeError(w, http.StatusForbidden, "origin not allowed")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)

		// A preflight is an OPTIONS request the browser sends first to ask
		// "may I send this method and these headers?". Answer it here.
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h := w.Header()
			h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600") // browser may cache this answer for 10 min
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireAuth checks "Authorization: Bearer <token>" with v and puts the
// Identity in the request context for the handler. Any failure is 401.
func requireAuth(v auth.Verifier, log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r.Header.Get("Authorization"))
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		id, err := v.Verify(r.Context(), token)
		if err != nil {
			log.Debug("token rejected", "err", err) // never log the token itself
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "invalid token")
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
	})
}

// bearerToken pulls the token out of an Authorization header value.
func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// limiterSet keeps one token-bucket limiter per key (an IP or a user sub).
//
// It lives in memory only, so limits reset when the server restarts (and
// on Render, when it wakes from sleep). That is fine for abuse protection on
// a small app. A sync.Mutex guards the map because handlers run on many
// goroutines at once, and Go maps are not safe for concurrent writes.
type limiterSet struct {
	mu        sync.Mutex
	limit     rate.Limit
	burst     int
	entries   map[string]*limiterEntry
	lastSweep time.Time
}

type limiterEntry struct {
	lim      *rate.Limiter
	lastSeen time.Time
}

func newLimiterSet(rc RateConfig) *limiterSet {
	return &limiterSet{
		limit:   rate.Limit(rc.PerSecond),
		burst:   rc.Burst,
		entries: make(map[string]*limiterEntry),
	}
}

// allow reports whether key may make a request right now.
func (s *limiterSet) allow(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	// Every minute, forget keys idle for 10 minutes so the map cannot grow
	// forever. Doing it here avoids a background goroutine.
	if now.Sub(s.lastSweep) > time.Minute {
		for k, e := range s.entries {
			if now.Sub(e.lastSeen) > 10*time.Minute {
				delete(s.entries, k)
			}
		}
		s.lastSweep = now
	}
	e, ok := s.entries[key]
	if !ok {
		e = &limiterEntry{lim: rate.NewLimiter(s.limit, s.burst)}
		s.entries[key] = e
	}
	e.lastSeen = now
	return e.lim.Allow()
}

func tooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	writeError(w, http.StatusTooManyRequests, "too many requests")
}

// rateLimitByIP limits every request by client IP, before any auth work.
func rateLimitByIP(s *limiterSet, trustProxy bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.allow(clientIP(r, trustProxy)) {
			tooMany(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// rateLimitByUser limits signed-in requests by Google sub. It must run after
// requireAuth, which puts the Identity in the context.
func rateLimitByUser(s *limiterSet, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := auth.FromContext(r.Context())
		if !s.allow(id.Sub) {
			tooMany(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP returns the IP address used as the per-IP rate limit key.
//
// With trustProxy off (the default, and right for local runs) it is the TCP
// peer from RemoteAddr.
//
// With trustProxy on (behind Render), RemoteAddr is Render's load balancer,
// shared by every visitor, so we read headers instead, in this order:
//
//  1. CF-Connecting-IP. Render's edge is Cloudflare, which sets this to the
//     real visitor and rejects requests that try to send their own.
//  2. The right-most X-Forwarded-For entry. Proxies append to this header,
//     so the right-most entry was written by a proxy, not the client. It may
//     be a Cloudflare edge address rather than the visitor, which only makes
//     the bucket coarser. Never use the left-most entry: Render keeps
//     whatever the client sent there, so it can be faked.
//  3. RemoteAddr, if both headers are missing or do not hold a valid IP.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if ip, ok := parseIP(r.Header.Get("CF-Connecting-IP")); ok {
			return ip
		}
		// A request can carry several X-Forwarded-For lines; Values returns
		// them all, and the last value of the last line is the right-most.
		if vals := r.Header.Values("X-Forwarded-For"); len(vals) > 0 {
			parts := strings.Split(vals[len(vals)-1], ",")
			if ip, ok := parseIP(parts[len(parts)-1]); ok {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// parseIP trims s and reports whether it is a valid IPv4 or IPv6 address.
// It returns the normalized form, so "2001:DB8::1" and "2001:db8::1" share
// one bucket.
func parseIP(s string) (string, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return "", false
	}
	return addr.Unmap().String(), true
}
