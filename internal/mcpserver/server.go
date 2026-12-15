// Package mcpserver exposes a Misoku vault over the Model Context Protocol.
package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/core"
)

const (
	maxIndexNotes   = 5000
	maxSearchBytes  = 2 * 1024 * 1024
	maxCandidates   = 10
	defaultCols     = 100
	minCols         = 40
	maxCols         = 200
	defaultMaxTiles = 4
	limitMaxTiles   = 12
)

// RenderMeta describes the tiles produced when rendering a note.
type RenderMeta struct {
	TilesTotal    int  `json:"tiles_total"`
	TilesReturned int  `json:"tiles_returned"`
	Truncated     bool `json:"truncated"`
}

// RenderFunc renders a note to PNG tile bytes at the requested column width.
type RenderFunc func(noteID string, cols int) (tiles [][]byte, meta RenderMeta, err error)

// Options configures a Misoku MCP server.
type Options struct {
	Store    *core.Store
	Version  string
	ReadOnly bool
	Render   RenderFunc
	// HasTrash reports whether the OS Trash is available; defaults to core.HasTrash.
	HasTrash func() bool
	// NoActivity disables writing the per-process agent activity heartbeat file.
	NoActivity bool
	// ActivityDir overrides the cache directory where activity JSON files are
	// written (defaults to core.AgentActivityDir). Never inside the vault.
	ActivityDir string
	// ActivityCtx cancels the periodic 10 s heartbeat and removes the activity
	// file on clean shutdown.
	ActivityCtx context.Context
}

type server struct {
	store    *core.Store
	index    *core.LinkIndex
	render   RenderFunc
	hasTrash func() bool
	readOnly bool
	mu       sync.Mutex
}

// New constructs an MCP server wired to opts.Store. When opts.ReadOnly is true,
// only read tools and resources are registered.
func New(opts Options) (*mcp.Server, error) {
	if opts.Store == nil {
		return nil, errors.New("mcpserver: store is required")
	}
	ver := opts.Version
	if ver == "" {
		ver = "dev"
	}
	hasTrash := opts.HasTrash
	if hasTrash == nil {
		hasTrash = core.HasTrash
	}
	s := &server{
		store:    opts.Store,
		index:    core.NewLinkIndex(nil),
		render:   opts.Render,
		hasTrash: hasTrash,
		readOnly: opts.ReadOnly,
	}
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "misoku",
		Version: ver,
	}, nil)

	s.registerReadTools(srv)
	if !opts.ReadOnly {
		s.registerWriteTools(srv)
	}
	s.registerResources(srv)
	if !opts.NoActivity {
		if tracker := newActivityTracker(opts.ActivityDir, opts.Store.Root()); tracker != nil {
			srv.AddReceivingMiddleware(tracker.middleware(opts.ActivityCtx))
		}
	}
	return srv, nil
}

// registerWriteTools is implemented in write_tools.go when write tools are added.
// Keeping a hook here lets read-only and full servers share the same constructor.

func (s *server) confinedPages() []core.Page {
	raw := s.store.List()
	out := make([]core.Page, 0, len(raw))
	root := s.store.Root()
	for _, p := range raw {
		if _, err := core.ConfinedPath(root, p.ID); err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (s *server) readConfinedRaw(id string) ([]byte, error) {
	abs, err := core.ConfinedPath(s.store.Root(), id)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, core.ErrPageNotFound
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%q is a folder, not a note", id)
	}
	return os.ReadFile(abs)
}

func (s *server) readConfinedText(id string) (string, error) {
	raw, err := s.readConfinedRaw(id)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n"), nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// refreshIndex updates the cached LinkIndex for any notes whose mtime changed.
// Caller must hold s.mu.
func (s *server) refreshIndex() []core.Page {
	pages := s.confinedPages()
	s.index.Update(pages, s.readConfinedText)
	return pages
}

func unwrapTarget(target string) string {
	t := strings.TrimSpace(target)
	if strings.HasPrefix(t, "![[") && strings.HasSuffix(t, "]]") {
		wl := core.ParseWikiLink(t[3 : len(t)-2])
		return wl.Target
	}
	if strings.HasPrefix(t, "[[") && strings.HasSuffix(t, "]]") {
		wl := core.ParseWikiLink(t[2 : len(t)-2])
		return wl.Target
	}
	return t
}

func looksLikeUnsafePath(target string) bool {
	if strings.HasPrefix(target, "/") || strings.HasPrefix(target, `\`) {
		return true
	}
	if len(target) >= 2 && target[1] == ':' && (target[0]|0x20 >= 'a' && target[0]|0x20 <= 'z') {
		return true
	}
	for _, seg := range strings.Split(strings.ReplaceAll(target, `\`, "/"), "/") {
		if seg == ".." || strings.EqualFold(seg, ".git") {
			return true
		}
	}
	return false
}

func normalizeKey(s string) string {
	t := strings.ToLower(strings.Trim(strings.ReplaceAll(strings.TrimSpace(s), `\`, "/"), "/"))
	return strings.TrimSuffix(t, ".md")
}

// resolveNote resolves a vault-relative ID, title, or [[wiki target]] to a
// single confined note. Ambiguous or missing targets return candidate IDs (at
// most maxCandidates) alongside a descriptive error.
func (s *server) resolveNote(pages []core.Page, target, fromID string) (core.Page, []string, error) {
	clean := unwrapTarget(target)
	if clean == "" {
		return core.Page{}, nil, errors.New("note target is empty")
	}
	if looksLikeUnsafePath(clean) {
		return core.Page{}, nil, core.ErrOutsideVault
	}
	// If the caller named a path on disk that escapes via symlink, reject it
	// explicitly rather than falling back to title matching.
	if _, err := core.ConfinedPath(s.store.Root(), clean); errors.Is(err, core.ErrOutsideVault) {
		return core.Page{}, nil, core.ErrOutsideVault
	}
	if !strings.HasSuffix(strings.ToLower(clean), ".md") {
		if _, err := core.ConfinedPath(s.store.Root(), clean+".md"); errors.Is(err, core.ErrOutsideVault) {
			return core.Page{}, nil, core.ErrOutsideVault
		}
	}

	key := normalizeKey(clean)
	fromDir := ""
	if fromID != "" {
		d := path.Dir(fromID)
		if d != "." && d != "/" {
			fromDir = strings.ToLower(d)
		}
	}

	var exactID []core.Page
	var relMatch []core.Page
	var suffixMatch []core.Page
	var fuzzy []string

	for _, p := range pages {
		if p.IsFolder {
			continue
		}
		nk := normalizeKey(p.ID)
		switch {
		case nk == key:
			exactID = append(exactID, p)
		case fromDir != "" && path.Join(fromDir, key) == nk:
			relMatch = append(relMatch, p)
		case strings.HasSuffix(nk, "/"+key):
			suffixMatch = append(suffixMatch, p)
		default:
			if strings.Contains(nk, key) || strings.Contains(strings.ToLower(p.Title), key) {
				fuzzy = append(fuzzy, p.ID)
			}
		}
	}

	if len(exactID) == 1 {
		return exactID[0], nil, nil
	}
	if len(relMatch) == 1 {
		return relMatch[0], nil, nil
	}
	if len(suffixMatch) == 1 {
		return suffixMatch[0], nil, nil
	}
	if len(suffixMatch) > 1 {
		// If fromID disambiguates to a single note in the same folder, honor it.
		if fromID != "" {
			var sameFolder []core.Page
			for _, p := range suffixMatch {
				pDir := path.Dir(p.ID)
				if pDir == "." {
					pDir = ""
				}
				if strings.EqualFold(pDir, fromDir) {
					sameFolder = append(sameFolder, p)
				}
			}
			if len(sameFolder) == 1 {
				return sameFolder[0], nil, nil
			}
		}
		cands := pageIDs(suffixMatch)
		return core.Page{}, cands, fmt.Errorf("ambiguous note %q; candidates: %s", target, strings.Join(cands, ", "))
	}

	if p, ok := core.ResolveNote(pages, clean, fromID); ok {
		if _, err := core.ConfinedPath(s.store.Root(), p.ID); err == nil {
			return p, nil, nil
		}
	}

	sort.Strings(fuzzy)
	if len(fuzzy) > maxCandidates {
		fuzzy = fuzzy[:maxCandidates]
	}
	if len(fuzzy) > 0 {
		return core.Page{}, fuzzy, fmt.Errorf("note %q not found; candidates: %s", target, strings.Join(fuzzy, ", "))
	}
	return core.Page{}, nil, fmt.Errorf("note %q not found", target)
}

func pageIDs(pages []core.Page) []string {
	ids := make([]string, len(pages))
	for i, p := range pages {
		ids[i] = p.ID
	}
	sort.Strings(ids)
	if len(ids) > maxCandidates {
		ids = ids[:maxCandidates]
	}
	return ids
}

type noteIndexEntry struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updated_at"`
}

type noteIndexPayload struct {
	Notes     []noteIndexEntry `json:"notes"`
	Total     int              `json:"total"`
	Truncated bool             `json:"truncated"`
}

func (s *server) registerResources(srv *mcp.Server) {
	srv.AddResource(&mcp.Resource{
		Name:        "notes",
		Description: "Index of notes in the Misoku vault (id, title, updated_at), capped at 5000 entries.",
		URI:         "misoku://notes",
		MIMEType:    "application/json",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		s.mu.Lock()
		pages := s.confinedPages()
		s.mu.Unlock()

		var notes []noteIndexEntry
		for _, p := range pages {
			if p.IsFolder {
				continue
			}
			notes = append(notes, noteIndexEntry{
				ID:        p.ID,
				Title:     p.Title,
				UpdatedAt: formatTime(p.UpdatedAt),
			})
		}
		sort.Slice(notes, func(i, j int) bool { return notes[i].ID < notes[j].ID })
		total := len(notes)
		truncated := false
		if len(notes) > maxIndexNotes {
			notes = notes[:maxIndexNotes]
			truncated = true
		}
		data, err := json.Marshal(noteIndexPayload{
			Notes:     notes,
			Total:     total,
			Truncated: truncated,
		})
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      req.Params.URI,
				MIMEType: "application/json",
				Text:     string(data),
			}},
		}, nil
	})

	srv.AddResourceTemplate(&mcp.ResourceTemplate{
		Name:        "note",
		Description: "Markdown content of a single Misoku note by vault-relative ID.",
		URITemplate: "misoku://note/{+id}",
		MIMEType:    "text/markdown",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		const prefix = "misoku://note/"
		if !strings.HasPrefix(req.Params.URI, prefix) {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		rawID := strings.TrimPrefix(req.Params.URI, prefix)
		id, err := url.PathUnescape(rawID)
		if err != nil || id == "" {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		content, err := s.readConfinedText(id)
		if err != nil {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      req.Params.URI,
				MIMEType: "text/markdown",
				Text:     content,
			}},
		}, nil
	})
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func boolPtr(b bool) *bool { return &b }
