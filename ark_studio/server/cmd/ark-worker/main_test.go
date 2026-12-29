// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mapEnv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestFirstEnv(t *testing.T) {
	t.Setenv("ARK_TEST_FIRST_A", "   ")
	t.Setenv("ARK_TEST_FIRST_B", "  tok_from_b  ")
	if got := firstEnv("ARK_TEST_FIRST_A", "ARK_TEST_FIRST_B"); got != "tok_from_b" {
		t.Fatalf("firstEnv = %q, want tok_from_b", got)
	}
	if got := firstEnv("ARK_TEST_MISSING_1", "ARK_TEST_MISSING_2"); got != "" {
		t.Fatalf("firstEnv(missing) = %q, want empty", got)
	}
}

func TestParseFlagsDefaultsAndOverrides(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer

	// Environment defaults and ARK_AGENT_TOKEN fallback when ARK_TOKEN is blank.
	env := mapEnv(map[string]string{
		"ARK_URL":         "https://ark.example.com",
		"ARK_TOKEN":       "   ",
		"ARK_AGENT_TOKEN": "arka_fallback",
	})
	cfg, showVer, err := parseFlags(nil, env, &stderr)
	if err != nil || showVer {
		t.Fatalf("parseFlags(defaults) = (%+v, %v, %v)", cfg, showVer, err)
	}
	if cfg.ServerURL != "https://ark.example.com" || cfg.Token != "arka_fallback" || cfg.Dir != "." {
		t.Fatalf("unexpected default cfg: %+v", cfg)
	}
	if !cfg.AllowExec || cfg.ReadOnly || cfg.TLSConfig != nil || cfg.SyncInterval != 250*time.Millisecond || cfg.Version != version {
		t.Fatalf("unexpected default flags: %+v", cfg)
	}

	// Explicit overrides and --sync-ms clamping to minimum 50ms.
	cfg, showVer, err = parseFlags([]string{
		"--server", "https://staging.local:8443",
		"--token", "arka_override",
		"--dir", "/tmp/work",
		"--name", "dev-box",
		"--id", "wk_custom",
		"--no-exec",
		"--read-only",
		"--insecure",
		"--sync-ms", "10",
	}, env, &stderr)
	if err != nil || showVer {
		t.Fatalf("parseFlags(overrides) = (%+v, %v, %v)", cfg, showVer, err)
	}
	if cfg.ServerURL != "https://staging.local:8443" || cfg.Token != "arka_override" || cfg.Dir != "/tmp/work" || cfg.Name != "dev-box" || cfg.WorkerID != "wk_custom" {
		t.Fatalf("unexpected override values: %+v", cfg)
	}
	if cfg.AllowExec || !cfg.ReadOnly || cfg.TLSConfig == nil || !cfg.TLSConfig.InsecureSkipVerify || cfg.SyncInterval != 50*time.Millisecond {
		t.Fatalf("unexpected override options: %+v", cfg)
	}
	if cfg.AllowUnrestrictedFS {
		t.Fatal("AllowUnrestrictedFS must default to false")
	}

	// Repeatable --work-root, --legacy-id, --allow-unrestricted-fs, --control-stdin.
	cfg, _, err = parseFlags([]string{
		"--server", "https://ark.example.com",
		"--mode", "device",
		"--work-root", "/tmp/a",
		"--work-root", "/tmp/b,/tmp/c",
		"--legacy-id", "pc-old-1",
		"--legacy-id", "pc-old-2",
		"--allow-unrestricted-fs",
		"--control-stdin",
	}, mapEnv(nil), &stderr)
	if err != nil {
		t.Fatalf("parseFlags(live-roots): %v", err)
	}
	if !cfg.AllowUnrestrictedFS || cfg.ControlReader == nil || len(cfg.WorkRoots) != 3 || len(cfg.LegacyIDs) != 2 {
		t.Fatalf("unexpected live-roots cfg: %+v", cfg)
	}

	// --version short-circuits.
	_, showVer, err = parseFlags([]string{"--version"}, mapEnv(nil), &stderr)
	if err != nil || !showVer {
		t.Fatalf("parseFlags(--version) = (showVer=%v, err=%v), want (true, nil)", showVer, err)
	}
}

func TestRunCLIPaths(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// --version prints version and exits 0.
	var stdout, stderr bytes.Buffer
	if code := run(ctx, []string{"--version"}, mapEnv(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("run(--version) code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "ark-worker "+version {
		t.Fatalf("run(--version) stdout = %q, want %q", got, "ark-worker "+version)
	}

	// --help exits 0 and writes usage.
	stdout.Reset()
	stderr.Reset()
	if code := run(ctx, []string{"--help"}, mapEnv(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("run(--help) code = %d, want 0", code)
	}
	if !strings.Contains(stderr.String(), "-server") {
		t.Fatalf("run(--help) missing -server usage: %s", stderr.String())
	}

	// Unknown flag exits 2.
	stdout.Reset()
	stderr.Reset()
	if code := run(ctx, []string{"--no-such-flag"}, mapEnv(nil), &stdout, &stderr); code != 2 {
		t.Fatalf("run(bad flag) code = %d, want 2", code)
	}

	// Missing --server exits 2.
	stdout.Reset()
	stderr.Reset()
	if code := run(ctx, nil, mapEnv(nil), &stdout, &stderr); code != 2 {
		t.Fatalf("run(no server) code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "--server (or ARK_URL) is required") {
		t.Fatalf("run(no server) stderr = %q", stderr.String())
	}

	// Missing workspace dir exits 1.
	stdout.Reset()
	stderr.Reset()
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	if code := run(ctx, []string{"--server", "https://ark.example.com", "--dir", missingDir}, mapEnv(nil), &stdout, &stderr); code != 1 {
		t.Fatalf("run(missing dir) code = %d, want 1", code)
	}

	// File path as --dir exits 1.
	stdout.Reset()
	stderr.Reset()
	filePath := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(filePath, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run(ctx, []string{"--server", "https://ark.example.com", "--dir", filePath}, mapEnv(nil), &stdout, &stderr); code != 1 {
		t.Fatalf("run(file dir) code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "not a directory") {
		t.Fatalf("run(file dir) stderr = %q", stderr.String())
	}

	// Valid config with canceled context prints connecting line and exits 0 cleanly.
	stdout.Reset()
	stderr.Reset()
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	workDir := t.TempDir()
	if code := run(canceledCtx, []string{"--server", "https://ark.example.com", "--dir", workDir, "--no-exec", "--read-only"}, mapEnv(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("run(canceled) code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "connecting "+workDir+" -> https://ark.example.com (exec=false, read-only=true)") {
		t.Fatalf("run(canceled) stdout = %q", stdout.String())
	}
}

func TestRunDialsServerWithBearerTokenAndStopsOnCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		// Cancel the worker context so client.Run exits immediately after this dial attempt.
		cancel()
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	workDir := t.TempDir()
	code := run(ctx, []string{
		"--server", srv.URL,
		"--token", "arka_test_token_123",
		"--dir", workDir,
		"--id", "wk_unit",
	}, mapEnv(nil), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run(dial+cancel) code = %d, want 0 (stderr=%s)", code, stderr.String())
	}
	if gotPath != "/api/agent/v1/workers/ws" {
		t.Fatalf("dial path = %q, want /api/agent/v1/workers/ws", gotPath)
	}
	if gotAuth != "Bearer arka_test_token_123" {
		t.Fatalf("Authorization header = %q, want Bearer arka_test_token_123", gotAuth)
	}
}
