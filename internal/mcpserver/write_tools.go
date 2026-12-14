package mcpserver

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/core"
)

const maxAttachBytes = 20 * 1024 * 1024

var atxHeadingRe = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)

func (s *server) registerWriteTools(srv *mcp.Server) {
	destructive := &mcp.ToolAnnotations{DestructiveHint: boolPtr(true)}
	nonDestructive := &mcp.ToolAnnotations{DestructiveHint: boolPtr(false)}

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_create_note",
		Description: "Create a new note at a vault-relative path, with optional frontmatter and content. Refuses if the note already exists.",
		Annotations: nonDestructive,
	}, s.handleCreateNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_create_folder",
		Description: "Create a new folder at a vault-relative path. Refuses if the folder already exists.",
		Annotations: nonDestructive,
	}, s.handleCreateFolder)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_write_note",
		Description: "Replace a note's full content atomically, requiring expected_hash from misoku_read_note.",
		Annotations: destructive,
	}, s.handleWriteNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_edit_note",
		Description: "Replace exact text inside a note (single match unless replace_all is true), preserving line endings.",
		Annotations: nonDestructive,
	}, s.handleEditNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_append_note",
		Description: "Append text to the end of a note or under a unique ATX heading outside code fences.",
		Annotations: nonDestructive,
	}, s.handleAppendNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_set_frontmatter",
		Description: "Set string or list frontmatter fields, or remove a key with null.",
		Annotations: nonDestructive,
	}, s.handleSetFrontmatter)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_rename_note",
		Description: "Rename a note and optionally rewrite links across the vault.",
		Annotations: destructive,
	}, s.handleRenameNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_move_note",
		Description: "Move a note into another folder (or vault root, or another note's sidecar) and optionally rewrite links.",
		Annotations: destructive,
	}, s.handleMoveNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_delete_note",
		Description: "Move a note (and its sidecar folder) to the OS Trash and report broken backlinks. Refuses if no Trash is available.",
		Annotations: destructive,
	}, s.handleDeleteNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_attach_file",
		Description: "Attach a base64-encoded file (max 20 MB) to a note's assets folder and return the Markdown link.",
		Annotations: nonDestructive,
	}, s.handleAttachFile)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_link_mentions",
		Description: "Turn unlinked mentions of a target note into wiki links across specified notes, checking all expected_hashes first.",
		Annotations: nonDestructive,
	}, s.handleLinkMentions)
}

func (s *server) checkHash(id, expectedHash string) ([]byte, string, error) {
	raw, err := s.readConfinedRaw(id)
	if err != nil {
		return nil, "", err
	}
	cur := hashBytes(raw)
	if strings.TrimSpace(expectedHash) == "" || !strings.EqualFold(cur, strings.TrimSpace(expectedHash)) {
		return nil, "", fmt.Errorf("conflict: note changed since it was read (current_hash: %s)", cur)
	}
	return raw, strings.ReplaceAll(string(raw), "\r\n", "\n"), nil
}

func (s *server) writeConfinedText(id, content string) (string, error) {
	abs, err := core.ConfinedPath(s.store.Root(), id)
	if err != nil {
		return "", err
	}
	out := strings.ReplaceAll(content, "\r\n", "\n")
	if old, err := os.ReadFile(abs); err == nil && strings.Contains(string(old), "\r\n") {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	data := []byte(out)
	if err := core.WriteFileAtomic(abs, data); err != nil {
		return "", err
	}
	return hashBytes(data), nil
}

type createNoteInput struct {
	Path        string         `json:"path" jsonschema:"Vault-relative path for the new note (e.g. Ideas/New note)"`
	Content     string         `json:"content,omitempty" jsonschema:"Optional Markdown body for the new note"`
	Frontmatter map[string]any `json:"frontmatter,omitempty" jsonschema:"Optional frontmatter map of string or []string values"`
}

type createNoteOutput struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	ContentHash string `json:"content_hash"`
}

func (s *server) handleCreateNote(_ context.Context, _ *mcp.CallToolRequest, in createNoteInput) (*mcp.CallToolResult, createNoteOutput, error) {
	if strings.TrimSpace(in.Path) == "" {
		return nil, createNoteOutput{}, errors.New("path is required")
	}
	if looksLikeUnsafePath(in.Path) {
		return nil, createNoteOutput{}, core.ErrOutsideVault
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, err := s.store.ParseNewEntry("", in.Path)
	if err != nil {
		return nil, createNoteOutput{}, err
	}
	if entry.Note.ID == "" {
		return nil, createNoteOutput{}, errors.New("path names a folder, not a note; use misoku_create_folder")
	}
	for _, f := range entry.Folders {
		if _, err := core.ConfinedPath(s.store.Root(), strings.TrimSuffix(f.ID, ".md")); err != nil {
			return nil, createNoteOutput{}, err
		}
	}
	confinedAbs, err := core.ConfinedPath(s.store.Root(), entry.Note.ID)
	if err != nil {
		return nil, createNoteOutput{}, err
	}
	if entry.Exists {
		return nil, createNoteOutput{}, fmt.Errorf("note %q already exists", entry.Note.ID)
	}

	finalContent := in.Content
	if len(in.Frontmatter) > 0 {
		finalContent, err = applyFrontmatterFields(finalContent, in.Frontmatter)
		if err != nil {
			return nil, createNoteOutput{}, err
		}
	}

	page, err := s.store.CreateEntry(entry)
	if err != nil {
		return nil, createNoteOutput{}, err
	}

	if finalContent != "" {
		data := []byte(finalContent)
		if err := core.WriteFileAtomic(confinedAbs, data); err != nil {
			return nil, createNoteOutput{}, err
		}
		return nil, createNoteOutput{
			ID:          page.ID,
			Title:       page.Title,
			ContentHash: hashBytes(data),
		}, nil
	}
	return nil, createNoteOutput{
		ID:          page.ID,
		Title:       page.Title,
		ContentHash: hashBytes(nil),
	}, nil
}

type createFolderInput struct {
	Path string `json:"path" jsonschema:"Vault-relative folder path to create"`
}

type createFolderOutput struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (s *server) handleCreateFolder(_ context.Context, _ *mcp.CallToolRequest, in createFolderInput) (*mcp.CallToolResult, createFolderOutput, error) {
	p := strings.TrimSpace(in.Path)
	if p == "" {
		return nil, createFolderOutput{}, errors.New("path is required")
	}
	if looksLikeUnsafePath(p) {
		return nil, createFolderOutput{}, core.ErrOutsideVault
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, err := s.store.ParseNewEntry("", p)
	if err != nil {
		return nil, createFolderOutput{}, err
	}
	for _, f := range entry.Folders {
		if _, err := core.ConfinedPath(s.store.Root(), strings.TrimSuffix(f.ID, ".md")); err != nil {
			return nil, createFolderOutput{}, err
		}
	}
	if entry.Exists {
		return nil, createFolderOutput{}, fmt.Errorf("folder %q already exists", strings.TrimSuffix(entry.Path, "/"))
	}
	page, err := s.store.CreateEntry(entry)
	if err != nil {
		return nil, createFolderOutput{}, err
	}
	return nil, createFolderOutput{ID: page.ID, Title: page.Title}, nil
}

type writeNoteInput struct {
	Note         string `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	Content      string `json:"content" jsonschema:"Full replacement Markdown content"`
	ExpectedHash string `json:"expected_hash" jsonschema:"SHA-256 hex hash from misoku_read_note"`
}

type writeNoteOutput struct {
	ID          string `json:"id"`
	ContentHash string `json:"content_hash"`
}

func (s *server) handleWriteNote(_ context.Context, _ *mcp.CallToolRequest, in writeNoteInput) (*mcp.CallToolResult, writeNoteOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.confinedPages()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, writeNoteOutput{}, err
	}
	if _, _, err := s.checkHash(page.ID, in.ExpectedHash); err != nil {
		return nil, writeNoteOutput{}, err
	}
	newHash, err := s.writeConfinedText(page.ID, in.Content)
	if err != nil {
		return nil, writeNoteOutput{}, err
	}
	return nil, writeNoteOutput{ID: page.ID, ContentHash: newHash}, nil
}

type editNoteInput struct {
	Note         string `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	OldText      string `json:"old_text" jsonschema:"Exact LF-normalised text to replace"`
	NewText      string `json:"new_text" jsonschema:"Replacement text"`
	ExpectedHash string `json:"expected_hash" jsonschema:"SHA-256 hex hash from misoku_read_note"`
	ReplaceAll   bool   `json:"replace_all,omitempty" jsonschema:"Replace every occurrence instead of requiring a single match"`
}

type editNoteOutput struct {
	ID           string `json:"id"`
	Replacements int    `json:"replacements"`
	ContentHash  string `json:"content_hash"`
}

func (s *server) handleEditNote(_ context.Context, _ *mcp.CallToolRequest, in editNoteInput) (*mcp.CallToolResult, editNoteOutput, error) {
	if in.OldText == "" {
		return nil, editNoteOutput{}, errors.New("old_text must not be empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.confinedPages()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, editNoteOutput{}, err
	}
	_, content, err := s.checkHash(page.ID, in.ExpectedHash)
	if err != nil {
		return nil, editNoteOutput{}, err
	}

	oldNorm := strings.ReplaceAll(in.OldText, "\r\n", "\n")
	newNorm := strings.ReplaceAll(in.NewText, "\r\n", "\n")
	count := strings.Count(content, oldNorm)
	if count == 0 {
		return nil, editNoteOutput{}, errors.New("old_text not found in note")
	}
	if count > 1 && !in.ReplaceAll {
		return nil, editNoteOutput{}, fmt.Errorf("old_text matched %d times; provide more context or set replace_all=true", count)
	}

	var updated string
	if in.ReplaceAll {
		updated = strings.ReplaceAll(content, oldNorm, newNorm)
	} else {
		updated = strings.Replace(content, oldNorm, newNorm, 1)
		count = 1
	}

	newHash, err := s.writeConfinedText(page.ID, updated)
	if err != nil {
		return nil, editNoteOutput{}, err
	}
	return nil, editNoteOutput{
		ID:           page.ID,
		Replacements: count,
		ContentHash:  newHash,
	}, nil
}

type appendNoteInput struct {
	Note         string `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	Text         string `json:"text" jsonschema:"Text to append"`
	ExpectedHash string `json:"expected_hash" jsonschema:"SHA-256 hex hash from misoku_read_note"`
	UnderHeading string `json:"under_heading,omitempty" jsonschema:"Exact ATX heading text to append under (outside code fences)"`
}

func (s *server) handleAppendNote(_ context.Context, _ *mcp.CallToolRequest, in appendNoteInput) (*mcp.CallToolResult, writeNoteOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.confinedPages()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, writeNoteOutput{}, err
	}
	_, content, err := s.checkHash(page.ID, in.ExpectedHash)
	if err != nil {
		return nil, writeNoteOutput{}, err
	}

	var updated string
	if strings.TrimSpace(in.UnderHeading) == "" {
		text := strings.ReplaceAll(in.Text, "\r\n", "\n")
		if content == "" {
			updated = text
		} else if strings.HasSuffix(content, "\n") {
			updated = content + text
		} else {
			updated = content + "\n" + text
		}
	} else {
		updated, err = appendUnderHeading(content, in.UnderHeading, strings.ReplaceAll(in.Text, "\r\n", "\n"))
		if err != nil {
			return nil, writeNoteOutput{}, err
		}
	}

	newHash, err := s.writeConfinedText(page.ID, updated)
	if err != nil {
		return nil, writeNoteOutput{}, err
	}
	return nil, writeNoteOutput{ID: page.ID, ContentHash: newHash}, nil
}

func appendUnderHeading(content, heading, text string) (string, error) {
	want := strings.TrimSpace(heading)
	lines := strings.Split(content, "\n")
	startIdx := core.FrontMatterEnd(lines) + 1

	type match struct {
		line  int
		level int
	}
	var matches []match

	var fenceCh byte
	fenceLen := 0
	for i := startIdx; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if fenceLen > 0 {
			if isClosingFence(t, fenceCh, fenceLen) {
				fenceLen = 0
			}
			continue
		}
		if ch, n := openingFence(t); n >= 3 {
			fenceCh, fenceLen = ch, n
			continue
		}
		if m := atxHeadingRe.FindStringSubmatch(t); m != nil {
			if strings.TrimSpace(m[2]) == want {
				matches = append(matches, match{line: i, level: len(m[1])})
			}
		}
	}

	if len(matches) == 0 {
		return "", fmt.Errorf("heading %q not found", heading)
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("heading %q matched %d times; refusing ambiguous append", heading, len(matches))
	}

	m := matches[0]
	insertAt := len(lines)
	fenceCh, fenceLen = 0, 0
	for i := m.line + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if fenceLen > 0 {
			if isClosingFence(t, fenceCh, fenceLen) {
				fenceLen = 0
			}
			continue
		}
		if ch, n := openingFence(t); n >= 3 {
			fenceCh, fenceLen = ch, n
			continue
		}
		if hm := atxHeadingRe.FindStringSubmatch(t); hm != nil && len(hm[1]) <= m.level {
			insertAt = i
			break
		}
	}

	// Keep any blank separator lines directly before the next heading below our
	// inserted text so the section formatting stays clean.
	sepStart := insertAt
	for sepStart > m.line+1 && strings.TrimSpace(lines[sepStart-1]) == "" {
		sepStart--
	}

	addLines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	out := make([]string, 0, len(lines)+len(addLines))
	out = append(out, lines[:sepStart]...)
	out = append(out, addLines...)
	out = append(out, lines[sepStart:]...)
	return strings.Join(out, "\n"), nil
}

func openingFence(trimmed string) (byte, int) {
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0
	}
	ch := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0
	}
	return ch, n
}

func isClosingFence(trimmed string, ch byte, minLen int) bool {
	if len(trimmed) < minLen || trimmed[0] != ch {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

type setFrontmatterInput struct {
	Note         string         `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	Fields       map[string]any `json:"fields" jsonschema:"Map of key to string, []string, or null (to remove)"`
	ExpectedHash string         `json:"expected_hash" jsonschema:"SHA-256 hex hash from misoku_read_note"`
}

func (s *server) handleSetFrontmatter(_ context.Context, _ *mcp.CallToolRequest, in setFrontmatterInput) (*mcp.CallToolResult, writeNoteOutput, error) {
	if len(in.Fields) == 0 {
		return nil, writeNoteOutput{}, errors.New("fields must not be empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.confinedPages()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, writeNoteOutput{}, err
	}
	_, content, err := s.checkHash(page.ID, in.ExpectedHash)
	if err != nil {
		return nil, writeNoteOutput{}, err
	}

	updated, err := applyFrontmatterFields(content, in.Fields)
	if err != nil {
		return nil, writeNoteOutput{}, err
	}
	newHash, err := s.writeConfinedText(page.ID, updated)
	if err != nil {
		return nil, writeNoteOutput{}, err
	}
	return nil, writeNoteOutput{ID: page.ID, ContentHash: newHash}, nil
}

func applyFrontmatterFields(text string, fields map[string]any) (string, error) {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		if strings.TrimSpace(k) == "" {
			return "", errors.New("frontmatter key must not be empty")
		}
		v := fields[k]
		switch val := v.(type) {
		case nil:
			text = core.RemoveFrontMatterField(text, k)
		case string:
			text = core.SetFrontMatterField(text, k, val)
		case []string:
			text = setFrontMatterList(text, k, val)
		case []any:
			items := make([]string, len(val))
			for i, elem := range val {
				str, ok := elem.(string)
				if !ok {
					return "", fmt.Errorf("frontmatter field %q list element %d must be a string", k, i)
				}
				items[i] = str
			}
			text = setFrontMatterList(text, k, items)
		default:
			return "", fmt.Errorf("frontmatter field %q must be a string, list of strings, or null", k)
		}
	}
	return text, nil
}

// setFrontMatterList writes key as a YAML flow list "[a, b]" without wrapping
// the brackets in outer quotes, so core.ParseFrontMatter reads it back as List.
func setFrontMatterList(text, key string, items []string) string {
	formatted := make([]string, len(items))
	for i, it := range items {
		if strings.ContainsAny(it, ",[]\"':#") || strings.TrimSpace(it) != it {
			if strings.Contains(it, `"`) {
				formatted[i] = "'" + it + "'"
			} else {
				formatted[i] = `"` + it + `"`
			}
		} else {
			formatted[i] = it
		}
	}
	flow := "[" + strings.Join(formatted, ", ") + "]"

	fm := core.ParseFrontMatter(text)
	lines := strings.Split(text, "\n")
	cr := ""
	if fm.EndLine >= 0 && strings.HasSuffix(lines[0], "\r") || fm.EndLine < 0 && strings.Contains(text, "\r\n") {
		cr = "\r"
	}
	eol := cr + "\n"
	if fm.EndLine < 0 {
		return "---" + eol + key + ": " + flow + eol + "---" + eol + text
	}
	if f, ok := fm.Get(key); ok {
		out := append([]string{}, lines[:f.Line]...)
		out = append(out, f.Key+": "+flow+cr)
		return strings.Join(append(out, lines[f.EndLine+1:]...), "\n")
	}
	out := append([]string{}, lines[:fm.EndLine]...)
	out = append(out, key+": "+flow+cr)
	return strings.Join(append(out, lines[fm.EndLine:]...), "\n")
}

type renameNoteInput struct {
	Note         string `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	NewTitle     string `json:"new_title" jsonschema:"New title for the note"`
	ExpectedHash string `json:"expected_hash" jsonschema:"SHA-256 hex hash from misoku_read_note"`
	UpdateLinks  *bool  `json:"update_links,omitempty" jsonschema:"Rewrite links across the vault (default true)"`
}

type moveOrRenameOutput struct {
	OldID       string   `json:"old_id"`
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Relinked    []string `json:"relinked"`
	Skipped     []string `json:"skipped"`
	ContentHash string   `json:"content_hash"`
}

func (s *server) handleRenameNote(_ context.Context, _ *mcp.CallToolRequest, in renameNoteInput) (*mcp.CallToolResult, moveOrRenameOutput, error) {
	if strings.TrimSpace(in.NewTitle) == "" {
		return nil, moveOrRenameOutput{}, errors.New("new_title is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	before := s.confinedPages()
	page, _, err := s.resolveNote(before, in.Note, "")
	if err != nil {
		return nil, moveOrRenameOutput{}, err
	}
	if _, _, err := s.checkHash(page.ID, in.ExpectedHash); err != nil {
		return nil, moveOrRenameOutput{}, err
	}

	renamed, err := s.store.Rename(page.ID, in.NewTitle)
	if err != nil {
		return nil, moveOrRenameOutput{}, err
	}
	if _, err := core.ConfinedPath(s.store.Root(), renamed.ID); err != nil {
		return nil, moveOrRenameOutput{}, err
	}

	updateLinks := in.UpdateLinks == nil || *in.UpdateLinks
	relinked := []string{}
	skipped := []string{}
	if updateLinks && renamed.ID != page.ID {
		relinked, skipped, err = s.applyRelinks(before, []core.Move{{From: page.ID, To: renamed.ID}})
		if err != nil {
			return nil, moveOrRenameOutput{}, err
		}
	}

	raw, err := s.readConfinedRaw(renamed.ID)
	if err != nil {
		return nil, moveOrRenameOutput{}, err
	}
	return nil, moveOrRenameOutput{
		OldID:       page.ID,
		ID:          renamed.ID,
		Title:       renamed.Title,
		Relinked:    relinked,
		Skipped:     skipped,
		ContentHash: hashBytes(raw),
	}, nil
}

type moveNoteInput struct {
	Note         string `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	DestFolder   string `json:"dest_folder" jsonschema:"Destination folder ID, note ID (for sidecar), or empty string for vault root"`
	ExpectedHash string `json:"expected_hash" jsonschema:"SHA-256 hex hash from misoku_read_note"`
	UpdateLinks  *bool  `json:"update_links,omitempty" jsonschema:"Rewrite links across the vault (default true)"`
}

func (s *server) handleMoveNote(_ context.Context, _ *mcp.CallToolRequest, in moveNoteInput) (*mcp.CallToolResult, moveOrRenameOutput, error) {
	dest := strings.Trim(strings.TrimSpace(in.DestFolder), "/")
	if dest != "" {
		if _, err := core.ConfinedPath(s.store.Root(), dest); err != nil {
			return nil, moveOrRenameOutput{}, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	before := s.confinedPages()
	page, _, err := s.resolveNote(before, in.Note, "")
	if err != nil {
		return nil, moveOrRenameOutput{}, err
	}
	if _, _, err := s.checkHash(page.ID, in.ExpectedHash); err != nil {
		return nil, moveOrRenameOutput{}, err
	}

	moved, err := s.store.Move(page.ID, dest)
	if err != nil {
		return nil, moveOrRenameOutput{}, err
	}
	if _, err := core.ConfinedPath(s.store.Root(), moved.ID); err != nil {
		return nil, moveOrRenameOutput{}, err
	}

	updateLinks := in.UpdateLinks == nil || *in.UpdateLinks
	relinked := []string{}
	skipped := []string{}
	if updateLinks && moved.ID != page.ID {
		relinked, skipped, err = s.applyRelinks(before, []core.Move{{From: page.ID, To: moved.ID}})
		if err != nil {
			return nil, moveOrRenameOutput{}, err
		}
	}

	raw, err := s.readConfinedRaw(moved.ID)
	if err != nil {
		return nil, moveOrRenameOutput{}, err
	}
	return nil, moveOrRenameOutput{
		OldID:       page.ID,
		ID:          moved.ID,
		Title:       moved.Title,
		Relinked:    relinked,
		Skipped:     skipped,
		ContentHash: hashBytes(raw),
	}, nil
}

// applyRelinks mirrors internal/app/relink.go:planRelinksIn so link rewrites
// behave identically to the desktop app.
func (s *server) applyRelinks(before []core.Page, moves []core.Move) ([]string, []string, error) {
	newID := map[string]string{}
	for _, mv := range core.ExpandMoves(before, moves) {
		newID[mv.From] = mv.To
	}
	content := map[string]string{}
	for _, p := range before {
		if p.IsFolder {
			continue
		}
		id := p.ID
		if to, ok := newID[id]; ok {
			id = to
		}
		if text, err := s.readConfinedText(id); err == nil {
			content[p.ID] = text
		}
	}
	relinks := core.PlanRelinks(before, moves, content)
	if len(relinks) == 0 {
		return []string{}, []string{}, nil
	}
	done, skipped, err := s.store.ApplyRelinks(relinks)
	if err != nil {
		return nil, nil, err
	}
	relinked := make([]string, len(done))
	for i, r := range done {
		relinked[i] = r.ID
	}
	if skipped == nil {
		skipped = []string{}
	}
	return relinked, skipped, nil
}

type deleteNoteInput struct {
	Note         string `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	ExpectedHash string `json:"expected_hash" jsonschema:"SHA-256 hex hash from misoku_read_note"`
}

type deleteNoteOutput struct {
	ID              string          `json:"id"`
	Trashed         bool            `json:"trashed"`
	BrokenBacklinks []core.Backlink `json:"broken_backlinks"`
}

func (s *server) handleDeleteNote(_ context.Context, _ *mcp.CallToolRequest, in deleteNoteInput) (*mcp.CallToolResult, deleteNoteOutput, error) {
	if !s.hasTrash() {
		return nil, deleteNoteOutput{}, errors.New("trash is not available on this system; refusing permanent delete")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.refreshIndex()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, deleteNoteOutput{}, err
	}
	if _, _, err := s.checkHash(page.ID, in.ExpectedHash); err != nil {
		return nil, deleteNoteOutput{}, err
	}

	broken := s.index.Backlinks(page.ID)
	if broken == nil {
		broken = []core.Backlink{}
	}
	if err := s.store.Delete(page.ID); err != nil {
		return nil, deleteNoteOutput{}, err
	}
	return nil, deleteNoteOutput{
		ID:              page.ID,
		Trashed:         true,
		BrokenBacklinks: broken,
	}, nil
}

type attachFileInput struct {
	Note          string `json:"note" jsonschema:"Vault-relative note ID, title, or [[wiki target]]"`
	Filename      string `json:"filename" jsonschema:"Attachment filename (no path separators or leading dot)"`
	ContentBase64 string `json:"content_base64" jsonschema:"Base64-encoded file contents (max 20 MB decoded)"`
}

type attachFileOutput struct {
	NoteID       string `json:"note_id"`
	Path         string `json:"path"`
	MarkdownLink string `json:"markdown_link"`
}

func (s *server) handleAttachFile(_ context.Context, _ *mcp.CallToolRequest, in attachFileInput) (*mcp.CallToolResult, attachFileOutput, error) {
	name := strings.TrimSpace(in.Filename)
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`+"\x00") || name == ".." {
		return nil, attachFileOutput{}, fmt.Errorf("invalid attachment filename %q", in.Filename)
	}
	raw, err := base64.StdEncoding.DecodeString(in.ContentBase64)
	if err != nil {
		return nil, attachFileOutput{}, fmt.Errorf("invalid content_base64: %w", err)
	}
	if len(raw) > maxAttachBytes {
		return nil, attachFileOutput{}, fmt.Errorf("attachment exceeds maximum size of %d bytes", maxAttachBytes)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.confinedPages()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, attachFileOutput{}, err
	}

	noteDir := path.Dir(page.ID)
	if noteDir == "." {
		noteDir = ""
	}
	if _, err := core.ConfinedPath(s.store.Root(), noteDir); err != nil {
		return nil, attachFileOutput{}, err
	}
	assetsRel := path.Join(noteDir, "assets")
	if _, err := core.ConfinedPath(s.store.Root(), assetsRel); err != nil {
		return nil, attachFileOutput{}, err
	}

	tmpDir, err := os.MkdirTemp("", "misoku-mcp-attach-*")
	if err != nil {
		return nil, attachFileOutput{}, err
	}
	defer os.RemoveAll(tmpDir)

	tmpFile := filepath.Join(tmpDir, name)
	if err := os.WriteFile(tmpFile, raw, 0o600); err != nil {
		return nil, attachFileOutput{}, err
	}

	link, err := s.store.AttachFile(noteDir, tmpFile)
	if err != nil {
		return nil, attachFileOutput{}, err
	}

	ext := strings.ToLower(path.Ext(name))
	stem := strings.TrimSuffix(name, path.Ext(name))
	mdLink := fmt.Sprintf("[%s](%s)", name, link)
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp":
		mdLink = fmt.Sprintf("![%s](%s)", stem, link)
	}

	return nil, attachFileOutput{
		NoteID:       page.ID,
		Path:         link,
		MarkdownLink: mdLink,
	}, nil
}

type linkMentionsInput struct {
	Note           string            `json:"note" jsonschema:"Target note ID, title, or [[wiki target]]"`
	InNotes        []string          `json:"in_notes" jsonschema:"Required list of vault-relative note IDs to update"`
	ExpectedHashes map[string]string `json:"expected_hashes" jsonschema:"Required map of note ID to expected SHA-256 hash"`
}

type linkedNoteResult struct {
	ID          string `json:"id"`
	LinksAdded  int    `json:"links_added"`
	ContentHash string `json:"content_hash"`
}

type linkMentionsOutput struct {
	TargetID string             `json:"target_id"`
	Updated  []linkedNoteResult `json:"updated"`
}

func (s *server) handleLinkMentions(_ context.Context, _ *mcp.CallToolRequest, in linkMentionsInput) (*mcp.CallToolResult, linkMentionsOutput, error) {
	if len(in.InNotes) == 0 {
		return nil, linkMentionsOutput{}, errors.New("in_notes is required and must not be empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	allPages := s.confinedPages()
	target, _, err := s.resolveNote(allPages, in.Note, "")
	if err != nil {
		return nil, linkMentionsOutput{}, err
	}

	byID := make(map[string]core.Page, len(allPages))
	for _, p := range allPages {
		if !p.IsFolder {
			byID[p.ID] = p
		}
	}

	// Verify every note's confinement and expected_hash before writing anything.
	subset := make([]core.Page, 0, len(in.InNotes))
	seen := map[string]bool{}
	for _, id := range in.InNotes {
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, err := core.ConfinedPath(s.store.Root(), id); err != nil {
			return nil, linkMentionsOutput{}, err
		}
		p, ok := byID[id]
		if !ok {
			return nil, linkMentionsOutput{}, fmt.Errorf("note %q not found", id)
		}
		exp, ok := in.ExpectedHashes[id]
		if !ok || strings.TrimSpace(exp) == "" {
			return nil, linkMentionsOutput{}, fmt.Errorf("missing expected_hash for %q", id)
		}
		if _, _, err := s.checkHash(id, exp); err != nil {
			return nil, linkMentionsOutput{}, fmt.Errorf("%s: %w", id, err)
		}
		subset = append(subset, p)
	}

	mentions := core.FindUnlinkedMentionsIn(allPages, subset, target, s.readConfinedText, nil)
	updated := make([]linkedNoteResult, 0, len(mentions))
	for _, m := range mentions {
		linkTarget := target.Title
		if resolved, ok := core.ResolveNote(allPages, target.Title, m.ID); !ok || resolved.ID != target.ID {
			linkTarget = strings.TrimSuffix(target.ID, ".md")
		}
		newText, added := core.LinkMentions(m.Content, target.Title, linkTarget)
		if added == 0 {
			continue
		}
		newHash, err := s.writeConfinedText(m.ID, newText)
		if err != nil {
			return nil, linkMentionsOutput{}, err
		}
		updated = append(updated, linkedNoteResult{
			ID:          m.ID,
			LinksAdded:  added,
			ContentHash: newHash,
		})
	}
	return nil, linkMentionsOutput{
		TargetID: target.ID,
		Updated:  updated,
	}, nil
}
