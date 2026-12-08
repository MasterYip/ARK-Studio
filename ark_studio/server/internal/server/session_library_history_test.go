// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
)

func TestLibraryContinueTransfersFullStoredHistory(t *testing.T) {
	app, dir := localGPUApp(t)
	library := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(library, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const external = "ark-ses-library42"
	write(filepath.Join(library, external+".json"), `{"id":"ark-ses-library42","agent":"echo","owner":"owner","shared":true}`)
	payload := strings.Repeat("{\"t\":\"early context\"}\n", 4500) + "{\"tool\":\"middle unique tool result\"}\n" + strings.Repeat("{\"t\":\"after context\"}\n", 4500)
	write(filepath.Join(library, external+".jsonl"), payload)
	const mirror = "s_mirror1234"
	old := filepath.Join(library, "internal", mirror)
	if err := os.MkdirAll(old, 0755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(old, "meta.json"), `{"id":"s_mirror1234","prompt":"mirror original message","platform":"echo","actor":"owner","shared":true}`)
	write(filepath.Join(old, "stdout.jsonl"), payload)
	write(filepath.Join(old, "stderr.jsonl"), "mirror terminal error\n")
	ids := []string{external, mirror}
	for i := 0; i < len(ids); i++ {
		id := ids[i]
		r := gpuCall(t, app, "POST", "/api/session-contexts/"+id+"/continue", map[string]any{"platform": "echo", "mode": "seed", "text": "specific followup"}, nil)
		if r.code != 200 {
			t.Fatalf("%s response: %d %s", id, r.code, r.raw)
		}
		data := r.body["session"].(map[string]any)
		s, err := app.Sessions.Get(data["id"].(string))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(s.Folder, "handoff-fork.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), payload) {
			t.Fatal("stored events missing", id)
		}
		if id == mirror && (!strings.Contains(string(raw), "mirror original message") || !strings.Contains(string(raw), "mirror terminal error")) {
			t.Fatal("incomplete mirror handoff")
		}
		prompt := data["prompt"].(string)
		if len(prompt) > 25000 || !strings.Contains(prompt, "specific followup") || !strings.Contains(prompt, "next_offset") {
			t.Fatal("invalid model kickoff")
		}
		if id == external {
			// Continue the resulting managed session from the library a second
			// time. Its middle records exist only in the inherited snapshot.
			ids = append(ids, s.ID)
		}
		_, _ = app.Sessions.Close(s.ID)
		waitEnded(t, app, s.ID)
	}
}

func TestLibrarySeedAppliesLaunchSettings(t *testing.T) {
	modelAccountsTestEnv(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_TASK_OPENCODE_COMMAND", `"`+filepath.ToSlash(exe)+`" -test.run=^$ -- "{prompt}"`)
	t.Setenv("ARK_TASK_OPENCODE_EFFORTS", "low,high")
	app, dir := localGPUApp(t)
	closeSessionsAtEnd(t, app)
	library := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(library, 0755); err != nil {
		t.Fatal(err)
	}
	const id = "ark-ses-launchopts"
	for name, data := range map[string]string{
		id + ".json":  `{"id":"ark-ses-launchopts","agent":"echo","owner":"owner","shared":true,"title":"old title"}`,
		id + ".jsonl": "{\"message\":\"earlier history\"}\n",
	} {
		if err := os.WriteFile(filepath.Join(library, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	account := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"harness": "opencode", "label": "isolated test", "method": "api_key", "key_env": "RELAY_KEY",
		"all_projects": true, "all_members": true,
	}, nil)
	if account.code != 200 {
		t.Fatalf("create account: %d %s", account.code, account.raw)
	}
	accountID := account.body["account"].(map[string]any)["id"]
	path := "/api/session-contexts/" + id + "/continue"
	body := map[string]any{
		"mode": "seed", "platform": "opencode", "model": "test-model", "agent": "test-agent", "model_account": accountID,
		"effort": "high", "access_mode": "full_access", "task": "T-0112", "title": "Selected title", "cwd": "analysis",
		"start":  map[string]any{"id": "my-start", "title": "Custom start", "text": "my start instructions"},
		"prompt": "specific next request", "context": []any{map[string]any{"kind": "text", "text": "extra pasted context"}},
		"client_request_id": "library-launch-20261201",
		"fork_native_id":    "must-not-inherit-user-chosen-id", "parent_id": "must-not-inherit-user-chosen-lineage",
	}
	r := gpuCall(t, app, "POST", path, body, nil)
	sid := startedID(t, r)
	s := r.body["session"].(map[string]any)
	for field, want := range map[string]any{"platform": "opencode", "model": "test-model", "model_account": accountID, "effort": "high",
		"access_mode": "full_access", "agent": "test-agent", "task_ref": "T-0112", "title": "Selected title", "cwd": "analysis", "parent_id": ""} {
		if s[field] != want {
			t.Errorf("%s = %v, want %v", field, s[field], want)
		}
	}
	actual, _ := app.Sessions.Get(sid)
	if v := app.Sessions.MetaValue(actual, "fork_native_id"); v != nil {
		t.Fatal("client-specified native provider identity", v)
	}
	start, ok := app.Sessions.MetaValue(actual, "start").(*pyjson.Object)
	if !ok || start.Value("title") != "Custom start" || !strings.Contains(pyjson.Str(start.Value("text")), "my start instructions") {
		t.Fatalf("start: %v", start)
	}
	for _, marker := range []string{"earlier history", "specific next request", "extra pasted context"} {
		if !strings.Contains(s["prompt"].(string), marker) {
			t.Errorf("model kickoff missing %q", marker)
		}
	}
	again := gpuCall(t, app, "POST", path, body, nil)
	if startedID(t, again) != sid || again.body["deduplicated"] != true || again.body["mode"] != "seed" {
		t.Fatal("duplicate library request started another session")
	}
	delete(body, "client_request_id")
	body["worktree"] = "other"
	if r := gpuCall(t, app, "POST", path, body, nil); r.code != 400 || !strings.Contains(r.raw, "leave cwd empty") {
		t.Fatalf("worktree validation: %d %s", r.code, r.raw)
	}
	delete(body, "worktree")
	body["model_account"] = "missing-account"
	if r := gpuCall(t, app, "POST", path, body, nil); r.code != 409 || !strings.Contains(r.raw, "MODEL_ACCOUNT_NOT_FOUND") {
		t.Fatalf("account validation: %d %s", r.code, r.raw)
	}
	// This browser route does not grant a personal agent token a new
	// launch path, even on a local server where sign-in is optional.
	token, err := app.Org.CreateAgentToken(context.Background(), org.LocalUsername, pyjson.NewObject("label", "library test", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Authorization": "Bearer " + pyjson.Str(token.Value("token"))}
	if r := gpuCall(t, app, "POST", path, map[string]any{"mode": "seed", "platform": "echo", "prompt": "go"}, headers); r.code != 403 {
		t.Fatalf("personal bearer: %d %s", r.code, r.raw)
	}

}

func TestLibrarySeedRespectsSourceVisibility(t *testing.T) {
	app, team := permApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	owner := as(app, "owner", team)
	id := startEcho(t, app, owner, nil)["id"].(string)
	path := "/api/session-contexts/" + id + "/continue"
	seed := map[string]any{"mode": "seed", "platform": "echo", "title": "new", "prompt": "continue"}
	if r := gpuCall(t, app, "POST", path, seed, as(app, "ana", team)); r.code != 404 || r.errCode() != "SESSION_NOT_ACCESSIBLE" {
		t.Fatalf("writer may not seed another person's private history: %d %s", r.code, r.raw)
	}
	token, err := app.Org.CreateAgentToken(context.Background(), "owner", pyjson.NewObject("label", "test library", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Authorization": "Bearer " + pyjson.Str(token.Value("token")), "X-ARK-Project": team}
	if r := gpuCall(t, app, "POST", path, seed, headers); r.code != 401 && r.code != 403 {
		t.Fatalf("personal bearer on account server: %d %s", r.code, r.raw)
	}
}
