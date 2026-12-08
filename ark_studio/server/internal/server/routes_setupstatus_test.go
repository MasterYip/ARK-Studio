// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func setupChecksByID(t *testing.T, r gpuReply) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	list, _ := r.body["checks"].([]any)
	for _, x := range list {
		m := x.(map[string]any)
		for _, k := range []string{"id", "label", "ok", "level", "state", "detail", "fix", "fix_by"} {
			if _, ok := m[k]; !ok {
				t.Fatalf("check without %s: %v", k, m)
			}
		}
		out[m["id"].(string)] = m
	}
	return out
}

// GET /api/setup/status and its agent twin: the checks, the summary, and no
// secret in the answer.
func TestSetupStatus(t *testing.T) {
	const secret = "sk-setup-status-secret-0123456789"
	root := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", filepath.Join(root, "private"))
	t.Setenv("DEEPSEEK_API_KEY", secret)
	t.Setenv("HTTPS_PROXY", "http://user:proxy-pass@proxy.example.test:3128")
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "v9.9.0", "html_url": "https://example.test/r", "assets": []}`))
	}))
	defer gh.Close()
	t.Setenv("ARK_APP_RELEASE_API", gh.URL)

	app, _ := localGPUApp(t)
	app.Cfg.ReleaseVersion = "2.1.9"
	// One CLI preset that is not installed: the catalog reports it missing.
	app.Providers.Presets = []*pyjson.Object{pyjson.NewObject("id", "claude", "label", "Claude Code",
		"command", []any{"ark-test-no-such-cli"})}
	app.appRelease.resolve(context.Background())

	r := gpuCall(t, app, "GET", setupStatusPath, nil, nil)
	if r.code != 200 {
		t.Fatalf("status: %d %s", r.code, r.raw)
	}
	if strings.Contains(r.raw, secret) || strings.Contains(r.raw, "proxy-pass") || strings.Contains(r.raw, "proxy.example.test") {
		t.Fatalf("secret in the answer: %s", r.raw)
	}
	checks := setupChecksByID(t, r)
	if c := checks["agent_cli"]; c == nil || c["ok"] != false || c["level"] != "required" || c["state"] != "missing" || c["fix"] == "" {
		t.Fatalf("agent_cli: %v", c)
	}
	if c := checks["cli.claude"]; c == nil || c["ok"] != false || c["label"] != "Claude Code" {
		t.Fatalf("cli.claude: %v", c)
	}
	if c := checks["assistant_key"]; c == nil || c["ok"] != true || !strings.Contains(c["detail"].(string), "global") {
		t.Fatalf("assistant_key: %v", c)
	}
	if c := checks["network"]; c == nil || c["ok"] != true || !strings.Contains(c["detail"].(string), "HTTPS_PROXY") {
		t.Fatalf("network: %v", c)
	}
	if c := checks["updates"]; c == nil || c["ok"] != false || c["state"] != "available" || !strings.Contains(c["detail"].(string), "9.9.0") {
		t.Fatalf("updates: %v", c)
	}
	if c := checks["project_setup"]; c == nil || c["ok"] != false {
		t.Fatalf("project_setup: %v", c)
	}
	for _, id := range []string{"tool.git", "tool.node", "tool.ssh", "tool.rg", "tool.ffmpeg"} {
		if checks[id] == nil {
			t.Fatalf("missing %s: %s", id, r.raw)
		}
	}
	if r.body["ready"] != false || r.body["mode"] != "local" {
		t.Fatalf("summary: %s", r.raw)
	}
	notReady, _ := r.body["not_ready"].([]any)
	joined := ""
	for _, x := range notReady {
		joined += x.(string) + ","
	}
	if !strings.Contains(joined, "agent_cli,") || !strings.Contains(joined, "updates,") || strings.Contains(joined, "tool.ffmpeg") {
		t.Fatalf("not_ready: %v", notReady)
	}

	// The agent route answers the same checks for a token holder.
	agent := gpuCall(t, app, "GET", agentSetupStatusPath, nil, map[string]string{"Authorization": "Bearer " + app.AgentToken()})
	if agent.code != 200 || setupChecksByID(t, agent)["agent_cli"] == nil {
		t.Fatalf("agent status: %d %s", agent.code, agent.raw)
	}
	if strings.Contains(agent.raw, secret) {
		t.Fatalf("secret in the agent answer")
	}
	// Without a token the agent route refuses.
	if anon := gpuCall(t, app, "GET", agentSetupStatusPath, nil, nil); anon.code != 401 && anon.code != 403 {
		t.Fatalf("agent route without token: %d %s", anon.code, anon.raw)
	}
}

func TestSetupStatusVersionLess(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"2.1.9", "2.1.10", true}, {"2.1.10", "2.1.9", false}, {"2.1.9", "2.1.9", false}, {"2.1", "2.1.1", true}, {"2.2.0-rc1", "2.2.0", false}} {
		if got := versionLess(c.a, c.b); got != c.want {
			t.Fatalf("versionLess(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestSetupStatusRoutesListed(t *testing.T) {
	want := map[string]bool{"goonly:exact:" + agentSetupStatusPath: true, "goonly:exact:" + setupStatusPath: true}
	for _, r := range GoOnlyRoutes {
		delete(want, r.ID)
	}
	if len(want) > 0 {
		t.Fatalf("missing from GoOnlyRoutes: %v", want)
	}
}

func TestSetupCommandName(t *testing.T) {
	for in, want := range map[string]string{`C:\Users\user\codex.exe`: "codex", "/usr/local/bin/claude": "claude", "gemini.cmd": "gemini", "": ""} {
		if got := setupCommandName(in); got != want {
			t.Fatalf("setupCommandName(%q) = %q", in, got)
		}
	}
}

// With sign-in: the org owner sees the checks; a member who is admin of
// her own project gets 403.
func TestSetupStatusOrgAdminOnly(t *testing.T) {
	app, teamID, anaID := peopleApp(t)
	owner := sessionCookie(app, "owner")
	owner["X-ARK-Project"] = teamID
	if r := gpuCall(t, app, "GET", setupStatusPath, nil, owner); r.code != 200 || r.body["mode"] != "server" {
		t.Fatalf("owner: %d %s", r.code, r.raw)
	}
	ana := sessionCookie(app, "ana")
	ana["X-ARK-Project"] = anaID
	r := gpuCall(t, app, "GET", setupStatusPath, nil, ana)
	if r.code != 403 || r.errCode() != "SETUP_STATUS_ADMIN" || r.body["checks"] != nil {
		t.Fatalf("project admin: %d %s", r.code, r.raw)
	}
}
