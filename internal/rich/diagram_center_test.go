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

	t.Run("asymmetric node column is centered within column", func(t *testing.T) {
		page := Layout(blocks, LayoutOptions{
			Width:   100,
			Fonts:   fonts,
			Palette: pal,
			Diagram: func(b Block) *Box {
				return &Box{
					W:         40,
					H:         6,
					ContentX0: 0,
					ContentX1: 20,
					Draw:      func(draw.Image, int, int) {},
				}
			},
		})
		var diagItem, paraItem *Item
		for i := range page.Items {
			it := &page.Items[i]
			if it.Kind == ItemBox && it.Box != nil {
				diagItem = it
			}
			if it.Kind == ItemText && it.Text == "Paragraph after." {
				paraItem = it
			}
		}
		colX0 := paraItem.X
		colW := page.Width - 2*colX0
		nodeCenter := diagItem.X + (diagItem.Box.ContentX0+diagItem.Box.ContentX1)/2
		colCenter := colX0 + colW/2
		diff := nodeCenter - colCenter
		if diff < 0 {
			diff = -diff
		}
		if diff > 1 {
			t.Fatalf("rich node center = %d, want col center %d (±1) [X=%d, colX0=%d, colW=%d]",
				nodeCenter, colCenter, diagItem.X, colX0, colW)
		}
	})

	t.Run("asymmetric node column shifts left just enough to fit right edge", func(t *testing.T) {
		page := Layout(blocks, LayoutOptions{
			Width:   50,
			Fonts:   fonts,
			Palette: pal,
			Diagram: func(b Block) *Box {
				return &Box{
					W:         40,
					H:         6,
					ContentX0: 0,
					ContentX1: 14,
					Draw:      func(draw.Image, int, int) {},
				}
			},
		})
		var diagItem, paraItem *Item
		for i := range page.Items {
			it := &page.Items[i]
			if it.Kind == ItemBox && it.Box != nil {
				diagItem = it
			}
			if it.Kind == ItemText && it.Text == "Paragraph after." {
				paraItem = it
			}
		}
		colX0 := paraItem.X
		colW := page.Width - 2*colX0
		wantX := colX0 + colW - 40
		if diagItem.X != wantX {
			t.Fatalf("clamped rich diagram X = %d, want %d (colX0=%d, colW=%d)", diagItem.X, wantX, colX0, colW)
		}
	})
}
