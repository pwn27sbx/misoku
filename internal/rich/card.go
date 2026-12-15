package rich

import (
	"fmt"
	"strings"
	"time"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/preview"
)

// CardBacklink is one backlink entry displayed inside the Rich View note card.
type CardBacklink struct {
	ID       string
	Title    string
	Status   core.NoteStatus
	Progress core.Progress
}

// NoteCard holds top-of-note metadata for the Rich View Variant A card.
type NoteCard struct {
	Status    core.NoteStatus
	Progress  core.Progress
	UpdatedAt time.Time
	Created   string
	Backlinks []CardBacklink
}

// Empty reports whether the card has nothing to show (quiet by default).
func (c *NoteCard) Empty() bool {
	return c == nil || (c.Status == core.StatusNone && c.Progress.Total == 0 && len(c.Backlinks) == 0)
}

const maxRichCardBacklinks = 5

func (l *layouter) noteCard(card *NoteCard) {
	if card.Empty() {
		return
	}
	startY := l.y
	size := l.f.BodyPx * 0.92
	base := l.baseline(size)
	keyW := min(10, max(l.content/4, 6))
	valX := l.x0 + 1 + keyW
	valW := max(l.content-2-keyW, 6)

	// Top border rule.
	l.emit(Item{Kind: ItemRect, X: l.x0, Y: l.y, W: l.content, H: 1, Thin: true, Color: l.pal.Rule})
	l.y++

	// Status row.
	l.emit(Item{Kind: ItemText, X: l.x0 + 1, Y: l.y, W: keyW, H: 1, Text: i18n.T(i18n.PreviewCardStatus), SizePx: size, Color: l.pal.Muted, BaselinePx: base})
	statusText := richStatusLabel(card.Status)
	if g, col, ok := l.statusGlyph(card.Status); ok {
		l.emit(Item{Kind: ItemText, X: valX, Y: l.y, W: 2, H: 1, Text: g, SizePx: size, Color: col, BaselinePx: base})
		l.emit(Item{Kind: ItemText, X: valX + 2, Y: l.y, W: max(valW-2, 4), H: 1, Text: statusText + " ▾", SizePx: size, Bold: true, Color: l.pal.Fg, BaselinePx: base})
	} else {
		l.emit(Item{Kind: ItemText, X: valX, Y: l.y, W: valW, H: 1, Text: "— " + statusText + " ▾", SizePx: size, Color: l.pal.Muted, BaselinePx: base})
	}
	l.y++

	// Progress row.
	if card.Progress.Total > 0 {
		l.emit(Item{Kind: ItemText, X: l.x0 + 1, Y: l.y, W: keyW, H: 1, Text: i18n.T(i18n.PreviewCardProgress), SizePx: size, Color: l.pal.Muted, BaselinePx: base})
		filled := progressFilled(card.Progress, 4)
		pCol := l.progressColor(card.Progress)
		barX := valX
		if filled > 0 {
			l.emit(Item{Kind: ItemText, X: barX, Y: l.y, W: filled + 1, H: 1, Text: strings.Repeat("▰", filled), SizePx: size, Color: pCol, BaselinePx: base})
		}
		if empty := 4 - filled; empty > 0 {
			l.emit(Item{Kind: ItemText, X: barX + filled, Y: l.y, W: empty + 1, H: 1, Text: strings.Repeat("▱", empty), SizePx: size, Color: l.pal.Muted, BaselinePx: base})
		}
		tasksLabel := i18n.T(i18n.PreviewCardTasks, card.Progress.Done, card.Progress.Total)
		l.emit(Item{Kind: ItemText, X: barX + 5, Y: l.y, W: max(valW-5, 4), H: 1, Text: tasksLabel, SizePx: size, Bold: true, Color: pCol, BaselinePx: base})
		l.y++
	}

	// Updated / Created row.
	if !card.UpdatedAt.IsZero() || card.Created != "" {
		var parts []string
		if !card.UpdatedAt.IsZero() {
			parts = append(parts, i18n.T(i18n.PreviewCardUpdated)+" "+preview.FormatRelativeTime(card.UpdatedAt))
		}
		if card.Created != "" {
			parts = append(parts, i18n.T(i18n.PreviewCardCreated)+" "+card.Created)
		}
		l.emit(Item{Kind: ItemText, X: l.x0 + 1, Y: l.y, W: l.content - 2, H: 1, Text: strings.Join(parts, "   ·   "), SizePx: size, Color: l.pal.Muted, BaselinePx: base})
		l.y++
	}

	// Backlinks section ("Linked to this note").
	if len(card.Backlinks) > 0 {
		l.emit(Item{Kind: ItemRect, X: l.x0 + 1, Y: l.y, W: l.content - 2, H: 1, Thin: true, Color: l.pal.Rule})
		l.y++
		l.emit(Item{Kind: ItemText, X: l.x0 + 1, Y: l.y, W: l.content - 2, H: 1, Text: i18n.T(i18n.PreviewCardLinked, len(card.Backlinks)), SizePx: size, Bold: true, Color: l.pal.Muted, BaselinePx: base})
		l.y++
		shown := min(len(card.Backlinks), maxRichCardBacklinks)
		for _, bl := range card.Backlinks[:shown] {
			rowY := l.y
			rightW := 0
			hasGlyph := false
			g, gCol, ok := l.statusGlyph(bl.Status)
			if ok {
				hasGlyph = true
				rightW += 2
			}
			var countStr string
			if bl.Progress.Total > 0 {
				countStr = fmt.Sprintf("%d/%d", bl.Progress.Done, bl.Progress.Total)
				rightW += 6 + len(countStr)
			}
			titleW := max(l.content-2-rightW-2, 10)
			l.emit(Item{Kind: ItemText, X: l.x0 + 1, Y: rowY, W: titleW, H: 1, Text: bl.Title, SizePx: size, Color: l.pal.Link, BaselinePx: base})
			l.page.Links = append(l.page.Links, LinkBox{Row: rowY, X0: l.x0 + 1, X1: l.x0 + 1 + titleW, Target: bl.ID})

			rx := l.x0 + l.content - 1 - rightW
			if hasGlyph {
				l.emit(Item{Kind: ItemText, X: rx, Y: rowY, W: 2, H: 1, Text: g, SizePx: size, Color: gCol, BaselinePx: base})
				rx += 2
			}
			if bl.Progress.Total > 0 {
				filled := progressFilled(bl.Progress, 4)
				pCol := l.progressColor(bl.Progress)
				if filled > 0 {
					l.emit(Item{Kind: ItemText, X: rx, Y: rowY, W: filled + 1, H: 1, Text: strings.Repeat("▰", filled), SizePx: size, Color: pCol, BaselinePx: base})
				}
				if empty := 4 - filled; empty > 0 {
					l.emit(Item{Kind: ItemText, X: rx + filled, Y: rowY, W: empty + 1, H: 1, Text: strings.Repeat("▱", empty), SizePx: size, Color: l.pal.Muted, BaselinePx: base})
				}
				l.emit(Item{Kind: ItemText, X: rx + 6, Y: rowY, W: len(countStr) + 1, H: 1, Text: countStr, SizePx: size, Color: pCol, BaselinePx: base})
			}
			l.y++
		}
		if extra := len(card.Backlinks) - shown; extra > 0 {
			l.emit(Item{Kind: ItemText, X: l.x0 + 1, Y: l.y, W: l.content - 2, H: 1, Text: i18n.T(i18n.PreviewCardAndMore, extra), SizePx: size, Italic: true, Color: l.pal.Muted, BaselinePx: base})
			l.y++
		}
	}

	// Bottom border rule + soft background tint inserted behind the card items.
	l.emit(Item{Kind: ItemRect, X: l.x0, Y: l.y, W: l.content, H: 1, Thin: true, Color: l.pal.Rule})
	l.y++
	if l.pal.CodeBg.A != 0 && l.y > startY+1 {
		bg := Item{Kind: ItemRect, X: l.x0, Y: startY, W: l.content, H: l.y - startY, Color: l.pal.CodeBg}
		l.page.Items = append([]Item{bg}, l.page.Items...)
	}
	l.y += blockGap
}

func progressFilled(p core.Progress, width int) int {
	if p.Total <= 0 || p.Done <= 0 {
		return 0
	}
	if p.Done >= p.Total {
		return width
	}
	filled := (p.Done*width + p.Total/2) / p.Total
	if filled == 0 {
		return 1
	}
	if filled >= width {
		return width - 1
	}
	return filled
}

func richStatusLabel(s core.NoteStatus) string {
	switch s {
	case core.StatusActive:
		return i18n.T(i18n.PreviewCardStatusActive)
	case core.StatusOnHold:
		return i18n.T(i18n.PreviewCardStatusOnHold)
	case core.StatusCompleted:
		return i18n.T(i18n.PreviewCardStatusDone)
	case core.StatusDropped:
		return i18n.T(i18n.PreviewCardStatusDrop)
	default:
		return i18n.T(i18n.PreviewCardStatusNone)
	}
}
