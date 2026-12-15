package app

import (
	"strings"
	"time"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/rich"
)

// buildNoteCard assembles the top-of-note Variant A card for note id/text
// from the in-memory link index and page metadata (never re-reading files).
func (m *Model) buildNoteCard(id, text string, updatedAt time.Time) *preview.NoteCard {
	fm := core.ParseFrontMatter(text)
	var status core.NoteStatus
	if f, ok := fm.Get("status"); ok {
		status = core.ParseStatus(f.Value)
	}
	var created string
	if f, ok := fm.Get("created"); ok && f.List == nil && f.EndLine == f.Line {
		created = strings.TrimSpace(f.Value)
	}
	done, total := core.CountTasks(text)
	var bls []preview.CardBacklink
	if id != "" && m.index.idx != nil {
		for _, b := range m.index.idx.Backlinks(id) {
			bd, bt := m.index.idx.Progress(b.ID)
			bls = append(bls, preview.CardBacklink{
				ID:       b.ID,
				Title:    b.Title,
				Line:     b.Line,
				Status:   m.index.idx.Status(b.ID),
				Progress: core.Progress{Done: bd, Total: bt},
			})
		}
	}
	card := &preview.NoteCard{
		Status:    status,
		Progress:  core.Progress{Done: done, Total: total},
		UpdatedAt: updatedAt,
		Created:   created,
		Backlinks: bls,
	}
	if card.Empty() {
		return nil
	}
	return card
}

func (m *Model) buildRichCard(id, text string, updatedAt time.Time) *rich.NoteCard {
	pc := m.buildNoteCard(id, text, updatedAt)
	if pc == nil {
		return nil
	}
	bls := make([]rich.CardBacklink, len(pc.Backlinks))
	for i, b := range pc.Backlinks {
		bls[i] = rich.CardBacklink{
			ID:       b.ID,
			Title:    b.Title,
			Status:   b.Status,
			Progress: b.Progress,
		}
	}
	return &rich.NoteCard{
		Status:    pc.Status,
		Progress:  pc.Progress,
		UpdatedAt: pc.UpdatedAt,
		Created:   pc.Created,
		Backlinks: bls,
	}
}

func (m *Model) noteUpdatedAt(id string) time.Time {
	for _, p := range m.notes {
		if p.ID == id {
			return p.UpdatedAt
		}
	}
	return time.Time{}
}

func (m *Model) syncNoteCard() {
	b := m.activeBuffer()
	if b == nil {
		m.preview.SetCard(nil)
		return
	}
	text := m.liveText(b)
	m.preview.SetCard(m.buildNoteCard(b.id, text, m.noteUpdatedAt(b.id)))
}
