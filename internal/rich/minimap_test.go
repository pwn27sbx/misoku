package rich_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/rich"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestRichHeadingMinimap(t *testing.T) {
	fonts, err := rich.LoadFonts(rich.FontConfig{})
	if err != nil {
		t.Fatalf("LoadFonts: %v", err)
	}
	pal := rich.PaletteFromTheme(theme.DefaultTheme())
	var b strings.Builder
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&b, "# Section %d\n\n", i)
		for j := 0; j < 6; j++ {
			fmt.Fprintf(&b, "Some paragraph text in section %d line %d.\n\n", i, j+1)
		}
	}
	doc := rich.Parse([]byte(b.String()))
	page := rich.Layout(doc, rich.LayoutOptions{Width: 68, Fonts: fonts, Palette: pal})
	v := rich.NewView(70, 14, fonts, pal, nil)
	v.SetPage(page)

	strip := v.MinimapColumn()
	if len(strip) != 14 {
		t.Fatalf("expected 14-row minimap column, got %d", len(strip))
	}
	joined := ansi.Strip(strings.Join(strip, "\n"))
	if !strings.Contains(joined, "━") {
		t.Fatalf("expected heading tick in rich minimap:\n%s", joined)
	}

	// Clicking bottom row jumps down.
	if !v.ClickMinimap(69, 13) || v.ScrollTop() == 0 {
		t.Fatalf("expected rich ClickMinimap to jump down, scrollTop=%d", v.ScrollTop())
	}

	// Turning minimap off returns nil strip.
	v.SetMinimap(false)
	if got := v.MinimapColumn(); got != nil {
		t.Fatalf("expected nil minimap column when disabled, got len=%d", len(got))
	}
}
