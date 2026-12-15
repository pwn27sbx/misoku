package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/core"
)

type activityTracker struct {
	mu      sync.Mutex
	path    string
	client  string
	actions []core.AgentAction
	started bool
}

func newActivityTracker(dir, vaultRoot string) *activityTracker {
	if dir == "" {
		d, err := core.AgentActivityDir()
		if err != nil {
			return nil
		}
		dir = d
	}
	return &activityTracker{
		path:   core.AgentActivityFile(dir, vaultRoot, os.Getpid()),
		client: "unknown",
	}
}

func (a *activityTracker) start(ctx context.Context) {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.started {
		a.mu.Unlock()
		return
	}
	a.started = true
	a.mu.Unlock()

	a.flushLocked()
	if ctx == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				a.close()
				return
			case <-ticker.C:
				a.flushLocked()
			}
		}
	}()
}

func (a *activityTracker) close() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = os.Remove(a.path) // best-effort cleanup on clean exit
}

func (a *activityTracker) updateClient(req mcp.Request) {
	if a == nil || req == nil {
		return
	}
	ss, ok := req.GetSession().(*mcp.ServerSession)
	if !ok || ss == nil {
		return
	}
	init := ss.InitializeParams()
	if init == nil || init.ClientInfo == nil {
		return
	}
	name := strings.TrimSpace(init.ClientInfo.Name)
	if name == "" {
		return
	}
	a.mu.Lock()
	a.client = name
	a.mu.Unlock()
}

func (a *activityTracker) record(req mcp.Request, op, noteID string) {
	if a == nil || op == "" || noteID == "" {
		return
	}
	a.updateClient(req)
	a.mu.Lock()
	a.actions = append([]core.AgentAction{{
		Time:   time.Now().UTC(),
		Op:     op,
		NoteID: noteID,
	}}, a.actions...)
	if len(a.actions) > 5 {
		a.actions = a.actions[:5]
	}
	rec := core.AgentRecord{
		Client:    a.client,
		Heartbeat: time.Now().UTC(),
		Actions:   append([]core.AgentAction(nil), a.actions...),
	}
	a.mu.Unlock()
	_ = core.WriteAgentActivity(a.path, rec) // best-effort activity heartbeat
}

func (a *activityTracker) flushLocked() {
	a.mu.Lock()
	rec := core.AgentRecord{
		Client:    a.client,
		Heartbeat: time.Now().UTC(),
		Actions:   append([]core.AgentAction(nil), a.actions...),
	}
	a.mu.Unlock()
	_ = core.WriteAgentActivity(a.path, rec) // best-effort activity heartbeat
}

var writeToolOps = map[string]string{
	"misoku_write_note":      "write",
	"misoku_edit_note":       "write",
	"misoku_append_note":     "write",
	"misoku_set_frontmatter": "write",
	"misoku_create_note":     "create",
	"misoku_rename_note":     "rename",
	"misoku_move_note":       "move",
	"misoku_delete_note":     "delete",
}

func (a *activityTracker) middleware(ctx context.Context) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(reqCtx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			a.updateClient(req)
			a.start(ctx)
			res, err := next(reqCtx, method, req)
			if err != nil || method != "tools/call" {
				return res, err
			}
			callReq, ok := req.(*mcp.CallToolRequest)
			if !ok || callReq.Params == nil {
				return res, err
			}
			op, tracked := writeToolOps[callReq.Params.Name]
			if !tracked {
				return res, err
			}
			callRes, ok := res.(*mcp.CallToolResult)
			if !ok || callRes == nil || callRes.IsError {
				return res, err
			}
			if noteID := extractResultNoteID(callRes); noteID != "" {
				a.record(req, op, noteID)
			}
			return res, err
		}
	}
}

func extractResultNoteID(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok || tc.Text == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(tc.Text), &m) != nil {
			continue
		}
		for _, k := range []string{"new_id", "id", "path"} {
			if s, ok := m[k].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}
