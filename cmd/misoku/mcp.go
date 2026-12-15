package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pwn27sbx/misoku/internal/config"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/mcpserver"
	"github.com/pwn27sbx/misoku/internal/theme"
)

// runMCP handles "misoku mcp [--dir <folder>] [--read-only]".
// stdout is reserved exclusively for the MCP JSON-RPC protocol; all diagnostics
// and errors go to stderr.
func runMCP(args []string, cfg config.Config, cfgErr error, cfgPath string) int {
	return runMCPWithIO(args, cfg, cfgErr, cfgPath, os.Stderr, func(ctx context.Context, srv *mcp.Server) error {
		return srv.Run(ctx, &mcp.StdioTransport{})
	})
}

func runMCPWithIO(args []string, cfg config.Config, cfgErr error, cfgPath string, stderr io.Writer, serve func(context.Context, *mcp.Server) error) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dirFlag := fs.String("dir", "", "Path to the Misoku notes folder")
	readOnly := fs.Bool("read-only", false, "Expose only read tools and resources")
	noActivity := fs.Bool("no-activity", false, "Disable agent activity heartbeat file")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: misoku mcp [--dir <folder>] [--read-only] [--no-activity]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	if cfgErr != nil {
		fmt.Fprintf(stderr, "misoku mcp: ignoring config %s: %v\n", cfgPath, cfgErr)
	}

	vaultDir, warning, err := resolveMCPVault(*dirFlag, cfg, os.Getwd)
	if warning != "" {
		fmt.Fprintln(stderr, warning)
	}
	if err != nil {
		fmt.Fprintf(stderr, "misoku mcp: %v\n", err)
		return 1
	}

	if cfg.ThemesDir != "" {
		theme.SetUserThemesPath(cfg.ThemesDir)
	}

	store, err := core.NewStore(vaultDir)
	if err != nil {
		fmt.Fprintf(stderr, "misoku mcp: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := mcpserver.New(mcpserver.Options{
		Store:       store,
		Version:     version,
		ReadOnly:    *readOnly,
		Render:      mcpRenderFunc(store, cfg.Theme),
		NoActivity:  *noActivity || !cfg.AgentActivityEnabled(),
		ActivityCtx: ctx,
	})
	if err != nil {
		fmt.Fprintf(stderr, "misoku mcp: %v\n", err)
		return 1
	}

	if err := serve(ctx, srv); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "misoku mcp: %v\n", err)
		return 1
	}
	return 0
}

// resolveMCPVault resolves the vault folder using the same priority as the app
// (pickWorkspace), but refuses to create a missing folder.
func resolveMCPVault(flagDir string, cfg config.Config, getwd func() (string, error)) (string, string, error) {
	choice := pickWorkspace(workspaceInput{
		Flag:   flagDir,
		Env:    os.Getenv("MISOKU_WORKSPACE"),
		Config: cfg,
		Getwd:  getwd,
	})
	if choice.Source == notesDirMissing {
		return "", choice.Warning, errors.New(missingNotesMessage(choice.Dir))
	}
	info, err := os.Stat(choice.Dir)
	if err != nil {
		return "", choice.Warning, fmt.Errorf("vault folder %q does not exist: %w", choice.Dir, err)
	}
	if !info.IsDir() {
		return "", choice.Warning, fmt.Errorf("vault path %q is not a directory", choice.Dir)
	}
	return choice.Dir, choice.Warning, nil
}

func mcpRenderFunc(store *core.Store, themeName string) mcpserver.RenderFunc {
	return func(noteID string, cols int) ([][]byte, mcpserver.RenderMeta, error) {
		th, ok := theme.Get(themeName)
		if !ok {
			th = theme.DefaultTheme()
		}
		page, fonts, pal, _, err := headlessPage(store, noteID, cols, th, 0, 0)
		if err != nil {
			return nil, mcpserver.RenderMeta{}, err
		}
		tmpDir, err := os.MkdirTemp("", "misoku-mcp-render-*")
		if err != nil {
			return nil, mcpserver.RenderMeta{}, err
		}
		defer os.RemoveAll(tmpDir)

		tileInfos, err := writeHeadlessTiles(page, fonts, pal, cols, 40, tmpDir)
		if err != nil {
			return nil, mcpserver.RenderMeta{}, err
		}
		tiles := make([][]byte, 0, len(tileInfos))
		for _, ti := range tileInfos {
			b, err := os.ReadFile(ti.Path)
			if err != nil {
				return nil, mcpserver.RenderMeta{}, err
			}
			tiles = append(tiles, b)
		}
		return tiles, mcpserver.RenderMeta{
			TilesTotal:    len(tiles),
			TilesReturned: len(tiles),
		}, nil
	}
}
