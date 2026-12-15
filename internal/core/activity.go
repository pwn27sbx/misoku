package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// AgentAction records one mutating MCP operation on a note.
type AgentAction struct {
	Time   time.Time `json:"time"`
	Op     string    `json:"op"`
	NoteID string    `json:"note_id"`
}

// AgentRecord is the small JSON heartbeat and recent-actions file written
// atomically by each running MCP process outside the vault.
type AgentRecord struct {
	Client    string        `json:"client"`
	Heartbeat time.Time     `json:"heartbeat"`
	Actions   []AgentAction `json:"actions"`
}

// AgentSummary aggregates all currently connected MCP agents for one vault.
type AgentSummary struct {
	Connected   int
	Clients     []string
	Actions     []AgentAction
	ActiveNotes map[string]bool // notes edited within the last 10 seconds
}

const (
	agentConnectedTTL = 30 * time.Second
	agentActiveEdit   = 10 * time.Second
	agentStaleDelete  = time.Hour
	maxAgentActions   = 5
)

// AgentActivityDir returns the per-user cache directory for MCP agent activity
// files: os.UserCacheDir()/misoku/agents. Never inside the vault.
func AgentActivityDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "misoku", "agents"), nil
}

// VaultActivityPrefix returns the first 16 hex chars of sha256(clean(vaultRoot)).
func VaultActivityPrefix(vaultRoot string) string {
	clean := filepath.Clean(vaultRoot)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])[:16]
}

// AgentActivityFile returns the activity JSON file path for one MCP process.
func AgentActivityFile(dir, vaultRoot string, pid int) string {
	return filepath.Join(dir, fmt.Sprintf("%s-%d.json", VaultActivityPrefix(vaultRoot), pid))
}

// WriteAgentActivity writes rec atomically to path, creating parent dirs if needed.
func WriteAgentActivity(path string, rec AgentRecord) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if len(rec.Actions) > maxAgentActions {
		rec.Actions = rec.Actions[:maxAgentActions]
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, data)
}

// ReadAgentActivity scans dir for activity files belonging to vaultRoot. Files
// older than 1 hour are removed; malformed files are ignored; agents with a
// heartbeat under 30 s old are reported as connected.
func ReadAgentActivity(dir, vaultRoot string, now time.Time) AgentSummary {
	if dir == "" || vaultRoot == "" {
		return AgentSummary{}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return AgentSummary{}
	}
	prefix := VaultActivityPrefix(vaultRoot) + "-"
	var sum AgentSummary
	seenClient := map[string]bool{}
	var allActions []AgentAction

	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > agentStaleDelete {
			_ = os.Remove(full) // best-effort cleanup of stale activity file
			continue
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		var rec AgentRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue // malformed file is ignored
		}
		if !rec.Heartbeat.IsZero() && now.Sub(rec.Heartbeat) > agentStaleDelete {
			_ = os.Remove(full) // best-effort cleanup of stale activity file
			continue
		}
		if rec.Heartbeat.IsZero() || now.Sub(rec.Heartbeat) > agentConnectedTTL {
			continue
		}
		sum.Connected++
		client := strings.TrimSpace(rec.Client)
		if client == "" {
			client = "unknown"
		}
		if !seenClient[client] {
			seenClient[client] = true
			sum.Clients = append(sum.Clients, client)
		}
		for _, a := range rec.Actions {
			if a.NoteID == "" {
				continue
			}
			allActions = append(allActions, a)
			if !a.Time.IsZero() && now.Sub(a.Time) <= agentActiveEdit {
				if sum.ActiveNotes == nil {
					sum.ActiveNotes = map[string]bool{}
				}
				sum.ActiveNotes[a.NoteID] = true
			}
		}
	}

	sort.SliceStable(sum.Clients, func(i, j int) bool { return sum.Clients[i] < sum.Clients[j] })
	sort.SliceStable(allActions, func(i, j int) bool { return allActions[i].Time.After(allActions[j].Time) })
	if len(allActions) > maxAgentActions {
		allActions = allActions[:maxAgentActions]
	}
	sum.Actions = allActions
	return sum
}
