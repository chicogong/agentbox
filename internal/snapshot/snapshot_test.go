package snapshot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotEngine(t *testing.T) {
	// 创建临时工作区
	tmpDir, err := os.MkdirTemp("", "agentbox-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// 创建测试文件
	testFile := filepath.Join(tmpDir, "hello.txt")
	if err := os.WriteFile(testFile, []byte("original content"), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	engine := New()

	// 1. 测试 Create 快照
	snap, err := engine.Create(tmpDir, "test-label")
	if err != nil {
		t.Fatalf("failed to create snapshot: %v", err)
	}
	defer engine.Delete(snap)

	if snap.ID == "" {
		t.Errorf("expected non-empty snapshot ID")
	}

	// 2. 修改原始文件
	if err := os.WriteFile(testFile, []byte("modified content"), 0644); err != nil {
		t.Fatalf("failed to modify test file: %v", err)
	}

	// 3. 测试 List
	snaps, err := engine.List(tmpDir)
	if err != nil {
		t.Fatalf("failed to list snapshots: %v", err)
	}
	if len(snaps) == 0 {
		t.Errorf("expected at least 1 snapshot in list")
	}

	// 4. 测试 Restore 还原
	if err := engine.Restore(snap, tmpDir); err != nil {
		t.Fatalf("failed to restore snapshot: %v", err)
	}

	restoredContent, err := os.ReadFile(testFile)
	if err != nil {
		t.Fatalf("failed to read restored file: %v", err)
	}

	if string(restoredContent) != "original content" {
		t.Errorf("expected 'original content', got '%s'", string(restoredContent))
	}
}
