package app

import (
	"github.com/pwn27sbx/misoku/internal/content"
	"github.com/pwn27sbx/misoku/internal/preview"

	tea "github.com/charmbracelet/bubbletea"
)

// ---------------------------------------------------------------------------
// Mouse

func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	// A click is not part of a leader sequence: it cancels one.
	if msg.Action == tea.MouseActionPress {
		m.leaderPending = false
	}
	if m.viewMode == viewModeDashboard {
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			if a, id, ok := m.dashboard.Click(msg.X, msg.Y); ok {
				return m.runDashboardAction(a, id)
			}
		}
		return nil
	}
	// The floating command line covers the panes under it: a click there
	// is the box's, and the box takes none. A drag already going on (a
	// divider, a selection, a block) keeps going.
	if m.inCmdline(msg.X, msg.Y) && m.resizing == dividerNone && !m.dragging && !m.preview.Dragging() {
		return nil
	}
	l := m.hitLayout()
	// The preview handles the event with what it compiled: hover handles,
	// block drags and clicks on interactive views must match the text.
	overPreview := l.overPreview(msg.X, msg.Y)
	if overPreview || m.preview.Dragging() {
		m.flushPreview()
	}
	if m.resizing != dividerNone {
		switch msg.Action {
		case tea.MouseActionMotion:
			m.dragDivider(msg.X)
		case tea.MouseActionRelease:
			m.resizing = dividerNone
		}
		return nil
	}
	// Drags that start in the editor keep going there (text selection).
	if msg.Action == tea.MouseActionMotion || msg.Action == tea.MouseActionRelease {
		if !m.dragging {
			if m.noteView == viewReading && !m.graphActive() {
				return m.renderedBlockMouse(msg, l)
			}
			// Hover shows the preview's block handles; a block drag keeps
			// going wherever the mouse goes.
			if !overPreview && !m.preview.Dragging() {
				m.preview.ClearHover()
				return nil
			}
			local := msg
			local.X -= l.PreviewX
			var inside bool
			local.Y, inside = l.noteRow(msg.Y)
			if !inside && !m.preview.Dragging() {
				// A padding row holds no block: no handle to show.
				m.preview.ClearHover()
				return nil
			}
			var cmd tea.Cmd
			m.preview, cmd = m.preview.Update(local)
			return tea.Batch(cmd, m.tutorCHover())
		}
		if msg.Action == tea.MouseActionRelease {
			m.dragging = false
		}
		local := msg
		local.X -= l.EditorX
		local.Y = m.editorRow(l, msg.Y)
		return m.editorPaneUpdate(local)
	}
	if msg.Action != tea.MouseActionPress {
		return nil
	}

	if msg.Y == 0 {
		return m.handleTabClick(msg)
	}
	if msg.Y < l.BodyY || msg.Y >= l.BodyY+l.BodyH {
		return nil
	}

	wheel := msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown
	if !wheel && msg.Button != tea.MouseButtonLeft {
		return nil
	}

	local := msg
	local.Y -= l.BodyY
	noteY, onText := l.noteRow(msg.Y)
	var target focus
	switch {
	case msg.X < l.SidebarW:
		target = focusSidebar
	case msg.X >= l.EditorX && msg.X < l.EditorX+l.EditorW && dividerAt(l, msg.X) == dividerNone:
		target, local.X = focusEditor, msg.X-l.EditorX
	case l.PreviewW > 0 && msg.X >= l.PreviewX:
		target, local.X = focusPreview, msg.X-l.PreviewX
	default: // a divider
		if msg.Button == tea.MouseButtonLeft {
			m.resizing = dividerAt(l, msg.X)
		}
		return nil
	}

	var cmds []tea.Cmd
	if !wheel && m.focus != target {
		cmds = append(cmds, m.focusPane(target))
	}
	var cmd tea.Cmd
	switch target {
	case focusSidebar:
		if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress {
			if noteID, ok := m.sidebar.AgentActionAt(local.Y); ok {
				cmd = m.openFile(noteID)
				break
			}
		}
		m.sidebar, cmd = m.sidebar.Update(local)
		cmd = m.chooseFromOverlay(cmd)
	case focusEditor:
		local.Y = m.editorRow(l, msg.Y)
		if !wheel && m.noteView == viewReading {
			local.Y = m.flushUnder(local.Y)
		}
		if pressed, ok := m.pressHandle(local, wheel); ok {
			cmd = pressed // a block's "+" or grip
			break
		}
		if pressed, ok := m.pressEditorCard(local, wheel); ok {
			cmd = pressed // read-only header card: no cursor move, no selection
			break
		}
		if pressed, ok := m.pressRendered(local, wheel); ok {
			cmd = pressed // what the preview acts on: no cursor, no selection
			break
		}
		m.dragging = msg.Button == tea.MouseButtonLeft
		cmd = m.editorPaneUpdate(local)
	case focusPreview:
		if !onText && !wheel {
			break // a padding row holds nothing to click; the press only focuses
		}
		local.Y = noteY
		if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress && m.preview.ClickMinimap(local.X, local.Y) {
			break
		}
		hit, hasHit := m.preview.HitAt(local.X, local.Y)
		m.preview, cmd = m.preview.Update(local)
		m.tutorBPreviewClick(hit, hasHit)
	}
	return tea.Batch(append(cmds, cmd)...)
}

// foldArrowW is the width of a heading's fold arrow. In the reading view
// only the arrow folds: the rest of the heading row is text to click into.
const foldArrowW = 2

// flushUnder applies a pending compile before a press in the reading view
// is mapped, so it never acts on an older text's line, and returns the pane
// row that now shows what row y showed: the compile can move rows.
func (m *Model) flushUnder(y int) int {
	if !m.pv.pending {
		return y
	}
	spot := m.content.SpotAt(y)
	m.flushPreview()
	m.syncNoteDisplay()
	if now, ok := m.content.SpotY(spot); ok {
		return now
	}
	return y
}

// pressEditorCard handles clicks on the read-only note card header in raw
// Markdown view. Any click on a header row is swallowed so the cursor never
// enters the header; Status opens the status picker and a linked title opens
// that note.
func (m *Model) pressEditorCard(msg tea.MouseMsg, wheel bool) (tea.Cmd, bool) {
	if wheel || m.noteView != viewEditor || m.graphActive() {
		return nil, false
	}
	row, ok := m.content.HeaderAt(msg.Y)
	if !ok {
		return nil, false
	}
	for _, hit := range m.editorCardHits {
		if row < hit.Row || row >= hit.Row+hit.H {
			continue
		}
		if m.content.Mode() == content.ModeInsert {
			m.content.ExitInsert()
			m.content.CommitChange()
		}
		switch hit.Kind {
		case preview.HitStatus:
			return m.openStatusPicker(), true
		case preview.HitNoteLink:
			return m.followHit(hit), true
		}
	}
	return nil, true
}

// pressRendered does, in the reading view, what the preview does for a press
// on the rendered row or footer at pane cell (msg.X, msg.Y): follow a link,
// tick a box, fold, turn a calendar, run a view's control. It reports false
// when the press hits none of these and is the editor's.
func (m *Model) pressRendered(msg tea.MouseMsg, wheel bool) (tea.Cmd, bool) {
	if wheel || m.noteView != viewReading || m.graphActive() {
		return nil, false
	}
	if line, ok := m.preview.MinimapLineAtWith(msg.X, msg.Y, m.mixedMinimapScroll()); ok {
		m.content.GotoLine(line + 1)
		return nil, true
	}
	row, col, ok := m.content.RenderedCell(msg.X, msg.Y)
	if !ok {
		return nil, false
	}
	hit, ok := m.preview.HitAtRow(row, col)
	if !ok || (hit.Kind == "fold" && col-hit.X0 >= foldArrowW) {
		return nil, false
	}
	// The press ends INSERT, as the same press in the split does by taking
	// the focus to the preview: the typed text is one change, the control's
	// edit another.
	if m.content.Mode() == content.ModeInsert {
		m.content.ExitInsert()
		m.content.CommitChange()
	}
	cmd, _ := m.preview.PressRow(row, col)
	m.tutorBPreviewClick(hit, true)
	return cmd, true
}

// handlesLive reports whether the reading view shows the block handles: on
// the note, outside INSERT and outside a text selection drag.
func (m *Model) handlesLive() bool {
	return m.noteView == viewReading && !m.graphActive() && m.activeBuffer() != nil &&
		m.content.Mode() != content.ModeInsert && !m.dragging
}

// renderedBlockMouse is the reading view's motion and release outside a text
// selection drag: the preview's hover and block drag, by compiled row.
func (m *Model) renderedBlockMouse(msg tea.MouseMsg, l Layout) tea.Cmd {
	r, _ := l.noteRow(msg.Y)
	if m.preview.Dragging() {
		if msg.Action == tea.MouseActionMotion {
			// Scroll when dragging against the top or bottom edge.
			if r <= 0 {
				m.content.ScrollBy(-1)
			} else if r >= l.NoteH()-1 {
				m.content.ScrollBy(1)
			}
		}
		row, ok := m.content.DragRowAt(r)
		if msg.Action == tea.MouseActionRelease {
			if !ok {
				row = -1
			}
			return m.preview.ReleaseRow(row)
		}
		if ok {
			m.preview.MoveRow(row)
		}
		return nil
	}
	if msg.Action != tea.MouseActionMotion {
		return nil
	}
	if row, ok := m.renderedHoverRow(l, msg.X, msg.Y); ok {
		m.preview.MoveRow(row)
		return m.tutorCHover()
	}
	m.preview.ClearHover()
	return nil
}

// renderedHoverRow returns the compiled row under screen cell (x, y) whose
// block may show handles: a rendered row of the reading view's note.
func (m *Model) renderedHoverRow(l Layout, x, y int) (int, bool) {
	r, onText := l.noteRow(y)
	if !m.handlesLive() || !onText || x < l.EditorX || x >= l.EditorX+l.EditorW {
		return 0, false
	}
	return m.content.RenderedRow(r)
}

// pressHandle presses a block's "+" or grip in the reading view, at pane
// cell (msg.X, msg.Y). It reports false off the handles.
func (m *Model) pressHandle(msg tea.MouseMsg, wheel bool) (tea.Cmd, bool) {
	if wheel || !m.handlesLive() {
		return nil, false
	}
	row, ok := m.content.RenderedRow(msg.Y)
	if !ok {
		return nil, false
	}
	return m.preview.PressHandleRow(row, msg.X)
}

// noteRow maps screen row y to the row of the editor's or the preview's text
// under it, clamped into the text rows, and reports whether y is on one of
// them rather than on a padding row.
func (l Layout) noteRow(y int) (row int, onText bool) {
	r := y - l.NoteY()
	return clamp(r, 0, l.NoteH()-1), r >= 0 && r < l.NoteH()
}

// editorRow maps screen row y into the editor's pane. A graph fills the whole
// body; the note keeps its padding rows, and a click on one lands on the text
// row next to it.
func (m *Model) editorRow(l Layout, y int) int {
	if m.graphActive() || m.globalGraphActive() {
		return y - l.BodyY
	}
	row, _ := l.noteRow(y)
	return row
}

// overPreview reports whether screen cell (x, y) is inside the preview pane.
func (l Layout) overPreview(x, y int) bool {
	return l.PreviewW > 0 && x >= l.PreviewX && y >= l.BodyY && y < l.BodyY+l.BodyH
}

// divider names a draggable pane divider.
type divider int

const (
	dividerNone    divider = iota
	dividerSidebar         // between the explorer and the editor
	dividerPreview         // between the editor and the preview
)

// dividerAt returns the divider in screen column x.
func dividerAt(l Layout, x int) divider {
	switch {
	case l.SidebarW > 0 && x == l.SidebarW:
		return dividerSidebar
	case l.PreviewW > 0 && x == l.PreviewX-1:
		return dividerPreview
	}
	return dividerNone
}

// dragDivider moves the divider being dragged to screen column x.
func (m *Model) dragDivider(x int) {
	l := m.layout()
	switch m.resizing {
	case dividerSidebar:
		m.split.SidebarW = x
	case dividerPreview:
		if avail := l.EditorW + l.PreviewW; avail > 0 {
			m.split.EditorFrac = float64(x-l.EditorX) / float64(avail)
		}
	}
	m.updateLayout()
	m.tutorBPaneResized()
	// Keep the stored position inside the limits the layout applied, so a
	// drag past the edge doesn't need to travel back before it moves again.
	l = m.layout()
	if m.resizing == dividerSidebar && l.SidebarW > 0 {
		m.split.SidebarW = l.SidebarW
	}
	if m.resizing == dividerPreview && l.EditorW+l.PreviewW > 0 {
		m.split.EditorFrac = float64(l.EditorW) / float64(l.EditorW+l.PreviewW)
	}
}

func (m *Model) handleTabClick(msg tea.MouseMsg) tea.Cmd {
	hit := m.tabAt(msg.X)
	switch msg.Button {
	case tea.MouseButtonMiddle:
		if hit.kind == hitTab || hit.kind == hitClose {
			return m.closeBuffer(hit.id, false)
		}
		return nil
	case tea.MouseButtonWheelUp:
		return m.cycleBuffer(-1)
	case tea.MouseButtonWheelDown:
		return m.cycleBuffer(1)
	case tea.MouseButtonLeft:
	default:
		return nil
	}
	switch hit.kind {
	case hitTab:
		if i := m.bufferIndex(hit.id); i >= 0 {
			m.showBuffer(m.buffers[i])
			return m.focusPane(focusEditor)
		}
	case hitClose:
		return m.closeBuffer(hit.id, false)
	case hitNew:
		return m.newDraft(m.sidebar.ContextParentID())
	case hitExplorer:
		return m.focusPane(focusSidebar)
	}
	return nil
}
