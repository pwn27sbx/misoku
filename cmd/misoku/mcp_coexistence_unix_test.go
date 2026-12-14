//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/mcpserver"
	"golang.org/x/sys/unix"
)

// TestMCPCoexistenceWithRunningApp verifies S5:
//  1. A clean open buffer reloads in place when MCP edits the note on disk.
//  2. A dirty open buffer keeps the user's text when MCP edits the note on disk,
//     and saving preserves the MCP version as a conflict copy (which appears in
//     misoku_list_notes).
func TestMCPCoexistenceWithRunningApp(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping PTY coexistence test in -short mode")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	home := t.TempDir()
	vault := filepath.Join(home, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(vault, "Note.md")
	if err := os.WriteFile(notePath, []byte("INITIAL_CONTENT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Skip first-run dialog and pin English language so status strings are deterministic.
	cfgPath := configIn(home)
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"learn_offered":true,"ui":{"language":"en"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Start in-memory MCP server against the same vault.
	store, err := core.NewStore(vault)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := mcpserver.New(mcpserver.Options{Store: store, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t1, t2 := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "coexist-test", Version: "0.1"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	// Launch Misoku in its own PTY.
	master, slave := openPTY(t)
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 120}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(),
		mainArgsEnv+"="+vault,
		"MISOKU_WORKSPACE=",
		"TERM=xterm-256color",
		"HOME="+home,
		"XDG_CACHE_HOME="+home,
		"XDG_CONFIG_HOME="+home,
	)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	slave.Close()

	var mu sync.Mutex
	var screen bytes.Buffer
	exited := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		answered := false
		for {
			n, rerr := master.Read(buf)
			if n > 0 {
				mu.Lock()
				screen.Write(buf[:n])
				asked := strings.Contains(screen.String(), "\x1b[6n")
				mu.Unlock()
				if asked && !answered {
					answered = true
					_, _ = master.Write([]byte("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[1;1R"))
				}
			}
			if rerr != nil {
				return
			}
		}
	}()
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = master.Close()
	})

	waitScreen := func(substr string) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			ok := strings.Contains(screen.String(), substr)
			mu.Unlock()
			if ok {
				return
			}
			select {
			case <-exited:
				mu.Lock()
				out := screen.String()
				mu.Unlock()
				t.Fatalf("misoku exited before showing %q:\n%q", substr, out)
			case <-time.After(30 * time.Millisecond):
			}
		}
		mu.Lock()
		out := screen.String()
		mu.Unlock()
		t.Fatalf("timed out waiting for %q on PTY screen (len=%d)", substr, len(out))
	}

	callMCP := func(name string, args map[string]any, dst any) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("CallTool(%s): %v", name, err)
		}
		if res.IsError {
			t.Fatalf("CallTool(%s) error: %+v", name, res.Content)
		}
		if dst != nil {
			tc := res.Content[0].(*mcp.TextContent)
			if err := json.Unmarshal([]byte(tc.Text), dst); err != nil {
				t.Fatalf("unmarshal %s: %v", name, err)
			}
		}
	}

	// Wait for the dashboard to list Note.md, then press '1' to open it.
	waitScreen("Note.md")
	_, _ = master.Write([]byte("1"))
	waitScreen("INITIAL_CONTENT")

	// (1) Clean buffer: MCP writes an update; app reloads in place.
	var read1 struct {
		ContentHash string `json:"content_hash"`
	}
	callMCP("misoku_read_note", map[string]any{"note": "Note.md"}, &read1)

	var write1 struct {
		ContentHash string `json:"content_hash"`
	}
	callMCP("misoku_write_note", map[string]any{
		"note":          "Note.md",
		"content":       "MCP_CLEAN_EDIT\n",
		"expected_hash": read1.ContentHash,
	}, &write1)

	waitScreen("MCP_CLEAN_EDIT")

	// (2) Dirty buffer: enter INSERT mode, type user edit, then return to NORMAL.
	_, _ = master.Write([]byte("i"))
	waitScreen("INSERT")
	_, _ = master.Write([]byte("USER_LOCAL_EDIT "))
	waitScreen("USER_LOCAL_EDIT")
	_, _ = master.Write([]byte("\x1b"))

	// While the buffer is dirty, MCP edits the note on disk.
	callMCP("misoku_write_note", map[string]any{
		"note":          "Note.md",
		"content":       "MCP_CONFLICT_VERSION\n",
		"expected_hash": write1.ContentHash,
	}, nil)

	// Wait for the periodic workspace poll (2s) to detect the disk change and
	// keep the user's unsaved edits.
	waitScreen("changed on disk")

	// Save the dirty buffer in Misoku (Ctrl+S).
	_, _ = master.Write([]byte{0x13})

	// Poll until Note.md on disk contains USER_LOCAL_EDIT and a conflict copy exists.
	deadline := time.Now().Add(15 * time.Second)
	var conflictFile string
	for time.Now().Before(deadline) {
		raw, _ := os.ReadFile(notePath)
		if strings.Contains(string(raw), "USER_LOCAL_EDIT") {
			entries, _ := os.ReadDir(vault)
			for _, e := range entries {
				if e.Name() != "Note.md" && strings.HasSuffix(e.Name(), ".md") {
					conflictFile = e.Name()
					break
				}
			}
			if conflictFile != "" {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if conflictFile == "" {
		entries, _ := os.ReadDir(vault)
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		raw, _ := os.ReadFile(notePath)
		t.Fatalf("expected conflict copy after save; vault files=%v, Note.md=%q", names, string(raw))
	}

	conflictBytes, err := os.ReadFile(filepath.Join(vault, conflictFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conflictBytes), "MCP_CONFLICT_VERSION") {
		t.Fatalf("conflict copy %q does not contain MCP edit: %q", conflictFile, string(conflictBytes))
	}

	// Verify conflict copy appears in misoku_list_notes.
	var listed struct {
		Entries []struct {
			ID string `json:"id"`
		} `json:"entries"`
	}
	callMCP("misoku_list_notes", map[string]any{}, &listed)
	found := false
	for _, e := range listed.Entries {
		if e.ID == conflictFile {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("conflict copy %q not listed in misoku_list_notes: %+v", conflictFile, listed.Entries)
	}
}
