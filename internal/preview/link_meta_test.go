package preview_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestPreviewLinksShowStatusAndProgress(t *testing.T) {
	th := theme.DefaultTheme()
	notes := map[string]preview.Note{
		"Sync":     {ID: "Sync.md", Title: "Sync"},
		"Auth.md":  {ID: "Auth.md", Title: "Auth"},
		"Quiet":    {ID: "Quiet.md", Title: "Quiet"},
		"Sync.md":  {ID: "Sync.md", Title: "Sync"},
		"Auth":     {ID: "Auth.md", Title: "Auth"},
		"Quiet.md": {ID: "Quiet.md", Title: "Quiet"},
	}
	meta := map[string]preview.NoteMeta{
		"Sync.md": {Status: core.StatusActive, Progress: core.Progress{Done: 3, Total: 4}},
		"Auth.md": {Status: core.StatusCompleted, Progress: core.Progress{Done: 6, Total: 6}},
	}
	cal := preview.CalendarView{
		Notes: func(target string) (preview.Note, bool) {
			n, ok := notes[target]
			return n, ok
		},
		NoteMeta: meta,
	}

	md := "# Heading with [[Sync]]\n\n" +
		"Check [[Sync]] and [Auth](Auth.md) and [[Quiet]] and [[Missing]].\n\n" +
		"| Note |\n| --- |\n| [[Sync]] |\n"

	out, hits := preview.CompileHits(md, th, 74, "", cal)
	plain := ansi.Strip(out)

	// Paragraph links carry target status + compact progress.
	if !strings.Contains(plain, "Sync\u00a0●\u00a03/4") {
		t.Fatalf("expected wiki link decoration on Sync:\n%s", plain)
	}
	if !strings.Contains(plain, "Auth\u00a0✓\u00a06/6") {
		t.Fatalf("expected markdown link decoration on Auth.md:\n%s", plain)
	}
	// Quiet and missing notes have no decoration.
	if strings.Contains(plain, "Quiet\u00a0") || strings.Contains(plain, "Missing\u00a0") {
		t.Fatalf("quiet/missing links must stay undecorated:\n%s", plain)
	}
	// Heading and table cells must NOT show decoration.
	lines := strings.Split(plain, "\n")
	if strings.Contains(lines[0], "3/4") {
		t.Fatalf("heading link must not be decorated: %q", lines[0])
	}
	for _, l := range lines {
		if strings.Contains(l, "│") && strings.Contains(l, "3/4") {
			t.Fatalf("table cell link must not be decorated: %q", l)
		}
	}

	// Hit box for [[Sync]] must stay strictly on "Sync", not include "● 3/4".
	var syncHit *preview.Hit
	for i := range hits {
		if hits[i].Kind == preview.HitWikiLink && hits[i].Arg == "Sync" && hits[i].Row > 1 {
			syncHit = &hits[i]
			break
		}
	}
	if syncHit == nil {
		t.Fatalf("expected wiki link hit for Sync, got %+v", hits)
	}
	if w := syncHit.X1 - syncHit.X0; w != len("Sync") {
		t.Fatalf("Sync hit width = %d, want %d (badge must be outside hit box)", w, len("Sync"))
	}

	// Wrapping test: badge never splits onto a new line away from its link.
	wrapMD := "Some leading prose words before [[Sync]] end."
	wrapped, _ := preview.CompileHits(wrapMD, th, 36, "", cal)
	wPlain := ansi.Strip(wrapped)
	if !strings.Contains(wPlain, "Sync\u00a0●\u00a03/4") {
		t.Fatalf("link badge split across wrapped lines:\n%s", wPlain)
	}
}
