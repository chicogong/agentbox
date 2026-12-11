package app

import (
	"errors"
	"flag"
	"fmt"

	"github.com/chicogong/agentbox/internal/snapshot"
)

func (a *App) runSnapshot(args []string) error {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var label string
	var asJSON bool
	fs.StringVar(&label, "label", "", "Optional human-readable snapshot label")
	fs.StringVar(&label, "l", "", "Optional human-readable snapshot label (shorthand)")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(reorderFlags(args, map[string]bool{"-l": true, "--label": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: agentbox snapshot <workspace_dir> [-l label] [--json]")
	}

	snap, err := a.Engine.Create(fs.Arg(0), label)
	if err != nil {
		return fmt.Errorf("snapshot failed: %w", err)
	}
	if asJSON {
		return writeJSON(a.Out, snap)
	}
	fmt.Fprintf(a.Out, "Snapshot created:\n  ID:      %s\n  Label:   %s\n  Backend: %s\n  Files:   %d (%d bytes)\n  Data:    %s\n",
		snap.ID, snap.Label, snap.Backend, snap.FileCount, snap.TotalBytes, snap.DataDir)
	return nil
}

func (a *App) runList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var limit int
	var asJSON bool
	fs.IntVar(&limit, "limit", 0, "Maximum snapshots to display (0 = all)")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(reorderFlags(args, map[string]bool{"--limit": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: agentbox list <workspace_dir> [--limit N] [--json]")
	}

	snaps, err := a.Engine.List(fs.Arg(0))
	if err != nil {
		return err
	}
	if limit > 0 && len(snaps) > limit {
		snaps = snaps[:limit]
	}
	if asJSON {
		return writeJSON(a.Out, snaps)
	}
	if len(snaps) == 0 {
		fmt.Fprintln(a.Out, "No snapshots found for workspace.")
		return nil
	}
	fmt.Fprintf(a.Out, "Snapshots for %s (%d shown):\n", fs.Arg(0), len(snaps))
	for _, s := range snaps {
		fmt.Fprintf(a.Out, "  %s  %-8s  %s  (%d files)  %s\n",
			s.ID, s.Backend, s.CreatedAt.Local().Format("2006-01-02 15:04:05"), s.FileCount, s.Label)
	}
	return nil
}

func (a *App) runDiff(args []string) error {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var asJSON bool
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return fmt.Errorf("usage: agentbox diff <workspace_dir> [snapshot_id|latest] [--json]")
	}
	workspace := fs.Arg(0)
	snapID := "latest"
	if fs.NArg() == 2 {
		snapID = fs.Arg(1)
	}

	snap, err := a.Engine.Get(workspace, snapID)
	if err != nil {
		return err
	}
	diff, err := a.Engine.Diff(snap, workspace)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(a.Out, diff)
	}
	fmt.Fprintf(a.Out, "Diff against %s (%s): +%d added, ~%d modified, -%d deleted\n",
		diff.SnapshotID, diff.SnapshotLabel, diff.Added, diff.Modified, diff.Deleted)
	if len(diff.Entries) == 0 {
		fmt.Fprintln(a.Out, "  (no changes)")
		return nil
	}
	for _, e := range diff.Entries {
		symbol := "~"
		switch e.Type {
		case snapshot.DiffAdded:
			symbol = "+"
		case snapshot.DiffDeleted:
			symbol = "-"
		}
		fmt.Fprintf(a.Out, "  %s %s\n", symbol, e.Path)
	}
	return nil
}

func (a *App) runRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var noBackup bool
	var asJSON bool
	fs.BoolVar(&noBackup, "no-backup", false, "Skip automatic pre-restore safety snapshot")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return fmt.Errorf("usage: agentbox restore <workspace_dir> [snapshot_id|latest] [--no-backup] [--json]")
	}

	workspace := fs.Arg(0)
	snapID := "latest"
	if fs.NArg() == 2 {
		snapID = fs.Arg(1)
	}

	snap, err := a.Engine.Get(workspace, snapID)
	if err != nil {
		return err
	}

	var backupID string
	if !noBackup {
		backup, bErr := a.Engine.Create(workspace, fmt.Sprintf("pre-restore:%s", snap.ID))
		if bErr != nil {
			return fmt.Errorf("create pre-restore safety snapshot: %w", bErr)
		}
		backupID = backup.ID
	}

	if err := a.Engine.Restore(snap, workspace); err != nil {
		return fmt.Errorf("restore failed: %w", err)
	}

	if asJSON {
		return writeJSON(a.Out, map[string]any{
			"restored_snapshot_id": snap.ID,
			"workspace_path":       workspace,
			"safety_backup_id":     backupID,
		})
	}
	fmt.Fprintf(a.Out, "Restored %s to snapshot %s (%s)\n", workspace, snap.ID, snap.Label)
	if backupID != "" {
		fmt.Fprintf(a.Out, "Pre-restore safety snapshot: %s\n", backupID)
	}
	return nil
}

func (a *App) runDelete(args []string) error {
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	if err := fs.Parse(reorderFlags(args, nil)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("usage: agentbox delete <workspace_dir> <snapshot_id>")
	}
	snap, err := a.Engine.Get(fs.Arg(0), fs.Arg(1))
	if err != nil {
		return err
	}
	if err := a.Engine.Delete(snap); err != nil {
		return err
	}
	fmt.Fprintf(a.Out, "Deleted snapshot %s\n", snap.ID)
	return nil
}

func (a *App) runPrune(args []string) error {
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	fs.SetOutput(a.Err)
	var keep int
	var asJSON bool
	fs.IntVar(&keep, "keep", 20, "Number of newest snapshots to keep")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(reorderFlags(args, map[string]bool{"--keep": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: agentbox prune <workspace_dir> [--keep N] [--json]")
	}
	deleted, err := a.Engine.Prune(fs.Arg(0), keep)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(a.Out, map[string]any{
			"deleted_count": len(deleted),
			"kept":          keep,
		})
	}
	fmt.Fprintf(a.Out, "Pruned %d snapshot(s), kept newest %d.\n", len(deleted), keep)
	return nil
}
