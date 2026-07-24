package snapshot

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// SaveMetadata 保存快照元数据到快照子目录中的 metadata.json
func SaveMetadata(snap *Snapshot) error {
	metaFile := filepath.Join(snap.SnapDir, "metadata.json")
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(metaFile, data, 0644)
}

// LoadMetadata 从快照子目录读取 metadata.json
func LoadMetadata(snapDir string) (*Snapshot, error) {
	metaFile := filepath.Join(snapDir, "metadata.json")
	data, err := os.ReadFile(metaFile)
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}
