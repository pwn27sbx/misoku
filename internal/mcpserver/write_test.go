package mcpserver_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/mcpserver"
)

func readNoteHash(t *testing.T, cs *mcp.ClientSession, note string) (string, string) {
	t.Helper()
	var out struct {
		Content     string `json:"content"`
		ContentHash string `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_read_note", map[string]any{"note": note}, &out)
	return out.Content, out.ContentHash
}

func callToolExpectError(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("CallTool(%s) transport error: %v", name, err)
	}
	if !res.IsError {
		t.Fatalf("CallTool(%s) expected error, got success: %+v", name, res.Content)
	}
	return firstText(t, res)
}

func TestWriteToolsAnnotations(t *testing.T) {
	store, _ := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		byName[tool.Name] = tool
	}
	if len(listed.Tools) != 20 {
		t.Fatalf("got %d tools in read/write mode, want 20", len(listed.Tools))
	}
	for _, destructive := range []string{
		"misoku_write_note",
		"misoku_rename_note",
		"misoku_move_note",
		"misoku_delete_note",
	} {
		tool := byName[destructive]
		if tool == nil {
			t.Fatalf("missing tool %s", destructive)
		}
		if tool.Annotations == nil || tool.Annotations.DestructiveHint == nil || !*tool.Annotations.DestructiveHint {
			t.Errorf("tool %s missing DestructiveHint=true", destructive)
		}
	}
}

func TestCreateNoteAndFolder(t *testing.T) {
	store, dir := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	// Empty note returns sha256 of zero bytes.
	var emptyOut struct {
		ID          string `json:"id"`
		ContentHash string `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_create_note", map[string]any{"path": "Empty"}, &emptyOut)
	emptySum := sha256.Sum256(nil)
	if emptyOut.ID != "Empty.md" || emptyOut.ContentHash != hex.EncodeToString(emptySum[:]) {
		t.Fatalf("empty create got %+v", emptyOut)
	}

	// Create with frontmatter and content in nested folder.
	var created struct {
		ID          string `json:"id"`
		ContentHash string `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_create_note", map[string]any{
		"path":    "Projects/New Idea",
		"content": "# New Idea\nBody.\n",
		"frontmatter": map[string]any{
			"status": "draft",
			"tags":   []string{"mcp", "go"},
		},
	}, &created)
	if created.ID != "Projects/New Idea.md" {
		t.Fatalf("created ID = %q", created.ID)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "Projects", "New Idea.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "tags: [mcp, go]") || !strings.Contains(string(raw), "status: draft") {
		t.Fatalf("unexpected created content:\n%s", string(raw))
	}

	// Creating on existing note must be refused.
	callToolExpectError(t, cs, "misoku_create_note", map[string]any{"path": "Projects/New Idea"})

	// Create folder and refuse duplicate.
	var folderOut struct {
		ID string `json:"id"`
	}
	callToolJSON(t, cs, "misoku_create_folder", map[string]any{"path": "Scratch/Sub"}, &folderOut)
	if folderOut.ID != "Scratch/Sub" {
		t.Fatalf("folder ID = %q", folderOut.ID)
	}
	callToolExpectError(t, cs, "misoku_create_folder", map[string]any{"path": "Scratch/Sub"})
}

func TestWriteEditAndConflictHash(t *testing.T) {
	store, dir := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	_, hash := readNoteHash(t, cs, "Gamma.md")

	// Stale hash refused and file unchanged.
	msg := callToolExpectError(t, cs, "misoku_write_note", map[string]any{
		"note":          "Gamma.md",
		"content":       "overwritten",
		"expected_hash": "0000000000000000000000000000000000000000000000000000000000000000",
	})
	if !strings.Contains(msg, "conflict") || !strings.Contains(msg, hash) {
		t.Fatalf("expected conflict with current hash %s, got: %s", hash, msg)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "Gamma.md"))
	if string(raw) != "# Gamma\nLeaf note.\n" {
		t.Fatalf("file changed after conflict: %q", string(raw))
	}

	// Valid write succeeds and returns new hash.
	var writeOut struct {
		ID          string `json:"id"`
		ContentHash string `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_write_note", map[string]any{
		"note":          "Gamma.md",
		"content":       "# Gamma\nfoo bar foo\n",
		"expected_hash": hash,
	}, &writeOut)

	// edit_note fails when old_text matches multiple times without replace_all.
	callToolExpectError(t, cs, "misoku_edit_note", map[string]any{
		"note":          "Gamma.md",
		"old_text":      "foo",
		"new_text":      "baz",
		"expected_hash": writeOut.ContentHash,
	})

	// edit_note with replace_all succeeds.
	var editOut struct {
		Replacements int    `json:"replacements"`
		ContentHash  string `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_edit_note", map[string]any{
		"note":          "Gamma.md",
		"old_text":      "foo",
		"new_text":      "baz",
		"replace_all":   true,
		"expected_hash": writeOut.ContentHash,
	}, &editOut)
	if editOut.Replacements != 2 {
		t.Fatalf("replacements = %d, want 2", editOut.Replacements)
	}

	// CRLF note keeps CRLF after edit_note.
	_, crlfHash := readNoteHash(t, cs, "CRLF.md")
	callToolJSON(t, cs, "misoku_edit_note", map[string]any{
		"note":          "CRLF.md",
		"old_text":      "line one\nline two",
		"new_text":      "line 1\nline 2",
		"expected_hash": crlfHash,
	}, &editOut)
	rawCRLF, _ := os.ReadFile(filepath.Join(dir, "CRLF.md"))
	if string(rawCRLF) != "line 1\r\nline 2\r\n" {
		t.Fatalf("CRLF not preserved: %q", string(rawCRLF))
	}
}

func TestAppendNoteUnderHeading(t *testing.T) {
	store, dir := setupSampleVault(t)
	writeVaultFile(t, dir, "Headings.md", []byte("# Top\n\n## Tasks\n- one\n\n```md\n## Tasks\n```\n\n## Notes\nhello\n"))
	writeVaultFile(t, dir, "DupHeadings.md", []byte("# Top\n\n## Same\na\n\n## Same\nb\n"))

	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	_, h1 := readNoteHash(t, cs, "Headings.md")
	var out struct {
		ContentHash string `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_append_note", map[string]any{
		"note":          "Headings.md",
		"text":          "- two",
		"under_heading": "Tasks",
		"expected_hash": h1,
	}, &out)

	got, _ := os.ReadFile(filepath.Join(dir, "Headings.md"))
	idxTwo := strings.Index(string(got), "- two")
	idxNotes := strings.Index(string(got), "## Notes")
	if idxTwo < 0 || idxNotes < 0 || idxTwo > idxNotes {
		t.Fatalf("text not inserted before ## Notes:\n%s", string(got))
	}

	// Duplicate heading must be refused.
	_, hDup := readNoteHash(t, cs, "DupHeadings.md")
	callToolExpectError(t, cs, "misoku_append_note", map[string]any{
		"note":          "DupHeadings.md",
		"text":          "x",
		"under_heading": "Same",
		"expected_hash": hDup,
	})

	// Missing heading must be refused.
	callToolExpectError(t, cs, "misoku_append_note", map[string]any{
		"note":          "Headings.md",
		"text":          "x",
		"under_heading": "Missing",
		"expected_hash": out.ContentHash,
	})
}

func TestSetFrontmatter(t *testing.T) {
	store, _ := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	_, hash := readNoteHash(t, cs, "Alpha.md")
	var out struct {
		ContentHash string `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_set_frontmatter", map[string]any{
		"note": "Alpha.md",
		"fields": map[string]any{
			"status": nil,
			"owner":  "pwnsxb",
			"tags":   []string{"go", "mcp", "v2"},
		},
		"expected_hash": hash,
	}, &out)

	var readOut struct {
		Frontmatter map[string]any `json:"frontmatter"`
		Tags        []string       `json:"tags"`
	}
	callToolJSON(t, cs, "misoku_read_note", map[string]any{"note": "Alpha.md"}, &readOut)
	if _, exists := readOut.Frontmatter["status"]; exists {
		t.Fatalf("status was not removed: %+v", readOut.Frontmatter)
	}
	if readOut.Frontmatter["owner"] != "pwnsxb" {
		t.Fatalf("owner = %v", readOut.Frontmatter["owner"])
	}
	tagsList, ok := readOut.Frontmatter["tags"].([]any)
	if !ok || len(tagsList) != 3 {
		t.Fatalf("tags not parsed as list: %#v", readOut.Frontmatter["tags"])
	}
}

func TestRenameAndMoveRelink(t *testing.T) {
	store, dir := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	_, betaHash := readNoteHash(t, cs, "Beta.md")
	var renOut struct {
		OldID       string   `json:"old_id"`
		ID          string   `json:"id"`
		Relinked    []string `json:"relinked"`
		Skipped     []string `json:"skipped"`
		ContentHash string   `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_rename_note", map[string]any{
		"note":          "Beta.md",
		"new_title":     "Beta Renamed",
		"expected_hash": betaHash,
	}, &renOut)
	if renOut.ID != "Beta Renamed.md" {
		t.Fatalf("renamed ID = %q", renOut.ID)
	}
	if len(renOut.Relinked) != 1 || renOut.Relinked[0] != "Alpha.md" {
		t.Fatalf("relinked = %v, want [Alpha.md]", renOut.Relinked)
	}
	alphaRaw, _ := os.ReadFile(filepath.Join(dir, "Alpha.md"))
	if !strings.Contains(string(alphaRaw), "[[Beta Renamed]]") {
		t.Fatalf("Alpha.md not relinked:\n%s", string(alphaRaw))
	}

	// Move Beta Renamed into Ideas folder.
	var movOut struct {
		ID          string   `json:"id"`
		Relinked    []string `json:"relinked"`
		ContentHash string   `json:"content_hash"`
	}
	callToolJSON(t, cs, "misoku_move_note", map[string]any{
		"note":          "Beta Renamed.md",
		"dest_folder":   "Ideas",
		"expected_hash": renOut.ContentHash,
	}, &movOut)
	if movOut.ID != "Ideas/Beta Renamed.md" {
		t.Fatalf("moved ID = %q", movOut.ID)
	}
}

func TestDeleteNoteTrashAndRefusal(t *testing.T) {
	// 1. Without trash, delete must refuse and leave file intact.
	store1, dir1 := setupSampleVault(t)
	csNoTrash := startSession(t, mcpserver.Options{
		Store:    store1,
		Version:  "test",
		HasTrash: func() bool { return false },
	})
	_, betaHash1 := readNoteHash(t, csNoTrash, "Beta.md")
	callToolExpectError(t, csNoTrash, "misoku_delete_note", map[string]any{
		"note":          "Beta.md",
		"expected_hash": betaHash1,
	})
	if _, err := os.Stat(filepath.Join(dir1, "Beta.md")); err != nil {
		t.Fatalf("Beta.md should still exist when trash unavailable: %v", err)
	}

	// 2. With trash (redirected to temp HOME/XDG_DATA_HOME so real home is untouched).
	if !core.HasTrash() {
		t.Skip("OS has no trash support")
	}
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_DATA_HOME", filepath.Join(fakeHome, ".local", "share"))

	store2, dir2 := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store2, Version: "test"})
	_, betaHash2 := readNoteHash(t, cs, "Beta.md")
	var delOut struct {
		ID              string          `json:"id"`
		Trashed         bool            `json:"trashed"`
		BrokenBacklinks []core.Backlink `json:"broken_backlinks"`
	}
	callToolJSON(t, cs, "misoku_delete_note", map[string]any{
		"note":          "Beta.md",
		"expected_hash": betaHash2,
	}, &delOut)
	if !delOut.Trashed || len(delOut.BrokenBacklinks) != 1 || delOut.BrokenBacklinks[0].ID != "Alpha.md" {
		t.Fatalf("delete output = %+v", delOut)
	}
	if _, err := os.Stat(filepath.Join(dir2, "Beta.md")); !os.IsNotExist(err) {
		t.Fatalf("Beta.md should be moved out of vault")
	}
}

func TestAttachFile(t *testing.T) {
	store, dir := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	pngBytes := makeTestPNG(t, 8, 8)
	b64 := base64.StdEncoding.EncodeToString(pngBytes)

	// Refuse path traversal and dotfiles.
	for _, bad := range []string{"../evil.png", "sub/evil.png", ".env", ".."} {
		callToolExpectError(t, cs, "misoku_attach_file", map[string]any{
			"note":           "Alpha.md",
			"filename":       bad,
			"content_base64": b64,
		})
	}

	var out struct {
		NoteID       string `json:"note_id"`
		Path         string `json:"path"`
		MarkdownLink string `json:"markdown_link"`
	}
	callToolJSON(t, cs, "misoku_attach_file", map[string]any{
		"note":           "Alpha.md",
		"filename":       "diagram.png",
		"content_base64": b64,
	}, &out)
	if out.Path != "assets/diagram.png" || out.MarkdownLink != "![diagram](assets/diagram.png)" {
		t.Fatalf("attach output = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "assets", "diagram.png")); err != nil {
		t.Fatalf("attached file missing: %v", err)
	}
}

func TestLinkMentions(t *testing.T) {
	store, dir := setupSampleVault(t)
	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	_, alphaHash := readNoteHash(t, cs, "Alpha.md")

	// Missing hash refused before writing anything.
	callToolExpectError(t, cs, "misoku_link_mentions", map[string]any{
		"note":            "Gamma.md",
		"in_notes":        []string{"Alpha.md"},
		"expected_hashes": map[string]string{},
	})

	// Stale hash refused.
	callToolExpectError(t, cs, "misoku_link_mentions", map[string]any{
		"note":            "Gamma.md",
		"in_notes":        []string{"Alpha.md"},
		"expected_hashes": map[string]string{"Alpha.md": "stale"},
	})

	var out struct {
		TargetID string `json:"target_id"`
		Updated  []struct {
			ID          string `json:"id"`
			LinksAdded  int    `json:"links_added"`
			ContentHash string `json:"content_hash"`
		} `json:"updated"`
	}
	callToolJSON(t, cs, "misoku_link_mentions", map[string]any{
		"note":            "Gamma.md",
		"in_notes":        []string{"Alpha.md"},
		"expected_hashes": map[string]string{"Alpha.md": alphaHash},
	}, &out)
	if len(out.Updated) != 1 || out.Updated[0].ID != "Alpha.md" || out.Updated[0].LinksAdded != 1 {
		t.Fatalf("link_mentions output = %+v", out)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "Alpha.md"))
	if !strings.Contains(string(raw), "[[Gamma]]") {
		t.Fatalf("Alpha.md not linked:\n%s", string(raw))
	}
}

func TestWriteContainment(t *testing.T) {
	store, dir := setupSampleVault(t)
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "target.md")
	if err := os.WriteFile(outsideFile, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("original"))
	outsideHash := hex.EncodeToString(sum[:])

	cs := startSession(t, mcpserver.Options{Store: store, Version: "test"})

	for _, bad := range []string{"../escape", "/etc/passwd", ".git/config"} {
		callToolExpectError(t, cs, "misoku_create_note", map[string]any{"path": bad})
		callToolExpectError(t, cs, "misoku_write_note", map[string]any{
			"note":          bad,
			"content":       "pwned",
			"expected_hash": outsideHash,
		})
	}

	if err := os.Symlink(outsideFile, filepath.Join(dir, "sym.md")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("OS refused symlink: %v", err)
		}
		t.Fatal(err)
	}
	callToolExpectError(t, cs, "misoku_write_note", map[string]any{
		"note":          "sym.md",
		"content":       "pwned",
		"expected_hash": outsideHash,
	})
	raw, _ := os.ReadFile(outsideFile)
	if string(raw) != "original" {
		t.Fatalf("outside symlink target was modified: %q", string(raw))
	}
}
