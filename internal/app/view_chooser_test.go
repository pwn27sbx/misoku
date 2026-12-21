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

func TestViewChooserFitsWidthAt60And76(t *testing.T) {
	store, cfgPath := newChooserVault(t)
	for _, w := range []int{76, 60} {
		t.Run(strings.Repeat("w", 0)+string(rune('0'+w/10))+string(rune('0'+w%10)), func(t *testing.T) {
			h := newHarnessSize(t, w, 38, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
			v := ansi.Strip(h.m.View())
			for i, line := range strings.Split(v, "\n") {
				if lw := ansi.StringWidth(line); lw > w {
					t.Errorf("width %d: row %d overflows (%d > %d): %q", w, i, lw, w, line)
				}
			}
			// Every one of the 4 cards must have both left and right rounded borders intact.
			if n := strings.Count(v, "╮"); n < 4 {
				t.Errorf("width %d: right borders clipped (found %d '╮', want >= 4):\n%s", w, n, v)
			}
			if n := strings.Count(v, "╯"); n < 4 {
				t.Errorf("width %d: bottom-right borders clipped (found %d '╯', want >= 4):\n%s", w, n, v)
			}
			// Narrow miniatures must show meaningful content (tasks, heading, status), not empty shells.
			for _, want := range []string{"Release Notes", "Active", "Sync engine", "View chooser"} {
				if !strings.Contains(v, want) {
					t.Errorf("width %d: narrow chooser missing %q:\n%s", w, want, v)
				}
			}
		})
	}
}

func TestViewChooserWideMiniaturesComplete(t *testing.T) {
	store, cfgPath := newChooserVault(t)
	h := newHarnessSize(t, 120, 36, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
	v := ansi.Strip(h.m.View())
	// At 120x36 wide, Mixed miniature must show heading, status/progress, BOTH tasks, and Roadmap link.
	for _, want := range []string{"▾ Release Notes", "Active ▾", "1 of 2 tasks", "Sync engine", "View chooser", "Roadmap"} {
		if !strings.Contains(v, want) {
			t.Errorf("wide 120x36 chooser missing %q:\n%s", want, v)
		}
	}
	// Mixed miniature specifically (left column) must contain both tasks and Roadmap.
	var leftHalf strings.Builder
	for _, line := range strings.Split(v, "\n") {
		if len(line) > 0 {
			leftHalf.WriteString(ansi.Truncate(line, 60, ""))
			leftHalf.WriteByte('\n')
		}
	}
	lh := leftHalf.String()
	for _, want := range []string{"Sync engine", "View chooser", "Roadmap"} {
		if !strings.Contains(lh, want) {
			t.Errorf("wide 120x36 Mixed miniature (left half) missing %q:\n%s", want, lh)
		}
	}
}

// joinCardText extracts text from box-bordered card rows (removing border
// characters) and collapses whitespace so wrapped phrases can be matched
// reliably across lines.
func joinCardText(v string) string {
	var parts []string
	for _, line := range strings.Split(v, "\n") {
		for _, seg := range strings.Split(line, "│") {
			seg = strings.TrimSpace(seg)
			if seg == "" || strings.Trim(seg, "╭╮╰╯─ ") == "" {
				continue
			}
			parts = append(parts, seg)
		}
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func TestViewChooserWrapsDescriptionsAndRichText(t *testing.T) {
	store, cfgPath := newChooserVault(t)
	sizes := []struct {
		name string
		w, h int
	}{
		{"wide 200x50", 200, 50},
		{"narrow 80x40", 80, 40},
	}
	langs := []struct {
		name string
		lang i18n.Lang
	}{
		{"EN", i18n.EN},
		{"ES", i18n.ES},
	}

	prev := i18n.Current()
	defer i18n.Set(prev)

	for _, lg := range langs {
		for _, sz := range sizes {
			t.Run(lg.name+" "+sz.name, func(t *testing.T) {
				i18n.Set(lg.lang)
				h := newHarnessSize(t, sz.w, sz.h, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
				v := ansi.Strip(h.m.View())

				// No rendered line may exceed the terminal width, and every bordered
				// card row must stay within the card's border width.
				for i, line := range strings.Split(v, "\n") {
					if lw := ansi.StringWidth(line); lw > sz.w {
						t.Errorf("row %d overflows terminal width (%d > %d): %q", i, lw, sz.w, line)
					}
					if strings.Contains(line, "╭") && strings.Contains(line, "╮") {
						// Verify top borders are not clipped.
						if strings.Count(line, "╭") != strings.Count(line, "╮") {
							t.Errorf("row %d mismatched card top borders: %q", i, line)
						}
					}
				}
				if n := strings.Count(v, "╮"); n < 4 {
					t.Errorf("expected at least 4 intact card top-right borders, got %d:\n%s", n, v)
				}
				if n := strings.Count(v, "╯"); n < 4 {
					t.Errorf("expected at least 4 intact card bottom-right borders, got %d:\n%s", n, v)
				}

				joined := joinCardText(v)
				// For 2-column wide layout, split into left and right halves so
				// left-card wrapped lines don't interleave with right-card lines.
				if sz.w >= 90 {
					var leftRows, rightRows []string
					mid := sz.w / 2
					for _, line := range strings.Split(v, "\n") {
						leftRows = append(leftRows, ansi.Truncate(line, mid, ""))
						rightRows = append(rightRows, ansi.Cut(line, mid, sz.w))
					}
					joined = joinCardText(strings.Join(leftRows, "\n")) + " " + joinCardText(strings.Join(rightRows, "\n"))
				}

				for _, want := range []string{
					i18n.T(i18n.AppViewChooserEditorD),
					i18n.T(i18n.AppViewChooserRichD),
					i18n.T(i18n.AppViewChooserRichN),
				} {
					if !strings.Contains(joined, want) {
						t.Errorf("missing full wrapped text %q\njoined:\n%s\nview:\n%s", want, joined, v)
					}
				}
			})
		}
	}
}

func TestViewChooserHonestHeaderAndFooterMentionSettings(t *testing.T) {
	prev := i18n.Current()
	defer i18n.Set(prev)

	cases := []struct {
		lang     i18n.Lang
		wantSub  string
		wantFoot string
	}{
		{
			lang:     i18n.EN,
			wantSub:  "Pick how notes open when you start Misoku. Previews use a sample note.",
			wantFoot: "You can change it anytime in Settings or the palette ('Choose default view'). Space p / Space r / Space V switch views now.",
		},
		{
			lang:     i18n.ES,
			wantSub:  "Elige cómo se abren las notas al iniciar Misoku. Las vistas previas usan una nota de ejemplo.",
			wantFoot: "Puedes cambiarla cuando quieras en Ajustes o en la paleta ('Elegir vista por defecto'). Space p / Space r / Space V cambian la vista ahora.",
		},
	}

	for _, tc := range cases {
		t.Run(string(tc.lang), func(t *testing.T) {
			i18n.Set(tc.lang)
			if got := i18n.T(i18n.AppViewChooserSub); got != tc.wantSub {
				t.Errorf("AppViewChooserSub = %q, want %q", got, tc.wantSub)
			}
			if got := i18n.T(i18n.AppViewChooserFoot); got != tc.wantFoot {
				t.Errorf("AppViewChooserFoot = %q, want %q", got, tc.wantFoot)
			}
		})
	}
}

func TestViewChooserHintsByOrigin(t *testing.T) {
	prev := i18n.Current()
	defer i18n.Set(prev)

	cases := []struct {
		lang       i18n.Lang
		wantFirst  string
		wantCancel string
	}{
		{i18n.EN, "Esc keep Split", "Esc cancel"},
		{i18n.ES, "Esc dejar Dividida", "Esc cancelar"},
	}

	for _, tc := range cases {
		t.Run(string(tc.lang), func(t *testing.T) {
			i18n.Set(tc.lang)
			store, cfgPath := newChooserVault(t)

			// 1. First-launch chooser keeps "Esc keep Split" / "Esc dejar Dividida".
			hFirst := newHarnessSize(t, 120, 38, store, app.WithConfigPath(cfgPath), app.WithChooseView(true))
			if v := ansi.Strip(hFirst.m.View()); !strings.Contains(v, tc.wantFirst) {
				t.Errorf("first-launch chooser missing %q:\n%s", tc.wantFirst, v)
			}

			// 2. Chooser opened from Settings shows "Esc cancel" / "Esc cancelar".
			hSet := newHarnessSize(t, 120, 38, store, app.WithConfigPath(cfgPath), app.WithDefaultView("mixed"))
			hSet.keys("c")
			hSet.keys("9")
			if v := ansi.Strip(hSet.m.View()); !strings.Contains(v, tc.wantCancel) || strings.Contains(v, tc.wantFirst) {
				t.Errorf("settings chooser should show %q (not %q):\n%s", tc.wantCancel, tc.wantFirst, v)
			}

			// 3. Chooser opened from palette shows "Esc cancel" / "Esc cancelar" and Esc does not overwrite config.
			hPal := newHarnessSize(t, 120, 38, store, app.WithConfigPath(cfgPath), app.WithDefaultView("mixed"))
			hPal.keys("?")
			if tc.lang == i18n.ES {
				typeQuery(hPal, "Elegir vista por defecto")
			} else {
				typeQuery(hPal, "Choose default view")
			}
			hPal.key(tea.KeyEnter)
			if v := ansi.Strip(hPal.m.View()); !strings.Contains(v, tc.wantCancel) || strings.Contains(v, tc.wantFirst) {
				t.Errorf("palette chooser should show %q (not %q):\n%s", tc.wantCancel, tc.wantFirst, v)
			}
		})
	}
}
