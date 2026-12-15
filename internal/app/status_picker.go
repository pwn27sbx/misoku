package app

import (
	"crypto/sha256"
	"os"
	"strings"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/sidebar"

	tea "github.com/charmbracelet/bubbletea"
)

type statusChoice struct {
	status core.NoteStatus
	value  string // exact lowercase value written to front matter ("" removes the field)
	key    string // single-letter shortcut in menuDialog
	label  i18n.Key
}

var statusChoices = []statusChoice{
	{status: core.StatusNone, value: "", key: "n", label: i18n.AppStatusNone},
	{status: core.StatusActive, value: "active", key: "a", label: i18n.AppStatusActive},
	{status: core.StatusOnHold, value: "on-hold", key: "h", label: i18n.AppStatusOnHold},
	{status: core.StatusCompleted, value: "completed", key: "c", label: i18n.AppStatusCompleted},
	{status: core.StatusDropped, value: "dropped", key: "d", label: i18n.AppStatusDropped},
}

// closedStatusMsg carries the result of setting a closed note's status on disk.
type closedStatusMsg struct {
	id            string
	choice        int
	updatedText   string
	changedOnDisk bool
	listRefused   bool
	err           error
}

// openStatusPicker opens the 5-row status menu for the sidebar's selected note
// when the sidebar has focus, or for the active open note otherwise.
func (m *Model) openStatusPicker() tea.Cmd {
	if m.focus == focusSidebar {
		p, ok := m.sidebar.SelectedPage()
		if !ok || p.IsFolder {
			return nil
		}
		id := p.ID
		return m.openStatusMenu(func(m *Model, choice int) tea.Cmd {
			return m.applyNoteStatus(id, choice)
		})
	}
	if m.activeBuffer() == nil {
		return nil
	}
	return m.openStatusMenu(func(m *Model, choice int) tea.Cmd {
		return m.applyOpenNoteStatus(choice)
	})
}

func (m *Model) openStatusMenu(onChoose func(*Model, int) tea.Cmd) tea.Cmd {
	th := m.theme
	items := make([]string, len(statusChoices))
	keys := make([]string, len(statusChoices))
	glyphs := make([]menuGlyph, len(statusChoices))
	for i, c := range statusChoices {
		items[i] = i18n.T(c.label)
		keys[i] = c.key
		if g, col, ok := sidebar.StatusGlyph(c.status, th); ok {
			glyphs[i] = menuGlyph{text: g, color: col}
		} else {
			glyphs[i] = menuGlyph{text: "—", color: th.MutedFg}
		}
	}
	m.keyMenu(i18n.T(i18n.AppStatusTitle), items, keys, glyphs, onChoose)
	return nil
}

func (m *Model) applyOpenNoteStatus(choice int) tea.Cmd {
	if choice < 0 || choice >= len(statusChoices) || m.activeBuffer() == nil {
		return nil
	}
	ch := statusChoices[choice]
	fm := core.ParseFrontMatter(m.content.Value())
	key := "status"
	if f, ok := fm.Get("status"); ok {
		if f.List != nil || f.EndLine > f.Line {
			m.setError(i18n.T(i18n.AppStatusListRefused))
			return nil
		}
		key = f.Key
	}
	if ch.value == "" {
		m.content.RemoveFrontMatter(key)
		m.setStatus(i18n.T(i18n.AppStatusCleared))
	} else {
		m.content.SetFrontMatter(key, ch.value)
		m.setStatus(i18n.T(i18n.AppStatusUpdated, i18n.T(ch.label)))
	}
	m.tableEdited()
	m.applyStatuses()
	return nil
}

// applyNoteStatus sets the status of note id: if it is open in any buffer, it
// updates the buffer (never writing under an open buffer); otherwise it runs an
// atomic, sha256-guarded disk write in a tea.Cmd.
func (m *Model) applyNoteStatus(id string, choice int) tea.Cmd {
	if choice < 0 || choice >= len(statusChoices) {
		return nil
	}
	if id == m.active && m.activeBuffer() != nil {
		return m.applyOpenNoteStatus(choice)
	}
	if idx := m.bufferIndex(id); idx >= 0 {
		b := m.buffers[idx]
		updated, listRefused := applyStatusToText(b.text, statusChoices[choice])
		if listRefused {
			m.setError(i18n.T(i18n.AppStatusListRefused))
			return nil
		}
		b.text = updated
		b.textVer++
		m.refreshModified()
		if m.index.idx != nil {
			m.index.idx.SetContent(id, updated)
		}
		m.applyStatuses()
		m.reportStatusChoice(choice)
		return nil
	}
	return setClosedNoteStatusCmd(m.store.Root(), id, choice, nil)
}

func applyStatusToText(text string, ch statusChoice) (updated string, listRefused bool) {
	fm := core.ParseFrontMatter(text)
	key := "status"
	if f, ok := fm.Get("status"); ok {
		if f.List != nil || f.EndLine > f.Line {
			return text, true
		}
		key = f.Key
	}
	if ch.value == "" {
		return core.RemoveFrontMatterField(text, key), false
	}
	return core.SetFrontMatterField(text, key, ch.value), false
}

func setClosedNoteStatusCmd(root, id string, choice int, beforeWrite func(abs string)) tea.Cmd {
	return func() tea.Msg {
		if choice < 0 || choice >= len(statusChoices) {
			return closedStatusMsg{id: id, choice: choice}
		}
		abs, err := core.ConfinedPath(root, id)
		if err != nil {
			return closedStatusMsg{id: id, choice: choice, err: err}
		}
		orig, err := os.ReadFile(abs)
		if err != nil {
			return closedStatusMsg{id: id, choice: choice, err: err}
		}
		origHash := sha256.Sum256(orig)
		crlf := strings.Contains(string(orig), "\r\n")
		norm := strings.ReplaceAll(string(orig), "\r\n", "\n")
		updated, listRefused := applyStatusToText(norm, statusChoices[choice])
		if listRefused {
			return closedStatusMsg{id: id, choice: choice, listRefused: true}
		}
		if beforeWrite != nil {
			beforeWrite(abs)
		}
		cur, err := os.ReadFile(abs)
		if err != nil {
			return closedStatusMsg{id: id, choice: choice, err: err}
		}
		if sha256.Sum256(cur) != origHash {
			return closedStatusMsg{id: id, choice: choice, changedOnDisk: true}
		}
		out := updated
		if crlf {
			out = strings.ReplaceAll(out, "\n", "\r\n")
		}
		if err := core.WriteFileAtomic(abs, []byte(out)); err != nil {
			return closedStatusMsg{id: id, choice: choice, err: err}
		}
		return closedStatusMsg{id: id, choice: choice, updatedText: updated}
	}
}

func (m *Model) finishClosedStatus(msg closedStatusMsg) {
	switch {
	case msg.changedOnDisk:
		m.setError(i18n.T(i18n.AppStatusChanged))
	case msg.listRefused:
		m.setError(i18n.T(i18n.AppStatusListRefused))
	case msg.err != nil:
		m.setError(msg.err.Error())
	default:
		if m.index.idx != nil {
			m.index.idx.SetContent(msg.id, msg.updatedText)
		}
		m.applyStatuses()
		m.reportStatusChoice(msg.choice)
	}
}

func (m *Model) reportStatusChoice(choice int) {
	if choice < 0 || choice >= len(statusChoices) {
		return
	}
	ch := statusChoices[choice]
	if ch.value == "" {
		m.setStatus(i18n.T(i18n.AppStatusCleared))
	} else {
		m.setStatus(i18n.T(i18n.AppStatusUpdated, i18n.T(ch.label)))
	}
}
