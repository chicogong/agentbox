package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/chicogong/agentbox/internal/snapshot"
)

const (
	// ProtocolVersion is the MCP protocol revision advertised by AgentBox.
	ProtocolVersion = "2024-11-05"
	// DefaultVersion is the default server implementation version.
	DefaultVersion = "0.4.0"
)

// Server implements a zero-dependency MCP JSON-RPC 2.0 server over stdio.
type Server struct {
	engine  snapshot.Engine
	name    string
	version string
	writeMu sync.Mutex
}

// NewServer constructs an AgentBox MCP Server backed by engine.
func NewServer(engine snapshot.Engine, version string) *Server {
	if engine == nil {
		engine = snapshot.New()
	}
	if version == "" {
		version = DefaultVersion
	}
	return &Server{
		engine:  engine,
		name:    "agentbox",
		version: version,
	}
}

// StartMCPServer runs the AgentBox MCP Server on os.Stdin / os.Stdout.
func StartMCPServer(ctx context.Context) error {
	return NewServer(snapshot.New(), DefaultVersion).Serve(ctx, os.Stdin, os.Stdout)
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolCallParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCallResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// Serve reads newline-delimited JSON-RPC 2.0 messages from r and writes responses to w.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	// Support up to 4 MiB JSON-RPC frames.
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = s.writeResponse(w, rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
			})
			continue
		}

		// JSON-RPC notifications have no ID and expect no response.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			if req.Method == "notifications/initialized" || req.Method == "notifications/cancelled" {
				continue
			}
		}

		resp := s.handleRequest(req)
		if len(req.ID) == 0 {
			continue
		}
		if err := s.writeResponse(w, resp); err != nil {
			return err
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read mcp stream: %w", err)
	}
	return nil
}

func (s *Server) writeResponse(w io.Writer, resp rpcResponse) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

func (s *Server) handleRequest(req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ProtocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    s.name,
					"version": s.version,
				},
			},
		}

	case "ping":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		}

	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": s.tools(),
			},
		}

	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)},
			}
		}
		result := s.callTool(params.Name, params.Arguments)
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  result,
		}

	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}
	}
}

func (s *Server) tools() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "create_snapshot",
			Description: "Create a zero-copy APFS workspace snapshot before making risky edits or running shell commands.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace_path": map[string]any{"type": "string", "description": "Absolute path to the workspace directory"},
					"label":          map[string]any{"type": "string", "description": "Optional human-readable snapshot label"},
				},
				"required": []string{"workspace_path"},
			},
		},
		{
			Name:        "list_snapshots",
			Description: "List existing snapshots for a workspace, sorted newest-first.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace_path": map[string]any{"type": "string", "description": "Absolute path to the workspace directory"},
					"limit":          map[string]any{"type": "integer", "description": "Maximum number of snapshots to return"},
				},
				"required": []string{"workspace_path"},
			},
		},
		{
			Name:        "diff_snapshot",
			Description: "Compare a snapshot (or 'latest') against the current workspace to inspect added, modified, and deleted files.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace_path": map[string]any{"type": "string", "description": "Absolute path to the workspace directory"},
					"snapshot_id":    map[string]any{"type": "string", "description": "Snapshot ID, unique prefix, or 'latest' (default: latest)"},
				},
				"required": []string{"workspace_path"},
			},
		},
		{
			Name:        "restore_snapshot",
			Description: "Atomically restore a workspace to a previous snapshot. Creates a pre-restore safety snapshot by default.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace_path": map[string]any{"type": "string", "description": "Absolute path to the workspace directory"},
					"snapshot_id":    map[string]any{"type": "string", "description": "Snapshot ID, unique prefix, or 'latest'"},
					"safety_backup":  map[string]any{"type": "boolean", "description": "Create a pre-restore safety snapshot first (default: true)"},
				},
				"required": []string{"workspace_path", "snapshot_id"},
			},
		},
		{
			Name:        "delete_snapshot",
			Description: "Delete a specific snapshot by ID or unique prefix.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace_path": map[string]any{"type": "string", "description": "Absolute path to the workspace directory"},
					"snapshot_id":    map[string]any{"type": "string", "description": "Snapshot ID or unique prefix"},
				},
				"required": []string{"workspace_path", "snapshot_id"},
			},
		},
		{
			Name:        "prune_snapshots",
			Description: "Delete older snapshots for a workspace, keeping only the newest N snapshots.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspace_path": map[string]any{"type": "string", "description": "Absolute path to the workspace directory"},
					"keep":           map[string]any{"type": "integer", "description": "Number of newest snapshots to keep"},
				},
				"required": []string{"workspace_path", "keep"},
			},
		},
	}
}

func (s *Server) callTool(name string, args map[string]any) toolCallResult {
	switch name {
	case "create_snapshot":
		path := getString(args, "workspace_path")
		if path == "" {
			return toolErr("workspace_path is required")
		}
		label := getString(args, "label")
		if label != "" && !strings.HasPrefix(label, "mcp:") {
			label = "mcp:" + label
		}
		if label == "" {
			label = "mcp:checkpoint"
		}
		snap, err := s.engine.Create(path, label)
		if err != nil {
			return toolErr(fmt.Sprintf("failed to create snapshot: %v", err))
		}
		return toolJSON(snap)

	case "list_snapshots":
		path := getString(args, "workspace_path")
		if path == "" {
			return toolErr("workspace_path is required")
		}
		snaps, err := s.engine.List(path)
		if err != nil {
			return toolErr(fmt.Sprintf("failed to list snapshots: %v", err))
		}
		if limit := getInt(args, "limit", 0); limit > 0 && len(snaps) > limit {
			snaps = snaps[:limit]
		}
		return toolJSON(snaps)

	case "diff_snapshot":
		path := getString(args, "workspace_path")
		if path == "" {
			return toolErr("workspace_path is required")
		}
		snapID := getString(args, "snapshot_id")
		if snapID == "" {
			snapID = "latest"
		}
		snap, err := s.engine.Get(path, snapID)
		if err != nil {
			return toolErr(fmt.Sprintf("failed to find snapshot: %v", err))
		}
		diff, err := s.engine.Diff(snap, path)
		if err != nil {
			return toolErr(fmt.Sprintf("failed to diff snapshot: %v", err))
		}
		return toolJSON(diff)

	case "restore_snapshot":
		path := getString(args, "workspace_path")
		snapID := getString(args, "snapshot_id")
		if path == "" || snapID == "" {
			return toolErr("workspace_path and snapshot_id are required")
		}
		snap, err := s.engine.Get(path, snapID)
		if err != nil {
			return toolErr(fmt.Sprintf("failed to find snapshot: %v", err))
		}

		safetyBackup := getBool(args, "safety_backup", true)
		var backupID string
		if safetyBackup {
			if backup, bErr := s.engine.Create(path, fmt.Sprintf("pre-restore:%s", snap.ID)); bErr == nil {
				backupID = backup.ID
			}
		}

		if err := s.engine.Restore(snap, path); err != nil {
			return toolErr(fmt.Sprintf("failed to restore snapshot: %v", err))
		}
		return toolJSON(map[string]any{
			"restored_snapshot_id": snap.ID,
			"workspace_path":       path,
			"safety_backup_id":     backupID,
		})

	case "delete_snapshot":
		path := getString(args, "workspace_path")
		snapID := getString(args, "snapshot_id")
		if path == "" || snapID == "" {
			return toolErr("workspace_path and snapshot_id are required")
		}
		snap, err := s.engine.Get(path, snapID)
		if err != nil {
			return toolErr(fmt.Sprintf("failed to find snapshot: %v", err))
		}
		if err := s.engine.Delete(snap); err != nil {
			return toolErr(fmt.Sprintf("failed to delete snapshot: %v", err))
		}
		return toolJSON(map[string]any{"deleted_snapshot_id": snap.ID})

	case "prune_snapshots":
		path := getString(args, "workspace_path")
		if path == "" {
			return toolErr("workspace_path is required")
		}
		keep := getInt(args, "keep", -1)
		if keep < 0 {
			return toolErr("keep must be a non-negative integer")
		}
		deleted, err := s.engine.Prune(path, keep)
		if err != nil {
			return toolErr(fmt.Sprintf("failed to prune snapshots: %v", err))
		}
		return toolJSON(map[string]any{
			"deleted_count": len(deleted),
			"kept":          keep,
		})

	default:
		return toolErr(fmt.Sprintf("unknown tool: %s", name))
	}
}

func toolErr(msg string) toolCallResult {
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: msg}},
		IsError: true,
	}
}

func toolJSON(v any) toolCallResult {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolErr(fmt.Sprintf("marshal result: %v", err))
	}
	return toolCallResult{
		Content: []toolContent{{Type: "text", Text: string(data)}},
	}
}

func getString(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	v, ok := args[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(v)
}

func getInt(args map[string]any, key string, fallback int) int {
	if args == nil {
		return fallback
	}
	v, ok := args[key]
	if !ok {
		return fallback
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return fallback
	}
}

func getBool(args map[string]any, key string, fallback bool) bool {
	if args == nil {
		return fallback
	}
	v, ok := args[key].(bool)
	if !ok {
		return fallback
	}
	return v
}
