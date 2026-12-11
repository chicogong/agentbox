package snapshot

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FallbackEngine implements workspace snapshots via high-fidelity directory copying
// (preserving permissions and symlinks) for non-APFS volumes and non-macOS systems.
type FallbackEngine struct {
	baseDir string
}

// NewFallbackEngine creates a fallback snapshot engine storing snapshots under baseDir.
func NewFallbackEngine(baseDir string) *FallbackEngine {
	if baseDir == "" {
		baseDir = DefaultBaseDir()
	}
	return &FallbackEngine{baseDir: baseDir}
}

// Create creates a full copy snapshot of sourceDir.
func (e *FallbackEngine) Create(sourceDir string, label string) (*Snapshot, error) {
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
	if err := copyDir(absSource, dataDir); err != nil {
		_ = os.RemoveAll(snapDir)
		return nil, fmt.Errorf("fallback copy failed: %w", err)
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
		Backend:       "fallback",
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

// Restore atomically restores targetDir from snap using a sibling staging directory.
func (e *FallbackEngine) Restore(snap *Snapshot, targetDir string) error {
	dataDir, absTarget, err := validateRestoreTarget(snap, targetDir)
	if err != nil {
		return err
	}

	parent := filepath.Dir(absTarget)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return fmt.Errorf("ensure target parent directory: %w", err)
	}

	stagingDir := filepath.Join(parent, ".agentbox-restore-"+randomHex(6))
	if err := copyDir(dataDir, stagingDir); err != nil {
		_ = os.RemoveAll(stagingDir)
		return fmt.Errorf("restore staging copy failed: %w", err)
	}

	if err := atomicSwapDir(stagingDir, absTarget); err != nil {
		_ = os.RemoveAll(stagingDir)
		return err
	}
	return nil
}

// Get resolves a snapshot by exact ID, unique ID prefix, or "latest".
func (e *FallbackEngine) Get(sourceDir string, idOrPrefix string) (*Snapshot, error) {
	return resolveGet(e, sourceDir, idOrPrefix)
}

// List lists all snapshots for sourceDir sorted newest-first.
func (e *FallbackEngine) List(sourceDir string) ([]*Snapshot, error) {
	return resolveList(e.baseDir, sourceDir)
}

// Delete removes a snapshot and its metadata from disk.
func (e *FallbackEngine) Delete(snap *Snapshot) error {
	if snap == nil || snap.SnapDir == "" {
		return fmt.Errorf("invalid snapshot")
	}
	return os.RemoveAll(snap.SnapDir)
}

// Prune deletes older snapshots for sourceDir, keeping only the newest keep snapshots.
func (e *FallbackEngine) Prune(sourceDir string, keep int) ([]*Snapshot, error) {
	return resolvePrune(e, sourceDir, keep)
}

// Diff compares snap against workspaceDir.
func (e *FallbackEngine) Diff(snap *Snapshot, workspaceDir string) (*DiffResult, error) {
	return DiffSnapshot(snap, workspaceDir)
}

func inferTrigger(label string) string {
	switch {
	case strings.HasPrefix(label, "hook:"):
		return TriggerHook
	case strings.HasPrefix(label, "auto-watch"):
		return TriggerWatch
	case strings.HasPrefix(label, "pre-restore"):
		return TriggerPreRestore
	case strings.HasPrefix(label, "mcp:"):
		return TriggerMCP
	default:
		return DefaultTriggerManual
	}
}

// copyDir recursively copies src into dst while preserving file permissions and symlinks.
func copyDir(src, dst string) error {
	srcInfo, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, srcInfo.Mode().Perm()); err != nil {
		return err
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.Name() == ".agentbox" {
			continue
		}
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())

		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}

		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			if err := os.Symlink(target, dstPath); err != nil {
				return err
			}
		case info.IsDir():
			if err := copyDir(srcPath, dstPath); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copyFile(srcPath, dstPath, info.Mode().Perm()); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
