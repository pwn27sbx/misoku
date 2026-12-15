package i18n_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNoStaleReadingViewName scans the i18n catalogs, tutor lesson markdown
// files, and tutor route JSON files to ensure user-facing copy uses "Mixed
// view" / "Vista mixta" instead of "Reading view" / "Vista de lectura".
// The rich view's read-only description is explicitly allow-listed.
func TestNoStaleReadingViewName(t *testing.T) {
	re := regexp.MustCompile(`(?i)reading view|vista de lectura`)
	allow := []*regexp.Regexp{
		regexp.MustCompile(`(?i)it is a reading view`),
		regexp.MustCompile(`(?i)es una vista de lectura`),
	}
	isAllowed := func(line string) bool {
		for _, a := range allow {
			if a.MatchString(line) {
				return true
			}
		}
		return false
	}

	roots := []struct {
		dir string
		ext string
	}{
		{".", ".go"},
		{filepath.Join("..", "tutor", "lessons"), ".md"},
		{filepath.Join("..", "tutor", "routes"), ".json"},
	}

	for _, root := range roots {
		err := filepath.WalkDir(root.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || filepath.Ext(path) != root.ext {
				return nil
			}
			if strings.HasSuffix(path, "_test.go") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(raw), "\n") {
				if !re.MatchString(line) {
					continue
				}
				if isAllowed(line) {
					continue
				}
				t.Errorf("%s:%d: stale reading-view name: %s", path, i+1, strings.TrimSpace(line))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root.dir, err)
		}
	}
}
