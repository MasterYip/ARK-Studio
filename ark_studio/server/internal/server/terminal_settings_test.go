// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func setTerminals(t *testing.T, app *App, body map[string]any) map[string]any {
	t.Helper()
	r := gpuCall(t, app, "POST", terminalSettingsPath, body, sessionCookie(app, "owner"))
	if r.code != 200 {
		t.Fatalf("terminal settings %v: %d %s", body, r.code, r.raw)
	}
	return r.body["terminal"].(map[string]any)
}

// Terminals are off until an admin turns them on: the list says so, and
// nothing starts through either terminal API.
func TestTerminalsOffByDefault(t *testing.T) {
	t.Parallel()
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	owner := as(app, "owner", team)
	r := gpuCall(t, app, "GET", shellsPath, nil, owner)
	if r.code != 200 || r.body["enabled"] != false || r.body["can_enable"] != true {
		t.Fatalf("list while off: %d %s", r.code, r.raw)
	}
	// A project admin who is not an organization admin cannot turn them on.
	if r := gpuCall(t, app, "GET", shellsPath, nil, as(app, "ana", team)); r.code != 200 || r.body["can_enable"] != false {
		t.Fatalf("ana's list while off: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, owner); r.code != 403 || r.errCode() != "TERMINAL_DISABLED" {
		t.Fatalf("create while off: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/workspace/terminals", map[string]any{"command": "echo hi"}, owner); r.code != 403 ||
		r.errCode() != "TERMINAL_DISABLED" {
		t.Fatalf("one-command terminal while off: %d %s", r.code, r.raw)
	}
	if n := len(app.Shells.List(team, "owner").Value("terminals").([]any)); n != 0 {
		t.Fatalf("%d terminals started", n)
	}
	got := setTerminals(t, app, map[string]any{})
	if got["enabled"] != false || got["default_enabled"] != false {
		t.Fatalf("settings %v", got)
	}
}

// Only organization admins change the switch; never a member, an agent token
// or a paired device. Changes are audited.
func TestTerminalSettingsAccess(t *testing.T) {
	t.Parallel()
	app, team := adminApp(t)
	for name, h := range map[string]map[string]string{
		"project admin": as(app, "ana", team),
		"viewer":        as(app, "vic", team),
		"agent token":   {"X-ARK-Token": app.AgentToken(), "X-ARK-Project": team},
	} {
		for _, method := range []string{"GET", "POST"} {
			if r := gpuCall(t, app, method, terminalSettingsPath, map[string]any{"enabled": true}, h); r.code < 400 {
				t.Fatalf("%s %s: %d %s", name, method, r.code, r.raw)
			}
		}
	}
	if s, _ := app.terminalSettings(t.Context()); s.Enabled {
		t.Fatal("someone without the right turned terminals on")
	}
	if got := setTerminals(t, app, map[string]any{"enabled": true}); got["enabled"] != true {
		t.Fatalf("enable: %v", got)
	}
	rows := orgRows(t, app, "SELECT action, detail_json FROM audit WHERE action='org.terminal'")
	if len(rows) != 1 || !strings.Contains(rows[0].Str("detail_json"), `"enabled": true`) {
		t.Fatalf("audit %v", rows)
	}
	// A terminal account is a Linux feature; root and system accounts are refused.
	if runtime.GOOS != "linux" {
		r := gpuCall(t, app, "POST", terminalSettingsPath, map[string]any{"account": "builder"}, sessionCookie(app, "owner"))
		if r.code != 400 || r.errCode() != "TERMINAL_ACCOUNT_UNSUPPORTED" {
			t.Fatalf("account off Linux: %d %s", r.code, r.raw)
		}
	} else if r := gpuCall(t, app, "POST", terminalSettingsPath, map[string]any{"account": "root"}, sessionCookie(app, "owner")); r.code != 400 {
		t.Fatalf("root as the terminal account: %d %s", r.code, r.raw)
	}
}

// A server that runs as root never opens a root shell.
func TestTerminalNeverRoot(t *testing.T) {
	old := serverIsRoot
	serverIsRoot = func() bool { return true }
	t.Cleanup(func() { serverIsRoot = old })
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	setTerminals(t, app, map[string]any{"enabled": true})
	owner := as(app, "owner", team)
	if r := gpuCall(t, app, "POST", shellsPath, map[string]any{}, owner); r.code != 403 || r.errCode() != "TERMINAL_ROOT" {
		t.Fatalf("root shell: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/workspace/terminals", map[string]any{"command": "id"}, owner); r.code != 403 ||
		r.errCode() != "TERMINAL_ROOT" {
		t.Fatalf("root command: %d %s", r.code, r.raw)
	}
	if n := len(app.Shells.List(team, "owner").Value("terminals").([]any)); n != 0 {
		t.Fatalf("%d terminals started", n)
	}
}

// Turning terminals off hangs up the open ones.
func TestTerminalsOffHangsUp(t *testing.T) {
	t.Parallel()
	shellsSupported(t)
	app, team := adminApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	setTerminals(t, app, map[string]any{"enabled": true})
	owner := as(app, "owner", team)
	body := map[string]any{}
	if runtime.GOOS == "windows" {
		body["shell"] = "powershell"
	}
	r := gpuCall(t, app, "POST", shellsPath, body, owner)
	if r.code != 200 {
		t.Fatalf("create: %d %s", r.code, r.raw)
	}
	id := r.body["terminal"].(map[string]any)["id"].(string)
	s := app.Shells.Lookup(id)
	setTerminals(t, app, map[string]any{"enabled": false})
	select {
	case <-s.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the terminal still runs after terminals were turned off")
	}
	if r := gpuCall(t, app, "POST", shellsPath+"/"+id+"/ticket", map[string]any{}, owner); r.code != 403 {
		t.Fatalf("ticket while off: %d %s", r.code, r.raw)
	}
	waitAudit(t, app, "terminal.close")
}
