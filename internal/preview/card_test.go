package preview_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestNoteCardVariantAAndQuietDefault(t *testing.T) {
	th := theme.DefaultTheme()
	md := "---\ntags: sync\n---\n# Sync Engine\n\n- [x] one\n- [ ] two\n"

	t.Run("quiet by default when empty", func(t *testing.T) {
		without, _ := preview.CompileHits(md, th, 74, "", preview.CalendarView{})
		withEmpty, _ := preview.CompileHits(md, th, 74, "", preview.CalendarView{
			Card: &preview.NoteCard{UpdatedAt: time.Now()},
		})
		if without != withEmpty {
			t.Fatalf("empty card should render byte-identical to nil card:\nwithout:\n%s\nwithEmpty:\n%s", ansi.Strip(without), ansi.Strip(withEmpty))
		}
	})

	t.Run("variant A card with status, progress, dates, and 7 backlinks", func(t *testing.T) {
		bls := make([]preview.CardBacklink, 7)
		for i := range bls {
			bls[i] = preview.CardBacklink{
				ID:       fmt.Sprintf("Note%d.md", i+1),
				Title:    fmt.Sprintf("Linked Note %d", i+1),
				Line:     i + 2,
				Status:   core.StatusActive,
				Progress: core.Progress{Done: 2, Total: 4},
			}
		}
		card := &preview.NoteCard{
			Status:    core.StatusActive,
			Progress:  core.Progress{Done: 3, Total: 4},
			UpdatedAt: time.Now().Add(-72 * time.Hour),
			Created:   "2026-12-01",
			Backlinks: bls,
		}
		out, hits := preview.CompileHits(md, th, 74, "", preview.CalendarView{Card: card})
		plain := ansi.Strip(out)

		for _, want := range []string{
			"╭", "╰",
			"Status", "Active",
			"Progress", "▰▰▰▱", "3 of 4",
			"Updated", "3 days ago",
			"Created", "2026-12-01",
			"Linked to this note (7)",
			"Linked Note 1", "Linked Note 5", "and 2 more",
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("card missing %q:\n%s", want, plain)
			}
		}
		if strings.Contains(plain, "Linked Note 6") {
			t.Fatalf("card should cap backlinks at 5:\n%s", plain)
		}

		// Card must emit a clickable HitStatus hit and 5 HitNoteLink hits.
		statusHits := 0
		noteHits := 0
		for _, h := range hits {
			if h.Kind == preview.HitStatus {
				statusHits++
			}
			if h.Kind == preview.HitNoteLink {
				noteHits++
			}
		}
		if statusHits != 1 {
			t.Fatalf("expected 1 HitStatus hit, got %d", statusHits)
		}
		if noteHits != 5 {
			t.Fatalf("expected 5 HitNoteLink hits in card, got %d", noteHits)
		}
	})

	t.Run("created omitted when empty", func(t *testing.T) {
		card := &preview.NoteCard{
			Status:    core.StatusCompleted,
			UpdatedAt: time.Now().Add(-2 * time.Hour),
		}
		out, _ := preview.CompileHits("# Done\n", th, 74, "", preview.CalendarView{Card: card})
		plain := ansi.Strip(out)
		if strings.Contains(plain, "Created") {
			t.Fatalf("Created must never be invented when absent:\n%s", plain)
		}
	})

	t.Run("card renders after leading title and hides status/created from properties", func(t *testing.T) {
		note := "---\nstatus: active\ncreated: 2026-12-01\ntags: sync, backend\n---\n# Sync Engine\n\n- [x] one\n- [ ] two\n"
		card := &preview.NoteCard{
			Status:    core.StatusActive,
			Progress:  core.Progress{Done: 1, Total: 2},
			UpdatedAt: time.Now().Add(-24 * time.Hour),
			Created:   "2026-12-01",
		}
		out, _ := preview.CompileHits(note, th, 74, "", preview.CalendarView{Card: card})
		plain := ansi.Strip(out)
		iTitle := strings.Index(plain, "Sync Engine")
		iCard := strings.Index(plain, "╭")
		iProps := strings.Index(plain, "┌")
		if iTitle < 0 || iCard < 0 || iProps < 0 {
			t.Fatalf("expected title, card, and properties table:\n%s", plain)
		}
		if !(iTitle < iCard && iCard < iProps) {
			t.Fatalf("want order title (%d) < card (%d) < properties (%d):\n%s", iTitle, iCard, iProps, plain)
		}
		propsPart := plain[iProps:]
		if strings.Contains(propsPart, "status") || strings.Contains(propsPart, "created") {
			t.Fatalf("properties table must hide status and created while card shows them:\n%s", propsPart)
		}
		if !strings.Contains(propsPart, "tags") {
			t.Fatalf("properties table must keep other fields (tags):\n%s", propsPart)
		}
	})

	t.Run("properties table omitted when only status and created exist", func(t *testing.T) {
		note := "---\nstatus: active\ncreated: 2026-12-01\n---\n# Only Card Props\n\nBody.\n"
		card := &preview.NoteCard{
			Status:    core.StatusActive,
			UpdatedAt: time.Now(),
			Created:   "2026-12-01",
		}
		out, _ := preview.CompileHits(note, th, 74, "", preview.CalendarView{Card: card})
		plain := ansi.Strip(out)
		if strings.Contains(plain, "┌") {
			t.Fatalf("properties table should be omitted when only status/created exist:\n%s", plain)
		}
	})

	t.Run("card renders at top when note has no leading heading", func(t *testing.T) {
		note := "---\nstatus: active\ntags: ops\n---\nJust a paragraph without heading.\n"
		card := &preview.NoteCard{
			Status:    core.StatusActive,
			UpdatedAt: time.Now(),
		}
		out, _ := preview.CompileHits(note, th, 74, "", preview.CalendarView{Card: card})
		plain := ansi.Strip(out)
		iCard := strings.Index(plain, "╭")
		iProps := strings.Index(plain, "┌")
		iBody := strings.Index(plain, "Just a paragraph")
		if !(iCard >= 0 && iCard < iProps && iProps < iBody) {
			t.Fatalf("want card (%d) < properties (%d) < body (%d):\n%s", iCard, iProps, iBody, plain)
		}
	})
}

// TestNoteCardRendersOnceWithColumnsBlock pins that a columns block, whose
// columns are compiled as separate sub-documents, never repeats the card
// under each column's heading.
func TestNoteCardRendersOnceWithColumnsBlock(t *testing.T) {
	th := theme.DefaultTheme()
	md := "# Project\n\nIntro.\n\n~~~columns\n### 497 commits\nOne.\n+++\n### 48 releases\nTwo.\n+++\n### 22 plans\nThree.\n~~~\n\n- [x] a\n- [ ] b\n"
	card := &preview.NoteCard{Status: core.StatusActive, Progress: core.Progress{Done: 1, Total: 2}, UpdatedAt: time.Now()}
	out, _ := preview.CompileHits(md, th, 100, "", preview.CalendarView{Card: card})
	if n := strings.Count(ansi.Strip(out), "Status"); n != 1 {
		t.Fatalf("card rendered %d times, want 1:\n%s", n, ansi.Strip(out))
	}
}

func TestCardRowsNarrowAndEmpty(t *testing.T) {
	th := theme.DefaultTheme()

	if rows, hits := preview.CardRows(nil, 60, th); len(rows) != 0 || len(hits) != 0 {
		t.Fatalf("nil card -> (%d rows, %d hits), want (0, 0)", len(rows), len(hits))
	}
	if rows, hits := preview.CardRows(&preview.NoteCard{}, 60, th); len(rows) != 0 || len(hits) != 0 {
		t.Fatalf("empty card -> (%d rows, %d hits), want (0, 0)", len(rows), len(hits))
	}

	card := &preview.NoteCard{
		Status:    core.StatusActive,
		Progress:  core.Progress{Done: 2, Total: 4},
		UpdatedAt: time.Now().Add(-2 * time.Hour),
		Created:   "2026-12-01",
		Backlinks: []preview.CardBacklink{
			{ID: "alpha.md", Title: "A Very Long Linked Note Title That Must Truncate", Line: 3, Status: core.StatusCompleted, Progress: core.Progress{Done: 3, Total: 3}},
			{ID: "beta.md", Title: "Beta", Line: 1, Status: core.StatusActive, Progress: core.Progress{Done: 1, Total: 2}},
		},
	}

	// Normal width: includes Status hit and NoteLink hits, bar + numbers.
	rows, hits := preview.CardRows(card, 64, th)
	if len(rows) == 0 {
		t.Fatalf("expected non-empty rows")
	}
	var gotStatus, gotLinks int
	for _, h := range hits {
		switch h.Kind {
		case preview.HitStatus:
			gotStatus++
		case preview.HitNoteLink:
			gotLinks++
		}
	}
	if gotStatus != 1 || gotLinks != 2 {
		t.Fatalf("hits = (status=%d, links=%d), want (1, 2)", gotStatus, gotLinks)
	}

	// Narrow widths including < 20 columns: must not panic and must not overflow width.
	for _, w := range []int{40, 26, 18, 14, 10} {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			r, h := preview.CardRows(card, w, th)
			if len(r) == 0 || len(h) != 3 {
				t.Fatalf("width %d: got %d rows, %d hits; want >0 rows, 3 hits", w, len(r), len(h))
			}
			for i, row := range r {
				if rw := ansi.StringWidth(row); rw > w {
					t.Fatalf("width %d: row %d width=%d exceeds %d: %q", w, i, rw, w, ansi.Strip(row))
				}
			}
			joined := ansi.Strip(strings.Join(r, "\n"))
			if w < 20 && strings.Contains(joined, "▰") {
				t.Fatalf("width %d: progress bar should be dropped at narrow width:\n%s", w, joined)
			}
		})
	}
}
