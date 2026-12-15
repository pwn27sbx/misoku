package dashboard_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/dashboard"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestDashboardRecentNotesProgress(t *testing.T) {
	m := dashboard.New(theme.DefaultTheme())
	m.SetSize(80, 30)
	m.SetRecentPages([]core.Page{
		{ID: "Misoku/sync.md", Title: "sync"},
		{ID: "quiet.md", Title: "quiet"},
	})
	m.SetProgress(map[string]core.Progress{
		"Misoku/sync.md": {Done: 3, Total: 4},
	})

	view := ansi.Strip(m.View())
	if !strings.Contains(view, "▰▰▰▱ 3/4") {
		t.Fatalf("dashboard recent note should show progress bar:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "quiet.md") && (strings.Contains(line, "▰") || strings.Contains(line, "▱") || strings.Contains(line, "/")) {
			t.Fatalf("quiet note must not show progress: %q", line)
		}
	}
}
