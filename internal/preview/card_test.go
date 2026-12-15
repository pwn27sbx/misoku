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
}
