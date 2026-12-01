// Package store saves Grove's synced data and hands back changes by cursor.
//
// Callers depend on the Store interface, not on SQLite directly. In Go,
// interfaces are satisfied implicitly: any type with these methods is a
// Store, with no "implements" keyword. That lets tests or a future Turso
// backend swap in without the HTTP code changing at all.
package store

import (
	"context"
	"encoding/json"
	"errors"
)

// Record is one task or project. The server only reads ID, UpdatedAt and
// DeletedAt; Data is the rest of the record as raw JSON, stored untouched.
type Record struct {
	ID        string          `json:"id"`
	UpdatedAt string          `json:"updatedAt"`
	DeletedAt *string         `json:"deletedAt,omitempty"`
	Data      json.RawMessage `json:"data"`
}

// Garden is the single per-user garden blob (XP, plants, streaks).
type Garden struct {
	UpdatedAt string          `json:"updatedAt"`
	Data      json.RawMessage `json:"data"`
}

// Changes is a batch of records going in either direction. Garden is a
// pointer so "no garden change" (nil) is different from an empty garden.
type Changes struct {
	Tasks    []Record `json:"tasks"`
	Projects []Record `json:"projects"`
	Garden   *Garden  `json:"garden,omitempty"`
}

// ErrUnknownUser means Push was called before EnsureUser. Callers can test
// for it with errors.Is even after other code has wrapped it.
var ErrUnknownUser = errors.New("store: unknown user")

// Store is everything the HTTP layer needs from storage. Every method takes
// a context.Context first, the Go convention, so a cancelled request (the
// browser went away, or the server is shutting down) also stops its query.
type Store interface {
	// EnsureUser creates the user row on first sign-in and refreshes the email.
	EnsureUser(ctx context.Context, sub, email string) error
	// Push applies incoming changes with last-write-wins rules.
	Push(ctx context.Context, sub string, in Changes) error
	// Pull returns everything that changed after the since cursor, plus the
	// newest cursor to send next time.
	Pull(ctx context.Context, sub string, since int64) (Changes, int64, error)
	// DeleteUser wipes every row that belongs to the user.
	DeleteUser(ctx context.Context, sub string) error
	// Close releases the database.
	Close() error
}
