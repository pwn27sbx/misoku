package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/core"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func longHeadingsNote() string {
	var b strings.Builder
	for sec := 1; sec <= 6; sec++ {
		fmt.Fprintf(&b, "## Section %d\n\n", sec)
		for p := 1; p <= 18; p++ {
			fmt.Fprintf(&b, "Line %d of section %d with enough text to scroll.\n", p, sec)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// minimapSnapshot extracts the rightmost column of the body rows (excluding tab
// bar and status bar) and returns the row indices of thumb cells ('┃') and the
// active heading tick ('━', since every heading is H2 so inactive ticks are '─'
// and only the active heading tick is drawn as '━').
func minimapSnapshot(rawView string) (thumbRows []int, activeRow int, rawCol []string) {
	lines := strings.Split(rawView, "\n")
	if len(lines) < 3 {
		return nil, -1, nil
	}
	body := lines[1 : len(lines)-1]
	activeRow = -1
	for y, l := range body {
		w := ansi.StringWidth(l)
		if w == 0 {
			continue
		}
		cell := ansi.Cut(l, w-1, w)
		rawCol = append(rawCol, cell)
		plain := ansi.Strip(cell)
		if plain == "┃" {
			thumbRows = append(thumbRows, y)
		}
		if plain == "━" {
			activeRow = y
		}
	}
	return thumbRows, activeRow, rawCol
}

func TestMixedViewMinimapFollowsScrollAndClickJumps(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Long.md"), []byte(longHeadingsNote()), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("mixed view thumb and active tick move on scroll", func(t *testing.T) {
		h := newHarnessSize(t, 120, 30, store,
			app.WithDefaultView("mixed"),
			app.WithMinimap(true),
			app.WithOpenNote("Long.md"),
		)
		topThumbs, topActive, _ := minimapSnapshot(h.m.View())
		if len(topThumbs) == 0 {
			t.Fatalf("expected minimap thumb in Mixed view at top:\n%s", ansi.Strip(h.m.View()))
		}
		if topActive < 0 {
			t.Fatalf("expected active heading tick in Mixed view at top")
		}

		// Jump to the bottom of the note in Mixed view.
		h.keys("G")
		botThumbs, botActive, _ := minimapSnapshot(h.m.View())
		if len(botThumbs) == 0 {
			t.Fatalf("expected minimap thumb in Mixed view at bottom")
		}
		if botThumbs[0] <= topThumbs[0] {
			t.Fatalf("Mixed view minimap thumb did not move on scroll: top=%v, bottom=%v", topThumbs, botThumbs)
		}
		if botActive <= topActive {
			t.Fatalf("Mixed view active heading tick did not move on scroll: top=%d, bottom=%d", topActive, botActive)
		}

		// Click the top heading tick on the minimap column (x = 119, y = 1 + topActive)
		// and verify it jumps back toward the top.
		h.click(119, 1+topActive)
		afterThumbs, afterActive, _ := minimapSnapshot(h.m.View())
		if len(afterThumbs) == 0 || afterThumbs[0] >= botThumbs[0] {
			t.Fatalf("clicking top minimap tick did not jump up: bottom=%v, after=%v", botThumbs, afterThumbs)
		}
		if afterActive >= botActive {
			t.Fatalf("clicking top minimap tick did not move active tick up: bottom=%d, after=%d", botActive, afterActive)
		}
	})

	t.Run("split view minimap still moves on scroll", func(t *testing.T) {
		h := newHarnessSize(t, 140, 30, store,
			app.WithDefaultView("split"),
			app.WithMinimap(true),
			app.WithOpenNote("Long.md"),
		)
		topThumbs, topActive, _ := minimapSnapshot(h.m.View())
		if len(topThumbs) == 0 || topActive < 0 {
			t.Fatalf("expected Split view minimap thumb and active tick at top: thumbs=%v active=%d", topThumbs, topActive)
		}
		// Focus preview or scroll editor to bottom so preview scrolls.
		h.keys("G")
		// Also scroll preview directly via mouse wheel at right pane.
		for range 15 {
			h.send(tea.MouseMsg{X: 120, Y: 10, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
		}
		botThumbs, botActive, _ := minimapSnapshot(h.m.View())
		if len(botThumbs) == 0 || botThumbs[0] <= topThumbs[0] {
			t.Fatalf("Split view minimap thumb did not move on scroll: top=%v, bottom=%v", topThumbs, botThumbs)
		}
		if botActive <= topActive {
			t.Fatalf("Split view active heading tick did not move on scroll: top=%d, bottom=%d", topActive, botActive)
		}
	})
}
