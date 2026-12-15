package core

import (
	"regexp"
	"strings"
)

// CheckboxRe matches a Markdown bullet task item ("- [ ]", "* [x]", "+ [X]",
// "- [-]"), capturing leading indentation, the mark inside the brackets, and
// the item text. Preview and task counting share this single definition so the
// progress bar always matches the boxes the preview draws as tickable.
var CheckboxRe = regexp.MustCompile(`^(\s*)[-*+]\s+\[([ xX-])\]\s*(.*)$`)

// Progress holds the completed and total task counts of a note.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// FenceRun returns the fence character ('`' or '~') and run length that text
// opens with, or (0, 0) when text is not a CommonMark code fence.
func FenceRun(text string) (byte, int) {
	if text == "" || (text[0] != '`' && text[0] != '~') {
		return 0, 0
	}
	n := 1
	for n < len(text) && text[n] == text[0] {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	return text[0], n
}

// FencedRows reports, for each of the first n rows, whether it sits inside a
// fenced code block or opens one. A fence closes only on its own character,
// with a run at least as long as the opening one and nothing after it.
func FencedRows(rowText func(int) string, n int) []bool {
	fenced := make([]bool, n)
	var open byte
	openLen := 0
	for r := range n {
		t := strings.TrimSpace(rowText(r))
		c, k := FenceRun(t)
		fenced[r] = open != 0 || c != 0
		switch {
		case open != 0:
			if c == open && k >= openLen && strings.TrimSpace(t[k:]) == "" {
				open = 0
			}
		case c != 0:
			open, openLen = c, k
		}
	}
	return fenced
}

// InFence reports whether row sits inside a fenced code block, or opens one.
func InFence(rowText func(int) string, row int) bool {
	return FencedRows(rowText, row+1)[row]
}

// CountTasks counts completed and total bullet tasks in content, ignoring
// YAML front matter, fenced code blocks, ordered lists, blockquotes, and
// cancelled "[-]" tasks. It handles both LF and CRLF line endings.
func CountTasks(content string) (done, total int) {
	return countTasksInBody(ParseFrontMatter(content).Body)
}

func countTasksInBody(body string) (done, total int) {
	var open byte
	openLen := 0
	for len(body) > 0 {
		var line string
		if nl := strings.IndexByte(body, '\n'); nl >= 0 {
			line, body = body[:nl], body[nl+1:]
		} else {
			line, body = body, ""
		}
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		c, k := FenceRun(trimmed)
		if open != 0 {
			if c == open && k >= openLen && strings.TrimSpace(trimmed[k:]) == "" {
				open = 0
			}
			continue
		}
		if c != 0 {
			open, openLen = c, k
			continue
		}
		m := CheckboxRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		switch m[2] {
		case "x", "X":
			done++
			total++
		case " ":
			total++
		}
	}
	return done, total
}
