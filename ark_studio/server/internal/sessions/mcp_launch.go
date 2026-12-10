// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
)

// resolveArkServerBin returns the path to the running ark-server binary when
// it is suitable for spawning `ark-server mcp` (skips `*.test` binaries in unit tests
// unless ARK_MCP_BIN is explicitly set).
func resolveArkServerBin() string {
	if explicit := strings.TrimSpace(os.Getenv("ARK_MCP_BIN")); explicit != "" {
		return explicit
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	base := filepath.Base(exe)
	if strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe") {
		return ""
	}
	return exe
}

// autoMCPEnabled reports whether ARK should automatically attach `ark-server mcp`
// to launched CLI sessions (enabled by default when a write token/project is present;
// opt-out via ARK_AUTO_MCP=0 or false).
func autoMCPEnabled(env []string) bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("ARK_AUTO_MCP"))); v == "0" || v == "false" || v == "off" {
		return false
	}
	hasURL, hasProj, hasTok := false, false, false
	for _, kv := range env {
		switch {
		case strings.HasPrefix(kv, "ARK_URL=") && len(kv) > len("ARK_URL="):
			hasURL = true
		case strings.HasPrefix(kv, "ARK_PROJECT=") && len(kv) > len("ARK_PROJECT="):
			hasProj = true
		case (strings.HasPrefix(kv, "ARKT=") && len(kv) > len("ARKT=")) ||
			(strings.HasPrefix(kv, "ARK_AGENT_TOKEN=") && len(kv) > len("ARK_AGENT_TOKEN=")):
			hasTok = true
		}
	}
	return hasURL && hasProj && hasTok
}

// writeSessionMCPConfig writes a secret-free MCP config JSON inside the session
// directory (`ark-server mcp` inherits $ARK_URL/$ARKT/$ARK_PROJECT/$ARK_SESSION_ID
// from the child process environment).
func writeSessionMCPConfig(sessionFolder, bin string) (string, error) {
	cfgPath := filepath.Join(sessionFolder, "mcp-config.json")
	payload := map[string]any{
		"mcpServers": map[string]any{
			"ark": map[string]any{
				"command": bin,
				"args":    []string{"mcp"},
			},
		},
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		return "", err
	}
	return cfgPath, nil
}

// attachSessionMCP wires `ark-server mcp` into Claude, Codex, and ACP sessions
// when enabled and returns the updated argv plus whether MCP was attached.
func attachSessionMCP(s *Session, presetID string, argv []string, env []string, codexApp, isACP bool) ([]string, bool) {
	if s == nil || !autoMCPEnabled(env) {
		return argv, false
	}
	bin := resolveArkServerBin()
	if bin == "" {
		return argv, false
	}
	cfgPath, err := writeSessionMCPConfig(s.Folder, bin)
	if err != nil {
		return argv, false
	}
	if isACP {
		// ACP sessions pass mcpServers in session/new (antigravity_acp.go:acpMCPServers).
		return argv, true
	}
	switch presetID {
	case "claude":
		if len(argv) > 0 && !contains(argv, "--mcp-config") {
			out := make([]string, 0, len(argv)+2)
			out = append(out, argv[0], "--mcp-config", cfgPath)
			out = append(out, argv[1:]...)
			return out, true
		}
	case "codex":
		if len(argv) > 0 {
			cmdFlag := "mcp_servers.ark.command=" + strconvQuote(bin)
			argsFlag := `mcp_servers.ark.args=["mcp"]`
			insertAt := 1
			if !codexApp {
				if idx := indexOf(argv, "exec"); idx >= 0 {
					insertAt = idx + 1
				}
			}
			out := make([]string, 0, len(argv)+4)
			out = append(out, argv[:insertAt]...)
			out = append(out, "-c", cmdFlag, "-c", argsFlag)
			out = append(out, argv[insertAt:]...)
			return out, true
		}
	}
	return argv, false
}

// acpMCPServers builds the ACP session/new `mcpServers` array for Antigravity
// ACP and Generic ACP sessions when `ark-server mcp` is attached.
func (m *Manager) acpMCPServers(s *Session) []any {
	if s == nil {
		return []any{}
	}
	m.mu.Lock()
	attached := pyjson.Truthy(s.Meta.Value("mcp_attached"))
	m.mu.Unlock()
	if !attached {
		return []any{}
	}
	bin := resolveArkServerBin()
	if bin == "" {
		return []any{}
	}
	return []any{
		pyjson.NewObject(
			"name", "ark",
			"command", bin,
			"args", []any{"mcp"},
			"env", []any{},
		),
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
