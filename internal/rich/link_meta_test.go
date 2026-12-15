package rich_test

import (
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/rich"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestRichLinksShowStatusAndProgress(t *testing.T) {
	fonts, err := rich.LoadFonts(rich.FontConfig{})
	if err != nil {
		t.Fatalf("LoadFonts: %v", err)
	}
	pal := rich.PaletteFromTheme(theme.DefaultTheme())
	doc := rich.Parse([]byte("Review [[Sync]] and [Auth](Auth.md) and [[Quiet]].\n"))
	page := rich.Layout(doc, rich.LayoutOptions{
		Width:   70,
		Fonts:   fonts,
		Palette: pal,
		LinkMeta: func(target string) (core.NoteStatus, core.Progress) {
			switch target {
			case "Sync":
				return core.StatusActive, core.Progress{Done: 3, Total: 4}
			case "Auth.md":
				return core.StatusCompleted, core.Progress{Done: 6, Total: 6}
			}
			return core.StatusNone, core.Progress{}
		},
	})

	var joined strings.Builder
	for _, it := range page.Items {
		if it.Kind == rich.ItemText {
			joined.WriteString(it.Text)
		}
	}
	text := joined.String()
	if !strings.Contains(text, "●") || !strings.Contains(text, "3/4") {
		t.Fatalf("rich page missing Sync badge, got %q", text)
	}
	if !strings.Contains(text, "✓") || !strings.Contains(text, "6/6") {
		t.Fatalf("rich page missing Auth badge, got %q", text)
	}
	if len(page.Links) < 2 {
		t.Fatalf("expected at least 2 link boxes, got %+v", page.Links)
	}
}
