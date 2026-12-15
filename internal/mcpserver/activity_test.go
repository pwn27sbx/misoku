package mcpserver_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/mcpserver"
)

func TestMCPWriteRecordsAgentActivityOutsideVault(t *testing.T) {
	vault := t.TempDir()
	cacheDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(vault, "Note.md"), []byte("# Note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(vault)
	if err != nil {
		t.Fatal(err)
	}
	cs := startSession(t, mcpserver.Options{
		Store:       store,
		ActivityDir: cacheDir,
	})

	var created struct {
		ID string `json:"id"`
	}
	callToolJSON(t, cs, "misoku_create_note", map[string]any{
		"path":    "Created.md",
		"content": "# Created\n",
	}, &created)

	sum := core.ReadAgentActivity(cacheDir, vault, time.Now())
	if sum.Connected != 1 {
		t.Fatalf("expected 1 connected agent after write, got %+v", sum)
	}
	if len(sum.Actions) != 1 || sum.Actions[0].Op != "create" || sum.Actions[0].NoteID != "Created.md" {
		t.Fatalf("expected create action for Created.md, got %+v", sum.Actions)
	}
	// Verify no activity file was created inside the vault.
	entries, _ := os.ReadDir(vault)
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			t.Fatalf("activity json must never be created inside the vault: %s", e.Name())
		}
	}
}
