package mcp

import (
	"context"
	"fmt"
	"os"

	"github.com/chicogong/agentbox/internal/snapshot"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// StartMCPServer 启动 AgentBox MCP Server（stdio 模式）
func StartMCPServer() error {
	engine := snapshot.New()

	s := server.NewMCPServer("agentbox", "0.1.0")

	// Tool 1: create_snapshot
	createTool := mcp.NewTool("create_snapshot",
		mcp.WithDescription("Create a zero-copy workspace snapshot before AI agent makes modifications"),
		mcp.WithString("workspace_path", mcp.Required(), mcp.Description("Absolute path to the workspace directory")),
		mcp.WithString("label", mcp.Description("Optional snapshot label")),
	)

	s.AddTool(createTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		path, ok := req.Params.Arguments["workspace_path"].(string)
		if !ok || path == "" {
			return mcp.NewToolResultError("workspace_path is required"), nil
		}

		label, _ := req.Params.Arguments["label"].(string)
		snap, err := engine.Create(path, label)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to create snapshot: %v", err)), nil
		}

		return mcp.NewToolResultText(fmt.Sprintf("✅ Snapshot created successfully!\nID: %s\nLabel: %s\nPath: %s", snap.ID, snap.Label, snap.SnapDir)), nil
	})

	// Tool 2: restore_snapshot
	restoreTool := mcp.NewTool("restore_snapshot",
		mcp.WithDescription("Restore workspace to a previous snapshot to undo AI agent changes"),
		mcp.WithString("snapshot_id", mcp.Required(), mcp.Description("ID of the snapshot to restore")),
		mcp.WithString("workspace_path", mcp.Required(), mcp.Description("Target workspace directory")),
	)

	s.AddTool(restoreTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		path, ok := req.Params.Arguments["workspace_path"].(string)
		if !ok || path == "" {
			return mcp.NewToolResultError("workspace_path is required"), nil
		}

		snapID, ok := req.Params.Arguments["snapshot_id"].(string)
		if !ok || snapID == "" {
			return mcp.NewToolResultError("snapshot_id is required"), nil
		}

		snaps, err := engine.List(path)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to list snapshots: %v", err)), nil
		}

		var targetSnap *snapshot.Snapshot
		for _, s := range snaps {
			if s.ID == snapID {
				targetSnap = s
				break
			}
		}

		if targetSnap == nil {
			return mcp.NewToolResultError(fmt.Sprintf("Snapshot ID %s not found for workspace", snapID)), nil
		}

		if err := engine.Restore(targetSnap, path); err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to restore: %v", err)), nil
		}

		return mcp.NewToolResultText(fmt.Sprintf("✅ Workspace successfully restored to snapshot %s!", snapID)), nil
	})

	stdioServer := server.NewStdioServer(s)
	return stdioServer.Listen(context.Background(), os.Stdin, os.Stdout)
}
