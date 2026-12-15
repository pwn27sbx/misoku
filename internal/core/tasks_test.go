package core_test

import (
	"testing"
	"time"

	"github.com/pwn27sbx/misoku/internal/core"
)

func TestCountTasks(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantDone  int
		wantTotal int
	}{
		{
			name:      "empty note",
			content:   "# Just prose\n\nNo tasks here.\n",
			wantDone:  0,
			wantTotal: 0,
		},
		{
			name:      "plain bullets and uppercase X",
			content:   "- [ ] first\n* [x] second\n+ [X] third\n  - [x] nested done\n    * [ ] nested open\n",
			wantDone:  3,
			wantTotal: 5,
		},
		{
			name:      "cancelled tasks are not counted",
			content:   "- [-] cancelled one\n* [-] cancelled two\n",
			wantDone:  0,
			wantTotal: 0,
		},
		{
			name:      "mixed cancelled and active tasks",
			content:   "- [x] done\n- [-] cancelled\n- [ ] open\n",
			wantDone:  1,
			wantTotal: 2,
		},
		{
			name:      "ordered and blockquote checkboxes ignored",
			content:   "1. [ ] ordered\n> - [x] quoted\n- [x] real\n",
			wantDone:  1,
			wantTotal: 1,
		},
		{
			name:      "fenced code blocks ignored",
			content:   "- [x] before\n```md\n- [ ] in backticks\n- [x] also in backticks\n```\n~~~\n- [ ] in tildes\n~~~\n- [ ] after\n",
			wantDone:  1,
			wantTotal: 2,
		},
		{
			name:      "front matter ignored",
			content:   "---\ntitle: Demo\nstatus: active\nnotes:\n  - [ ] not a task\n---\n- [x] real task\n- [ ] second task\n",
			wantDone:  1,
			wantTotal: 2,
		},
		{
			name:      "CRLF line endings",
			content:   "---\r\nstatus: active\r\n---\r\n- [x] one\r\n- [ ] two\r\n- [X] three\r\n",
			wantDone:  2,
			wantTotal: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			done, total := core.CountTasks(tt.content)
			if done != tt.wantDone || total != tt.wantTotal {
				t.Fatalf("CountTasks() = (%d, %d), want (%d, %d)", done, total, tt.wantDone, tt.wantTotal)
			}
		})
	}
}

func TestLinkIndexProgress(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	files := map[string]string{
		"a.md": "---\nstatus: active\n---\n- [x] one\n- [ ] two\n",
		"b.md": "# Quiet note\nNo tasks.\n",
	}
	pages := []core.Page{
		{ID: "a.md", Title: "a", UpdatedAt: now},
		{ID: "b.md", Title: "b", UpdatedAt: now},
	}
	read := func(id string) (string, error) { return files[id], nil }

	idx := core.NewLinkIndex(nil)
	idx.Update(pages, read)

	if d, tot := idx.Progress("a.md"); d != 1 || tot != 2 {
		t.Fatalf("Progress(a.md) = (%d, %d), want (1, 2)", d, tot)
	}
	if d, tot := idx.Progress("b.md"); d != 0 || tot != 0 {
		t.Fatalf("Progress(b.md) = (%d, %d), want (0, 0)", d, tot)
	}
	progs := idx.Progresses()
	if len(progs) != 1 || progs["a.md"] != (core.Progress{Done: 1, Total: 2}) {
		t.Fatalf("Progresses() = %+v, want only a.md=(1,2)", progs)
	}

	// SetContent updates unsaved buffer progress immediately.
	idx.SetContent("a.md", "- [x] one\n- [x] two\n")
	if d, tot := idx.Progress("a.md"); d != 2 || tot != 2 {
		t.Fatalf("after SetContent Progress(a.md) = (%d, %d), want (2, 2)", d, tot)
	}

	// Clone preserves progress and isolates subsequent updates.
	clone := idx.Clone()
	files["a.md"] = "- [ ] one\n- [ ] two\n- [ ] three\n"
	pages[0].UpdatedAt = now.Add(time.Second)
	clone.Update(pages, read)
	if d, tot := clone.Progress("a.md"); d != 0 || tot != 3 {
		t.Fatalf("clone Progress(a.md) = (%d, %d), want (0, 3)", d, tot)
	}
	if d, tot := idx.Progress("a.md"); d != 2 || tot != 2 {
		t.Fatalf("original idx mutated by clone: (%d, %d), want (2, 2)", d, tot)
	}
}
