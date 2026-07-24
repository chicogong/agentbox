package snapshot

import (
	"fmt"
	"os"
	"runtime"
	"time"
)

// Snapshot 表示一个工作区快照
type Snapshot struct {
	ID        string    `json:"id"`
	SourceDir string    `json:"source_dir"`
	SnapDir   string    `json:"snap_dir"`
	CreatedAt time.Time `json:"created_at"`
	Label     string    `json:"label"`
}

// Engine 快照引擎接口
type Engine interface {
	Create(sourceDir, label string) (*Snapshot, error)
	Restore(snap *Snapshot, targetDir string) error
	List(sourceDir string) ([]*Snapshot, error)
	Delete(snap *Snapshot) error
}

// New 根据当前操作系统自动选择最优快照引擎
func New() Engine {
	switch runtime.GOOS {
	case "darwin":
		return &APFSEngine{}
	default:
		return &FallbackEngine{}
	}
}

// GetBaseSnapshotDir 获取快照存储主目录
func GetBaseSnapshotDir() string {
	base := os.Getenv("AGENTBOX_SNAPSHOT_DIR")
	if base != "" {
		return base
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	return fmt.Sprintf("%s/.agentbox/snapshots", home)
}
