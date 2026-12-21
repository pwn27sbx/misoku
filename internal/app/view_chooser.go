package app

import (
	"fmt"
	"strings"

	"github.com/pwn27sbx/misoku/internal/config"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/highlight"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/theme"
	"github.com/pwn27sbx/misoku/internal/ui"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const chooserWideBreakpoint = 90

const chooserSampleMarkdown = `---
status: active
---
# Release Notes

- [x] Sync engine
- [ ] View chooser

See [[Roadmap]].

| Area | State |
| --- | --- |
| Core | Ready |`

const chooserNarrowSample = `# Release Notes
- [x] Sync engine
- [ ] View chooser`

type chooserOption struct {
	value    string
	shortcut string
	title    func() string
	desc     func() string
	rec      bool
}

var chooserOptions = [4]chooserOption{
	{
		value:    "mixed",
		shortcut: "Space p",
		title:    func() string { return i18n.T(i18n.AppViewChooserMixed) },
		desc:     func() string { return i18n.T(i18n.AppViewChooserMixedD) },
		rec:      true,
	},
	{
		value:    "split",
		shortcut: "Default",
		title:    func() string { return i18n.T(i18n.AppViewChooserSplit) },
		desc:     func() string { return i18n.T(i18n.AppViewChooserSplitD) },
	},
	{
		value:    "editor",
		shortcut: "Space r",
		title:    func() string { return i18n.T(i18n.AppViewChooserEditor) },
		desc:     func() string { return i18n.T(i18n.AppViewChooserEditorD) },
	},
	{
		value:    "rich",
		shortcut: "Space V",
		title:    func() string { return i18n.T(i18n.AppViewChooserRich) },
		desc:     func() string { return i18n.T(i18n.AppViewChooserRichD) },
	},
}

type chooserRect struct {
	x0, y0, x1, y1 int
}

// viewChooser is the full-screen in-app default view selector shown on first
// launch (when default_view is unset) or reopened from the command palette.
type viewChooser struct {
	sel          int
	rects        [4]chooserRect
	wide         bool
	firstLaunch  bool
	fromSettings bool
}

func chooserIndexFor(raw string) int {
	norm, _ := config.ParseDefaultView(raw)
	for i, opt := range chooserOptions {
		if opt.value == norm {
			return i
		}
	}
	return 0
}

// WithChooseView shows the first-launch default view chooser once the home
// screen opens and fits the terminal. Opt-in, like WithLearnOffer, so test
// harnesses and non-interactive subcommands never see it.
func WithChooseView(on bool) Option {
	return func(m *Model) { m.chooseViewPending = on }
}

// offerChooseView opens the first-launch view chooser on the home screen
// before the tutorial offer. Below MinTermWidth/MinTermHeight it defers so a
// blind Enter can never answer it while hidden behind the too-small notice.
func (m *Model) offerChooseView() {
	if m.viewChooser != nil {
		if m.width < MinTermWidth || m.height < MinTermHeight {
			m.viewChooser = nil
		}
		return
	}
	if !m.chooseViewPending || m.viewMode != viewModeDashboard || m.modalOpen() {
		return
	}
	if m.width < MinTermWidth || m.height < MinTermHeight {
		return
	}
	m.viewChooser = &viewChooser{sel: 0, firstLaunch: true} // Mixed view pre-selected
}

// openViewChooser opens the default view chooser from the command palette at
// any time, pre-selecting Mixed view.
func (m *Model) openViewChooser() tea.Cmd {
	m.viewChooser = &viewChooser{sel: 0}
	return nil
}

// openViewChooserFromSettings opens the default view chooser from the Settings
// menu with the current default_view pre-selected. Esc cancels back to Settings
// without saving.
func (m *Model) openViewChooserFromSettings() tea.Cmd {
	m.viewChooser = &viewChooser{sel: chooserIndexFor(m.defaultView), fromSettings: true}
	return nil
}

type viewChosenMsg struct {
	err  error
	view string
}

// chooseDefaultView applies the chosen view, closes the chooser, and persists
// default_view atomically in a tea.Cmd (never in Update).
func (m *Model) chooseDefaultView(choice string) tea.Cmd {
	fromSettings := m.viewChooser != nil && m.viewChooser.fromSettings
	m.chooseViewPending = false
	m.viewChooser = nil
	m.defaultView = choice
	if fromSettings {
		m.openSettingsAt(settingDefaultView)
		m.changed(settingDefaultView, m.defaultViewName())
	} else {
		m.applyDefaultView(choice)
	}
	path := m.configPath
	prefs := m.prefs()
	return func() tea.Msg {
		if path == "" {
			return viewChosenMsg{view: choice}
		}
		prefs.mu.Lock()
		defer prefs.mu.Unlock()
		return viewChosenMsg{err: config.SetDefaultView(path, choice), view: choice}
	}
}

func (c *viewChooser) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m.requestQuit(false)
		case "esc":
			if c.firstLaunch {
				return m.chooseDefaultView("split")
			}
			m.viewChooser = nil
			if c.fromSettings {
				m.openSettingsAt(settingDefaultView)
			}
			return nil
		case "enter", " ":
			return m.chooseDefaultView(chooserOptions[c.sel].value)
		case "1":
			return m.chooseDefaultView(chooserOptions[0].value)
		case "2":
			return m.chooseDefaultView(chooserOptions[1].value)
		case "3":
			return m.chooseDefaultView(chooserOptions[2].value)
		case "4":
			return m.chooseDefaultView(chooserOptions[3].value)
		case "left", "h":
			if c.wide {
				if c.sel%2 == 1 {
					c.sel--
				}
			} else {
				c.sel = (c.sel + 3) % 4
			}
		case "right", "l":
			if c.wide {
				if c.sel%2 == 0 {
					c.sel++
				}
			} else {
				c.sel = (c.sel + 1) % 4
			}
		case "up", "k":
			if c.wide {
				if c.sel >= 2 {
					c.sel -= 2
				}
			} else {
				c.sel = (c.sel + 3) % 4
			}
		case "down", "j":
			if c.wide {
				if c.sel < 2 {
					c.sel += 2
				}
			} else {
				c.sel = (c.sel + 1) % 4
			}
		case "tab":
			c.sel = (c.sel + 1) % 4
		case "shift+tab":
			c.sel = (c.sel + 3) % 4
		}
	case tea.MouseMsg:
		// Swallow every mouse event while chooser is open so clicks never leak.
		if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
			return nil
		}
		for i, r := range c.rects {
			if r.x1 > r.x0 && msg.X >= r.x0 && msg.X < r.x1 && msg.Y >= r.y0 && msg.Y < r.y1 {
				c.sel = i
				return m.chooseDefaultView(chooserOptions[i].value)
			}
		}
	}
	return nil
}

func (c *viewChooser) view(m *Model) string {
	th := m.theme
	w, h := m.width, m.height
	c.wide = w >= chooserWideBreakpoint

	baseBg := lipgloss.NewStyle()
	if th.Bg != "" {
		baseBg = baseBg.Background(th.Bg)
	}
	titleSt := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	brandSt := lipgloss.NewStyle().Foreground(th.Blue).Bold(true)
	subSt := lipgloss.NewStyle().Foreground(th.GreyFg2)
	footSt := lipgloss.NewStyle().Foreground(th.GreyFg2)

	maxLine := max(w-4, 20)
	header := strings.Join([]string{
		brandSt.Render(ui.Truncate("󱗞  MISOKU", maxLine)),
		titleSt.Render(ui.Truncate(i18n.T(i18n.AppViewChooserTitle), maxLine)),
		subSt.Render(ui.Truncate(i18n.T(i18n.AppViewChooserSub), maxLine)),
	}, "\n")
	headerH := 3

	footerText := footSt.Render(ui.Truncate(i18n.T(i18n.AppViewChooserFoot), maxLine))
	hintsKey := i18n.AppViewChooserHintsCancel
	if c.firstLaunch {
		hintsKey = i18n.AppViewChooserHints
	}
	hintsText := subSt.Render(ui.Truncate(i18n.T(hintsKey), maxLine))
	footerBlock := footerText + "\n" + hintsText
	footerH := 2

	availH := max(h-headerH-footerH-2, 8)
	var grid string
	var gridW, gridH int

	if c.wide {
		gridW = min(w-4, 114)
		gapX := 2
		cardW := max((gridW-gapX)/2, 36)
		gridW = cardW*2 + gapX
		cardH := max((availH-1)/2, 10)
		// Each card has 3 fixed chrome lines (top border, headLine, bottom border);
		// remaining bodyH is shared between wrapped description and miniature.
		bodyH := max(cardH-3, 5)

		var cards [4]string
		for i := range 4 {
			cards[i] = c.renderCard(i, cardW, bodyH, 0, th)
		}
		topRow := lipgloss.JoinHorizontal(lipgloss.Top, cards[0], strings.Repeat(" ", gapX), cards[1])
		botRow := lipgloss.JoinHorizontal(lipgloss.Top, cards[2], strings.Repeat(" ", gapX), cards[3])
		grid = lipgloss.JoinVertical(lipgloss.Left, topRow, "", botRow)
		row0H := strings.Count(topRow, "\n") + 1
		row1H := strings.Count(botRow, "\n") + 1
		gridH = row0H + 1 + row1H

		totalH := headerH + 1 + gridH + 1 + footerH
		padTop := max((h-totalH)/2, 0)
		padLeft := max((w-gridW)/2, 0)
		gridY := padTop + headerH + 1

		c.rects[0] = chooserRect{x0: padLeft, y0: gridY, x1: padLeft + cardW, y1: gridY + row0H}
		c.rects[1] = chooserRect{x0: padLeft + cardW + gapX, y0: gridY, x1: padLeft + gridW, y1: gridY + row0H}
		c.rects[2] = chooserRect{x0: padLeft, y0: gridY + row0H + 1, x1: padLeft + cardW, y1: gridY + row0H + 1 + row1H}
		c.rects[3] = chooserRect{x0: padLeft + cardW + gapX, y0: gridY + row0H + 1, x1: padLeft + gridW, y1: gridY + row0H + 1 + row1H}
	} else {
		cardW := min(max(w-4, 40), 76)
		gridW = cardW
		innerW := max(cardW-4, 20)
		maxDesc := 2
		if availH < 24 {
			maxDesc = 1
		}
		totalDesc := 0
		var descCounts [4]int
		for i := range 4 {
			descCounts[i] = len(wrapWords(chooserOptions[i].desc(), innerW, maxDesc))
			totalDesc += descCounts[i]
		}
		// Each narrow card has 3 chrome lines (top border, head, bottom border) plus wrapped desc lines.
		miniH := min(max((availH-12-totalDesc)/4, 2), 4)

		var cards [4]string
		var heights [4]int
		for i := range 4 {
			cards[i] = c.renderCard(i, cardW, descCounts[i]+miniH, maxDesc, th)
			heights[i] = strings.Count(cards[i], "\n") + 1
		}
		grid = strings.Join(cards[:], "\n")
		gridH = heights[0] + heights[1] + heights[2] + heights[3]

		totalH := headerH + 1 + gridH + 1 + footerH
		padTop := max((h-totalH)/2, 0)
		padLeft := max((w-gridW)/2, 0)
		y := padTop + headerH + 1
		for i := range 4 {
			c.rects[i] = chooserRect{x0: padLeft, y0: y, x1: padLeft + cardW, y1: y + heights[i]}
			y += heights[i]
		}
	}

	content := lipgloss.JoinVertical(lipgloss.Center, header, "", grid, "", footerBlock)
	placed := lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, content)
	return ui.Fit(placed, w, h, baseBg)
}

func (c *viewChooser) renderCard(idx, cardW, bodyH, maxDesc int, th theme.Theme) string {
	opt := chooserOptions[idx]
	selected := idx == c.sel
	innerW := max(cardW-4, 20)

	borderCol := th.Line
	if selected {
		borderCol = th.Blue
	}
	cardStyle := lipgloss.NewStyle().
		Border(ui.Border()).
		BorderForeground(borderCol).
		Padding(0, 1).
		Width(cardW - 2)

	numSt := lipgloss.NewStyle().Bold(true).Foreground(th.GreyFg2)
	nameSt := lipgloss.NewStyle().Bold(true).Foreground(th.Fg)
	if selected {
		numSt = lipgloss.NewStyle().Bold(true).Foreground(th.Bg).Background(th.Blue)
		nameSt = lipgloss.NewStyle().Bold(true).Foreground(th.Blue)
	}
	badge := ""
	if opt.rec {
		badge = " " + lipgloss.NewStyle().Bold(true).Foreground(th.Green).Render(i18n.T(i18n.AppViewChooserRec))
	}
	left := numSt.Render(fmt.Sprintf(" %d ", idx+1)) + " " + nameSt.Render(opt.title()) + badge
	right := lipgloss.NewStyle().Foreground(th.GreyFg2).Render(opt.shortcut)
	gap := max(innerW-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
	headLine := left + strings.Repeat(" ", gap) + right
	if ansi.StringWidth(headLine) > innerW {
		headLine = ansi.Truncate(left, innerW, "…")
	}

	if maxDesc <= 0 {
		maxDesc = max(bodyH-4, 1)
	}
	descSt := lipgloss.NewStyle().Foreground(th.GreyFg2)
	wrapped := wrapWords(opt.desc(), innerW, maxDesc)
	descLines := make([]string, len(wrapped))
	for i, l := range wrapped {
		descLines[i] = descSt.Render(l)
	}
	descBlock := strings.Join(descLines, "\n")
	miniH := max(bodyH-len(wrapped), 1)
	mini := c.renderMiniature(opt.value, innerW, miniH, th)

	body := lipgloss.JoinVertical(lipgloss.Left, headLine, descBlock, mini)
	return cardStyle.Render(body)
}

// wrapWords word-wraps plain text to at most maxLines lines of width columns.
// It truncates with "…" only on the last line when remaining words do not fit.
func wrapWords(text string, width, maxLines int) []string {
	if width <= 0 || maxLines <= 0 {
		return nil
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	curW := 0
	for i, w := range words {
		ww := ansi.StringWidth(w)
		if cur == "" {
			if ww > width {
				// Single word wider than the line: truncate cleanly.
				lines = append(lines, ui.Truncate(w, width))
				if len(lines) == maxLines {
					return lines
				}
				continue
			}
			cur = w
			curW = ww
			continue
		}
		if curW+1+ww <= width {
			cur += " " + w
			curW += 1 + ww
			continue
		}
		if len(lines)+1 == maxLines {
			// Last allowed line: append remaining text and truncate with "…".
			rest := cur + " " + strings.Join(words[i:], " ")
			lines = append(lines, ui.Truncate(rest, width))
			return lines
		}
		lines = append(lines, cur)
		if ww > width {
			cur = ui.Truncate(w, width)
			curW = ansi.StringWidth(cur)
		} else {
			cur = w
			curW = ww
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// wrapPrefixed word-wraps text with a prefix on the first line and a hanging
// indent on continuation lines, keeping every line within width columns.
func wrapPrefixed(firstPrefix, contPrefix, text string, width, maxLines int) []string {
	if width <= 0 || maxLines <= 0 {
		return nil
	}
	pw := ansi.StringWidth(firstPrefix)
	cw := ansi.StringWidth(contPrefix)
	bodyW := max(width-max(pw, cw), 4)
	raw := wrapWords(text, bodyW, maxLines)
	out := make([]string, len(raw))
	for i, l := range raw {
		if i == 0 {
			out[i] = firstPrefix + l
		} else {
			out[i] = contPrefix + l
		}
	}
	return out
}

func (c *viewChooser) renderMiniature(kind string, w, h int, th theme.Theme) string {
	switch kind {
	case "mixed":
		if !c.wide {
			return renderMixedNarrowMiniature(w, h, th)
		}
		return renderMixedMiniature(w, h, th)
	case "split":
		if !c.wide {
			return renderSplitNarrowMiniature(w, h, th)
		}
		return renderSplitMiniature(w, h, th)
	case "editor":
		if !c.wide {
			return renderEditorNarrowMiniature(w, h, th)
		}
		return renderEditorMiniature(w, h, th)
	default:
		return renderRichDescription(w, h, th)
	}
}

func sampleCard() *preview.NoteCard {
	return &preview.NoteCard{
		Status:   core.StatusActive,
		Progress: core.Progress{Done: 1, Total: 2},
	}
}

func sampleCalendarView() preview.CalendarView {
	return preview.CalendarView{
		Card: sampleCard(),
		NoteMeta: map[string]preview.NoteMeta{
			"Roadmap": {
				Status:   core.StatusCompleted,
				Progress: core.Progress{Done: 2, Total: 2},
			},
		},
	}
}

func clampLines(raw string, w, h int) string {
	lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
	out := make([]string, 0, h)
	for _, l := range lines {
		if len(out) >= h {
			break
		}
		if strings.TrimSpace(ansi.Strip(l)) == "" {
			continue
		}
		if ansi.StringWidth(l) > w {
			l = ansi.Truncate(l, w, "…")
		}
		out = append(out, l)
	}
	for len(out) < h {
		out = append(out, "")
	}
	// Avoid leaving a dangling table top border as the very last clipped row.
	if len(out) > 0 && strings.HasPrefix(strings.TrimSpace(ansi.Strip(out[len(out)-1])), "┌") {
		out[len(out)-1] = ""
	}
	return strings.Join(out, "\n")
}

func compactStatusSummary(w int, th theme.Theme) string {
	g, col, _ := ui.StatusGlyph(core.StatusActive, th)
	status := lipgloss.NewStyle().Foreground(col).Render(g) + " " + lipgloss.NewStyle().Foreground(th.Fg).Bold(true).Render("Active ▾")
	pb := ui.ProgressBar(1, 2, 4, th)
	if w < 30 {
		pb = ui.ProgressBar(1, 2, 0, th)
	}
	line := status + "  " + pb
	if ansi.StringWidth(line) > w {
		line = ansi.Truncate(line, w, "…")
	}
	return line
}

func renderMixedMiniature(w, h int, th theme.Theme) string {
	compiled, _ := preview.CompileHits(chooserSampleMarkdown, th, w, "", sampleCalendarView())
	return clampLines(compiled, w, h)
}

func renderMixedNarrowMiniature(w, h int, th theme.Theme) string {
	compiled, _ := preview.CompileHits(chooserNarrowSample, th, w, "", preview.CalendarView{})
	var body []string
	for _, l := range strings.Split(compiled, "\n") {
		plain := strings.TrimSpace(ansi.Strip(l))
		if plain == "" || strings.Trim(plain, "━─") == "" {
			continue
		}
		if ansi.StringWidth(l) > w {
			l = ansi.Truncate(l, w, "…")
		}
		body = append(body, l)
	}
	// Row 0: compiled heading; Row 1: compact status/progress; Rows 2..: compiled tasks.
	out := make([]string, 0, h)
	if len(body) > 0 {
		out = append(out, body[0])
	}
	out = append(out, compactStatusSummary(w, th))
	for i := 1; i < len(body) && len(out) < h; i++ {
		out = append(out, body[i])
	}
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out[:h], "\n")
}

func renderSplitNarrowMiniature(w, h int, th theme.Theme) string {
	leftW := max((w-3)/2, 12)
	rightW := max(w-leftW-3, 12)
	rows := min(h, 3)

	leftLines := renderHighlightedLines(chooserNarrowSample, leftW, rows, th)
	for len(leftLines) < rows {
		leftLines = append(leftLines, "")
	}
	rightRaw, _ := preview.CompileHits(chooserNarrowSample, th, rightW, "", preview.CalendarView{})
	var rightLines []string
	for _, l := range strings.Split(rightRaw, "\n") {
		plain := strings.TrimSpace(ansi.Strip(l))
		if plain == "" || strings.Trim(plain, "━─") == "" {
			continue
		}
		if ansi.StringWidth(l) > rightW {
			l = ansi.Truncate(l, rightW, "…")
		}
		rightLines = append(rightLines, l)
		if len(rightLines) >= rows {
			break
		}
	}
	for len(rightLines) < rows {
		rightLines = append(rightLines, "")
	}

	div := lipgloss.NewStyle().Foreground(th.Line).Render(" │ ")
	out := make([]string, 0, h)
	for i := range rows {
		l := leftLines[i]
		if lw := ansi.StringWidth(l); lw < leftW {
			l += strings.Repeat(" ", leftW-lw)
		}
		out = append(out, l+div+rightLines[i])
	}
	for len(out) < h {
		out = append(out, "")
	}
	// Avoid leaving a dangling table top border as the very last clipped row.
	if len(out) > 0 && strings.HasPrefix(strings.TrimSpace(ansi.Strip(out[len(out)-1])), "┌") {
		out[len(out)-1] = ""
	}
	return strings.Join(out, "\n")
}

func renderEditorNarrowMiniature(w, h int, th theme.Theme) string {
	out := make([]string, 0, h)
	cardLine := "   " + compactStatusSummary(max(w-3, 12), th)
	out = append(out, cardLine)
	rawLines := renderHighlightedLines(chooserNarrowSample, w, max(h-1, 0), th)
	out = append(out, rawLines...)
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out[:h], "\n")
}

func renderHighlightedLines(text string, w, maxLines int, th theme.Theme) []string {
	lines := strings.Split(text, "\n")
	colors := highlight.Markdown(text, th)
	gutterSt := lipgloss.NewStyle().Foreground(th.GreyFg)
	textSt := lipgloss.NewStyle().Foreground(th.Fg)
	out := make([]string, 0, maxLines)
	for i, l := range lines {
		if len(out) >= maxLines {
			break
		}
		var row strings.Builder
		row.WriteString(gutterSt.Render(fmt.Sprintf("%2d ", i+1)))
		runes := []rune(l)
		var lineCols []lipgloss.Color
		if i < len(colors) {
			lineCols = colors[i]
		}
		for j, r := range runes {
			if j < len(lineCols) && lineCols[j] != "" {
				row.WriteString(lipgloss.NewStyle().Foreground(lineCols[j]).Render(string(r)))
			} else {
				row.WriteString(textSt.Render(string(r)))
			}
		}
		s := row.String()
		if ansi.StringWidth(s) > w {
			s = ansi.Truncate(s, w, "…")
		}
		out = append(out, s)
	}
	return out
}

func renderSplitMiniature(w, h int, th theme.Theme) string {
	leftW := max((w-3)/2, 12)
	rightW := max(w-leftW-3, 12)

	leftLines := renderHighlightedLines(chooserSampleMarkdown, leftW, h, th)
	for len(leftLines) < h {
		leftLines = append(leftLines, "")
	}
	rightRaw, _ := preview.CompileHits(chooserSampleMarkdown, th, rightW, "", sampleCalendarView())
	rightLines := strings.Split(clampLines(rightRaw, rightW, h), "\n")

	div := lipgloss.NewStyle().Foreground(th.Line).Render(" │ ")
	out := make([]string, h)
	for i := range h {
		l := leftLines[i]
		lw := ansi.StringWidth(l)
		if lw < leftW {
			l += strings.Repeat(" ", leftW-lw)
		}
		out[i] = l + div + rightLines[i]
	}
	return strings.Join(out, "\n")
}

func renderEditorMiniature(w, h int, th theme.Theme) string {
	cardW := max(w-3, 12)
	cardRows, _ := preview.CardRows(sampleCard(), cardW, th)
	// Keep compact card rows (without trailing blank line if height is tight).
	if h <= 5 && len(cardRows) > 0 && cardRows[len(cardRows)-1] == "" {
		cardRows = cardRows[:len(cardRows)-1]
	}
	// In very tight narrow heights, show at least 2 raw source lines (one per row).
	maxCard := max(h-2, 0)
	if len(cardRows) > maxCard {
		cardRows = cardRows[:maxCard]
	}
	out := make([]string, 0, h)
	for _, r := range cardRows {
		line := "   " + r
		if ansi.StringWidth(line) > w {
			line = ansi.Truncate(line, w, "…")
		}
		out = append(out, line)
	}
	rawLines := renderHighlightedLines(chooserSampleMarkdown, w, max(h-len(out), 0), th)
	out = append(out, rawLines...)
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out[:h], "\n")
}

func renderRichDescription(w, h int, th theme.Theme) string {
	headSt := lipgloss.NewStyle().Bold(true).Foreground(th.Purple)
	bulletSt := lipgloss.NewStyle().Foreground(th.Blue)
	textSt := lipgloss.NewStyle().Foreground(th.Fg)
	noteSt := lipgloss.NewStyle().Foreground(th.GreyFg2).Italic(true)

	// Wrap the fallback note first so it is always visible when height allows.
	noteWrapped := wrapWords(i18n.T(i18n.AppViewChooserRichN), w, max(h, 1))
	noteLines := make([]string, len(noteWrapped))
	for i, l := range noteWrapped {
		noteLines[i] = noteSt.Render(l)
	}

	topH := h - len(noteLines)
	var topLines []string
	if topH > 0 {
		for _, l := range wrapPrefixed("󰋩  ", "   ", i18n.T(i18n.AppViewChooserRichH), w, topH) {
			topLines = append(topLines, headSt.Render(l))
		}
		bullets := []i18n.Key{i18n.AppViewChooserRichB1, i18n.AppViewChooserRichB2, i18n.AppViewChooserRichB3}
		for _, bk := range bullets {
			rem := topH - len(topLines)
			if rem <= 0 {
				break
			}
			wrapped := wrapWords(i18n.T(bk), max(w-2, 8), rem)
			for j, l := range wrapped {
				if j == 0 {
					topLines = append(topLines, bulletSt.Render("• ")+textSt.Render(l))
				} else {
					topLines = append(topLines, "  "+textSt.Render(l))
				}
			}
		}
	}

	out := make([]string, 0, h)
	out = append(out, topLines...)
	if len(topLines) > 0 && len(out)+1+len(noteLines) <= h {
		out = append(out, "")
	}
	out = append(out, noteLines...)
	if len(out) > h {
		out = out[:h]
	}
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}
