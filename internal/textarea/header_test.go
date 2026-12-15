package textarea

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func newHeaderTestModel(width, height int, text string, showNums bool) Model {
	m := New()
	m.ShowLineNumbers = showNums
	m.Prompt = ""
	m.EndOfBufferCharacter = '~'
	m.SetWidth(width)
	m.SetHeight(height)
	m.Focus()
	m.SetValue(text)
	m.GotoTop()
	return m
}

func TestHeaderRowIndexAndQuietDefault(t *testing.T) {
	base := newHeaderTestModel(40, 10, "alpha\nbeta\ngamma", true)
	baseView := base.View()

	m := newHeaderTestModel(40, 10, "alpha\nbeta\ngamma", true)
	m.SetHeader(nil)
	if got := m.View(); got != baseView {
		t.Fatalf("empty header View() differs from baseline:\ngot:\n%q\nwant:\n%q", got, baseView)
	}
	if first, _ := m.LineRows(0); first != 0 {
		t.Fatalf("LineRows(0) without header = %d, want 0", first)
	}

	hdr := []string{"╭──────────╮", "│ Status   │", "╰──────────╯", ""}
	m.SetHeader(hdr)

	if first, n := m.LineRows(0); first != len(hdr) || n != 1 {
		t.Fatalf("LineRows(0) with header = (%d, %d), want (%d, 1)", first, n, len(hdr))
	}
	if got := m.visualLineCount(); got != len(hdr)+3 {
		t.Fatalf("visualLineCount() = %d, want %d", got, len(hdr)+3)
	}

	// Clearing the header restores starts[0] == 0 and byte-identical View().
	m.SetHeader(nil)
	if first, _ := m.LineRows(0); first != 0 {
		t.Fatalf("LineRows(0) after clearing header = %d, want 0", first)
	}
	if got := m.View(); got != baseView {
		t.Fatalf("View() after clearing header differs from baseline")
	}
}

func TestHeaderMoveToVisualClampsWithoutPanic(t *testing.T) {
	m := newHeaderTestModel(40, 10, "first line\nsecond line", true)
	m.SetHeader([]string{"hdr0", "hdr1", "hdr2"})
	m.SetRowCol(1, 4)

	for _, v := range []int{-1, 0, 1, 2} {
		m.moveToVisual(v, 3)
		line, col := m.CursorPosition()
		if line != 1 || col != 1 {
			t.Fatalf("moveToVisual(%d, 3) -> (%d, %d), want (1, 1)", v, line, col)
		}
	}
}

func TestHeaderAtAndClickLeavesCursor(t *testing.T) {
	m := newHeaderTestModel(40, 10, "line one\nline two\nline three", true)
	m.SetHeader([]string{"h0", "h1", "h2"})

	for y := range 3 {
		row, ok := m.HeaderAt(y)
		if !ok || row != y {
			t.Fatalf("HeaderAt(%d) = (%d, %v), want (%d, true)", y, row, ok, y)
		}
	}
	if _, ok := m.HeaderAt(3); ok {
		t.Fatalf("HeaderAt(3) = true, want false (text row)")
	}
	if _, ok := m.HeaderAt(-1); ok {
		t.Fatalf("HeaderAt(-1) = true, want false")
	}

	// Clicking a header row must leave the cursor where it was.
	m.SetRowCol(2, 5)
	m.ClickAt(8, 1)
	if line, col := m.CursorPosition(); line != 3 || col != 6 {
		t.Fatalf("ClickAt on header moved cursor to (%d, %d), want (3, 6)", line, col)
	}

	// Scrolled 1 row into header: y=0 is header row 1, y=1 is header row 2, y=2 is text.
	m.viewport.YOffset = 1
	if row, ok := m.HeaderAt(0); !ok || row != 1 {
		t.Fatalf("scrolled HeaderAt(0) = (%d, %v), want (1, true)", row, ok)
	}
	if row, ok := m.HeaderAt(1); !ok || row != 2 {
		t.Fatalf("scrolled HeaderAt(1) = (%d, %v), want (2, true)", row, ok)
	}
	if _, ok := m.HeaderAt(2); ok {
		t.Fatalf("scrolled HeaderAt(2) = true, want false")
	}
}

func TestHeaderNavigationUpGgPageUp(t *testing.T) {
	var lines []string
	for i := 1; i <= 40; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	m := newHeaderTestModel(40, 10, strings.Join(lines, "\n"), true)
	m.SetHeader([]string{"h0", "h1", "h2", "h3"})

	// Cursor Up from line 1 stays on line 1 and keeps header visible.
	m.GotoTop()
	m.CursorUp()
	if line, _ := m.CursorPosition(); line != 1 {
		t.Fatalf("CursorUp on line 1 -> line %d, want 1", line)
	}
	if m.YOffset() != 0 {
		t.Fatalf("YOffset after CursorUp on line 1 = %d, want 0", m.YOffset())
	}

	// Deep in the note -> gg reveals the header with cursor on line 1.
	m.GotoBottom()
	if m.YOffset() == 0 {
		t.Fatalf("expected non-zero YOffset at bottom")
	}
	m.GotoTop()
	if line, _ := m.CursorPosition(); line != 1 {
		t.Fatalf("GotoTop -> line %d, want 1", line)
	}
	if m.YOffset() != 0 {
		t.Fatalf("YOffset after GotoTop = %d, want 0 (header revealed)", m.YOffset())
	}

	// Deep in the note -> PageUp to the top reveals the header with cursor on line 1.
	m.GotoBottom()
	for range 6 {
		m.MoveCursorBy(-10)
	}
	if line, _ := m.CursorPosition(); line != 1 {
		t.Fatalf("PageUp to top -> line %d, want 1", line)
	}
	if m.YOffset() != 0 {
		t.Fatalf("YOffset after PageUp to top = %d, want 0 (header revealed)", m.YOffset())
	}

	// Scrolling down 1 row with the wheel while on line 1 must not jump the cursor.
	m.ScrollBy(1)
	if line, _ := m.CursorPosition(); line != 1 {
		t.Fatalf("ScrollBy(1) from top jumped cursor to line %d, want 1", line)
	}
	if m.YOffset() != 1 {
		t.Fatalf("YOffset after ScrollBy(1) = %d, want 1", m.YOffset())
	}

	// GotoTop from partially scrolled header reveals row 0.
	m.GotoTop()
	if m.YOffset() != 0 {
		t.Fatalf("GotoTop from partial header left YOffset=%d, want 0", m.YOffset())
	}
}

func TestHeaderSelectionExcludesHeader(t *testing.T) {
	m := newHeaderTestModel(40, 10, "first\nsecond\nthird", true)
	m.SetHeader([]string{"HEADER LINE 1", "HEADER LINE 2"})
	m.GotoTop()
	m.StartSelection()
	m.CursorDown()
	m.CursorEnd()

	got := m.SelectedText()
	if strings.Contains(got, "HEADER") {
		t.Fatalf("SelectedText included header: %q", got)
	}
	if got != "first\nsecond" {
		t.Fatalf("SelectedText = %q, want %q", got, "first\nsecond")
	}
}

func TestHeaderSetDisplayOffsetInsideHeader(t *testing.T) {
	m := newHeaderTestModel(40, 10, "alpha\nbeta\ngamma", true)
	m.SetHeader([]string{"h0", "h1", "h2", "h3"})
	m.viewport.YOffset = 2

	d := &Display{
		Lines: []DisplayLine{
			{Raw: true},
			{Raw: true},
			{Raw: true},
		},
	}
	m.SetDisplay(d)
	if m.YOffset() < 0 || m.YOffset() >= m.visualLineCount() {
		t.Fatalf("YOffset out of range after SetDisplay: %d (total %d)", m.YOffset(), m.visualLineCount())
	}
	// Calling View must not panic.
	_ = m.View()
}

func TestHeaderViewLayoutAndEndOfBuffer(t *testing.T) {
	for _, showNums := range []bool{true, false} {
		name := "no-nums"
		if showNums {
			name = "with-nums"
		}
		t.Run(name, func(t *testing.T) {
			m := newHeaderTestModel(30, 8, "first\nsecond", showNums)
			m.HideCursor = true
			m.SetHeader([]string{"CARD TOP", "CARD BOT", ""})

			raw := ansi.Strip(m.View())
			rows := strings.Split(raw, "\n")
			if len(rows) != 8 {
				t.Fatalf("rendered row count = %d, want 8:\n%s", len(rows), raw)
			}
			// Rows 0..2 are header rows with blank gutter when line numbers are on.
			if !strings.Contains(rows[0], "CARD TOP") {
				t.Fatalf("row 0 = %q, want CARD TOP", rows[0])
			}
			if !strings.Contains(rows[1], "CARD BOT") {
				t.Fatalf("row 1 = %q, want CARD BOT", rows[1])
			}
			if showNums {
				// Header gutter must not contain a line number.
				if strings.HasPrefix(strings.TrimLeft(rows[0], " "), "1") {
					t.Fatalf("header row 0 should have blank gutter, got %q", rows[0])
				}
				// Row 3 is logical line 0, numbered "1".
				if !strings.Contains(rows[3], "1") || !strings.Contains(rows[3], "first") {
					t.Fatalf("row 3 = %q, want line number 1 and 'first'", rows[3])
				}
				if !strings.Contains(rows[4], "2") || !strings.Contains(rows[4], "second") {
					t.Fatalf("row 4 = %q, want line number 2 and 'second'", rows[4])
				}
			} else {
				if !strings.Contains(rows[3], "first") {
					t.Fatalf("row 3 = %q, want 'first'", rows[3])
				}
				if !strings.Contains(rows[4], "second") {
					t.Fatalf("row 4 = %q, want 'second'", rows[4])
				}
			}
			// Rows 5..7 are EndOfBuffer (~) rows, proving EOB padding counts H.
			for i := 5; i < 8; i++ {
				if !strings.HasPrefix(rows[i], "~") {
					t.Fatalf("row %d = %q, want EndOfBuffer '~'", i, rows[i])
				}
			}
		})
	}
}

func TestHeaderNarrowWidthUnder20(t *testing.T) {
	m := newHeaderTestModel(16, 8, "hello world from narrow pane", true)
	m.HideCursor = true
	m.SetHeader([]string{"╭────────╮", "│ Active │", "╰────────╯"})

	out := ansi.Strip(m.View())
	rows := strings.Split(out, "\n")
	if len(rows) != 8 {
		t.Fatalf("narrow view rows = %d, want 8", len(rows))
	}
	if !strings.Contains(rows[1], "Active") {
		t.Fatalf("narrow header row 1 = %q, want Active", rows[1])
	}
}

func TestHeaderEditingAndScrollStability(t *testing.T) {
	m := newHeaderTestModel(40, 10, "alpha\nbeta\ngamma", true)
	m.SetHeader([]string{"H0", "H1", "H2"})
	m.GotoTop()

	// Type text on line 1.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!")})
	if m.YOffset() != 0 {
		t.Fatalf("YOffset drifted on typing: %d", m.YOffset())
	}

	// Press Enter.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	// Paste text.
	m.InsertString("pasted")
	// Delete current line (dd equivalent).
	m.DeleteLine()

	// Re-applying identical header must keep YOffset stable.
	offBefore := m.YOffset()
	m.SetHeader([]string{"H0", "H1", "H2"})
	if m.YOffset() != offBefore {
		t.Fatalf("identical SetHeader moved YOffset from %d to %d", offBefore, m.YOffset())
	}

	// Buffer Value() must never contain header rows.
	val := m.Value()
	if strings.Contains(val, "H0") || strings.Contains(val, "H1") {
		t.Fatalf("Value() leaked header content: %q", val)
	}
	if val != "!\nbeta\ngamma" {
		t.Fatalf("Value() = %q, want %q", val, "!\nbeta\ngamma")
	}
}
