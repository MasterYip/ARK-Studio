// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package cgroup

import (
	"context"
	"strings"
	"testing"
)

func TestSafeUnitTokenAndNormalize(t *testing.T) {
	if got := SafeUnitToken("s_20261211/foo bar:baz"); got != "s_20261211_foo_bar_baz" {
		t.Fatalf("SafeUnitToken = %q", got)
	}
	if got := SafeUnitToken("..."); got != "unit" {
		t.Fatalf("SafeUnitToken dots = %q", got)
	}
	if got := NormalizeUnit("ark-test-1"); got != "ark-test-1.scope" {
		t.Fatalf("NormalizeUnit = %q", got)
	}
	if got := NormalizeUnit("ark-test-1.scope"); got != "ark-test-1.scope" {
		t.Fatalf("NormalizeUnit idempotent = %q", got)
	}
	if got := UnitBase("ark-test-1.scope"); got != "ark-test-1" {
		t.Fatalf("UnitBase = %q", got)
	}
}

func TestResolveSelfExecutableConcrete(t *testing.T) {
	exe, err := ResolveSelfExecutable()
	if err != nil {
		t.Fatalf("ResolveSelfExecutable: %v", err)
	}
	if exe == "" || exe == "/proc/self/exe" || strings.HasSuffix(exe, " (deleted)") {
		t.Fatalf("expected concrete executable path, got %q", exe)
	}
}

func TestWithEnvVarAndOwnerTag(t *testing.T) {
	env := WithEnvVar([]string{"A=1", "B=2"}, "A", "9")
	env = WithEnvVar(env, "C", "3")
	joined := strings.Join(env, ",")
	if joined != "A=9,B=2,C=3" {
		t.Fatalf("WithEnvVar = %q", joined)
	}
	tag1 := OwnerTag(t.TempDir())
	tag2 := OwnerTag(t.TempDir())
	if len(tag1) != 12 || tag1 == tag2 {
		t.Fatalf("OwnerTag unexpected: %q vs %q", tag1, tag2)
	}
}

func TestSudoKillCommand(t *testing.T) {
	argv := SudoKillCommand("/usr/bin/sudo", "alice", "TERM", 4242)
	want := "/usr/bin/sudo -n -u alice -- /bin/kill -TERM -- -4242"
	if strings.Join(argv, " ") != want {
		t.Fatalf("got %q, want %q", strings.Join(argv, " "), want)
	}
	if SudoKillCommand("", "", "TERM", 4242) != nil {
		t.Fatal("empty account must return nil")
	}
	if SudoKillCommand("", "alice", "TERM", 1) != nil {
		t.Fatal("pgid <= 1 must return nil")
	}
}

func TestSweepOrphansRejectsEmptyAndProtectsProdPrefixInTests(t *testing.T) {
	if _, err := SweepOrphans(context.Background(), SessionsSlice, "", nil, 0, DefaultGrace, ""); err == nil {
		t.Fatal("expected error for empty prefix")
	}
	// Safety guard: automated tests must never sweep default production prefixes.
	n, err := SweepOrphans(context.Background(), SessionsSlice, "ark-session-", nil, 0, DefaultGrace, "")
	if err != nil || n != 0 {
		t.Fatalf("expected prod prefix guard no-op in tests, got n=%d err=%v", n, err)
	}
}
