package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chicogong/agentbox/internal/snapshot"
)

func sendRPC(t *testing.T, srv *Server, req string) map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(req+"\n"), &out); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}
	var resp map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatalf("unmarshal response %q: %v", out.String(), err)
	}
	return resp
}

func TestMCPServerFullLifecycle(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "app.go"), []byte("package app\n"), 0644); err != nil {
		t.Fatal(err)
	}

	engine := snapshot.NewFallbackEngine(filepath.Join(t.TempDir(), "snaps"))
	srv := NewServer(engine, "0.4.0-test")

	// 1. initialize
	initResp := sendRPC(t, srv, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	result := initResp["result"].(map[string]any)
	if result["protocolVersion"] != ProtocolVersion {
		t.Fatalf("unexpected protocolVersion: %v", result["protocolVersion"])
	}

	// 2. tools/list
	listResp := sendRPC(t, srv, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("expected 6 MCP tools, got %d", len(tools))
	}

	// 3. create_snapshot
	createReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_snapshot",
			"arguments": map[string]any{
				"workspace_path": ws,
				"label":          "before-refactor",
			},
		},
	})
	createResp := sendRPC(t, srv, string(createReq))
	createText := createResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var snap snapshot.Snapshot
	if err := json.Unmarshal([]byte(createText), &snap); err != nil {
		t.Fatalf("parse create_snapshot output: %v", err)
	}
	if snap.ID == "" || snap.Label != "mcp:before-refactor" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// 4. Modify file and call diff_snapshot
	if err := os.WriteFile(filepath.Join(ws, "app.go"), []byte("package app // changed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	diffReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "diff_snapshot",
			"arguments": map[string]any{
				"workspace_path": ws,
			},
		},
	})
	diffResp := sendRPC(t, srv, string(diffReq))
	diffText := diffResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var diff snapshot.DiffResult
	if err := json.Unmarshal([]byte(diffText), &diff); err != nil {
		t.Fatalf("parse diff_snapshot output: %v", err)
	}
	if diff.Modified != 1 {
		t.Fatalf("expected 1 modified file, got %+v", diff)
	}

	// 5. restore_snapshot (creates safety backup by default)
	restoreReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "restore_snapshot",
			"arguments": map[string]any{
				"workspace_path": ws,
				"snapshot_id":    snap.ID,
			},
		},
	})
	restoreResp := sendRPC(t, srv, string(restoreReq))
	resMap := restoreResp["result"].(map[string]any)
	if isErr, _ := resMap["isError"].(bool); isErr {
		t.Fatalf("restore_snapshot returned error: %+v", resMap)
	}
	gotContent, err := os.ReadFile(filepath.Join(ws, "app.go"))
	if err != nil || string(gotContent) != "package app\n" {
		t.Fatalf("workspace not restored via MCP: %q (err=%v)", string(gotContent), err)
	}

	// 6. list_snapshots should now show 2 snapshots (original + pre-restore safety backup)
	listSnapsReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "list_snapshots",
			"arguments": map[string]any{"workspace_path": ws},
		},
	})
	listSnapsResp := sendRPC(t, srv, string(listSnapsReq))
	listText := listSnapsResp["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	var listed []snapshot.Snapshot
	if err := json.Unmarshal([]byte(listText), &listed); err != nil {
		t.Fatalf("parse list_snapshots output: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("expected 2 snapshots after restore with safety_backup=true, got %d", len(listed))
	}

	// 7. prune_snapshots to keep 1
	pruneReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "prune_snapshots",
			"arguments": map[string]any{"workspace_path": ws, "keep": 1},
		},
	})
	pruneResp := sendRPC(t, srv, string(pruneReq))
	if isErr, _ := pruneResp["result"].(map[string]any)["isError"].(bool); isErr {
		t.Fatalf("prune_snapshots returned error: %+v", pruneResp)
	}
	remaining, _ := engine.List(ws)
	if len(remaining) != 1 {
		t.Fatalf("expected 1 snapshot remaining after prune, got %d", len(remaining))
	}
}
