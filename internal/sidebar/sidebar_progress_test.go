package sidebar_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/sidebar"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestSidebarProgressWideNarrowAndQuiet(t *testing.T) {
	pages := []core.Page{
		{ID: "a.md", Title: "sync"},
		{ID: "b.md", Title: "done"},
		{ID: "c.md", Title: "quiet"},
	}
	progs := map[string]core.Progress{
		"a.md": {Done: 3, Total: 4},
		"b.md": {Done: 6, Total: 6},
	}

	m := sidebar.New(theme.DefaultTheme())
	m.SetPages(pages)
	m.SetProgress(progs)
	m.SetModified(map[string]bool{"a.md": true})

	// Wide (>= 28 cols): shows bar + numbers, dirty dot stays rightmost, quiet note shows nothing.
	m.SetSize(34, 15)
	wide := ansi.Strip(m.View())
	if !strings.Contains(wide, "▰▰▰▱ 3/4") {
		t.Fatalf("wide sidebar should show bar + numbers:\n%s", wide)
	}
	if !strings.Contains(wide, "▰▰▰▰ 6/6") {
		t.Fatalf("wide sidebar should show complete bar:\n%s", wide)
	}
	for _, line := range strings.Split(wide, "\n") {
		if strings.Contains(line, "sync.md") {
			iProg := strings.Index(line, "3/4")
			iDot := strings.LastIndex(line, "●")
			if iDot < iProg {
				t.Fatalf("modified dot must stay rightmost on dirty row: %q", line)
			}
		}
		if strings.Contains(line, "quiet.md") && (strings.Contains(line, "▰") || strings.Contains(line, "▱") || strings.Contains(line, "/")) {
			t.Fatalf("quiet note must show no progress: %q", line)
		}
	}

	// Narrow (< 28 cols): drops bar, keeps numbers.
	m.SetSize(22, 15)
	narrow := ansi.Strip(m.View())
	if strings.Contains(narrow, "▰") || strings.Contains(narrow, "▱") {
		t.Fatalf("narrow sidebar (<28) must drop bar:\n%s", narrow)
	}
	if !strings.Contains(narrow, "3/4") || !strings.Contains(narrow, "6/6") {
		t.Fatalf("narrow sidebar (<28) should keep numbers:\n%s", narrow)
	}

	// Very narrow (name would drop below 8 cols): drops numbers too, title stays visible.
	m.SetSize(14, 15)
	tiny := ansi.Strip(m.View())
	if strings.Contains(tiny, "3/4") || strings.Contains(tiny, "6/6") {
		t.Fatalf("very narrow sidebar must drop numbers when name < 8 cols:\n%s", tiny)
	}
	if !strings.Contains(tiny, "sync") {
		t.Fatalf("title must never disappear in very narrow sidebar:\n%s", tiny)
	}
}
