// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package sessions

import (
	"errors"
	"fmt"
	"os"

	"arkstudio/go/internal/platform/cgroup"
)

type relayLaunchOpts struct {
	Spec         cgroup.Spec
	LinuxAccount string
	OwnerTag     string
}

// Windows (the desktop app) keeps processes with pipes owned by the
// server: they end when the server exits, as before.
func relaySupported() bool { return false }

func killGroup(int) {}

func startRelay(string, string, []string, string, []string) (*process, error) {
	return nil, errors.New("session relays are not supported on Windows")
}

func startRelayWithOpts(string, string, []string, string, []string, relayLaunchOpts) (*process, error) {
	return nil, errors.New("session relays are not supported on Windows")
}

// RelayMain is `ark-server session-relay` (not supported on Windows).
func RelayMain([]string) int {
	fmt.Fprintln(os.Stderr, "ark-server session-relay is not supported on Windows")
	return 2
}
