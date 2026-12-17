package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpenSelection checks which database Open picks and which settings it
// rejects. None of these cases reaches the network: remote URLs either fail
// validation first, or are not used here.
func TestOpenSelection(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name     string
		cfg      DBConfig
		wantDesc string // prefix of the returned description
		wantErr  string // substring of the error, "" means success
	}{
		{"no URL uses local file", DBConfig{Path: filepath.Join(dir, "a.db")}, "local sqlite file", ""},
		{"file URL uses local file", DBConfig{TursoURL: "file:" + filepath.Join(dir, "b.db")}, "local sqlite file", ""},
		{"remote URL without token", DBConfig{TursoURL: "libsql://grove-example.turso.io"}, "", "TURSO_AUTH_TOKEN is empty"},
		{"https URL without token", DBConfig{TursoURL: "https://grove-example.turso.io"}, "", "TURSO_AUTH_TOKEN is empty"},
		{"token inside URL rejected", DBConfig{TursoURL: "libsql://grove-example.turso.io?authToken=abc", TursoToken: "abc"}, "", "not in TURSO_DATABASE_URL"},
		{"unsupported scheme", DBConfig{TursoURL: "postgres://example", TursoToken: "abc"}, "", "unsupported scheme"},
		{"file URL without path", DBConfig{TursoURL: "file:"}, "", "without a path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, desc, err := Open(context.Background(), tt.cfg)
			if s != nil {
				defer s.Close()
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), "abc") {
					t.Errorf("error leaks the token: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if !strings.HasPrefix(desc, tt.wantDesc) {
				t.Errorf("desc = %q, want prefix %q", desc, tt.wantDesc)
			}
		})
	}
}
