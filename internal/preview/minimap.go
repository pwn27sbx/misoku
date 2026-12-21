package preview

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
)

type minimapHeading struct {
	level int
	line  int // 0-based document line
	row   int // compiled output row
}

// MinimapScroll overrides the preview viewport's scroll metrics when the
// minimap is drawn over another scrollable pane (such as the Mixed view).
type MinimapScroll struct {
	YOffset    int
	ViewHeight int
	TotalRows  int
	RowForLine func(line int) int
}

// SetMinimap turns the 1-column right-margin heading minimap on or off.
func (m *Model) SetMinimap(on bool) {
	m.minimap = on
}

func (m Model) minimapVisible() bool {
	return m.minimapVisibleFor(nil)
}

func (m Model) minimapVisibleFor(scroll *MinimapScroll) bool {
	total := m.viewport.TotalLineCount()
	viewH := m.viewport.Height
	if scroll != nil {
		total = scroll.TotalRows
		viewH = scroll.ViewHeight
	}
	return m.minimap &&
		m.pageID != "" &&
		minMargin(m.width) >= 2 &&
		m.height >= 4 &&
		total > viewH &&
		len(m.headings) > 0
}

func (m *Model) collectMinimapHeadings() {
	m.headings = nil
	if m.rawContent == "" {
		return
	}
	fm := core.ParseFrontMatter(m.rawContent)
	offset := 0
	if fm.EndLine >= 0 {
		offset = fm.EndLine + 1
	}
	bodyLines := strings.Split(strings.ReplaceAll(fm.Body, "\r\n", "\n"), "\n")
	fenced := core.FencedRows(func(i int) string { return bodyLines[i] }, len(bodyLines))
	var all []minimapHeading
	for i, l := range bodyLines {
		if fenced[i] {
			continue
		}
		trimmed := strings.TrimSpace(l)
		if match := headingRegex.FindStringSubmatch(trimmed); match != nil {
			docLine := offset + i
			all = append(all, minimapHeading{
				level: len(match[1]),
				line:  docLine,
				row:   m.rowForLine(docLine),
			})
		}
	}
	if len(all) > 12 {
		filtered := all[:0]
		for _, h := range all {
			if h.level <= 2 {
				filtered = append(filtered, h)
			}
		}
		all = filtered
		if len(all) > 12 {
			all = all[:12]
		}
	}
	m.headings = all
}

func (m Model) rowForLine(line int) int {
	for _, b := range m.blocks {
		if b.Line <= line && line < b.End {
			return b.Row
		}
	}
	return 0
}

func (m Model) minimapRows() (ticks map[int]minimapHeading, activeTick int, thumbTop, thumbBot int) {
	return m.minimapRowsFor(nil)
}

func (m Model) minimapRowsFor(scroll *MinimapScroll) (ticks map[int]minimapHeading, activeTick int, thumbTop, thumbBot int) {
	total := max(m.viewport.TotalLineCount(), 1)
	viewH := m.viewport.Height
	yOff := m.viewport.YOffset
	rowOf := func(hd minimapHeading) int { return hd.row }
	if scroll != nil {
		total = max(scroll.TotalRows, 1)
		viewH = scroll.ViewHeight
		yOff = scroll.YOffset
		if scroll.RowForLine != nil {
			rowOf = func(hd minimapHeading) int { return scroll.RowForLine(hd.line) }
		}
	}
	h := max(m.height, 1)
	ticks = make(map[int]minimapHeading, len(m.headings))
	activeIdx := 0
	for i, hd := range m.headings {
		if rowOf(hd) <= yOff+1 {
			activeIdx = i
		}
	}
	activeTick = -1
	for i, hd := range m.headings {
		y := rowOf(hd) * (h - 1) / max(total-1, 1)
		y = min(max(y, 0), h-1)
		if _, exists := ticks[y]; !exists || hd.level < ticks[y].level {
			ticks[y] = hd
		}
		if i == activeIdx {
			activeTick = y
		}
	}
	thumbTop = yOff * h / total
	thumbLen := max(viewH*h/total, 1)
	thumbBot = min(thumbTop+thumbLen-1, h-1)
	return ticks, activeTick, thumbTop, thumbBot
}

func (m Model) drawMinimap(lines []string) {
	m.drawMinimapFor(lines, nil)
}

func (m Model) drawMinimapFor(lines []string, scroll *MinimapScroll) {
	if !m.minimapVisibleFor(scroll) || len(lines) == 0 {
		return
	}
	th := m.theme
	ticks, activeTick, thumbTop, thumbBot := m.minimapRowsFor(scroll)
	trackSt := lipgloss.NewStyle().Foreground(th.Line)
	thumbSt := lipgloss.NewStyle().Foreground(th.MutedFg)
	tickSt := lipgloss.NewStyle().Foreground(th.GreyFg)
	activeSt := lipgloss.NewStyle().Foreground(th.Blue).Bold(true)

	targetW := m.width - 1
	for y := 0; y < len(lines) && y < m.height; y++ {
		cell := trackSt.Render("│")
		if y >= thumbTop && y <= thumbBot {
			cell = thumbSt.Render("┃")
		}
		if hd, ok := ticks[y]; ok {
			g := "─"
			if hd.level == 1 {
				g = "━"
			}
			if y == activeTick {
				cell = activeSt.Render("━")
			} else {
				cell = tickSt.Render(g)
			}
		}
		l := lines[y]
		w := ansi.StringWidth(l)
		if w > targetW {
			l = ansi.Truncate(l, targetW, "")
			w = ansi.StringWidth(l)
		}
		if w < targetW {
			l += strings.Repeat(" ", targetW-w)
		}
		lines[y] = l + cell
	}
}

// DrawMinimapRows overlays the 1-column right-margin heading minimap onto
// rendered pane rows (used by the Mixed view, which draws through the editor).
func (m Model) DrawMinimapRows(lines []string) {
	m.drawMinimap(lines)
}

// DrawMinimapRowsWith overlays the heading minimap using explicit scroll
// metrics from the host pane (such as the Mixed view's editor viewport).
func (m Model) DrawMinimapRowsWith(lines []string, scroll MinimapScroll) {
	m.drawMinimapFor(lines, &scroll)
}

// MinimapLineAt returns the 0-based document line of the heading nearest to a
// click at (x, y) when the minimap is visible and x hits its column.
func (m Model) MinimapLineAt(x, y int) (int, bool) {
	return m.minimapLineAtFor(x, y, nil)
}

// MinimapLineAtWith returns the 0-based document line of the heading nearest
// to a click at (x, y), using explicit scroll metrics from the host pane.
func (m Model) MinimapLineAtWith(x, y int, scroll MinimapScroll) (int, bool) {
	return m.minimapLineAtFor(x, y, &scroll)
}

func (m Model) minimapLineAtFor(x, y int, scroll *MinimapScroll) (int, bool) {
	if !m.minimapVisibleFor(scroll) || x != m.width-1 || y < 0 || y >= m.height {
		return 0, false
	}
	ticks, _, _, _ := m.minimapRowsFor(scroll)
	if hd, ok := ticks[y]; ok {
		return hd.line, true
	}
	bestDist := m.height + 1
	best := m.headings[0]
	for ty, hd := range ticks {
		d := ty - y
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist = d
			best = hd
		}
	}
	return best.line, true
}

// ClickMinimap handles a left click at preview-relative (x, y). If x is on the
// minimap column while it is visible, it jumps to the nearest heading and
// returns true.
func (m *Model) ClickMinimap(x, y int) bool {
	line, ok := m.MinimapLineAt(x, y)
	if !ok {
		return false
	}
	m.ScrollToLine(line)
	return true
}
