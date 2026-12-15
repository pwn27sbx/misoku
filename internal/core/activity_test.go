package core_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pwn27sbx/misoku/internal/core"
)

func TestAgentActivityReadWriteAndCleanup(t *testing.T) {
	cacheDir := t.TempDir()
	vaultDir := t.TempDir()
	now := time.Now()

	// Connected agent with recent edit (<10s) and older edit.
	f1 := core.AgentActivityFile(cacheDir, vaultDir, 1001)
	rec1 := core.AgentRecord{
		Client:    "Claude Code",
		Heartbeat: now.Add(-5 * time.Second),
		Actions: []core.AgentAction{
			{Time: now.Add(-4 * time.Second), Op: "write", NoteID: "Roadmap.md"},
			{Time: now.Add(-2 * time.Minute), Op: "create", NoteID: "Spec.md"},
		},
	}
	if err := core.WriteAgentActivity(f1, rec1); err != nil {
		t.Fatalf("WriteAgentActivity: %v", err)
	}

	// Stale agent (>30s heartbeat, <1h) should NOT count as connected.
	f2 := core.AgentActivityFile(cacheDir, vaultDir, 1002)
	rec2 := core.AgentRecord{
		Client:    "Old Agent",
		Heartbeat: now.Add(-60 * time.Second),
	}
	if err := core.WriteAgentActivity(f2, rec2); err != nil {
		t.Fatal(err)
	}

	// Ancient file (>1h old) should be deleted automatically.
	f3 := core.AgentActivityFile(cacheDir, vaultDir, 1003)
	rec3 := core.AgentRecord{
		Client:    "Ancient",
		Heartbeat: now.Add(-2 * time.Hour),
	}
	if err := core.WriteAgentActivity(f3, rec3); err != nil {
		t.Fatal(err)
	}

	// Malformed JSON file should be ignored without error.
	bad := core.AgentActivityFile(cacheDir, vaultDir, 1004)
	if err := os.WriteFile(bad, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}

	// File must never be inside the vault.
	if filepath.Dir(f1) == vaultDir {
		t.Fatalf("activity file must never live inside the vault: %s", f1)
	}

	sum := core.ReadAgentActivity(cacheDir, vaultDir, now)
	if sum.Connected != 1 {
		t.Fatalf("Connected = %d, want 1", sum.Connected)
	}
	if len(sum.Clients) != 1 || sum.Clients[0] != "Claude Code" {
		t.Fatalf("Clients = %v, want [Claude Code]", sum.Clients)
	}
	if len(sum.Actions) != 2 || sum.Actions[0].NoteID != "Roadmap.md" {
		t.Fatalf("Actions = %+v, want Roadmap.md first", sum.Actions)
	}
	if !sum.ActiveNotes["Roadmap.md"] || sum.ActiveNotes["Spec.md"] {
		t.Fatalf("ActiveNotes = %+v, want only Roadmap.md (<10s)", sum.ActiveNotes)
	}
	if _, err := os.Stat(f3); !os.IsNotExist(err) {
		t.Fatalf("expected >1h activity file %s to be deleted", f3)
	}
}
