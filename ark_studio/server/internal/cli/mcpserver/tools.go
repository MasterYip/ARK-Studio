// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package mcpserver

import "arkstudio/go/internal/mcp"

// ToolDef describes one MCP tool exposed by `ark-server mcp`.
type ToolDef = mcp.ToolDef

// Tools returns the typed schema catalog for ARK's core agent tools.
func Tools() []ToolDef {
	return mcp.Tools()
}
