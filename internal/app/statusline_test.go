package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/i18n"

	"github.com/charmbracelet/x/ansi"
)

func TestStatuslineMessageFullAt240AndEllipsisWhenNarrow(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Projects", "elegir-vista")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(sub, "ronda-2-ajustes.md")
	if err := os.WriteFile(notePath, []byte("# Round 2\n\nBody text here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	msg := i18n.T(i18n.EditorUndoOldest) // "Already at oldest change"
	lastLine := func(h *harness) string {
		lines := strings.Split(ansi.Strip(h.m.View()), "\n")
		return lines[len(lines)-1]
	}

	t.Run("240 columns shows full message in mixed view with sidebar open", func(t *testing.T) {
		h := newHarnessSize(t, 240, 40, store,
			app.WithDefaultView("mixed"),
			app.WithOpenNote("Projects/elegir-vista/ronda-2-ajustes.md"),
		)
		h.send(core.StatusMsg{Text: msg})
		bar := lastLine(h)
		if !strings.Contains(bar, msg) {
			t.Fatalf("240-col status bar truncated %q:\n%q", msg, bar)
		}
		if w := ansi.StringWidth(bar); w > 240 {
			t.Fatalf("status bar overflowed 240 cols: got %d\n%q", w, bar)
		}
	})

	t.Run("narrow width truncates with ellipsis and never overflows", func(t *testing.T) {
		// At 120 cols, left (mode + file + folder) + right (words + Markdown + cwd + pos)
		// leaves ~15 cols for msg: enough to show a truncated prefix ending in "…".
		h := newHarnessSize(t, 120, 30, store,
			app.WithDefaultView("mixed"),
			app.WithOpenNote("Projects/elegir-vista/ronda-2-ajustes.md"),
		)
		h.send(core.StatusMsg{Text: msg})
		bar := lastLine(h)
		if w := ansi.StringWidth(bar); w > 120 {
			t.Fatalf("status bar overflowed 120 cols: got %d\n%q", w, bar)
		}
		if strings.Contains(bar, msg) {
			t.Fatalf("expected %q to be truncated at 120 cols:\n%q", msg, bar)
		}
		idx := strings.Index(bar, "Already")
		if idx < 0 || !strings.Contains(bar[idx:], "…") {
			t.Fatalf("truncated message at 120 cols must end in ellipsis '…':\n%q", bar)
		}
	})
}
