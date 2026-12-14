package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrOutsideVault reports a path that attempts to leave the workspace root or
// enter its .git directory, whether lexically or through a symlink.
var ErrOutsideVault = errors.New("path is outside the vault")

// ConfinedPath resolves id (a slash-separated path relative to root) to an
// absolute path guaranteed to stay inside the real (symlink-resolved) root and
// outside any .git directory. For paths that do not exist yet, it resolves the
// nearest existing ancestor with filepath.EvalSymlinks and rejects dangling
// symlinks.
func ConfinedPath(root, id string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve vault root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve vault root: %w", err)
	}
	if id == "" {
		return realRoot, nil
	}
	if strings.HasPrefix(id, "/") || strings.HasPrefix(id, `\`) || hasDriveLetter(id) || filepath.IsAbs(id) {
		return "", ErrOutsideVault
	}
	slashed := filepath.ToSlash(id)
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." || strings.EqualFold(seg, ".git") {
			return "", ErrOutsideVault
		}
	}
	clean := path.Clean(slashed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", ErrOutsideVault
	}

	abs := filepath.Join(realRoot, filepath.FromSlash(clean))
	if !pathWithinRoot(realRoot, abs) {
		return "", ErrOutsideVault
	}

	resolved, err := filepath.EvalSymlinks(abs)
	if err == nil {
		if !pathWithinRoot(realRoot, resolved) {
			return "", ErrOutsideVault
		}
		return resolved, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", ErrOutsideVault
	}

	// Target does not exist yet (or is a dangling symlink). Walk up to the
	// nearest existing ancestor, rejecting any dangling symlink along the way.
	cur := abs
	var tail []string
	for {
		info, lerr := os.Lstat(cur)
		if lerr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", ErrOutsideVault
			}
			break
		}
		if !errors.Is(lerr, fs.ErrNotExist) {
			return "", ErrOutsideVault
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", ErrOutsideVault
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}

	resolvedParent, err := filepath.EvalSymlinks(cur)
	if err != nil || !pathWithinRoot(realRoot, resolvedParent) {
		return "", ErrOutsideVault
	}
	final := resolvedParent
	for i := len(tail) - 1; i >= 0; i-- {
		final = filepath.Join(final, tail[i])
	}
	if !pathWithinRoot(realRoot, final) {
		return "", ErrOutsideVault
	}
	return final, nil
}

// pathWithinRoot reports whether candidate is equal to or inside realRoot and
// does not contain any .git path segment.
func pathWithinRoot(realRoot, candidate string) bool {
	rel, err := filepath.Rel(realRoot, candidate)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if rel == "." {
		return true
	}
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == ".." || strings.EqualFold(seg, ".git") {
			return false
		}
	}
	return true
}
