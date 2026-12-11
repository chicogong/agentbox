package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chicogong/agentbox/internal/snapshot"
)

func TestBuildLabel(t *testing.T) {
	tests := []struct {
		name    string
		payload PreToolUsePayload
		want    string
	}{
		{
			name:    "empty",
			payload: PreToolUsePayload{},
			want:    "hook:pre-tool",
		},
		{
			name: "bash command",
			payload: PreToolUsePayload{
				ToolName:  "Bash",
				ToolInput: map[string]any{"command": "rm -rf dist && go test ./..."},
			},
			want: "hook:Bash(rm -rf dist && go test ./...)",
		},
		{
			name: "edit file",
			payload: PreToolUsePayload{
				ToolName:  "Edit",
				ToolInput: map[string]any{"file_path": "/tmp/repo/internal/app/app.go"},
			},
			want: "hook:Edit(app.go)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := BuildLabel(tc.payload); got != tc.want {
				t.Fatalf("BuildLabel() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunHookCreatesSnapshotAndPrunes(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "index.ts"), []byte("export const x = 1;\n"), 0644); err != nil {
		t.Fatal(err)
	}
	engine := snapshot.NewFallbackEngine(filepath.Join(t.TempDir(), "snaps"))

	payload := `{"tool_name":"Bash","cwd":"` + filepath.ToSlash(ws) + `","tool_input":{"command":"npm run build"}}`
	for i := 0; i < 3; i++ {
		res, err := Run(RunOptions{
			Keep:   2,
			Engine: engine,
			Stdin:  strings.NewReader(payload),
		})
		if err != nil {
			t.Fatalf("Run #%d failed: %v", i, err)
		}
		if res.Snapshot.Label != "hook:Bash(npm run build)" {
			t.Fatalf("unexpected label: %q", res.Snapshot.Label)
		}
		if res.Snapshot.Trigger != snapshot.TriggerHook {
			t.Fatalf("expected trigger %q, got %q", snapshot.TriggerHook, res.Snapshot.Trigger)
		}
	}

	snaps, err := engine.List(ws)
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 {
		t.Fatalf("expected 2 snapshots retained after keep=2, got %d", len(snaps))
	}
}
