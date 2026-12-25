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

// attachSessionMCPWithEnv delegates `ark-server mcp` wiring to the unified
// HarnessContextDriver (T-0941: Claude, Codex, ACP, Gemini, DSH, OpenCode, Cursor).
func attachSessionMCPWithEnv(s *Session, presetID string, argv []string, env []string, codexApp, isACP bool) ([]string, []string, bool) {
	if s == nil || !autoMCPEnabled(env) {
		return argv, env, false
	}
	bin := resolveArkServerBin()
	if bin == "" {
		return argv, env, false
	}
	cfgPath, err := writeSessionMCPConfig(s.Folder, bin)
	if err != nil {
		return argv, env, false
	}
	workspace := ""
	if s.Folder != "" {
		workspace = filepath.Join(s.Folder, "workspace")
	}
	patch := DriverForMode(presetID, isACP).AttachMCP(MCPConfig{
		SessionDir: s.Folder,
		Workspace:  workspace,
		BinaryPath: bin,
		ConfigPath: cfgPath,
		CodexApp:   codexApp,
		IsACP:      isACP,
	}, argv, env)
	return patch.Argv, patch.Env, patch.Attached
}

// attachSessionMCP preserves the 2-return signature for callers/tests that only inspect argv.
func attachSessionMCP(s *Session, presetID string, argv []string, env []string, codexApp, isACP bool) ([]string, bool) {
	outArgv, _, ok := attachSessionMCPWithEnv(s, presetID, argv, env, codexApp, isACP)
	return outArgv, ok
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
