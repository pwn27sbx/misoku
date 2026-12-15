package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/core"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func sendKeys(m *Model, s string) {
	for _, r := range s {
		var msg tea.KeyMsg
		if r == ' ' {
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		} else {
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		}
		nm, cmd := m.Update(msg)
		*m = nm.(Model)
		drainCmd(m, cmd)
	}
}

func drainCmd(m *Model, cmd tea.Cmd) {
	for depth := 0; cmd != nil && depth < 16; depth++ {
		msg := cmd()
		if msg == nil {
			return
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				drainCmd(m, sub)
			}
			return
		}
		nm, next := m.Update(msg)
		*m = nm.(Model)
		cmd = next
	}
}

func TestSidebarStatusPickerClosedNoteAndAbortPath(t *testing.T) {
	t.Run("sets status on closed note without opening it", func(t *testing.T) {
		dir := t.TempDir()
		closedPath := filepath.Join(dir, "Closed.md")
		if err := os.WriteFile(closedPath, []byte("# Closed\n\nBody.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		store, err := core.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		m := New(store)
		nm, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 35})
		m = nm.(Model)
		drainCmd(&m, cmd)

		// Focus sidebar (Ctrl+E / space e) and select Closed.md.
		sendKeys(&m, " e")
		if m.focus != focusSidebar {
			t.Fatalf("expected focusSidebar, got %v", m.focus)
		}
		sendKeys(&m, " osc")

		raw, err := os.ReadFile(closedPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "status: completed") {
			t.Fatalf("expected status: completed on disk, got %q", string(raw))
		}
		if len(m.buffers) != 0 {
			t.Fatalf("expected closed note not to open in a tab, got %d buffers", len(m.buffers))
		}
		if got := m.index.idx.Status("Closed.md"); got != core.StatusCompleted {
			t.Fatalf("index status = %q, want completed", got)
		}
	})

	t.Run("acts on open buffer without writing under it", func(t *testing.T) {
		dir := t.TempDir()
		openPath := filepath.Join(dir, "Open.md")
		orig := "# Open\n\nOriginal.\n"
		if err := os.WriteFile(openPath, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		store, err := core.NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		m := New(store)
		nm, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 35})
		m = nm.(Model)
		drainCmd(&m, cmd)

		sendKeys(&m, "1")  // open Open.md
		sendKeys(&m, " e") // focus sidebar
		sendKeys(&m, " osh")

		// Buffer must hold status: on-hold, while disk still has orig.
		if !strings.Contains(m.content.Value(), "status: on-hold") {
			t.Fatalf("expected open buffer to have status: on-hold, got %q", m.content.Value())
		}
		raw, _ := os.ReadFile(openPath)
		if string(raw) != orig {
			t.Fatalf("disk file should not be written under an open buffer, got %q", string(raw))
		}
	})

	t.Run("aborts atomic write when file changes on disk before write", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "Race.md")
		if err := os.WriteFile(p, []byte("# Race\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		concurrent := "# Race\nEdited by agent!\n"
		cmd := setClosedNoteStatusCmd(dir, "Race.md", 1, func(abs string) {
			_ = os.WriteFile(abs, []byte(concurrent), 0o644)
		})
		msg := cmd().(closedStatusMsg)
		if !msg.changedOnDisk {
			t.Fatalf("expected changedOnDisk=true, got %+v", msg)
		}
		raw, _ := os.ReadFile(p)
		if string(raw) != concurrent {
			t.Fatalf("concurrent edit must be preserved, got %q", string(raw))
		}
		store, _ := core.NewStore(dir)
		m := New(store)
		nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 35})
		m = nm.(Model)
		nm, _ = m.Update(msg)
		m = nm.(Model)
		if !strings.Contains(ansi.Strip(m.View()), "changed on disk") {
			t.Fatalf("expected abort status message in view:\n%s", ansi.Strip(m.View()))
		}
	})
}
