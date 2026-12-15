package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/theme"
)

// StatusGlyph returns the glyph and theme colour for note status s:
// ● active (blue), ◐ on hold (yellow), ✓ completed (green), ✗ dropped (muted).
// ok is false for StatusNone or unknown values.
func StatusGlyph(s core.NoteStatus, th theme.Theme) (glyph string, color lipgloss.Color, ok bool) {
	switch s {
	case core.StatusActive:
		return "●", th.Blue, true
	case core.StatusOnHold:
		return "◐", th.Yellow, true
	case core.StatusCompleted:
		return "✓", th.Green, true
	case core.StatusDropped:
		return "✗", th.MutedFg, true
	}
	return "", "", false
}

// ProgressBar renders a task progress indicator ("▰▰▰▱ 3/4" when width > 0,
// or compact "3/4" when width <= 0) using Misoku's shared colour semantics:
// complete = theme Green, partial = theme Blue, none done = theme MutedFg.
// Returns "" when total <= 0 so notes without tasks stay quiet.
func ProgressBar(done, total, width int, th theme.Theme) string {
	return ProgressBarOn(done, total, width, th, "")
}

// ProgressBarOn renders ProgressBar on a specific cell background (empty keeps
// the terminal's background, safe for transparent themes).
func ProgressBarOn(done, total, width int, th theme.Theme, bg lipgloss.Color) string {
	if total <= 0 {
		return ""
	}
	if done < 0 {
		done = 0
	}
	if done > total {
		done = total
	}
	color := th.MutedFg
	switch {
	case done >= total:
		color = th.Green
	case done > 0:
		color = th.Blue
	}
	base := lipgloss.NewStyle()
	if bg != "" {
		base = base.Background(bg)
	}
	numStyle := base.Foreground(color)
	label := fmt.Sprintf("%d/%d", done, total)
	if width <= 0 {
		return numStyle.Render(label)
	}
	filled := (done*width + total/2) / total
	if done == total {
		filled = width
	} else if done > 0 && filled == 0 {
		filled = 1
	} else if done < total && filled >= width {
		filled = width - 1
	}
	empty := width - filled
	var b strings.Builder
	if filled > 0 {
		b.WriteString(numStyle.Render(strings.Repeat("▰", filled)))
	}
	if empty > 0 {
		b.WriteString(base.Foreground(th.MutedFg).Render(strings.Repeat("▱", empty)))
	}
	b.WriteString(base.Render(" "))
	b.WriteString(numStyle.Render(label))
	return b.String()
}
