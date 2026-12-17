package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSplitOrigins(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"https://duykhang132005.github.io", []string{"https://duykhang132005.github.io"}},
		{" a , b/ ,,c ", []string{"a", "b", "c"}},
		{"", nil},
	}
	for _, tt := range tests {
		if got := splitOrigins(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("splitOrigins(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestLoadDotEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	// CRLF line endings on purpose: the loader must handle Windows files.
	content := "# comment\r\nGROVE_TEST_A=one\r\nGROVE_TEST_B=\"two\"\r\nGROVE_TEST_C=from-file\r\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// t.Setenv sets a variable for this test only and restores it afterwards.
	t.Setenv("GROVE_TEST_C", "from-env")
	// A and B must start truly unset. t.Setenv first registers a cleanup that
	// restores the old value, then Unsetenv removes the variable for this test.
	for _, k := range []string{"GROVE_TEST_A", "GROVE_TEST_B"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}

	if err := loadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"GROVE_TEST_A": "one", "GROVE_TEST_B": "two", "GROVE_TEST_C": "from-env"} {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestParseBool(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"", false}, {"0", false}, {"false", false}, {"nope", false},
		{"1", true}, {"true", true}, {"TRUE", true}, {" yes ", true}, {"on", true},
	}
	for _, tt := range tests {
		if got := parseBool(tt.in); got != tt.want {
			t.Errorf("parseBool(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestLoadConfigTurso(t *testing.T) {
	tests := []struct {
		name      string
		url       string
		token     string
		wantURL   string
		wantToken string
	}{
		{"unset means local file", "", "", "", ""},
		{"url and token", "libsql://grove-example.turso.io", "secret-token", "libsql://grove-example.turso.io", "secret-token"},
		{"surrounding spaces trimmed", "  libsql://grove-example.turso.io ", " tok ", "libsql://grove-example.turso.io", "tok"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TURSO_DATABASE_URL", tt.url)
			t.Setenv("TURSO_AUTH_TOKEN", tt.token)
			cfg := loadConfig()
			if cfg.TursoURL != tt.wantURL || cfg.TursoToken != tt.wantToken {
				t.Errorf("got url %q token set=%v, want url %q token set=%v",
					cfg.TursoURL, cfg.TursoToken != "", tt.wantURL, tt.wantToken != "")
			}
		})
	}
}
