package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"grove-api/internal/auth"
	"grove-api/internal/store"
)

const testOrigin = "http://localhost:5173"

// newTestHandler builds the real handler on a temp database. Tests tweak
// opts (like rate limits) before calling; unset fields get test defaults.
func newTestHandler(t *testing.T, opts Options) http.Handler {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	opts.Store = st
	if opts.Verifier == nil {
		opts.Verifier = auth.FakeVerifier{
			"token-a": {Sub: "sub-a", Email: "a@example.com"},
			"token-b": {Sub: "sub-b", Email: "b@example.com"},
		}
	}
	if opts.AllowedOrigins == nil {
		opts.AllowedOrigins = []string{testOrigin}
	}
	opts.Logger = slog.New(slog.DiscardHandler) // keep test output quiet
	return NewHandler(opts)
}

// do sends one request through h and returns the recorded response.
// httptest.NewRecorder captures the response in memory: no real network.
func do(h http.Handler, method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) syncResponse {
	t.Helper()
	var resp syncResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return resp
}

func TestHealthz(t *testing.T) {
	h := newTestHandler(t, Options{})
	rec := do(h, "GET", "/healthz", "", "", nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"ok":true}` {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestAuthMiddleware(t *testing.T) {
	h := newTestHandler(t, Options{})
	tests := []struct {
		name   string
		header string
		want   int
	}{
		{"missing header", "", http.StatusUnauthorized},
		{"wrong scheme", "Basic dXNlcjpwYXNz", http.StatusUnauthorized},
		{"empty bearer", "Bearer ", http.StatusUnauthorized},
		{"unknown token", "Bearer nope", http.StatusUnauthorized},
		{"valid token", "Bearer token-a", http.StatusOK},
		{"scheme is case-insensitive", "bearer token-a", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(h, "GET", "/api/sync", "", "", map[string]string{"Authorization": tt.header})
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d (%s)", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

func TestCORS(t *testing.T) {
	h := newTestHandler(t, Options{})
	preflight := func(origin string) map[string]string {
		return map[string]string{"Origin": origin, "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization,content-type"}
	}
	tests := []struct {
		name       string
		method     string
		headers    map[string]string
		wantStatus int
		wantACAO   string // expected Access-Control-Allow-Origin
	}{
		{"allowed origin", "GET", map[string]string{"Origin": testOrigin}, 200, testOrigin},
		{"disallowed origin", "GET", map[string]string{"Origin": "https://evil.example"}, 403, ""},
		{"no origin (curl)", "GET", nil, 200, ""},
		{"preflight allowed", "OPTIONS", preflight(testOrigin), 204, testOrigin},
		{"preflight disallowed", "OPTIONS", preflight("https://evil.example"), 403, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(h, tt.method, "/healthz", "", "", tt.headers)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != tt.wantACAO {
				t.Errorf("ACAO = %q, want %q", got, tt.wantACAO)
			}
			if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Error("credentials must never be allowed")
			}
			if tt.wantStatus == 204 {
				if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "Authorization, Content-Type" {
					t.Errorf("Allow-Headers = %q", got)
				}
			}
		})
	}
}

func TestBodyLimit(t *testing.T) {
	h := newTestHandler(t, Options{MaxBodyBytes: 1024})
	big := `{"tasks":[{"id":"t1","updatedAt":"2026-11-30T10:00:00Z","data":{"note":"` + strings.Repeat("x", 2048) + `"}}]}`
	rec := do(h, "POST", "/api/sync", "token-a", big, nil)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413 (%s)", rec.Code, rec.Body.String())
	}
}

func TestRateLimit(t *testing.T) {
	t.Run("per IP", func(t *testing.T) {
		h := newTestHandler(t, Options{IPRate: RateConfig{PerSecond: 0.001, Burst: 2}})
		for i, want := range []int{200, 200, 429} {
			if rec := do(h, "GET", "/healthz", "", "", nil); rec.Code != want {
				t.Fatalf("request %d: status %d, want %d", i+1, rec.Code, want)
			}
		}
	})
	t.Run("per user", func(t *testing.T) {
		h := newTestHandler(t, Options{UserRate: RateConfig{PerSecond: 0.001, Burst: 1}})
		steps := []struct {
			token string
			want  int
		}{
			{"token-a", 200},
			{"token-a", 429}, // a used up its bucket
			{"token-b", 200}, // b has its own bucket
		}
		for i, s := range steps {
			if rec := do(h, "GET", "/api/sync", s.token, "", nil); rec.Code != s.want {
				t.Fatalf("step %d: status %d, want %d", i+1, rec.Code, s.want)
			}
		}
	})
}

func TestSyncFlow(t *testing.T) {
	h := newTestHandler(t, Options{})

	// 1. Alice pushes a task and her garden.
	body := `{"since":0,
		"tasks":[{"id":"task_1","updatedAt":"2026-11-30T10:00:00.000Z","data":{"id":"task_1","title":"Water plants"}}],
		"projects":[],
		"garden":{"updatedAt":"2026-11-30T10:00:00.000Z","data":{"xp":10}}}`
	rec := do(h, "POST", "/api/sync", "token-a", body, nil)
	if rec.Code != 200 {
		t.Fatalf("push: %d %s", rec.Code, rec.Body.String())
	}
	resp := decode(t, rec)
	if resp.Seq != 2 || len(resp.Tasks) != 1 || resp.Garden == nil {
		t.Fatalf("push response = %+v (own winning writes come back)", resp)
	}

	// 2. Bob sees none of it.
	if resp := decode(t, do(h, "GET", "/api/sync?since=0", "token-b", "", nil)); len(resp.Tasks) != 0 || resp.Garden != nil || resp.Seq != 0 {
		t.Fatalf("bob sees %+v", resp)
	}

	// 3. Alice is up to date at seq 2.
	if resp := decode(t, do(h, "GET", "/api/sync?since=2", "token-a", "", nil)); len(resp.Tasks) != 0 || resp.Garden != nil || resp.Seq != 2 {
		t.Fatalf("alice since=2: %+v", resp)
	}

	// 4. A stale edit from another device loses; nothing new comes back.
	stale := `{"since":2,"tasks":[{"id":"task_1","updatedAt":"2026-11-30T09:00:00Z","data":{"title":"old"}}]}`
	if resp := decode(t, do(h, "POST", "/api/sync", "token-a", stale, nil)); len(resp.Tasks) != 0 || resp.Seq != 2 {
		t.Fatalf("stale push: %+v", resp)
	}

	// 5. Delete account, then the data is gone.
	if rec := do(h, "DELETE", "/api/account", "token-a", "", nil); rec.Code != 200 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if resp := decode(t, do(h, "GET", "/api/sync", "token-a", "", nil)); len(resp.Tasks) != 0 || resp.Seq != 0 {
		t.Fatalf("after delete: %+v", resp)
	}
}

func TestPostValidation(t *testing.T) {
	h := newTestHandler(t, Options{})
	const ts = `"2026-11-30T10:00:00Z"`
	tests := []struct {
		name string
		body string
	}{
		{"not JSON", `nope`},
		{"unknown field", `{"task":[]}`},
		{"two objects", `{} {}`},
		{"negative since", `{"since":-1}`},
		{"empty id", `{"tasks":[{"id":"","updatedAt":` + ts + `,"data":{}}]}`},
		{"id with space", `{"tasks":[{"id":"a b","updatedAt":` + ts + `,"data":{}}]}`},
		{"id too long", `{"tasks":[{"id":"` + strings.Repeat("a", maxIDLen+1) + `","updatedAt":` + ts + `,"data":{}}]}`},
		{"bad updatedAt", `{"tasks":[{"id":"a","updatedAt":"today","data":{}}]}`},
		{"bad deletedAt", `{"projects":[{"id":"a","updatedAt":` + ts + `,"deletedAt":"x"}]}`},
		{"data not an object", `{"tasks":[{"id":"a","updatedAt":` + ts + `,"data":[1,2]}]}`},
		{"missing data", `{"tasks":[{"id":"a","updatedAt":` + ts + `}]}`},
		{"garden data not object", `{"garden":{"updatedAt":` + ts + `,"data":5}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := do(h, "POST", "/api/sync", "token-a", tt.body, nil); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (%s)", rec.Code, rec.Body.String())
			}
		})
	}
	// A tombstone without data is fine.
	ok := `{"tasks":[{"id":"a","updatedAt":` + ts + `,"deletedAt":` + ts + `}]}`
	if rec := do(h, "POST", "/api/sync", "token-a", ok, nil); rec.Code != 200 {
		t.Errorf("tombstone without data: %d %s", rec.Code, rec.Body.String())
	}
}

func TestTooManyRecords(t *testing.T) {
	req := syncRequest{Tasks: make([]store.Record, maxRecordsPerKind+1)}
	if err := req.validate(); err == nil {
		t.Fatal("want error for too many records")
	}
}

func TestBadSinceQuery(t *testing.T) {
	h := newTestHandler(t, Options{})
	for _, q := range []string{"abc", "-5"} {
		if rec := do(h, "GET", "/api/sync?since="+q, "token-a", "", nil); rec.Code != http.StatusBadRequest {
			t.Errorf("since=%s: status %d, want 400", q, rec.Code)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	h := newTestHandler(t, Options{})
	if rec := do(h, "PUT", "/api/sync", "token-a", "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rec.Code)
	}
}

func TestClientIP(t *testing.T) {
	const peer = "10.0.0.7:41234" // like Render's load balancer
	tests := []struct {
		name    string
		trust   bool
		headers map[string][]string
		want    string
	}{
		{"off ignores headers", false, map[string][]string{"X-Forwarded-For": {"203.0.113.9"}, "Cf-Connecting-Ip": {"203.0.113.9"}}, "10.0.0.7"},
		{"on: CF-Connecting-IP", true, map[string][]string{"Cf-Connecting-Ip": {"198.51.100.10"}, "X-Forwarded-For": {"198.51.100.10, 104.23.160.178"}}, "198.51.100.10"},
		{"on: spoofed left XFF entry ignored", true, map[string][]string{"X-Forwarded-For": {"6.6.6.6, 198.51.100.10"}}, "198.51.100.10"},
		{"on: spoofed XFF with CF header uses CF", true, map[string][]string{"Cf-Connecting-Ip": {"198.51.100.10"}, "X-Forwarded-For": {"6.6.6.6,198.51.100.10, 104.23.160.178"}}, "198.51.100.10"},
		{"on: right-most of several XFF lines", true, map[string][]string{"X-Forwarded-For": {"6.6.6.6", "7.7.7.7, 198.51.100.10"}}, "198.51.100.10"},
		{"on: IPv6 normalized", true, map[string][]string{"Cf-Connecting-Ip": {"2001:DB8::1"}}, "2001:db8::1"},
		{"on: garbage CF falls to XFF", true, map[string][]string{"Cf-Connecting-Ip": {"not-an-ip"}, "X-Forwarded-For": {"198.51.100.10"}}, "198.51.100.10"},
		{"on: missing headers fall back", true, nil, "10.0.0.7"},
		{"on: garbage XFF falls back", true, map[string][]string{"X-Forwarded-For": {"198.51.100.10, garbage"}}, "10.0.0.7"},
		{"on: empty XFF falls back", true, map[string][]string{"X-Forwarded-For": {""}}, "10.0.0.7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/healthz", nil)
			r.RemoteAddr = peer
			for k, vs := range tt.headers {
				for _, v := range vs {
					r.Header.Add(k, v)
				}
			}
			if got := clientIP(r, tt.trust); got != tt.want {
				t.Errorf("clientIP = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestRateLimitTrustProxy checks the wiring end to end: with TrustProxy on,
// two visitors behind the same proxy get separate buckets, and rotating a
// fake left-most X-Forwarded-For entry does not earn a fresh bucket.
func TestRateLimitTrustProxy(t *testing.T) {
	h := newTestHandler(t, Options{IPRate: RateConfig{PerSecond: 0.001, Burst: 1}, TrustProxy: true})
	steps := []struct {
		xff  string
		want int
	}{
		{"198.51.100.10", 200},
		{"1.1.1.1, 198.51.100.10", 429}, // same visitor, fake left entry
		{"198.51.100.20", 200},          // different visitor
	}
	for i, s := range steps {
		if rec := do(h, "GET", "/healthz", "", "", map[string]string{"X-Forwarded-For": s.xff}); rec.Code != s.want {
			t.Fatalf("step %d: status %d, want %d", i+1, rec.Code, s.want)
		}
	}
}
