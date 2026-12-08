// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestFormatConfigYAMLRoundTrip(t *testing.T) {
	raw := `enabled: true
default_scope: project
defaults:
  port: 2222
  user: alice
  timeout_seconds: 10
servers:
  - name: ssh-node
    host: 10.0.0.5
    port: 2222
    user: alice
    tags: [rtx4090, lab]
    note: "rack \"A\" line"
    scope: all
  - name: proj-only
    host: 10.0.0.6
    projects: [prj_alpha, prj_beta]
  - name: ext-adapter
    backend: external_script
    gpu: true
    enabled: true
    backend_config:
      script: /usr/local/bin/adapter.py
      timeout_seconds: 30
      probe: true
      inject_ark_env: false
queue:
  enabled: true
  state_dir: /tmp/ark-q
  poll_seconds: 5
  default_timeout_minutes: 120
  max_jobs_per_gpu: 1
  max_utilization_pct: 15
  min_free_memory_mb: 2048
  max_cpu_jobs_per_host: 4
  allow_colocation: true
  setup: "source ~/.bashrc"
  path_map:
    - from: /data/a
      to: /mnt/b
      servers: [ssh-node]
  env:
    PYTHONNOUSERSITE: "1"
`
	parsed, err := ParseYAML(raw)
	if err != nil {
		t.Fatalf("ParseYAML: %v", err)
	}
	v1, err := Validate(parsed)
	if err != nil {
		t.Fatalf("Validate 1: %v", err)
	}
	outYAML := FormatConfigYAML(v1)
	parsed2, err := ParseYAML(outYAML)
	if err != nil {
		t.Fatalf("round-trip ParseYAML failed: %v\nYAML:\n%s", err, outYAML)
	}
	v2, err := Validate(parsed2)
	if err != nil {
		t.Fatalf("round-trip Validate failed: %v\nYAML:\n%s", err, outYAML)
	}
	if string(pyjson.Dumps(v1)) != string(pyjson.Dumps(v2)) {
		t.Fatalf("round-trip mismatch:\nwant: %s\ngot:  %s", pyjson.Dumps(v1), pyjson.Dumps(v2))
	}
}

func TestAutoVisibleServersScopeRules(t *testing.T) {
	cfg := `enabled: true
servers:
  - name: open-a
    host: a.internal
  - name: iso-b
    host: b.internal
    scope: project
  - name: scoped-c
    host: c.internal
    projects: [prj_one, prj_two]
  - name: off-d
    host: d.internal
    enabled: false
`
	svc, _ := scopeService(t, cfg)
	if got := strings.Join(svc.AutoVisibleServers("prj_one"), ","); got != "open-a,scoped-c" {
		t.Fatalf("prj_one auto-visible = %q, want open-a,scoped-c", got)
	}
	if got := strings.Join(svc.AutoVisibleServers("prj_other"), ","); got != "open-a" {
		t.Fatalf("prj_other auto-visible = %q, want open-a", got)
	}

	strictCfg := "default_scope: project\n" + cfg
	svcStrict, _ := scopeService(t, strictCfg)
	if got := strings.Join(svcStrict.AutoVisibleServers("prj_other"), ","); got != "" {
		t.Fatalf("strict default_scope prj_other = %q, want empty", got)
	}
	if got := strings.Join(svcStrict.AutoVisibleServers("prj_one"), ","); got != "scoped-c" {
		t.Fatalf("strict default_scope prj_one = %q, want scoped-c", got)
	}
}

func TestUpsertAndToggleServerAtomicityAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gpu_servers.yaml")
	svc := &Service{ConfigPathOverride: path, Replay: true}
	t.Cleanup(svc.Close)

	// Creates config file from scratch when missing.
	res, err := svc.UpsertServer(pyjson.NewObject(
		"name", "box-1",
		"host", "10.1.2.3",
		"port", int64(2222),
		"user", "bob",
		"tags", "rtx4090, shared",
		"scope", "all",
	))
	if err != nil {
		t.Fatalf("UpsertServer create: %v", err)
	}
	if res.Value("enabled") != true || res.Value("count") != int64(1) {
		t.Fatalf("unexpected create reply: %s", pyjson.Dumps(res))
	}

	// Rejects relative / '..' script path for external_script.
	if _, err := svc.UpsertServer(pyjson.NewObject(
		"name", "bad-ext",
		"backend", "external_script",
		"backend_config", pyjson.NewObject("script", "/tmp/../etc/passwd"),
	)); err == nil {
		t.Fatal("expected error for '..' external_script path")
	}

	// Rejects credential field in backend_config.
	if _, err := svc.UpsertServer(pyjson.NewObject(
		"name", "bad-cred",
		"backend", "external_script",
		"backend_config", pyjson.NewObject("script", "/usr/local/bin/ok.py", "api_token", "secret"),
	)); err == nil {
		t.Fatal("expected error for credential field in backend_config")
	}

	// Update & rename box-1 -> box-2 and create backup file.
	res, err = svc.UpsertServer(pyjson.NewObject(
		"original_name", "box-1",
		"name", "box-2",
		"host", "10.1.2.4",
		"scope", "projects",
		"projects", []any{"prj_123"},
	))
	if err != nil {
		t.Fatalf("UpsertServer rename: %v", err)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatalf("expected backup file %s.bak: %v", path, err)
	}
	if got := strings.Join(svc.AutoVisibleServers("prj_123"), ","); got != "box-2" {
		t.Fatalf("renamed scoped server = %q, want box-2", got)
	}
	if got := strings.Join(svc.AutoVisibleServers("prj_other"), ","); got != "" {
		t.Fatalf("other project should not see projects-scoped box-2: %q", got)
	}

	// Toggle off then on.
	tog, err := svc.ToggleServer(pyjson.NewObject("name", "box-2", "enabled", false))
	if err != nil {
		t.Fatalf("ToggleServer off: %v", err)
	}
	if tog.Value("server").(*pyjson.Object).Value("enabled") != false {
		t.Fatalf("expected enabled=false: %s", pyjson.Dumps(tog))
	}
	if got := strings.Join(svc.AutoVisibleServers("prj_123"), ","); got != "" {
		t.Fatalf("disabled server should not be auto-visible: %q", got)
	}
}

func TestExternalScriptInjectsAdapterEnv(t *testing.T) {
	var seenEnv []string
	deps := BackendDeps{
		AdapterEnv: func() []string {
			return []string{"ARK_URL=http://127.0.0.1:8890", "ARK_SERVER_AGENT_TOKEN=tok_internal"}
		},
		ExecEnvRunner: func(_ context.Context, _ string, _ []string, _ []byte, extraEnv []string, _ int) CommandResult {
			seenEnv = append([]string(nil), extraEnv...)
			return CommandResult{Stdout: `{"ok": true, "gpus": []}`}
		},
	}
	srvDefault := pyjson.NewObject(
		"name", "qz-h200-4x",
		"host", "localhost",
		"backend", "external_script",
		"backend_config", pyjson.NewObject("script", "/usr/local/bin/adapter.py"),
	)
	b := BackendFor(srvDefault, deps)
	if _, err := b.Probe(context.Background(), srvDefault, 10); err != nil {
		t.Fatalf("Probe default: %v", err)
	}
	joined := strings.Join(seenEnv, ";")
	if !strings.Contains(joined, "ARK_URL=http://127.0.0.1:8890") || !strings.Contains(joined, "ARK_SERVER_AGENT_TOKEN=tok_internal") {
		t.Fatalf("expected ARK_URL and ARK_SERVER_AGENT_TOKEN in adapter env, got: %v", seenEnv)
	}

	// Opt-out via inject_ark_env: false must suppress env injection.
	seenEnv = nil
	srvOptOut := pyjson.NewObject(
		"name", "qz-optout",
		"host", "localhost",
		"backend", "external_script",
		"backend_config", pyjson.NewObject("script", "/usr/local/bin/adapter.py", "inject_ark_env", false),
	)
	if _, err := BackendFor(srvOptOut, deps).Probe(context.Background(), srvOptOut, 10); err != nil {
		t.Fatalf("Probe opt-out: %v", err)
	}
	if len(seenEnv) != 0 {
		t.Fatalf("expected empty env when inject_ark_env=false, got: %v", seenEnv)
	}
}

func TestFormatAndUpsertAccessPolicyFieldsRoundTrip(t *testing.T) {
	raw := `enabled: true
servers:
  - name: personal-box
    host: 10.0.1.1
    scope: owner
    owner: alice
  - name: team-box
    host: 10.0.1.2
    scope: users
    owner: alice
    allowed_users: [bob, carol]
    allowed_teams: [ml-core]
  - name: proj-box
    host: 10.0.1.3
    scope: projects
    projects: [prj_one]
`
	parsed, err := ParseYAML(raw)
	if err != nil {
		t.Fatalf("ParseYAML: %v", err)
	}
	v1, err := Validate(parsed)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	yamlOut := FormatConfigYAML(v1)
	parsed2, err := ParseYAML(yamlOut)
	if err != nil {
		t.Fatalf("round-trip ParseYAML: %v\n%s", err, yamlOut)
	}
	v2, err := Validate(parsed2)
	if err != nil {
		t.Fatalf("round-trip Validate: %v\n%s", err, yamlOut)
	}
	if string(pyjson.Dumps(v1)) != string(pyjson.Dumps(v2)) {
		t.Fatalf("round-trip mismatch:\nwant: %s\ngot:  %s", pyjson.Dumps(v1), pyjson.Dumps(v2))
	}

	dir := t.TempDir()
	svc := &Service{ConfigPathOverride: filepath.Join(dir, "gpu_servers.yaml"), Replay: true}
	t.Cleanup(svc.Close)

	if _, err := svc.UpsertServer(pyjson.NewObject(
		"name", "u-box",
		"host", "10.0.2.1",
		"scope", "users",
		"owner", "alice",
		"allowed_users", "bob, carol",
		"allowed_teams", []any{"vision"},
	)); err != nil {
		t.Fatalf("UpsertServer users: %v", err)
	}
	adm, err := svc.AdminServersFor(true)
	if err != nil {
		t.Fatalf("AdminServersFor: %v", err)
	}
	srvs := adm.Value("servers").([]any)
	if len(srvs) != 1 {
		t.Fatalf("expected 1 server, got %d", len(srvs))
	}
	srv := srvs[0].(*pyjson.Object)
	if srv.Value("owner") != "alice" || srv.Value("visibility") != "users" || srv.Value("effective_scope") != "users" {
		t.Fatalf("unexpected admin view: %s", pyjson.Dumps(srv))
	}
}
