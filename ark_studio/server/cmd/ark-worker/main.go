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
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"arkstudio/go/internal/remoteworker"
)

var version = "2.0-worker"

func main() {
	serverURL := flag.String("server", os.Getenv("ARK_URL"), "ARK server HTTPS URL (e.g. https://ark.example.com)")
	token := flag.String("token", firstEnv("ARK_TOKEN", "ARK_AGENT_TOKEN"), "Personal ARK agent token (arka_...) or env ARK_TOKEN")
	dir := flag.String("dir", ".", "Local workspace directory to mirror and expose")
	name := flag.String("name", "", "Display name for this computer (default: hostname)")
	id := flag.String("id", "", "Optional stable worker ID")
	noExec := flag.Bool("no-exec", false, "Disable remote non-blocking command execution on this computer")
	readOnly := flag.Bool("read-only", false, "Mirror local files to server without applying server edits back")
	insecure := flag.Bool("insecure", false, "Skip TLS certificate verification (for self-signed staging servers)")
	intervalMS := flag.Int("sync-ms", 250, "Delta sync poll interval in milliseconds")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("ark-worker", version)
		return
	}
	if strings.TrimSpace(*serverURL) == "" {
		fmt.Fprintln(os.Stderr, "ark-worker: --server (or ARK_URL) is required")
		os.Exit(2)
	}
	var tlsCfg *tls.Config
	if *insecure {
		tlsCfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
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
		Logf: func(format string, args ...any) {
			fmt.Printf("[ark-worker] "+format+"\n", args...)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "ark-worker: %v\n", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Printf("[ark-worker] connecting %s -> %s (exec=%v, read-only=%v)\n", *dir, *serverURL, !*noExec, *readOnly)
	if err := client.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "ark-worker: %v\n", err)
		os.Exit(1)
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}
