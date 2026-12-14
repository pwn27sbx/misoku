package mcpserver_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/mcpserver"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 40, B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func startSession(t *testing.T, opts mcpserver.Options) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv, err := mcpserver.New(opts)
	if err != nil {
		t.Fatalf("mcpserver.New: %v", err)
	}
	t1, t2 := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callToolJSON(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, dst any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("CallTool(%s) transport error: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("CallTool(%s) returned error: %+v", name, res.Content)
	}
	if dst != nil {
		raw := firstText(t, res)
		if err := json.Unmarshal([]byte(raw), dst); err != nil {
			t.Fatalf("unmarshal %s result %q: %v", name, raw, err)
		}
	}
	return res
}

func firstText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	t.Fatalf("no TextContent in result: %+v", res.Content)
	return ""
}

func writeVaultFile(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupSampleVault(t *testing.T) (*core.Store, string) {
	t.Helper()
	dir := t.TempDir()
	writeVaultFile(t, dir, "Alpha.md", []byte("---\ntitle: Alpha Note\ntags: [go, mcp]\nstatus: active\n---\n# Alpha\nSee [[Beta]] and [[Missing Note]].\nAlso mentions Gamma.\n"))
	writeVaultFile(t, dir, "Beta.md", []byte("# Beta\nLinks to [[Gamma]] and #project/core.\n"))
	writeVaultFile(t, dir, "Gamma.md", []byte("# Gamma\nLeaf note.\n"))
	writeVaultFile(t, dir, "Ideas/Plan.md", []byte("# Plan\nLinks back to [[Alpha]].\n"))
	writeVaultFile(t, dir, "Archive/Plan.md", []byte("# Plan\nArchived plan.\n"))
	writeVaultFile(t, dir, "CRLF.md", []byte("line one\r\nline two\r\n"))

	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store, dir
}

func TestReadToolsAndResources(t *testing.T) {
	store, dir := setupSampleVault(t)
	tilePNG := makeTestPNG(t, 16, 16)
	cs := startSession(t, mcpserver.Options{
		Store:    store,
		Version:  "test",
		ReadOnly: true,
		Render: func(noteID string, cols int) ([][]byte, mcpserver.RenderMeta, error) {
			tiles := [][]byte{tilePNG, tilePNG, tilePNG}
			return tiles, mcpserver.RenderMeta{TilesTotal: len(tiles)}, nil
		},
	})

	// Check tools list in read-only mode.
	t.Run("list_tools_readonly", func(t *testing.T) {
		listed, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, tool := range listed.Tools {
			names[tool.Name] = true
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("tool %s missing ReadOnlyHint", tool.Name)
			}
		}
		for _, want := range []string{
			"misoku_list_notes",
			"misoku_search",
			"misoku_read_note",
			"misoku_backlinks",
			"misoku_graph_neighbors",
			"misoku_tags",
			"misoku_unlinked_mentions",
			"misoku_resolve_link",
			"misoku_render_note",
		} {
			if !names[want] {
				t.Errorf("missing read tool %s", want)
			}
		}
		if len(listed.Tools) != 9 {
			t.Errorf("got %d tools in read-only mode, want 9", len(listed.Tools))
		}
	})

	t.Run("misoku_list_notes", func(t *testing.T) {
		var out struct {
			Entries []struct {
				ID       string `json:"id"`
				Title    string `json:"title"`
				ParentID string `json:"parent_id"`
				IsFolder bool   `json:"is_folder"`
			} `json:"entries"`
			Total     int  `json:"total"`
			Truncated bool `json:"truncated"`
		}
		callToolJSON(t, cs, "misoku_list_notes", map[string]any{"folder": "Ideas"}, &out)
		if out.Total != 1 || len(out.Entries) != 1 || out.Entries[0].ID != "Ideas/Plan.md" {
			t.Fatalf("folder filter got %+v", out)
		}

		callToolJSON(t, cs, "misoku_list_notes", map[string]any{"tag": "go"}, &out)
		if out.Total != 1 || out.Entries[0].ID != "Alpha.md" {
			t.Fatalf("tag filter got %+v", out)
		}

		callToolJSON(t, cs, "misoku_list_notes", map[string]any{"include_folders": true, "limit": 2}, &out)
		if !out.Truncated || len(out.Entries) != 2 || out.Total < 7 {
			t.Fatalf("limit/include_folders got %+v", out)
		}
	})

	t.Run("misoku_search", func(t *testing.T) {
		// Write an oversized (>2MB) file that must be skipped by search.
		big := bytes.Repeat([]byte("needle "), 350000) // ~2.45 MB
		writeVaultFile(t, dir, "Huge.md", big)

		var out struct {
			Matches []struct {
				ID    string `json:"id"`
				Title string `json:"title"`
				Line  int    `json:"line"`
				Text  string `json:"text"`
			} `json:"matches"`
			Truncated bool `json:"truncated"`
		}
		callToolJSON(t, cs, "misoku_search", map[string]any{"query": "alpha"}, &out)
		if len(out.Matches) < 2 {
			t.Fatalf("expected title + content matches, got %+v", out.Matches)
		}
		if out.Matches[0].ID != "Alpha.md" || out.Matches[0].Line != 0 {
			t.Fatalf("expected title match first, got %+v", out.Matches[0])
		}

		callToolJSON(t, cs, "misoku_search", map[string]any{"query": "needle"}, &out)
		if len(out.Matches) != 0 {
			t.Fatalf("expected >2MB file to be skipped, got %+v", out.Matches)
		}
	})

	t.Run("misoku_read_note", func(t *testing.T) {
		var out struct {
			ID              string          `json:"id"`
			Title           string          `json:"title"`
			Content         string          `json:"content"`
			Frontmatter     map[string]any  `json:"frontmatter"`
			Tags            []string        `json:"tags"`
			OutLinks        []string        `json:"out_links"`
			UnresolvedLinks []string        `json:"unresolved_links"`
			Backlinks       []core.Backlink `json:"backlinks"`
			ContentHash     string          `json:"content_hash"`
		}
		callToolJSON(t, cs, "misoku_read_note", map[string]any{"note": "[[Alpha]]"}, &out)
		if out.ID != "Alpha.md" || out.Title != "Alpha" {
			t.Fatalf("unexpected identity: %+v", out)
		}
		if out.Frontmatter["status"] != "active" {
			t.Fatalf("frontmatter status = %v", out.Frontmatter["status"])
		}
		if len(out.OutLinks) != 1 || out.OutLinks[0] != "Beta.md" {
			t.Fatalf("out_links = %v", out.OutLinks)
		}
		if len(out.UnresolvedLinks) != 1 || out.UnresolvedLinks[0] != "Missing Note" {
			t.Fatalf("unresolved_links = %v", out.UnresolvedLinks)
		}
		if len(out.Backlinks) != 1 || out.Backlinks[0].ID != "Ideas/Plan.md" {
			t.Fatalf("backlinks = %+v", out.Backlinks)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "Alpha.md"))
		sum := sha256.Sum256(raw)
		if out.ContentHash != hex.EncodeToString(sum[:]) {
			t.Fatalf("content_hash = %q, want %q", out.ContentHash, hex.EncodeToString(sum[:]))
		}

		// CRLF note: content is LF-normalised, content_hash is raw disk bytes.
		var crlfOut struct {
			Content     string `json:"content"`
			ContentHash string `json:"content_hash"`
		}
		callToolJSON(t, cs, "misoku_read_note", map[string]any{"note": "CRLF.md"}, &crlfOut)
		if crlfOut.Content != "line one\nline two\n" {
			t.Fatalf("CRLF content not normalised: %q", crlfOut.Content)
		}
		rawCRLF, _ := os.ReadFile(filepath.Join(dir, "CRLF.md"))
		sumCRLF := sha256.Sum256(rawCRLF)
		if crlfOut.ContentHash != hex.EncodeToString(sumCRLF[:]) {
			t.Fatalf("CRLF hash mismatch")
		}
	})

	t.Run("misoku_backlinks", func(t *testing.T) {
		var out struct {
			ID        string          `json:"id"`
			Backlinks []core.Backlink `json:"backlinks"`
		}
		callToolJSON(t, cs, "misoku_backlinks", map[string]any{"note": "Beta"}, &out)
		if out.ID != "Beta.md" || len(out.Backlinks) != 1 || out.Backlinks[0].ID != "Alpha.md" {
			t.Fatalf("backlinks got %+v", out)
		}
	})

	t.Run("misoku_graph_neighbors", func(t *testing.T) {
		var out struct {
			Nodes []struct {
				ID       string `json:"id"`
				Distance int    `json:"distance"`
			} `json:"nodes"`
			Edges []struct {
				From string `json:"from"`
				To   string `json:"to"`
			} `json:"edges"`
		}
		callToolJSON(t, cs, "misoku_graph_neighbors", map[string]any{"note": "Beta", "depth": 1}, &out)
		// Beta connects to Alpha (incoming) and Gamma (outgoing).
		if len(out.Nodes) != 3 || len(out.Edges) != 2 {
			t.Fatalf("graph depth 1 got %+v", out)
		}
	})

	t.Run("misoku_tags", func(t *testing.T) {
		var allOut struct {
			Tags []struct {
				Tag   string `json:"tag"`
				Count int    `json:"count"`
			} `json:"tags"`
		}
		callToolJSON(t, cs, "misoku_tags", map[string]any{}, &allOut)
		if len(allOut.Tags) < 3 {
			t.Fatalf("tags got %+v", allOut.Tags)
		}

		var oneOut struct {
			Tag   string   `json:"tag"`
			Notes []string `json:"notes"`
		}
		callToolJSON(t, cs, "misoku_tags", map[string]any{"tag": "project"}, &oneOut)
		if len(oneOut.Notes) != 1 || oneOut.Notes[0] != "Beta.md" {
			t.Fatalf("tag filter got %+v", oneOut)
		}
	})

	t.Run("misoku_unlinked_mentions", func(t *testing.T) {
		var out struct {
			ID       string `json:"id"`
			Mentions []struct {
				ID    string `json:"id"`
				Line  int    `json:"line"`
				Text  string `json:"text"`
				Count int    `json:"count"`
			} `json:"mentions"`
		}
		callToolJSON(t, cs, "misoku_unlinked_mentions", map[string]any{"note": "Gamma"}, &out)
		if len(out.Mentions) != 1 || out.Mentions[0].ID != "Alpha.md" {
			t.Fatalf("unlinked mentions got %+v", out)
		}
	})

	t.Run("misoku_resolve_link_and_ambiguity", func(t *testing.T) {
		// Ambiguous title in read_note must return an error listing candidates.
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "misoku_read_note",
			Arguments: map[string]any{"note": "Plan"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Fatalf("expected error for ambiguous title Plan")
		}
		msg := firstText(t, res)
		if !strings.Contains(msg, "Archive/Plan.md") || !strings.Contains(msg, "Ideas/Plan.md") {
			t.Fatalf("ambiguous error missing candidates: %s", msg)
		}

		var out struct {
			Resolved   bool     `json:"resolved"`
			ID         string   `json:"id"`
			Candidates []string `json:"candidates"`
		}
		callToolJSON(t, cs, "misoku_resolve_link", map[string]any{"target": "Plan"}, &out)
		if out.Resolved || len(out.Candidates) != 2 {
			t.Fatalf("expected ambiguous candidates, got %+v", out)
		}
		callToolJSON(t, cs, "misoku_resolve_link", map[string]any{"target": "Plan", "from_id": "Ideas/Other.md"}, &out)
		if !out.Resolved || out.ID != "Ideas/Plan.md" {
			t.Fatalf("expected Ideas/Plan.md with from_id, got %+v", out)
		}
	})

	t.Run("misoku_render_note", func(t *testing.T) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "misoku_render_note",
			Arguments: map[string]any{"note": "Alpha", "cols": 80, "max_tiles": 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("render error: %+v", res.Content)
		}
		imgCount := 0
		var meta mcpserver.RenderMeta
		for _, c := range res.Content {
			switch v := c.(type) {
			case *mcp.ImageContent:
				cfg, err := png.DecodeConfig(bytes.NewReader(v.Data))
				if err != nil {
					t.Fatalf("invalid PNG: %v", err)
				}
				if cfg.Width != 16 || cfg.Height != 16 {
					t.Fatalf("unexpected PNG dims %dx%d", cfg.Width, cfg.Height)
				}
				imgCount++
			case *mcp.TextContent:
				if err := json.Unmarshal([]byte(v.Text), &meta); err != nil {
					t.Fatalf("unmarshal render meta: %v", err)
				}
			}
		}
		if imgCount != 2 {
			t.Fatalf("got %d images, want 2", imgCount)
		}
		if meta.TilesTotal != 3 || meta.TilesReturned != 2 || !meta.Truncated {
			t.Fatalf("meta = %+v", meta)
		}
	})

	t.Run("resources", func(t *testing.T) {
		r, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{
			URI: "misoku://note/Ideas/Plan.md",
		})
		if err != nil {
			t.Fatalf("ReadResource note: %v", err)
		}
		if len(r.Contents) != 1 || !strings.Contains(r.Contents[0].Text, "[[Alpha]]") {
			t.Fatalf("unexpected resource content: %+v", r.Contents)
		}

		if _, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{
			URI: "misoku://note/DoesNotExist.md",
		}); err == nil {
			t.Fatalf("expected ResourceNotFoundError for missing note")
		}

		idx, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{
			URI: "misoku://notes",
		})
		if err != nil {
			t.Fatalf("ReadResource notes: %v", err)
		}
		var payload struct {
			Notes []struct {
				ID string `json:"id"`
			} `json:"notes"`
			Truncated bool `json:"truncated"`
		}
		if err := json.Unmarshal([]byte(idx.Contents[0].Text), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Notes) < 6 {
			t.Fatalf("expected >=6 notes in index, got %d", len(payload.Notes))
		}
	})
}

func TestReadContainment(t *testing.T) {
	store, dir := setupSampleVault(t)
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(outsideFile, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	hasSymlinks := true
	if err := os.Symlink(outsideFile, filepath.Join(dir, "leak.md")); err != nil {
		if runtime.GOOS == "windows" {
			hasSymlinks = false
		} else {
			t.Fatal(err)
		}
	}
	if hasSymlinks {
		if err := os.Symlink(outside, filepath.Join(dir, "leakdir")); err != nil {
			t.Fatal(err)
		}
	}

	cs := startSession(t, mcpserver.Options{Store: store, Version: "test", ReadOnly: true})

	for _, bad := range []string{"../secret.md", "/etc/passwd", ".git/config"} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "misoku_read_note",
			Arguments: map[string]any{"note": bad},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Fatalf("misoku_read_note(%q) should fail containment", bad)
		}
	}

	if hasSymlinks {
		for _, bad := range []string{"leak.md", "leakdir/secret.md"} {
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
				Name:      "misoku_read_note",
				Arguments: map[string]any{"note": bad},
			})
			if err != nil {
				t.Fatal(err)
			}
			if !res.IsError {
				t.Fatalf("misoku_read_note(%q) should refuse symlink outside vault", bad)
			}
		}

		// Symlinked note outside vault must not appear in list_notes.
		var out struct {
			Entries []struct {
				ID string `json:"id"`
			} `json:"entries"`
		}
		callToolJSON(t, cs, "misoku_list_notes", map[string]any{}, &out)
		for _, e := range out.Entries {
			if strings.Contains(e.ID, "leak") {
				t.Fatalf("symlinked outside note leaked into list_notes: %s", e.ID)
			}
		}
	}
}
