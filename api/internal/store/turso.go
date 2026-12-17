package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	// Registers the pure-Go "libsql" driver. It talks to Turso over HTTP,
	// so it needs no C compiler and builds with CGO_ENABLED=0.
	"github.com/tursodatabase/libsql-client-go/libsql"
)

// DBConfig says which database to open. The zero value means a local SQLite
// file at the default path is not implied; callers fill Path themselves.
type DBConfig struct {
	Path       string // local SQLite file, used when TursoURL is empty
	TursoURL   string // TURSO_DATABASE_URL, for example libsql://grove-....turso.io
	TursoToken string // TURSO_AUTH_TOKEN, secret: never log it
}

// remoteSchemes are the URL schemes that mean "a Turso database over the network".
var remoteSchemes = map[string]bool{
	"libsql": true, "https": true, "http": true, "wss": true, "ws": true,
}

// Open picks the database from cfg and returns a ready Store:
//
//   - TursoURL empty: a local SQLite file at Path (dev and tests).
//   - TursoURL with a remote scheme: Turso, which needs TursoToken.
//   - TursoURL starting with file: (or no scheme): treated as a local file.
//
// The second return value is a short description for the startup log. It never
// contains the token.
func Open(ctx context.Context, cfg DBConfig) (*SQLite, string, error) {
	raw := strings.TrimSpace(cfg.TursoURL)
	if raw == "" {
		s, err := OpenSQLite(ctx, cfg.Path)
		return s, "local sqlite file " + cfg.Path, err
	}

	u, err := url.Parse(raw)
	if err != nil {
		// Do not wrap err: url errors quote the input, which could hold a token.
		return nil, "", errors.New("TURSO_DATABASE_URL is not a valid URL")
	}
	scheme := strings.ToLower(u.Scheme)

	switch {
	case scheme == "file" || scheme == "":
		path := strings.TrimPrefix(raw, "file:")
		path = strings.TrimPrefix(path, "//")
		if path == "" {
			return nil, "", errors.New("TURSO_DATABASE_URL is a file URL without a path")
		}
		s, err := OpenSQLite(ctx, path)
		return s, "local sqlite file " + path, err
	case !remoteSchemes[scheme]:
		return nil, "", fmt.Errorf("TURSO_DATABASE_URL has unsupported scheme %q (use libsql://)", scheme)
	}

	// A token inside the URL would end up in logs or error messages, and the
	// driver rejects it anyway. Keep it in TURSO_AUTH_TOKEN instead.
	q := u.Query()
	if q.Has("authToken") || q.Has("auth_token") || q.Has("jwt") {
		return nil, "", errors.New("put the Turso token in TURSO_AUTH_TOKEN, not in TURSO_DATABASE_URL")
	}
	token := strings.TrimSpace(cfg.TursoToken)
	if token == "" {
		return nil, "", errors.New("TURSO_DATABASE_URL is set but TURSO_AUTH_TOKEN is empty")
	}

	s, err := openTurso(ctx, u.String(), token)
	// Only the host goes in the description, never the token.
	return s, "turso " + u.Host, err
}

// openTurso connects to a remote Turso database and runs pending migrations.
//
// The local SQLite pragmas (WAL, busy_timeout, foreign_keys) are left out:
// they are settings for a local file, and Turso manages its own storage.
// DeleteUser deletes rows explicitly, so it does not depend on foreign keys.
func openTurso(ctx context.Context, dbURL, token string) (*SQLite, error) {
	// WithAuthToken passes the token as an HTTP header option instead of
	// putting it in the URL.
	connector, err := libsql.NewConnector(dbURL, libsql.WithAuthToken(token))
	if err != nil {
		return nil, fmt.Errorf("turso connector: %w", err)
	}
	db := sql.OpenDB(connector)

	s := &SQLite{db: db}
	// Ping is the first real network call, so a bad URL or token fails here.
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to turso: %w", err)
	}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
