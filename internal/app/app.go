package app

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/chicogong/agentbox/internal/mcp"
	"github.com/chicogong/agentbox/internal/snapshot"
)

// App encapsulates command-line dependencies for clean execution and unit testing.
type App struct {
	Engine  snapshot.Engine
	In      io.Reader
	Out     io.Writer
	Err     io.Writer
	Version string
}

// NewDefaultApp returns an App wired to the default platform engine and stdio.
func NewDefaultApp() *App {
	return &App{
		Engine:  snapshot.New(),
		In:      os.Stdin,
		Out:     os.Stdout,
		Err:     os.Stderr,
		Version: Version,
	}
}

// Run executes the command specified by args (excluding argv[0]).
func (a *App) Run(ctx context.Context, args []string) error {
	if a.Engine == nil {
		a.Engine = snapshot.New()
	}
	if a.In == nil {
		a.In = os.Stdin
	}
	if a.Out == nil {
		a.Out = os.Stdout
	}
	if a.Err == nil {
		a.Err = os.Stderr
	}
	if a.Version == "" {
		a.Version = Version
	}

	if len(args) == 0 {
		a.printRootHelp()
		return nil
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help", "help":
		a.printRootHelp()
		return nil
	case "version", "-v", "--version":
		fmt.Fprintf(a.Out, "agentbox %s\n", a.Version)
		return nil
	case "snapshot", "create":
		return a.runSnapshot(rest)
	case "list", "ls":
		return a.runList(rest)
	case "diff":
		return a.runDiff(rest)
	case "restore":
		return a.runRestore(rest)
	case "delete", "rm":
		return a.runDelete(rest)
	case "prune":
		return a.runPrune(rest)
	case "watch":
		return a.runWatch(ctx, rest)
	case "mcp":
		return mcp.NewServer(a.Engine, a.Version).Serve(ctx, a.In, a.Out)
	case "hook":
		return a.runHook(rest)
	default:
		return fmt.Errorf("unknown command %q (run 'agentbox --help' for usage)", cmd)
	}
}

func (a *App) printRootHelp() {
	fmt.Fprintf(a.Out, `AgentBox %s — Local APFS CoW Snapshot & MCP Safety Engine for AI Coding Agents

Usage:
  agentbox <command> [flags] [arguments]

Commands:
  snapshot <dir> [-l label] [--json]        Create a CoW workspace snapshot (alias: create)
  list <dir> [--limit N] [--json]           List snapshots for a workspace (alias: ls)
  diff <dir> [id|latest] [--json]           Show file changes since a snapshot (default: latest)
  restore <dir> [id|latest] [--no-backup]   Atomically restore a workspace to a snapshot
  delete <dir> <id>                         Delete a snapshot by ID or unique prefix (alias: rm)
  prune <dir> [--keep N] [--json]           Keep newest N snapshots and delete older ones
  watch <dir> [--debounce 200ms] [--keep N] Auto-snapshot workspace on file changes
  mcp                                       Run MCP JSON-RPC 2.0 server over stdio
  hook <run|config>                         Claude Code / Cursor PreToolUse hook integration
  version                                   Print version information

Environment:
  AGENTBOX_HOME   Override snapshot storage root (default: ~/.agentbox)
`, a.Version)
}
