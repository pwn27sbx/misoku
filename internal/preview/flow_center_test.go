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

	t.Run("right-side loop and label centers the node column", func(t *testing.T) {
		const colW = 100
		md := "```mermaid\ngraph TD\nA[Plan] --> B[Build]\nB --> C[Verify]\nC -->|fix issue| B\n```\n"
		out := ansi.Strip(preview.Compile(md, th, colW))

		// Measure node box horizontal extent from box top/bottom borders (┌...┐).
		nodeLeft := colW
		nodeRight := 0
		maxLineW := 0
		for _, l := range strings.Split(out, "\n") {
			if w := ansi.StringWidth(strings.TrimRight(l, " ")); w > maxLineW {
				maxLineW = w
			}
			if i := strings.IndexRune(l, '┌'); i >= 0 {
				leftCols := ansi.StringWidth(l[:i])
				if j := strings.IndexRune(l[i:], '┐'); j >= 0 {
					rightCols := ansi.StringWidth(l[:i+j]) + 1
					if leftCols < nodeLeft {
						nodeLeft = leftCols
					}
					if rightCols > nodeRight {
						nodeRight = rightCols
					}
				}
			}
		}
		if nodeRight <= nodeLeft {
			t.Fatalf("no node boxes found:\n%s", out)
		}
		if maxLineW > colW {
			t.Fatalf("diagram overflowed colW %d (max line width %d):\n%s", colW, maxLineW, out)
		}
		nodeCenter := (nodeLeft + nodeRight) / 2
		colCenter := colW / 2
		diff := nodeCenter - colCenter
		if diff < 0 {
			diff = -diff
		}
		if diff > 1 {
			t.Fatalf("node column [%d..%d] center %d != column center %d (±1):\n%s",
				nodeLeft, nodeRight, nodeCenter, colCenter, out)
		}
	})

	t.Run("right-side loop shifts left just enough to fit when centering nodes would overflow", func(t *testing.T) {
		md := "```mermaid\ngraph TD\nA[Plan] --> B[Build]\nB --> C[Verify]\nC -->|very long loop label| B\n```\n"
		// First measure natural diagram width at a wide column.
		wide := ansi.Strip(preview.Compile(md, th, 120))
		minLead, maxRight := 120, 0
		for _, l := range strings.Split(wide, "\n") {
			trimmed := strings.TrimRight(l, " ")
			if trimmed == "" {
				continue
			}
			lead := len(trimmed) - len(strings.TrimLeft(trimmed, " "))
			if lead < minLead {
				minLead = lead
			}
			if rw := ansi.StringWidth(trimmed); rw > maxRight {
				maxRight = rw
			}
		}
		diagW := maxRight - minLead
		// Pick colW slightly wider than diagW so centering nodes alone would push the label past colW.
		colW := diagW + 4
		out := ansi.Strip(preview.Compile(md, th, colW))
		tightMinLead, tightMaxRight := colW, 0
		for _, l := range strings.Split(out, "\n") {
			trimmed := strings.TrimRight(l, " ")
			if trimmed == "" {
				continue
			}
			lead := len(trimmed) - len(strings.TrimLeft(trimmed, " "))
			if lead < tightMinLead {
				tightMinLead = lead
			}
			if rw := ansi.StringWidth(trimmed); rw > tightMaxRight {
				tightMaxRight = rw
			}
		}
		if tightMaxRight > colW {
			t.Fatalf("clamped diagram overflowed colW %d (maxRight=%d):\n%s", colW, tightMaxRight, out)
		}
		if tightMinLead != colW-diagW {
			t.Fatalf("clamped left offset = %d, want colW(%d)-diagW(%d) = %d:\n%s",
				tightMinLead, colW, diagW, colW-diagW, out)
		}
	})
}
