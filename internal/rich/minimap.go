package rich

import (
	"fmt"
	"image/color"
)

// SetMinimap turns the 1-column right-edge heading minimap on or off.
func (v *View) SetMinimap(on bool) {
	v.minimap = on
}

func (v *View) minimapVisible() bool {
	return v.minimap &&
		v.Page != nil &&
		v.W >= 40 &&
		v.H >= 4 &&
		v.MaxScroll() > 0 &&
		len(v.Outline()) > 0
}

func (v *View) minimapHeadings() []Heading {
	all := v.Outline()
	if len(all) <= 12 {
		return all
	}
	out := make([]Heading, 0, 12)
	for _, h := range all {
		if h.Level <= 2 {
			out = append(out, h)
			if len(out) == 12 {
				break
			}
		}
	}
	return out
}

func fgRGBA(c color.RGBA, glyph string) string {
	if c.A == 0 {
		return glyph
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", c.R, c.G, c.B, glyph)
}

// MinimapColumn returns the H-row 1-column heading minimap strip, or nil when
// hidden.
func (v *View) MinimapColumn() []string {
	if !v.minimapVisible() {
		return nil
	}
	heads := v.minimapHeadings()
	if len(heads) == 0 {
		return nil
	}
	total := max(v.Page.Height, 1)
	h := v.H
	ticks := make(map[int]Heading, len(heads))
	activeIdx := 0
	for i, hd := range heads {
		if hd.Row <= v.scroll+1 {
			activeIdx = i
		}
	}
	activeTick := -1
	for i, hd := range heads {
		y := hd.Row * (h - 1) / max(total-1, 1)
		y = min(max(y, 0), h-1)
		if _, exists := ticks[y]; !exists || hd.Level < ticks[y].Level {
			ticks[y] = hd
		}
		if i == activeIdx {
			activeTick = y
		}
	}
	thumbTop := v.scroll * h / total
	thumbLen := max(h*h/total, 1)
	thumbBot := min(thumbTop+thumbLen-1, h-1)

	out := make([]string, h)
	for y := 0; y < h; y++ {
		cell := fgRGBA(v.Palette.Rule, "│")
		if y >= thumbTop && y <= thumbBot {
			cell = fgRGBA(v.Palette.Muted, "┃")
		}
		if hd, ok := ticks[y]; ok {
			g := "─"
			if hd.Level == 1 {
				g = "━"
			}
			if y == activeTick {
				cell = fgRGBA(v.Palette.Link, "━")
			} else {
				cell = fgRGBA(v.Palette.Muted, g)
			}
		}
		out[y] = cell
	}
	return out
}

// ClickMinimap handles a click at view-relative (x, y) on the right-edge
// minimap column, jumping to the nearest heading when visible.
func (v *View) ClickMinimap(x, y int) bool {
	if !v.minimapVisible() || x != v.W-1 || y < 0 || y >= v.H {
		return false
	}
	heads := v.minimapHeadings()
	total := max(v.Page.Height, 1)
	bestDist := v.H + 1
	best := heads[0]
	for _, hd := range heads {
		ty := hd.Row * (v.H - 1) / max(total-1, 1)
		d := ty - y
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist = d
			best = hd
		}
	}
	v.GoToLine(best.Line)
	return true
}
