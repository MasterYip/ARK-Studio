// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/demoagent"
	"arkstudio/go/internal/platform/testpath"
	"arkstudio/go/internal/sessions"
)

// TestMain keeps PATH to the tools the tests run (see testpath).
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "session-relay" {
		os.Exit(sessions.RelayMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "demo-agent" {
		os.Exit(demoagent.Main(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	auth.Iterations = 1000
	os.Exit(testpath.Run(m.Run))
}
