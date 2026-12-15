package ui_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/pwn27sbx/misoku/internal/theme"
	"github.com/pwn27sbx/misoku/internal/ui"
)

func TestProgressBar(t *testing.T) {
	th := theme.DefaultTheme()

	tests := []struct {
		name       string
		done       int
		total      int
		width      int
		wantPlain  string
		wantFilled int
		wantEmpty  int
	}{
		{name: "quiet when total is zero", done: 0, total: 0, width: 4, wantPlain: ""},
		{name: "none done", done: 0, total: 3, width: 4, wantPlain: "▱▱▱▱ 0/3", wantFilled: 0, wantEmpty: 4},
		{name: "partial", done: 3, total: 4, width: 4, wantPlain: "▰▰▰▱ 3/4", wantFilled: 3, wantEmpty: 1},
		{name: "complete", done: 6, total: 6, width: 4, wantPlain: "▰▰▰▰ 6/6", wantFilled: 4, wantEmpty: 0},
		{name: "small non-zero shows at least one block", done: 1, total: 20, width: 4, wantPlain: "▰▱▱▱ 1/20", wantFilled: 1, wantEmpty: 3},
		{name: "almost done never looks full", done: 19, total: 20, width: 4, wantPlain: "▰▰▰▱ 19/20", wantFilled: 3, wantEmpty: 1},
		{name: "compact numbers only when width is zero", done: 3, total: 4, width: 0, wantPlain: "3/4"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ui.ProgressBar(tt.done, tt.total, tt.width, th)
			plain := ansi.Strip(got)
			if plain != tt.wantPlain {
				t.Fatalf("ProgressBar(%d,%d,%d) plain = %q, want %q", tt.done, tt.total, tt.width, plain, tt.wantPlain)
			}
			if tt.width > 0 && tt.total > 0 {
				if strings.Count(plain, "▰") != tt.wantFilled || strings.Count(plain, "▱") != tt.wantEmpty {
					t.Fatalf("blocks in %q: filled=%d empty=%d, want %d/%d", plain, strings.Count(plain, "▰"), strings.Count(plain, "▱"), tt.wantFilled, tt.wantEmpty)
				}
			}
		})
	}

	t.Run("works on transparent theme", func(t *testing.T) {
		got := ansi.Strip(ui.ProgressBar(2, 4, 4, th.Transparent()))
		if got != "▰▰▱▱ 2/4" {
			t.Fatalf("transparent theme plain = %q, want %q", got, "▰▰▱▱ 2/4")
		}
	})
}
