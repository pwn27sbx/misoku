package rich

import (
	"image/draw"
	"testing"
)

func TestRichDiagramCenteredWhenNarrowAndFullWidthOffsetZero(t *testing.T) {
	fonts := testFonts(t)
	pal := testPalette()
	md := []byte("```mermaid\ngraph TD\nA --> B\n```\n\nParagraph after.\n")
	blocks := Parse(md)

	t.Run("narrow diagram centered and paragraph after stays at column left edge", func(t *testing.T) {
		const diagW = 20
		page := Layout(blocks, LayoutOptions{
			Width:   100,
			Fonts:   fonts,
			Palette: pal,
			Diagram: func(b Block) *Box {
				return &Box{
					W:    diagW,
					H:    6,
					Draw: func(draw.Image, int, int) {},
				}
			},
		})

		var diagItem *Item
		var paraItem *Item
		for i := range page.Items {
			it := &page.Items[i]
			if it.Kind == ItemBox && it.Box != nil {
				diagItem = it
			}
			if it.Kind == ItemText && it.Text == "Paragraph after." {
				paraItem = it
			}
		}
		if diagItem == nil {
			t.Fatalf("no diagram ItemBox in page")
		}
		if paraItem == nil {
			t.Fatalf("no paragraph ItemText in page")
		}
		colX0 := paraItem.X
		colW := page.Width - 2*colX0
		if colW <= diagW {
			t.Fatalf("setup: expected colW %d > diagW %d", colW, diagW)
		}
		wantX := colX0 + (colW-diagW)/2
		if diagItem.X != wantX {
			t.Fatalf("narrow diagram X = %d, want colX0(%d) + (%d - %d)/2 = %d",
				diagItem.X, colX0, colW, diagW, wantX)
		}
	})

	t.Run("full-width diagram keeps offset 0", func(t *testing.T) {
		page := Layout(blocks, LayoutOptions{
			Width:   100,
			Fonts:   fonts,
			Palette: pal,
			Diagram: func(b Block) *Box {
				return &Box{
					W:    200, // clamped to column width
					H:    6,
					Draw: func(draw.Image, int, int) {},
				}
			},
		})
		var diagItem *Item
		var paraItem *Item
		for i := range page.Items {
			it := &page.Items[i]
			if it.Kind == ItemBox && it.Box != nil {
				diagItem = it
			}
			if it.Kind == ItemText && it.Text == "Paragraph after." {
				paraItem = it
			}
		}
		if diagItem == nil || paraItem == nil {
			t.Fatalf("missing diagram or paragraph item")
		}
		if diagItem.X != paraItem.X {
			t.Fatalf("full-width diagram X = %d, want column left edge %d", diagItem.X, paraItem.X)
		}
	})
}
