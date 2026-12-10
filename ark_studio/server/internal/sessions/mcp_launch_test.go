// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestAttachSessionMCP(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ARK_MCP_BIN", "/usr/local/bin/ark-server")
	s := &Session{ID: "s_mcptest", Folder: dir, Meta: pyjson.NewObject("id", "s_mcptest")}
	env := []string{"ARK_URL=http://127.0.0.1:8443", "ARK_PROJECT=prj_demo", "ARKT=tok_secret"}

	// Claude Code receives --mcp-config pointing to a secret-free mcp-config.json.
	claudeArgv, ok := attachSessionMCP(s, "claude", []string{"claude", "-p", "hi"}, env, false, false)
	if !ok {
		t.Fatal("expected claude MCP attach")
	}
	if len(claudeArgv) < 4 || claudeArgv[1] != "--mcp-config" {
		t.Fatalf("unexpected claude argv: %v", claudeArgv)
	}
	rawCfg, err := os.ReadFile(filepath.Join(dir, "mcp-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawCfg), "tok_secret") {
		t.Fatalf("mcp-config.json must never contain session tokens")
	}
	if !strings.Contains(string(rawCfg), `"/usr/local/bin/ark-server"`) {
		t.Fatalf("mcp-config.json missing ark-server bin: %s", string(rawCfg))
	}

	// Codex receives -c mcp_servers.ark.command & args.
	codexArgv, ok := attachSessionMCP(s, "codex", []string{"codex", "exec", "hi"}, env, false, false)
	if !ok || !contains(codexArgv, `mcp_servers.ark.args=["mcp"]`) {
		t.Fatalf("unexpected codex argv: %v (ok=%v)", codexArgv, ok)
	}

	// ACP attaches via session/new mcpServers.
	m := &Manager{sessions: map[string]*Session{s.ID: s}}
	s.Meta.Set("mcp_attached", true)
	servers := m.acpMCPServers(s)
	if len(servers) != 1 {
		t.Fatalf("expected 1 ACP MCP server, got %d", len(servers))
	}
}
