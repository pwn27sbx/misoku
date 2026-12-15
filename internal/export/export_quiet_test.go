package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/export"
)

func TestPDFExportOmitsProgressBadgesAndNoteCard(t *testing.T) {
	md := "---\nstatus: active\ncreated: 2026-12-01\n---\n# Release Plan\n\nSee [[Other]] for details.\n\n- [x] Done task\n- [ ] Open task\n"
	var buf bytes.Buffer
	if err := export.PDF(md, export.Options{Title: "Release Plan"}, &buf); err != nil {
		t.Fatalf("export.PDF: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatal("expected non-empty PDF output")
	}
	// PDF stream must not contain preview-only card chrome or progress block glyphs.
	raw := buf.String()
	for _, forbidden := range []string{"Linked to this note", "▰▰", "▱▱"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("exported PDF must not include preview-only %q", forbidden)
		}
	}
}
