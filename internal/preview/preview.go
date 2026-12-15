package preview

import (
	"fmt"
	"strings"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/theme"
	"github.com/pwn27sbx/misoku/internal/ui"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Model represents the real-time compiled Markdown preview component.
type Model struct {
	theme      theme.Theme
	look       Look
	viewport   viewport.Model
	width      int
	height     int
	pageID     string
	title      string
	rawContent string
	baseDir    string
	cal        CalendarView
	notes      NoteLookup
	noteMeta   map[string]NoteMeta
	card       *NoteCard
	backlinks  []core.Backlink
	hits       []Hit
	pendingZ   bool
	focused    bool
	dimmed     bool // text greyed out while another pane has the focus
	ready      bool
	margin     int // blank columns left of the page
	prose      int // the page's text width; the viewport may be wider (wideWidth)

	// mentions are the notes naming note mentionsFor without linking it.
	mentions    []core.UnlinkedMention
	mentionsFor string

	// batching counts nested Batch calls; while it is above zero, recompile
	// only marks dirty and Batch compiles once at the end, so a caller that
	// sets the page, its links and its backlinks compiles the note once.
	batching int
	dirty    bool

	display Display // the last compile, cut by source line

	blocks   []Block
	headings []minimapHeading
	minimap  bool
	hover    int  // block under the mouse, -1 if none
	drag     int  // block being dragged, -1 if none
	dropLine int  // document line the dragged block would move to
	dropRow  int  // content row of the drop marker
	dropGap  bool // the marker sits on a blank row between blocks
}

// The prose page: never narrower than proseMin columns while the pane has
// room, a proseShare percent of wider panes, and never wider than proseMax,
// so lines stay readable. Wider panes centre the page with equal margins,
// like a sheet of paper.
const (
	proseMin   = 88
	proseMax   = 120
	proseShare = 60
)

// proseWidth is the page width the prose of a pane w columns wide aims for:
// proseShare percent of w, clamped to [proseMin, proseMax].
func proseWidth(w int) int {
	return min(max(w*proseShare/100, proseMin), proseMax)
}

// minMargin is the narrowest margin a pane w columns wide keeps each side:
// wide enough for the block handles ("⠿" from 40 columns, "+ ⠿" from 70).
func minMargin(w int) int {
	switch {
	case w >= 70:
		return 4
	case w >= 40:
		return 2
	}
	return 1
}

// pageMargin returns the left margin for a pane w columns wide: at least
// minMargin, and wider to centre a page of proseWidth columns.
func pageMargin(w int) int {
	return max((w-proseWidth(w))/2, minMargin(w))
}

// wideWidth is the room tables and code blocks of a pane w columns wide may
// use: from the page's left edge, past the prose, to minMargin columns short
// of the pane's right edge. Starting where the prose starts keeps one left
// margin for every row, which mouse hits and block handles rely on.
func wideWidth(w int) int {
	return w - pageMargin(w) - minMargin(w)
}

// New constructs a Preview Model.
func New(th theme.Theme) Model {
	vp := viewport.New(0, 0)
	vp.MouseWheelEnabled = true

	return Model{
		theme:    th,
		look:     DefaultLook(),
		viewport: vp,
		title:    "Untitled",
		minimap:  true,
		hover:    -1,
		drag:     -1,
		dropRow:  -1,
	}
}

// SetSize updates the layout dimensions for the preview pane and viewport.
func (m *Model) SetSize(w, h int) {
	m.width = max(w, 0)
	m.height = max(h, 0)

	m.margin = pageMargin(m.width)
	m.prose = max(m.width-2*m.margin, 10)
	m.viewport.Width = max(wideWidth(m.width), m.prose)
	m.viewport.Height = max(h, 1)
	m.ready = true
	m.recompile()
}

// ScrollStatus returns a formatted indicator of the viewport scroll position.
func (m Model) ScrollStatus() string {
	if m.viewport.AtTop() {
		return i18n.T(i18n.PreviewTop)
	}
	if m.viewport.AtBottom() {
		return i18n.T(i18n.PreviewBottom)
	}
	pct := m.viewport.ScrollPercent() * 100
	return fmt.Sprintf("%3.0f%%", pct)
}

// PageID is the ID of the note the preview shows ("" for none or a draft):
// a caller that edits the note must check it is still this one.
func (m Model) PageID() string { return m.pageID }

// SetPage updates both the title and content from a domain Page entity.
func (m *Model) SetPage(p core.Page) {
	if p.ID != m.pageID {
		ClearImages()
	}
	m.pageID = p.ID
	m.title = p.Title
	if m.title == "" {
		m.title = "Untitled"
	}
	m.SetContent(p.Content)
}

// SetBaseDir sets the folder the note lives in (for relative image paths).
func (m *Model) SetBaseDir(dir string) {
	if dir != m.baseDir {
		m.baseDir = dir
		m.recompile()
	}
}

// SetTheme switches colours and re-renders.
func (m *Model) SetTheme(th theme.Theme) {
	m.theme = th
	m.recompile()
}

// Redraw compiles the note again for a change the preview cannot see
// itself, such as the interface language its labels are written in.
func (m *Model) Redraw() { m.recompile() }

// SetContent recompiles the raw Markdown into styled ANSI text in real time.
func (m *Model) SetContent(content string) {
	m.rawContent = content
	m.recompile()
}

// SetTitle updates the preview pane title.
func (m *Model) SetTitle(title string) {
	if title == "" {
		title = "Untitled"
	}
	m.title = title
}

// SetDimmed greys the preview's text out while another pane has the focus.
// Pictures, chart bars, callout bars and backgrounds keep their colours.
func (m *Model) SetDimmed(d bool) { m.dimmed = d }

// SetNoteMeta hands the preview a map of note ID → status/progress so inline
// links can show target awareness without re-reading files.
func (m *Model) SetNoteMeta(meta map[string]NoteMeta) {
	m.noteMeta = meta
	m.recompile()
}

// SetCard sets the top-of-note Variant A card; nil or an empty card draws
// nothing.
func (m *Model) SetCard(card *NoteCard) {
	m.card = card
	m.recompile()
}

// SetFocused updates whether the preview pane has keyboard focus.
func (m *Model) SetFocused(focused bool) {
	m.focused = focused
}

// Batch runs fn with compiles deferred, so a caller that sets several things
// at once (the page, how its links resolve, its backlinks) parses and styles
// the note a single time instead of once per setter.
func (m *Model) Batch(fn func()) {
	m.batching++
	defer func() {
		m.batching--
		if m.batching == 0 && m.dirty {
			m.dirty = false
			m.recompile()
		}
	}()
	fn()
}

// recompile parses the current rawContent with the compiler.
func (m *Model) recompile() {
	if m.batching > 0 {
		m.dirty = true
		return
	}
	// One image scope for the body and the footer's snippets: a footer compile
	// of its own would release the pictures the body just drew.
	defer beginImageRender()()
	vpWidth, wide := m.prose, m.viewport.Width
	if vpWidth <= 0 {
		vpWidth = m.width - 2*m.margin
	}
	wide = max(wide, vpWidth)
	cal := m.cal
	cal.NoteMeta = m.noteMeta
	cal.Card = m.card
	if m.notes != nil {
		self := Note{ID: m.pageID, Title: m.title, Content: m.rawContent, Dir: m.baseDir}
		cal.Notes = func(target string) (Note, bool) {
			if target == "" {
				return self, true
			}
			return m.notes(target)
		}
	}
	compiled, hits, blocks, failed := compileBlocks(m.rawContent, m.theme, m.look, vpWidth, wide, m.baseDir, cal)
	bodyRows := len(compiledRows(compiled))
	if len(m.backlinks) > 0 {
		compiled, hits = m.appendBacklinks(compiled, hits, vpWidth)
	}
	if len(m.mentions) > 0 && m.mentionsFor == m.pageID {
		compiled, hits = m.appendMentions(compiled, hits, vpWidth)
	}
	m.hits, m.blocks = hits, blocks
	m.display = newDisplay(m.rawContent, m.pageID, failed, compiledRows(compiled), bodyRows, blocks)
	if m.hover >= len(blocks) {
		m.hover = -1
	}
	if m.drag >= len(blocks) {
		m.drag, m.dropRow = -1, -1
	}
	m.viewport.SetContent(compiled)
	m.collectMinimapHeadings()
}

// ShiftCalendars moves every calendar by delta months; today jumps to the
// current month.
func (m *Model) ShiftCalendars(delta int, today bool) {
	if today {
		m.cal = CalendarView{Today: true}
	} else {
		m.cal.Shift += delta
	}
	m.recompile()
}

// ToggleFold collapses or expands one heading section or code block.
func (m *Model) ToggleFold(key string) {
	if m.cal.Folded == nil {
		m.cal.Folded = map[string]bool{}
	}
	m.cal.Folded[key] = !m.cal.Folded[key]
	m.recompile()
}

// FoldAll collapses (true) or expands (false) every section and code block.
func (m *Model) FoldAll(fold bool) {
	m.cal.FoldAll = fold
	m.cal.Folded = map[string]bool{}
	m.recompile()
}

// FoldPending reports whether a "z" waits for its M or R.
func (m Model) FoldPending() bool { return m.pendingZ }

// Folded reports whether the section or code block keyed key is collapsed.
func (m Model) Folded(key string) bool { return m.cal.Folded[key] }

// HitMsg reports a click on an interactive part of a view block.
type HitMsg struct{ Hit Hit }

// HitAt returns the view element under pane coordinates (x, y).
func (m Model) HitAt(x, y int) (Hit, bool) {
	return m.HitAtRow(m.viewport.YOffset+y, x-m.margin)
}

// click handles calendar navigation itself and reports everything else.
func (m *Model) click(x, y int) tea.Cmd {
	h, ok := m.HitAt(x, y)
	if !ok {
		return nil
	}
	return m.press(h)
}

// press acts on a hit: calendar buttons and folds here, the rest is reported.
func (m *Model) press(h Hit) tea.Cmd {
	switch h.Kind {
	case "cal:prev":
		m.ShiftCalendars(-1, false)
	case "cal:next":
		m.ShiftCalendars(1, false)
	case "cal:today":
		m.ShiftCalendars(0, true)
	case "fold":
		m.ToggleFold(h.Arg)
	default:
		return func() tea.Msg { return HitMsg{Hit: h} }
	}
	return nil
}

// ScrollBy scrolls the preview by n lines (negative scrolls up).
func (m *Model) ScrollBy(n int) {
	if n > 0 {
		m.viewport.ScrollDown(n)
	} else {
		m.viewport.ScrollUp(-n)
	}
}

// Update processes key and mouse events for scrolling the preview.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseMsg:
		if cmd, ok := m.mouse(msg); ok {
			return m, cmd
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.ScrollBy(-3)
		case tea.MouseButtonWheelDown:
			m.ScrollBy(3)
		case tea.MouseButtonLeft:
			if msg.Action == tea.MouseActionPress {
				return m, m.click(msg.X, msg.Y)
			}
		}
		return m, nil
	case tea.KeyMsg:
		if k := msg.String(); m.pendingZ && k != "M" && k != "R" {
			m.pendingZ = false
		}
		switch msg.String() {
		case "j", "down":
			m.viewport.ScrollDown(1)
		case "k", "up":
			m.viewport.ScrollUp(1)
		case "d", "ctrl+d":
			m.viewport.HalfPageDown()
		case "u", "ctrl+u":
			m.viewport.HalfPageUp()
		case "pgdown", "ctrl+f", " ":
			m.viewport.PageDown()
		case "pgup", "ctrl+b":
			m.viewport.PageUp()
		case "z":
			m.pendingZ = true
			return m, nil
		case "M", "R":
			if m.pendingZ {
				m.pendingZ = false
				m.FoldAll(msg.String() == "M")
				return m, nil
			}
		case "<", "H":
			m.ShiftCalendars(-1, false)
		case ">", "L":
			m.ShiftCalendars(1, false)
		case "T":
			m.ShiftCalendars(0, true)
		case "g", "home":
			m.viewport.GotoTop()
		case "G", "end":
			m.viewport.GotoBottom()
		}
	}
	return m, nil
}

// View renders the compiled Markdown preview at exactly width × height.
func (m Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	th := m.theme
	plain := lipgloss.NewStyle()

	var body string
	if m.pageID == "" {
		msg := lipgloss.NewStyle().Foreground(th.GreyFg).Render(i18n.T(i18n.PreviewNothing))
		body = lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, msg)
	} else {
		body = ui.Fit(m.viewport.View(), m.viewport.Width, m.height, plain)
		pad := strings.Repeat(" ", m.margin)
		lines := strings.Split(body, "\n")
		for i, l := range lines {
			lines[i] = pad + l
		}
		m.decorate(lines)
		m.drawMinimap(lines)
		body = strings.Join(lines, "\n")
	}
	if m.dimmed {
		body = ui.Dim(body, th.Grey)
	}
	return ui.Fit(body, m.width, m.height, plain)
}
