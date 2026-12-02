package main

import (
	"context"
	"crypto/tls"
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

// workerCommand runs the local zero-AI-CLI workstation bridge (`ark-server worker`),
// dialing outbound over HTTPS/WSS to an ARK Server so server-hosted agents can
// operate natively on a sub-second bidirectional mirror and trigger non-blocking
// local jobs (T-0247 / D-0104).
func workerCommand(argv []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	fs.SetOutput(errOut)
	serverURL := fs.String("server", os.Getenv("ARK_URL"), "ARK server HTTPS URL (e.g. https://ark.example.com)")
	token := fs.String("token", firstEnv("ARK_TOKEN", "ARK_AGENT_TOKEN"), "Personal ARK agent token (arka_...) or env ARK_TOKEN")
	dir := fs.String("dir", ".", "Local workspace directory to mirror and expose")
	name := fs.String("name", "", "Display name for this computer (default: hostname)")
	id := fs.String("id", "", "Optional stable worker ID")
	noExec := fs.Bool("no-exec", false, "Disable remote non-blocking command execution on this computer")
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
			fmt.Fprintf(out, "[ark-worker] "+format+"\n", args...)
		},
	})
	if err != nil {
		fmt.Fprintf(errOut, "ark-server worker: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Fprintf(out, "[ark-worker] connecting %s -> %s (exec=%v, read-only=%v)\n", *dir, *serverURL, !*noExec, *readOnly)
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
