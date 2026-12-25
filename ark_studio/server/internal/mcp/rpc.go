// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	// ProtocolVersionStdio is the default MCP protocol version for stdio mode.
	ProtocolVersionStdio = "2024-11-05"
	// ProtocolVersionHTTP is the default MCP Streamable HTTP protocol version.
	ProtocolVersionHTTP = "2025-03-26"
	// ServerName identifies the ARK MCP server in initialize responses.
	ServerName = "ark-server-mcp"
)

// ErrScopeDenied indicates a write MCP tool was invoked under a read-only token scope.
var ErrScopeDenied = errors.New("insufficient scope: mcp:write required for this tool")

// Request is a JSON-RPC 2.0 request or notification envelope.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC 2.0 response envelope.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Options configures a transport-agnostic MCP JSON-RPC handler.
type Options struct {
	Caller                 Caller
	DefaultSessionID       string
	Version                string
	DefaultProtocolVersion string
	AllowWrite             bool
}

// Handler processes MCP JSON-RPC 2.0 requests and batches against a Caller.
type Handler struct {
	caller                 Caller
	defaultSessionID       string
	version                string
	defaultProtocolVersion string
	allowWrite             bool
}

// NewHandler creates a new MCP JSON-RPC handler.
func NewHandler(opts Options) *Handler {
	ver := opts.Version
	if ver == "" {
		ver = "dev"
	}
	proto := opts.DefaultProtocolVersion
	if proto == "" {
		proto = ProtocolVersionStdio
	}
	return &Handler{
		caller:                 opts.Caller,
		defaultSessionID:       opts.DefaultSessionID,
		version:                ver,
		defaultProtocolVersion: proto,
		allowWrite:             opts.AllowWrite,
	}
}

// HandleRequest processes a single JSON-RPC request.
// It returns (resp, scopeDenied). resp is nil for notifications.
func (h *Handler) HandleRequest(ctx context.Context, req Request) (*Response, bool) {
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	reply := func(result any, rpcErr *RPCError) *Response {
		if isNotification {
			return nil
		}
		return &Response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
	}

	switch req.Method {
	case "initialize":
		proto := h.defaultProtocolVersion
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &params) == nil {
			switch params.ProtocolVersion {
			case ProtocolVersionStdio, ProtocolVersionHTTP:
				proto = params.ProtocolVersion
			}
		}
		return reply(map[string]any{
			"protocolVersion": proto,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    ServerName,
				"version": h.version,
			},
		}, nil), false
	case "notifications/initialized", "notifications/cancelled":
		return nil, false
	case "ping":
		return reply(map[string]any{}, nil), false
	case "tools/list":
		return reply(map[string]any{"tools": Tools()}, nil), false
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return reply(nil, &RPCError{Code: -32602, Message: "invalid tools/call params: " + err.Error()}), false
		}
		if !h.allowWrite && !IsReadOnlyTool(params.Name, params.Arguments) {
			return reply(nil, &RPCError{
				Code:    -32003,
				Message: fmt.Sprintf("%s: tool %q requires mcp:write scope", ErrScopeDenied.Error(), params.Name),
			}), true
		}
		text, err := CallTool(ctx, h.caller, h.defaultSessionID, params.Name, params.Arguments)
		if err != nil {
			return reply(map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			}, nil), false
		}
		return reply(map[string]any{
			"isError": false,
			"content": []map[string]any{{"type": "text", "text": text}},
		}, nil), false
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
		}, nil), false
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return reply(nil, &RPCError{Code: -32602, Message: "invalid resources/read params"}), false
		}
		var path string
		switch params.URI {
		case "ark://updates":
			path = "/updates"
		case "ark://context":
			path = "/context"
		default:
			return reply(nil, &RPCError{Code: -32602, Message: fmt.Sprintf("unknown resource uri: %s", params.URI)}), false
		}
		data, _, err := h.caller.Do(ctx, "GET", path, nil, nil)
		if err != nil {
			return reply(nil, &RPCError{Code: -32000, Message: err.Error()}), false
		}
		return reply(map[string]any{
			"contents": []map[string]any{{
				"uri":      params.URI,
				"mimeType": "application/json",
				"text":     string(data),
			}},
		}, nil), false
	default:
		return reply(nil, &RPCError{Code: -32601, Message: "method not found: " + req.Method}), false
	}
}

// HandlePayload processes either a single JSON-RPC request object or a JSON-RPC
// batch array. It returns encoded JSON bytes (nil when all messages were
// notifications), notificationOnly, scopeDenied, and parse errors.
func (h *Handler) HandlePayload(ctx context.Context, raw []byte) ([]byte, bool, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return encodeRPC(Response{
			JSONRPC: "2.0",
			Error:   &RPCError{Code: -32700, Message: "empty JSON-RPC payload"},
		}), false, false, errors.New("empty payload")
	}
	if trimmed[0] == '[' {
		var batch []Request
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			return encodeRPC(Response{
				JSONRPC: "2.0",
				Error:   &RPCError{Code: -32700, Message: "parse error: " + err.Error()},
			}), false, false, err
		}
		if len(batch) == 0 {
			return encodeRPC(Response{
				JSONRPC: "2.0",
				Error:   &RPCError{Code: -32600, Message: "invalid empty JSON-RPC batch"},
			}), false, false, errors.New("empty batch")
		}
		resps := make([]Response, 0, len(batch))
		anyDenied := false
		for _, req := range batch {
			resp, denied := h.HandleRequest(ctx, req)
			if denied {
				anyDenied = true
			}
			if resp != nil {
				resps = append(resps, *resp)
			}
		}
		if len(resps) == 0 {
			return nil, true, anyDenied, nil
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(resps)
		return bytes.TrimSpace(buf.Bytes()), false, anyDenied, nil
	}

	var req Request
	if err := json.Unmarshal(trimmed, &req); err != nil {
		return encodeRPC(Response{
			JSONRPC: "2.0",
			Error:   &RPCError{Code: -32700, Message: "parse error: " + err.Error()},
		}), false, false, err
	}
	resp, denied := h.HandleRequest(ctx, req)
	if resp == nil {
		return nil, true, denied, nil
	}
	return encodeRPC(*resp), false, denied, nil
}

func encodeRPC(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimSpace(buf.Bytes())
}
