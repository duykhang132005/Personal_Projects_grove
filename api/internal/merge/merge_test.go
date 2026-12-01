package merge

import "testing"

// ptr returns a pointer to s. Handy for filling *string fields in test tables.
func ptr(s string) *string { return &s }

// TestIncomingWins is a "table-driven test", the most common Go testing
// style: each row is one case, and the loop runs every row as a named subtest
// with t.Run. Adding a case is one new line in the table.
func TestIncomingWins(t *testing.T) {
	const (
		t1 = "2026-11-30T10:00:00Z"
		t2 = "2026-11-30T11:00:00Z"
	)
	tests := []struct {
		name     string
		server   *Version
		incoming Version
		want     bool
		wantErr  bool
	}{
		{name: "new record always wins", server: nil, incoming: Version{UpdatedAt: t1}, want: true},
		{name: "newer wins", server: &Version{UpdatedAt: t1}, incoming: Version{UpdatedAt: t2}, want: true},
		{name: "older loses", server: &Version{UpdatedAt: t2}, incoming: Version{UpdatedAt: t1}, want: false},
		{name: "tie keeps server", server: &Version{UpdatedAt: t1}, incoming: Version{UpdatedAt: t1}, want: false},
		{name: "tie across time zones keeps server", server: &Version{UpdatedAt: "2026-11-30T15:00:00Z"}, incoming: Version{UpdatedAt: "2026-11-30T10:00:00-05:00"}, want: false},
		{name: "one millisecond newer wins", server: &Version{UpdatedAt: "2026-11-30T10:00:00.000Z"}, incoming: Version{UpdatedAt: "2026-11-30T10:00:00.001Z"}, want: true},
		{name: "newer tombstone wins", server: &Version{UpdatedAt: t1}, incoming: Version{UpdatedAt: t2, DeletedAt: ptr(t2)}, want: true},
		{name: "older tombstone loses", server: &Version{UpdatedAt: t2}, incoming: Version{UpdatedAt: t1, DeletedAt: ptr(t1)}, want: false},
		{name: "tombstone counts by its deletedAt", server: &Version{UpdatedAt: "2026-11-30T10:30:00Z"}, incoming: Version{UpdatedAt: t1, DeletedAt: ptr(t2)}, want: true},
		{name: "undo after delete: newer upsert beats tombstone", server: &Version{UpdatedAt: t1, DeletedAt: ptr(t1)}, incoming: Version{UpdatedAt: t2}, want: true},
		{name: "stale upsert cannot bring back a deleted record", server: &Version{UpdatedAt: t2, DeletedAt: ptr(t2)}, incoming: Version{UpdatedAt: t1}, want: false},
		{name: "garden: newer wins", server: &Version{UpdatedAt: t1}, incoming: Version{UpdatedAt: t2}, want: true},
		{name: "garden: tie keeps server", server: &Version{UpdatedAt: t2}, incoming: Version{UpdatedAt: t2}, want: false},
		{name: "bad incoming timestamp", server: nil, incoming: Version{UpdatedAt: "yesterday"}, wantErr: true},
		{name: "bad server timestamp", server: &Version{UpdatedAt: "nope"}, incoming: Version{UpdatedAt: t1}, wantErr: true},
		{name: "bad deletedAt", server: nil, incoming: Version{UpdatedAt: t1, DeletedAt: ptr("soon")}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := IncomingWins(tt.server, tt.incoming)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("IncomingWins() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseTime(t *testing.T) {
	tests := []struct {
		in      string
		wantErr bool
	}{
		{"2026-11-30T21:00:00Z", false},
		{"2026-11-30T21:00:00.123Z", false},
		{"2026-11-30T16:00:00-05:00", false},
		{"2026-11-30", true},
		{"", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if _, err := ParseTime(tt.in); (err != nil) != tt.wantErr {
				t.Errorf("ParseTime(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
		})
	}
}
