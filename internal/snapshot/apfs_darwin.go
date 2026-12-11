//go:build darwin

package snapshot

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// APFSEngine implements zero-copy Copy-on-Write (CoW) workspace snapshots
// using the macOS APFS clonefile(2) syscall, with automatic fallback to
// high-fidelity copying when source and snapshot storage span different volumes
// or a non-APFS filesystem.
type APFSEngine struct {
	baseDir string
}

// NewAPFSEngine creates an APFS snapshot engine storing snapshots under baseDir.
func NewAPFSEngine(baseDir string) *APFSEngine {
	if baseDir == "" {
		baseDir = DefaultBaseDir()
	}
	return &APFSEngine{baseDir: baseDir}
}

// Create creates a zero-copy APFS snapshot of sourceDir.
func (e *APFSEngine) Create(sourceDir string, label string) (*Snapshot, error) {
	absSource, err := normalizeWorkspace(sourceDir)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	snapID := generateSnapID(now)
	snapDir := filepath.Join(e.baseDir, workspaceBucket(absSource), snapID)
	dataDir := filepath.Join(snapDir, dataDirName)

	if err := os.MkdirAll(snapDir, 0755); err != nil {
		return nil, fmt.Errorf("create snapshot directory: %w", err)
	}

	backend := "apfs"
	if err := unix.Clonefile(absSource, dataDir, 0); err != nil {
		if isClonefileUnsupported(err) {
			backend = "fallback"
			if copyErr := copyDir(absSource, dataDir); copyErr != nil {
				_ = os.RemoveAll(snapDir)
				return nil, fmt.Errorf("apfs clonefile unsupported (%v) and fallback copy failed: %w", err, copyErr)
			}
		} else {
			_ = os.RemoveAll(snapDir)
			return nil, fmt.Errorf("apfs clonefile failed: %w", err)
		}
	}

	if label == "" {
		label = fmt.Sprintf("auto-%s", now.Format("15:04:05"))
	}

	fileCount, totalBytes := measureDir(dataDir)
	snap := &Snapshot{
		ID:            snapID,
		WorkspacePath: absSource,
		SnapDir:       snapDir,
		DataDir:       dataDir,
		Label:         label,
		Trigger:       inferTrigger(label),
		Backend:       backend,
		CreatedAt:     now,
		FileCount:     fileCount,
		TotalBytes:    totalBytes,
	}

	if err := SaveMetadata(snap); err != nil {
		_ = os.RemoveAll(snapDir)
		return nil, fmt.Errorf("save snapshot metadata: %w", err)
	}
	return snap, nil
}

// Restore atomically restores targetDir from snap without risking data loss on failure.
func (e *APFSEngine) Restore(snap *Snapshot, targetDir string) error {
	dataDir, absTarget, err := validateRestoreTarget(snap, targetDir)
	if err != nil {
		return err
	}

	parent := filepath.Dir(absTarget)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return fmt.Errorf("ensure target parent directory: %w", err)
	}

	stagingDir := filepath.Join(parent, ".agentbox-restore-"+randomHex(6))
	if err := unix.Clonefile(dataDir, stagingDir, 0); err != nil {
		if isClonefileUnsupported(err) {
			if copyErr := copyDir(dataDir, stagingDir); copyErr != nil {
				_ = os.RemoveAll(stagingDir)
				return fmt.Errorf("restore staging copy failed: %w", copyErr)
			}
		} else {
			_ = os.RemoveAll(stagingDir)
			return fmt.Errorf("restore apfs clonefile failed: %w", err)
		}
	}

	if err := atomicSwapDir(stagingDir, absTarget); err != nil {
		_ = os.RemoveAll(stagingDir)
		return err
	}
	return nil
}

// Get resolves a snapshot by exact ID, unique ID prefix, or "latest".
func (e *APFSEngine) Get(sourceDir string, idOrPrefix string) (*Snapshot, error) {
	return resolveGet(e, sourceDir, idOrPrefix)
}

// List lists all snapshots for sourceDir sorted newest-first.
func (e *APFSEngine) List(sourceDir string) ([]*Snapshot, error) {
	return resolveList(e.baseDir, sourceDir)
}

// Delete removes a snapshot and its metadata from disk.
func (e *APFSEngine) Delete(snap *Snapshot) error {
	if snap == nil || snap.SnapDir == "" {
		return fmt.Errorf("invalid snapshot")
	}
	return os.RemoveAll(snap.SnapDir)
}

// Prune deletes older snapshots for sourceDir, keeping only the newest keep snapshots.
func (e *APFSEngine) Prune(sourceDir string, keep int) ([]*Snapshot, error) {
	return resolvePrune(e, sourceDir, keep)
}

// Diff compares snap against workspaceDir.
func (e *APFSEngine) Diff(snap *Snapshot, workspaceDir string) (*DiffResult, error) {
	return DiffSnapshot(snap, workspaceDir)
}

func isClonefileUnsupported(err error) bool {
	return errors.Is(err, unix.ENOTSUP) ||
		errors.Is(err, unix.EOPNOTSUPP) ||
		errors.Is(err, unix.EXDEV) ||
		errors.Is(err, unix.EINVAL)
}
