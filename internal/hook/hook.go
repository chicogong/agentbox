package hook

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/chicogong/agentbox/internal/snapshot"
)

// PreToolUsePayload models the JSON payload passed on stdin by Claude Code / Cursor PreToolUse hooks.
type PreToolUsePayload struct {
	SessionID string         `json:"session_id,omitempty"`
	Cwd       string         `json:"cwd,omitempty"`
	ToolName  string         `json:"tool_name,omitempty"`
	ToolInput map[string]any `json:"tool_input,omitempty"`
}

// RunOptions controls how a PreToolUse hook snapshot is taken.
type RunOptions struct {
	Workspace string
	Keep      int
	Engine    snapshot.Engine
	Stdin     io.Reader
}

// RunResult summarizes the snapshot created by a hook invocation.
type RunResult struct {
	Snapshot    *snapshot.Snapshot `json:"snapshot"`
	PrunedCount int                `json:"pruned_count"`
}

// Run parses an optional PreToolUse JSON payload from opts.Stdin, creates a
// fast CoW snapshot of the target workspace, and optionally prunes older snapshots.
func Run(opts RunOptions) (*RunResult, error) {
	var payload PreToolUsePayload
	if opts.Stdin != nil {
		raw, err := io.ReadAll(io.LimitReader(opts.Stdin, 1<<20))
		if err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			_ = json.Unmarshal(raw, &payload)
		}
	}

	workspace := strings.TrimSpace(opts.Workspace)
	if workspace == "" {
		workspace = strings.TrimSpace(payload.Cwd)
	}
	if workspace == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("resolve working directory: %w", err)
		}
		workspace = cwd
	}

	engine := opts.Engine
	if engine == nil {
		engine = snapshot.New()
	}

	label := BuildLabel(payload)
	snap, err := engine.Create(workspace, label)
	if err != nil {
		return nil, err
	}

	prunedCount := 0
	if opts.Keep > 0 {
		if deleted, err := engine.Prune(workspace, opts.Keep); err == nil {
			prunedCount = len(deleted)
		}
	}

	return &RunResult{
		Snapshot:    snap,
		PrunedCount: prunedCount,
	}, nil
}

// BuildLabel creates a concise, readable snapshot label from a PreToolUse payload.
func BuildLabel(p PreToolUsePayload) string {
	tool := strings.TrimSpace(p.ToolName)
	if tool == "" {
		return "hook:pre-tool"
	}

	detail := extractDetail(p.ToolInput)
	if detail == "" {
		return "hook:" + tool
	}
	detail = sanitizeLabelDetail(detail, 48)
	return fmt.Sprintf("hook:%s(%s)", tool, detail)
}

func extractDetail(input map[string]any) string {
	if input == nil {
		return ""
	}
	for _, key := range []string{"command", "file_path", "path", "target_file"} {
		if v, ok := input[key].(string); ok && strings.TrimSpace(v) != "" {
			s := strings.TrimSpace(v)
			if key != "command" {
				return filepath.Base(s)
			}
			return s
		}
	}
	return ""
}

func sanitizeLabelDetail(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > maxLen {
		return string(runes[:maxLen-3]) + "..."
	}
	return s
}

// ClaudeSettingsSnippet returns a ready-to-paste .claude/settings.json hook configuration.
func ClaudeSettingsSnippet(keep int) string {
	if keep <= 0 {
		keep = 30
	}
	return fmt.Sprintf(`{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash|Edit|Write|MultiEdit",
        "hooks": [
          {
            "type": "command",
            "command": "agentbox hook run --keep %d"
          }
        ]
      }
    ]
  }
}`, keep)
}
