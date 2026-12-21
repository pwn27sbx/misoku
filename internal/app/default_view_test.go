package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/core"

	"github.com/charmbracelet/x/ansi"
)

func TestDefaultViewStartupAndFallback(t *testing.T) {
	dir := t.TempDir()
	note := "---\nstatus: active\n---\n# Alpha\n\n- [x] Done\n- [ ] Todo\n"
	if err := os.WriteFile(filepath.Join(dir, "Alpha.md"), []byte(note), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Beta.md"), []byte("# Beta\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Recent notes are newest first. Make Alpha clearly the newest so key "1"
	// opens it everywhere: macOS keeps nanosecond mtimes, so Beta, written
	// second, would otherwise come first there.
	older := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "Beta.md"), older, older); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("mixed opens rendered full width without line numbers", func(t *testing.T) {
		h := newHarnessSize(t, 100, 30, store, app.WithDefaultView("mixed"))
		h.keys("1")
		v := ansi.Strip(h.m.View())
		if !strings.Contains(v, "▾ Alpha") {
			t.Fatalf("mixed startup should render heading:\n%s", v)
		}
		if strings.Contains(v, "1 ---") {
			t.Fatalf("mixed startup should not show raw line numbers:\n%s", v)
		}
	})

	t.Run("editor opens raw markdown with editor card above line 1", func(t *testing.T) {
		h := newHarnessSize(t, 100, 30, store, app.WithDefaultView("editor"))
		h.keys("1")
		v := ansi.Strip(h.m.View())
		if !strings.Contains(v, "1 ---") || !strings.Contains(v, "1 of 2 tasks") {
			t.Fatalf("editor startup should show raw markdown + card header:\n%s", v)
		}
	})

	t.Run("unknown falls back to split with status warning", func(t *testing.T) {
		h := newHarnessSize(t, 100, 30, store, app.WithDefaultView("bogus"))
		if startView := ansi.Strip(h.m.View()); !strings.Contains(startView, "bogus") {
			t.Fatalf("unknown default_view should warn in status bar on startup:\n%s", startView)
		}
		h.keys("1")
		v := ansi.Strip(h.m.View())
		if !strings.Contains(v, "1 ---") || !strings.Contains(v, "▾ Alpha") {
			t.Fatalf("unknown default_view should fall back to split view:\n%s", v)
		}
	})

	t.Run("rich falls back to mixed when graphics unavailable", func(t *testing.T) {
		h := newHarnessSize(t, 100, 30, store, app.WithDefaultView("rich"))
		h.keys("1")
		v := ansi.Strip(h.m.View())
		if !strings.Contains(v, "▾ Alpha") {
			t.Fatalf("rich fallback should render mixed view:\n%s", v)
		}
		if strings.Contains(v, "1 ---") {
			t.Fatalf("rich fallback should not show raw split:\n%s", v)
		}
	})
}
