package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/config"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/i18n"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func newChooserVault(t *testing.T) (*core.Store, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Note.md"), []byte("---\nstatus: active\n---\n# Note\n\n- [x] One\n- [ ] Two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := core.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"theme":"onedark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return store, cfgPath
}

func TestViewChooserFirstLaunchAndOwnerDecisions(t *testing.T) {
	store, cfgPath := newChooserVault(t)
	h := newHarnessSize(t, 120, 38, store,
		app.WithConfigPath(cfgPath),
		app.WithChooseView(true),
		app.WithLearnOffer(true),
	)

	v := ansi.Strip(h.m.View())
	for _, want := range []string{
		"Choose your default view",
		"Mixed view",
		"Recommended",
		"Split view",
		"Markdown editor",
		"Rich view",
		"View chooser",
		"Space p / Space r / Space V",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("chooser missing %q:\n%s", want, v)
		}
	}
	// Owner decision (2): rich view description must NOT say "interactive".
	if strings.Contains(strings.ToLower(v), "interactive") {
		t.Fatalf("rich view description must not say 'interactive':\n%s", v)
	}

	// Pressing Enter confirms pre-selected Mixed view, writes config, and opens learn offer next.
	h.key(tea.KeyEnter)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultView != "mixed" {
		t.Fatalf("DefaultView after Enter = %q, want mixed", cfg.DefaultView)
	}
	// Chooser closed and tutorial offer is now shown because WithLearnOffer(true) was waiting.
	after := ansi.Strip(h.m.View())
	if strings.Contains(after, "Choose your default view") {
		t.Fatalf("chooser should close after Enter:\n%s", after)
	}
}

func TestViewChooserEscSavesSplitAndKeys1To4(t *testing.T) {
	t.Run("Esc keeps and saves split", func(t *testing.T) {
		store, cfgPath := newChooserVault(t)
		h := newHarnessSize(t, 120, 38, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
		h.key(tea.KeyEsc)
		cfg, err := config.Load(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DefaultView != "split" {
			t.Fatalf("DefaultView after Esc = %q, want split", cfg.DefaultView)
		}
	})

	t.Run("digit 3 picks editor", func(t *testing.T) {
		store, cfgPath := newChooserVault(t)
		h := newHarnessSize(t, 120, 38, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
		h.keys("3")
		cfg, err := config.Load(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DefaultView != "editor" {
			t.Fatalf("DefaultView after '3' = %q, want editor", cfg.DefaultView)
		}
	})

	t.Run("arrows and enter pick split", func(t *testing.T) {
		store, cfgPath := newChooserVault(t)
		h := newHarnessSize(t, 120, 38, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
		h.key(tea.KeyRight)
		h.key(tea.KeyEnter)
		cfg, err := config.Load(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DefaultView != "split" {
			t.Fatalf("DefaultView after Right+Enter = %q, want split", cfg.DefaultView)
		}
	})
}

func TestViewChooserMouseClickDoesNotLeak(t *testing.T) {
	store, cfgPath := newChooserVault(t)
	h := newHarnessSize(t, 120, 38, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))

	// Locate "Markdown editor" card on screen and click it.
	lines := strings.Split(ansi.Strip(h.m.View()), "\n")
	clickX, clickY := -1, -1
	for y, line := range lines {
		if idx := strings.Index(line, "Markdown editor"); idx >= 0 {
			clickX, clickY = idx+2, y
			break
		}
	}
	if clickY < 0 {
		t.Fatalf("could not find Markdown editor card in chooser")
	}
	h.click(clickX, clickY)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DefaultView != "editor" {
		t.Fatalf("clicking Markdown editor card saved %q, want editor", cfg.DefaultView)
	}
}

func TestViewChooserSmallTerminalDefersAndNarrowLayout(t *testing.T) {
	store, cfgPath := newChooserVault(t)
	// Below MinTermWidth (60): chooser defers and blind Esc must not save split.
	h := newHarnessSize(t, 45, 20, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
	h.key(tea.KeyEsc)
	cfg, _ := config.Load(cfgPath)
	if cfg.DefaultView != "" {
		t.Fatalf("blind Esc on too-small terminal wrote DefaultView=%q", cfg.DefaultView)
	}

	// Resizing to narrow valid terminal (74x38, < 90 cols) reveals 1-column chooser.
	h.send(tea.WindowSizeMsg{Width: 74, Height: 38})
	v := ansi.Strip(h.m.View())
	if !strings.Contains(v, "Choose your default view") {
		t.Fatalf("chooser did not appear after resize to 74x38:\n%s", v)
	}
	// Owner decision (1): narrow miniatures keep one source line per row.
	if strings.Contains(v, "1 # Release Notes   2 ") {
		t.Fatalf("narrow editor miniature merged multiple source lines onto one row:\n%s", v)
	}
}

func TestViewChooserPaletteReopensAndESAndTransparent(t *testing.T) {
	store, cfgPath := newChooserVault(t)
	h := newHarnessSize(t, 120, 38, store,
		app.WithConfigPath(cfgPath),
		app.WithUI(config.UI{Transparent: true}),
	)
	h.keys("?")
	typeQuery(h, "Choose default view")
	h.key(tea.KeyEnter)
	if !strings.Contains(ansi.Strip(h.m.View()), "Choose your default view") {
		t.Fatalf("palette entry did not reopen chooser:\n%s", ansi.Strip(h.m.View()))
	}

	// Verify Spanish localization too.
	prev := i18n.Current()
	i18n.Set(i18n.ES)
	defer i18n.Set(prev)
	esView := ansi.Strip(h.m.View())
	if !strings.Contains(esView, "Elige tu vista por defecto") || !strings.Contains(esView, "Recomendada") {
		t.Fatalf("ES chooser missing localized copy:\n%s", esView)
	}
}
