package app

import (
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

// openStatusPicker opens the 5-row status menu for the open note.
func (m *Model) openStatusPicker() tea.Cmd {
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
