// Package merge holds the last-write-wins (LWW) rules Grove uses to sync.
//
// Everything here is a "pure" function: it only looks at its arguments and
// returns a result, with no database or network access. That keeps the rules
// easy to read and easy to test with plain table tests, and the store package
// can call them inside a database transaction without side effects.
//
// The package is called "merge" rather than "sync" so it never shadows the
// standard library's sync package in files that import both.
package merge

import (
	"fmt"
	"time"
)

// Version is the only part of a record that LWW cares about. The server
// treats the rest of a record as an opaque JSON blob it never looks inside.
type Version struct {
	UpdatedAt string  // RFC 3339 timestamp, for example "2026-11-30T21:00:00.000Z"
	DeletedAt *string // nil means "not deleted"; non-nil marks a tombstone
}

// ParseTime parses an RFC 3339 timestamp. time.RFC3339Nano also accepts
// timestamps without fractional seconds, so both "2026-11-30T21:00:00Z" and
// JavaScript's toISOString() output "2026-11-30T21:00:00.123Z" work.
func ParseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		// %w wraps the original error: we add context in front, and callers
		// can still inspect the cause with errors.Is or errors.As.
		return time.Time{}, fmt.Errorf("parse timestamp %q: %w", s, err)
	}
	return t, nil
}

// Effective returns the moment a version "happened": the later of UpdatedAt
// and DeletedAt. Grove should bump updatedAt when it deletes something, but
// taking the later of the two means a tombstone still counts as the newest
// change even if a client forgets to.
func Effective(v Version) (time.Time, error) {
	updated, err := ParseTime(v.UpdatedAt)
	if err != nil {
		return time.Time{}, err
	}
	if v.DeletedAt == nil {
		return updated, nil
	}
	deleted, err := ParseTime(*v.DeletedAt)
	if err != nil {
		return time.Time{}, err
	}
	if deleted.After(updated) {
		return deleted, nil
	}
	return updated, nil
}

// IncomingWins reports whether an incoming write should replace the server's
// copy of a record.
//
//   - server == nil: the server has never seen this record, so incoming wins.
//   - incoming is strictly newer: incoming wins.
//   - equal or older: the server copy stays. Ties keep the server so that
//     sending the same write twice is harmless (the write is "idempotent").
//
// Times are compared as instants, not as strings, so "15:00:00Z" and
// "10:00:00-05:00" count as the same moment.
func IncomingWins(server *Version, incoming Version) (bool, error) {
	in, err := Effective(incoming)
	if err != nil {
		return false, fmt.Errorf("incoming: %w", err)
	}
	if server == nil {
		return true, nil
	}
	cur, err := Effective(*server)
	if err != nil {
		return false, fmt.Errorf("server: %w", err)
	}
	return in.After(cur), nil
}
