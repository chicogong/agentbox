package watcher

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chicogong/agentbox/internal/snapshot"
)

func TestDebouncerCoalescesAndStopsCleanly(t *testing.T) {
	var calls atomic.Int32
	d := NewDebouncer(40*time.Millisecond, func() {
		calls.Add(1)
	})

	for i := 0; i < 5; i++ {
		d.Trigger()
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected debouncer to fire once, got %d", got)
	}

	// Stop before timer fires must suppress callback.
	d.Trigger()
	d.Stop()
	time.Sleep(80 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected no callback after Stop, got %d", got)
	}
}

func TestWatcherAutoSnapshotAndCancel(t *testing.T) {
	ws := t.TempDir()
	baseDir := filepath.Join(t.TempDir(), "snaps")
	engine := snapshot.NewFallbackEngine(baseDir)

	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("v1"), 0644); err != nil {
		t.Fatal(err)
	}

	created := make(chan *snapshot.Snapshot, 4)
	var out bytes.Buffer

	w, err := NewWatcherWithOptions(ws, Options{
		Engine:       engine,
		Debounce:     60 * time.Millisecond,
		MaxSnapshots: 2,
		Output:       &out,
		OnSnapshot: func(s *snapshot.Snapshot) {
			created <- s
		},
	})
	if err != nil {
		t.Fatalf("NewWatcherWithOptions: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- w.Watch(ctx)
	}()

	// Give fsnotify a moment to attach watches.
	time.Sleep(50 * time.Millisecond)

	// Trigger a file write.
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("v2"), 0644); err != nil {
		t.Fatal(err)
	}

	select {
	case snap := <-created:
		if snap.Label != "auto-watch" {
			t.Fatalf("expected auto-watch label, got %q", snap.Label)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for auto snapshot; output=%s", out.String())
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Watch returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Watcher did not exit after context cancellation")
	}
}

func TestWatcherIgnoresNoisyPaths(t *testing.T) {
	ws := t.TempDir()
	w, err := NewWatcher(ws)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		rel    string
		ignore bool
	}{
		{".git/HEAD", true},
		{"node_modules/pkg/index.js", true},
		{".agentbox/tmp", true},
		{"src/.DS_Store", true},
		{"main.go.swp", true},
		{"src/main.go", false},
	}

	for _, tc := range cases {
		got := w.shouldIgnore(filepath.Join(ws, tc.rel))
		if got != tc.ignore {
			t.Errorf("shouldIgnore(%q) = %v, want %v", tc.rel, got, tc.ignore)
		}
	}
}
