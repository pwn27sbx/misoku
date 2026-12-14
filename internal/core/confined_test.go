package core_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/core"
)

func TestConfinedPathValid(t *testing.T) {
	root := t.TempDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "Ideas")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(sub, "hello.md")
	if err := os.WriteFile(note, []byte("# Hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		id   string
		want string
	}{
		{"root", "", realRoot},
		{"existing note", "Ideas/hello.md", filepath.Join(realRoot, "Ideas", "hello.md")},
		{"new note in existing dir", "Ideas/new.md", filepath.Join(realRoot, "Ideas", "new.md")},
		{"new note in new nested dir", "A/B/C/new.md", filepath.Join(realRoot, "A", "B", "C", "new.md")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := core.ConfinedPath(root, tc.id)
			if err != nil {
				t.Fatalf("ConfinedPath(%q) unexpected error: %v", tc.id, err)
			}
			if got != tc.want {
				t.Fatalf("ConfinedPath(%q) = %q, want %q", tc.id, got, tc.want)
			}
		})
	}
}

func TestConfinedPathRejectsTraversalAndGit(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	bad := []string{
		"..",
		"../escape.md",
		"sub/../../escape.md",
		"sub/../ok.md",
		"/etc/passwd",
		`\etc\passwd`,
		"C:/Windows/win.ini",
		".git",
		".git/config",
		".GIT/config",
		"sub/.git/HEAD",
	}
	for _, id := range bad {
		t.Run(id, func(t *testing.T) {
			if got, err := core.ConfinedPath(root, id); err == nil {
				t.Fatalf("ConfinedPath(%q) = %q, want error", id, got)
			}
		})
	}
}

func TestConfinedPathRejectsSymlinkEscapes(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	noteLink := filepath.Join(root, "escape-note.md")
	if err := os.Symlink(outsideFile, noteLink); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("OS refused symlink creation: %v", err)
		}
		t.Fatal(err)
	}

	dirLink := filepath.Join(root, "escape-dir")
	if err := os.Symlink(outside, dirLink); err != nil {
		t.Fatal(err)
	}

	danglingLink := filepath.Join(root, "dangling.md")
	if err := os.Symlink(filepath.Join(outside, "nonexistent.md"), danglingLink); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitCfg := filepath.Join(root, ".git", "config")
	if err := os.WriteFile(gitCfg, []byte("[core]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitLink := filepath.Join(root, "git-alias.md")
	if err := os.Symlink(gitCfg, gitLink); err != nil {
		t.Fatal(err)
	}

	// An internal symlink staying inside the vault should resolve inside root.
	insideFile := filepath.Join(root, "real.md")
	if err := os.WriteFile(insideFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	insideLink := filepath.Join(root, "alias.md")
	if err := os.Symlink(insideFile, insideLink); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{
		"escape-note.md",
		"escape-dir",
		"escape-dir/secret.md",
		"escape-dir/new.md",
		"dangling.md",
		"git-alias.md",
	} {
		t.Run("reject_"+id, func(t *testing.T) {
			if got, err := core.ConfinedPath(root, id); err == nil {
				t.Fatalf("ConfinedPath(%q) = %q, want error", id, got)
			}
		})
	}

	got, err := core.ConfinedPath(root, "alias.md")
	if err != nil {
		t.Fatalf("internal symlink failed: %v", err)
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	if !strings.HasPrefix(got, realRoot) {
		t.Fatalf("resolved %q not under %q", got, realRoot)
	}
}
