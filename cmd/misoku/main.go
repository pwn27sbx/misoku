// Command misoku is the entry point for the Misoku terminal notebook application.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/pwn27sbx/misoku/internal/app"
	"github.com/pwn27sbx/misoku/internal/config"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/cursor"
	"github.com/pwn27sbx/misoku/internal/export"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/kitty"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/syncout"
	"github.com/pwn27sbx/misoku/internal/termsize"
	"github.com/pwn27sbx/misoku/internal/theme"
	"github.com/pwn27sbx/misoku/internal/tutor"

	tea "github.com/charmbracelet/bubbletea"
)

// version is stamped at build time via -ldflags "-X main.version=...".
// GoReleaser sets this automatically for tagged release builds.
var version = "dev"

func main() {
	// The language comes first: every subcommand, the usage and the flag
	// errors below speak it. A misoku tutor started by the app runs this
	// too, so it speaks the app's language.
	cfgPath := config.DefaultPath()
	cfg, cfgErr := config.Load(cfgPath)
	i18n.Set(i18n.Startup(cfg.UI.Language))

	if len(os.Args) > 1 && os.Args[1] == "export" {
		os.Exit(runExport(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "sync" {
		os.Exit(runSync(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "paste-image" {
		os.Exit(runPasteImage(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(runMCP(os.Args[2:], cfg, cfgErr, cfgPath))
	}

	args := os.Args[1:]
	tutorDir := ""    // the tutorial vault, when misoku tutor is played
	tutorRoute := ""  // the route --route asked for
	tutorNotice := "" // the one-line migration notice, when there is one
	if len(args) > 0 && args[0] == "tutor" {
		d, route, notice, err := tutorWorkspace(args[1:])
		if errors.Is(err, flag.ErrHelp) {
			fmt.Println(i18n.T(i18n.CliTutorUsage))
			return
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "misoku tutor: %v\n%s\n", err, i18n.T(i18n.CliTutorUsage))
			os.Exit(2)
		}
		tutorDir, tutorRoute, tutorNotice, args = d, route, notice, nil
	}

	flag.Usage = func() { usage(flag.CommandLine.Output()) }
	opts, folder, err := parseOpenArgs(flag.CommandLine, args)
	if err != nil { // a bad flag has already exited (flag.ExitOnError)
		usage(os.Stderr)
		os.Exit(2)
	}
	dir, themeName, themesDir, showVer, listThemes := opts.dir, opts.theme, opts.themesDir, opts.showVer, opts.listThemes

	if cfgErr != nil {
		fmt.Fprintln(os.Stderr, i18n.T(i18n.CliIgnoringConfig, cfgPath, cfgErr))
	}
	// Custom themes location must be registered before any theme lookup.
	if themesDir == "" {
		themesDir = cfg.ThemesDir
	}
	if themesDir != "" {
		theme.SetUserThemesPath(themesDir)
		if _, err := os.Stat(theme.UserThemesDir()); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T(i18n.CliThemesPathMissing, theme.UserThemesDir()))
		}
	}

	if showVer {
		fmt.Printf("misoku %s\n", version)
		return
	}
	if listThemes {
		for _, n := range theme.Names() {
			fmt.Println(n)
		}
		return
	}

	if themeName == "" {
		themeName = cfg.Theme
	}
	if themeName != "" {
		if _, ok := theme.Get(themeName); !ok {
			fmt.Fprintln(os.Stderr, i18n.T(i18n.CliUnknownTheme, themeName))
			os.Exit(2)
		}
	}

	choice := pickWorkspace(workspaceInput{Flag: dir, Arg: folder, Env: os.Getenv("MISOKU_WORKSPACE"), Config: cfg, Getwd: os.Getwd})
	if tutorDir != "" {
		// Opened as --dir would be: no welcome, no notes_dir.
		choice = workspaceChoice{Dir: tutorDir, Source: fromFlag}
	}
	if choice.Warning != "" {
		fmt.Fprintln(os.Stderr, choice.Warning)
	}
	home, _ := os.UserHomeDir() // without one, only the root and system folders are no place for notes
	if welcomeDue(welcomeCheck{Choice: choice, ConfigPath: cfgPath, ConfigErr: cfgErr, Config: cfg, Home: home,
		Terminal: isTerminal(os.Stdin) && isTerminal(os.Stdout)}) {
		dir, code := greet(cfgPath, cfg, home, choice, welcomeTheme(themeName, cfg.UI.Transparent))
		if dir == "" {
			os.Exit(code)
		}
		choice = workspaceChoice{Dir: dir, Source: fromNotesDir}
	}
	if choice.Source == notesDirMissing {
		// Opening would create it empty, beside the user's real notes.
		fmt.Fprintln(os.Stderr, missingNotesMessage(choice.Dir))
		os.Exit(1)
	}
	lc := learnCheck{Choice: choice, TutorDir: tutorDir, ConfigPath: cfgPath, ConfigErr: cfgErr, Config: cfg,
		Terminal: isTerminal(os.Stdin) && isTerminal(os.Stdout)}
	learn := learnDue(lc)
	chooseView := viewDue(lc)
	workspace := choice.Dir

	store, err := core.NewStore(workspace)
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T(i18n.CliOpenFailed, workspace, err))
		os.Exit(1)
	}

	if !opts.headless && (opts.headlessNote != "" || opts.headlessCols != 100 || opts.headlessRows != 40 || opts.headlessCellPx != "") {
		fmt.Fprintln(os.Stderr, "misoku: --note, --cols, --rows and --cell-px need --headless")
		os.Exit(2)
	}
	if opts.headless {
		code := 0
		if opts.headlessNote == "" {
			fmt.Fprintln(os.Stderr, "misoku --headless needs --note")
			code = 2
		} else {
			cellW, cellH, _ := termsize.Parse(opts.headlessCellPx)
			code = runHeadless(store, opts.headlessNote, opts.headlessCols, opts.headlessRows, cellW, cellH, themeName, version, os.Stdout)
		}
		os.Exit(code)
	}

	logPath := logFilePath()
	f, err := tea.LogToFile(logPath, "debug")
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T(i18n.CliLogFailed, err))
		os.Exit(1)
	}
	defer f.Close()

	log.Printf("Starting Misoku (workspace: %s)\n", store.Root())

	// Each frame is drawn as one synchronized update, so a terminal never
	// shows it half painted; MISOKU_NO_SYNC=1 turns that off. Pictures go to
	// the terminal through the same output as the frames, so a chunked image
	// upload can never be cut in half by a repaint; the mode comes from
	// ui.images, and MISOKU_IMAGES wins over it.
	passthrough := tmuxPassthrough()
	var outerEnv func(string) string
	if passthrough {
		outerEnv = tmuxOuterEnv()
	}
	preview.ConfigureImagesTmux(cfg.UI.Images, isTerminal(os.Stdout), func() bool { return passthrough }, outerEnv)
	// The terminal's own cursor draws the mode, like LazyVim: a block in NORMAL
	// and a thin bar in INSERT, placed on the editor cell after every frame and
	// inside the same synchronized update. ui.cursor_shape and
	// MISOKU_CURSOR_SHAPE decide; without a terminal nothing is emitted.
	out, images, cur := chain(syncout.ForTerminal(os.Stdout, os.Getenv),
		cursor.Enabled(cfg.UI.CursorShape, os.Getenv, isTerminal(os.Stdout)), passthrough)
	appOpts := []app.Option{app.WithTheme(themeName), app.WithConfigPath(cfgPath), app.WithKeys(cfg.Keys), app.WithUI(cfg.UI),
		app.WithDailyDir(cfg.DailyDir), app.WithTemplatesDir(cfg.TemplatesDir), app.WithImageSender(images),
		app.WithMinimap(cfg.MinimapEnabled()), app.WithAgentActivity(cfg.AgentActivityEnabled()), app.WithEditorCard(cfg.EditorCardEnabled()), app.WithDefaultView(cfg.DefaultView)}
	// The page is drawn in the terminal's own pixels when it reports them: the
	// real cell size keeps body text the terminal's size and stops the tiles
	// being stretched into a different cell aspect (herdr, HiDPI fonts). A
	// terminal that answers zeros can be told the size in config or env.
	if w, h, ok := richCellSize(cfg.UI.RichCellPx); ok {
		appOpts = append(appOpts, app.WithCellSize(w, h))
	}
	if tmuxInside() && !passthrough {
		appOpts = append(appOpts, app.WithRichHint(i18n.T(i18n.AppRichTmuxOff)))
	}
	// Unsaved tabs survive a closed terminal or a SIGTERM in the cache
	// folder, never next to the notes; the next start offers them back.
	if recDir := app.RecoveryDir(); recDir != "" {
		appOpts = append(appOpts, app.WithRecovery(recDir))
	} else {
		log.Printf("No cache folder: unsaved tabs will not be kept when the terminal closes")
	}
	if cur != nil {
		appOpts = append(appOpts, app.WithCursor(cur))
	}
	cat := tutor.Default()
	if tutorDir != "" {
		store := tutorialProgress(tutorDir)
		store.ScanDir(cat, tutorDir, tutor.DirEnv(tutorDir))
		start := tutor.ResumeNote(cat, store, tutorRoute)
		appOpts = append(appOpts, app.WithTutor(store, cat, tutorDir, gitAvailable()),
			app.WithOpenNote(start), app.WithTutorNotice(tutorNotice))
	} else if dir := tutor.Dir(); dir != "" {
		// The home screen's way into the tutorial, with its progress; a
		// tutorial session has none, so sessions cannot nest.
		store := tutorialProgress(dir)
		store.ScanDir(cat, dir, tutor.DirEnv(dir))
		appOpts = append(appOpts, app.WithLearn(store, cat))
	}
	if chooseView {
		appOpts = append(appOpts, app.WithChooseView(true))
	}
	if learn {
		appOpts = append(appOpts, app.WithLearnOffer(true))
	}
	appModel := app.New(store, appOpts...)
	preview.SetImageSink(images)
	// Every motion report is needed for the preview's block handles, but
	// most of it changes nothing: MouseFilter drops that before Update and
	// View run.
	// Another program in this terminal may have left the kitty keyboard
	// protocol on: then a terminal in tmux forwards keys as CSI-u (Space is
	// ESC[32u), which the reader drops, so no leader sequence would ever start.
	// Pushing the classic mode for the whole program gives plain keys back,
	// and restoring the stack before the cursor leaves the terminal as it was.
	restoreKeys := classicKeyboard(out, classicKeysOn(runtime.GOOS, isTerminal(os.Stdout)))
	keysPopped := false
	defer func() {
		if !keysPopped {
			restoreKeys()
		}
	}()
	p := tea.NewProgram(appModel, tea.WithAltScreen(), tea.WithMouseAllMotion(),
		tea.WithFilter(app.MouseFilter), tea.WithOutput(out),
		// quitOnHangup owns SIGHUP, SIGTERM and SIGINT below: it must mark
		// the hang-up before the quit it sends, so the unsaved tabs are kept.
		tea.WithoutSignalHandler())
	hup := quitOnHangup(p)
	final, err := p.Run()
	// Pop the keyboard mode first: the cursor restore is the last sequence the
	// shell should see.
	restoreKeys()
	keysPopped = true
	// Give the terminal its own cursor back before anything else, so no bar or
	// block is left behind in the shell.
	if cur != nil {
		if rerr := cur.Restore(); rerr != nil {
			log.Printf("Restoring the terminal cursor: %v\n", rerr)
		}
	}
	// The terminal keeps the pixels of every picture Misoku sent; release them
	// once the program stops drawing.
	preview.ClearImages()
	if code := leave(final, err, hup, os.Stderr, pushOnQuit); code != 0 {
		os.Exit(code)
	}

	log.Println("Misoku exited cleanly.")
}

// chain builds the program output from the terminal: the pictures go through
// one writer, and the cursor writer, when there is one, sits above it so its
// placement takes the same lock a chunked picture upload holds.
func chain(dst io.Writer, withCursor, passthrough bool) (out io.Writer, images *kitty.Writer, cur *cursor.Writer) {
	images = kitty.NewWriter(dst)
	images.SetPassthrough(passthrough)
	out = images
	if withCursor {
		cur = cursor.NewWriter(images)
		out = cur
	}
	return out, images, cur
}

// greet shows the welcome, drawn in th, and returns the folder to open,
// or "" and the exit code: the welcome screen when the terminal can draw
// it (screenFits), else the text menu, where Ctrl+C cancels a question
// that waits.
func greet(cfgPath string, cfg config.Config, home string, choice workspaceChoice, th theme.Theme) (string, int) {
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(interrupt)
	o := welcomeFor(choice, cfg, home, os.Getwd)
	o.Stdin, o.Out, o.Err, o.ConfigPath, o.Interrupt = os.Stdin, os.Stdout, os.Stderr, cfgPath, interrupt
	o.ClassicKeys = classicKeysOn(runtime.GOOS, onTerminal(os.Stdin, os.Stdout))
	if w, h, ok := terminalSize(os.Stdout); ok && screenFits(os.Getenv("TERM"), w, h) {
		return runWelcomeScreen(o, th)
	}
	return runWelcome(context.Background(), o)
}

// welcomeTheme is the theme named name (already checked), or the
// default one when none is named, made transparent when ui.transparent
// is on.
func welcomeTheme(name string, transparent bool) theme.Theme {
	th, ok := theme.Get(name)
	if !ok {
		th = theme.DefaultTheme()
	}
	if transparent {
		th = th.Transparent()
	}
	return th
}

// options are the flags of `misoku` itself.
type options struct {
	dir, theme, themesDir      string
	showVer, listThemes        bool
	headless                   bool
	headlessNote               string
	headlessCellPx             string
	headlessCols, headlessRows int
}

// defineFlags declares misoku's flags on fs.
func defineFlags(fs *flag.FlagSet) *options {
	o := &options{}
	fs.StringVar(&o.dir, "dir", "", i18n.T(i18n.CliFlagDir))
	fs.BoolVar(&o.showVer, "version", false, i18n.T(i18n.CliFlagVersion))
	fs.StringVar(&o.theme, "theme", "", i18n.T(i18n.CliFlagTheme))
	fs.StringVar(&o.themesDir, "themes-dir", "", i18n.T(i18n.CliFlagThemesDir))
	fs.BoolVar(&o.listThemes, "list-themes", false, i18n.T(i18n.CliFlagListThemes))
	fs.BoolVar(&o.headless, "headless", false, "render a note's page to PNG tiles and print one JSON line")
	fs.StringVar(&o.headlessNote, "note", "", "note to render in --headless mode")
	fs.StringVar(&o.headlessCellPx, "cell-px", "", "cell size in pixels for --headless (\"10x19\")")
	fs.IntVar(&o.headlessCols, "cols", 100, "page width in cells for --headless")
	fs.IntVar(&o.headlessRows, "rows", 40, "tile height in cells for --headless")
	return o
}

// leave ends Misoku once p.Run has returned final and err, and returns
// the exit code: the quit sync runs through push, saying how it went on
// stderr. When the terminal has closed (hup), nobody can read it: push
// writes to the log instead, and an err from reading or restoring the
// closed terminal, which can come just before its SIGHUP, skips nothing.
func leave(final tea.Model, err error, hup hangup, stderr io.Writer, push func(app.Model, io.Writer)) int {
	grace := time.Duration(0)
	if err != nil {
		grace = hangupGrace
	}
	hungUp := hup.seen(grace)
	if err != nil && !hungUp {
		log.Printf("Fatal error running program: %v\n", err)
		fmt.Fprintln(stderr, i18n.T(i18n.CliRunFailed, err))
		return 1
	}
	if m, ok := final.(app.Model); ok {
		if hungUp {
			// Before the quit sync, which can wait on git: the text the
			// user never saved is the part that cannot be rebuilt.
			if path, rerr := m.SaveRecovery(); rerr != nil {
				log.Printf("Could not keep the unsaved tabs: %v\n", rerr)
			} else if path != "" {
				log.Printf("Unsaved tabs kept in %s\n", path)
			}
		}
		w := stderr
		if hungUp {
			w = log.Writer()
		}
		push(m, w)
	}
	if err != nil {
		log.Printf("Error after the terminal closed: %v\n", err)
		return 1
	}
	return 0
}

// pushOnQuit pushes what was saved in a synced vault once the screen has
// closed (S14), for at most app.QuitSyncLimit, saying how it went on w.
// Ctrl+C stops it at once: git is killed and the commits wait for the
// next sync. A hang-up does not: quitOnHangup keeps SIGHUP caught.
func pushOnQuit(m app.Model, w io.Writer) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	m.SyncOnQuit(ctx, w, app.QuitSyncLimit)
}

// hangupGrace is how long a p.Run that failed waits for a SIGHUP on its
// way: the terminal's input and its hang-up end at the same moment.
const hangupGrace = 500 * time.Millisecond

// hangup is closed once the terminal Misoku runs in has closed.
type hangup chan struct{}

// quitOnHangup makes closing the terminal (its pane or window, which
// sends SIGHUP) or a SIGTERM leave p through the normal quit path, so the
// quit sync still runs and the unsaved tabs are kept (issue #22, see
// app.Model.SaveRecovery). Both signals stay caught until Misoku exits: a
// later one, during the quit sync, is ignored rather than killing it.
func quitOnHangup(p *tea.Program) hangup {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	h := make(hangup)
	go func() {
		for s := range sig {
			if s == syscall.SIGINT {
				// What Bubble Tea's own handler does when input is not a
				// TTY; a Ctrl+C in raw mode is a keystroke instead.
				p.Send(tea.InterruptMsg{})
				continue
			}
			// SIGHUP or SIGTERM: mark it before asking to quit, so leave
			// already knows to keep the unsaved tabs when Run returns.
			close(h)
			p.Send(tea.Quit())
			return
		}
	}()
	return h
}

// seen reports whether the terminal has closed, waiting at most wait for it.
func (h hangup) seen(wait time.Duration) bool {
	select {
	case <-h:
		return true
	default:
	}
	select {
	case <-h:
		return true
	case <-time.After(wait):
		return false
	}
}

// resolveWorkspace picks the vault folder of `misoku sync init` and
// `misoku sync setup`: an explicit --dir flag wins, then
// $MISOKU_WORKSPACE, falling back to the current directory. Unlike
// misoku itself, they never use notes_dir: they set up the folder they
// are pointed at.
func resolveWorkspace(flagDir string) string {
	return pickWorkspace(workspaceInput{Flag: flagDir, Env: os.Getenv("MISOKU_WORKSPACE"), Getwd: os.Getwd}).Dir
}

// logFilePath keeps the debug log out of the user's notes workspace,
// writing it to the OS user cache directory instead.
func logFilePath() string {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "misoku.log"
	}
	dir := filepath.Join(cacheDir, "misoku")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "misoku.log"
	}
	return filepath.Join(dir, "misoku.log")
}

// runExport handles "misoku export note.md [-o out.pdf]".
func runExport(args []string) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	out := fs.String("o", "", i18n.T(i18n.CliExportFlagOut))
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), i18n.T(i18n.CliExportUsage))
		fs.PrintDefaults()
	}
	// Allow the flag after the note as well as before it.
	notes, err := positionals(fs, args)
	if err != nil {
		return 2
	}
	if len(notes) != 1 {
		fs.Usage()
		return 2
	}
	note := notes[0]
	data, err := os.ReadFile(note)
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T(i18n.CliReadFailed, note, err))
		return 1
	}
	dir := filepath.Dir(note)
	name := strings.TrimSuffix(filepath.Base(note), filepath.Ext(note))
	target := *out
	if target != "" && !filepath.IsAbs(target) {
		// -o is relative to where the command runs, not to the note.
		if cwd, err := os.Getwd(); err == nil {
			folder := strings.HasSuffix(target, "/") || strings.HasSuffix(target, string(filepath.Separator))
			target = filepath.Join(cwd, target)
			if folder {
				target += string(filepath.Separator)
			}
		}
	}
	dest := export.Target(target, dir, name)
	text := string(data)
	// ![[embeds]] resolve against the notes in the note's folder.
	if store, err := core.NewStore(dir); err == nil {
		notes := preview.StoreNotes(store, nil, filepath.Base(note), nil)
		text = export.Printable(text, func(t string) (preview.Note, bool) {
			if t == "" {
				return preview.Note{Title: name, Content: string(data), Dir: dir}, true
			}
			return notes(t)
		})
	}
	if err := export.WriteFile(text, export.Options{Title: name, BaseDir: dir}, dest); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T(i18n.CliExportFailed, err))
		return 1
	}
	fmt.Println(dest)
	return 0
}

// tmuxInside reports whether the program runs inside a tmux pane.
func tmuxInside() bool {
	if os.Getenv("TMUX") != "" {
		return true
	}
	return strings.HasPrefix(os.Getenv("TERM"), "tmux")
}

// tmuxPassthrough asks tmux whether it lets graphics through. It runs the
// tmux client with a short limit: a missing or wedged tmux means "off", never
// a hang.
func tmuxPassthrough() bool {
	if !tmuxInside() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tmux", "show", "-gv", "allow-passthrough").Output()
	if err != nil {
		return false
	}
	return passthroughOn(string(out))
}

// passthroughOn reads tmux's answer: "on" or "all" let graphics through;
// anything else (off, an empty answer) does not.
func passthroughOn(out string) bool {
	switch strings.ToLower(strings.TrimSpace(out)) {
	case "on", "all":
		return true
	}
	return false
}

// tmuxOuterEnv asks tmux for the outer terminal's identity (client_termname
// and the server's global environment) with a short timeout, because tmux
// overrides TERM and TERM_PROGRAM inside panes.
func tmuxOuterEnv() func(string) string {
	if !tmuxInside() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	termOut, _ := exec.CommandContext(ctx, "tmux", "display", "-p", "#{client_termname}").Output()
	envOut, _ := exec.CommandContext(ctx, "tmux", "show-environment", "-g").Output()
	return parseTmuxOuter(string(termOut), string(envOut))
}

// parseTmuxOuter builds an env lookup from tmux's client_termname and
// show-environment -g output. Unset entries ("-VAR") are ignored.
func parseTmuxOuter(clientTerm, globalEnv string) func(string) string {
	vars := make(map[string]string)
	for _, line := range strings.Split(globalEnv, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "-") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			vars[k] = v
		}
	}
	if t := strings.TrimSpace(clientTerm); t != "" {
		vars["TERM"] = t
	}
	return func(k string) string { return vars[k] }
}

// richCellSize picks the rich page's cell size: MISOKU_RICH_CELL_PX, then
// ui.rich_cell_px, then whatever the terminal reports (nothing if it answers
// zeros, which keeps the 12x24 default).
func richCellSize(configured string) (int, int, bool) {
	if w, h, ok := termsize.Parse(os.Getenv("MISOKU_RICH_CELL_PX")); ok {
		return w, h, true
	}
	if w, h, ok := termsize.Parse(configured); ok {
		return w, h, true
	}
	return termsize.Cells(os.Stdout.Fd())
}
