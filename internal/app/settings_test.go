package app_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/config"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/ui"
)

// userConfig is a config.json a user already has: settings the menu does
// not edit, and keys this version does not know, at the top level and
// inside "ui".
const userConfig = `{
  "theme": "onedark",
  "keys": {"toggle_explorer": ["space e"]},
  "notes_dir": "~/Notes",
  "future_top": {"x": [1, 2]},
  "ui": {"mode_icon": "󱗞", "future_ui": "keep me"}
}
`

// settingsHarness opens two notes in two folders, with the config at
// path, and leaves the editor in NORMAL mode.
func settingsHarness(t *testing.T, path string, opts ...app.Option) *harness {
	t.Helper()
	t.Cleanup(func() { ui.SetBorder("rounded") })
	store := newTestStore(t)
	// beta's note first: "1" on the home screen opens the latest, alpha/one.
	for _, n := range [][3]string{{"beta", "two", "two"}, {"alpha", "one", "# Head\n\n- item\n"}} {
		if _, err := store.SaveAs(n[0], n[1], n[2]); err != nil {
			t.Fatal(err)
		}
	}
	opts = append([]app.Option{app.WithConfigPath(path)}, opts...)
	h := newHarness(t, store, opts...)
	h.keys("1")
	h.key(tea.KeyEsc)
	return h
}

// explorer is the explorer column of the screen.
func (h *harness) explorer() string {
	h.t.Helper()
	// Each body row up to the explorer's right edge; the tab row and the
	// bars below are left blank, so the rows keep their screen y.
	lines := strings.Split(h.view(), "\n")
	var b strings.Builder
	for y, l := range lines {
		if y > 0 && y < len(lines)-2 {
			l, _, _ = strings.Cut(l, "│")
			b.WriteString(l)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// clickExplorer clicks text in the explorer column.
func (h *harness) clickExplorer(text string) {
	h.t.Helper()
	for y, l := range strings.Split(h.explorer(), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			h.click(ansi.StringWidth(l[:i]), y)
			return
		}
	}
	h.t.Fatalf("%q not in the explorer:\n%s", text, h.explorer())
}

// openSettings types :settings in the editor.
func (h *harness) openSettings() {
	h.t.Helper()
	h.keys(":settings")
	h.key(tea.KeyEnter)
}

func tempConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// configJSON reads the config file as generic JSON.
func configJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%v:\n%s", err, data)
	}
	return v
}

// assertOnlyUIChanged checks that the file at path holds userConfig with
// only the given "ui" keys changed.
func assertOnlyUIChanged(t *testing.T, path string, ui map[string]any) {
	t.Helper()
	var want map[string]any
	if err := json.Unmarshal([]byte(userConfig), &want); err != nil {
		t.Fatal(err)
	}
	for k, v := range ui {
		want["ui"].(map[string]any)[k] = v
	}
	if got := configJSON(t, path); !reflect.DeepEqual(got, want) {
		t.Fatalf("config after the menu:\n got %v\nwant %v", got, want)
	}
}

func TestSettingsMenuListsTheFourOptions(t *testing.T) {
	h := settingsHarness(t, tempConfig(t, ""))
	h.openSettings()
	v := h.view()
	for _, want := range []string{"Settings", "Accordion folders", "on", "Explorer hide width", "120", "Icons & bullets", "Misoku", "Dialog border", "rounded", "Heading numbers", "Link suggestions", "Inline"} {
		if !strings.Contains(v, want) {
			t.Fatalf("settings menu lacks %q:\n%s", want, v)
		}
	}
}

// Accordion off: opening a folder keeps its open sibling open, at once.
func TestSettingsAccordionAppliesLiveAndIsSaved(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	h.keys("1")
	if v := h.view(); !strings.Contains(v, "Accordion folders") || !strings.Contains(v, "off") {
		t.Fatalf("the menu should stay open showing off:\n%s", v)
	}
	h.key(tea.KeyEsc)
	h.clickExplorer("beta") // alpha is open (its note is): beta opens next to it
	if v := h.explorer(); !strings.Contains(v, "one") || !strings.Contains(v, "two") {
		t.Fatalf("with accordion off both folders stay open:\n%s", v)
	}
	assertOnlyUIChanged(t, path, map[string]any{"accordion": false})
}

// The same click with accordion on (the default) closes alpha: the test
// above is about the menu, not the tree.
func TestAccordionOnClosesTheSibling(t *testing.T) {
	h := settingsHarness(t, tempConfig(t, ""))
	h.clickExplorer("beta")
	if v := h.explorer(); strings.Contains(v, "one") || !strings.Contains(v, "two") {
		t.Fatalf("with accordion on, opening beta closes alpha:\n%s", v)
	}
}

// accordion: false in the config is applied at start and shown in the menu.
func TestAccordionFromTheConfigIsApplied(t *testing.T) {
	off := false
	h := settingsHarness(t, tempConfig(t, ""), app.WithUI(config.UI{Accordion: &off, ExplorerHideWidth: 90}))
	h.clickExplorer("beta")
	if v := h.explorer(); !strings.Contains(v, "one") || !strings.Contains(v, "two") {
		t.Fatalf("accordion: false should keep alpha open:\n%s", v)
	}
	if w := h.m.(app.Model).ExplorerHideWidth(); w != 90 {
		t.Fatalf("explorer hide width = %d, want 90", w)
	}
}

// typeWidth replaces the prompt's value with s and presses Enter.
func (h *harness) typeWidth(s string) {
	h.t.Helper()
	h.key(tea.KeyCtrlU)
	h.keys(s)
	h.key(tea.KeyEnter)
}

func TestSettingsExplorerHideWidthAppliesLiveAndIsSaved(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	h.keys("2")
	if v := h.view(); !strings.Contains(v, "Explorer hide width") {
		t.Fatalf("no width prompt:\n%s", v)
	}
	h.typeWidth("90")
	if w := h.m.(app.Model).ExplorerHideWidth(); w != 90 {
		t.Fatalf("explorer hide width = %d, want 90", w)
	}
	if v := h.view(); !strings.Contains(v, "90") || !strings.Contains(v, "Accordion folders") {
		t.Fatalf("back in the menu, showing 90:\n%s", v)
	}
	assertOnlyUIChanged(t, path, map[string]any{"explorer_hide_width": float64(90)})
}

// A hide width set in the menu drives the explorer at once: over the
// window's width, the explorer hides and toggles open over the editor.
func TestSettingsExplorerHideWidthHidesTheExplorer(t *testing.T) {
	h := settingsHarness(t, tempConfig(t, userConfig))
	if v := h.view(); !explorerShown(v) {
		t.Fatalf("explorer must start docked at %d columns:\n%s", termW, v)
	}
	h.openSettings()
	h.keys("2")
	h.typeWidth("200")
	h.key(tea.KeyEsc)
	if v := h.view(); explorerShown(v) {
		t.Fatalf("hide width 200 must hide the explorer at %d columns:\n%s", termW, v)
	}
	h.send(ctrlB())
	v := h.view()
	divider := app.CalculateLayout(termW, termH, false, true, false, app.Split{}).PreviewX - 1
	if cols := dividers(v, 5); !explorerShown(v) || !hasCol(cols, divider) {
		t.Fatalf("toggle_explorer must open the explorer over the editor (divider %d stays), dividers %v:\n%s", divider, cols, v)
	}
}

func TestSettingsRejectsABadWidth(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	h.keys("2")
	h.typeWidth("wide")
	if v := h.view(); !strings.Contains(v, "whole number") {
		t.Fatalf("a bad width should say why:\n%s", v)
	}
	if w := h.m.(app.Model).ExplorerHideWidth(); w != config.DefaultExplorerHideWidth {
		t.Fatalf("width changed to %d", w)
	}
	assertOnlyUIChanged(t, path, nil)
}

func TestSettingsIconsAndBulletsApplyLiveAndAreSaved(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	h.keys("3")
	if v := h.view(); !strings.Contains(v, "Numbers") {
		t.Fatalf("no preset list:\n%s", v)
	}
	h.keys("2") // Numbers
	h.key(tea.KeyEsc)
	if p := h.preview(); !strings.Contains(p, "① Head") || !strings.Contains(p, "• item") {
		t.Fatalf("the preview should use the Numbers preset:\n%s", p)
	}
	assertOnlyUIChanged(t, path, map[string]any{
		"heading_icons": []any{"① ", "② ", "③ ", "④ ", "⑤ ", "⑥ "},
		"bullets":       []any{"•", "◦", "▪", "▫"},
	})
	// Back to Misoku's own look removes both keys.
	h.openSettings()
	h.keys("31")
	assertOnlyUIChanged(t, path, nil)
}

// Heading numbers are off by default. From an unset key the sixth row turns
// them on and then off, at once, and always writes the literal boolean: the
// tutorial's step E07 checks the key on disk.
func TestSettingsHeadingNumbersApplyLiveAndAreSaved(t *testing.T) {
	path := tempConfig(t, userConfig)
	// main always passes the ui section; an empty one is every default.
	h := settingsHarness(t, path, app.WithUI(config.UI{}))
	h.keys("o## Sub")
	h.key(tea.KeyEsc)
	if p := h.preview(); !strings.Contains(p, "▾ Sub") {
		t.Fatalf("headings are plain text by default:\n%s", p)
	}
	h.openSettings()
	h.keys("6")
	if v := h.view(); !strings.Contains(v, "Heading numbers") || !strings.Contains(v, "on") {
		t.Fatalf("the row should read on:\n%s", v)
	}
	h.key(tea.KeyEsc)
	if p := h.preview(); !strings.Contains(p, "▾ 1 Sub") {
		t.Fatalf("numbers on should number the heading:\n%s", p)
	}
	assertOnlyUIChanged(t, path, map[string]any{"heading_numbers": true})

	h.openSettings()
	h.keys("6")
	if v := h.view(); !strings.Contains(v, "Heading numbers") || !strings.Contains(v, "off") {
		t.Fatalf("the row should read off:\n%s", v)
	}
	h.key(tea.KeyEsc)
	if p := h.preview(); !strings.Contains(p, "▾ Sub") {
		t.Fatalf("numbers off should leave the heading's text alone:\n%s", p)
	}
	assertOnlyUIChanged(t, path, map[string]any{"heading_numbers": false})
}

// The seventh row chooses what "[[" opens: Inline (the default) or Finder,
// applied at once and saved as ui.link_suggestions.
func TestSettingsLinkSuggestionsAppliesLiveAndIsSaved(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	h.keys("7")
	if v := h.view(); !strings.Contains(v, "Link suggestions") || !strings.Contains(v, "Finder") {
		t.Fatalf("the row should read Finder:\n%s", v)
	}
	h.key(tea.KeyEsc)
	h.keys("i[[")
	if v := h.view(); !strings.Contains(v, "Link to Note") {
		t.Fatalf("the Finder setting should open the picker:\n%s", v)
	}
	assertOnlyUIChanged(t, path, map[string]any{"link_suggestions": "finder"})

	// Inline is the default: choosing it removes the key again.
	h.key(tea.KeyEsc) // close the picker
	h.key(tea.KeyEsc) // leave INSERT
	h.openSettings()
	h.keys("7")
	h.key(tea.KeyEsc)
	assertOnlyUIChanged(t, path, map[string]any{})
}

func TestSettingsBorderAppliesLiveAndIsSaved(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	h.keys("4")
	h.keys("2") // single
	if v := h.view(); !strings.Contains(v, "┌") || strings.Contains(v, "╭") {
		t.Fatalf("the menu itself should now have square corners:\n%s", v)
	}
	assertOnlyUIChanged(t, path, map[string]any{"border": "single"})
}

// Choosing the value already in use writes nothing: no file is created,
// and an existing one is not rewritten.
func TestSettingsUnchangedValueWritesNothing(t *testing.T) {
	missing := tempConfig(t, "")
	h := settingsHarness(t, missing)
	h.openSettings()
	h.keys("41") // border: rounded, already in use
	h.keys("3")
	h.keys("1") // icons: Misoku, already in use
	h.keys("2")
	h.typeWidth("120")
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("an unchanged value created the config: %v", err)
	}

	path := tempConfig(t, `{"ui": {"border": "single"}}`)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	h = settingsHarness(t, path, app.WithUI(config.UI{Border: "single"}))
	h.openSettings()
	h.keys("42") // single, already in use
	if info, _ := os.Stat(path); !info.ModTime().Equal(old) {
		t.Fatalf("an unchanged value rewrote the config")
	}
}

// A config the menu cannot write: the change still applies, and the error
// is on screen.
func TestSettingsSaveErrorIsShown(t *testing.T) {
	h := settingsHarness(t, unreadableConfig(t))
	h.openSettings()
	h.keys("1")
	if v := h.view(); !strings.Contains(v, "Could not save settings") {
		t.Fatalf("no message after a failed save:\n%s", v)
	}
}

// Esc goes back without saving: a typed width that was not confirmed with
// Enter, and a sub-list closed without a pick, change nothing.
func TestSettingsEscSavesNothing(t *testing.T) {
	path := tempConfig(t, "")
	h := settingsHarness(t, path)
	h.openSettings()
	h.keys("2")
	h.key(tea.KeyCtrlU)
	h.keys("90")
	h.key(tea.KeyEsc)
	if v := h.view(); !strings.Contains(v, "Accordion folders") {
		t.Fatalf("Esc in the prompt should go back to the menu:\n%s", v)
	}
	h.keys("4")
	h.key(tea.KeyEsc) // border list, nothing picked
	h.key(tea.KeyEsc) // the menu
	if v := h.view(); strings.Contains(v, "Accordion folders") {
		t.Fatalf("Esc should close the menu:\n%s", v)
	}
	if w := h.m.(app.Model).ExplorerHideWidth(); w != config.DefaultExplorerHideWidth {
		t.Fatalf("width changed to %d", w)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Esc wrote the config: %v", err)
	}
}

// Two quick changes of one setting save in the background; when the older
// save runs last it must not undo the newer value.
func TestSettingsOlderSaveDoesNotUndoANewerOne(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	one := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}}
	var off, on tea.Cmd
	h.m, off = h.m.Update(one) // accordion off
	h.m, on = h.m.Update(one)  // and on again
	runAll(t, on)
	runAll(t, off)
	assertOnlyUIChanged(t, path, map[string]any{"accordion": true})
}

// A theme picked while a settings save still runs in the background keeps
// both changes: the theme's write and the settings save take turns on the
// file instead of one overwriting the other.
func TestThemeAndSettingsSavesKeepBothValues(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	one := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}}
	// changeSetting toggles accordion folders in the menu and closes it,
	// leaving its save to run.
	changeSetting := func() tea.Cmd {
		t.Helper()
		var save tea.Cmd
		h.m, _ = h.m.Update(core.SettingsMsg{})
		h.m, save = h.m.Update(one)
		h.m, _ = h.m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if save == nil {
			t.Fatal("the settings change returned no save")
		}
		return save
	}
	themes := []string{"nord", "onedark"}
	for i := range 200 {
		save := changeSetting() // accordion off, on, off…
		done := make(chan struct{})
		go func() { runAll(t, save); close(done) }()
		h.m, _ = h.m.Update(core.ThemeMsg{Name: themes[i%2]})
		<-done
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if wantOn := i%2 == 1; cfg.Theme != themes[i%2] || cfg.UI.AccordionOn() != wantOn {
			t.Fatalf("run %d: theme %q accordion %v on disk, want %q and %v", i, cfg.Theme, cfg.UI.AccordionOn(), themes[i%2], wantOn)
		}
	}
	// In order the other way round: the theme saved first, the settings
	// save running after it.
	save := changeSetting()
	h.m, _ = h.m.Update(core.ThemeMsg{Name: "nord"})
	runAll(t, save)
	if cfg, _ := config.Load(path); cfg.Theme != "nord" || cfg.UI.AccordionOn() {
		t.Fatalf("theme %q accordion %v on disk, want nord and off", cfg.Theme, cfg.UI.AccordionOn())
	}
}

// :settings takes no argument: one is rejected as :sync rejects an unknown
// one, and the menu stays closed.
func TestSettingsCommandRejectsArguments(t *testing.T) {
	h := settingsHarness(t, tempConfig(t, ""))
	h.ex("settings foo")
	v := h.view()
	if strings.Contains(v, "Accordion folders") {
		t.Fatalf(":settings foo must not open the menu:\n%s", v)
	}
	wantBar(t, h, "E488: Trailing characters: foo")
	h.key(tea.KeyEsc)
	h.ex("settings")
	if v := h.view(); !strings.Contains(v, "Accordion folders") {
		t.Fatalf(":settings must still open the menu:\n%s", v)
	}
}

func TestSettingsDefaultViewUnsetDisplaysSplitWithHint(t *testing.T) {
	h := settingsHarness(t, tempConfig(t, ""))
	h.openSettings()
	v := h.view()
	if !strings.Contains(v, "Default view") || !strings.Contains(v, "Split ›") {
		t.Fatalf("unset default_view should display Default view / Split ›:\n%s", v)
	}
}

func TestSettingsDefaultViewOpensChooserPreselectedAndSavesRich(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path, app.WithDefaultView("editor"))
	h.openSettings()
	if v := h.view(); !strings.Contains(v, "Editor ›") {
		t.Fatalf("settings menu should show current value Editor ›:\n%s", v)
	}

	// Move highlight to row 9 (Default view) and press Enter.
	for range 8 {
		h.keys("j")
	}
	h.key(tea.KeyEnter)
	chooserView := ansi.Strip(h.m.View())
	if !strings.Contains(chooserView, "Choose your default view") {
		t.Fatalf("Enter on Default view row should open the chooser:\n%s", chooserView)
	}
	// Confirm the current value ("editor") is preselected: pressing Enter immediately
	// without moving must save "editor" (not Mixed).
	h.key(tea.KeyEnter)
	if got := configJSON(t, path); got["default_view"] != "editor" {
		t.Fatalf("Enter immediately after opening chooser from Settings saved %v, want preselected \"editor\"", got["default_view"])
	}

	// Reopen chooser from Settings (now back in Settings on row 9), pick Rich ("4").
	h.key(tea.KeyEnter)
	if v := ansi.Strip(h.m.View()); !strings.Contains(v, "Choose your default view") {
		t.Fatalf("expected chooser to reopen on Enter:\n%s", v)
	}
	h.keys("4")
	got := configJSON(t, path)
	if got["default_view"] != "rich" {
		t.Fatalf("config default_view = %v, want \"rich\"", got["default_view"])
	}
	if got["theme"] != "onedark" || got["notes_dir"] != "~/Notes" {
		t.Fatalf("SetDefaultView clobbered existing config keys: %v", got)
	}
	if v := h.view(); !strings.Contains(v, "Default view") || !strings.Contains(v, "Rich ›") {
		t.Fatalf("after choosing Rich, Settings row should show Rich ›:\n%s", v)
	}
}

func TestSettingsDefaultViewChooserEscLeavesConfigUnchanged(t *testing.T) {
	path := tempConfig(t, userConfig)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := settingsHarness(t, path, app.WithDefaultView("mixed"))
	h.openSettings()
	h.keys("9")
	if v := ansi.Strip(h.m.View()); !strings.Contains(v, "Choose your default view") {
		t.Fatalf("digit 9 on Default view row should open the chooser:\n%s", v)
	}
	h.key(tea.KeyEsc)
	// Must return to Settings showing the unchanged value Mixed ›.
	v := h.view()
	if !strings.Contains(v, "Settings") || !strings.Contains(v, "Mixed ›") {
		t.Fatalf("Esc from chooser opened in Settings should return to Settings showing Mixed ›:\n%s", v)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("Esc from chooser opened in Settings modified config:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestSettingsExistingRowsStillRenderAndSave(t *testing.T) {
	path := tempConfig(t, userConfig)
	h := settingsHarness(t, path)
	h.openSettings()
	v := h.view()
	for _, want := range []string{
		"Accordion folders",
		"Explorer hide width",
		"Icons & bullets",
		"Dialog border",
		"Transparent background",
		"Heading numbers",
		"Link suggestions",
		"Language",
		"Default view",
	} {
		if !strings.Contains(v, want) {
			t.Fatalf("settings menu missing row %q:\n%s", want, v)
		}
	}
	// Toggle an existing row (Accordion folders) and verify it still saves cleanly.
	h.keys("1")
	assertOnlyUIChanged(t, path, map[string]any{"accordion": false})
}
