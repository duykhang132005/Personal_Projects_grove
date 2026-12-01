package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

// newTestStore opens a fresh database in a temp folder. t.TempDir is deleted
// automatically when the test ends, and t.Cleanup closes the database first.
func newTestStore(t *testing.T) *SQLite {
	t.Helper() // failures point at the caller's line, not this helper
	s, err := OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// mustUser creates a user or fails the test.
func mustUser(t *testing.T, s *SQLite, sub string) {
	t.Helper()
	if err := s.EnsureUser(context.Background(), sub, sub+"@example.com"); err != nil {
		t.Fatalf("EnsureUser(%s): %v", sub, err)
	}
}

func rec(id, updatedAt, data string) Record {
	return Record{ID: id, UpdatedAt: updatedAt, Data: json.RawMessage(data)}
}

func ptr(s string) *string { return &s }

func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUser(t, s, "alice")

	in := Changes{
		Tasks:    []Record{rec("t1", "2026-11-30T10:00:00Z", `{"title":"Water plants"}`)},
		Projects: []Record{rec("p1", "2026-11-30T10:00:00Z", `{"name":"Home"}`)},
		Garden:   &Garden{UpdatedAt: "2026-11-30T10:00:00Z", Data: json.RawMessage(`{"xp":5}`)},
	}
	if err := s.Push(ctx, "alice", in); err != nil {
		t.Fatalf("Push: %v", err)
	}
	got, seq, err := s.Pull(ctx, "alice", 0)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if seq != 3 {
		t.Errorf("seq = %d, want 3 (one per accepted write)", seq)
	}
	if len(got.Tasks) != 1 || string(got.Tasks[0].Data) != `{"title":"Water plants"}` {
		t.Errorf("tasks = %+v", got.Tasks)
	}
	if len(got.Projects) != 1 || got.Projects[0].ID != "p1" {
		t.Errorf("projects = %+v", got.Projects)
	}
	if got.Garden == nil || string(got.Garden.Data) != `{"xp":5}` {
		t.Errorf("garden = %+v", got.Garden)
	}
}

func TestUserIsolation(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUser(t, s, "alice")
	mustUser(t, s, "bob")

	// Both users use the same task id: rows are keyed by (user_sub, id).
	if err := s.Push(ctx, "alice", Changes{Tasks: []Record{rec("t1", "2026-11-30T10:00:00Z", `{"owner":"alice"}`)}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Push(ctx, "bob", Changes{Tasks: []Record{rec("t1", "2026-11-30T09:00:00Z", `{"owner":"bob"}`)}}); err != nil {
		t.Fatal(err)
	}

	tests := []struct{ sub, want string }{
		{"alice", `{"owner":"alice"}`},
		{"bob", `{"owner":"bob"}`},
	}
	for _, tt := range tests {
		got, _, err := s.Pull(ctx, tt.sub, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Tasks) != 1 || string(got.Tasks[0].Data) != tt.want {
			t.Errorf("%s sees %+v, want only %s", tt.sub, got.Tasks, tt.want)
		}
	}
}

func TestPullSinceCursor(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUser(t, s, "alice")
	for _, r := range []Record{
		rec("a", "2026-11-30T10:00:00Z", `{}`), // seq 1
		rec("b", "2026-11-30T10:00:00Z", `{}`), // seq 2
	} {
		if err := s.Push(ctx, "alice", Changes{Tasks: []Record{r}}); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name    string
		since   int64
		wantIDs []string
	}{
		{"from start", 0, []string{"a", "b"}},
		{"after first", 1, []string{"b"}},
		{"up to date", 2, nil},
		{"cursor from the future resends all", 99, []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, seq, err := s.Pull(ctx, "alice", tt.since)
			if err != nil {
				t.Fatal(err)
			}
			if seq != 2 {
				t.Errorf("seq = %d, want 2", seq)
			}
			if len(got.Tasks) != len(tt.wantIDs) {
				t.Fatalf("got %d tasks, want %v", len(got.Tasks), tt.wantIDs)
			}
			for i, id := range tt.wantIDs {
				if got.Tasks[i].ID != id {
					t.Errorf("task[%d] = %s, want %s", i, got.Tasks[i].ID, id)
				}
			}
			if got.Garden != nil {
				t.Errorf("garden should be nil when unchanged")
			}
		})
	}
}

// TestPushLastWriteWins checks that the store really uses the merge rules:
// a losing write changes neither the data nor the cursor.
func TestPushLastWriteWins(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUser(t, s, "alice")
	push := func(r Record) {
		t.Helper()
		if err := s.Push(ctx, "alice", Changes{Tasks: []Record{r}}); err != nil {
			t.Fatalf("Push: %v", err)
		}
	}
	latest := func() (Record, int64) {
		t.Helper()
		got, seq, err := s.Pull(ctx, "alice", 0)
		if err != nil || len(got.Tasks) != 1 {
			t.Fatalf("Pull: %v %+v", err, got.Tasks)
		}
		return got.Tasks[0], seq
	}

	push(rec("t1", "2026-11-30T10:00:00Z", `{"v":1}`))
	push(rec("t1", "2026-11-30T09:00:00Z", `{"v":"older"}`)) // loses
	push(rec("t1", "2026-11-30T10:00:00Z", `{"v":"tie"}`))   // loses
	if r, seq := latest(); string(r.Data) != `{"v":1}` || seq != 1 {
		t.Fatalf("after losing writes: %s seq %d, want {\"v\":1} seq 1", r.Data, seq)
	}

	// Delete with a newer tombstone.
	push(Record{ID: "t1", UpdatedAt: "2026-11-30T11:00:00Z", DeletedAt: ptr("2026-11-30T11:00:00Z")})
	if r, _ := latest(); r.DeletedAt == nil || string(r.Data) != "null" {
		t.Fatalf("want tombstone, got %+v", r)
	}

	// Undo: an even newer upsert brings it back.
	push(rec("t1", "2026-11-30T12:00:00Z", `{"v":"restored"}`))
	if r, seq := latest(); r.DeletedAt != nil || string(r.Data) != `{"v":"restored"}` || seq != 3 {
		t.Fatalf("after undo: %+v seq %d", r, seq)
	}
}

func TestPushUnknownUser(t *testing.T) {
	s := newTestStore(t)
	err := s.Push(context.Background(), "ghost", Changes{Tasks: []Record{rec("t1", "2026-11-30T10:00:00Z", `{}`)}})
	// errors.Is looks through every layer of %w wrapping.
	if !errors.Is(err, ErrUnknownUser) {
		t.Fatalf("err = %v, want ErrUnknownUser", err)
	}
}

func TestDeleteUser(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	mustUser(t, s, "alice")
	mustUser(t, s, "bob")
	for _, sub := range []string{"alice", "bob"} {
		if err := s.Push(ctx, sub, Changes{Tasks: []Record{rec("t1", "2026-11-30T10:00:00Z", `{}`)}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteUser(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if got, seq, _ := s.Pull(ctx, "alice", 0); len(got.Tasks) != 0 || seq != 0 {
		t.Errorf("alice after delete: %d tasks, seq %d", len(got.Tasks), seq)
	}
	if got, _, _ := s.Pull(ctx, "bob", 0); len(got.Tasks) != 1 {
		t.Errorf("bob lost data: %+v", got.Tasks)
	}
}

// TestReopen makes sure migrations are skipped the second time.
func TestReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	for i := 0; i < 2; i++ {
		s, err := OpenSQLite(context.Background(), path)
		if err != nil {
			t.Fatalf("open #%d: %v", i+1, err)
		}
		s.Close()
	}
}
