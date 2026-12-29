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
	"strconv"
	"strings"
	"syscall"
	"time"

	"arkstudio/go/internal/remoteworker"
)

var version = "2.1-tunnel"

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
	dir := fs.String("dir", "", "Optional local workspace directory to mirror")
	mirrorDir := fs.String("mirror-dir", "", "Alias for --dir: enable optional bidirectional folder mirroring")
	name := fs.String("name", "", "Display name for this device (default: hostname)")
	id := fs.String("id", "", "Optional stable device/worker ID")
	mode := fs.String("mode", "", "Tunnel mode: device (default when --dir omitted) | workspace | compute | hybrid")
	scope := fs.String("scope", remoteworker.ScopePersonal, "Device sharing scope: personal | project | org")
	projectID := fs.String("project", getenv("ARK_PROJECT"), "Optional ARK project ID when --scope project")
	workRoots := fs.String("work-roots", "", "Comma-separated allowed root directories (default: $HOME in device mode)")
	var workRootList multiStringFlag
	fs.Var(&workRootList, "work-root", "Allowed root directory (repeatable; accepts comma-separated paths)")
	var legacyIDList multiStringFlag
	fs.Var(&legacyIDList, "legacy-id", "Legacy derived worker ID to redirect to this primary ID (repeatable)")
	allowUnrestrictedFS := fs.Bool("allow-unrestricted-fs", false, "Allow non-mirrored fs access across paths permitted by the OS user (default false)")
	controlStdin := fs.Bool("control-stdin", false, "Read newline-delimited JSON config.update frames from stdin for live hot-reload")
	gpuAllow := fs.String("gpu-allow", "", "Comma-separated GPU indices to expose")
	labels := fs.String("labels", "", "Comma-separated device labels")
	stateDir := fs.String("state-dir", "", "Directory for detached job state & logs (default: ~/.ark-worker)")
	telemetrySec := fs.Int("telemetry-sec", 10, "Telemetry heartbeat interval in seconds")
	allowEnvSetup := fs.Bool("allow-env-setup", false, "Allow server-triggered declarative environment setup (env.ensure)")
	noExec := fs.Bool("no-exec", false, "Disable remote command execution on this device")
	readOnly := fs.Bool("read-only", false, "Disallow remote file writes on this device")
	insecure := fs.Bool("insecure", false, "Skip TLS certificate verification (for self-signed staging servers)")
	intervalMS := fs.Int("sync-ms", 250, "Delta sync poll interval in milliseconds")
	showVersion := fs.Bool("version", false, "Print version and exit")
	if err := fs.Parse(args); err != nil {
		return remoteworker.ClientConfig{}, false, err
	}
	if *showVersion {
		return remoteworker.ClientConfig{}, true, nil
	}
	dirVal := strings.TrimSpace(*mirrorDir)
	if dirVal == "" {
		dirVal = strings.TrimSpace(*dir)
	}
	modeVal := strings.ToLower(strings.TrimSpace(*mode))
	if modeVal == "" {
		modeVal = remoteworker.ModeWorkspace
	}
	if dirVal == "" && modeVal != remoteworker.ModeDevice && modeVal != remoteworker.ModeCompute {
		dirVal = "."
	}
	var gpuIdx []int
	for _, part := range splitCSV(*gpuAllow) {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return remoteworker.ClientConfig{}, false, fmt.Errorf("invalid --gpu-allow %q", part)
		}
		gpuIdx = append(gpuIdx, n)
	}
	var tlsCfg *tls.Config
	if *insecure {
		tlsCfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	var ctrlReader io.Reader
	if *controlStdin {
		ctrlReader = os.Stdin
	}
	return remoteworker.ClientConfig{
		ServerURL:           *serverURL,
		Token:               *token,
		Dir:                 dirVal,
		WorkerID:            *id,
		Name:                *name,
		Mode:                modeVal,
		Scope:               *scope,
		ProjectID:           strings.TrimSpace(*projectID),
		WorkRoots:           append(splitCSV(*workRoots), workRootList...),
		LegacyIDs:           legacyIDList,
		GPUAllow:            gpuIdx,
		Labels:              splitCSV(*labels),
		StateDir:            *stateDir,
		AllowExec:           !*noExec,
		AllowUnrestrictedFS: *allowUnrestrictedFS,
		AllowEnvSetup:       *allowEnvSetup,
		ReadOnly:            *readOnly,
		ControlReader:       ctrlReader,
		SyncInterval:        time.Duration(max(50, *intervalMS)) * time.Millisecond,
		TelemetryInterval:   time.Duration(max(2, *telemetrySec)) * time.Second,
		TLSConfig:           tlsCfg,
		Version:             version,
	}, false, nil
}

type multiStringFlag []string

func (m *multiStringFlag) String() string { return strings.Join(*m, ",") }

func (m *multiStringFlag) Set(val string) error {
	*m = append(*m, splitCSV(val)...)
	return nil
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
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
