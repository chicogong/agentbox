package watcher

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chicogong/agentbox/internal/snapshot"
	"github.com/fsnotify/fsnotify"
)

// Options configures a workspace Watcher.
type Options struct {
	Engine       snapshot.Engine
	Debounce     time.Duration
	MaxSnapshots int
	Output       io.Writer
	OnSnapshot   func(*snapshot.Snapshot)
}

// Watcher monitors a workspace directory and creates debounced snapshots on file mutations.
type Watcher struct {
	workspace    string
	engine       snapshot.Engine
	debounce     time.Duration
	maxSnapshots int
	out          io.Writer
	onSnapshot   func(*snapshot.Snapshot)
}

var ignoredDirs = map[string]struct{}{
	".git":         {},
	".agentbox":    {},
	"node_modules": {},
	"vendor":       {},
	".venv":        {},
	"__pycache__":  {},
	"target":       {},
	"dist":         {},
	"build":        {},
	".next":        {},
}

// NewWatcher creates a Watcher with default options for workspace.
func NewWatcher(workspace string) (*Watcher, error) {
	return NewWatcherWithOptions(workspace, Options{})
}

// NewWatcherWithOptions creates a Watcher with custom engine, debounce window, and retention settings.
func NewWatcherWithOptions(workspace string, opts Options) (*Watcher, error) {
	abs, err := filepath.Abs(workspace)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("workspace is not a readable directory: %s", abs)
	}

	engine := opts.Engine
	if engine == nil {
		engine = snapshot.New()
	}
	debounce := opts.Debounce
	if debounce <= 0 {
		debounce = 200 * time.Millisecond
	}
	out := opts.Output
	if out == nil {
		out = os.Stdout
	}

	return &Watcher{
		workspace:    abs,
		engine:       engine,
		debounce:     debounce,
		maxSnapshots: opts.MaxSnapshots,
		out:          out,
		onSnapshot:   opts.OnSnapshot,
	}, nil
}

// Watch starts watching the workspace until ctx is canceled.
func (w *Watcher) Watch(ctx context.Context) error {
	fsWatcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create fsnotify watcher: %w", err)
	}
	defer fsWatcher.Close()

	debouncer := NewDebouncer(w.debounce, func() {
		snap, err := w.engine.Create(w.workspace, "auto-watch")
		if err != nil {
			fmt.Fprintf(w.out, "auto-snapshot error: %v\n", err)
			return
		}
		fmt.Fprintf(w.out, "auto-snapshot created: %s (id=%s, backend=%s)\n", snap.Label, snap.ID, snap.Backend)
		if w.maxSnapshots > 0 {
			if _, pruneErr := w.engine.Prune(w.workspace, w.maxSnapshots); pruneErr != nil {
				fmt.Fprintf(w.out, "auto-prune warning: %v\n", pruneErr)
			}
		}
		if w.onSnapshot != nil {
			w.onSnapshot(snap)
		}
	})
	defer debouncer.Stop()

	if err := w.addDirRecursive(fsWatcher, w.workspace); err != nil {
		return fmt.Errorf("walk workspace for watching: %w", err)
	}

	fmt.Fprintf(w.out, "watching %s (debounce=%s)\n", w.workspace, w.debounce)

	for {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-fsWatcher.Events:
			if !ok {
				return nil
			}
			if w.shouldIgnore(event.Name) {
				continue
			}
			// Dynamically watch newly created subdirectories.
			if event.Has(fsnotify.Create) {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = w.addDirRecursive(fsWatcher, event.Name)
				}
			}
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
				debouncer.Trigger()
			}
		case err, ok := <-fsWatcher.Errors:
			if !ok {
				return nil
			}
			fmt.Fprintf(w.out, "watcher error: %v\n", err)
		}
	}
}

func (w *Watcher) addDirRecursive(fsWatcher *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != w.workspace {
			if _, ignored := ignoredDirs[d.Name()]; ignored {
				return filepath.SkipDir
			}
		}
		return fsWatcher.Add(path)
	})
}

func (w *Watcher) shouldIgnore(path string) bool {
	rel, err := filepath.Rel(w.workspace, path)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, p := range parts {
		if _, ignored := ignoredDirs[p]; ignored {
			return true
		}
	}
	base := filepath.Base(path)
	if base == ".DS_Store" || strings.HasSuffix(base, ".swp") || strings.HasSuffix(base, ".tmp") || strings.HasSuffix(base, "~") {
		return true
	}
	return false
}
