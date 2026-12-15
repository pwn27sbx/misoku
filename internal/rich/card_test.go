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

	// Title -> card -> filtered properties (status/created hidden, tags kept).
	docFM := rich.Parse([]byte("---\nstatus: active\ncreated: 2026-12-01\ntags: sync, backend\n---\n# Sync Engine\n\nBody text.\n"))
	pageFM := rich.Layout(docFM, rich.LayoutOptions{
		Width:   70,
		Fonts:   fonts,
		Palette: pal,
		Card: &rich.NoteCard{
			Status:    core.StatusActive,
			Progress:  core.Progress{Done: 1, Total: 2},
			UpdatedAt: time.Now().Add(-24 * time.Hour),
			Created:   "2026-12-01",
		},
	})
	yTitle, yCard, yTags := -1, -1, -1
	for _, it := range pageFM.Items {
		if it.Kind != rich.ItemText {
			continue
		}
		if strings.Contains(it.Text, "Sync Engine") && yTitle < 0 {
			yTitle = it.Y
		}
		if strings.Contains(it.Text, "Active") && yCard < 0 {
			yCard = it.Y
		}
		if it.Text == "tags" && yTags < 0 {
			yTags = it.Y
		}
		if it.Text == "status" || it.Text == "created" {
			t.Fatalf("rich properties table must hide %q while card shows it", it.Text)
		}
	}
	if !(yTitle >= 0 && yTitle < yCard && yCard < yTags) {
		t.Fatalf("want rich order title (%d) < card (%d) < tags (%d)", yTitle, yCard, yTags)
	}

	// Note without leading heading puts card at the top, before properties and body.
	docNoH := rich.Parse([]byte("---\nstatus: active\ntags: ops\n---\nPlain paragraph.\n"))
	pageNoH := rich.Layout(docNoH, rich.LayoutOptions{
		Width:   70,
		Fonts:   fonts,
		Palette: pal,
		Card: &rich.NoteCard{
			Status:    core.StatusActive,
			UpdatedAt: time.Now(),
		},
	})
	yC, yT, yB := -1, -1, -1
	for _, it := range pageNoH.Items {
		if it.Kind != rich.ItemText {
			continue
		}
		if strings.Contains(it.Text, "Active") && yC < 0 {
			yC = it.Y
		}
		if it.Text == "tags" && yT < 0 {
			yT = it.Y
		}
		if strings.Contains(it.Text, "Plain paragraph") && yB < 0 {
			yB = it.Y
		}
	}
	if !(yC >= 0 && yC < yT && yT < yB) {
		t.Fatalf("want no-heading rich order card (%d) < tags (%d) < body (%d)", yC, yT, yB)
	}
}
