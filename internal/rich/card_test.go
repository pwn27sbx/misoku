package rich_test

import (
	"strings"
	"testing"
	"time"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/rich"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestRichNoteCardVariantAAndQuiet(t *testing.T) {
	fonts, err := rich.LoadFonts(rich.FontConfig{})
	if err != nil {
		t.Fatalf("LoadFonts: %v", err)
	}
	pal := rich.PaletteFromTheme(theme.DefaultTheme())
	doc := rich.Parse([]byte("# Sync Engine\n\nBody text.\n"))

	// Quiet when empty.
	base := rich.Layout(doc, rich.LayoutOptions{Width: 70, Fonts: fonts, Palette: pal})
	empty := rich.Layout(doc, rich.LayoutOptions{Width: 70, Fonts: fonts, Palette: pal, Card: &rich.NoteCard{UpdatedAt: time.Now()}})
	if len(base.Items) != len(empty.Items) {
		t.Fatalf("empty rich card should add no items: base=%d empty=%d", len(base.Items), len(empty.Items))
	}

	// Populated Variant A card.
	page := rich.Layout(doc, rich.LayoutOptions{
		Width:   70,
		Fonts:   fonts,
		Palette: pal,
		Card: &rich.NoteCard{
			Status:    core.StatusActive,
			Progress:  core.Progress{Done: 3, Total: 4},
			UpdatedAt: time.Now().Add(-48 * time.Hour),
			Created:   "2026-12-01",
			Backlinks: []rich.CardBacklink{
				{ID: "Roadmap.md", Title: "Q4 Roadmap", Status: core.StatusActive, Progress: core.Progress{Done: 2, Total: 4}},
			},
		},
	})
	var text strings.Builder
	for _, it := range page.Items {
		if it.Kind == rich.ItemText {
			text.WriteString(it.Text + " ")
		}
	}
	got := text.String()
	for _, want := range []string{"Active", "3 of 4", "2026-12-01", "Q4 Roadmap"} {
		if !strings.Contains(got, want) {
			t.Fatalf("rich card missing %q in %q", want, got)
		}
	}
	if len(page.Links) == 0 {
		t.Fatalf("expected backlink LinkBox in rich card")
	}
}
