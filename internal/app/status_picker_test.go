package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/keymap"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestStatusPickerShortcutsAndFrontMatter(t *testing.T) {
	dir := t.TempDir()
	notePath := filepath.Join(dir, "Demo.md")
	if err := os.WriteFile(notePath, []byte("# Demo\n\nBody text.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	h := newHarnessSize(t, 100, 30, store)
	h.keys("1")
	if !strings.Contains(ansi.Strip(h.m.View()), "Demo") {
		t.Fatalf("expected Demo to open:\n%s", ansi.Strip(h.m.View()))
	}

	// Leader key space o s opens the status picker.
	h.keys(" os")
	view := ansi.Strip(h.m.View())
	for _, want := range []string{"Set status", "None", "Active", "On hold", "Completed", "Dropped"} {
		if !strings.Contains(view, want) {
			t.Fatalf("status picker missing %q:\n%s", want, view)
		}
	}

	// Verify aligned dialog borders on every row of the floating panel.
	var boxWidths []int
	for _, line := range strings.Split(view, "\n") {
		if i := strings.Index(line, "╭"); i >= 0 {
			if j := strings.LastIndex(line, "╮"); j > i {
				boxWidths = append(boxWidths, ansi.StringWidth(line[i:j+len("╮")]))
			}
		} else if i := strings.Index(line, "╰"); i >= 0 {
			if j := strings.LastIndex(line, "╯"); j > i {
				boxWidths = append(boxWidths, ansi.StringWidth(line[i:j+len("╯")]))
			}
		} else if strings.Contains(line, "None") || strings.Contains(line, "Active") || strings.Contains(line, "On hold") || strings.Contains(line, "Completed") || strings.Contains(line, "Dropped") {
			first := strings.Index(line, "│")
			last := strings.LastIndex(line, "│")
			if first >= 0 && last > first {
				boxWidths = append(boxWidths, ansi.StringWidth(line[first:last+len("│")]))
			}
		}
	}
	if len(boxWidths) < 7 {
		t.Fatalf("expected at least 7 box rows (top, 5 items, bottom), got %d:\n%s", len(boxWidths), view)
	}
	for i := 1; i < len(boxWidths); i++ {
		if boxWidths[i] != boxWidths[0] {
			t.Fatalf("dialog border misaligned: widths = %v\n%s", boxWidths, view)
		}
	}

	// Letter shortcut 'a' picks Active and writes status: active.
	h.keys("a")
	h.key(tea.KeyCtrlS)
	raw, _ := os.ReadFile(notePath)
	if !strings.Contains(string(raw), "status: active") {
		t.Fatalf("after 'a', file = %q, want status: active", string(raw))
	}

	// Letter shortcut 'h' writes status: on-hold.
	h.keys(" osh")
	h.key(tea.KeyCtrlS)
	raw, _ = os.ReadFile(notePath)
	if !strings.Contains(string(raw), "status: on-hold") {
		t.Fatalf("after 'h', file = %q, want status: on-hold", string(raw))
	}

	// Letter shortcut 'c' writes status: completed.
	h.keys(" osc")
	h.key(tea.KeyCtrlS)
	raw, _ = os.ReadFile(notePath)
	if !strings.Contains(string(raw), "status: completed") {
		t.Fatalf("after 'c', file = %q, want status: completed", string(raw))
	}

	// Letter shortcut 'd' writes status: dropped.
	h.keys(" osd")
	h.key(tea.KeyCtrlS)
	raw, _ = os.ReadFile(notePath)
	if !strings.Contains(string(raw), "status: dropped") {
		t.Fatalf("after 'd', file = %q, want status: dropped", string(raw))
	}

	// Letter shortcut 'n' removes status field.
	h.keys(" osn")
	h.key(tea.KeyCtrlS)
	raw, _ = os.ReadFile(notePath)
	if strings.Contains(string(raw), "status:") {
		t.Fatalf("after 'n', file should have no status field, got %q", string(raw))
	}

	// Digit shortcut '2' picks Active.
	h.keys(" os2")
	h.key(tea.KeyCtrlS)
	raw, _ = os.ReadFile(notePath)
	if !strings.Contains(string(raw), "status: active") {
		t.Fatalf("after digit '2', file = %q, want status: active", string(raw))
	}

	// Verify keymap constant exists.
	if keymap.SetStatus != "set_status" {
		t.Fatalf("keymap.SetStatus = %q, want set_status", keymap.SetStatus)
	}
}

func TestStatusPickerPreservesKeySpellingAndRefusesList(t *testing.T) {
	t.Run("preserves spelling", func(t *testing.T) {
		dir := t.TempDir()
		keepPath := filepath.Join(dir, "Keep.md")
		if err := os.WriteFile(keepPath, []byte("---\nStatus: active\n---\nBody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		store, err := core.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		h := newHarnessSize(t, 100, 30, store)
		h.keys("1")
		h.keys(" osc")
		h.key(tea.KeyCtrlS)
		raw, _ := os.ReadFile(keepPath)
		if !strings.Contains(string(raw), "Status: completed") {
			t.Fatalf("expected preserved key spelling 'Status: completed', got %q", string(raw))
		}
	})

	t.Run("refuses list status", func(t *testing.T) {
		dir := t.TempDir()
		listPath := filepath.Join(dir, "List.md")
		orig := "---\nstatus:\n  - active\n  - on-hold\n---\nBody\n"
		if err := os.WriteFile(listPath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		store, err := core.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		h := newHarnessSize(t, 100, 30, store)
		h.keys("1")
		h.keys(" osa")
		view := ansi.Strip(h.m.View())
		if !strings.Contains(view, "Status is a list") {
			t.Fatalf("expected refusal message in status bar, got:\n%s", view)
		}
		h.key(tea.KeyCtrlS)
		raw, _ := os.ReadFile(listPath)
		if string(raw) != orig {
			t.Fatalf("list status file should not change: got %q", string(raw))
		}
	})

	t.Run("clicking status property opens picker and undo reverts in one step", func(t *testing.T) {
		dir := t.TempDir()
		notePath := filepath.Join(dir, "Click.md")
		orig := "---\nstatus: active\n---\n# Click\n\nBody.\n"
		if err := os.WriteFile(notePath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		store, err := core.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		h := newHarnessSize(t, 140, 40, store)
		h.keys("1")
		h.clickText("Active")
		view := ansi.Strip(h.m.View())
		if !strings.Contains(view, "Set status") {
			t.Fatalf("clicking status property should open status picker:\n%s", view)
		}
		h.keys("c") // Completed
		h.key(tea.KeyCtrlS)
		raw, _ := os.ReadFile(notePath)
		if !strings.Contains(string(raw), "status: completed") {
			t.Fatalf("expected status: completed, got %q", string(raw))
		}
		// Switch to editor and press u once to undo back to active.
		h.keys(" r")
		h.keys("u")
		h.key(tea.KeyCtrlS)
		raw, _ = os.ReadFile(notePath)
		if !strings.Contains(string(raw), "status: active") {
			t.Fatalf("expected one-step undo back to status: active, got %q", string(raw))
		}
	})
}
