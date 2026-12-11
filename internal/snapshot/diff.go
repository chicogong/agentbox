package snapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// DiffChangeType classifies a file-level difference between a snapshot and the current workspace.
type DiffChangeType string

const (
	DiffAdded    DiffChangeType = "added"
	DiffModified DiffChangeType = "modified"
	DiffDeleted  DiffChangeType = "deleted"
)

// DiffEntry describes a single changed file relative to the workspace root.
type DiffEntry struct {
	Path      string         `json:"path"`
	Type      DiffChangeType `json:"type"`
	OldSize   int64          `json:"old_size,omitempty"`
	NewSize   int64          `json:"new_size,omitempty"`
	IsSymlink bool           `json:"is_symlink,omitempty"`
}

// DiffResult summarizes all differences between a snapshot and a workspace directory.
type DiffResult struct {
	SnapshotID    string      `json:"snapshot_id"`
	SnapshotLabel string      `json:"snapshot_label"`
	WorkspacePath string      `json:"workspace_path"`
	Added         int         `json:"added"`
	Modified      int         `json:"modified"`
	Deleted       int         `json:"deleted"`
	Entries       []DiffEntry `json:"entries"`
}

type fileFingerprint struct {
	size      int64
	mode      os.FileMode
	isSymlink bool
	linkTo    string
	hash      string
}

// DiffSnapshot compares the files stored in snap against the current workspaceDir.
// Internal directories (.agentbox and .git) are skipped to keep diffs focused on working files.
func DiffSnapshot(snap *Snapshot, workspaceDir string) (*DiffResult, error) {
	if snap == nil {
		return nil, fmt.Errorf("snapshot is nil")
	}
	dataDir := snap.DataDir
	if dataDir == "" {
		dataDir = filepath.Join(snap.SnapDir, dataDirName)
	}
	absWorkspace, err := normalizeWorkspace(workspaceDir)
	if err != nil {
		return nil, err
	}

	snapFiles, err := scanTree(dataDir)
	if err != nil {
		return nil, fmt.Errorf("scan snapshot %s: %w", snap.ID, err)
	}
	currFiles, err := scanTree(absWorkspace)
	if err != nil {
		return nil, fmt.Errorf("scan workspace %s: %w", absWorkspace, err)
	}

	res := &DiffResult{
		SnapshotID:    snap.ID,
		SnapshotLabel: snap.Label,
		WorkspacePath: absWorkspace,
		Entries:       []DiffEntry{},
	}

	for rel, curr := range currFiles {
		old, exists := snapFiles[rel]
		if !exists {
			res.Added++
			res.Entries = append(res.Entries, DiffEntry{
				Path:      rel,
				Type:      DiffAdded,
				NewSize:   curr.size,
				IsSymlink: curr.isSymlink,
			})
			continue
		}
		if old.isSymlink != curr.isSymlink || old.linkTo != curr.linkTo || old.hash != curr.hash || old.mode.Perm() != curr.mode.Perm() {
			res.Modified++
			res.Entries = append(res.Entries, DiffEntry{
				Path:      rel,
				Type:      DiffModified,
				OldSize:   old.size,
				NewSize:   curr.size,
				IsSymlink: curr.isSymlink,
			})
		}
	}

	for rel, old := range snapFiles {
		if _, exists := currFiles[rel]; !exists {
			res.Deleted++
			res.Entries = append(res.Entries, DiffEntry{
				Path:      rel,
				Type:      DiffDeleted,
				OldSize:   old.size,
				IsSymlink: old.isSymlink,
			})
		}
	}

	sort.Slice(res.Entries, func(i, j int) bool {
		return res.Entries[i].Path < res.Entries[j].Path
	})
	return res, nil
}

func scanTree(root string) (map[string]fileFingerprint, error) {
	files := make(map[string]fileFingerprint)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".agentbox" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)

		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			files[rel] = fileFingerprint{
				mode:      info.Mode(),
				isSymlink: true,
				linkTo:    target,
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		h, err := hashFile(path)
		if err != nil {
			return err
		}
		files[rel] = fileFingerprint{
			size: info.Size(),
			mode: info.Mode(),
			hash: h,
		}
		return nil
	})
	return files, err
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
