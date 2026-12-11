package snapshot

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func setupTestWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ws := filepath.Join(dir, "my-project")
	if err := os.MkdirAll(filepath.Join(ws, "src"), 0755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte("package main\nfunc main() {}\n"), 0644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	// Deliberately create a user file named metadata.json to ensure AgentBox never clobbers or deletes it.
	if err := os.WriteFile(filepath.Join(ws, "metadata.json"), []byte(`{"user_owned":true}`), 0644); err != nil {
		t.Fatalf("write metadata.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "src", "script.sh"), []byte("#!/bin/sh\necho hi\n"), 0755); err != nil {
		t.Fatalf("write script.sh: %v", err)
	}
	if err := os.Symlink("main.go", filepath.Join(ws, "main_link.go")); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	return ws
}

func runEngineLifecycleSuite(t *testing.T, name string, makeEngine func(baseDir string) Engine) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		baseDir := filepath.Join(t.TempDir(), "snapshots")
		engine := makeEngine(baseDir)
		ws := setupTestWorkspace(t)

		// 1. Create snapshot
		snap1, err := engine.Create(ws, "initial-clean")
		if err != nil {
			t.Fatalf("Create snap1 failed: %v", err)
		}
		if snap1.Label != "initial-clean" {
			t.Fatalf("expected label initial-clean, got %q", snap1.Label)
		}
		if snap1.FileCount != 4 {
			t.Fatalf("expected 4 files (3 regular + 1 symlink), got %d", snap1.FileCount)
		}

		// Verify user's metadata.json inside snap1.DataDir was NOT overwritten by AgentBox metadata.
		gotUserMeta, err := os.ReadFile(filepath.Join(snap1.DataDir, "metadata.json"))
		if err != nil {
			t.Fatalf("read user metadata.json in snapshot: %v", err)
		}
		if string(gotUserMeta) != `{"user_owned":true}` {
			t.Fatalf("user metadata.json was corrupted: %s", string(gotUserMeta))
		}

		// 2. Mutate workspace: modify, add, delete
		if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte("package main\n// broken by agent\n"), 0644); err != nil {
			t.Fatalf("modify main.go: %v", err)
		}
		if err := os.WriteFile(filepath.Join(ws, "junk.tmp"), []byte("unexpected"), 0644); err != nil {
			t.Fatalf("write junk.tmp: %v", err)
		}
		if err := os.Remove(filepath.Join(ws, "src", "script.sh")); err != nil {
			t.Fatalf("remove script.sh: %v", err)
		}

		// 3. Diff should accurately report +1 added, ~1 modified, -1 deleted
		diff, err := engine.Diff(snap1, ws)
		if err != nil {
			t.Fatalf("Diff failed: %v", err)
		}
		if diff.Added != 1 || diff.Modified != 1 || diff.Deleted != 1 {
			t.Fatalf("unexpected diff counts: +%d ~%d -%d (entries=%+v)", diff.Added, diff.Modified, diff.Deleted, diff.Entries)
		}

		// 4. Create second snapshot (wait briefly so timestamp orders strictly)
		time.Sleep(5 * time.Millisecond)
		snap2, err := engine.Create(ws, "after-mutation")
		if err != nil {
			t.Fatalf("Create snap2 failed: %v", err)
		}

		// 5. List must be sorted newest-first
		snaps, err := engine.List(ws)
		if err != nil {
			t.Fatalf("List failed: %v", err)
		}
		if len(snaps) != 2 {
			t.Fatalf("expected 2 snapshots, got %d", len(snaps))
		}
		if snaps[0].ID != snap2.ID || snaps[1].ID != snap1.ID {
			t.Fatalf("expected newest-first order [%s, %s], got [%s, %s]", snap2.ID, snap1.ID, snaps[0].ID, snaps[1].ID)
		}

		// 6. Get supports "latest", exact ID, and unique prefix
		latest, err := engine.Get(ws, "latest")
		if err != nil || latest.ID != snap2.ID {
			t.Fatalf("Get latest expected %s, got %+v (err=%v)", snap2.ID, latest, err)
		}
		byExact, err := engine.Get(ws, snap1.ID)
		if err != nil || byExact.ID != snap1.ID {
			t.Fatalf("Get exact expected %s, got %+v (err=%v)", snap1.ID, byExact, err)
		}
		if _, err := engine.Get(ws, "does-not-exist"); !errors.Is(err, ErrSnapshotNotFound) {
			t.Fatalf("expected ErrSnapshotNotFound, got %v", err)
		}

		// 7. Restore to snap1 must restore main.go, script.sh (with +x), symlink, and user metadata.json, and remove junk.tmp
		if err := engine.Restore(snap1, ws); err != nil {
			t.Fatalf("Restore failed: %v", err)
		}
		restoredMain, err := os.ReadFile(filepath.Join(ws, "main.go"))
		if err != nil || string(restoredMain) != "package main\nfunc main() {}\n" {
			t.Fatalf("main.go not restored: %q (err=%v)", string(restoredMain), err)
		}
		restoredMeta, err := os.ReadFile(filepath.Join(ws, "metadata.json"))
		if err != nil || string(restoredMeta) != `{"user_owned":true}` {
			t.Fatalf("user metadata.json missing or altered after restore: %q (err=%v)", string(restoredMeta), err)
		}
		if _, err := os.Stat(filepath.Join(ws, "junk.tmp")); !os.IsNotExist(err) {
			t.Fatalf("junk.tmp should be removed after restore")
		}
		scriptInfo, err := os.Stat(filepath.Join(ws, "src", "script.sh"))
		if err != nil {
			t.Fatalf("script.sh missing after restore: %v", err)
		}
		if scriptInfo.Mode().Perm()&0111 == 0 {
			t.Fatalf("script.sh executable bit not preserved: %v", scriptInfo.Mode().Perm())
		}
		linkTarget, err := os.Readlink(filepath.Join(ws, "main_link.go"))
		if err != nil || linkTarget != "main.go" {
			t.Fatalf("symlink not preserved: target=%q err=%v", linkTarget, err)
		}

		// Diff after restore should be clean
		cleanDiff, err := engine.Diff(snap1, ws)
		if err != nil {
			t.Fatalf("Diff after restore failed: %v", err)
		}
		if len(cleanDiff.Entries) != 0 {
			t.Fatalf("expected 0 diff entries after restore, got %+v", cleanDiff.Entries)
		}

		// 8. Prune keeps newest 1 snapshot
		deleted, err := engine.Prune(ws, 1)
		if err != nil {
			t.Fatalf("Prune failed: %v", err)
		}
		if len(deleted) != 1 || deleted[0].ID != snap1.ID {
			t.Fatalf("expected snap1 to be pruned, got %+v", deleted)
		}
		remaining, err := engine.List(ws)
		if err != nil || len(remaining) != 1 || remaining[0].ID != snap2.ID {
			t.Fatalf("expected only snap2 remaining, got %+v (err=%v)", remaining, err)
		}

		// 9. Delete remaining snapshot
		if err := engine.Delete(snap2); err != nil {
			t.Fatalf("Delete failed: %v", err)
		}
		empty, err := engine.List(ws)
		if err != nil || len(empty) != 0 {
			t.Fatalf("expected 0 snapshots after delete, got %d (err=%v)", len(empty), err)
		}
	})
}

func TestFallbackEngineLifecycle(t *testing.T) {
	runEngineLifecycleSuite(t, "fallback", func(baseDir string) Engine {
		return NewFallbackEngine(baseDir)
	})
}

func TestAPFSEngineLifecycle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("APFS test runs on macOS only")
	}
	runEngineLifecycleSuite(t, "apfs", func(baseDir string) Engine {
		return NewAPFSEngine(baseDir)
	})
}

func TestWorkspaceBucketNoCollision(t *testing.T) {
	baseDir := filepath.Join(t.TempDir(), "snapshots")
	engine := NewFallbackEngine(baseDir)

	root := t.TempDir()
	wsA := filepath.Join(root, "team-a", "app")
	wsB := filepath.Join(root, "team-b", "app")
	if err := os.MkdirAll(wsA, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wsB, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(wsA, "id.txt"), []byte("A"), 0644)
	_ = os.WriteFile(filepath.Join(wsB, "id.txt"), []byte("B"), 0644)

	if _, err := engine.Create(wsA, "from-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Create(wsB, "from-b"); err != nil {
		t.Fatal(err)
	}

	listA, err := engine.List(wsA)
	if err != nil || len(listA) != 1 || listA[0].Label != "from-a" {
		t.Fatalf("workspace A snapshots polluted: %+v (err=%v)", listA, err)
	}
	listB, err := engine.List(wsB)
	if err != nil || len(listB) != 1 || listB[0].Label != "from-b" {
		t.Fatalf("workspace B snapshots polluted: %+v (err=%v)", listB, err)
	}
}

func TestListIgnoresCorruptAndShortEntries(t *testing.T) {
	baseDir := filepath.Join(t.TempDir(), "snapshots")
	engine := NewFallbackEngine(baseDir)
	ws := setupTestWorkspace(t)

	snap, err := engine.Create(ws, "valid")
	if err != nil {
		t.Fatal(err)
	}
	bucketDir := filepath.Dir(snap.SnapDir)
	// Create a short directory name (< 8 chars) and a stray file to ensure List never panics.
	if err := os.MkdirAll(filepath.Join(bucketDir, "ab"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bucketDir, "junk"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	snaps, err := engine.List(ws)
	if err != nil {
		t.Fatalf("List failed with stray entries: %v", err)
	}
	if len(snaps) != 1 || snaps[0].ID != snap.ID {
		t.Fatalf("expected 1 valid snapshot, got %+v", snaps)
	}
}

func TestRestoreRejectsUnsafeTargets(t *testing.T) {
	baseDir := filepath.Join(t.TempDir(), "snapshots")
	engine := NewFallbackEngine(baseDir)
	ws := setupTestWorkspace(t)

	snap, err := engine.Create(ws, "safe")
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Restore(snap, "/"); !errors.Is(err, ErrInvalidWorkspace) {
		t.Fatalf("expected ErrInvalidWorkspace for root restore, got %v", err)
	}
	if err := engine.Restore(snap, snap.SnapDir); !errors.Is(err, ErrInvalidWorkspace) {
		t.Fatalf("expected ErrInvalidWorkspace for overlapping restore target, got %v", err)
	}
}
