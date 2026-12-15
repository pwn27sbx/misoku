package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/core"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestEditorCardShownInRawEditorOnly(t *testing.T) {
	dir := t.TempDir()
	noteA := "---\nstatus: active\ncreated: 2026-12-01\n---\n# Main Note\n\n- [x] First task\n- [ ] Second task\n"
	noteB := "---\nstatus: completed\n---\n# Linked Note\n\nSee [[Main Note]].\n"
	if err := os.WriteFile(filepath.Join(dir, "Main Note.md"), []byte(noteA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Linked Note.md"), []byte(noteB), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	h := newHarnessSize(t, 100, 30, store)
	// Open Main Note via sidebar (Space e opens sidebar if closed, or dashboard "1"/"2").
	h.keys("1")
	if !strings.Contains(ansi.Strip(h.m.View()), "First task") {
		h.keys(" e")
		h.keys("j")
		h.key(tea.KeyEnter)
		h.keys(" e")
	}

	// Default is viewSplit: card appears ONCE (in preview pane, NOT duplicated in editor).
	splitView := ansi.Strip(h.m.View())
	if n := strings.Count(splitView, "1 of 2 tasks"); n != 1 {
		t.Fatalf("viewSplit: expected card once ('1 of 2 tasks'), got %d:\n%s", n, splitView)
	}

	// Space p -> viewReading: card appears ONCE (in rendered preview, NOT duplicated).
	h.keys(" p")
	readView := ansi.Strip(h.m.View())
	if n := strings.Count(readView, "1 of 2 tasks"); n != 1 {
		t.Fatalf("viewReading: expected card once ('1 of 2 tasks'), got %d:\n%s", n, readView)
	}

	// Space r -> viewEditor (raw Markdown): card appears ABOVE line 1 (above '---').
	h.keys(" r")
	edView := ansi.Strip(h.m.View())
	iCard := strings.Index(edView, "1 of 2 tasks")
	iFM := strings.Index(edView, "---")
	if iCard < 0 || iFM < 0 || iCard > iFM {
		t.Fatalf("viewEditor: want card (%d) above front matter '---' (%d):\n%s", iCard, iFM, edView)
	}
	if !strings.Contains(edView, "Active") {
		t.Fatalf("viewEditor: missing Active status in card:\n%s", edView)
	}
	if !strings.Contains(edView, "Linked Note") {
		t.Fatalf("viewEditor: missing backlink 'Linked Note' in card:\n%s", edView)
	}

	// Ticking a checkbox in raw editor updates "n of m" without saving, and saving writes only Markdown.
	// Move to line 8 (`- [ ] Second task`), delete the space inside `[ ]`, and insert `x`.
	h.keys("jjjjjjjlllxix")
	h.key(tea.KeyEsc)
	edAfterTick := ansi.Strip(h.m.View())
	if !strings.Contains(edAfterTick, "2 of 2 tasks") {
		t.Fatalf("viewEditor: ticking checkbox should update card to '2 of 2 tasks' before saving:\n%s", edAfterTick)
	}
	h.key(tea.KeyCtrlS)
	saved, err := os.ReadFile(filepath.Join(dir, "Main Note.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "2 of 2 tasks") || strings.Contains(string(saved), "╭") {
		t.Fatalf("saved file leaked card rows:\n%s", string(saved))
	}
	if !strings.Contains(string(saved), "- [x] Second task") {
		t.Fatalf("saved file missing edit:\n%s", string(saved))
	}
}

func TestEditorCardQuietDefaultAndConfigOff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Plain.md"), []byte("# Plain\n\nJust text.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	hOn := newHarnessSize(t, 90, 24, store)
	hOn.keys("1 r")
	hOff := newHarnessSize(t, 90, 24, store, app.WithEditorCard(false))
	hOff.keys("1 r")

	if hOn.m.View() != hOff.m.View() {
		t.Fatalf("quiet default: empty card View() differs from editor_card=false")
	}

	// Setting status via picker makes card appear in hOn, stay hidden in hOff.
	hOn.keys(" osa")
	if !strings.Contains(ansi.Strip(hOn.m.View()), "Active ▾") {
		t.Fatalf("expected card after setting status via picker:\n%s", ansi.Strip(hOn.m.View()))
	}
	// Removing status via picker (None) makes card disappear.
	hOn.keys(" osn")
	if strings.Contains(ansi.Strip(hOn.m.View()), "╭") {
		t.Fatalf("expected card to disappear after setting status to None:\n%s", ansi.Strip(hOn.m.View()))
	}

	// With editor_card=false, setting status must NOT show the card in raw editor.
	hOff.keys(" osa")
	if strings.Contains(ansi.Strip(hOff.m.View()), "Active ▾") {
		t.Fatalf("editor_card=false must hide card in raw editor:\n%s", ansi.Strip(hOff.m.View()))
	}
}

func TestEditorCardClicksStatusAndLinkedNote(t *testing.T) {
	dir := t.TempDir()
	noteA := "---\nstatus: active\n---\n# Target\n\nBody.\n"
	noteB := "# Referrer\n\nLinks to [[Target]].\n"
	if err := os.WriteFile(filepath.Join(dir, "Target.md"), []byte(noteA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Referrer.md"), []byte(noteB), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	h := newHarnessSize(t, 100, 30, store)
	h.keys("1")
	if !strings.Contains(ansi.Strip(h.m.View()), "status: active") {
		h.keys(" e")
		h.keys("j")
		h.key(tea.KeyEnter)
		h.keys(" e")
	}
	h.keys(" r")

	view := ansi.Strip(h.m.View())
	lines := strings.Split(view, "\n")
	statusY, linkY := -1, -1
	for y, line := range lines {
		if statusY < 0 && strings.Contains(line, "Active ▾") {
			statusY = y
		}
		if linkY < 0 && strings.Contains(line, "󰈙 Referrer") {
			linkY = y
		}
	}
	if statusY < 0 || linkY < 0 {
		t.Fatalf("could not locate card rows (statusY=%d, linkY=%d):\n%s", statusY, linkY, view)
	}

	// Click Status row -> opens status picker.
	h.click(40, statusY)
	pickerView := ansi.Strip(h.m.View())
	if !strings.Contains(pickerView, "Set status") {
		t.Fatalf("clicking Status row in editor card did not open status picker:\n%s", pickerView)
	}
	// Close picker with Esc.
	h.key(tea.KeyEsc)

	// Click linked note row -> opens Referrer.
	h.click(40, linkY)
	afterLink := ansi.Strip(h.m.View())
	if !strings.Contains(afterLink, "Links to [[Target]]") {
		t.Fatalf("clicking linked note in editor card did not open Referrer:\n%s", afterLink)
	}
}
