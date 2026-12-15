package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/core"

	"github.com/charmbracelet/x/ansi"
)

// TestMixedViewV4Checks verifies the five V4 checks in Mixed view:
// (1) note card appears once and its status is clickable;
// (2) ticking a task updates the progress bar live;
// (3) linked-note badges show;
// (4) heading minimap shows when the note scrolls;
// (5) the raw editor-card header does not show above line 1.
func TestMixedViewV4Checks(t *testing.T) {
	dir := t.TempDir()
	var body strings.Builder
	body.WriteString("---\nstatus: active\ncreated: 2026-12-01\n---\n")
	body.WriteString("# Mixed Check\n\n")
	body.WriteString("- [x] Done task\n")
	body.WriteString("- [ ] Pending task\n\n")
	body.WriteString("See [[Peer Note]].\n\n")
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(&body, "## Section %d\n\nParagraph text for section %d to ensure scrolling.\n\n", i, i)
	}
	peer := "---\nstatus: completed\n---\n# Peer Note\n\n- [x] Ship\n- [x] Verify\n\nLinks to [[Mixed Check]].\n"
	if err := os.WriteFile(filepath.Join(dir, "Mixed Check.md"), []byte(body.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Peer Note.md"), []byte(peer), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	h := newHarnessSize(t, 110, 30, store, app.WithDefaultView("mixed"), app.WithOpenNote("Mixed Check.md"))

	v := ansi.Strip(h.m.View())

	// (1) Note card appears once & (5) editor-card header does NOT show above title.
	if n := strings.Count(v, "1 of 2 tasks"); n != 1 {
		t.Errorf("check (1)/(5): expected note card once ('1 of 2 tasks'), got %d:\n%s", n, v)
	}
	iTitle := strings.Index(v, "▾ Mixed Check")
	iCard := strings.Index(v, "╭")
	if iTitle < 0 || iCard < 0 || iCard < iTitle {
		t.Errorf("check (5): card (%d) must appear after title (%d), not as editor header above it:\n%s", iCard, iTitle, v)
	}

	// (3) Linked-note badge shows (Peer Note status ✓ and progress 2/2).
	if !strings.Contains(v, "Peer Note") || !strings.Contains(v, "✓") || !strings.Contains(v, "2/2") {
		t.Errorf("check (3): expected linked-note badge for Peer Note (✓ 2/2):\n%s", v)
	}

	// (2) Ticking a task updates the progress bar live (click unchecked box).
	lines := strings.Split(v, "\n")
	cbX, cbY := -1, -1
	for y, line := range lines {
		if idx := strings.Index(line, "Pending task"); idx > 0 {
			cbX = ansi.StringWidth(line[:idx]) - 2
			cbY = y
			break
		}
	}
	if cbY < 0 {
		t.Fatalf("check (2): could not locate unchecked task row:\n%s", v)
	}
	h.click(cbX, cbY)
	afterTick := ansi.Strip(h.m.View())
	if !strings.Contains(afterTick, "2 of 2 tasks") {
		t.Errorf("check (2): ticking task in mixed view did not update card to '2 of 2 tasks':\n%s", afterTick)
	}

	// (1b) Status row in note card is clickable -> opens status picker.
	lines = strings.Split(afterTick, "\n")
	statusX, statusY := -1, -1
	for y, line := range lines {
		if idx := strings.Index(line, "Active ▾"); idx >= 0 {
			statusX = ansi.StringWidth(line[:idx]) + 2
			statusY = y
			break
		}
	}
	if statusY < 0 {
		t.Fatalf("check (1): could not locate Status row:\n%s", afterTick)
	}
	h.click(statusX, statusY)
	if picker := ansi.Strip(h.m.View()); !strings.Contains(picker, "Set status") {
		t.Errorf("check (1): clicking Status in mixed view card did not open status picker:\n%s", picker)
	}
	h.key(27) // Esc

	// (4) Heading minimap shows in the right margin when the note scrolls.
	// Minimap draws '━' (active heading) or '─' (other heading) or '│' in the rightmost column.
	checkView := ansi.Strip(h.m.View())
	hasMinimapTick := false
	for _, line := range strings.Split(checkView, "\n")[1 : len(strings.Split(checkView, "\n"))-1] {
		trimmed := strings.TrimRight(line, " ")
		if strings.HasSuffix(trimmed, "━") || strings.HasSuffix(trimmed, "─") || strings.HasSuffix(trimmed, "┃") {
			hasMinimapTick = true
			break
		}
	}
	if !hasMinimapTick {
		t.Errorf("check (4): heading minimap did not appear in Mixed view right margin:\n%s", checkView)
	}
}
