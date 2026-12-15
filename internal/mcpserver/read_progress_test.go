package mcpserver_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/mcpserver"
)

func TestReadAndListNotesStatusAndProgress(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("Tasks.md", "---\nstatus: active\n---\n- [x] one\n- [ ] two\n- [x] three\n")
	mustWrite("Quiet.md", "# Plain note\nJust text.\n")

	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cs := startSession(t, mcpserver.Options{Store: store})

	var readOut struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Progress *struct {
			Done  int `json:"done"`
			Total int `json:"total"`
		} `json:"progress"`
	}
	callToolJSON(t, cs, "misoku_read_note", map[string]any{"note": "Tasks.md"}, &readOut)
	if readOut.Status != "active" {
		t.Fatalf("readOut.Status = %q, want %q", readOut.Status, "active")
	}
	if readOut.Progress == nil || readOut.Progress.Done != 2 || readOut.Progress.Total != 3 {
		t.Fatalf("readOut.Progress = %+v, want {2, 3}", readOut.Progress)
	}

	var listOut struct {
		Entries []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Progress *struct {
				Done  int `json:"done"`
				Total int `json:"total"`
			} `json:"progress"`
		} `json:"entries"`
	}
	callToolJSON(t, cs, "misoku_list_notes", map[string]any{}, &listOut)
	byID := map[string]int{}
	for i, e := range listOut.Entries {
		byID[e.ID] = i
	}
	tasks := listOut.Entries[byID["Tasks.md"]]
	if tasks.Status != "active" || tasks.Progress == nil || tasks.Progress.Done != 2 || tasks.Progress.Total != 3 {
		t.Fatalf("list Tasks.md = %+v, want status=active progress={2,3}", tasks)
	}
	quiet := listOut.Entries[byID["Quiet.md"]]
	if quiet.Status != "" || quiet.Progress != nil {
		t.Fatalf("list Quiet.md = %+v, want empty status and nil progress", quiet)
	}
}
