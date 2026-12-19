// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Command ark-worker is the lightweight, zero-AI-CLI standalone workstation
// bridge for ARK Studio (T-0247 / D-0104, Architecture 2):
//
//	ark-worker --server https://ark.example.com --dir ~/my-project --token $ARK_TOKEN
//
// It dials outbound over the existing HTTPS/WSS port, mirrors the selected
// folder bidirectionally with the ARK server in sub-second deltas, and runs
// non-blocking local jobs requested by server-hosted agents.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"arkstudio/go/internal/remoteworker"
)

var version = "2.0-worker"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	if code != 0 {
		os.Exit(code)
	}
}

func parseFlags(args []string, getenv func(string) string, stderr io.Writer) (remoteworker.ClientConfig, bool, error) {
	fs := flag.NewFlagSet("ark-worker", flag.ContinueOnError)
	fs.SetOutput(stderr)
	serverURL := fs.String("server", getenv("ARK_URL"), "ARK server HTTPS URL (e.g. https://ark.example.com)")
	token := fs.String("token", firstEnvFrom(getenv, "ARK_TOKEN", "ARK_AGENT_TOKEN"), "Personal ARK agent token (arka_...) or env ARK_TOKEN")
	dir := fs.String("dir", ".", "Local workspace directory to mirror and expose")
	name := fs.String("name", "", "Display name for this computer (default: hostname)")
	id := fs.String("id", "", "Optional stable worker ID")
	noExec := fs.Bool("no-exec", false, "Disable remote non-blocking command execution on this computer")
	readOnly := fs.Bool("read-only", false, "Mirror local files to server without applying server edits back")
	insecure := fs.Bool("insecure", false, "Skip TLS certificate verification (for self-signed staging servers)")
	intervalMS := fs.Int("sync-ms", 250, "Delta sync poll interval in milliseconds")
	showVersion := fs.Bool("version", false, "Print version and exit")
	if err := fs.Parse(args); err != nil {
		return remoteworker.ClientConfig{}, false, err
	}
	if *showVersion {
		return remoteworker.ClientConfig{}, true, nil
	}
	var tlsCfg *tls.Config
	if *insecure {
		tlsCfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	return remoteworker.ClientConfig{
		ServerURL:    *serverURL,
		Token:        *token,
		Dir:          *dir,
		WorkerID:     *id,
		Name:         *name,
		AllowExec:    !*noExec,
		ReadOnly:     *readOnly,
		SyncInterval: time.Duration(max(50, *intervalMS)) * time.Millisecond,
		TLSConfig:    tlsCfg,
		Version:      version,
	}, false, nil
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	cfg, showVersion, err := parseFlags(args, getenv, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if showVersion {
		fmt.Fprintln(stdout, "ark-worker", version)
		return 0
	}
	if strings.TrimSpace(cfg.ServerURL) == "" {
		fmt.Fprintln(stderr, "ark-worker: --server (or ARK_URL) is required")
		return 2
	}
	cfg.Logf = func(format string, args ...any) {
		fmt.Fprintf(stdout, "[ark-worker] "+format+"\n", args...)
	}
	client, err := remoteworker.NewClient(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "ark-worker: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "[ark-worker] connecting %s -> %s (exec=%v, read-only=%v)\n", cfg.Dir, cfg.ServerURL, cfg.AllowExec, cfg.ReadOnly)
	if err := client.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "ark-worker: %v\n", err)
		return 1
	}
	return 0
}

func firstEnv(keys ...string) string {
	return firstEnvFrom(os.Getenv, keys...)
}

func firstEnvFrom(getenv func(string) string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
	}
	return ""
}
