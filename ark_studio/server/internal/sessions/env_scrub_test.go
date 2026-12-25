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

func TestBuildEnvScrubsHostSecretsAndForbiddenOverrides(t *testing.T) {
	scrubbed := map[string]string{
		"ARK_ORG_DB":                     "/home/user/.ark/org/org.sqlite3",
		"ARK_GPU_SERVERS_CONFIG":         "/home/user/.ark/gpu_servers.yaml",
		"ARK_GPU_QUEUE_DB":               "/home/user/.ark/gpu_queue.sqlite3",
		"ARK_PRIVATE_DIR":                "/home/user/.ark/private",
		"ARK_SERVER_AGENT_TOKEN":         "srv_secret_tok",
		"SSH_AUTH_SOCK":                  "/tmp/ssh-agent.sock",
		"SSH_AGENT_PID":                  "4242",
		"KUBECONFIG":                     "/home/user/.kube/config",
		"AWS_ACCESS_KEY_ID":              "AKIAIOSFODNN7EXAMPLE",
		"AWS_SECRET_ACCESS_KEY":          "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		"AWS_SESSION_TOKEN":              "aws-session-token",
		"AWS_PROFILE":                    "prod-admin",
		"GOOGLE_APPLICATION_CREDENTIALS": "/home/user/.config/gcloud/sa.json",
	}
	for k, v := range scrubbed {
		t.Setenv(k, v)
	}
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")

	root := t.TempDir()
	m := &Manager{
		Root: root,
		Presets: []*pyjson.Object{
			pyjson.NewObject("id", "echo", "label", "Echo", "command", []any{"echo", "{prompt}"}),
		},
	}
	sessDir := filepath.Join(root, "s_scrub1")
	wsDir := filepath.Join(sessDir, "workspace")
	if err := os.MkdirAll(filepath.Join(wsDir, "artifacts"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_scrub1",
		Folder: sessDir,
		Meta: pyjson.NewObject(
			"id", "s_scrub1",
			"platform", "echo",
			"access_mode", "read_only",
		),
	}
	h := &Hooks{
		AgentConfig: func(actor string) (*pyjson.Object, error) {
			return pyjson.NewObject("presets", pyjson.NewObject(
				"echo", pyjson.NewObject("env", pyjson.NewObject(
					"LD_PRELOAD", "/tmp/evil.so",
					"PATH", "/tmp/hijack",
					"NODE_OPTIONS", "--require=/tmp/evil.js",
					"DYLD_INSERT_LIBRARIES", "/tmp/evil.dylib",
					"ARK_ORG_DB", "/tmp/override.db",
					"ARKT", "forged-token",
					"OPENAI_API_KEY", "sk-benign-1234",
				)),
			)), nil
		},
	}

	envList := m.buildEnv(h, s, pyjson.NewObject("id", "prj_test", "path", root),
		"http://127.0.0.1:8765/api/task-agent/v1", "read_tok_1", wsDir, filepath.Join(wsDir, "artifacts"), "ana")
	got := map[string]string{}
	for _, kv := range envList {
		if i := strings.Index(kv, "="); i > 0 {
			got[kv[:i]] = kv[i+1:]
		}
	}

	for k := range scrubbed {
		if v, exists := got[k]; exists {
			t.Errorf("expected inherited host secret %s to be stripped, got %q", k, v)
		}
	}
	for _, forbidden := range []string{"LD_PRELOAD", "NODE_OPTIONS", "DYLD_INSERT_LIBRARIES", "ARKT"} {
		if v, exists := got[forbidden]; exists {
			t.Errorf("expected forbidden override %s to be blocked, got %q", forbidden, v)
		}
	}
	if got["PATH"] == "/tmp/hijack" || got["PATH"] == "" {
		t.Errorf("expected PATH to stay intact and not be hijacked, got %q", got["PATH"])
	}
	if got["HTTP_PROXY"] != "http://127.0.0.1:7890" || got["HTTPS_PROXY"] != "http://127.0.0.1:7890" || got["NO_PROXY"] != "127.0.0.1,localhost" {
		t.Errorf("expected proxy env vars to be preserved, got HTTP_PROXY=%q HTTPS_PROXY=%q NO_PROXY=%q",
			got["HTTP_PROXY"], got["HTTPS_PROXY"], got["NO_PROXY"])
	}
	if got["OPENAI_API_KEY"] != "sk-benign-1234" {
		t.Errorf("expected benign provider env OPENAI_API_KEY preserved, got %q", got["OPENAI_API_KEY"])
	}
	if got["ARK_TASK_SESSION"] != "s_scrub1" || got["ARK_PROJECT"] != "prj_test" || got["ARK_READ_TOKEN"] != "read_tok_1" {
		t.Errorf("expected explicit ARK session env vars preserved, got session=%q project=%q read_token=%q",
			got["ARK_TASK_SESSION"], got["ARK_PROJECT"], got["ARK_READ_TOKEN"])
	}
}
