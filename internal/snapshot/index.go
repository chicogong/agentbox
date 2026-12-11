package snapshot

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// SaveMetadata atomically writes snapshot metadata to <snapDir>/meta.json
// (outside the cloned workspace payload in <snapDir>/data).
func SaveMetadata(snap *Snapshot) error {
	if snap == nil || snap.SnapDir == "" {
		return fmt.Errorf("invalid snapshot metadata: missing snap_dir")
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal snapshot metadata: %w", err)
	}
	metaPath := filepath.Join(snap.SnapDir, metadataFilename)
	tmpPath := metaPath + ".tmp." + randomHex(4)
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("write temp metadata: %w", err)
	}
	if err := os.Rename(tmpPath, metaPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("commit metadata file: %w", err)
	}
	return nil
}

// LoadMetadata loads snapshot metadata from <snapDir>/meta.json.
func LoadMetadata(snapDir string) (*Snapshot, error) {
	metaPath := filepath.Join(snapDir, metadataFilename)
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("parse metadata %s: %w", metaPath, err)
	}
	return &snap, nil
}
