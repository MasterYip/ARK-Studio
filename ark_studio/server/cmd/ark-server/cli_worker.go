// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"arkstudio/go/internal/remoteworker"
)

// workerCommand runs the local zero-AI-CLI workstation bridge (`ark-server worker`),
// dialing outbound over HTTPS/WSS to an ARK Server so server-hosted agents can
// operate natively on a sub-second bidirectional mirror and trigger non-blocking
// local jobs (T-0247 / D-0104).
func workerCommand(argv []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	fs.SetOutput(errOut)
	serverURL := fs.String("server", os.Getenv("ARK_URL"), "ARK server HTTPS URL (e.g. https://ark.example.com)")
	token := fs.String("token", firstEnv("ARK_TOKEN", "ARK_AGENT_TOKEN"), "Personal ARK agent token (arka_...) or env ARK_TOKEN")
	dir := fs.String("dir", "", "Local workspace directory to mirror and expose (default '.' in workspace/hybrid mode)")
	name := fs.String("name", "", "Display name for this computer or compute node (default: hostname)")
	id := fs.String("id", "", "Optional stable worker ID")
	mode := fs.String("mode", remoteworker.ModeWorkspace, "Worker mode: workspace | compute | hybrid")
	scope := fs.String("scope", remoteworker.ScopePersonal, "Resource sharing scope: personal | project | org")
	workRoots := fs.String("work-roots", "", "Comma-separated whitelisted working directories for compute jobs")
	gpuAllow := fs.String("gpu-allow", "", "Comma-separated GPU indices to expose (empty = all detected GPUs)")
	labels := fs.String("labels", "", "Comma-separated compute node labels (e.g. rtx4090,office,cuda12)")
	stateDir := fs.String("state-dir", "", "Directory for detached compute job state & logs (default: ~/.ark-worker)")
	telemetrySec := fs.Int("telemetry-sec", 10, "Telemetry heartbeat interval in seconds for compute/hybrid mode")
	allowEnvSetup := fs.Bool("allow-env-setup", false, "Allow server-triggered declarative environment setup (env.ensure)")
	noExec := fs.Bool("no-exec", false, "Disable remote command execution on this worker")
	readOnly := fs.Bool("read-only", false, "Mirror local files to server without applying server edits back")
	insecure := fs.Bool("insecure", false, "Skip TLS certificate verification (for self-signed staging servers)")
	intervalMS := fs.Int("sync-ms", 250, "Delta sync poll interval in milliseconds")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	if strings.TrimSpace(*serverURL) == "" {
		fmt.Fprintln(errOut, "ark-server worker: --server (or ARK_URL) is required")
		return 2
	}
	modeVal := strings.ToLower(strings.TrimSpace(*mode))
	if modeVal == "" {
		modeVal = remoteworker.ModeWorkspace
	}
	dirVal := strings.TrimSpace(*dir)
	if dirVal == "" && modeVal != remoteworker.ModeCompute {
		dirVal = "."
	}
	gpuIdx, err := parseCSVInts(*gpuAllow)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server worker: invalid --gpu-allow: %v\n", err)
		return 2
	}
	var tlsCfg *tls.Config
	if *insecure {
		tlsCfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
		ServerURL:         *serverURL,
		Token:             *token,
		Dir:               dirVal,
		WorkerID:          *id,
		Name:              *name,
		Mode:              modeVal,
		Scope:             *scope,
		WorkRoots:         parseCSVStrings(*workRoots),
		GPUAllow:          gpuIdx,
		Labels:            parseCSVStrings(*labels),
		StateDir:          *stateDir,
		AllowExec:         !*noExec,
		AllowEnvSetup:     *allowEnvSetup,
		ReadOnly:          *readOnly,
		SyncInterval:      time.Duration(max(50, *intervalMS)) * time.Millisecond,
		TelemetryInterval: time.Duration(max(2, *telemetrySec)) * time.Second,
		TLSConfig:         tlsCfg,
		Version:           version,
		Logf: func(format string, args ...any) {
			fmt.Fprintf(out, "[ark-worker] "+format+"\n", args...)
		},
	})
	if err != nil {
		fmt.Fprintf(errOut, "ark-server worker: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if modeVal == remoteworker.ModeCompute {
		fmt.Fprintf(out, "[ark-worker] connecting compute tunnel -> %s (id=%s, scope=%s, exec=%v, env-setup=%v)\n",
			*serverURL, client.WorkerID(), *scope, !*noExec, *allowEnvSetup)
	} else {
		fmt.Fprintf(out, "[ark-worker] connecting %s -> %s (mode=%s, exec=%v, read-only=%v)\n",
			dirVal, *serverURL, modeVal, !*noExec, *readOnly)
	}
	if err := client.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(errOut, "ark-server worker: %v\n", err)
		return 1
	}
	return 0
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func parseCSVStrings(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseCSVInts(raw string) ([]int, error) {
	parts := parseCSVStrings(raw)
	if len(parts) == 0 {
		return nil, nil
	}
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("expected non-negative integer, got %q", p)
		}
		out = append(out, n)
	}
	return out, nil
}
