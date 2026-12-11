package app

import (
	"errors"
	"flag"
	"fmt"

	"github.com/chicogong/agentbox/internal/hook"
)

func (a *App) runHook(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: agentbox hook <run|config> [flags]")
	}
	switch args[0] {
	case "config":
		return a.runHookConfig(args[1:])
	case "run":
		return a.runHookExec(args[1:])
	default:
		return fmt.Errorf("unknown hook subcommand %q (expected 'run' or 'config')", args[0])
	}
}

func (a *App) runHookConfig(args []string) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var keep int
	fs.IntVar(&keep, "keep", 30, "Retention count for auto snapshots")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"--keep": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	fmt.Fprintln(a.Out, hook.ClaudeSettingsSnippet(keep))
	return nil
}

func (a *App) runHookExec(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var workspace string
	var keep int
	var asJSON bool
	fs.StringVar(&workspace, "workspace", "", "Workspace directory")
	fs.IntVar(&keep, "keep", 30, "Maximum snapshots to retain")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(reorderFlags(args, map[string]bool{"--workspace": true, "--keep": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	res, err := hook.Run(hook.RunOptions{
		Workspace: workspace,
		Keep:      keep,
		Engine:    a.Engine,
		Stdin:     a.In,
	})
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(a.Out, res)
	}
	fmt.Fprintf(a.Out, "snapshot created: %s (%s)\n", res.Snapshot.ID, res.Snapshot.Label)
	return nil
}
