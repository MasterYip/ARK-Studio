// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	protocolVersion = "2024-11-05"
	serverName      = "ark-server-mcp"
)

// Server serves the Model Context Protocol (MCP) over stdio (NDJSON JSON-RPC 2.0),
// bridging external coding agents directly to ARK Studio's /api/agent/v1 API.
type Server struct {
	client  *Client
	version string
}

// New creates a stdio MCP server backed by client.
func New(client *Client, version string) *Server {
	if client == nil {
		client = ClientFromEnv()
	}
	if version == "" {
		version = "dev"
	}
	return &Server{client: client, version: version}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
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
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}
		resp := s.handle(ctx, req)
		if resp == nil {
			continue // notification
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) handle(ctx context.Context, req rpcRequest) *rpcResponse {
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	reply := func(result any, rpcErr *rpcError) *rpcResponse {
		if isNotification {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
	}

	switch req.Method {
	case "initialize":
		return reply(map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    serverName,
				"version": s.version,
			},
		}, nil)
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		return reply(map[string]any{}, nil)
	case "tools/list":
		return reply(map[string]any{"tools": Tools()}, nil)
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return reply(nil, &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()})
		}
		text, err := s.callTool(ctx, params.Name, params.Arguments)
		if err != nil {
			return reply(map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			}, nil)
		}
		return reply(map[string]any{
			"isError": false,
			"content": []map[string]any{{"type": "text", "text": text}},
		}, nil)
	case "resources/list":
		return reply(map[string]any{
			"resources": []map[string]any{
				{
					"uri":         "ark://updates",
					"name":        "ARK Updates Feed",
					"description": "Latest human comments, send-backs, approvals, and decisions for this session.",
					"mimeType":    "application/json",
				},
				{
					"uri":         "ark://context",
					"name":        "ARK Project Context",
					"description": "Current project summary, active tasks, and session state.",
					"mimeType":    "application/json",
				},
			},
		}, nil)
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return reply(nil, &rpcError{Code: -32602, Message: "invalid resources/read params"})
		}
		var path string
		switch params.URI {
		case "ark://updates":
			path = "/updates"
		case "ark://context":
			path = "/context"
		default:
			return reply(nil, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown resource uri: %s", params.URI)})
		}
		data, _, err := s.client.Do(ctx, "GET", path, nil, nil)
		if err != nil {
			return reply(nil, &rpcError{Code: -32000, Message: err.Error()})
		}
		return reply(map[string]any{
			"contents": []map[string]any{{
				"uri":      params.URI,
				"mimeType": "application/json",
				"text":     string(data),
			}},
		}, nil)
	default:
		return reply(nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
	}
}
