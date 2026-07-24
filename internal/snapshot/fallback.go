package snapshot

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// FallbackEngine 适用于非 APFS 或 Linux/Windows 平台的物理复制降级引擎
type FallbackEngine struct{}

func (e *FallbackEngine) Create(sourceDir, label string) (*Snapshot, error) {
	absSource, err := filepath.Abs(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("abs path error: %w", err)
	}

	snapID := fmt.Sprintf("%d", time.Now().UnixNano())
	baseName := filepath.Base(absSource)
	snapDir := filepath.Join(GetBaseSnapshotDir(), baseName, snapID)

	if err := copyDir(absSource, snapDir); err != nil {
		return nil, fmt.Errorf("fallback copy failed: %w", err)
	}

	if label == "" {
		label = "snapshot-" + snapID[:8]
	}

	return &Snapshot{
		ID:        snapID,
		SourceDir: absSource,
		SnapDir:   snapDir,
		CreatedAt: time.Now(),
		Label:     label,
	}, nil
}

func (e *FallbackEngine) Restore(snap *Snapshot, targetDir string) error {
	if _, err := os.Stat(snap.SnapDir); err != nil {
		return fmt.Errorf("snapshot dir missing: %w", err)
	}

	if err := os.RemoveAll(targetDir); err != nil {
		return fmt.Errorf("clear target dir: %w", err)
	}

	return copyDir(snap.SnapDir, targetDir)
}

func (e *FallbackEngine) List(sourceDir string) ([]*Snapshot, error) {
	absSource, err := filepath.Abs(sourceDir)
	if err != nil {
		return nil, err
	}

	baseName := filepath.Base(absSource)
	targetParent := filepath.Join(GetBaseSnapshotDir(), baseName)

	entries, err := os.ReadDir(targetParent)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Snapshot{}, nil
		}
		return nil, err
	}

	var list []*Snapshot
	for _, entry := range entries {
		if entry.IsDir() {
			snapPath := filepath.Join(targetParent, entry.Name())
			info, err := entry.Info()
			if err != nil {
				continue
			}
			list = append(list, &Snapshot{
				ID:        entry.Name(),
				SourceDir: absSource,
				SnapDir:   snapPath,
				CreatedAt: info.ModTime(),
				Label:     "snapshot-" + entry.Name()[:8],
			})
		}
	}

	return list, nil
}

func (e *FallbackEngine) Delete(snap *Snapshot) error {
	return os.RemoveAll(snap.SnapDir)
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		targetPath := filepath.Join(dst, relPath)

		if info.IsDir() {
			return os.MkdirAll(targetPath, info.Mode())
		}

		return copyFile(path, targetPath)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err = io.Copy(out, in); err != nil {
		return err
	}

	return nil
}
