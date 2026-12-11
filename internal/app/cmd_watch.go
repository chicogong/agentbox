package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/chicogong/agentbox/internal/watcher"
)

func (a *App) runWatch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var debounce time.Duration
	var keep int
	fs.DurationVar(&debounce, "debounce", 200*time.Millisecond, "Debounce quiet window before taking snapshot")
	fs.IntVar(&keep, "keep", 50, "Maximum snapshots to retain (0 = unlimited)")

	if err := fs.Parse(reorderFlags(args, map[string]bool{"--debounce": true, "--keep": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: agentbox watch <workspace_dir> [--debounce 200ms] [--keep 50]")
	}

	w, err := watcher.NewWatcherWithOptions(fs.Arg(0), watcher.Options{
		Engine:       a.Engine,
		Debounce:     debounce,
		MaxSnapshots: keep,
		Output:       a.Out,
	})
	if err != nil {
		return err
	}
	return w.Watch(ctx)
}
