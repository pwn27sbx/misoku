package sidebar_test

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/sidebar"
	"github.com/pwn27sbx/misoku/internal/theme"
)

func TestSidebarAgentActivityPanel(t *testing.T) {
	pages := []core.Page{
		{ID: "roadmap.md", Title: "roadmap"},
		{ID: "spec.md", Title: "spec"},
	}
	m := sidebar.New(theme.DefaultTheme())
	m.SetPages(pages)
	m.SetSize(34, 24)

	// Quiet when no agent is connected.
	quiet := ansi.Strip(m.View())
	if strings.Contains(quiet, "agent") || strings.Contains(quiet, "󰏫") {
		t.Fatalf("sidebar must be quiet when no agent is connected:\n%s", quiet)
	}

	// Connected agent shows footer + active-edit pencil glyph + clickable action.
	now := time.Now()
	m.SetAgents(core.AgentSummary{
		Connected: 1,
		Clients:   []string{"Claude Code"},
		Actions: []core.AgentAction{
			{Time: now.Add(-4 * time.Second), Op: "write", NoteID: "roadmap.md"},
			{Time: now.Add(-2 * time.Minute), Op: "create", NoteID: "spec.md"},
		},
		ActiveNotes: map[string]bool{"roadmap.md": true},
	})
	connected := ansi.Strip(m.View())
	for _, want := range []string{"1 agent connected", "Claude Code", "write", "roadmap.md", "create", "spec.md", "󰏫"} {
		if !strings.Contains(connected, want) {
			t.Fatalf("agent panel missing %q:\n%s", want, connected)
		}
	}

	// Find the row holding "write" and verify AgentActionAt resolves roadmap.md.
	found := false
	for y, line := range strings.Split(connected, "\n") {
		if strings.Contains(line, "write") && strings.Contains(line, "roadmap.md") {
			if id, ok := m.AgentActionAt(y); !ok || id != "roadmap.md" {
				t.Fatalf("AgentActionAt(%d) = (%q, %v), want (roadmap.md, true)", y, id, ok)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("could not locate write action row:\n%s", connected)
	}
}
