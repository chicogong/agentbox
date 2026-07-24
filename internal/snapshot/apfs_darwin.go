//go:build darwin

package snapshot

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// APFSEngine 使用 macOS APFS clonefile(2) 实现零拷贝物理快照
type APFSEngine struct{}

func (e *APFSEngine) Create(sourceDir, label string) (*Snapshot, error) {
	absSource, err := filepath.Abs(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("abs path error: %w", err)
	}

	snapID := fmt.Sprintf("%d", time.Now().UnixNano())
	baseName := filepath.Base(absSource)
	snapDir := filepath.Join(GetBaseSnapshotDir(), baseName, snapID)

	if err := os.MkdirAll(filepath.Dir(snapDir), 0755); err != nil {
		return nil, fmt.Errorf("create snapshot dir: %w", err)
	}

	// clonefile(2): 毫秒级 APFS CoW，零初始磁盘开销
	if err := unix.Clonefile(absSource, snapDir, 0); err != nil {
		// 回退到递归硬链接降级引擎
		return (&FallbackEngine{}).Create(sourceDir, label)
	}

	if label == "" {
		label = "snapshot-" + snapID[:8]
	}

	snap := &Snapshot{
		ID:        snapID,
		SourceDir: absSource,
		SnapDir:   snapDir,
		CreatedAt: time.Now(),
		Label:     label,
	}

	_ = SaveMetadata(snap)
	return snap, nil
}

func (e *APFSEngine) Restore(snap *Snapshot, targetDir string) error {
	if _, err := os.Stat(snap.SnapDir); err != nil {
		return fmt.Errorf("snapshot directory missing: %w", err)
	}

	if err := os.RemoveAll(targetDir); err != nil {
		return fmt.Errorf("clear target directory: %w", err)
	}

	if err := unix.Clonefile(snap.SnapDir, targetDir, 0); err != nil {
		return fmt.Errorf("clonefile restore failed: %w", err)
	}

	// 恢复后清理恢复目录内的元数据文件避免干扰工作区
	_ = os.Remove(filepath.Join(targetDir, "metadata.json"))
	return nil
}

func (e *APFSEngine) List(sourceDir string) ([]*Snapshot, error) {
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
			meta, err := LoadMetadata(snapPath)
			if err == nil && meta != nil {
				list = append(list, meta)
			} else {
				info, _ := entry.Info()
				list = append(list, &Snapshot{
					ID:        entry.Name(),
					SourceDir: absSource,
					SnapDir:   snapPath,
					CreatedAt: info.ModTime(),
					Label:     "snapshot-" + entry.Name()[:8],
				})
			}
		}
	}

	return list, nil
}

func (e *APFSEngine) Delete(snap *Snapshot) error {
	return os.RemoveAll(snap.SnapDir)
}
