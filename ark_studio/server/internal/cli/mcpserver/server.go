// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"

	"arkstudio/go/internal/mcp"
)

// Server serves the Model Context Protocol (MCP) over stdio (NDJSON JSON-RPC 2.0),
// bridging external coding agents directly to ARK Studio's /api/agent/v1 API.
type Server struct {
	client  *Client
	version string
	handler *mcp.Handler
}

// New creates a stdio MCP server backed by client.
func New(client *Client, version string) *Server {
	if client == nil {
		client = ClientFromEnv()
	}
	if version == "" {
		version = "dev"
	}
	return &Server{
		client:  client,
		version: version,
		handler: mcp.NewHandler(mcp.Options{
			Caller:                 client,
			DefaultSessionID:       client.SessionID,
			Version:                version,
			DefaultProtocolVersion: mcp.ProtocolVersionStdio,
			AllowWrite:             true,
		}),
	}
}

// Serve runs the JSON-RPC 2.0 stdio loop until EOF or context cancellation.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req mcp.Request
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(mcp.Response{
				JSONRPC: "2.0",
				Error:   &mcp.RPCError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}
		resp, _ := s.handler.HandleRequest(ctx, req)
		if resp == nil {
			continue // notification
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}
