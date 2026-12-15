package preview

import (
	"regexp"
	"sort"
	"strings"

	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/theme"
	"github.com/pwn27sbx/misoku/internal/ui"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	checkboxRegex   = core.CheckboxRe
	bulletRegex     = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	numberedRegex   = regexp.MustCompile(`^(\s*)(\d+)[.)]\s+(.*)$`)
	blockquoteRegex = regexp.MustCompile(`^\s*>\s?(.*)$`)
	dividerRegex    = regexp.MustCompile(`^(\-{3,}|\*{3,}|_{3,})$`)
	headingRegex    = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	tableSepRegex   = regexp.MustCompile(`^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$`)

	htmlCommentRegex = regexp.MustCompile(`<!--.*?-->`)
	htmlAttrRegex    = func(name string) *regexp.Regexp {
		return regexp.MustCompile(`(?i)\b` + name + `\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))`)
	}
	altAttr = htmlAttrRegex("alt")
)

// styles bundles the per-theme styles used while compiling.
type styles struct {
	th        theme.Theme
	text      lipgloss.Style
	muted     lipgloss.Style
	code      lipgloss.Style
	link      lipgloss.Style
	headings  [6]lipgloss.Style
	quoteBar  lipgloss.Style
	calloutBr lipgloss.Style
	bullet    lipgloss.Style
	codeBox   lipgloss.Style
	codeLang  lipgloss.Style
	rule      lipgloss.Style
	look      Look
}

func newStyles(th theme.Theme) styles {
	return styles{
		th:    th,
		look:  DefaultLook(),
		text:  lipgloss.NewStyle().Foreground(th.Fg),
		muted: lipgloss.NewStyle().Foreground(th.GreyFg2),
		code:  lipgloss.NewStyle().Foreground(th.Orange).Background(th.OneBg),
		link:  lipgloss.NewStyle().Foreground(th.Blue).Underline(true),
		headings: [6]lipgloss.Style{
			lipgloss.NewStyle().Bold(true).Foreground(th.Blue),
			lipgloss.NewStyle().Bold(true).Foreground(th.Purple),
			lipgloss.NewStyle().Bold(true).Foreground(th.Green),
			lipgloss.NewStyle().Bold(true).Foreground(th.Yellow),
			lipgloss.NewStyle().Bold(true).Foreground(th.Cyan),
			lipgloss.NewStyle().Bold(true).Foreground(th.GreyFg2),
		},
		quoteBar:  lipgloss.NewStyle().Foreground(th.GreyFg),
		calloutBr: lipgloss.NewStyle().Foreground(th.Blue),
		bullet:    lipgloss.NewStyle().Foreground(th.Blue),
		codeBox: lipgloss.NewStyle().
			BorderStyle(ui.Border()).
			BorderForeground(th.Line).
			Foreground(th.Fg).
			Padding(0, 1),
		codeLang: lipgloss.NewStyle().Foreground(th.GreyFg2).Italic(true),
		rule:     lipgloss.NewStyle().Foreground(th.Line),
	}
}

// compiler accumulates rendered lines, collapsing runs of blank lines.
type compiler struct {
	st    styles
	width int // prose width
	// wide is the width tables and code blocks may use; zero, as in the
	// sub-compilers of embeds and columns, means width (see wideWidth).
	wide    int
	baseDir string // folder relative image paths resolve against
	hits    []Hit
	seen    map[string]int // occurrence counters for fold keys
	// Document positions of the block being rendered.
	lineOffset, fence, fenceEnd int
	cal                         CalendarView
	depth                       int  // embed nesting: 0 for the note itself
	noLinkDecor                 bool // true inside headings and tables
	out                         []string
	para                        []string

	// Draggable blocks: finished ones, ones still being drawn, and where the
	// current paragraph started.
	blocks            []Block
	pending           []Block
	paraLine, paraEnd int
	paraRow           int
}

// Block is one top-level piece of the note (paragraph, heading, list item,
// table, fenced block …) that can be dragged to a new place.
type Block struct {
	Row, H    int  // rows in the compiled output
	Line, End int  // document lines [Line, End)
	Folded    bool // a folded heading: the block's other lines are not drawn
}

// wideWidth is the width a table or code block may use: c.wide, never less
// than the prose width.
func (c *compiler) wideWidth() int { return max(c.wide, c.width) }

// openBlock starts a block covering document lines [line, end) of the
// current input; it is closed once the loop passes end.
func (c *compiler) openBlock(line, end int) {
	c.pending = append(c.pending, Block{Row: len(c.out), Line: c.lineOffset + line, End: c.lineOffset + end})
}

// closeBlocks finishes the pending blocks that end at or before line.
func (c *compiler) closeBlocks(line int) {
	keep := c.pending[:0]
	for _, b := range c.pending {
		if b.End <= c.lineOffset+line {
			c.addBlock(b, len(c.out))
		} else {
			keep = append(keep, b)
		}
	}
	c.pending = keep
}

// addBlock records block b, drawn on rows [b.Row, r1), without blank edge rows.
func (c *compiler) addBlock(b Block, r1 int) {
	r0 := b.Row
	for r0 < r1 && c.out[r0] == "" {
		r0++
	}
	for r1 > r0 && c.out[r1-1] == "" {
		r1--
	}
	if r1 > r0 {
		b.Row, b.H = r0, r1-r0
		c.blocks = append(c.blocks, b)
	}
}

func (c *compiler) emit(lines ...string) {
	for _, l := range lines {
		if l == "" && (len(c.out) == 0 || c.out[len(c.out)-1] == "") {
			continue
		}
		c.out = append(c.out, l)
	}
}

func (c *compiler) blank() { c.emit("") }

// Inline code spans are bracketed by these zero-width APC sequences, so
// wrapIndent can find them in styled text. Every marker is removed before
// the output leaves the compiler.
const (
	codeOpen  = "\x1b_misoku:code\x1b\\"
	codeClose = "\x1b_misoku:/code\x1b\\"
)

// While wrapping, a code span that fits on a line has its break points
// swapped for look-alikes ansi.Wrap never breaks at, so it moves to the next
// line whole instead of being cut at a space or a hyphen.
var (
	keepWhole    = strings.NewReplacer(" ", "\u00a0", "-", "\u2011")
	restoreWhole = strings.NewReplacer("\u00a0", " ", "\u2011", "-")
	stripCode    = strings.NewReplacer(codeOpen, "", codeClose, "")
)

// protectCode makes every code span in s no wider than w unbreakable and
// drops the markers of the others, which wrap like ordinary text. Spans that
// already hold a look-alike are left alone so restoreCode stays exact. The
// swap may touch the span's SGR sequences too, but those never contain a
// space or a hyphen.
func protectCode(s string, w int) string {
	var b strings.Builder
	for {
		i := strings.Index(s, codeOpen)
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], codeClose)
		if j < 0 {
			break
		}
		span := s[i+len(codeOpen) : i+j]
		b.WriteString(s[:i])
		if ansi.StringWidth(span) <= w && !strings.ContainsAny(span, "\u00a0\u2011") {
			b.WriteString(codeOpen + keepWhole.Replace(span) + codeClose)
		} else {
			b.WriteString(span)
		}
		s = s[i+j+len(codeClose):]
	}
	b.WriteString(s)
	return b.String()
}

// restoreCode undoes protectCode inside the marked spans of the wrapped
// lines and removes the markers. A span can still end up across two lines
// when the punctuation glued to it overflows, so the state carries over.
func restoreCode(lines []string) {
	inside := false
	for i, l := range lines {
		var b strings.Builder
		for l != "" {
			marker := codeOpen
			if inside {
				marker = codeClose
			}
			k := strings.Index(l, marker)
			if k < 0 {
				k = len(l)
			}
			if inside {
				b.WriteString(restoreWhole.Replace(l[:k]))
			} else {
				b.WriteString(l[:k])
			}
			if k == len(l) {
				break
			}
			l = l[k+len(marker):]
			inside = !inside
		}
		lines[i] = b.String()
	}
}

// wrapIndent word-wraps an already styled string to the pane width, prefixing
// the first line with first and continuation lines with rest. Inline code
// that fits on a line is never split.
func (c *compiler) wrapIndent(s, first, rest string) []string {
	w := max(c.width-ansi.StringWidth(first), 8)
	lines := strings.Split(ansi.Wrap(protectCode(s, w), w, ""), "\n")
	restoreCode(lines)
	for i := range lines {
		if i == 0 {
			lines[i] = first + lines[i]
		} else {
			lines[i] = rest + lines[i]
		}
	}
	return lines
}

func (c *compiler) flushPara() {
	if len(c.para) == 0 {
		return
	}
	text := strings.Join(c.para, " ")
	c.para = nil
	row := len(c.out)
	c.emit(c.wrapIndent(c.inline(text, c.st.text), "", "")...)
	c.addBlock(Block{Row: row, Line: c.lineOffset + c.paraLine, End: c.lineOffset + c.paraEnd}, len(c.out))
}

// Compile parses raw Markdown text and returns a styled ANSI string using the
// given Theme, wrapped to contentWidth columns.
func Compile(input string, th theme.Theme, contentWidth int) string {
	return CompileIn(input, th, contentWidth, "")
}

// CompileIn is Compile for a note stored in baseDir, so local images can be
// found and drawn.
func CompileIn(input string, th theme.Theme, contentWidth int, baseDir string) string {
	return CompileWith(input, th, contentWidth, baseDir, CalendarView{})
}

// CompileWith is CompileIn with a calendar navigation state.
func CompileWith(input string, th theme.Theme, contentWidth int, baseDir string, cal CalendarView) string {
	out, _ := CompileHits(input, th, contentWidth, baseDir, cal)
	return out
}

// CompileHits compiles and also returns the clickable regions of view
// blocks (rows in the output, lines in the original document).
func CompileHits(input string, th theme.Theme, contentWidth int, baseDir string, cal CalendarView) (out string, hits []Hit) {
	out, hits, _ = CompileBlocks(input, th, DefaultLook(), contentWidth, baseDir, cal)
	return out, hits
}

// CompileBlocks is CompileHits that also returns the note's draggable
// blocks, sorted by row (a list item's children follow it).
func CompileBlocks(input string, th theme.Theme, look Look, contentWidth int, baseDir string, cal CalendarView) (out string, hits []Hit, blocks []Block) {
	out, hits, blocks, _ = compileBlocks(input, th, look, contentWidth, contentWidth, baseDir, cal)
	return out, hits, blocks
}

// compileBlocks is CompileBlocks that also reports whether the compile
// panicked, in which case out is the error's text. Prose wraps at
// contentWidth; tables and code blocks may use up to wide columns.
func compileBlocks(input string, th theme.Theme, look Look, contentWidth, wide int, baseDir string, cal CalendarView) (out string, hits []Hit, blocks []Block, failed bool) {
	endImages := beginImageRender()
	defer endImages()
	defer func() {
		if r := recover(); r != nil {
			out = i18n.T(i18n.PreviewRenderError, r)
			hits, blocks, failed = nil, nil, true
		}
	}()
	if contentWidth < 10 {
		contentWidth, wide = 40, 40
	}
	st := newStyles(th)
	st.look = look.withDefaults()
	c := &compiler{st: st, width: contentWidth, wide: wide, baseDir: baseDir, cal: cal}
	c.compile(input)

	for len(c.out) > 0 && c.out[len(c.out)-1] == "" {
		c.out = c.out[:len(c.out)-1]
	}
	for i, l := range c.out {
		// Code spans that were not wrapped (table cells) still carry markers.
		c.out[i] = stripCode.Replace(l)
	}
	c.collectLinks()
	sort.SliceStable(c.blocks, func(a, b int) bool {
		if c.blocks[a].Row != c.blocks[b].Row {
			return c.blocks[a].Row < c.blocks[b].Row
		}
		return c.blocks[a].H > c.blocks[b].H
	})
	return strings.Join(c.out, "\n"), c.hits, c.blocks, false
}

// compile renders a whole note (or, for an embed, part of one) into c.out.
func (c *compiler) compile(input string) {
	raw := input
	meta, body := SplitFrontMatter(input)
	c.lineOffset = strings.Count(input, "\n") - strings.Count(body, "\n")
	input = body
	input = htmlCommentRegex.ReplaceAllString(strings.ReplaceAll(input, "\t", "    "), "")
	lines := strings.Split(input, "\n")

	deferCard := false
	if c.depth == 0 {
		c.header(meta)
		if !c.cal.Card.Empty() && startsWithHeading(lines) {
			deferCard = true
		} else {
			c.noteCard(c.cal.Card)
			if meta != nil {
				c.properties(raw)
			}
		}
	}

	var numbers map[int]string // outline numbers by line, when on
	if c.depth == 0 && c.st.look.HeadingNumbers {
		numbers = headingNumbers(lines)
	}

	for i := 0; i < len(lines); i++ {
		c.closeBlocks(i)
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// Fenced code blocks.
		if isFenceOpen(trimmed) {
			c.flushPara()
			lang := strings.TrimSpace(trimmed[3:])
			open := i
			i = fenceEnd(lines, open)
			code := append([]string(nil), lines[open+1:i]...)
			c.openBlock(open, min(i+1, len(lines)))
			c.fence, c.fenceEnd = c.lineOffset+open, c.lineOffset+i
			c.codeBlock(lang, code)
			continue
		}

		// $$ … $$ equations, on one line or spread over several.
		if strings.HasPrefix(trimmed, "$$") {
			c.flushPara()
			open := i
			rest := strings.TrimSpace(trimmed[2:])
			var body []string
			i = mathEnd(lines, open)
			if i == open {
				body = []string{rest[:strings.Index(rest, "$$")]}
			} else {
				if rest != "" {
					body = append(body, rest)
				}
				body = append(body, lines[open+1:min(i, len(lines))]...)
				if i < len(lines) {
					t := strings.TrimSpace(lines[i])
					body = append(body, t[:strings.Index(t, "$$")])
				}
			}
			c.openBlock(open, min(i+1, len(lines)))
			c.fence, c.fenceEnd = c.lineOffset+open, c.lineOffset+i
			c.codeBlock("math", body)
			continue
		}

		// Tables: a header row followed by a separator row.
		if isTableStart(lines, i) {
			c.flushPara()
			start := c.lineOffset + i
			rows := [][]string{splitRow(line)}
			end := tableEnd(lines, i)
			for _, row := range lines[i+2 : end] {
				rows = append(rows, splitRow(row))
			}
			i = end
			c.openBlock(start-c.lineOffset, i)
			i--
			prevNoDecor := c.noLinkDecor
			c.noLinkDecor = true
			c.table(rows, start)
			c.noLinkDecor = prevNoDecor
			continue
		}

		// A line holding only an image is drawn as a picture.
		if alt, src, ok := standaloneImage(line); ok {
			c.flushPara()
			c.openBlock(i, i+1)
			c.image(alt, src)
			continue
		}

		// A line holding only "![[Note]]" shows that note (or image) here.
		if l, ok := standaloneEmbed(trimmed); ok {
			c.flushPara()
			c.openBlock(i, i+1)
			c.embed(l)
			continue
		}

		// Block ids ("^id") are link anchors, not text.
		line = stripBlockID(line)
		trimmed = strings.TrimSpace(line)

		// Lines made only of HTML layout tags (<div>, </p>, <br> …) vanish;
		// inline HTML elsewhere is handled by the inline parser.
		if isTagOnly(trimmed) {
			if inner := strings.TrimSpace(stripLayoutTags(trimmed)); inner == "" {
				continue
			}
		}

		switch {
		case trimmed == "":
			c.flushPara()
			c.blank()

		case dividerRegex.MatchString(trimmed):
			c.flushPara()
			c.openBlock(i, i+1)
			c.blank()
			c.emit(c.st.rule.Render(strings.Repeat("─", c.width)))
			c.blank()

		case headingRegex.MatchString(trimmed):
			c.flushPara()
			m := headingRegex.FindStringSubmatch(trimmed)
			level := len(m[1])
			st := c.st.headings[level-1]
			key := c.foldKey("h", m[1]+m[2])
			folded := c.folded(key)
			arrow := "▾ "
			switch {
			case c.depth > 0:
				arrow = "" // embedded sections don't fold
			case folded:
				arrow = "▸ "
			}
			icon := c.st.look.HeadingIcons[level-1]
			if n, ok := numbers[i]; ok {
				icon = n + " "
			}
			prefix := arrow + icon
			if c.st.look.HeadingBackground {
				st = st.Background(band(st.GetForeground().(lipgloss.Color), c.st.th.Base))
			}
			c.blank()
			if c.depth == 0 {
				c.hits = append(c.hits, Hit{Row: len(c.out), H: 1, X1: c.width, Kind: "fold", Arg: key, Line: -1})
			}
			// Continuation lines start under the first line's text.
			rest := strings.Repeat(" ", ansi.StringWidth(prefix))
			prevNoDecor := c.noLinkDecor
			c.noLinkDecor = true
			heading := c.wrapIndent(c.inline(m[2], st), st.Render(prefix), rest)
			c.noLinkDecor = prevNoDecor
			end := i + 1
			if folded {
				end = sectionEnd(lines, i, level)
			}
			c.openBlock(i, end)
			if folded {
				c.pending[len(c.pending)-1].Folded = true
				hidden := sectionLength(lines, i, level)
				heading[len(heading)-1] += c.st.muted.Render("  " + i18n.N(i18n.PreviewHiddenLines, hidden, hidden))
				c.emit(heading...)
				if deferCard {
					deferCard = false
					c.blank()
					c.noteCard(c.cal.Card)
					if meta != nil {
						c.properties(raw)
					}
				}
				i = end - 1 // the section's lines draw nothing
				continue
			}
			if c.st.look.HeadingBackground {
				for j, h := range heading {
					if pad := c.width - ansi.StringWidth(h); pad > 0 {
						heading[j] = h + st.Render(strings.Repeat(" ", pad))
					}
				}
			}
			c.emit(heading...)
			if level == 1 && !c.st.look.HeadingBackground {
				c.emit(c.st.headings[0].Render(strings.Repeat("━", min(c.width, max(ansi.StringWidth(m[2])+2, 8)))))
			}
			c.blank()
			if deferCard {
				deferCard = false
				c.noteCard(c.cal.Card)
				if meta != nil {
					c.properties(raw)
				}
			}

		case checkboxRegex.MatchString(line):
			c.flushPara()
			c.openBlock(i, listItemEnd(lines, i))
			m := checkboxRegex.FindStringSubmatch(line)
			indent := strings.Repeat(" ", len(m[1]))
			// The box itself is the click target: "- [-]" with no todo glyph
			// stays plain text, and so gets none.
			if glyph := c.boxGlyph(m[2]); glyph != "" {
				x0 := ansi.StringWidth(indent)
				c.hits = append(c.hits, Hit{
					Row: len(c.out), H: 1, X0: x0, X1: x0 + ansi.StringWidth(glyph),
					Kind: HitCheckbox, Line: c.lineOffset + i,
				})
			}
			switch {
			case m[2] == "-" && c.st.look.Todo == "":
				// No todo glyph configured: "[-]" is just text in a bullet.
				c.bulletLine(line, m[1], "[-] "+m[3])
			case m[2] == "-":
				box := lipgloss.NewStyle().Foreground(c.st.th.Yellow).Render(c.st.look.Todo + " ")
				c.emit(c.wrapIndent(c.inline(m[3], c.st.text), indent+box, indent+"  ")...)
			case m[2] == "x" || m[2] == "X":
				box := lipgloss.NewStyle().Foreground(c.st.th.Green).Render(c.st.look.Checked + " ")
				text := c.inline(m[3], c.st.muted.Strikethrough(true))
				c.emit(c.wrapIndent(text, indent+box, indent+"  ")...)
			default:
				box := lipgloss.NewStyle().Foreground(c.st.th.GreyFg2).Render(c.st.look.Unchecked + " ")
				c.emit(c.wrapIndent(c.inline(m[3], c.st.text), indent+box, indent+"  ")...)
			}

		case bulletRegex.MatchString(line):
			c.flushPara()
			c.openBlock(i, listItemEnd(lines, i))
			m := bulletRegex.FindStringSubmatch(line)
			c.bulletLine(line, m[1], m[2])

		case numberedRegex.MatchString(line):
			c.flushPara()
			c.openBlock(i, listItemEnd(lines, i))
			m := numberedRegex.FindStringSubmatch(line)
			indent := strings.Repeat(" ", len(m[1]))
			num := c.st.bullet.Bold(true).Render(m[2] + ".")
			pad := strings.Repeat(" ", len(m[2])+2)
			c.emit(c.wrapIndent(c.inline(m[3], c.st.text), indent+num+" ", indent+pad)...)

		case blockquoteRegex.MatchString(line):
			c.flushPara()
			c.openBlock(i, i+1)
			m := blockquoteRegex.FindStringSubmatch(line)
			body := m[1]
			bar := c.st.quoteBar.Render("▎ ")
			st := c.st.muted.Italic(true)
			if kind, rest, ok := callout(body); ok {
				bar = c.st.calloutBr.Render("▎ ")
				c.emit(bar + c.st.calloutBr.Bold(true).Render(kind))
				body = rest
				st = c.st.text
				if strings.TrimSpace(body) == "" {
					continue
				}
			}
			c.emit(c.wrapIndent(c.inline(body, st), bar, bar)...)

		default:
			if len(c.para) == 0 {
				c.paraLine = i
			}
			c.paraEnd = i + 1
			c.para = append(c.para, trimmed)
		}
	}
	c.flushPara()
	c.closeBlocks(len(lines))
}

// listItemEnd is the line after list item i and the more-indented lines
// (its children) under it.
func listItemEnd(lines []string, i int) int {
	indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
	end := i + 1
	for end < len(lines) {
		l := lines[end]
		if strings.TrimSpace(l) == "" || len(l)-len(strings.TrimLeft(l, " ")) <= indent {
			break
		}
		end++
	}
	return end
}

// boxGlyph is the mark the preview draws for the box of a to-do line, or ""
// when the line has no box of its own ("[-]" without a todo glyph).
func (c *compiler) boxGlyph(mark string) string {
	switch mark {
	case "-":
		return c.st.look.Todo
	case "x", "X":
		return c.st.look.Checked
	}
	return c.st.look.Unchecked
}

// bulletLine draws one bullet item: lead is its leading whitespace, text the
// item text. The glyph comes from the look, by depth.
func (c *compiler) bulletLine(_ string, lead, text string) {
	depth := len(lead) / 2
	indent := strings.Repeat(" ", len(lead))
	glyph := c.st.look.Bullets[depth%len(c.st.look.Bullets)]
	c.emit(c.wrapIndent(c.inline(text, c.st.text), indent+c.st.bullet.Render(glyph)+" ", indent+"  ")...)
}
