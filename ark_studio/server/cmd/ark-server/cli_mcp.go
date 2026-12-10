// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os/signal"
	"strings"
	"syscall"

	"arkstudio/go/internal/cli/mcpserver"
)

func mcpCommand(argv []string, in io.Reader, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(errOut)
	baseURL := fs.String("url", "", "ARK server base URL (defaults to $ARK_URL)")
	project := fs.String("project", "", "ARK project id (defaults to $ARK_PROJECT)")
	sessionID := fs.String("session", "", "ARK session id (defaults to $ARK_SESSION_ID)")
	hostID := fs.String("host", "", "ARK host id (defaults to $ARK_HOST_ID)")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	client := mcpserver.ClientFromEnv()
	if u := strings.TrimSpace(*baseURL); u != "" {
		u = strings.TrimRight(u, "/")
		if !strings.HasSuffix(u, "/api/agent/v1") {
			u += "/api/agent/v1"
		}
		client.BaseURL = u
	}
	if p := strings.TrimSpace(*project); p != "" {
		client.Project = p
	}
	if s := strings.TrimSpace(*sessionID); s != "" {
		client.SessionID = s
	}
	if h := strings.TrimSpace(*hostID); h != "" {
		client.HostID = h
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	srv := mcpserver.New(client, version)
	if err := srv.Serve(ctx, in, out); err != nil && ctx.Err() == nil {
		fmt.Fprintf(errOut, "ark-server mcp: %v\n", err)
		return 1
	}
	return 0
}
