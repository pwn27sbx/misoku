package preview_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestFlowDiagramCenteredWhenNarrowAndFullWidthOffsetZero(t *testing.T) {
	th := theme.DefaultTheme()

	t.Run("narrow diagram is centered and following paragraph stays left-aligned", func(t *testing.T) {
		const colW = 88
		md := "```mermaid\ngraph TD\nA[One] --> B[Two]\n```\n\nParagraph after diagram.\n"
		out := ansi.Strip(preview.Compile(md, th, colW))
		lines := strings.Split(out, "\n")

		// Find diagram lines (box drawing characters) and the paragraph line.
		var diagLines []string
		paraLead := -1
		for _, l := range lines {
			if strings.ContainsAny(l, "┌┐└┘│─▼") {
				diagLines = append(diagLines, l)
			}
			if strings.Contains(l, "Paragraph after diagram.") {
				paraLead = len(l) - len(strings.TrimLeft(l, " "))
			}
		}
		if len(diagLines) == 0 {
			t.Fatalf("no diagram lines found:\n%s", out)
		}
		if paraLead != 0 {
			t.Fatalf("paragraph after diagram should start at column 0, got offset %d:\n%s", paraLead, out)
		}

		// Measure diagram's minimum leading spaces and natural width.
		minLead := colW
		maxRight := 0
		for _, l := range diagLines {
			lead := len(l) - len(strings.TrimLeft(l, " "))
			if lead < minLead {
				minLead = lead
			}
			if rw := ansi.StringWidth(strings.TrimRight(l, " ")); rw > maxRight {
				maxRight = rw
			}
		}
		diagW := maxRight - minLead
		wantLead := (colW - diagW) / 2
		if wantLead <= 0 {
			t.Fatalf("setup: expected diagram width %d < colW %d", diagW, colW)
		}
		if minLead != wantLead {
			t.Fatalf("narrow diagram left offset = %d, want (colW %d - diagW %d)/2 = %d:\n%s",
				minLead, colW, diagW, wantLead, out)
		}
	})

	t.Run("full-width diagram keeps offset 0", func(t *testing.T) {
		// At colW=10, the minimum node box (wrapW=6 -> 10 cols) fills the column width.
		const colW = 10
		md := "```mermaid\ngraph TD\nA[LongLabel] --> B[SecondBox]\n```\n"
		out := ansi.Strip(preview.Compile(md, th, colW))
		minLead := colW
		for _, l := range strings.Split(out, "\n") {
			if strings.ContainsAny(l, "┌┐└┘│─▼") {
				lead := len(l) - len(strings.TrimLeft(l, " "))
				if lead < minLead {
					minLead = lead
				}
			}
		}
		if minLead != 0 {
			t.Fatalf("full-width diagram left offset = %d, want 0:\n%s", minLead, out)
		}
	})
}
