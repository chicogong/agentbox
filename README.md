# 📦 AgentBox (VibeSandbox)

> **Local Agent Sandbox & Snapshot Engine for Vibe Coding**  
> Protect your workspace from AI agent accidents with APFS Copy-on-Write (CoW) snapshots, Time Machine rollback, and MCP interlock guards.

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.22+-blue.svg)](go.mod)

## ✨ Features

- **CoW Fast Snapshots**: Uses macOS APFS `clonefile(2)` (and Linux `reflink`) for zero-copy, sub-millisecond workspace snapshots without duplicating disk space.
- **Time Machine Rollback**: Restore workspace to any step snapshot instantly if AI breaks code or deletes files.
- **Native Go MCP Server**: Exposes `create_snapshot` and `restore_snapshot` tools via Model Context Protocol (stdio transport).
- **Fallback Engine**: Automatic downgrade to recursive hardlinks + break-on-write for unsupported filesystems.

## ⚡ Quick Start

```bash
# Build binary
go build -o agentbox ./cmd/agentbox

# Take a workspace snapshot manually
./agentbox snapshot /path/to/my-project

# Run AgentBox as an MCP Server (for Claude Desktop / Cursor / Windsurf)
./agentbox mcp
```

## 🔌 MCP Integration

Add this to your `claude_desktop_config.json` or `.mcp.json`:

```json
{
  "mcpServers": {
    "agentbox": {
      "command": "/path/to/agentbox",
      "args": ["mcp"]
    }
  }
}
```

## 📄 License

MIT License - see [LICENSE](LICENSE) for details.
