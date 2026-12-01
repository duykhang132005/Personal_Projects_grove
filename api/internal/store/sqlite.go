package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"time"

	"grove-api/internal/merge"

	// The blank import (_) runs the package's init function, which registers
	// a driver named "sqlite" with database/sql. modernc.org/sqlite is pure
	// Go, so it builds on Windows ARM64 without a C compiler (no cgo).
	_ "modernc.org/sqlite"
)

// migrationFS holds the .sql files, compiled into the binary by go:embed,
// so the server never needs the migrations folder next to it at runtime.
//
//go:embed migrations/*.sql
var migrationFS embed.FS

// SQLite is the Store backed by a single SQLite file.
//
// All queries use plain database/sql with standard SQL, so moving to Turso
// later should mostly mean opening a libSQL driver in OpenSQLite instead
// (for example github.com/tursodatabase/libsql-client-go with a libsql://
// URL). The query code below would stay the same.
type SQLite struct {
	db *sql.DB
}

// This line is a compile-time check that *SQLite satisfies Store. If a
// method is missing or has the wrong signature, the build fails here with
// a clear message instead of somewhere far away.
var _ Store = (*SQLite)(nil)

// OpenSQLite opens (or creates) the database file at path and runs any
// migrations that have not been applied yet.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	// _pragma values run on every new connection:
	//   busy_timeout waits up to 5s instead of failing when the file is locked,
	//   journal_mode(WAL) lets reads happen while a write is in progress,
	//   foreign_keys(1) turns on the REFERENCES checks in the schema.
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	// SQLite allows one writer at a time. One shared connection keeps things
	// simple and avoids "database is locked" errors; it is plenty for a
	// personal app. (Turso handles concurrency on its side.)
	db.SetMaxOpenConns(1)

	s := &SQLite{db: db}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *SQLite) Close() error { return s.db.Close() }

// migrate applies each embedded migrations/NNN_name.sql file once, in name
// order, and records it in schema_migrations so restarts skip it.
func (s *SQLite) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(names) // 001_, 002_, ... so they run in order

	for _, name := range names {
		var done int
		if err := s.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM schema_migrations WHERE name = ?`, name).Scan(&done); err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if done > 0 {
			continue
		}
		body, err := migrationFS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		err = s.withTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(body)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx,
				`INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)`, name, now())
			return err
		})
		if err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
	}
	return nil
}

// withTx runs fn inside a transaction: commit if fn returns nil, roll back
// otherwise. Passing a function in keeps the begin/commit/rollback dance in
// one place.
func (s *SQLite) withTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// defer runs when withTx returns. After a successful Commit, Rollback is
	// a harmless no-op, so this one line covers every error path.
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// EnsureUser inserts the user on first sign-in, or refreshes their email.
func (s *SQLite) EnsureUser(ctx context.Context, sub, email string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (sub, email, created_at) VALUES (?, ?, ?)
		ON CONFLICT (sub) DO UPDATE SET email = excluded.email`,
		sub, email, now())
	if err != nil {
		return fmt.Errorf("ensure user: %w", err)
	}
	return nil
}

// Push applies every incoming record in one transaction, so a batch is all
// or nothing: a bad record never leaves half a sync saved.
func (s *SQLite) Push(ctx context.Context, sub string, in Changes) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		for _, r := range in.Tasks {
			if err := applyRecord(ctx, tx, tableTasks, sub, r); err != nil {
				return fmt.Errorf("task %q: %w", r.ID, err)
			}
		}
		for _, r := range in.Projects {
			if err := applyRecord(ctx, tx, tableProjects, sub, r); err != nil {
				return fmt.Errorf("project %q: %w", r.ID, err)
			}
		}
		if in.Garden != nil {
			if err := applyGarden(ctx, tx, sub, *in.Garden); err != nil {
				return fmt.Errorf("garden: %w", err)
			}
		}
		return nil
	})
}

// Table names cannot be SQL "?" parameters, so they are built into the query
// text. That is only safe because these two constants are the only values
// ever used; user input never reaches a table name.
const (
	tableTasks    = "tasks"
	tableProjects = "projects"
)

// applyRecord loads the server's version of one record, asks merge whether
// the incoming one wins, and saves it with a fresh seq if so.
func applyRecord(ctx context.Context, tx *sql.Tx, table, sub string, r Record) error {
	var (
		cur     merge.Version
		deleted sql.NullString // NullString can hold a SQL NULL, unlike plain string
		server  *merge.Version
	)
	err := tx.QueryRowContext(ctx,
		`SELECT updated_at, deleted_at FROM `+table+` WHERE user_sub = ? AND id = ?`,
		sub, r.ID).Scan(&cur.UpdatedAt, &deleted)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// First time the server sees this id; server stays nil.
	case err != nil:
		return fmt.Errorf("load: %w", err)
	default:
		if deleted.Valid {
			cur.DeletedAt = &deleted.String
		}
		server = &cur
	}

	wins, err := merge.IncomingWins(server, merge.Version{UpdatedAt: r.UpdatedAt, DeletedAt: r.DeletedAt})
	if err != nil {
		return err
	}
	if !wins {
		return nil // server copy is newer or equal; keep it
	}

	seq, err := nextSeq(ctx, tx, sub)
	if err != nil {
		return err
	}
	data := r.Data
	if len(data) == 0 {
		data = json.RawMessage("null") // tombstones may arrive without data
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO `+table+` (user_sub, id, data, updated_at, deleted_at, seq)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_sub, id) DO UPDATE SET
			data = excluded.data,
			updated_at = excluded.updated_at,
			deleted_at = excluded.deleted_at,
			seq = excluded.seq`,
		sub, r.ID, string(data), r.UpdatedAt, nullString(r.DeletedAt), seq)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}
	return nil
}

// applyGarden is applyRecord for the single garden row (no tombstones).
func applyGarden(ctx context.Context, tx *sql.Tx, sub string, g Garden) error {
	var cur merge.Version
	var server *merge.Version
	err := tx.QueryRowContext(ctx,
		`SELECT updated_at FROM garden WHERE user_sub = ?`, sub).Scan(&cur.UpdatedAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return fmt.Errorf("load: %w", err)
	default:
		server = &cur
	}
	wins, err := merge.IncomingWins(server, merge.Version{UpdatedAt: g.UpdatedAt})
	if err != nil || !wins {
		return err
	}
	seq, err := nextSeq(ctx, tx, sub)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO garden (user_sub, data, updated_at, seq) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_sub) DO UPDATE SET
			data = excluded.data, updated_at = excluded.updated_at, seq = excluded.seq`,
		sub, string(g.Data), g.UpdatedAt, seq)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}
	return nil
}

// nextSeq bumps the user's change counter and returns the new value. It runs
// inside the caller's transaction, so two syncs can never get the same seq.
func nextSeq(ctx context.Context, tx *sql.Tx, sub string) (int64, error) {
	var seq int64
	err := tx.QueryRowContext(ctx,
		`UPDATE users SET seq = seq + 1 WHERE sub = ? RETURNING seq`, sub).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrUnknownUser
	}
	if err != nil {
		return 0, fmt.Errorf("next seq: %w", err)
	}
	return seq, nil
}

// Pull returns every record with seq > since, and the user's current seq.
// It reads inside one transaction so the records and the returned cursor
// come from the same snapshot.
func (s *SQLite) Pull(ctx context.Context, sub string, since int64) (Changes, int64, error) {
	// Non-nil empty slices encode as [] in JSON instead of null, which is
	// friendlier for the JavaScript side.
	out := Changes{Tasks: []Record{}, Projects: []Record{}}
	var seq int64

	err := s.withTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT seq FROM users WHERE sub = ?`, sub).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // unknown user: nothing to send, cursor 0
		}
		if err != nil {
			return fmt.Errorf("load seq: %w", err)
		}
		// A cursor from the future means the server was reset (for example
		// after DELETE /api/account). Send everything so the client catches up.
		if since > seq {
			since = 0
		}
		if out.Tasks, err = pullRecords(ctx, tx, tableTasks, sub, since); err != nil {
			return err
		}
		if out.Projects, err = pullRecords(ctx, tx, tableProjects, sub, since); err != nil {
			return err
		}
		var g Garden
		var data string
		err = tx.QueryRowContext(ctx,
			`SELECT data, updated_at FROM garden WHERE user_sub = ? AND seq > ?`,
			sub, since).Scan(&data, &g.UpdatedAt)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			// garden unchanged since the cursor
		case err != nil:
			return fmt.Errorf("load garden: %w", err)
		default:
			g.Data = json.RawMessage(data)
			out.Garden = &g
		}
		return nil
	})
	if err != nil {
		return Changes{}, 0, err
	}
	return out, seq, nil
}

func pullRecords(ctx context.Context, tx *sql.Tx, table, sub string, since int64) ([]Record, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, data, updated_at, deleted_at FROM `+table+`
		 WHERE user_sub = ? AND seq > ? ORDER BY seq`, sub, since)
	if err != nil {
		return nil, fmt.Errorf("query %s: %w", table, err)
	}
	defer rows.Close() // always close rows, or the connection stays busy

	recs := []Record{}
	for rows.Next() {
		var (
			r       Record
			data    string
			deleted sql.NullString
		)
		if err := rows.Scan(&r.ID, &data, &r.UpdatedAt, &deleted); err != nil {
			return nil, fmt.Errorf("scan %s: %w", table, err)
		}
		r.Data = json.RawMessage(data)
		if deleted.Valid {
			r.DeletedAt = &deleted.String
		}
		recs = append(recs, r)
	}
	// rows.Err reports an error that stopped the loop early.
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate %s: %w", table, err)
	}
	return recs, nil
}

// DeleteUser removes every row for sub. The explicit deletes do not rely on
// ON DELETE CASCADE, so they work even where foreign keys are switched off.
func (s *SQLite) DeleteUser(ctx context.Context, sub string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM tasks WHERE user_sub = ?`,
			`DELETE FROM projects WHERE user_sub = ?`,
			`DELETE FROM garden WHERE user_sub = ?`,
			`DELETE FROM users WHERE sub = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, sub); err != nil {
				return fmt.Errorf("delete user: %w", err)
			}
		}
		return nil
	})
}

// nullString turns a *string into a value database/sql stores as NULL when nil.
func nullString(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}

// now is the current UTC time in RFC 3339, used for created_at columns.
func now() string { return time.Now().UTC().Format(time.RFC3339) }
