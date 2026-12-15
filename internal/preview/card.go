package preview

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/theme"
	"github.com/pwn27sbx/misoku/internal/ui"
)

// HitStatus is the clickable status row in the note card; clicking it opens
// the quick status picker.
const HitStatus = "card:status"

// CardBacklink is one entry in the note card's "Linked to this note" list.
type CardBacklink struct {
	ID       string
	Title    string
	Line     int
	Status   core.NoteStatus
	Progress core.Progress
}

// NoteCard holds the top-of-note metadata shown in Variant A: status, task
// progress, relative Updated time, optional front-matter Created date, and
// backlinks with their own status and progress.
type NoteCard struct {
	Status    core.NoteStatus
	Progress  core.Progress
	UpdatedAt time.Time
	Created   string // only populated when front matter explicitly has created:
	Backlinks []CardBacklink
}

// Empty reports whether the card has nothing to show (quiet by default).
func (c *NoteCard) Empty() bool {
	return c == nil || (c.Status == core.StatusNone && c.Progress.Total == 0 && len(c.Backlinks) == 0)
}

const maxCardBacklinks = 5

// CardRows renders card at width columns using th and returns the formatted
// rows (including a trailing blank separator row) along with 0-based clickable
// Hit entries. Both the preview compiler and the raw Markdown editor header
// call CardRows so they stay visually identical.
func CardRows(card *NoteCard, width int, th theme.Theme) ([]string, []Hit) {
	if card.Empty() || width < 6 {
		return nil, nil
	}
	st := newStyles(th)
	inner := max(width-2, 4)
	border := st.rule
	keyStyle := st.muted
	valStyle := st.text

	var out []string
	var hits []Hit

	emitCardRow := func(content string) int {
		row := len(out)
		maxContent := max(inner-2, 1)
		w := ansi.StringWidth(content)
		if w > maxContent {
			content = ansi.Truncate(content, maxContent, "…")
			w = ansi.StringWidth(content)
		}
		padW := max(inner-2-w, 0)
		out = append(out, border.Render("│")+" "+content+strings.Repeat(" ", padW)+" "+border.Render("│"))
		return row
	}

	out = append(out, border.Render("╭"+strings.Repeat("─", inner)+"╮"))

	// Status row (clickable -> opens status picker).
	statusLabel := cardStatusLabel(card.Status)
	var statusVal string
	if g, col, ok := ui.StatusGlyph(card.Status, st.th); ok {
		statusVal = lipgloss.NewStyle().Foreground(col).Render(g) + " " + valStyle.Bold(true).Render(statusLabel+" ▾")
	} else {
		statusVal = st.muted.Render("— " + statusLabel + " ▾")
	}
	var statusContent string
	if inner >= 24 {
		statusContent = keyStyle.Render(pad(i18n.T(i18n.PreviewCardStatus), 9)) + statusVal
	} else {
		statusContent = statusVal
	}
	statusRow := emitCardRow(statusContent)
	hits = append(hits, Hit{Row: statusRow, H: 1, X0: 0, X1: width, Kind: HitStatus, Line: -1})

	// Progress row (only when note has tasks).
	if card.Progress.Total > 0 {
		barColor := st.th.MutedFg
		switch {
		case card.Progress.Done >= card.Progress.Total:
			barColor = st.th.Green
		case card.Progress.Done > 0:
			barColor = st.th.Blue
		}
		tasksStyle := lipgloss.NewStyle().Foreground(barColor).Bold(true)
		switch {
		case inner >= 34:
			barOnly := ui.ProgressBar(card.Progress.Done, card.Progress.Total, 4, st.th)
			// Strip trailing " d/t" from barOnly so we can display "3 of 4 tasks".
			if sp := strings.LastIndex(barOnly, " "); sp > 0 {
				barOnly = barOnly[:sp]
			}
			tasksText := tasksStyle.Render(i18n.T(i18n.PreviewCardTasks, card.Progress.Done, card.Progress.Total))
			emitCardRow(keyStyle.Render(pad(i18n.T(i18n.PreviewCardProgress), 9)) + barOnly + "  " + tasksText)
		case inner >= 24:
			// Narrow pane: drop the bar first, keep the count.
			tasksText := tasksStyle.Render(i18n.T(i18n.PreviewCardTasks, card.Progress.Done, card.Progress.Total))
			emitCardRow(keyStyle.Render(pad(i18n.T(i18n.PreviewCardProgress), 9)) + tasksText)
		default:
			emitCardRow(tasksStyle.Render(fmt.Sprintf("%d/%d", card.Progress.Done, card.Progress.Total)))
		}
	}

	// Updated / Created row.
	if !card.UpdatedAt.IsZero() || card.Created != "" {
		var parts []string
		if !card.UpdatedAt.IsZero() {
			if inner >= 24 {
				parts = append(parts, keyStyle.Render(pad(i18n.T(i18n.PreviewCardUpdated), 9))+valStyle.Render(relativeTime(card.UpdatedAt)))
			} else {
				parts = append(parts, valStyle.Render(relativeTime(card.UpdatedAt)))
			}
		}
		if card.Created != "" {
			if len(parts) > 0 {
				parts = append(parts, "    "+keyStyle.Render(i18n.T(i18n.PreviewCardCreated)+"  ")+valStyle.Render(card.Created))
			} else if inner >= 24 {
				parts = append(parts, keyStyle.Render(pad(i18n.T(i18n.PreviewCardCreated), 9))+valStyle.Render(card.Created))
			} else {
				parts = append(parts, valStyle.Render(card.Created))
			}
		}
		emitCardRow(strings.Join(parts, ""))
	}

	// Linked to this note (max 5 + "and N more…").
	if len(card.Backlinks) > 0 {
		out = append(out, border.Render("├"+strings.Repeat("─", inner)+"┤"))
		emitCardRow(st.muted.Bold(true).Render(i18n.T(i18n.PreviewCardLinked, len(card.Backlinks))))
		shown := min(len(card.Backlinks), maxCardBacklinks)
		for _, bl := range card.Backlinks[:shown] {
			right := ""
			if inner >= 18 {
				if g, col, ok := ui.StatusGlyph(bl.Status, st.th); ok {
					right = lipgloss.NewStyle().Foreground(col).Render(g)
				}
			}
			if bl.Progress.Total > 0 && inner >= 28 {
				barW := 4
				if inner < 46 {
					barW = 0
				}
				pb := ui.ProgressBar(bl.Progress.Done, bl.Progress.Total, barW, st.th)
				if right != "" {
					right += " " + pb
				} else {
					right = pb
				}
			}
			rightW := ansi.StringWidth(right)
			availLeft := max(inner-2, 4)
			if rightW > 0 {
				availLeft = max(inner-2-rightW-2, 4)
			}
			title := ui.Truncate("󰈙 "+bl.Title, availLeft)
			left := st.link.Render(title)
			lineContent := left
			if right != "" {
				gap := max(inner-2-ansi.StringWidth(left)-rightW, 1)
				lineContent += strings.Repeat(" ", gap) + right
			}
			row := emitCardRow(lineContent)
			hits = append(hits, Hit{Row: row, H: 1, X0: 0, X1: width, Kind: HitNoteLink, Arg: bl.ID, Index: bl.Line, Line: -1})
		}
		if extra := len(card.Backlinks) - shown; extra > 0 {
			emitCardRow(st.muted.Italic(true).Render(i18n.T(i18n.PreviewCardAndMore, extra)))
		}
	}

	out = append(out, border.Render("╰"+strings.Repeat("─", inner)+"╯"))
	out = append(out, "")
	return out, hits
}

func (c *compiler) noteCard(card *NoteCard) {
	rows, hits := CardRows(card, c.width, c.st.th)
	if len(rows) == 0 {
		return
	}
	base := len(c.out)
	for _, r := range rows {
		c.emit(r)
	}
	for _, h := range hits {
		h.Row += base
		c.hits = append(c.hits, h)
	}
}

func cardStatusLabel(s core.NoteStatus) string {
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

func relativeTime(t time.Time) string {
	d := now().Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return i18n.T(i18n.PreviewCardJustNow)
	case d < time.Hour:
		return i18n.T(i18n.PreviewCardMinsAgo, int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.T(i18n.PreviewCardHoursAgo, int(d.Hours()))
	default:
		days := int(d.Hours() / 24)
		if days < 1 {
			days = 1
		}
		return i18n.T(i18n.PreviewCardDaysAgo, days)
	}
}

// FormatRelativeTime formats t relative to now in the active UI language.
func FormatRelativeTime(t time.Time) string {
	return relativeTime(t)
}

func startsWithHeading(lines []string) bool {
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		return headingRegex.MatchString(t)
	}
	return false
}

var _ = fmt.Sprintf
