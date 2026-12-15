package rich_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/rich"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestVectorGlyphsRenderDistinctlyFromTofu(t *testing.T) {
	fonts, err := rich.LoadFonts(rich.FontConfig{})
	if err != nil {
		t.Fatalf("LoadFonts: %v", err)
	}
	pal := rich.PaletteFromTheme(theme.DefaultTheme())

	glyphs := []rune{'●', '◐', '✓', '✗', '▾', '▰', '▱', '☐', '☑'}
	for _, r := range glyphs {
		if !rich.IsVectorGlyph(r) {
			t.Fatalf("expected IsVectorGlyph(%q) == true", r)
		}
	}

	renderOne := func(s string) []byte {
		p := &rich.Page{
			Width:  6,
			Height: 2,
			Items: []rich.Item{{
				Kind:       rich.ItemText,
				X:          1,
				Y:          0,
				W:          4,
				H:          1,
				Text:       s,
				SizePx:     fonts.BodyPx,
				Color:      pal.Fg,
				BaselinePx: fonts.CellH - 4,
			}},
		}
		img := (&rich.Raster{Page: p, Fonts: fonts, Palette: pal}).Tile(0, 2)
		return rich.EncodePNG(img)
	}

	// Render a known unmapped private-use rune as the tofu baseline.
	tofu := renderOne("\uE999")
	seen := map[string]rune{}
	for _, r := range glyphs {
		pngBytes := renderOne(string(r))
		if bytes.Equal(pngBytes, tofu) {
			t.Fatalf("glyph %q rendered identically to tofu", r)
		}
		if prev, dup := seen[string(pngBytes)]; dup {
			t.Fatalf("glyph %q rendered identically to %q", r, prev)
		}
		seen[string(pngBytes)] = r
	}
}

func TestRichCardBacklinksShowBarAndCounts(t *testing.T) {
	fonts, err := rich.LoadFonts(rich.FontConfig{})
	if err != nil {
		t.Fatalf("LoadFonts: %v", err)
	}
	pal := rich.PaletteFromTheme(theme.DefaultTheme())
	doc := rich.Parse([]byte("# Sync\n\nBody.\n"))
	page := rich.Layout(doc, rich.LayoutOptions{
		Width:   80,
		Fonts:   fonts,
		Palette: pal,
		Card: &rich.NoteCard{
			Status:    core.StatusActive,
			Progress:  core.Progress{Done: 3, Total: 4},
			UpdatedAt: time.Now(),
			Backlinks: []rich.CardBacklink{
				{ID: "Roadmap.md", Title: "Roadmap", Status: core.StatusActive, Progress: core.Progress{Done: 1, Total: 2}},
				{ID: "Sprint.md", Title: "Sprint", Status: core.StatusCompleted, Progress: core.Progress{Done: 1, Total: 1}},
			},
		},
	})

	var joined strings.Builder
	for _, it := range page.Items {
		if it.Kind == rich.ItemText {
			joined.WriteString(it.Text + " ")
		}
	}
	got := joined.String()
	for _, want := range []string{"1/2", "1/1", "▰▰", "▱▱", "▰▰▰▰", "●", "✓"} {
		if !strings.Contains(got, want) {
			t.Fatalf("rich card backlinks missing %q in %q", want, got)
		}
	}
}
