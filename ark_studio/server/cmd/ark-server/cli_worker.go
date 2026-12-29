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

// deviceTunnelCommand connects this host to an ARK Server as a general-purpose
// SSH-equivalent external device (`ark-server tunnel`, T-0929). By default it
// runs in zero-mirror "device" mode exposing exec, on-demand fs, detached jobs,
// and GPU/hardware telemetry; passing --mirror-dir enables optional mirroring.
func deviceTunnelCommand(argv []string, out, errOut io.Writer) int {
	return runWorkerOrTunnel("tunnel", remoteworker.ModeDevice, argv, out, errOut)
}

// workerCommand runs the local workstation/compute bridge (`ark-server worker`),
// kept fully backward-compatible while also supporting --mode device & --project.
func workerCommand(argv []string, out, errOut io.Writer) int {
	return runWorkerOrTunnel("worker", remoteworker.ModeWorkspace, argv, out, errOut)
}

func runWorkerOrTunnel(cmdName, defaultMode string, argv []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet(cmdName, flag.ContinueOnError)
	fs.SetOutput(errOut)
	serverURL := fs.String("server", os.Getenv("ARK_URL"), "ARK server HTTPS URL (e.g. https://ark.example.com)")
	token := fs.String("token", firstEnv("ARK_TOKEN", "ARK_AGENT_TOKEN"), "Personal ARK agent token (arka_...) or env ARK_TOKEN")
	dir := fs.String("dir", "", "Optional local workspace directory to mirror (default '.' in workspace/hybrid mode)")
	mirrorDir := fs.String("mirror-dir", "", "Alias for --dir: enable optional bidirectional folder mirroring")
	name := fs.String("name", "", "Display name for this device (default: hostname)")
	id := fs.String("id", "", "Optional stable device/worker ID")
	mode := fs.String("mode", defaultMode, "Tunnel mode: device | workspace | compute | hybrid")
	scope := fs.String("scope", remoteworker.ScopePersonal, "Device sharing scope: personal | project | org")
	projectID := fs.String("project", os.Getenv("ARK_PROJECT"), "Optional ARK project ID when --scope project")
	workRoots := fs.String("work-roots", "", "Comma-separated allowed root directories (default: $HOME in device mode)")
	var workRootList multiStringFlag
	fs.Var(&workRootList, "work-root", "Allowed root directory (repeatable; accepts comma-separated paths)")
	var legacyIDList multiStringFlag
	fs.Var(&legacyIDList, "legacy-id", "Legacy derived worker ID to redirect to this primary ID (repeatable)")
	allowUnrestrictedFS := fs.Bool("allow-unrestricted-fs", false, "Allow non-mirrored fs access across paths permitted by the OS user (default false)")
	controlStdin := fs.Bool("control-stdin", false, "Read newline-delimited JSON config.update frames from stdin for live hot-reload")
	gpuAllow := fs.String("gpu-allow", "", "Comma-separated GPU indices to expose (empty = all detected GPUs)")
	labels := fs.String("labels", "", "Comma-separated device labels (e.g. rtx4090,office,linux)")
	stateDir := fs.String("state-dir", "", "Directory for detached job state & logs (default: ~/.ark-worker)")
	telemetrySec := fs.Int("telemetry-sec", 10, "Telemetry heartbeat interval in seconds")
	allowEnvSetup := fs.Bool("allow-env-setup", false, "Allow server-triggered declarative environment setup (env.ensure)")
	noExec := fs.Bool("no-exec", false, "Disable remote command execution on this device")
	readOnly := fs.Bool("read-only", false, "Disallow remote file writes on this device")
	insecure := fs.Bool("insecure", false, "Skip TLS certificate verification (for self-signed staging servers)")
	intervalMS := fs.Int("sync-ms", 250, "Delta sync poll interval in milliseconds (mirror modes only)")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	if strings.TrimSpace(*serverURL) == "" {
		fmt.Fprintf(errOut, "ark-server %s: --server (or ARK_URL) is required\n", cmdName)
		return 2
	}
	modeVal := strings.ToLower(strings.TrimSpace(*mode))
	if modeVal == "" {
		modeVal = defaultMode
	}
	dirVal := strings.TrimSpace(*mirrorDir)
	if dirVal == "" {
		dirVal = strings.TrimSpace(*dir)
	}
	if dirVal != "" && modeVal == remoteworker.ModeDevice {
		modeVal = remoteworker.ModeHybrid
	}
	if dirVal == "" && modeVal != remoteworker.ModeCompute && modeVal != remoteworker.ModeDevice {
		dirVal = "."
	}
	roots := append(parseCSVStrings(*workRoots), workRootList...)
	var ctrlReader io.Reader
	if *controlStdin {
		ctrlReader = os.Stdin
	}
	gpuIdx, err := parseCSVInts(*gpuAllow)
	if err != nil {
		fmt.Fprintf(errOut, "ark-server %s: invalid --gpu-allow: %v\n", cmdName, err)
		return 2
	}
	var tlsCfg *tls.Config
	if *insecure {
		tlsCfg = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	client, err := remoteworker.NewClient(remoteworker.ClientConfig{
		ServerURL:           *serverURL,
		Token:               *token,
		Dir:                 dirVal,
		WorkerID:            *id,
		Name:                *name,
		Mode:                modeVal,
		Scope:               *scope,
		ProjectID:           strings.TrimSpace(*projectID),
		WorkRoots:           roots,
		LegacyIDs:           legacyIDList,
		GPUAllow:            gpuIdx,
		Labels:              parseCSVStrings(*labels),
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
		Logf: func(format string, args ...any) {
			fmt.Fprintf(out, "[ark-%s] "+format+"\n", append([]any{cmdName}, args...)...)
		},
	})
	if err != nil {
		fmt.Fprintf(errOut, "ark-server %s: %v\n", cmdName, err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if modeVal == remoteworker.ModeCompute || modeVal == remoteworker.ModeDevice {
		fmt.Fprintf(out, "[ark-%s] connecting device tunnel -> %s (id=%s, mode=%s, scope=%s, exec=%v, ro=%v)\n",
			cmdName, *serverURL, client.WorkerID(), modeVal, *scope, !*noExec, *readOnly)
	} else {
		fmt.Fprintf(out, "[ark-%s] connecting %s -> %s (mode=%s, exec=%v, read-only=%v)\n",
			cmdName, dirVal, *serverURL, modeVal, !*noExec, *readOnly)
	}
	if err := client.Run(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(errOut, "ark-server %s: %v\n", cmdName, err)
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

type multiStringFlag []string

func (m *multiStringFlag) String() string { return strings.Join(*m, ",") }

func (m *multiStringFlag) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		if s := strings.TrimSpace(part); s != "" {
			*m = append(*m, s)
		}
	}
	return nil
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
