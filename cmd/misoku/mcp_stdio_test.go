package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMCPStdioEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping binary build stdio test in -short mode")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	binName := "misoku"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	build := exec.CommandContext(ctx, "go", "build", "-o", binPath, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	home := t.TempDir()
	vault := filepath.Join(home, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vault, "Hello.md"), []byte("# Hello\nFrom stdio.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.CommandContext(ctx, binPath, "mcp", "--dir", vault)
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+home,
		"XDG_CACHE_HOME="+home,
		"MISOKU_WORKSPACE=",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})

	reader := bufio.NewScanner(stdout)
	reader.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	send := func(msg map[string]any) {
		t.Helper()
		b, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stdin.Write(append(b, '\n')); err != nil {
			t.Fatalf("write stdin: %v", err)
		}
	}
	recv := func() map[string]any {
		t.Helper()
		if !reader.Scan() {
			t.Fatalf("stdout closed unexpectedly: %v", reader.Err())
		}
		var resp map[string]any
		if err := json.Unmarshal(reader.Bytes(), &resp); err != nil {
			t.Fatalf("invalid JSON on stdout %q: %v", reader.Text(), err)
		}
		return resp
	}

	// 1. initialize
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "stdio-e2e", "version": "0.1"},
		},
	})
	initResp := recv()
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %+v", initResp["error"])
	}

	// initialized notification
	send(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})

	// 2. tools/list
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
		"params":  map[string]any{},
	})
	listResp := recv()
	if listResp["error"] != nil {
		t.Fatalf("tools/list error: %+v", listResp["error"])
	}
	resultMap, _ := listResp["result"].(map[string]any)
	tools, _ := resultMap["tools"].([]any)
	if len(tools) != 20 {
		t.Fatalf("expected 20 tools, got %d", len(tools))
	}

	// 3. tools/call (misoku_read_note)
	send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "misoku_read_note",
			"arguments": map[string]any{"note": "Hello.md"},
		},
	})
	callResp := recv()
	if callResp["error"] != nil {
		t.Fatalf("tools/call error: %+v", callResp["error"])
	}
	rawCall, _ := json.Marshal(callResp["result"])
	if !strings.Contains(string(rawCall), "From stdio.") {
		t.Fatalf("unexpected tools/call result: %s", string(rawCall))
	}
}
