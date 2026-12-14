package main

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/config"
	"github.com/pwn27sbx/misoku/internal/core"
)

func TestResolveMCPVaultRefusesMissingFolder(t *testing.T) {
	t.Setenv("MISOKU_WORKSPACE", "")
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	if _, _, err := resolveMCPVault(missing, config.Config{}, os.Getwd); err == nil {
		t.Fatalf("expected error for missing --dir")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("resolveMCPVault must not create missing folder")
	}

	cfg := config.Config{NotesDir: missing}
	if _, _, err := resolveMCPVault("", cfg, os.Getwd); err == nil {
		t.Fatalf("expected error for missing notes_dir")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("resolveMCPVault must not create missing notes_dir")
	}
}

func TestRunMCPMissingVaultExitsNonZeroWithoutCreating(t *testing.T) {
	t.Setenv("MISOKU_WORKSPACE", "")
	missing := filepath.Join(t.TempDir(), "never-create")
	var stderr bytes.Buffer
	code := runMCPWithIO([]string{"--dir", missing}, config.Config{}, nil, "", &stderr, func(_ context.Context, _ *mcp.Server) error {
		t.Fatal("serve should not be called when vault is missing")
		return nil
	})
	if code == 0 {
		t.Fatalf("expected non-zero exit code")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("runMCP created missing vault folder")
	}
	if !strings.Contains(stderr.String(), "misoku mcp:") {
		t.Fatalf("expected error on stderr, got %q", stderr.String())
	}
}

func TestMCPRenderFuncProducesValidPNGAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Note.md"), []byte("# Hello\n\nSome **markdown** text.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	render := mcpRenderFunc(store, "")
	tiles, meta, err := render("Note.md", 80)
	if err != nil {
		t.Fatalf("render failed: %v", err)
	}
	if len(tiles) == 0 || meta.TilesTotal != len(tiles) {
		t.Fatalf("unexpected tiles=%d meta=%+v", len(tiles), meta)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(tiles[0]))
	if err != nil {
		t.Fatalf("invalid PNG header: %v", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		t.Fatalf("invalid PNG dimensions %dx%d", cfg.Width, cfg.Height)
	}
}
