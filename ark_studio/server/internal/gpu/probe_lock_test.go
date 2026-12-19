// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package gpu

import (
	"path/filepath"
	"strings"
	"testing"
)

// useIsolatedProbeLock points local probe flock guards at a per-test lock file
// so tests that really run local_exec probes never contend with a live
// ark-server (same uid) on /tmp/ark-gpu-probe-$(id -u).lock (T-0734).
func useIsolatedProbeLock(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ark-gpu-probe.lock")
	t.Setenv(probeLockEnv, path)
	return path
}

func TestLocalProbeCommandLockOverride(t *testing.T) {
	t.Setenv(probeLockEnv, "")
	if got := localProbeCommand(SystemOnlyCommand); got != SystemOnlyCommand {
		t.Fatalf("unset %s must keep default probe command", probeLockEnv)
	}
	if !strings.Contains(SystemOnlyCommand, `exec 9>"/tmp/ark-gpu-probe-$(id -u).lock"`) {
		t.Fatalf("default lock path changed: %q", SystemOnlyCommand[:120])
	}

	odd := filepath.Join(t.TempDir(), "it's a $(touch pwned) lock")
	t.Setenv(probeLockEnv, odd)
	for _, base := range []string{SystemOnlyCommand, AllocationCommand, SystemCommand, MountHealthCommand([]string{"/tmp"})} {
		got := localProbeCommand(base)
		want := probeFlockHead + ShlexQuote(odd) + probeFlockTail
		if !strings.HasPrefix(got, want) || strings.Contains(got, probeLockPath) {
			t.Fatalf("override not applied/quoted: %q", got[:min(len(got), 200)])
		}
		if got[len(want):] != base[len(probeFlockPrefix):] {
			t.Fatal("override must only replace the flock guard")
		}
	}
	if got := localProbeCommand("echo hi"); got != "echo hi" {
		t.Fatalf("non-probe command rewritten: %q", got)
	}
}
