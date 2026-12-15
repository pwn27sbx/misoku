package rich

import (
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
		filled := (card.Progress.Done*4 + card.Progress.Total/2) / card.Progress.Total
		if card.Progress.Done >= card.Progress.Total {
			filled = 4
		} else if card.Progress.Done > 0 && filled == 0 {
			filled = 1
		} else if card.Progress.Done < card.Progress.Total && filled >= 4 {
			filled = 3
		}
		bar := strings.Repeat("▰", filled) + strings.Repeat("▱", 4-filled)
		pCol := l.progressColor(card.Progress)
		tasksLabel := i18n.T(i18n.PreviewCardTasks, card.Progress.Done, card.Progress.Total)
		l.emit(Item{Kind: ItemText, X: valX, Y: l.y, W: valW, H: 1, Text: bar + "  " + tasksLabel, SizePx: size, Bold: true, Color: pCol, BaselinePx: base})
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
			titleW := max(l.content-14, 10)
			l.emit(Item{Kind: ItemText, X: l.x0 + 1, Y: rowY, W: titleW, H: 1, Text: bl.Title, SizePx: size, Color: l.pal.Link, BaselinePx: base})
			l.page.Links = append(l.page.Links, LinkBox{Row: rowY, X0: l.x0 + 1, X1: l.x0 + 1 + titleW, Target: bl.ID})
			var badge strings.Builder
			badgeCol := l.pal.Muted
			if g, col, ok := l.statusGlyph(bl.Status); ok {
				badge.WriteString(g)
				badgeCol = col
			}
			if bl.Progress.Total > 0 {
				if badge.Len() > 0 {
					badge.WriteByte(' ')
				}
				badge.WriteString(strings.Repeat("▰", min(max((bl.Progress.Done*4+bl.Progress.Total/2)/bl.Progress.Total, 0), 4)))
				badgeCol = l.progressColor(bl.Progress)
			}
			if badge.Len() > 0 {
				l.emit(Item{Kind: ItemText, X: l.x0 + l.content - 11, Y: rowY, W: 10, H: 1, Text: badge.String(), SizePx: size, Color: badgeCol, BaselinePx: base})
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
