package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/core"
)

func (s *server) registerReadTools(srv *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_list_notes",
		Description: "List notes (and optionally folders) in the Misoku vault, with optional folder and tag filters.",
		Annotations: readOnly,
	}, s.handleListNotes)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_search",
		Description: "Search note titles and contents for a plain substring.",
		Annotations: readOnly,
	}, s.handleSearch)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_read_note",
		Description: "Read a note's Markdown content, parsed frontmatter, tags, links, backlinks, and raw content_hash.",
		Annotations: readOnly,
	}, s.handleReadNote)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_backlinks",
		Description: "List notes linking to the specified note.",
		Annotations: readOnly,
	}, s.handleBacklinks)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_graph_neighbors",
		Description: "Return the local link graph around a note up to depth 1-3 in both directions.",
		Annotations: readOnly,
	}, s.handleGraphNeighbors)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_tags",
		Description: "List all tags with note counts, or list the notes carrying a specific tag.",
		Annotations: readOnly,
	}, s.handleTags)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_unlinked_mentions",
		Description: "Find notes mentioning a note's title without linking to it.",
		Annotations: readOnly,
	}, s.handleUnlinkedMentions)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_resolve_link",
		Description: "Resolve a wiki link target or title to a vault-relative note ID, or return candidate IDs.",
		Annotations: readOnly,
	}, s.handleResolveLink)

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "misoku_render_note",
		Description: "Render a note as PNG page tiles using Misoku's rich renderer.",
		Annotations: readOnly,
	}, s.handleRenderNote)
}

type listNotesInput struct {
	Folder         string `json:"folder,omitempty" jsonschema:"Folder prefix relative to vault root (empty for root, recursive)"`
	Tag            string `json:"tag,omitempty" jsonschema:"Filter notes by tag (matches nested tags)"`
	Limit          int    `json:"limit,omitempty" jsonschema:"Maximum entries to return (default 200, max 5000)"`
	IncludeFolders bool   `json:"include_folders,omitempty" jsonschema:"Include folder entries in results"`
}

type listNoteEntry struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	ParentID  string         `json:"parent_id,omitempty"`
	IsFolder  bool           `json:"is_folder"`
	UpdatedAt string         `json:"updated_at"`
	Status    string         `json:"status,omitempty"`
	Progress  *core.Progress `json:"progress,omitempty"`
}

type listNotesOutput struct {
	Entries   []listNoteEntry `json:"entries"`
	Total     int             `json:"total"`
	Truncated bool            `json:"truncated"`
}

func (s *server) handleListNotes(_ context.Context, _ *mcp.CallToolRequest, in listNotesInput) (*mcp.CallToolResult, listNotesOutput, error) {
	limit := in.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > maxIndexNotes {
		limit = maxIndexNotes
	}

	folder := strings.Trim(strings.TrimSpace(in.Folder), "/")
	if folder != "" {
		if _, err := core.ConfinedPath(s.store.Root(), folder); err != nil {
			return nil, listNotesOutput{}, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.refreshIndex()
	var tagged map[string]bool
	if strings.TrimSpace(in.Tag) != "" {
		tagged = map[string]bool{}
		for _, id := range s.index.NotesWithTag(in.Tag) {
			tagged[id] = true
		}
	}

	prefix := ""
	if folder != "" {
		prefix = folder + "/"
	}

	entries := make([]listNoteEntry, 0, len(pages))
	for _, p := range pages {
		if p.IsFolder && (!in.IncludeFolders || tagged != nil) {
			continue
		}
		if prefix != "" && !strings.HasPrefix(p.ID, prefix) {
			continue
		}
		if tagged != nil && !tagged[p.ID] {
			continue
		}
		entry := listNoteEntry{
			ID:        p.ID,
			Title:     p.Title,
			ParentID:  p.ParentID,
			IsFolder:  p.IsFolder,
			UpdatedAt: formatTime(p.UpdatedAt),
		}
		if !p.IsFolder {
			if st := s.index.Status(p.ID); st != core.StatusNone {
				entry.Status = string(st)
			}
			if done, total := s.index.Progress(p.ID); total > 0 {
				entry.Progress = &core.Progress{Done: done, Total: total}
			}
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })

	total := len(entries)
	truncated := false
	if len(entries) > limit {
		entries = entries[:limit]
		truncated = true
	}
	return nil, listNotesOutput{
		Entries:   entries,
		Total:     total,
		Truncated: truncated,
	}, nil
}

type searchInput struct {
	Query         string `json:"query" jsonschema:"Plain substring to search for"`
	Limit         int    `json:"limit,omitempty" jsonschema:"Maximum matches to return (default 50, max 500)"`
	CaseSensitive bool   `json:"case_sensitive,omitempty" jsonschema:"Match case sensitively (default false)"`
}

type searchMatch struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Line  int    `json:"line"`
	Text  string `json:"text"`
}

type searchOutput struct {
	Matches   []searchMatch `json:"matches"`
	Truncated bool          `json:"truncated"`
}

func (s *server) handleSearch(_ context.Context, _ *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, searchOutput, error) {
	if in.Query == "" {
		return nil, searchOutput{}, errors.New("query is required")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	s.mu.Lock()
	pages := s.confinedPages()
	s.mu.Unlock()

	notes := make([]core.Page, 0, len(pages))
	for _, p := range pages {
		if !p.IsFolder {
			notes = append(notes, p)
		}
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].ID < notes[j].ID })

	needle := in.Query
	if !in.CaseSensitive {
		needle = strings.ToLower(needle)
	}
	contains := func(haystack string) bool {
		if !in.CaseSensitive {
			haystack = strings.ToLower(haystack)
		}
		return strings.Contains(haystack, needle)
	}

	matches := make([]searchMatch, 0)
	truncated := false

	// Title matches first, in note-id order.
	for _, p := range notes {
		if contains(p.Title) {
			if len(matches) >= limit {
				truncated = true
				break
			}
			matches = append(matches, searchMatch{
				ID:    p.ID,
				Title: p.Title,
				Line:  0,
				Text:  p.Title,
			})
		}
	}

	// Content matches in note-id order and line order within each note.
	if !truncated {
		root := s.store.Root()
		for _, p := range notes {
			abs, err := core.ConfinedPath(root, p.ID)
			if err != nil {
				continue
			}
			info, err := os.Stat(abs)
			if err != nil || info.IsDir() || info.Size() > maxSearchBytes {
				continue
			}
			raw, err := os.ReadFile(abs)
			if err != nil {
				continue
			}
			text := strings.ReplaceAll(string(raw), "\r\n", "\n")
			for i, line := range strings.Split(text, "\n") {
				if contains(line) {
					if len(matches) >= limit {
						truncated = true
						break
					}
					matches = append(matches, searchMatch{
						ID:    p.ID,
						Title: p.Title,
						Line:  i + 1,
						Text:  strings.TrimSpace(line),
					})
				}
			}
			if truncated {
				break
			}
		}
	}

	return nil, searchOutput{
		Matches:   matches,
		Truncated: truncated,
	}, nil
}

type noteRefInput struct {
	Note string `json:"note" jsonschema:"Vault-relative note ID, note title, or [[wiki target]]"`
}

type readNoteOutput struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Content         string          `json:"content"`
	Frontmatter     map[string]any  `json:"frontmatter"`
	Tags            []string        `json:"tags"`
	OutLinks        []string        `json:"out_links"`
	UnresolvedLinks []string        `json:"unresolved_links"`
	Backlinks       []core.Backlink `json:"backlinks"`
	UpdatedAt       string          `json:"updated_at"`
	ContentHash     string          `json:"content_hash"`
	Status          string          `json:"status,omitempty"`
	Progress        *core.Progress  `json:"progress,omitempty"`
}

func (s *server) handleReadNote(_ context.Context, _ *mcp.CallToolRequest, in noteRefInput) (*mcp.CallToolResult, readNoteOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.refreshIndex()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, readNoteOutput{}, err
	}
	raw, err := s.readConfinedRaw(page.ID)
	if err != nil {
		return nil, readNoteOutput{}, err
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	fm := core.ParseFrontMatter(content)
	fmMap := make(map[string]any, len(fm.Fields))
	for _, f := range fm.Fields {
		if f.List != nil {
			fmMap[f.Key] = f.List
		} else {
			fmMap[f.Key] = f.Value
		}
	}

	outLinks := make([]string, 0)
	for _, e := range s.index.Edges() {
		if e.From == page.ID {
			outLinks = append(outLinks, e.To)
		}
	}
	unresolved := make([]string, 0)
	for _, u := range s.index.Unresolved() {
		if u.From == page.ID {
			unresolved = append(unresolved, u.Target)
		}
	}
	backlinks := s.index.Backlinks(page.ID)
	if backlinks == nil {
		backlinks = []core.Backlink{}
	}
	tags := core.Tags(content)
	if tags == nil {
		tags = []string{}
	}

	var statusStr string
	if st := s.index.Status(page.ID); st != core.StatusNone {
		statusStr = string(st)
	}
	var prog *core.Progress
	if done, total := core.CountTasks(content); total > 0 {
		prog = &core.Progress{Done: done, Total: total}
	}

	return nil, readNoteOutput{
		ID:              page.ID,
		Title:           page.Title,
		Content:         content,
		Frontmatter:     fmMap,
		Tags:            tags,
		OutLinks:        outLinks,
		UnresolvedLinks: unresolved,
		Backlinks:       backlinks,
		UpdatedAt:       formatTime(page.UpdatedAt),
		ContentHash:     hashBytes(raw),
		Status:          statusStr,
		Progress:        prog,
	}, nil
}

type backlinksOutput struct {
	ID        string          `json:"id"`
	Backlinks []core.Backlink `json:"backlinks"`
}

func (s *server) handleBacklinks(_ context.Context, _ *mcp.CallToolRequest, in noteRefInput) (*mcp.CallToolResult, backlinksOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.refreshIndex()
	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, backlinksOutput{}, err
	}
	bls := s.index.Backlinks(page.ID)
	if bls == nil {
		bls = []core.Backlink{}
	}
	return nil, backlinksOutput{ID: page.ID, Backlinks: bls}, nil
}

type graphNeighborsInput struct {
	Note  string `json:"note" jsonschema:"Vault-relative note ID, note title, or [[wiki target]]"`
	Depth int    `json:"depth,omitempty" jsonschema:"Traversal depth (1-3, default 1)"`
}

type graphNode struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Distance int    `json:"distance"`
}

type graphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type graphNeighborsOutput struct {
	Nodes []graphNode `json:"nodes"`
	Edges []graphEdge `json:"edges"`
}

func (s *server) handleGraphNeighbors(_ context.Context, _ *mcp.CallToolRequest, in graphNeighborsInput) (*mcp.CallToolResult, graphNeighborsOutput, error) {
	depth := in.Depth
	if depth <= 0 {
		depth = 1
	}
	if depth > 3 {
		depth = 3
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.refreshIndex()
	start, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, graphNeighborsOutput{}, err
	}

	titles := make(map[string]string, len(pages))
	for _, p := range pages {
		if !p.IsFolder {
			titles[p.ID] = p.Title
		}
	}

	adj := map[string][]string{}
	allEdges := s.index.Edges()
	for _, e := range allEdges {
		adj[e.From] = append(adj[e.From], e.To)
		adj[e.To] = append(adj[e.To], e.From)
	}

	dist := map[string]int{start.ID: 0}
	queue := []string{start.ID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if dist[cur] >= depth {
			continue
		}
		for _, nxt := range adj[cur] {
			if _, seen := dist[nxt]; !seen {
				dist[nxt] = dist[cur] + 1
				queue = append(queue, nxt)
			}
		}
	}

	nodes := make([]graphNode, 0, len(dist))
	for id, d := range dist {
		nodes = append(nodes, graphNode{ID: id, Title: titles[id], Distance: d})
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Distance != nodes[j].Distance {
			return nodes[i].Distance < nodes[j].Distance
		}
		return nodes[i].ID < nodes[j].ID
	})

	edges := make([]graphEdge, 0)
	for _, e := range allEdges {
		if _, ok1 := dist[e.From]; ok1 {
			if _, ok2 := dist[e.To]; ok2 {
				edges = append(edges, graphEdge{From: e.From, To: e.To})
			}
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		return edges[i].To < edges[j].To
	})

	return nil, graphNeighborsOutput{Nodes: nodes, Edges: edges}, nil
}

type tagsInput struct {
	Tag string `json:"tag,omitempty" jsonschema:"Optional tag to filter notes by"`
}

type tagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type tagsOutput struct {
	Tags  []tagCount `json:"tags,omitempty"`
	Tag   string     `json:"tag,omitempty"`
	Notes []string   `json:"notes,omitempty"`
}

func (s *server) handleTags(_ context.Context, _ *mcp.CallToolRequest, in tagsInput) (*mcp.CallToolResult, tagsOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.refreshIndex()
	tag := strings.TrimSpace(in.Tag)
	if tag != "" {
		notes := s.index.NotesWithTag(tag)
		if notes == nil {
			notes = []string{}
		}
		return nil, tagsOutput{Tag: strings.ToLower(strings.TrimPrefix(tag, "#")), Notes: notes}, nil
	}

	counts := s.index.Tags()
	list := make([]tagCount, 0, len(counts))
	for k, v := range counts {
		list = append(list, tagCount{Tag: k, Count: v})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Tag < list[j].Tag })
	return nil, tagsOutput{Tags: list}, nil
}

type unlinkedMentionItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Line  int    `json:"line"`
	Text  string `json:"text"`
	Count int    `json:"count"`
}

type unlinkedMentionsOutput struct {
	ID       string                `json:"id"`
	Title    string                `json:"title"`
	Mentions []unlinkedMentionItem `json:"mentions"`
}

func (s *server) handleUnlinkedMentions(_ context.Context, _ *mcp.CallToolRequest, in noteRefInput) (*mcp.CallToolResult, unlinkedMentionsOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pages := s.confinedPages()
	target, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, unlinkedMentionsOutput{}, err
	}

	raw := core.FindUnlinkedMentions(pages, target, s.readConfinedText, nil)
	items := make([]unlinkedMentionItem, len(raw))
	for i, m := range raw {
		items[i] = unlinkedMentionItem{
			ID:    m.ID,
			Title: m.Title,
			Line:  m.Line,
			Text:  m.Text,
			Count: m.Count,
		}
	}
	return nil, unlinkedMentionsOutput{
		ID:       target.ID,
		Title:    target.Title,
		Mentions: items,
	}, nil
}

type resolveLinkInput struct {
	Target string `json:"target" jsonschema:"Wiki link target, note title, or vault-relative path"`
	FromID string `json:"from_id,omitempty" jsonschema:"Optional linking note ID for relative resolution"`
}

type resolveLinkOutput struct {
	Resolved   bool     `json:"resolved"`
	ID         string   `json:"id,omitempty"`
	Candidates []string `json:"candidates,omitempty"`
}

func (s *server) handleResolveLink(_ context.Context, _ *mcp.CallToolRequest, in resolveLinkInput) (*mcp.CallToolResult, resolveLinkOutput, error) {
	if strings.TrimSpace(in.Target) == "" {
		return nil, resolveLinkOutput{}, errors.New("target is required")
	}

	s.mu.Lock()
	pages := s.confinedPages()
	s.mu.Unlock()

	page, cands, err := s.resolveNote(pages, in.Target, in.FromID)
	if err != nil {
		if errors.Is(err, core.ErrOutsideVault) {
			return nil, resolveLinkOutput{}, err
		}
		return nil, resolveLinkOutput{Resolved: false, Candidates: cands}, nil
	}
	return nil, resolveLinkOutput{Resolved: true, ID: page.ID}, nil
}

type renderNoteInput struct {
	Note     string `json:"note" jsonschema:"Vault-relative note ID, note title, or [[wiki target]]"`
	Cols     int    `json:"cols,omitempty" jsonschema:"Terminal column width for rendering (default 100, range 40-200)"`
	MaxTiles int    `json:"max_tiles,omitempty" jsonschema:"Maximum PNG tiles to return (default 4, max 12)"`
}

func (s *server) handleRenderNote(_ context.Context, _ *mcp.CallToolRequest, in renderNoteInput) (*mcp.CallToolResult, any, error) {
	if s.render == nil {
		return nil, nil, errors.New("rendering is not configured")
	}
	cols := in.Cols
	if cols <= 0 {
		cols = defaultCols
	}
	if cols < minCols {
		cols = minCols
	}
	if cols > maxCols {
		cols = maxCols
	}
	maxTiles := in.MaxTiles
	if maxTiles <= 0 {
		maxTiles = defaultMaxTiles
	}
	if maxTiles > limitMaxTiles {
		maxTiles = limitMaxTiles
	}

	s.mu.Lock()
	pages := s.confinedPages()
	s.mu.Unlock()

	page, _, err := s.resolveNote(pages, in.Note, "")
	if err != nil {
		return nil, nil, err
	}

	tiles, meta, err := s.render(page.ID, cols)
	if err != nil {
		return nil, nil, fmt.Errorf("render %s: %w", page.ID, err)
	}
	total := len(tiles)
	if meta.TilesTotal > total {
		total = meta.TilesTotal
	}
	returned := total
	truncated := meta.Truncated
	if len(tiles) > maxTiles {
		tiles = tiles[:maxTiles]
		returned = maxTiles
		truncated = true
	} else {
		returned = len(tiles)
		if total > returned {
			truncated = true
		}
	}

	finalMeta := RenderMeta{
		TilesTotal:    total,
		TilesReturned: returned,
		Truncated:     truncated,
	}
	metaJSON, err := json.Marshal(finalMeta)
	if err != nil {
		return nil, nil, err
	}

	content := make([]mcp.Content, 0, len(tiles)+1)
	for _, tile := range tiles {
		content = append(content, &mcp.ImageContent{
			Data:     tile,
			MIMEType: "image/png",
		})
	}
	content = append(content, &mcp.TextContent{Text: string(metaJSON)})
	return &mcp.CallToolResult{Content: content}, nil, nil
}
