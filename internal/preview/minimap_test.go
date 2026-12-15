package preview_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func longHeadingNote() string {
	var b strings.Builder
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&b, "# Section %d\n\n", i)
		for j := 0; j < 8; j++ {
			fmt.Fprintf(&b, "Paragraph line %d in section %d with prose text.\n\n", j+1, i)
		}
	}
	return b.String()
}

func TestPreviewHeadingMinimap(t *testing.T) {
	th := theme.DefaultTheme()
	m := preview.New(th)
	m.SetSize(80, 16)
	m.SetPage(core.Page{ID: "Long.md", Title: "Long", Content: longHeadingNote()})

	// On by default for long notes with margin >= 2.
	wide := ansi.Strip(m.View())
	hasTick := strings.Contains(wide, "━") || strings.Contains(wide, "┃") || strings.Contains(wide, "│")
	if !hasTick {
		t.Fatalf("expected heading minimap in right margin:\n%s", wide)
	}

	// Clicking a tick in the last column jumps down to a later heading.
	before := m.ScrollStatus()
	if !m.ClickMinimap(79, 14) {
		t.Fatalf("expected ClickMinimap(79, 14) to handle click")
	}
	after := m.ScrollStatus()
	if after == before {
		t.Fatalf("expected minimap click to scroll viewport, stayed at %q", before)
	}

	// Config off hides minimap.
	m.SetMinimap(false)
	off := ansi.Strip(m.View())
	for _, line := range strings.Split(off, "\n") {
		if strings.HasSuffix(line, "━") || strings.HasSuffix(line, "┃") {
			t.Fatalf("minimap should be hidden when disabled: %q", line)
		}
	}
	m.SetMinimap(true)

	// Narrow pane (margin < 2) hides minimap.
	m.SetSize(34, 16)
	narrow := ansi.Strip(m.View())
	for _, line := range strings.Split(narrow, "\n") {
		if strings.HasSuffix(line, "━") || strings.HasSuffix(line, "┃") {
			t.Fatalf("minimap should be hidden when margin < 2: %q", line)
		}
	}

	// Short note fitting on one screen hides minimap.
	m.SetSize(80, 30)
	m.SetPage(core.Page{ID: "Short.md", Title: "Short", Content: "# Short\n\nFits on one screen.\n"})
	short := ansi.Strip(m.View())
	for _, line := range strings.Split(short, "\n") {
		if strings.HasSuffix(line, "━") || strings.HasSuffix(line, "┃") {
			t.Fatalf("minimap should be hidden when note fits on one screen: %q", line)
		}
	}
}
