// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
)

func TestModelAccountsCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, dir := range []string{".codex", ".claude", ".gemini", ".local/share/opencode"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "org.sqlite3")
	mgr, err := org.Open(path, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	hash, _ := auth.HashPassword("pw-0123456789", 1000)
	if err := mgr.Bootstrap(ctx, "boss", hash, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateUser(ctx, "boss", pyjson.NewObject("username", "demo", "password", "pw-0123456789", "role", "member")); err != nil {
		t.Fatal(err)
	}
	bossID, _ := mgr.UserIDFor(ctx, "boss")
	dsh := modelaccounts.Account{ID: "ma_dddddddddd", Label: "DSH key", Harness: "dsh", Method: "api_key", KeyEnv: "DSH_API_KEY",
		AllMembers: true, AllProjects: true}
	doc := modelaccounts.Data{
		Accounts: []modelaccounts.Account{{ID: "ma_52496a8917", Label: "RP_Relay", Harness: "codex", Method: "subscription",
			ConfigDir: "/tmp/relay", AllMembers: false, AllProjects: true}, dsh},
		ServerDefaults: map[string]string{"codex": "ma_52496a8917"},
		Switching:      map[string]modelaccounts.SwitchPolicy{"codex": {Mode: "auto", Order: []string{"ma_52496a8917", "server"}}},
	}
	raw, _ := json.Marshal(doc)
	if err := mgr.SetOption(ctx, "boss", modelaccounts.OptionKey, string(raw), "", nil); err != nil {
		t.Fatal(err)
	}
	mgr.Close()

	run := func(args ...string) (int, string, string) {
		var out, errw bytes.Buffer
		code := modelAccountsCommand(append([]string{"--org-db", path}, args...), &out, &errw)
		return code, out.String(), errw.String()
	}
	load := func() modelaccounts.Data {
		m, err := org.Open(path, 1)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		d, err := (&modelaccounts.Store{Opts: m}).Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if code, _, _ := run(); code != 2 {
		t.Fatal("usage")
	}
	if code, out, _ := run("show"); code != 0 || !strings.Contains(out, "RP_Relay") {
		t.Fatalf("show: %d %s", code, out)
	}
	if code, _, errw := run("to-personal", "--id", "ma_52496a8917", "--owner", "ghost"); code != 2 || !strings.Contains(errw, "ghost") {
		t.Fatalf("unknown owner: %d %s", code, errw)
	}
	if code, _, errw := run("ensure-host", "--harness", "dsh"); code != 2 || !strings.Contains(errw, "dsh") {
		t.Fatalf("dsh: %d %s", code, errw)
	}
	// Dry runs save nothing.
	if code, out, _ := run("--dry-run", "ensure-host"); code != 0 || !strings.Contains(out, "dry run") || !strings.Contains(out, `"Host": true`) {
		t.Fatalf("dry run: %d %s", code, out)
	}
	if code, _, errw := run("--dry-run", "to-personal", "--host", "codex", "--owner", "boss"); code != 1 || !strings.Contains(errw, "ensure-host") {
		t.Fatalf("no entry yet: %d %s", code, errw)
	}
	if d := load(); len(d.Accounts) != 2 || d.ServerDefaults["codex"] == "" {
		t.Fatal("dry run saved")
	}
	// Production migration sequence: host entries, relay account first (stays the Codex default), then the entries.
	if code, _, errw := run("--actor", "boss", "ensure-host"); code != 0 {
		t.Fatalf("ensure-host: %s", errw)
	}
	if code, _, errw := run("--actor", "boss", "to-personal", "--id", "ma_52496a8917", "--owner", "boss"); code != 0 {
		t.Fatalf("to-personal: %s", errw)
	}
	for _, h := range []string{"claude", "codex", "gemini", "opencode"} {
		if code, _, errw := run("--actor", "boss", "to-personal", "--host", h, "--owner", bossID); code != 0 {
			t.Fatalf("to-personal %s: %s", h, errw)
		}
	}
	if code, _, _ := run("to-personal", "--id", "ma_52496a8917", "--owner", "boss"); code != 1 {
		t.Fatal("twice")
	}
	// Again: nothing to do, nothing saved (no second audit entry).
	if code, out, _ := run("--actor", "boss", "ensure-host"); code != 0 || !strings.Contains(out, "unchanged") {
		t.Fatalf("ensure-host again: %s", out)
	}
	d := load()
	a, _ := d.Find("ma_52496a8917")
	if a.OwnerUserID != bossID || a.ConfigDir != "/tmp/relay" || d.ServerDefaults != nil || d.PersonalDefault(bossID, "codex") != a.ID {
		t.Fatalf("converted: %+v %+v", a, d)
	}
	// RP_Relay, DSH, and five host entries (antigravity stays server-scoped).
	if len(d.Accounts) != 7 {
		t.Fatalf("accounts: %+v", d.Accounts)
	}
	for _, h := range []string{"claude", "codex", "gemini", "opencode"} {
		host, ok := d.HostAccountOf(h)
		if !ok || host.OwnerUserID != bossID || host.EffectiveScope() != modelaccounts.ScopePersonal || host.ConfigDir == "" {
			t.Fatalf("%s: %+v", h, host)
		}
		if h != "codex" && d.PersonalDefault(bossID, h) != host.ID {
			t.Fatalf("%s default: %q", h, d.PersonalDefault(bossID, h))
		}
		if d.ResolveDefault(bossID, "", h) == "" || d.ResolveDefault("usr_other", "", h) != "" {
			t.Fatalf("%s resolution", h)
		}
	}
	if o := d.Switching["codex"].Order; len(o) != 2 || o[0] != "ma_52496a8917" || o[1] == "server" {
		t.Fatalf("switching order: %v", o)
	}
	if got, _ := d.Find(dsh.ID); got.EffectiveScope() != modelaccounts.ScopeServer || !got.AllMembers || got.KeyEnv != "DSH_API_KEY" {
		t.Fatalf("dsh untouched: %+v", got)
	}
	m, _ := org.Open(path, 1)
	defer m.Close()
	entries, _ := m.ListAudit(ctx, 50)
	seen := map[string]int{}
	for _, e := range entries {
		if o, ok := e.(*pyjson.Object); ok {
			seen[pyjson.Str(o.Value("action"))]++
		}
	}
	if seen["model_account.host_ensure"] != 1 || seen["model_account.to_personal"] != 5 {
		t.Fatalf("audit: %v", seen)
	}
}
