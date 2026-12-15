package config_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pwn27sbx/misoku/internal/config"
)

func TestParseDefaultView(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "split", true},
		{"  ", "split", true},
		{"split", "split", true},
		{"mixed", "mixed", true},
		{"editor", "editor", true},
		{"rich", "rich", true},
		{" MIXED ", "mixed", true},
		{"unknown", "split", false},
		{"reading", "split", false},
	}
	for _, tc := range cases {
		got, ok := config.ParseDefaultView(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseDefaultView(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSetDefaultViewPreservesUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"theme":"nord","future_key":42}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := config.SetDefaultView(path, "mixed"); err != nil {
		t.Fatalf("SetDefaultView(mixed): %v", err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultView != "mixed" || cfg.Theme != "nord" {
		t.Fatalf("loaded = %+v, want DefaultView=mixed Theme=nord", cfg)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m["future_key"] != float64(42) {
		t.Fatalf("future_key lost: %v", m)
	}

	// Reject invalid values without modifying the file.
	if err := config.SetDefaultView(path, "invalid"); err == nil {
		t.Fatalf("SetDefaultView(invalid) succeeded, want error")
	}
	cfg2, _ := config.Load(path)
	if cfg2.DefaultView != "mixed" {
		t.Fatalf("file modified on invalid value: %q", cfg2.DefaultView)
	}
}
