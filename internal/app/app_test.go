package app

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

func TestAppCLIEndToEnd(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "hello.txt"), []byte("v1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	engine := snapshot.NewFallbackEngine(filepath.Join(t.TempDir(), "snaps"))

	run := func(stdin string, args ...string) (string, error) {
		var out, errBuf bytes.Buffer
		a := &App{
			Engine:  engine,
			In:      strings.NewReader(stdin),
			Out:     &out,
			Err:     &errBuf,
			Version: "0.4.0-test",
		}
		err := a.Run(context.Background(), args)
		return out.String(), err
	}

	// 1. version
	out, err := run("", "version")
	if err != nil || !strings.Contains(out, "0.4.0-test") {
		t.Fatalf("version failed: out=%q err=%v", out, err)
	}

	// 2. snapshot with trailing flags (tests reorderFlags)
	out, err = run("", "snapshot", ws, "-l", "base", "--json")
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	var snap snapshot.Snapshot
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatalf("unmarshal snapshot json: %v (out=%s)", err, out)
	}
	if snap.Label != "base" {
		t.Fatalf("expected label base, got %q", snap.Label)
	}

	// 3. mutate file & run diff --json
	if err := os.WriteFile(filepath.Join(ws, "hello.txt"), []byte("v2-broken\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = run("", "diff", ws, "--json")
	if err != nil {
		t.Fatalf("diff failed: %v", err)
	}
	var diff snapshot.DiffResult
	if err := json.Unmarshal([]byte(out), &diff); err != nil {
		t.Fatalf("unmarshal diff json: %v", err)
	}
	if diff.Modified != 1 {
		t.Fatalf("expected 1 modified file, got %+v", diff)
	}

	// 4. restore latest (creates pre-restore safety backup)
	out, err = run("", "restore", ws, snap.ID, "--json")
	if err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(ws, "hello.txt"))
	if err != nil || string(got) != "v1\n" {
		t.Fatalf("expected hello.txt restored to v1, got %q (err=%v)", string(got), err)
	}

	// 5. list should show 2 snapshots
	out, err = run("", "list", ws, "--json")
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	var snaps []snapshot.Snapshot
	if err := json.Unmarshal([]byte(out), &snaps); err != nil {
		t.Fatalf("unmarshal list json: %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("expected 2 snapshots, got %d", len(snaps))
	}

	// 6. hook run via stdin JSON
	payload := `{"tool_name":"Edit","cwd":"` + filepath.ToSlash(ws) + `","tool_input":{"file_path":"hello.txt"}}`
	out, err = run(payload, "hook", "run", "--keep", "2", "--json")
	if err != nil {
		t.Fatalf("hook run failed: %v", err)
	}
	if !strings.Contains(out, "hook:Edit(hello.txt)") {
		t.Fatalf("expected hook label in output: %s", out)
	}

	// 7. hook config
	out, err = run("", "hook", "config")
	if err != nil || !strings.Contains(out, "PreToolUse") {
		t.Fatalf("hook config failed: out=%q err=%v", out, err)
	}

	// 8. prune to keep 1
	out, err = run("", "prune", ws, "--keep", "1", "--json")
	if err != nil || !strings.Contains(out, `"kept": 1`) {
		t.Fatalf("prune failed: out=%q err=%v", out, err)
	}
}
