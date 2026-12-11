package snapshot

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// DefaultTriggerManual marks user-initiated snapshots.
	DefaultTriggerManual = "manual"
	// TriggerWatch marks snapshots created by the filesystem watcher.
	TriggerWatch = "watch"
	// TriggerHook marks snapshots created by an AI agent PreToolUse hook.
	TriggerHook = "hook"
	// TriggerMCP marks snapshots created through the MCP server.
	TriggerMCP = "mcp"
	// TriggerPreRestore marks automatic safety snapshots taken right before restore.
	TriggerPreRestore = "pre-restore"

	metadataFilename = "meta.json"
	dataDirName      = "data"
)

var (
	// ErrSnapshotNotFound is returned when a snapshot ID or prefix cannot be resolved.
	ErrSnapshotNotFound = errors.New("snapshot not found")
	// ErrAmbiguousSnapshot is returned when a snapshot ID prefix matches multiple snapshots.
	ErrAmbiguousSnapshot = errors.New("ambiguous snapshot ID prefix")
	// ErrInvalidWorkspace is returned when a workspace path is empty, invalid, or unsafe.
	ErrInvalidWorkspace = errors.New("invalid workspace directory")
)

// Snapshot represents an immutable workspace snapshot stored by AgentBox.
type Snapshot struct {
	ID            string    `json:"id"`
	WorkspacePath string    `json:"workspace_path"`
	SnapDir       string    `json:"snap_dir"`
	DataDir       string    `json:"data_dir"`
	Label         string    `json:"label"`
	Trigger       string    `json:"trigger,omitempty"`
	Backend       string    `json:"backend"`
	CreatedAt     time.Time `json:"created_at"`
	FileCount     int       `json:"file_count"`
	TotalBytes    int64     `json:"total_bytes"`
}

// Engine defines the workspace snapshot lifecycle operations.
type Engine interface {
	Create(sourceDir string, label string) (*Snapshot, error)
	Restore(snap *Snapshot, targetDir string) error
	Get(sourceDir string, idOrPrefix string) (*Snapshot, error)
	List(sourceDir string) ([]*Snapshot, error)
	Delete(snap *Snapshot) error
	Prune(sourceDir string, keep int) ([]*Snapshot, error)
	Diff(snap *Snapshot, workspaceDir string) (*DiffResult, error)
}

// DefaultBaseDir resolves the root directory where AgentBox stores snapshots.
// It honors AGENTBOX_HOME if set, otherwise defaults to ~/.agentbox/snapshots.
func DefaultBaseDir() string {
	if custom := strings.TrimSpace(os.Getenv("AGENTBOX_HOME")); custom != "" {
		return filepath.Join(custom, "snapshots")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), ".agentbox", "snapshots")
	}
	return filepath.Join(home, ".agentbox", "snapshots")
}

// New returns the best available snapshot engine for the current platform
// using DefaultBaseDir.
func New() Engine {
	return NewWithBaseDir(DefaultBaseDir())
}

// NewWithBaseDir returns the best available snapshot engine rooted at baseDir.
func NewWithBaseDir(baseDir string) Engine {
	if runtime.GOOS == "darwin" {
		return NewAPFSEngine(baseDir)
	}
	return NewFallbackEngine(baseDir)
}

// normalizeWorkspace resolves sourceDir to an absolute, cleaned path and verifies it is an existing directory.
func normalizeWorkspace(sourceDir string) (string, error) {
	if strings.TrimSpace(sourceDir) == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalidWorkspace)
	}
	abs, err := filepath.Abs(sourceDir)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidWorkspace, err)
	}
	abs = filepath.Clean(abs)
	if abs == string(filepath.Separator) {
		return "", fmt.Errorf("%w: refusing to operate on filesystem root", ErrInvalidWorkspace)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidWorkspace, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: %s is not a directory", ErrInvalidWorkspace, abs)
	}
	return abs, nil
}

// workspaceBucket returns a collision-free storage directory name for a workspace path:
// <sanitized-basename>-<sha256-8hex>.
func workspaceBucket(absSource string) string {
	base := filepath.Base(absSource)
	var b strings.Builder
	for _, r := range base {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	sanitized := strings.Trim(b.String(), ".")
	if sanitized == "" {
		sanitized = "workspace"
	}
	sum := sha256.Sum256([]byte(absSource))
	return fmt.Sprintf("%s-%s", sanitized, hex.EncodeToString(sum[:4]))
}

// generateSnapID generates a lexicographically sortable, collision-free snapshot ID.
func generateSnapID(now time.Time) string {
	var rnd [2]byte
	_, _ = rand.Read(rnd[:])
	return fmt.Sprintf("%s-%s", now.UTC().Format("20060102-150405.000"), hex.EncodeToString(rnd[:]))
}

func randomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func resolveList(baseDir, sourceDir string) ([]*Snapshot, error) {
	absSource, err := normalizeWorkspace(sourceDir)
	if err != nil {
		return nil, err
	}
	bucketDir := filepath.Join(baseDir, workspaceBucket(absSource))
	entries, err := os.ReadDir(bucketDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Snapshot{}, nil
		}
		return nil, fmt.Errorf("read snapshot bucket: %w", err)
	}

	var snaps []*Snapshot
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		snapDir := filepath.Join(bucketDir, entry.Name())
		snap, err := LoadMetadata(snapDir)
		if err != nil {
			continue
		}
		if snap.SnapDir == "" {
			snap.SnapDir = snapDir
		}
		if snap.DataDir == "" {
			snap.DataDir = filepath.Join(snapDir, dataDirName)
		}
		snaps = append(snaps, snap)
	}

	// Sort newest first; break ties by ID descending.
	sort.Slice(snaps, func(i, j int) bool {
		if !snaps[i].CreatedAt.Equal(snaps[j].CreatedAt) {
			return snaps[i].CreatedAt.After(snaps[j].CreatedAt)
		}
		return snaps[i].ID > snaps[j].ID
	})
	return snaps, nil
}

func resolveGet(engine Engine, sourceDir, idOrPrefix string) (*Snapshot, error) {
	idOrPrefix = strings.TrimSpace(idOrPrefix)
	snaps, err := engine.List(sourceDir)
	if err != nil {
		return nil, err
	}
	if len(snaps) == 0 {
		return nil, fmt.Errorf("%w: no snapshots exist for workspace", ErrSnapshotNotFound)
	}
	if idOrPrefix == "" || idOrPrefix == "latest" {
		return snaps[0], nil
	}

	var matches []*Snapshot
	for _, s := range snaps {
		if s.ID == idOrPrefix {
			return s, nil
		}
		if strings.HasPrefix(s.ID, idOrPrefix) {
			matches = append(matches, s)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("%w: %q matched %d snapshots", ErrAmbiguousSnapshot, idOrPrefix, len(matches))
	}
	return nil, fmt.Errorf("%w: %q", ErrSnapshotNotFound, idOrPrefix)
}

func resolvePrune(engine Engine, sourceDir string, keep int) ([]*Snapshot, error) {
	if keep < 0 {
		return nil, fmt.Errorf("keep must be >= 0, got %d", keep)
	}
	snaps, err := engine.List(sourceDir)
	if err != nil {
		return nil, err
	}
	if len(snaps) <= keep {
		return []*Snapshot{}, nil
	}
	var deleted []*Snapshot
	for _, s := range snaps[keep:] {
		if err := engine.Delete(s); err != nil {
			return deleted, fmt.Errorf("delete snapshot %s: %w", s.ID, err)
		}
		deleted = append(deleted, s)
	}
	return deleted, nil
}

// atomicSwapDir replaces targetDir with stagingDir safely using a backup-and-rollback rename sequence.
// stagingDir must already exist and contain the full restored workspace payload.
func atomicSwapDir(stagingDir, targetDir string) error {
	parent := filepath.Dir(targetDir)
	backupDir := filepath.Join(parent, ".agentbox-backup-"+randomHex(6))

	_, statErr := os.Stat(targetDir)
	targetExists := statErr == nil
	if statErr != nil && !os.IsNotExist(statErr) {
		return fmt.Errorf("stat target directory: %w", statErr)
	}

	if targetExists {
		if err := os.Rename(targetDir, backupDir); err != nil {
			return fmt.Errorf("backup existing workspace: %w", err)
		}
	}

	if err := os.Rename(stagingDir, targetDir); err != nil {
		// Roll back backup if we moved the original target away.
		if targetExists {
			if rbErr := os.Rename(backupDir, targetDir); rbErr != nil {
				return fmt.Errorf("swap workspace failed (%v) and rollback failed (%v); backup preserved at %s", err, rbErr, backupDir)
			}
		}
		return fmt.Errorf("activate restored workspace: %w", err)
	}

	if targetExists {
		_ = os.RemoveAll(backupDir)
	}
	return nil
}

// validateRestoreTarget ensures targetDir is safe to restore into and does not overlap snap.SnapDir.
func validateRestoreTarget(snap *Snapshot, targetDir string) (string, string, error) {
	if snap == nil {
		return "", "", errors.New("snapshot is nil")
	}
	dataDir := snap.DataDir
	if dataDir == "" {
		dataDir = filepath.Join(snap.SnapDir, dataDirName)
	}
	info, err := os.Stat(dataDir)
	if err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("snapshot data directory missing: %s", dataDir)
	}

	if strings.TrimSpace(targetDir) == "" {
		return "", "", fmt.Errorf("%w: empty target path", ErrInvalidWorkspace)
	}
	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrInvalidWorkspace, err)
	}
	absTarget = filepath.Clean(absTarget)
	if absTarget == string(filepath.Separator) {
		return "", "", fmt.Errorf("%w: refusing to restore over filesystem root", ErrInvalidWorkspace)
	}

	absSnap, err := filepath.Abs(snap.SnapDir)
	if err == nil {
		absSnap = filepath.Clean(absSnap)
		if absTarget == absSnap || strings.HasPrefix(absSnap, absTarget+string(filepath.Separator)) || strings.HasPrefix(absTarget, absSnap+string(filepath.Separator)) {
			return "", "", fmt.Errorf("%w: target directory overlaps snapshot storage", ErrInvalidWorkspace)
		}
	}
	return dataDir, absTarget, nil
}

// measureDir computes file count and total regular-file bytes inside root.
func measureDir(root string) (int, int64) {
	var count int
	var total int64
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".agentbox" {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return count, total
}
